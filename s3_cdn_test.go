package fb5_test

import (
	"bytes"
	"context"
	"encoding/base64"
	"errors"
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

func (m *memRepo) setPublic(fileID string) {
	rec := m.recs[fileID]
	rec.IsPublic = true
	m.recs[fileID] = rec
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

	// CDN bucket must be anonymously readable (equivalent of `mc anonymous set download`).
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

	t.Run("clean png promoted and served via CDN", func(t *testing.T) {
		ticket, err := vault.Upload(ctx, fb5.UploadRequest{
			OwnerID:      "user-1",
			DisplayName:  "pixel.png",
			DeclaredMIME: "image/png",
			SizeBytes:    int64(len(pngBytes)),
		})
		if err != nil {
			t.Fatalf("upload: %v", err)
		}
		objKey := repo.recs[ticket.FileID].ObjectKey
		defer store.Delete(ctx, quarantine, objKey)
		defer store.Delete(ctx, clean, objKey)

		if ticket.UploadURL == "" || ticket.RequiredHeaders["Content-Type"] != "image/png" {
			t.Fatalf("bad ticket: %+v", ticket)
		}

		// Presigned PUT to quarantine
		putReq, err := http.NewRequest(http.MethodPut, ticket.UploadURL, bytes.NewReader(pngBytes))
		if err != nil {
			t.Fatalf("put request: %v", err)
		}
		putReq.Header.Set("Content-Type", "image/png")
		putReq.ContentLength = int64(len(pngBytes))
		putRes, err := http.DefaultClient.Do(putReq)
		if err != nil {
			t.Fatalf("presigned PUT: %v", err)
		}
		putRes.Body.Close()
		if putRes.StatusCode != http.StatusOK {
			t.Fatalf("presigned PUT status %d, body: %s", putRes.StatusCode, readBody(putRes))
		}

		// Finalize: magic-byte sniff + promote quarantine -> clean
		status, err := vault.Finalize(ctx, ticket.FileID)
		if err != nil {
			t.Fatalf("finalize: %v", err)
		}
		if status != fb5.StatusClean {
			t.Fatalf("expected clean, got %s", status)
		}

		// Quarantine copy removed after promotion
		if _, err := store.Open(ctx, quarantine, objKey); err == nil {
			t.Fatal("quarantine object still present after promotion")
		}

		// Public file -> unsigned CDN URL
		repo.setPublic(ticket.FileID)
		view, err := vault.View(ctx, ticket.FileID, fb5.ViewOptions{ViewerID: "user-1"})
		if err != nil {
			t.Fatalf("view: %v", err)
		}
		if !strings.HasPrefix(view.URL, "http://localhost:9008/cdn/") {
			t.Fatalf("unexpected CDN URL: %s", view.URL)
		}

		// Fetch through nginx CDN proxy
		res, err := http.Get(view.URL)
		if err != nil {
			t.Fatalf("CDN GET: %v", err)
		}
		defer res.Body.Close()
		if res.StatusCode != http.StatusOK {
			t.Fatalf("CDN GET status %d", res.StatusCode)
		}
		body, _ := io.ReadAll(res.Body)
		if !bytes.Equal(body, pngBytes) {
			t.Fatalf("CDN body mismatch: got %d bytes, want %d", len(body), len(pngBytes))
		}
		if res.Header.Get("X-Content-Type-Options") != "nosniff" {
			t.Fatalf("missing nosniff header, got: %v", res.Header)
		}
	})

	t.Run("html payload blocked, quarantined download allowed", func(t *testing.T) {
		ticket, err := vault.Upload(ctx, fb5.UploadRequest{
			OwnerID:      "user-2",
			DisplayName:  "fake.png",
			DeclaredMIME: "image/png", // lies about content
			SizeBytes:    int64(len(htmlBytes)),
		})
		if err != nil {
			t.Fatalf("upload: %v", err)
		}
		objKey := repo.recs[ticket.FileID].ObjectKey
		defer store.Delete(ctx, quarantine, objKey)
		defer store.Delete(ctx, clean, objKey)

		putReq, _ := http.NewRequest(http.MethodPut, ticket.UploadURL, bytes.NewReader(htmlBytes))
		putReq.Header.Set("Content-Type", "image/png")
		putReq.ContentLength = int64(len(htmlBytes))
		putRes, err := http.DefaultClient.Do(putReq)
		if err != nil {
			t.Fatalf("presigned PUT: %v", err)
		}
		putRes.Body.Close()

		status, err := vault.Finalize(ctx, ticket.FileID)
		if err != nil {
			t.Fatalf("finalize: %v", err)
		}
		if status != fb5.StatusInsecure {
			t.Fatalf("expected insecure, got %s", status)
		}

		// Blocked by default
		if _, err := vault.View(ctx, ticket.FileID, fb5.ViewOptions{ViewerID: "user-2"}); !errors.Is(err, fb5.ErrFileInsecure) {
			t.Fatalf("expected ErrFileInsecure, got %v", err)
		}

		// Explicit opt-in: forced-download quarantine URL
		view, err := vault.View(ctx, ticket.FileID, fb5.ViewOptions{ViewerID: "user-2", AllowInsecure: true})
		if err != nil {
			t.Fatalf("view allow-insecure: %v", err)
		}
		if view.URL == "" || view.Headers["Content-Disposition"] == "" {
			t.Fatalf("missing download URL/headers: %+v", view)
		}

		res, err := http.Get(view.URL)
		if err != nil {
			t.Fatalf("quarantine GET: %v", err)
		}
		defer res.Body.Close()
		if res.StatusCode != http.StatusOK {
			t.Fatalf("quarantine GET status %d", res.StatusCode)
		}
		body, _ := io.ReadAll(res.Body)
		if !bytes.Equal(body, htmlBytes) {
			t.Fatal("quarantine body mismatch")
		}
	})
}

func readBody(res *http.Response) string {
	b, _ := io.ReadAll(io.LimitReader(res.Body, 512))
	return string(b)
}
