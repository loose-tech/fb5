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

// uploadDataOnce runs sniff -> quarantine put -> pending metadata -> finalize (clean/insecure)
// against the current Metadata + GlobalInfo + UploadData contract.
func uploadDataOnce(ctx context.Context, global GlobalInfo, item UploadData) (Metadata, error) {
	if err := ensureReady(); err != nil {
		return Metadata{}, err
	}
	if item.Body == nil || item.SizeBytes <= 0 {
		return Metadata{}, ErrInvalidPayload
	}
	if maxSizeBytes > 0 && item.SizeBytes > maxSizeBytes {
		return Metadata{}, fmt.Errorf("%w: %d bytes exceeds max %d", ErrInvalidPayload, item.SizeBytes, maxSizeBytes)
	}

	meta := normalizeMeta(global, item.Meta)
	if meta.Id == "" {
		meta.Id = randHex(16)
	}

	mime := item.MIME
	if mime == "" {
		mime = "application/octet-stream"
	}
	ext := fileExt(meta.OriginalName, mime)
	if meta.Ext == "" {
		meta.Ext = ext
	}
	if meta.Blob == "" {
		meta.Blob = randHex(16) + meta.Ext
	}

	// 1. sniff magic bytes before saving
	header := make([]byte, 512)
	n, _ := io.ReadFull(item.Body, header)
	if n == 0 {
		return meta, ErrInvalidPayload
	}
	detected := http.DetectContentType(header[:n])

	// 2. save to quarantine bucket first
	full := io.MultiReader(bytes.NewReader(header[:n]), item.Body)
	if err := vaultStore.Put(ctx, quarantineBucket, meta.Blob, mime, full, item.SizeBytes); err != nil {
		return meta, err
	}
	if t, ok := vaultRepo.(interface {
		TrackObject(ctx context.Context, bucket, key string, size int64) error
	}); ok {
		_ = t.TrackObject(ctx, quarantineBucket, meta.Blob, item.SizeBytes)
	}

	// 3. create metadata (pending)
	state := StatePublic
	if meta.User != nil && *meta.User != "" {
		state = StateUser
	} else if meta.Protected {
		state = StateProtected
	}

	rec := FileRecord{
		ID:           meta.Id,
		OwnerID:      meta.Owner,
		UserID:       meta.User,
		DisplayName:  meta.OriginalName,
		ObjectKey:    meta.Blob,
		Ext:          meta.Ext,
		MIMEType:     mime,
		Status:       StatusPending,
		State:        state,
		UploadedDate: meta.Crt,
	}
	if err := vaultRepo.Create(ctx, rec); err != nil {
		_ = vaultStore.Delete(ctx, quarantineBucket, meta.Blob)
		return meta, fmt.Errorf("create file record: %w", err)
	}

	// 4. finalize: block unsafe magic bytes, keep in quarantine
	if !isAllowedMIME(detected) {
		reason := fmt.Sprintf("blocked unsafe content type: %s", detected)
		_ = vaultRepo.UpdateStatus(ctx, meta.Id, StatusInsecure, reason)
		return meta, ErrFileInsecure
	}

	// 5. promote clean object to CDN bucket & remove from quarantine
	if err := vaultStore.Copy(ctx, quarantineBucket, meta.Blob, cleanBucket, meta.Blob); err != nil {
		return meta, err
	}
	_ = vaultStore.Delete(ctx, quarantineBucket, meta.Blob)
	_ = vaultRepo.UpdateStatus(ctx, meta.Id, StatusClean, "")

	if state == StatePublic {
		meta.URL = publicCDNURL(meta.Blob)
	}
	return meta, nil
}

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
		panic(fmt.Sprintf("crypto/rand: %v", err))
	}
	return hex.EncodeToString(b)
}
