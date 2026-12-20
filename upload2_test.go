package fb5_test

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"net/textproto"
	"os"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/loose-tech/fb5"
	"github.com/loose-tech/fb5/server"
	"github.com/redis/go-redis/v9"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func newMultipartBody(t *testing.T, field, filename, contentType string, data []byte) (*bytes.Buffer, string) {
	t.Helper()
	var buf bytes.Buffer
	w := multipart.NewWriter(&buf)

	h := make(textproto.MIMEHeader)
	h.Set("Content-Disposition", fmt.Sprintf(`form-data; name="%s"; filename="%s"`, field, filename))
	if contentType != "" {
		h.Set("Content-Type", contentType)
	}
	part, err := w.CreatePart(h)
	require.NoError(t, err)
	_, err = part.Write(data)
	require.NoError(t, err)
	require.NoError(t, w.Close())
	return &buf, w.FormDataContentType()
}

type serverTestDeps struct {
	router  *gin.Engine
	ctx     context.Context
	db      fb5.DB
	rdb     redis.Cmdable
	userID  string
	cleanup func(id, blob string)
}

func setupServerTest(t *testing.T) serverTestDeps {
	t.Helper()
	if os.Getenv("DB_URL") == "" {
		t.Skip("set DB_URL to run server handler tests")
	}

	gin.SetMode(gin.TestMode)
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	t.Cleanup(cancel)

	sqlDB, err := fb5.OpenDB()
	require.NoError(t, err)
	t.Cleanup(func() { _ = sqlDB.Close() })

	rdb, err := fb5.OpenRedis()
	require.NoError(t, err)
	t.Cleanup(func() { _ = rdb.Close() })

	store, err := fb5.ConnectS3(fb5.PRODUCTION)
	require.NoError(t, err)
	require.NoError(t, store.EnsureBucket(ctx, fb5.BUCKETNAME))

	fb5.SetDB(sqlDB)
	fb5.SetRDB(rdb)
	fb5.SetStore(store)
	server.SetDB(sqlDB)
	server.SetRDB(rdb)

	userID := uuid.NewString()
	r := gin.New()
	r.Use(func(c *gin.Context) {
		c.Set("userid", userID)
		c.Next()
	})
	r.Use(server.FilterH)
	r.GET("/list", server.ListH)
	r.GET("/view", server.ViewH)
	r.POST("/upload", server.UploadH)

	cleanup := func(id, blob string) {
		if id != "" {
			_, _ = sqlDB.ExecContext(ctx, `DELETE FROM files WHERE id = $1::uuid`, id)
		}
		if blob != "" {
			_ = store.Delete(ctx, fb5.BUCKETNAME, blob)
		}
	}

	return serverTestDeps{
		router:  r,
		ctx:     ctx,
		db:      sqlDB,
		rdb:     rdb,
		cleanup: cleanup,
	}
}

