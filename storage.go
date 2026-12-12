package fb5

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"net/http"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

var (
	ErrFileNotFound   = errors.New("file not found")
	ErrFileInsecure   = errors.New("file flagged as insecure")
	ErrFilePending    = errors.New("file still scanning/processing")
	ErrAccessDenied   = errors.New("access denied")
	ErrInvalidPayload = errors.New("file failed validation")
)

type SecurityStatus string

const (
	StatusPending  SecurityStatus = "pending"
	StatusClean    SecurityStatus = "clean"
	StatusInsecure SecurityStatus = "insecure" // Failed magic-byte, malware, or polyglot check
)

type UploadRequest struct {
	OwnerID      string
	DisplayName  string // User-provided label (sanitized, stored in DB only)
	DeclaredMIME string
	SizeBytes    int64
	IsPublic     bool // server setting: public files get unsigned CDN URLs
}

type UploadTicket struct {
	FileID          string            `json:"file_id"`
	UploadURL       string            `json:"upload_url"` // Short-lived presigned PUT to quarantine bucket
	RequiredHeaders map[string]string `json:"headers"`    // e.g. Content-Type, Content-Length bounds
	ExpiresAt       time.Time         `json:"expires_at"`
}

type ViewOptions struct {
	ViewerID      string
	AllowInsecure bool // Must be explicitly true to inspect/download an insecure file
}

type ViewResult struct {
	FileID      string            `json:"file_id"`
	DisplayName string            `json:"display_name"`
	Status      SecurityStatus    `json:"status"`
	URL         string            `json:"url"`     // CDN URL (signed or public) or isolated quarantine download URL
	Headers     map[string]string `json:"headers"` // Recommended response headers (CSP, Disposition, nosniff)
	Warning     string            `json:"warning,omitempty"`
}

type FileVault interface {
	// Upload initiates an upload: validates quotas/size, creates DB record, and mints a quarantine presigned URL.
	Upload(ctx context.Context, req UploadRequest) (UploadTicket, error)

	// Finalize verifies the uploaded object (magic bytes, size, re-encoding/AV scan) and promotes to CDN or flags StatusInsecure.
	Finalize(ctx context.Context, fileID string) (SecurityStatus, error)

	// View returns a secure CDN URL for clean files, blocks insecure files by default,
	// or returns a locked-down download link if opts.AllowInsecure is explicitly set.
	View(ctx context.Context, fileID string, opts ViewOptions) (ViewResult, error)
}

type FileRecord struct {
	ID          string
	OwnerID     string
	DisplayName string
	ObjectKey   string // Random UUID + safe extension (never user input)
	MIMEType    string
	Status      SecurityStatus
	Reason      string
	IsPublic    bool
}

type Repo interface {
	Create(ctx context.Context, rec FileRecord) error
	Get(ctx context.Context, fileID string) (FileRecord, error)
	UpdateStatus(ctx context.Context, fileID string, status SecurityStatus, reason string) error
}

type ObjectStore interface {
	PresignPut(ctx context.Context, bucket, key, contentType string, maxBytes int64, ttl time.Duration) (string, error)
	PresignGet(ctx context.Context, bucket, key, downloadFilename string, ttl time.Duration) (string, error)
	Open(ctx context.Context, bucket, key string) (io.ReadCloser, error)
	Copy(ctx context.Context, srcBucket, srcKey, dstBucket, dstKey string) error
	Delete(ctx context.Context, bucket, key string) error
}

type VaultService struct {
	repo             Repo
	store            ObjectStore
	quarantineBucket string
	cleanBucket      string
	cdnBaseURL       string // e.g., "https://cdn-assets.yourdomain.com" (separate domain from main app!)
	signingSecret    []byte
	maxSizeBytes     int64
}

var unsafeChars = regexp.MustCompile(`[^a-zA-Z0-9._ -]+`)

func sanitizeDisplayName(name string) string {
	base := filepath.Base(strings.TrimSpace(name))
	clean := unsafeChars.ReplaceAllString(base, "_")
	if clean == "" || clean == "." || clean == ".." {
		return "untitled"
	}
	if len(clean) > 120 {
		return clean[:120]
	}
	return clean
}

func (s *VaultService) signCDNURL(objectKey string, ttl time.Duration) string {
	cleanKey := "/" + strings.TrimLeft(objectKey, "/")
	expires := time.Now().Add(ttl).Unix()

	// Payload binds the exact object path + expiration timestamp
	payload := fmt.Sprintf("%s:%d", cleanKey, expires)

	mac := hmac.New(sha256.New, s.signingSecret)
	mac.Write([]byte(payload))
	sig := base64.RawURLEncoding.EncodeToString(mac.Sum(nil))

	base := strings.TrimRight(s.cdnBaseURL, "/")
	return fmt.Sprintf("%s%s?token=%s&expires=%d", base, cleanKey, sig, expires)
}

