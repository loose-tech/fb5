package fb5

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"path/filepath"
	"strings"
	"time"

	"github.com/minio/minio-go/v7"
	"github.com/minio/minio-go/v7/pkg/credentials"
)

// MinioStore implements ObjectStore against an S3-compatible endpoint (minio, AWS, etc.).
type MinioStore struct {
	client *minio.Client
}

func NewMinioStore(endpoint, accessKey, secretKey string, secure bool) (*MinioStore, error) {
	client, err := minio.New(endpoint, &minio.Options{
		Creds:  credentials.NewStaticV4(accessKey, secretKey, ""),
		Secure: secure,
	})
	if err != nil {
		return nil, fmt.Errorf("minio client: %w", err)
	}
	return &MinioStore{client: client}, nil
}

// EnsureBucket creates the bucket if it does not exist. Not part of ObjectStore.
func (m *MinioStore) EnsureBucket(ctx context.Context, bucket string) error {
	ok, err := m.client.BucketExists(ctx, bucket)
	if err != nil {
		return fmt.Errorf("bucket exists check %s: %w", bucket, err)
	}
	if ok {
		return nil
	}
	if err := m.client.MakeBucket(ctx, bucket, minio.MakeBucketOptions{}); err != nil {
		return fmt.Errorf("make bucket %s: %w", bucket, err)
	}
	return nil
}

// SetBucketPolicy applies a raw S3 bucket policy JSON document. Not part of ObjectStore.
func (m *MinioStore) SetBucketPolicy(ctx context.Context, bucket, policy string) error {
	if err := m.client.SetBucketPolicy(ctx, bucket, policy); err != nil {
		return fmt.Errorf("set bucket policy %s: %w", bucket, err)
	}
	return nil
}

func (m *MinioStore) Put(ctx context.Context, bucket, key, contentType string, body io.Reader, size int64) error {
	_, err := m.client.PutObject(ctx, bucket, key, body, size, minio.PutObjectOptions{ContentType: contentType})
	if err != nil {
		return fmt.Errorf("put %s/%s: %w", bucket, key, err)
	}
	return nil
}

func (m *MinioStore) PresignPut(ctx context.Context, bucket, key, contentType string, maxBytes int64, ttl time.Duration) (string, error) {
	// PresignedPutObject does not bind headers; the handler enforces size/MIME on its side.
	u, err := m.client.PresignedPutObject(ctx, bucket, key, ttl)
	if err != nil {
		return "", fmt.Errorf("presign put %s/%s: %w", bucket, key, err)
	}
	return u.String(), nil
}

// In MinioStore.PresignGet (or add a disposition parameter / helper):
func (m *MinioStore) PresignGet(ctx context.Context, bucket, key, downloadFilename string, ttl time.Duration) (string, error) {
	reqParams := make(url.Values)
	if downloadFilename != "" {
		reqParams.Set("response-content-disposition", fmt.Sprintf(`attachment; filename="%s"`, downloadFilename))
	} else {
		reqParams.Set("response-content-disposition", "inline")
	}
	u, err := m.client.PresignedGetObject(ctx, bucket, key, ttl, reqParams)
	if err != nil {
		return "", fmt.Errorf("presign get %s/%s: %w", bucket, key, err)
	}
	return u.String(), nil
}

func (m *MinioStore) Open(ctx context.Context, bucket, key string) (io.ReadCloser, error) {
	// minio-go GetObject is lazy: a missing object errors on first Read, not at open.
	// StatObject first so callers get a fast, honest error.
	if _, err := m.client.StatObject(ctx, bucket, key, minio.StatObjectOptions{}); err != nil {
		return nil, fmt.Errorf("open %s/%s: %w", bucket, key, err)
	}
	obj, err := m.client.GetObject(ctx, bucket, key, minio.GetObjectOptions{})
	if err != nil {
		return nil, fmt.Errorf("open %s/%s: %w", bucket, key, err)
	}
	return obj, nil
}

func (m *MinioStore) Copy(ctx context.Context, srcBucket, srcKey, dstBucket, dstKey string) error {
	_, err := m.client.CopyObject(ctx,
		minio.CopyDestOptions{Bucket: dstBucket, Object: dstKey},
		minio.CopySrcOptions{Bucket: srcBucket, Object: srcKey},
	)
	if err != nil {
		return fmt.Errorf("copy %s/%s -> %s/%s: %w", srcBucket, srcKey, dstBucket, dstKey, err)
	}
	return nil
}

func (m *MinioStore) Delete(ctx context.Context, bucket, key string) error {
	if err := m.client.RemoveObject(ctx, bucket, key, minio.RemoveObjectOptions{}); err != nil {
		return fmt.Errorf("delete %s/%s: %w", bucket, key, err)
	}
	return nil
}

type VaultServiceConfig struct {
	Repo             Repo
	Store            ObjectStore
	QuarantineBucket string
	CleanBucket      string
	CDNBaseURL       string
	SigningSecret    []byte
	MaxSizeBytes     int64 // 0 = unlimited
}

