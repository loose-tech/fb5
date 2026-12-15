package fb5_test

import (
	"bytes"
	"context"
	"encoding/base64"
	"io"
	"net/http"
	"os"
	"strings"
	"testing"

	"github.com/loose-tech/fb5"
)

func envOr(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}

type memRepo struct {
	recs map[string]fb5.FileRecord
}

func newMemRepo() *memRepo {
	return &memRepo{recs: make(map[string]fb5.FileRecord)}
}

func (m *memRepo) Create(_ context.Context, rec fb5.FileRecord) error {
	m.recs[rec.ID] = rec
	return nil
}

func (m *memRepo) Get(_ context.Context, fileID string) (fb5.FileRecord, error) {
	rec, ok := m.recs[fileID]
	if !ok {
		return fb5.FileRecord{}, fb5.ErrFileNotFound
	}
	return rec, nil
}

func (m *memRepo) UpdateStatus(_ context.Context, fileID string, status fb5.SecurityStatus, reason string) error {
	rec, ok := m.recs[fileID]
	if !ok {
		return fb5.ErrFileNotFound
	}
	rec.Status = status
	rec.Reason = reason
	m.recs[fileID] = rec
	return nil
}

// 1x1 transparent PNG, valid magic bytes
var pngBytes = func() []byte {
	raw, err := base64.StdEncoding.DecodeString("iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mP8z8BQDwAEhQGAhKmMIQAAAABJRU5ErkJggg==")
	if err != nil {
		panic(err)
	}
	return raw
}()

var htmlBytes = []byte("<html><body><script>alert(1)</script></body></html>")