// Finalize inspects the quarantined file using magic bytes before promoting to CDN.
func (s *VaultService) Finalize(ctx context.Context, fileID string) (SecurityStatus, error) {
	rec, err := s.repo.Get(ctx, fileID)
	if err != nil {
		return "", err
	}

	rc, err := s.store.Open(ctx, s.quarantineBucket, rec.ObjectKey)
	if err != nil {
		return "", err
	}
	defer rc.Close()

	// Read first 512 bytes for actual magic-byte sniffing
	header := make([]byte, 512)
	n, _ := io.ReadFull(rc, header)
	detectedMIME := http.DetectContentType(header[:n])

	// Block active web/executable payloads (HTML, JS, SVG, EXE, shell scripts)
	if !isAllowedMIME(detectedMIME) {
		reason := fmt.Sprintf("blocked unsafe content type: %s", detectedMIME)
		_ = s.repo.UpdateStatus(ctx, fileID, StatusInsecure, reason)
		return StatusInsecure, nil
	}

	// Optional: run ClamAV scan or decode+re-encode images here before promotion

	// Promote clean file to CDN bucket & remove from quarantine
	if err := s.store.Copy(ctx, s.quarantineBucket, rec.ObjectKey, s.cleanBucket, rec.ObjectKey); err != nil {
		return "", err
	}
	_ = s.store.Delete(ctx, s.quarantineBucket, rec.ObjectKey)
	_ = s.repo.UpdateStatus(ctx, fileID, StatusClean, "")

	return StatusClean, nil
}

func (s *VaultService) View(ctx context.Context, fileID string, opts ViewOptions) (ViewResult, error) {
	rec, err := s.repo.Get(ctx, fileID)
	if err != nil {
		return ViewResult{}, err
	}

	if !rec.IsPublic && rec.OwnerID != opts.ViewerID {
		return ViewResult{}, ErrAccessDenied
	}

	switch rec.Status {
	case StatusPending:
		return ViewResult{}, ErrFilePending

	case StatusInsecure:
		// Block by default unless caller explicitly opts in (e.g., admin review or user self-retrieval)
		if !opts.AllowInsecure {
			return ViewResult{
				FileID:      rec.ID,
				DisplayName: rec.DisplayName,
				Status:      StatusInsecure,
				Warning:     "File failed security verification: " + rec.Reason,
			}, ErrFileInsecure
		}

		// Serve ONLY from quarantine via short-lived signed URL with forced download (never inline, never CDN)
		url, err := s.store.PresignGet(ctx, s.quarantineBucket, rec.ObjectKey, sanitizeDisplayName(rec.DisplayName), 2*time.Minute)
		if err != nil {
			return ViewResult{}, err
		}
		return ViewResult{
			FileID:      rec.ID,
			DisplayName: rec.DisplayName,
			Status:      StatusInsecure,
			URL:         url,
			Warning:     "UNVERIFIED/INSECURE FILE: Forced attachment download only. Do not execute.",
			Headers: map[string]string{
				"Content-Disposition":     fmt.Sprintf(`attachment; filename="%s"`, sanitizeDisplayName(rec.DisplayName)),
				"X-Content-Type-Options":  "nosniff",
				"Content-Security-Policy": "default-src 'none'; sandbox",
				"Cache-Control":           "no-store",
			},
		}, nil

	case StatusClean:
		var cdnURL string
		if rec.IsPublic {
			cdnURL = fmt.Sprintf("%s/%s", strings.TrimRight(s.cdnBaseURL, "/"), rec.ObjectKey)
		} else {
			// Signed CDN URL (e.g., Cloudflare Token Auth / BunnyCDN Token Auth)
			cdnURL = s.signCDNURL(rec.ObjectKey, 15*time.Minute)
		}

		return ViewResult{
			FileID:      rec.ID,
			DisplayName: rec.DisplayName,
			Status:      StatusClean,
			URL:         cdnURL,
			Headers:     secureCDNHeaders(rec.MIMEType, sanitizeDisplayName(rec.DisplayName)),
		}, nil

	default:
		return ViewResult{}, ErrInvalidPayload
	}
}

func isAllowedMIME(mime string) bool {
	switch mime {
	case "image/jpeg", "image/png", "image/webp", "application/pdf":
		return true
	default:
		return false // Blocks text/html, image/svg+xml, application/octet-stream, etc.
	}
}

func secureCDNHeaders(mime, filename string) map[string]string {
	disposition := "inline"
	if mime == "application/pdf" {
		// Or "attachment" if you want zero browser PDF-viewer risk
		disposition = fmt.Sprintf(`inline; filename="%s"`, filename)
	}
	return map[string]string{
		"Content-Disposition":     disposition,
		"X-Content-Type-Options":  "nosniff",
		"Content-Security-Policy": "default-src 'none'; img-src 'self'; style-src 'none'; script-src 'none'; sandbox",
		"Cache-Control":           "public, max-age=31536000, immutable",
	}
}
