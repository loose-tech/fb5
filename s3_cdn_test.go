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
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func envOr(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}

// 1x1 transparent PNG, valid magic bytes.
var pngBytes = func() []byte {
	raw, err := base64.StdEncoding.DecodeString("iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mP8z8BQDwAEhQGAhKmMIQAAAABJRU5ErkJggg==")
	if err != nil {
		panic(err)
	}
	return raw
}()

var htmlBytes = []byte("<html><body><script>alert(1)</script></body></html>")

// Run: docker compose up -d && FB5_E2E=1 go test ./... -run TestS3CDN
func TestS3CDN(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()

	endpoint := envOr("S3_ENDPOINT", "localhost:9002")
	secure := os.Getenv("S3_SECURE") == "true"
	bucket := envOr("BUCKET_NAME", fb5.BUCKETNAME)
	require.NotEmpty(t, bucket)

	store, err := fb5.NewMinioStore(
		endpoint,
		envOr("S3_ACCESS_KEY", "minioadmin"),
		envOr("S3_SECRET_KEY", "minioadmin123"),
		secure,
	)
	require.NoError(t, err)

	scheme := "http"
	if secure {
		scheme = "https"
	}
	cdnBase := envOr("CDN_BASE_URL", scheme+"://"+endpoint+"/"+bucket)
	if !strings.HasSuffix(cdnBase, "/") {
		cdnBase += "/"
	}

	require.NoError(t, store.EnsureBucket(ctx, bucket))

	if os.Getenv("S3_PUBLIC_READ") == "true" {
		publicReadPolicy := `{
  "Version": "2012-10-17",
  "Statement": [
    {
      "Effect": "Allow",
      "Principal": {"AWS": ["*"]},
      "Action": ["s3:GetObject"],
      "Resource": ["arn:aws:s3:::` + bucket + `/*"]
    }
  ]
}`
		require.NoError(t, store.SetBucketPolicy(ctx, bucket, publicReadPolicy))
	}

	httpClient := &http.Client{Timeout: 15 * time.Second}

	cleanup := func(key string) {
		t.Helper()
		t.Cleanup(func() {
			cCtx, cCancel := context.WithTimeout(context.Background(), 10*time.Second)
			defer cCancel()
			_ = store.Delete(cCtx, bucket, key)
		})
	}

	t.Run("put and fetch from single bucket", func(t *testing.T) {
		key := "e2e/pixel.png"
		cleanup(key)

		require.NoError(t, store.Put(ctx, bucket, key, "image/png", bytes.NewReader(pngBytes), int64(len(pngBytes))))

		rc, err := store.Open(ctx, bucket, key)
		require.NoError(t, err)
		opened, err := io.ReadAll(rc)
		_ = rc.Close()
		require.NoError(t, err)
		assert.Equal(t, pngBytes, opened)

		if os.Getenv("S3_PUBLIC_READ") == "true" {
			res, err := httpClient.Get(cdnBase + key)
			require.NoError(t, err)
			defer res.Body.Close()

			require.Equal(t, http.StatusOK, res.StatusCode)
			body, err := io.ReadAll(res.Body)
			require.NoError(t, err)
			assert.Equal(t, pngBytes, body)
			assert.True(t, strings.HasPrefix(res.Header.Get("Content-Type"), "image/png"))
		}
	})

	t.Run("presigned GET returns attachment header and body", func(t *testing.T) {
		key := "e2e/secret.png"
		cleanup(key)

		require.NoError(t, store.Put(ctx, bucket, key, "image/png", bytes.NewReader(pngBytes), int64(len(pngBytes))))

		signedURL, err := store.PresignGet(ctx, bucket, key, "secret.png", 2*time.Minute)
		require.NoError(t, err)
		require.NotEmpty(t, signedURL)

		assert.Contains(t, signedURL, "X-Amz-Signature")
		assert.Contains(t, signedURL, "response-content-disposition")

		res, err := httpClient.Get(signedURL)
		require.NoError(t, err)
		defer res.Body.Close()

		require.Equal(t, http.StatusOK, res.StatusCode)
		assert.Contains(t, res.Header.Get("Content-Disposition"), "secret.png")
	})

	t.Run("html payload is downloadable via presign and deleted cleanly", func(t *testing.T) {
		key := "e2e/fake.png"
		cleanup(key)

		require.NoError(t, store.Put(ctx, bucket, key, "application/octet-stream", bytes.NewReader(htmlBytes), int64(len(htmlBytes))))

		qURL, err := store.PresignGet(ctx, bucket, key, "fake.png", 2*time.Minute)
		require.NoError(t, err)
		require.NotEmpty(t, qURL)

		res, err := httpClient.Get(qURL)
		require.NoError(t, err)
		defer res.Body.Close()

		require.Equal(t, http.StatusOK, res.StatusCode)
		body, err := io.ReadAll(res.Body)
		require.NoError(t, err)
		assert.Equal(t, htmlBytes, body)

		require.NoError(t, store.Delete(ctx, bucket, key))
		rc, err := store.Open(ctx, bucket, key)
		if assert.Error(t, err) && rc != nil {
			_ = rc.Close()
		}
	})
}
