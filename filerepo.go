package fb5

import (
	"context"
	"database/sql"
	"fmt"
)

// SQLRepo persists FileRecord metadata in postgres (the `files` table from
// migration.go). Objects themselves live in the S3-compatible store.
type SQLRepo struct {
	db *sql.DB
}

func NewSQLRepo(db *sql.DB) *SQLRepo { return &SQLRepo{db: db} }

const fileCols = `id, owner_id, user_id, display_name, object_key, ext, mime_type, status, reason, state, crt`

func (r *SQLRepo) Create(ctx context.Context, rec FileRecord) error {
	_, err := r.db.ExecContext(ctx,
		`INSERT INTO files (`+fileCols+`) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, now())`,
		rec.ID, rec.OwnerID, rec.UserID, rec.DisplayName, rec.ObjectKey,
		rec.Ext, rec.MIMEType, rec.Status, rec.Reason, rec.State,
	)
	if err != nil {
		return fmt.Errorf("create file record: %w", err)
	}
	return nil
}

func (r *SQLRepo) Get(ctx context.Context, fileID string) (FileRecord, error) {
	row := r.db.QueryRowContext(ctx, `SELECT `+fileCols+` FROM files WHERE id = $1`, fileID)
	rec, err := scanFile(row)
	if err == sql.ErrNoRows {
		return FileRecord{}, ErrFileNotFound
	}
	if err != nil {
		return FileRecord{}, fmt.Errorf("get file record: %w", err)
	}
	return rec, nil
}

func (r *SQLRepo) UpdateStatus(ctx context.Context, fileID string, status SecurityStatus, reason string) error {
	_, err := r.db.ExecContext(ctx,
		`UPDATE files SET status = $2, reason = $3 WHERE id = $1`, fileID, status, reason)
	if err != nil {
		return fmt.Errorf("update file status: %w", err)
	}
	return nil
}

// TrackObject records a bucket put in the `objects` table so cleanup can
// find orphaned objects.
func (r *SQLRepo) TrackObject(ctx context.Context, bucket, key string, size int64) error {
	_, err := r.db.ExecContext(ctx,
		`INSERT INTO objects (id, bucket, object_key, size_bytes, status)
		 VALUES ($1, $2, $3, $4, 'pending')`,
		randHex(16), bucket, key, size)
	if err != nil {
		return fmt.Errorf("track object: %w", err)
	}
	return nil
}

// View queries — only finalized (clean) files are visible; pending rows are
// temporary metadata awaiting finalization / routine cleanup.

// ListPublic: state = public. No auth needed.
func (r *SQLRepo) ListPublic(ctx context.Context) ([]FileRecord, error) {
	return r.query(ctx, `SELECT `+fileCols+`
		FROM files WHERE status = 'clean' AND state = 'public'
		ORDER BY crt DESC`)
}

// ListProtected: everything protected, incl. user-bound. Caller must be logged in.
func (r *SQLRepo) ListProtected(ctx context.Context) ([]FileRecord, error) {
	return r.query(ctx, `SELECT `+fileCols+`
		FROM files WHERE status = 'clean' AND state IN ('protected','useronly')
		ORDER BY crt DESC`)
}

// ListByUser: files with state = useronly bound to an account.
func (r *SQLRepo) ListByUser(ctx context.Context, userID string) ([]FileRecord, error) {
	return r.query(ctx, `SELECT `+fileCols+`
		FROM files WHERE status = 'clean' AND state = 'useronly' AND user_id = $1
		ORDER BY crt DESC`, userID)
}

// List returns every row regardless of status (cleanup/debug).
func (r *SQLRepo) List(ctx context.Context) ([]FileRecord, error) {
	return r.query(ctx, `SELECT `+fileCols+` FROM files ORDER BY crt DESC`)
}

func (r *SQLRepo) query(ctx context.Context, q string, args ...any) ([]FileRecord, error) {
	rows, err := r.db.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, fmt.Errorf("query files: %w", err)
	}
	defer rows.Close()

	out := []FileRecord{}
	for rows.Next() {
		rec, err := scanFile(rows)
		if err != nil {
			return nil, fmt.Errorf("scan file record: %w", err)
		}
		out = append(out, rec)
	}
	return out, rows.Err()
}

type scanner interface{ Scan(dest ...any) error }

func scanFile(s scanner) (FileRecord, error) {
	var rec FileRecord
	err := s.Scan(&rec.ID, &rec.OwnerID, &rec.UserID, &rec.DisplayName,
		&rec.ObjectKey, &rec.Ext, &rec.MIMEType, &rec.Status, &rec.Reason,
		&rec.State, &rec.UploadedDate)
	return rec, err
}

// ListByState returns finalized (clean) files matching state, optionally
// filtered by userID for useronly records.
func (r *SQLRepo) ListByState(ctx context.Context, state State, userID *string) ([]FileRecord, error) {
	switch state {
	case StatePublic:
		return r.ListPublic(ctx)
	case StateProtected:
		return r.ListProtected(ctx)
	case StateUser:
		if userID == nil || *userID == "" {
			return nil, ErrAccessDenied
		}
		return r.query(ctx, `SELECT `+fileCols+`
			FROM files
			WHERE status = 'clean' AND state = 'useronly' AND (user_id = $1 OR owner_id = $1)
			ORDER BY crt DESC`, *userID)
	default:
		return nil, fmt.Errorf("unsupported state %q: %w", state, ErrInvalidPayload)
	}
}
