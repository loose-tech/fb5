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
	"time"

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

func (m *memRepo) ListByState(_ context.Context, state fb5.State, userID *string) ([]fb5.FileRecord, error) {
	var out []fb5.FileRecord
	for _, rec := range m.recs {
		if rec.State != state {
			continue
		}
		if userID != nil {
			ownerMatch := rec.OwnerID == *userID
			boundMatch := rec.UserID != nil && *rec.UserID == *userID
			if !ownerMatch && !boundMatch {
				continue
			}
		}
		out = append(out, rec)
	}
	return out, nil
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

// Run: docker compose up -d && FB5_E2E=1 go test ./... -run TestS3CDNE2E
func TestS3CDN(t *testing.T) {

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
	fb5.Init(repo, store, nil)

	t.Run("clean png saved and served via CDN", func(t *testing.T) {
		st, metas := fb5.Upload(
			ctx,
			nil,
			fb5.GlobalInfo{
				BatchID:   "e2e-clean-png",
				Owner:     "user-1",
				Protected: false,
			},
			[]fb5.UploadData{
				{
					Meta: fb5.Metadata{
						OriginalName: "pixel.png",
						Protected:    false,
						Owner:        "user-1",
					},
					MIME:      "image/png",
					SizeBytes: int64(len(pngBytes)),
					Body:      bytes.NewReader(pngBytes),
				},
			},
		)
		if st.Failed != 0 || len(metas) != 1 {
			t.Fatalf("upload failed: status=%+v metas=%+v", st, metas)
		}

		objKey := repo.recs[metas[0].Id].ObjectKey
		defer store.Delete(ctx, quarantine, objKey)
		defer store.Delete(ctx, clean, objKey)

		viewed, errs := fb5.View(ctx, metas)
		if len(errs) != 0 {
			t.Fatalf("view errors: %+v", errs)
		}
		res := viewed[0]
		if !strings.HasPrefix(res.URL, "http://localhost:9008/cdn/") {
			t.Fatalf("unexpected CDN URL: %s", res.URL)
		}

		// stored public records should resolve to the same CDN URL via View
		recs, err := repo.ListByState(ctx, fb5.StatePublic, nil)
		if err != nil || len(recs) == 0 {
			t.Fatalf("list public: recs=%+v err=%v", recs, err)
		}
		listedMetas, errs := fb5.View(ctx, []fb5.Metadata{{Id: recs[0].ID}})
		if len(errs) != 0 || listedMetas[0].URL != res.URL {
			t.Fatalf("expected public metadata URL %s, got %+v errs=%+v", res.URL, listedMetas, errs)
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
		st, metas := fb5.Upload(
			ctx,
			nil,
			fb5.GlobalInfo{
				BatchID:   "e2e-protected-png",
				Owner:     "user-2",
				Protected: true,
			},
			[]fb5.UploadData{
				{
					Meta: fb5.Metadata{
						OriginalName: "secret.png",
						Protected:    true,
						Owner:        "user-2",
					},
					MIME:      "image/png",
					SizeBytes: int64(len(pngBytes)),
					Body:      bytes.NewReader(pngBytes),
				},
			},
		)
		if st.Failed != 0 || len(metas) != 1 {
			t.Fatalf("upload failed: status=%+v metas=%+v", st, metas)
		}

		objKey := repo.recs[metas[0].Id].ObjectKey
		defer store.Delete(ctx, clean, objKey)

		viewed, errs := fb5.View(ctx, metas)
		if len(errs) != 0 || viewed[0].URL == "" {
			t.Fatalf("expected clean signed URL, got viewed=%+v errs=%+v", viewed, errs)
		}
		res := viewed[0]
		if !strings.Contains(res.URL, "X-Amz-Signature") || !strings.Contains(res.URL, "response-content-disposition") {
			t.Fatalf("expected S3 presigned URL with download name, got: %s", res.URL)
		}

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
		owner := "user-3"
		st, metas := fb5.Upload(
			ctx,
			nil,
			fb5.GlobalInfo{
				BatchID:   "e2e-html-blocked",
				Owner:     owner,
				User:      &owner,
				Protected: true,
			},
			[]fb5.UploadData{
				{
					Meta: fb5.Metadata{
						OriginalName: "fake.png",
						Protected:    true,
						User:         &owner,
						Owner:        owner,
					},
					MIME:      "image/png",
					SizeBytes: int64(len(htmlBytes)),
					Body:      bytes.NewReader(htmlBytes),
				},
			},
		)
		if st.Failed != 1 || len(metas) != 1 {
			t.Fatalf("expected failed upload, got status=%+v metas=%+v", st, metas)
		}

		rec, err := repo.Get(ctx, metas[0].Id)
		if err != nil {
			t.Fatalf("repo get: %v", err)
		}
		defer store.Delete(ctx, quarantine, rec.ObjectKey)
		defer store.Delete(ctx, clean, rec.ObjectKey)

		if rec.Status != fb5.StatusInsecure {
			t.Fatalf("expected insecure, got %s", rec.Status)
		}

		_, errs := fb5.View(ctx, metas)
		if errs[metas[0].Id] == nil {
			t.Fatalf("expected ErrFileInsecure from View, got nil")
		}

		qURL, err := store.PresignGet(ctx, quarantine, rec.ObjectKey, rec.DisplayName, 2*time.Minute)
		if err != nil || qURL == "" {
			t.Fatalf("presign quarantine: url=%s err=%v", qURL, err)
		}

		httpRes, err := http.Get(qURL)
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