func NewVaultService(cfg VaultServiceConfig) *VaultService {
	return &VaultService{
		repo:             cfg.Repo,
		store:            cfg.Store,
		quarantineBucket: cfg.QuarantineBucket,
		cleanBucket:      cfg.CleanBucket,
		cdnBaseURL:       cfg.CDNBaseURL,
		signingSecret:    cfg.SigningSecret,
		maxSizeBytes:     cfg.MaxSizeBytes,
	}
}

// Upload is the whole saveFile flow:
//
//	sniff -> S3 put (quarantine) -> create metadata (pending) ->
//	finalize update (clean -> CDN / insecure -> quarantine)
//
// Metadata rows stuck in StatusPending + orphaned quarantine objects are
// what routine cleanup looks for.
func (s *VaultService) Upload(ctx context.Context, req UploadRequest) (ViewResult, error) {
	if req.Body == nil || req.OwnerID == "" || req.DeclaredMIME == "" || req.SizeBytes <= 0 {
		return ViewResult{}, ErrInvalidPayload
	}
	if s.maxSizeBytes > 0 && req.SizeBytes > s.maxSizeBytes {
		return ViewResult{}, fmt.Errorf("%w: %d bytes exceeds max %d", ErrInvalidPayload, req.SizeBytes, s.maxSizeBytes)
	}
	if !isAllowedMIME(req.DeclaredMIME) {
		return ViewResult{}, fmt.Errorf("%w: mime type %q not allowed", ErrInvalidPayload, req.DeclaredMIME)
	}

	if req.State == "" {
		req.State = StateProtected
	}

	fileID := randHex(16)
	ext := fileExt(req.DisplayName, req.DeclaredMIME)
	objectKey := randHex(16) + ext // Blob: the name it's saved with
	display := strings.TrimSpace(req.DisplayName)
	if display == "" {
		display = "untitled"
	}

	// 1. sniff magic bytes before saving
	header := make([]byte, 512)
	n, _ := io.ReadFull(req.Body, header)
	if n == 0 {
		return ViewResult{}, ErrInvalidPayload
	}
	detected := http.DetectContentType(header[:n])

	// 2. save to S3 first (quarantine)
	full := io.MultiReader(bytes.NewReader(header[:n]), req.Body)
	if err := s.store.Put(ctx, s.quarantineBucket, objectKey, req.DeclaredMIME, full, req.SizeBytes); err != nil {
		return ViewResult{}, err
	}
	if t, ok := s.repo.(interface {
		TrackObject(ctx context.Context, bucket, key string, size int64) error
	}); ok {
		_ = t.TrackObject(ctx, s.quarantineBucket, objectKey, req.SizeBytes)
	}

	// 3. create metadata — temporary finality
	rec := FileRecord{
		ID:          fileID,
		OwnerID:     req.OwnerID,
		UserID:      req.User,
		DisplayName: display,
		ObjectKey:   objectKey,
		Ext:         ext,
		MIMEType:    req.DeclaredMIME,
		Status:      StatusPending,
		State:       req.State,
	}
	if err := s.repo.Create(ctx, rec); err != nil {
		_ = s.store.Delete(ctx, s.quarantineBucket, objectKey)
		return ViewResult{}, fmt.Errorf("create file record: %w", err)
	}

	// 4. finalize update
	if !isAllowedMIME(detected) {
		reason := fmt.Sprintf("blocked unsafe content type: %s", detected)
		_ = s.repo.UpdateStatus(ctx, fileID, StatusInsecure, reason)
		url, err := s.store.PresignGet(ctx, s.quarantineBucket, objectKey, sanitizeDisplayName(display), 2*time.Minute)
		if err != nil {
			return ViewResult{}, err
		}
		return ViewResult{
			FileID:      fileID,
			DisplayName: display,
			Status:      StatusInsecure,
			URL:         url,
			Warning:     "UNVERIFIED/INSECURE FILE: Forced attachment download only. Do not execute.",
			Headers: map[string]string{
				"Content-Disposition":     fmt.Sprintf(`attachment; filename="%s"`, sanitizeDisplayName(display)),
				"X-Content-Type-Options":  "nosniff",
				"Content-Security-Policy": "default-src 'none'; sandbox",
				"Cache-Control":           "no-store",
			},
		}, nil
	}

	if err := s.store.Copy(ctx, s.quarantineBucket, objectKey, s.cleanBucket, objectKey); err != nil {
		return ViewResult{}, err
	}
	_ = s.store.Delete(ctx, s.quarantineBucket, objectKey)
	_ = s.repo.UpdateStatus(ctx, fileID, StatusClean, "")

	return s.View(ctx, fileID, ViewOptions{ViewerID: req.OwnerID})
}

// fileExt prefers the original name's extension, falls back to the mime.
func fileExt(name, mime string) string {
	if e := strings.ToLower(filepath.Ext(name)); e != "" && len(e) <= 10 {
		return e
	}
	return extForMIME(mime)
}

func extForMIME(mime string) string {
	switch mime {
	case "image/jpeg":
		return ".jpg"
	case "image/png":
		return ".png"
	case "image/webp":
		return ".webp"
	case "application/pdf":
		return ".pdf"
	default:
		return ""
	}
}

func randHex(n int) string {
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		panic(fmt.Sprintf("crypto/rand: %v", err)) // never happens on supported platforms
	}
	return hex.EncodeToString(b)
}
