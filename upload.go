package fb5

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/redis/go-redis/v9"
)

var (
	ErrFileNotFound   = errors.New("file not found")
	ErrFileInsecure   = errors.New("file flagged as insecure")
	ErrAccessDenied   = errors.New("access denied")
	ErrInvalidPayload = errors.New("file failed validation")
)

type State string

const (
	StatePublic    State = "public"
	StateProtected State = "protected"
	StateUser      State = "useronly"
)

type ObjectStore interface {
	Put(ctx context.Context, bucket, key, contentType string, body io.Reader, size int64) error
	PresignGet(ctx context.Context, bucket, key, downloadFilename string, ttl time.Duration) (string, error)
	Open(ctx context.Context, bucket, key string) (io.ReadCloser, error)
	Copy(ctx context.Context, srcBucket, srcKey, dstBucket, dstKey string) error
	Delete(ctx context.Context, bucket, key string) error
}

type RetryPolicy struct {
	MaxAttempts int
	BaseDelay   time.Duration
	Jitter      time.Duration
	Concurrency int
}

func publicCDNURL(blob string) string {
	ep := strings.TrimRight(strings.TrimSpace(os.Getenv("S3_ENDPOINT")), "/")
	if !strings.Contains(ep, "://") {
		ep = "http://" + ep
	}
	return ep + "/" + BUCKETNAME + "/" + strings.TrimLeft(blob, "/")
}

var (
	vaultStore     ObjectStore
	maxSizeBytes   int64 = 20 << 20
	presignTTL           = 15 * time.Minute
	uploadStateTTL       = 24 * time.Hour
	unsafeChars          = regexp.MustCompile(`[^a-zA-Z0-9._ -]+`)
)

func SetStore(store ObjectStore) {
	vaultStore = store
}
func ensureStore(db DB) error {
	if vaultStore == nil {
		return errors.New("fb5 vault not initialized: call fb5.Init")
	}
	if db == nil {
		return errors.New("db is required")
	}
	return nil
}

func uploadKey(uploadID string) string { return "upload:" + uploadID }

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

func mergePolicy(in []RetryPolicy) RetryPolicy {
	cfg := RetryPolicy{
		MaxAttempts: 3,
		BaseDelay:   150 * time.Millisecond,
		Jitter:      75 * time.Millisecond,
		Concurrency: 4,
	}
	if len(in) == 0 {
		return cfg
	}
	p := in[0]
	if p.MaxAttempts > 0 {
		cfg.MaxAttempts = p.MaxAttempts
	}
	if p.BaseDelay > 0 {
		cfg.BaseDelay = p.BaseDelay
	}
	if p.Jitter > 0 {
		cfg.Jitter = p.Jitter
	}
	if p.Concurrency > 0 {
		cfg.Concurrency = p.Concurrency
	}
	return cfg
}

func isAllowedMIME(mime string) bool {
	switch mime {
	case "image/jpeg", "image/png", "image/webp", "application/pdf":
		return true
	default:
		return false
	}
}

type Metadata struct {
	Id           string    `json:"id"`
	Ext          string    `json:"ext"`
	OriginalName string    `json:"originalName"`
	Index        int64     `json:"index"`
	Group        string    `json:"group"`
	Crt          time.Time `json:"crt"`
	// thi sis the name it is saved as
	Blob      string `json:"blob"`
	Protected bool   `json:"protected"`
	User      string `json:"user,omitempty"`
	Owner     string `json:"owner"`
	URL       string `json:"url,omitempty"`
	MIME      string `json:"-"`
	Reason    string `json:"-"`
}

func normalizeMeta(in Metadata, mime string) Metadata {
	out := in
	if out.Id == "" {
		out.Id = uuid.NewString()
	}
	safeName := sanitizeDisplayName(out.OriginalName)
	out.OriginalName = safeName
	if out.Ext == "" {
		out.Ext = fileExt(safeName, mime)
	}
	if out.Blob == "" {
		out.Blob = out.Id + out.Ext
	}
	out.MIME = mime
	out.URL = ""
	return out
}

func (m Metadata) I(ctx context.Context, db DB) error {
	if m.Id == "" {
		m.Id = uuid.NewString()
	}
	mime := m.MIME
	if mime == "" {
		mime = "application/octet-stream"
	}
	_, err := db.ExecContext(ctx, `
	INSERT INTO files (id, owner, userid, name, "blob", ext, mime, protected, g, "index", reason)
	VALUES (
		$1,
		NULLIF($2, '')::uuid,
		NULLIF($3, '')::uuid,
		$4,
		$5,
		$6,
		$7,
		$8,
		NULLIF($9, ''),
		$10,
		COALESCE(NULLIF($11, ''), '')
	)
`,
		m.Id, m.Owner, m.User, m.OriginalName, m.Blob, m.Ext,
		mime, m.Protected, m.Group, m.Index, m.Reason,
	)
	return err
}