func TestUpload2H(t *testing.T) {
	deps := setupServerTest(t)
	owner := uuid.NewString()

	type uploadEnvelope struct {
		Success bool   `json:"success"`
		Msg     string `json:"msg"`
		Err     string `json:"err"`
		Data    struct {
			Items  []fb5.Metadata `json:"items"`
			Errors []string       `json:"errors"`
		} `json:"data"`
	}

	t.Run("rejects missing multipart body", func(t *testing.T) {
		w := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(w)
		c.Request = httptest.NewRequest(http.MethodPost, "/upload?of="+owner, nil)

		server.UploadH(c)
		assert.Equal(t, http.StatusBadRequest, w.Code)

		var resp uploadEnvelope
		require.NoError(t, json.Unmarshal(w.Body.Bytes(), &resp))
		assert.False(t, resp.Success)
		assert.NotEmpty(t, resp.Err)
	})

	t.Run("rejects multipart form with no files", func(t *testing.T) {
		var buf bytes.Buffer
		mw := multipart.NewWriter(&buf)
		require.NoError(t, mw.Close())

		req := httptest.NewRequest(http.MethodPost, "/upload?of="+owner, &buf)
		req.Header.Set("Content-Type", mw.FormDataContentType())
		w := httptest.NewRecorder()
		deps.router.ServeHTTP(w, req)

		assert.Equal(t, http.StatusBadRequest, w.Code)

		var resp uploadEnvelope
		require.NoError(t, json.Unmarshal(w.Body.Bytes(), &resp))
		assert.False(t, resp.Success)
		assert.Contains(t, resp.Err, fb5.ErrInvalidPayload.Error())
	})

	t.Run("rejects zero-byte file", func(t *testing.T) {
		body, ct := newMultipartBody(t, "files", "empty.png", "image/png", []byte{})
		req := httptest.NewRequest(http.MethodPost, "/upload?of="+owner, body)
		req.Header.Set("Content-Type", ct)
		w := httptest.NewRecorder()
		deps.router.ServeHTTP(w, req)

		assert.Equal(t, http.StatusBadRequest, w.Code)

		var resp uploadEnvelope
		require.NoError(t, json.Unmarshal(w.Body.Bytes(), &resp))
		assert.Empty(t, resp.Data.Items)
		assert.NotEmpty(t, resp.Data.Errors)
	})

	t.Run("uploads public and protected files", func(t *testing.T) {
		body, ct := newMultipartBody(t, "files", "pub.png", "image/png", validPNG)
		req := httptest.NewRequest(http.MethodPost, "/upload?of="+owner, body)
		req.Header.Set("Content-Type", ct)
		w := httptest.NewRecorder()
		deps.router.ServeHTTP(w, req)

		require.Equal(t, http.StatusOK, w.Code)
		var resp uploadEnvelope
		require.NoError(t, json.Unmarshal(w.Body.Bytes(), &resp))
		assert.True(t, resp.Success)
		require.Len(t, resp.Data.Items, 1)
		assert.False(t, resp.Data.Items[0].Protected)
		assert.Equal(t, owner, resp.Data.Items[0].Owner)
		pubItem := resp.Data.Items[0]
		t.Cleanup(func() { deps.cleanup(pubItem.Id, pubItem.Blob) })

		pBody, pCT := newMultipartBody(t, "file", "secret.png", "image/png", validPNG)
		pReq := httptest.NewRequest(http.MethodPost, "/upload?of="+owner+"&pr=true", pBody)
		pReq.Header.Set("Content-Type", pCT)
		pW := httptest.NewRecorder()
		deps.router.ServeHTTP(pW, pReq)

		require.Equal(t, http.StatusOK, pW.Code)
		var pResp uploadEnvelope
		require.NoError(t, json.Unmarshal(pW.Body.Bytes(), &pResp))
		assert.True(t, pResp.Success)
		require.Len(t, pResp.Data.Items, 1)
		assert.True(t, pResp.Data.Items[0].Protected)
		assert.Equal(t, owner, pResp.Data.Items[0].Owner)
		privItem := pResp.Data.Items[0]
		t.Cleanup(func() { deps.cleanup(privItem.Id, privItem.Blob) })
	})

	t.Run("uploads multiple files concurrently", func(t *testing.T) {
		var buf bytes.Buffer
		mw := multipart.NewWriter(&buf)
		for i, name := range []string{"one.png", "two.png", "three.png"} {
			h := make(textproto.MIMEHeader)
			h.Set("Content-Disposition", fmt.Sprintf(`form-data; name="files"; filename="%s"`, name))
			h.Set("Content-Type", "image/png")
			part, err := mw.CreatePart(h)
			require.NoError(t, err)
			_, err = part.Write(validPNG)
			require.NoError(t, err)
			_ = i
		}
		require.NoError(t, mw.Close())

		req := httptest.NewRequest(http.MethodPost, "/upload?of="+owner, &buf)
		req.Header.Set("Content-Type", mw.FormDataContentType())
		w := httptest.NewRecorder()
		deps.router.ServeHTTP(w, req)

		require.Equal(t, http.StatusOK, w.Code)
		var resp uploadEnvelope
		require.NoError(t, json.Unmarshal(w.Body.Bytes(), &resp))
		assert.True(t, resp.Success)
		require.Len(t, resp.Data.Items, 3)
		for _, item := range resp.Data.Items {
			it := item
			t.Cleanup(func() { deps.cleanup(it.Id, it.Blob) })
		}
	})
}

