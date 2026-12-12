package fb5_test

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/loose-tech/fb5"
	"github.com/loose-tech/fb5/server"
)

type stubVault struct {
	uploadFn func(ctx context.Context, req fb5.UploadRequest) (fb5.UploadTicket, error)
}

func (s *stubVault) Upload(ctx context.Context, req fb5.UploadRequest) (fb5.UploadTicket, error) {
	return s.uploadFn(ctx, req)
}

func (s *stubVault) Finalize(_ context.Context, _ string) (fb5.SecurityStatus, error) {
	return fb5.StatusClean, nil
}

func (s *stubVault) View(_ context.Context, _ string, _ fb5.ViewOptions) (fb5.ViewResult, error) {
	return fb5.ViewResult{}, nil
}

func performUploadRequest(t *testing.T, vault fb5.FileVault, userID string, target string, body string) *httptest.ResponseRecorder {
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

	req := httptest.NewRequest(http.MethodPost, target, bytes.NewBufferString(body))
	req.Header.Set("Content-Type", "application/json")

	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	return rec
}

func TestUploadH(t *testing.T) {
	t.Run("rejects unauthenticated request with 401", func(t *testing.T) {
		called := false
		vault := &stubVault{
			uploadFn: func(_ context.Context, _ fb5.UploadRequest) (fb5.UploadTicket, error) {
				called = true
				return fb5.UploadTicket{}, nil
			},
		}

		rec := performUploadRequest(t, vault, "", "/upload", `{"name":"photo.png","mime":"image/png","size":1024}`)

		if rec.Code != http.StatusUnauthorized {
			t.Fatalf("expected status %d, got %d", http.StatusUnauthorized, rec.Code)
		}
		if called {
			t.Fatal("expected vault.Upload not to be called when unauthorized")
		}
	})

	t.Run("rejects malformed json with 400", func(t *testing.T) {
		vault := &stubVault{
			uploadFn: func(_ context.Context, _ fb5.UploadRequest) (fb5.UploadTicket, error) {
				t.Fatal("vault.Upload should not be called on invalid JSON")
				return fb5.UploadTicket{}, nil
			},
		}

		rec := performUploadRequest(t, vault, "user-1", "/upload", `{"name":`)

		if rec.Code != http.StatusBadRequest {
			t.Fatalf("expected status %d, got %d", http.StatusBadRequest, rec.Code)
		}
	})

	t.Run("returns 400 when vault rejects payload", func(t *testing.T) {
		vault := &stubVault{
			uploadFn: func(_ context.Context, _ fb5.UploadRequest) (fb5.UploadTicket, error) {
				return fb5.UploadTicket{}, fb5.ErrInvalidPayload
			},
		}

		rec := performUploadRequest(t, vault, "user-1", "/upload", `{"name":"bad.exe","mime":"application/x-msdownload","size":500}`)

		if rec.Code != http.StatusBadRequest {
			t.Fatalf("expected status %d, got %d", http.StatusBadRequest, rec.Code)
		}
	})

	t.Run("returns 500 on unexpected vault error", func(t *testing.T) {
		vault := &stubVault{
			uploadFn: func(_ context.Context, _ fb5.UploadRequest) (fb5.UploadTicket, error) {
				return fb5.UploadTicket{}, context.DeadlineExceeded
			},
		}

		rec := performUploadRequest(t, vault, "user-1", "/upload", `{"name":"doc.pdf","mime":"application/pdf","size":2048}`)

		if rec.Code != http.StatusInternalServerError {
			t.Fatalf("expected status %d, got %d", http.StatusInternalServerError, rec.Code)
		}
	})

	t.Run("creates upload ticket and respects public query param", func(t *testing.T) {
		expectedExpiry := time.Now().Add(10 * time.Minute).UTC().Truncate(time.Second)
		var capturedReq fb5.UploadRequest

		vault := &stubVault{
			uploadFn: func(_ context.Context, req fb5.UploadRequest) (fb5.UploadTicket, error) {
				capturedReq = req
				return fb5.UploadTicket{
					FileID:          "file-99",
					UploadURL:       "https://quarantine.example.com/put/file-99",
					RequiredHeaders: map[string]string{"Content-Type": req.DeclaredMIME},
					ExpiresAt:       expectedExpiry,
				}, nil
			},
		}

		rec := performUploadRequest(t, vault, "user-42", "/upload?public=true", `{"name":"avatar.png","mime":"image/png","size":4096}`)

		if rec.Code != http.StatusCreated {
			t.Fatalf("expected status %d, got %d; body=%s", http.StatusCreated, rec.Code, rec.Body.String())
		}
		if capturedReq.OwnerID != "user-42" || capturedReq.DisplayName != "avatar.png" || capturedReq.DeclaredMIME != "image/png" || capturedReq.SizeBytes != 4096 {
			t.Fatalf("unexpected UploadRequest passed to vault: %+v", capturedReq)
		}

		var resp struct {
			Public bool             `json:"public"`
			Ticket fb5.UploadTicket `json:"ticket"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
			t.Fatalf("failed to decode response JSON: %v", err)
		}
		if !resp.Public {
			t.Fatal("expected public=true in response")
		}
		if resp.Ticket.FileID != "file-99" || resp.Ticket.UploadURL == "" {
			t.Fatalf("unexpected ticket in response: %+v", resp.Ticket)
		}
	})
}
