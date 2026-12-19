package fb5_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/loose-tech/fb5"
	"github.com/loose-tech/fb5/server"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type stubStore struct {
	putFn func(ctx context.Context, bucket, key, contentType string, body io.Reader, size int64) error
}

func (s *stubStore) Put(ctx context.Context, bucket, key, contentType string, body io.Reader, size int64) error {
	if s.putFn != nil {
		return s.putFn(ctx, bucket, key, contentType, body, size)
	}
	return nil
}

func (s *stubStore) PresignPut(_ context.Context, _, _, _ string, _ int64, _ time.Duration) (string, error) {
	return "", nil
}

func (s *stubStore) PresignGet(_ context.Context, bucket, key, _ string, _ time.Duration) (string, error) {
	return "https://example.test/" + bucket + "/" + key + "?X-Amz-Signature=stub", nil
}

func (s *stubStore) Open(_ context.Context, _, _ string) (io.ReadCloser, error) {
	return nil, errors.New("not implemented")
}

func (s *stubStore) Copy(_ context.Context, _, _, _, _ string) error {
	return nil
}

func (s *stubStore) Delete(_ context.Context, _, _ string) error {
	return nil
}

func initTestVault(t *testing.T, repo *memRepo, store fb5.ObjectStore) {
	t.Helper()
	fb5.Init(repo, store, nil)
	t.Cleanup(func() {
		// fb5.Reset() // or fb5.Init(nil, nil, nil) if Init is allowed to clear globals
	})
}

func performUploadRequest(t *testing.T, userID string, target string, contentType string, body []byte) *httptest.ResponseRecorder {
	t.Helper()
	gin.SetMode(gin.TestMode)

	r := gin.New()
	if userID != "" {
		r.Use(func(c *gin.Context) {
			c.Set("user_id", userID)
			c.Next()
		})
	}
	r.POST("/upload", server.UploadH())

	req := httptest.NewRequest(http.MethodPost, target, bytes.NewReader(body))
	req.Header.Set("Content-Type", contentType)

	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	return rec
}

func TestUploadH(t *testing.T) {
	t.Run("rejects unauthenticated request with 401", func(t *testing.T) {
		repo := newMemRepo()
		called := false
		store := &stubStore{
			putFn: func(_ context.Context, _, _, _ string, _ io.Reader, _ int64) error {
				called = true
				return nil
			},
		}
		initTestVault(t, repo, store)

		rec := performUploadRequest(t, "", "/upload?name=photo.png", "image/png", []byte("bytes"))

		assert.Equal(t, http.StatusUnauthorized, rec.Code)
		assert.False(t, called, "expected store.Put not to be called when unauthorized")
	})

	t.Run("rejects missing name with 400", func(t *testing.T) {
		repo := newMemRepo()
		store := &stubStore{
			putFn: func(_ context.Context, _, _, _ string, _ io.Reader, _ int64) error {
				t.Fatal("store.Put should not be called without name")
				return nil
			},
		}
		initTestVault(t, repo, store)

		rec := performUploadRequest(t, "user-1", "/upload", "image/png", []byte("bytes"))

		assert.Equal(t, http.StatusBadRequest, rec.Code)
	})

	t.Run("returns 400 when vault rejects payload", func(t *testing.T) {
		repo := newMemRepo()
		initTestVault(t, repo, &stubStore{})

		rec := performUploadRequest(t, "user-1", "/upload?name=bad.exe", "application/x-msdownload", []byte("MZ..."))

		assert.Equal(t, http.StatusBadRequest, rec.Code, "body=%s", rec.Body.String())
	})

	t.Run("returns 400 on unexpected store error", func(t *testing.T) {
		repo := newMemRepo()
		store := &stubStore{
			putFn: func(_ context.Context, _, _, _ string, _ io.Reader, _ int64) error {
				return context.DeadlineExceeded
			},
		}
		initTestVault(t, repo, store)

		rec := performUploadRequest(t, "user-1", "/upload?name=doc.pdf", "application/pdf", []byte("%PDF..."))

		assert.Equal(t, http.StatusBadRequest, rec.Code, "body=%s", rec.Body.String())
	})

	t.Run("default state is useronly when authenticated", func(t *testing.T) {
		repo := newMemRepo()
		initTestVault(t, repo, &stubStore{})

		rec := performUploadRequest(t, "user-9", "/upload?name=x.png", "image/png", pngBytes)

		require.Equal(t, http.StatusCreated, rec.Code, "body=%s", rec.Body.String())
		require.Len(t, repo.recs, 1)

		for _, recItem := range repo.recs {
			assert.Equal(t, fb5.StateUser, recItem.State)
			assert.Equal(t, "user-9", recItem.OwnerID)
			if assert.NotNil(t, recItem.UserID) {
				assert.Equal(t, "user-9", *recItem.UserID)
			}
		}
	})

	t.Run("saves raw body and returns the upload result", func(t *testing.T) {
		repo := newMemRepo()
		var capturedBucket, capturedKey, capturedMIME string
		var capturedSize int64
		var capturedBody []byte

		store := &stubStore{
			putFn: func(_ context.Context, bucket, key, contentType string, body io.Reader, size int64) error {
				capturedBucket = bucket
				capturedKey = key
				capturedMIME = contentType
				capturedSize = size
				var err error
				capturedBody, err = io.ReadAll(body)
				return err
			},
		}
		initTestVault(t, repo, store)

		rec := performUploadRequest(t, "user-42", "/upload?name=avatar.png&public=true&upload_id=up-42", "image/png", pngBytes)

		require.Equal(t, http.StatusCreated, rec.Code, "body=%s", rec.Body.String())
		assert.Equal(t, "quarantine", capturedBucket)
		assert.NotEmpty(t, capturedKey)
		assert.Equal(t, "image/png", capturedMIME)
		assert.Equal(t, int64(len(pngBytes)), capturedSize)
		assert.Equal(t, pngBytes, capturedBody)

		var payload fb5.UploadResult
		require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &payload))
		assert.Equal(t, "up-42", payload.UploadID)
		if assert.NotNil(t, payload.View) {
			assert.NotEmpty(t, payload.View.FileID)
			assert.True(t, len(payload.View.URL) > 0)
			assert.Contains(t, payload.View.URL, "http://localhost:9008/cdn/")
		}
	})
}