func View(ctx context.Context, meta Metadata) (Metadata, error) {
	if vaultStore == nil {
		return meta, errors.New("fb5 vault not initialized")
	}
	// if !meta.Protected {
	// 	meta.URL = publicCDNURL(meta.Blob)
	// 	return meta, nil
	// }

	u, err := vaultStore.PresignGet(ctx, BUCKETNAME, meta.Blob, "", presignTTL)
	if err != nil {
		return meta, err
	}
	meta.URL = u
	return meta, nil
}

type Filter struct {
	Protected bool
	Public    bool
	User      string
	// the owner
	Of     string
	Offset int64
	Limit  int64
}

func List(ctx context.Context, db DB, filter Filter) ([]Metadata, error) {
	if err := ensureStore(db); err != nil {
		return nil, err
	}
	if filter.Limit <= 0 {
		filter.Limit = 100
	}
	if filter.Offset < 0 {
		filter.Offset = 0
	}

	const q = `
			SELECT
			    id::text,
			    COALESCE(owner::text, ''),
			    COALESCE(userid::text, ''),
			    COALESCE(name, ''),
			    COALESCE("blob", ''),
			    COALESCE(ext, ''),
			    COALESCE(mime, ''),
			    COALESCE(g, ''),
			    COALESCE("index", 0),
			    COALESCE(reason, ''),
			    protected,
			    crt
			FROM files
			WHERE ($1 = '' OR owner = NULLIF($1, '')::uuid)
			  AND ($2 = '' OR userid = NULLIF($2, '')::uuid)
			  AND (
			    ($3 = true AND protected = false)
			    OR ($4 = true AND protected = true)
			  )
			ORDER BY crt DESC
			LIMIT $5 OFFSET $6
	`

	rows, err := db.QueryContext(ctx, q,
		filter.Of, filter.User, filter.Public, filter.Protected, filter.Limit, filter.Offset,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := []Metadata{}
	for rows.Next() {
		var m Metadata
		if err := rows.Scan(
			&m.Id, &m.Owner, &m.User, &m.OriginalName, &m.Blob,
			&m.Ext, &m.MIME, &m.Group, &m.Index, &m.Reason, &m.Protected, &m.Crt,
		); err != nil {
			return nil, err
		}
		out = append(out, m)
	}
	return out, rows.Err()
}

func Retrive(id string) (*Metadata, error) {
	var m = &Metadata{}
	const q = `
		SELECT
			id::text,
			COALESCE(owner::text, ''),
			COALESCE(userid::text, ''),
			COALESCE(name, ''),
			COALESCE("blob", ''),
			COALESCE(ext, ''),
			COALESCE(mime, ''),
			COALESCE(g, ''),
			COALESCE("index", 0),
			COALESCE(reason, ''),
			protected,
			crt
		FROM files
		WHERE id = $1::uuid`
	row := db.QueryRow(q, id)
	if err := row.Err(); err != nil {
		slog.Error("failed to query metadata", "err", err)
		return nil, err
	}

	if err := row.Scan(
		&m.Id, &m.Owner, &m.User, &m.OriginalName, &m.Blob,
		&m.Ext, &m.MIME, &m.Group, &m.Index, &m.Reason, &m.Protected, &m.Crt,
	); err != nil {
		return nil, err
	}
	return m, nil
}

// UPLOAD

type UploadData struct {
	Metadata
	Body      io.Reader `json:"-"`
	SizeBytes int64     `json:"size_bytes"`
	MIME      string    `json:"mime"`
}

func Upload(
	ctx context.Context,
	db DB,
	rdb redis.Cmdable,
	item UploadData,
) (Metadata, error) {
	if err := ensureStore(db); err != nil {
		return Metadata{}, err
	}
	if item.Body == nil || item.SizeBytes <= 0 {
		return Metadata{}, ErrInvalidPayload
	}
	if maxSizeBytes > 0 && item.SizeBytes > maxSizeBytes {
		return Metadata{}, fmt.Errorf("%w: %d bytes exceeds max %d", ErrInvalidPayload, item.SizeBytes, maxSizeBytes)
	}

	mime := item.MIME
	if mime == "" {
		mime = "application/octet-stream"
	}
	meta := normalizeMeta(item.Metadata, mime)

	if err := vaultStore.Put(ctx, BUCKETNAME, meta.Blob, mime, item.Body, item.SizeBytes); err != nil {
		slog.Error("failed to save file", "err", err)
		return meta, err
	}
	if err := meta.I(ctx, db); err != nil {
		slog.Error("failed to meta ", "err", err)
		_ = vaultStore.Delete(ctx, BUCKETNAME, meta.Blob)

		return meta, err
	}

	return meta, nil
}
