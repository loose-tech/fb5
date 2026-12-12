package fb5

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"io"
	"net/url"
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

func (m *MinioStore) PresignPut(ctx context.Context, bucket, key, contentType string, maxBytes int64, ttl time.Duration) (string, error) {
	// PresignedPutObject does not bind headers; the handler enforces size/MIME on its side.
	u, err := m.client.PresignedPutObject(ctx, bucket, key, ttl)
	if err != nil {
		return "", fmt.Errorf("presign put %s/%s: %w", bucket, key, err)
	}
	return u.String(), nil
}

func (m *MinioStore) PresignGet(ctx context.Context, bucket, key, downloadFilename string, ttl time.Duration) (string, error) {
	reqParams := make(url.Values)
	if downloadFilename != "" {
		reqParams.Set("response-content-disposition", fmt.Sprintf(`attachment; filename="%s"`, downloadFilename))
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

// Upload validates the request, creates a pending FileRecord, and mints a
// short-lived presigned PUT to the quarantine bucket.
func (s *VaultService) Upload(ctx context.Context, req UploadRequest) (UploadTicket, error) {
	if req.OwnerID == "" || req.DeclaredMIME == "" || req.SizeBytes <= 0 {
		return UploadTicket{}, ErrInvalidPayload
	}
	if s.maxSizeBytes > 0 && req.SizeBytes > s.maxSizeBytes {
		return UploadTicket{}, fmt.Errorf("%w: %d bytes exceeds max %d", ErrInvalidPayload, req.SizeBytes, s.maxSizeBytes)
	}
	if !isAllowedMIME(req.DeclaredMIME) {
		return UploadTicket{}, fmt.Errorf("%w: mime type %q not allowed", ErrInvalidPayload, req.DeclaredMIME)
	}

	fileID := randHex(16)
	objectKey := randHex(16) + extForMIME(req.DeclaredMIME)

	rec := FileRecord{
		ID:          fileID,
		OwnerID:     req.OwnerID,
		DisplayName: sanitizeDisplayName(req.DisplayName),
		ObjectKey:   objectKey,
		MIMEType:    req.DeclaredMIME,
		Status:      StatusPending,
		IsPublic:    req.IsPublic,
	}
	if err := s.repo.Create(ctx, rec); err != nil {
		return UploadTicket{}, fmt.Errorf("create file record: %w", err)
	}

	putURL, err := s.store.PresignPut(ctx, s.quarantineBucket, objectKey, req.DeclaredMIME, req.SizeBytes, 10*time.Minute)
	if err != nil {
		return UploadTicket{}, err
	}

	return UploadTicket{
		FileID:    fileID,
		UploadURL: putURL,
		RequiredHeaders: map[string]string{
			"Content-Type":   req.DeclaredMIME,
			"Content-Length": fmt.Sprintf("%d", req.SizeBytes),
		},
		ExpiresAt: time.Now().Add(10 * time.Minute),
	}, nil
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
