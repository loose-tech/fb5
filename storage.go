package fb5

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/redis/go-redis/v9"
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

type State string

const (
	StatePublic    State = "public"
	StateProtected State = "protected"
	StateUser      State = "useronly"
)

type FileRecord struct {
	ID           string
	OwnerID      string
	UserID       *string
	DisplayName  string
	ObjectKey    string
	Ext          string
	MIMEType     string
	Status       SecurityStatus
	Reason       string
	State        State
	UploadedDate time.Time
}

type Repo interface {
	Create(ctx context.Context, rec FileRecord) error
	Get(ctx context.Context, fileID string) (FileRecord, error)
	UpdateStatus(ctx context.Context, fileID string, status SecurityStatus, reason string) error
}

type UsageRepo interface {
	MarkUsed(ctx context.Context, fileID string, used bool, ownerRef string) error
}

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

var (
	vaultRepo        Repo
	vaultStore       ObjectStore
	vaultRDB         redis.Cmdable
	quarantineBucket       = "quarantine"
	cleanBucket            = "clean-cdn"
	cdnBaseURL             = "http://localhost:9008/cdn"
	signingSecret          = []byte("dev-secret-change-in-prod")
	maxSizeBytes     int64 = 20 << 20
	presignTTL             = 15 * time.Minute
	uploadStateTTL         = 24 * time.Hour
	unsafeChars            = regexp.MustCompile(`[^a-zA-Z0-9._ -]+`)
)

func Init(repo Repo, store ObjectStore, rdb redis.Cmdable) {
	if repo != nil {
		vaultRepo = repo
	}
	if store != nil {
		vaultStore = store
	}
	if rdb != nil {
		vaultRDB = rdb
	}
}

func ensureReady() error {
	if vaultRepo == nil || vaultStore == nil {
		return errors.New("fb5 vault not initialized: call fb5.Init")
	}
	return nil
}

func uploadKey(uploadID string) string { return "upload:" + uploadID }

func publicCDNURL(objectKey string) string {
	return fmt.Sprintf("%s/%s", strings.TrimRight(cdnBaseURL, "/"), objectKey)
}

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

func finalizeOne(ctx context.Context, rec FileRecord) (SecurityStatus, error) {
	rc, err := vaultStore.Open(ctx, quarantineBucket, rec.ObjectKey)
	if err != nil {
		return "", err
	}
	defer rc.Close()

	header := make([]byte, 512)
	n, _ := io.ReadFull(rc, header)
	detectedMIME := http.DetectContentType(header[:n])

	if !isAllowedMIME(detectedMIME) {
		reason := fmt.Sprintf("blocked unsafe content type: %s", detectedMIME)
		_ = vaultRepo.UpdateStatus(ctx, rec.ID, StatusInsecure, reason)
		return StatusInsecure, nil
	}

	if err := vaultStore.Copy(ctx, quarantineBucket, rec.ObjectKey, cleanBucket, rec.ObjectKey); err != nil {
		return "", err
	}
	_ = vaultStore.Delete(ctx, quarantineBucket, rec.ObjectKey)
	_ = vaultRepo.UpdateStatus(ctx, rec.ID, StatusClean, "")
	return StatusClean, nil
}

type Metadata struct {
	Id           string    `json:"id"`
	Ext          string    `json:"ext"`
	OriginalName string    `json:"originalName"`
	Crt          time.Time `json:"crt"`
	Blob         string    `json:"blob"` // UUID + ext
	Protected    bool      `json:"protected"`
	User         *string   `json:"user,omitempty"`
	Owner        string    `json:"owner"`
	URL          string    `json:"url,omitempty"` // populated only in View()
}

func (m Metadata) I(ctx context.Context, db DB) error {
	const q = `
		INSERT INTO files (
			id, owner_id, user_id, display_name, object_key, ext,
			mime_type, status, state, crt
		) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10)
		ON CONFLICT (id) DO NOTHING
	`
	state := StatePublic
	if m.User != nil && *m.User != "" {
		state = StateUser
	} else if m.Protected {
		state = StateProtected
	}
	_, err := db.ExecContext(ctx, q,
		m.Id, m.Owner, m.User, m.OriginalName, m.Blob, m.Ext,
		"application/octet-stream", StatusPending, state, m.Crt,
	)
	return err
}

type GlobalInfo struct {
	BatchID   string  `json:"batch_id,omitempty"`
	Protected bool    `json:"protected"`
	User      *string `json:"user,omitempty"`
	Owner     string  `json:"owner"`
	Total     int     `json:"total,omitempty"`
}