// TestS3CDNE2E proves the S3 flow + CDN download against the compose stack.
// Run: docker compose up -d && FB5_E2E=1 go test ./... -run TestS3CDNE2E
func TestS3CDNE2E(t *testing.T) {
	if os.Getenv("FB5_E2E") == "" {
		t.Skip("set FB5_E2E=1 with compose stack up to run S3/CDN e2e")
	}

	ctx := context.Background()

	store, err := fb5.NewMinioStore(
		envOr("S3_ENDPOINT", "localhost:9002"),
		envOr("S3_ACCESS_KEY", "minioadmin"),
		envOr("S3_SECRET_KEY", "minioadmin123"),
		false,
	)
	if err != nil {
		t.Fatalf("minio client: %v", err)
	}

	quarantine := envOr("S3_QUARANTINE_BUCKET", "quarantine")
	clean := envOr("S3_CLEAN_BUCKET", "clean-cdn")

	for _, b := range []string{quarantine, clean} {
		if err := store.EnsureBucket(ctx, b); err != nil {
			t.Fatalf("ensure bucket %s: %v", b, err)
		}
	}

	publicReadPolicy := `{
  "Version": "2012-10-17",
  "Statement": [
    {
      "Effect": "Allow",
      "Principal": {"AWS": ["*"]},
      "Action": ["s3:GetObject"],
      "Resource": ["arn:aws:s3:::` + clean + `/*"]
    }
  ]
}`
	if err := store.SetBucketPolicy(ctx, clean, publicReadPolicy); err != nil {
		t.Fatalf("set public-read policy on %s: %v", clean, err)
	}

	repo := newMemRepo()
	vault := fb5.NewVaultService(fb5.VaultServiceConfig{
		Repo:             repo,
		Store:            store,
		QuarantineBucket: quarantine,
		CleanBucket:      clean,
		CDNBaseURL:       envOr("CDN_BASE_URL", "http://localhost:9008/cdn"),
		SigningSecret:    []byte("test-secret"),
		MaxSizeBytes:     1 << 20,
	})

	t.Run("clean png saved and served via CDN", func(t *testing.T) {
		res, err := vault.Upload(ctx, fb5.UploadRequest{
			OwnerID:      "user-1",
			DisplayName:  "pixel.png",
			DeclaredMIME: "image/png",
			SizeBytes:    int64(len(pngBytes)),
			State:        fb5.StatePublic,
			Body:         bytes.NewReader(pngBytes),
		})
		if err != nil {
			t.Fatalf("upload: %v", err)
		}
		objKey := repo.recs[res.FileID].ObjectKey
		defer store.Delete(ctx, quarantine, objKey)
		defer store.Delete(ctx, clean, objKey)

		if res.Status != fb5.StatusClean {
			t.Fatalf("expected clean, got %s", res.Status)
		}
		if !strings.HasPrefix(res.URL, "http://localhost:9008/cdn/") {
			t.Fatalf("unexpected CDN URL: %s", res.URL)
		}

		// quarantine copy removed after promotion
		if _, err := store.Open(ctx, quarantine, objKey); err == nil {
			t.Fatal("quarantine object still present after promotion")
		}

		// fetch through nginx CDN proxy
		httpRes, err := http.Get(res.URL)
		if err != nil {
			t.Fatalf("CDN GET: %v", err)
		}
		defer httpRes.Body.Close()
		if httpRes.StatusCode != http.StatusOK {
			t.Fatalf("CDN GET status %d", httpRes.StatusCode)
		}
		body, _ := io.ReadAll(httpRes.Body)
		if !bytes.Equal(body, pngBytes) {
			t.Fatalf("CDN body mismatch: got %d bytes, want %d", len(body), len(pngBytes))
		}
		if httpRes.Header.Get("X-Content-Type-Options") != "nosniff" {
			t.Fatalf("missing nosniff header, got: %v", httpRes.Header)
		}
	})

	t.Run("protected png returns signed URL", func(t *testing.T) {
		res, err := vault.Upload(ctx, fb5.UploadRequest{
			OwnerID:      "user-2",
			DisplayName:  "secret.png",
			DeclaredMIME: "image/png",
			SizeBytes:    int64(len(pngBytes)),
			State:        fb5.StateProtected,
			Body:         bytes.NewReader(pngBytes),
		})
		if err != nil {
			t.Fatalf("upload: %v", err)
		}
		objKey := repo.recs[res.FileID].ObjectKey
		defer store.Delete(ctx, clean, objKey)

		if res.Status != fb5.StatusClean || res.URL == "" {
			t.Fatalf("expected clean signed URL, got %+v", res)
		}
		// minio presigned URL: S3 signature + original download filename
		if !strings.Contains(res.URL, "X-Amz-Signature") || !strings.Contains(res.URL, "response-content-disposition") {
			t.Fatalf("expected S3 presigned URL with download name, got: %s", res.URL)
		}

		// signed URL still serves through nginx (token verification is CDN-side in prod)
		httpRes, err := http.Get(res.URL)
		if err != nil {
			t.Fatalf("signed GET: %v", err)
		}
		httpRes.Body.Close()
		if httpRes.StatusCode != http.StatusOK {
			t.Fatalf("signed GET status %d", httpRes.StatusCode)
		}
	})

	t.Run("html payload blocked, quarantined download allowed", func(t *testing.T) {
		res, err := vault.Upload(ctx, fb5.UploadRequest{
			OwnerID:      "user-3",
			DisplayName:  "fake.png",
			DeclaredMIME: "image/png", // lies about content
			SizeBytes:    int64(len(htmlBytes)),
			Body:         bytes.NewReader(htmlBytes),
		})
		if err != nil {
			t.Fatalf("upload: %v", err)
		}
		objKey := repo.recs[res.FileID].ObjectKey
		defer store.Delete(ctx, quarantine, objKey)
		defer store.Delete(ctx, clean, objKey)

		if res.Status != fb5.StatusInsecure {
			t.Fatalf("expected insecure, got %s", res.Status)
		}
		if res.URL == "" || res.Warning == "" {
			t.Fatalf("expected quarantine URL + warning, got %+v", res)
		}

		httpRes, err := http.Get(res.URL)
		if err != nil {
			t.Fatalf("quarantine GET: %v", err)
		}
		defer httpRes.Body.Close()
		if httpRes.StatusCode != http.StatusOK {
			t.Fatalf("quarantine GET status %d", httpRes.StatusCode)
		}
		body, _ := io.ReadAll(httpRes.Body)
		if !bytes.Equal(body, htmlBytes) {
			t.Fatal("quarantine body mismatch")
		}
	})
}