// Tests list filtering and view redirects for public and protected uploads.
func TestUploadListViewH(t *testing.T) {
	deps := setupServerTest(t)
	owner := uuid.NewString()

	pubMeta, err := fb5.Upload(deps.ctx, deps.db, deps.rdb, fb5.UploadData{
		Metadata:  fb5.Metadata{OriginalName: "view-pub.png", Owner: owner, Protected: false},
		Body:      bytes.NewReader(validPNG),
		SizeBytes: int64(len(validPNG)),
		MIME:      "image/png",
	})
	require.NoError(t, err)
	t.Cleanup(func() { deps.cleanup(pubMeta.Id, pubMeta.Blob) })

	privMeta, err := fb5.Upload(deps.ctx, deps.db, deps.rdb, fb5.UploadData{
		Metadata:  fb5.Metadata{OriginalName: "view-priv.png", Owner: owner, Protected: true},
		Body:      bytes.NewReader(validPNG),
		SizeBytes: int64(len(validPNG)),
		MIME:      "image/png",
	})
	require.NoError(t, err)
	t.Cleanup(func() { deps.cleanup(privMeta.Id, privMeta.Blob) })

	t.Run("ListH filters with pp and of", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, "/list?pp=1&of="+owner, nil)
		w := httptest.NewRecorder()
		deps.router.ServeHTTP(w, req)

		require.Equal(t, http.StatusOK, w.Code)
		var body struct {
			Success bool `json:"success"`
			Data    struct {
				Items []fb5.Metadata `json:"items"`
			} `json:"data"`
		}
		require.NoError(t, json.Unmarshal(w.Body.Bytes(), &body))
		assert.Len(t, body.Data.Items, 2)
	})

	t.Run("ViewH redirects public to CDN and protected to presigned URL", func(t *testing.T) {
		pubReq := httptest.NewRequest(http.MethodGet, "/view?id="+pubMeta.Id, nil)
		pubW := httptest.NewRecorder()
		deps.router.ServeHTTP(pubW, pubReq)
		assert.Equal(t, http.StatusTemporaryRedirect, pubW.Code)
		assert.Contains(t, pubW.Header().Get("Location"), pubMeta.Blob)

		privReq := httptest.NewRequest(http.MethodGet, "/view?id="+privMeta.Id, nil)
		privW := httptest.NewRecorder()
		deps.router.ServeHTTP(privW, privReq)
		assert.Equal(t, http.StatusTemporaryRedirect, privW.Code)
		assert.Contains(t, privW.Header().Get("Location"), "X-Amz-Signature")
	})

	t.Run("ViewH edge cases: missing id and unknown id", func(t *testing.T) {
		wEmpty := httptest.NewRecorder()
		cEmpty, _ := gin.CreateTestContext(wEmpty)
		cEmpty.Request = httptest.NewRequest(http.MethodGet, "/view", nil)
		server.ViewH(cEmpty)
		assert.Equal(t, http.StatusBadRequest, wEmpty.Code)

		wMissing := httptest.NewRecorder()
		cMissing, _ := gin.CreateTestContext(wMissing)
		cMissing.Request = httptest.NewRequest(http.MethodGet, "/view?id="+uuid.NewString(), nil)
		server.ViewH(cMissing)
		assert.Contains(t, []int{http.StatusNotFound, http.StatusBadRequest}, wMissing.Code)
	})
}