type UploadData struct {
	Meta      Metadata  `json:"meta"`
	Body      io.Reader `json:"-"`
	SizeBytes int64     `json:"size_bytes"`
	MIME      string    `json:"mime"`
}

type UploadStatus struct {
	UploadID string         `json:"upload_id"`
	Total    int            `json:"total"`
	Done     int            `json:"done"`
	Failed   int            `json:"failed"`
	Percent  int            `json:"percent"`
	Status   SecurityStatus `json:"status"`
	Error    string         `json:"error,omitempty"`
	Files    []Metadata     `json:"files,omitempty"`
}

func StartUpload(ctx context.Context, rdb redis.Cmdable, uploadID string, total int) (UploadStatus, error) {
	if uploadID == "" {
		uploadID = uuid.NewString()
	}
	if total < 0 {
		total = 0
	}
	st := UploadStatus{
		UploadID: uploadID,
		Total:    total,
		Status:   StatusPending,
		Files:    []Metadata{},
	}
	if err := saveUploadStatus(ctx, rdb, st); err != nil {
		return UploadStatus{}, err
	}
	return st, nil
}

func Status(ctx context.Context, rdb redis.Cmdable, uploadID string) (UploadStatus, error) {
	if rdb == nil {
		return UploadStatus{}, errors.New("redis is required")
	}
	raw, err := rdb.Get(ctx, uploadKey(uploadID)).Result()
	if err != nil {
		return UploadStatus{}, err
	}
	var st UploadStatus
	if err := json.Unmarshal([]byte(raw), &st); err != nil {
		return UploadStatus{}, err
	}
	return st, nil
}

func saveUploadStatus(ctx context.Context, rdb redis.Cmdable, st UploadStatus) error {
	if rdb == nil || st.UploadID == "" {
		return nil
	}
	if st.Total > 0 {
		pct := ((st.Done + st.Failed) * 100) / st.Total
		if pct > 100 {
			pct = 100
		}
		st.Percent = pct
	}
	b, err := json.Marshal(st)
	if err != nil {
		return err
	}
	return rdb.Set(ctx, uploadKey(st.UploadID), b, uploadStateTTL).Err()
}

func normalizeMeta(global GlobalInfo, in Metadata) Metadata {
	out := in
	if out.Id == "" {
		out.Id = uuid.NewString()
	}
	safeName := sanitizeDisplayName(out.OriginalName)
	out.OriginalName = safeName
	if out.Ext == "" {
		out.Ext = strings.ToLower(filepath.Ext(safeName))
	}
	if out.Blob == "" {
		out.Blob = out.Id + out.Ext
	}
	if out.Crt.IsZero() {
		out.Crt = time.Now().UTC()
	}
	if out.Owner == "" {
		out.Owner = global.Owner
	}
	if out.User == nil {
		out.User = global.User
	}
	if global.Protected {
		out.Protected = true
	}
	out.URL = ""
	return out
}

func UploadOne(
	ctx context.Context,
	rdb redis.Cmdable,
	uploadID string,
	global GlobalInfo,
	item UploadData,
) (Metadata, error) {
	if err := ensureReady(); err != nil {
		return Metadata{}, err
	}
	if item.Body == nil {
		return Metadata{}, ErrInvalidPayload
	}
	if item.SizeBytes < 0 || (maxSizeBytes > 0 && item.SizeBytes > maxSizeBytes) {
		return Metadata{}, ErrInvalidPayload
	}

	meta := normalizeMeta(global, item.Meta)
	ct := item.MIME
	if ct == "" {
		ct = "application/octet-stream"
	}

	if err := vaultStore.Put(ctx, quarantineBucket, meta.Blob, ct, item.Body, item.SizeBytes); err != nil {
		return meta, err
	}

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
		MIMEType:     ct,
		Status:       StatusPending,
		State:        state,
		UploadedDate: meta.Crt,
	}
	if err := vaultRepo.Create(ctx, rec); err != nil {
		_ = vaultStore.Delete(ctx, quarantineBucket, meta.Blob)
		return meta, err
	}

	status, err := finalizeOne(ctx, rec)
	if err != nil {
		return meta, err
	}
	if status == StatusInsecure {
		return meta, ErrFileInsecure
	}
	if uploadID != "" && rdb != nil {
		st, err := Status(ctx, rdb, uploadID)
		if err == nil {
			st.Done++
			st.Files = append(st.Files, meta)
			if st.Total > 0 && st.Done+st.Failed >= st.Total {
				if st.Failed > 0 {
					st.Status = StatusInsecure
				} else {
					st.Status = StatusClean
				}
			}
			_ = saveUploadStatus(ctx, rdb, st)
		}
	}
	return meta, nil
}

