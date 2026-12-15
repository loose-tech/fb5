package fb5_test

import (
	"bytes"
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/loose-tech/fb5"
	"github.com/loose-tech/fb5/server"
)

type stubVault struct {
	uploadFn func(ctx context.Context, req fb5.UploadRequest) (fb5.ViewResult, error)
}

func (s *stubVault) Upload(ctx context.Context, req fb5.UploadRequest) (fb5.ViewResult, error) {
	return s.uploadFn(ctx, req)
}

func (s *stubVault) Finalize(_ context.Context, _ string) (fb5.SecurityStatus, error) {
	return fb5.StatusClean, nil
}

func (s *stubVault) View(_ context.Context, _ string, _ fb5.ViewOptions) (fb5.ViewResult, error) {
	return fb5.ViewResult{}, nil
}

func performUploadRequest(t *testing.T, vault fb5.FileVault, userID string, target string, contentType string, body []byte) *httptest.ResponseRecorder {
	t.Helper()
	gin.SetMode(gin.TestMode)

	r := gin.New()
	if userID != "" {
		r.Use(func(c *gin.Context) {
			c.Set("user_id", userID)
			c.Next()
		})
	}
	r.POST("/upload", server.UploadH(vault))

	req := httptest.NewRequest(http.MethodPost, target, bytes.NewReader(body))
	req.Header.Set("Content-Type", contentType)

	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	return rec
}

func TestUploadH(t *testing.T) {
	t.Run("rejects unauthenticated request with 401", func(t *testing.T) {
		called := false
		vault := &stubVault{
			uploadFn: func(_ context.Context, _ fb5.UploadRequest) (fb5.ViewResult, error) {
				called = true
				return fb5.ViewResult{}, nil
			},
		}

		rec := performUploadRequest(t, vault, "", "/upload?name=photo.png", "image/png", []byte("bytes"))

		if rec.Code != http.StatusUnauthorized {
			t.Fatalf("expected status %d, got %d", http.StatusUnauthorized, rec.Code)
		}
		if called {
			t.Fatal("expected vault.Upload not to be called when unauthorized")
		}
	})

	t.Run("rejects missing name with 400", func(t *testing.T) {
		vault := &stubVault{
			uploadFn: func(_ context.Context, _ fb5.UploadRequest) (fb5.ViewResult, error) {
				t.Fatal("vault.Upload should not be called without name")
				return fb5.ViewResult{}, nil
			},
		}

		rec := performUploadRequest(t, vault, "user-1", "/upload", "image/png", []byte("bytes"))

		if rec.Code != http.StatusBadRequest {
			t.Fatalf("expected status %d, got %d", http.StatusBadRequest, rec.Code)
		}
	})

	t.Run("returns 400 when vault rejects payload", func(t *testing.T) {
		vault := &stubVault{
			uploadFn: func(_ context.Context, _ fb5.UploadRequest) (fb5.ViewResult, error) {
				return fb5.ViewResult{}, fb5.ErrInvalidPayload
			},
		}

		rec := performUploadRequest(t, vault, "user-1", "/upload?name=bad.exe", "application/x-msdownload", []byte("MZ..."))

		if rec.Code != http.StatusBadRequest {
			t.Fatalf("expected status %d, got %d", http.StatusBadRequest, rec.Code)
		}
	})

	t.Run("returns 500 on unexpected vault error", func(t *testing.T) {
		vault := &stubVault{
			uploadFn: func(_ context.Context, _ fb5.UploadRequest) (fb5.ViewResult, error) {
				return fb5.ViewResult{}, context.DeadlineExceeded
			},
		}

		rec := performUploadRequest(t, vault, "user-1", "/upload?name=doc.pdf", "application/pdf", []byte("%PDF..."))

		if rec.Code != http.StatusInternalServerError {
			t.Fatalf("expected status %d, got %d", http.StatusInternalServerError, rec.Code)
		}
	})

	t.Run("default state is useronly when authenticated", func(t *testing.T) {
		var captured fb5.UploadRequest
		vault := &stubVault{
			uploadFn: func(_ context.Context, req fb5.UploadRequest) (fb5.ViewResult, error) {
				captured = req
				return fb5.ViewResult{FileID: "f1", Status: fb5.StatusClean, URL: "u"}, nil
			},
		}

		rec := performUploadRequest(t, vault, "user-9", "/upload?name=x.png", "image/png", []byte("png"))

		if rec.Code != http.StatusCreated {
			t.Fatalf("expected 201, got %d", rec.Code)
		}
		if captured.State != fb5.StateUser {
			t.Fatalf("expected useronly default, got %s", captured.State)
		}
	})

	t.Run("saves raw body and returns the view result", func(t *testing.T) {
		raw := []byte("fake png bytes")
		var captured fb5.UploadRequest

		vault := &stubVault{
			uploadFn: func(_ context.Context, req fb5.UploadRequest) (fb5.ViewResult, error) {
				captured = req
				return fb5.ViewResult{
					FileID:      "file-99",
					DisplayName: "avatar.png",
					Status:      fb5.StatusClean,
					URL:         "http://localhost:9008/cdn/abc123.png",
				}, nil
			},
		}

		rec := performUploadRequest(t, vault, "user-42", "/upload?name=avatar.png&public=true", "image/png", raw)

		if rec.Code != http.StatusCreated {
			t.Fatalf("expected status %d, got %d; body=%s", http.StatusCreated, rec.Code, rec.Body.String())
		}
		if captured.OwnerID != "user-42" || captured.DisplayName != "avatar.png" ||
			captured.DeclaredMIME != "image/png" || captured.SizeBytes != int64(len(raw)) ||
			captured.State != fb5.StatePublic || captured.User == nil || *captured.User != "user-42" {
			t.Fatalf("unexpected UploadRequest: %+v", captured)
		}
		if !bytes.Contains(rec.Body.Bytes(), []byte(`"file_id":"file-99"`)) {
			t.Fatalf("unexpected response body: %s", rec.Body.String())
		}
	})
}