type uploadMeta struct {
	ctx context.Context
	rdb redis.Cmdable
	wg  *sync.WaitGroup
	mu  *sync.Mutex
	idx int
	sem chan struct{}
	d   UploadData
}

func Upload(
	ctx context.Context,
	rdb redis.Cmdable,
	global GlobalInfo,
	items []UploadData,
	policy ...RetryPolicy,
) (UploadStatus, []Metadata) {
	uploadID := global.BatchID
	if uploadID == "" {
		uploadID = uuid.NewString()
	}
	total := global.Total
	if total <= 0 {
		total = len(items)
	}
	st, _ := StartUpload(ctx, rdb, uploadID, total)

	cfg := mergePolicy(policy)
	sem := make(chan struct{}, cfg.Concurrency)
	out := make([]Metadata, len(items))
	var mu sync.Mutex
	var wg sync.WaitGroup

	for i, item := range items {
		wg.Add(1)
		conf := &uploadMeta{
			ctx: ctx,
			rdb: rdb,
			wg:  &wg,
			mu:  &mu,
			idx: i,
			sem: sem,
			d:   item,
		}
		go uploadOne(conf, global, out, &st)
	}
	wg.Wait()
	return st, out
}

func uploadOne(conf *uploadMeta, global GlobalInfo, out []Metadata, st *UploadStatus) {
	defer conf.wg.Done()
	conf.sem <- struct{}{}
	defer func() { <-conf.sem }()

	// Pass "" for uploadID so the batch updates counters once under conf.mu.
	meta, err := UploadOne(conf.ctx, conf.rdb, "", global, conf.d)

	conf.mu.Lock()
	defer conf.mu.Unlock()
	out[conf.idx] = meta
	if err != nil {
		st.Failed++
		st.Error = err.Error()
	} else {
		st.Done++
		st.Files = append(st.Files, meta)
	}
	if st.Total > 0 && st.Done+st.Failed >= st.Total {
		if st.Failed > 0 {
			st.Status = StatusInsecure
		} else {
			st.Status = StatusClean
		}
	}
	_ = saveUploadStatus(conf.ctx, conf.rdb, *st)
}

func Finish(ctx context.Context, fileID string, used bool, ownerRef string) error {
	if err := ensureReady(); err != nil {
		return err
	}
	rec, err := vaultRepo.Get(ctx, fileID)
	if err != nil {
		return err
	}
	if rec.Status == StatusPending {
		if _, err := finalizeOne(ctx, rec); err != nil {
			return err
		}
	}
	if urepo, ok := vaultRepo.(UsageRepo); ok {
		return urepo.MarkUsed(ctx, fileID, used, ownerRef)
	}
	return nil
}

func View(ctx context.Context, items []Metadata) ([]Metadata, map[string]error) {
	out := make([]Metadata, len(items))
	errs := make(map[string]error)

	for i, m := range items {
		rec, err := vaultRepo.Get(ctx, m.Id)
		if err != nil {
			errs[m.Id] = err
			out[i] = m
			continue
		}
		m.OriginalName = rec.DisplayName
		m.Blob = rec.ObjectKey
		m.Ext = rec.Ext
		m.User = rec.UserID
		m.Owner = rec.OwnerID
		m.Crt = rec.UploadedDate
		m.Protected = rec.State != StatePublic

		switch rec.Status {
		case StatusPending:
			errs[m.Id] = ErrFilePending
		case StatusInsecure:
			errs[m.Id] = ErrFileInsecure
		case StatusClean:
			if rec.State == StatePublic {
				m.URL = publicCDNURL(rec.ObjectKey)
			} else {
				u, uerr := vaultStore.PresignGet(ctx, cleanBucket, rec.ObjectKey, "", presignTTL)
				if uerr != nil {
					errs[m.Id] = uerr
				} else {
					m.URL = u
				}
			}
		}
		out[i] = m
	}
	return out, errs
}

type Filter struct {
	Protected bool
	Public    bool
	User      string
	// the owner
	Of string
}

func ScanMetadata(rows *sql.Rows) (Metadata, error) {
	var data Metadata
	return data, nil
}
func List(filter Filter) []Metadata {

}
