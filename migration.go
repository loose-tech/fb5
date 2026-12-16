package fb5

import (
	"context"
	"database/sql"
	"fmt"
)

// All table definitions live here. Every statement is IF NOT EXISTS.
var migrations = []string{
	`CREATE TABLE IF NOT EXISTS accounts (
		id UUID PRIMARY KEY,
		ref TEXT NOT NULL UNIQUE,
		iby UUID ,
		bday TIMESTAMPTZ,
		pts NUMERIC(12,4) NOT NULL DEFAULT 0,
		tkts BIGINT NOT NULL DEFAULT 0,
		crt TIMESTAMPTZ NOT NULL DEFAULT now(),
		up TIMESTAMPTZ
	)`,
	// local auth: one identity row per user; id doubles as accounts.id binding.
	// hash = argon2id phc (core), sub = google subject, magic = shop email-only
	`CREATE TABLE IF NOT EXISTS auth (
		id UUID PRIMARY KEY,
		email TEXT NOT NULL UNIQUE,
		sub TEXT UNIQUE,
		hash TEXT NOT NULL DEFAULT '',
		magic BOOL NOT NULL DEFAULT false,
		vfy BOOL NOT NULL DEFAULT false,
		crt TIMESTAMPTZ NOT NULL DEFAULT now(),
		up TIMESTAMPTZ
	)`,
	// refresh tokens: id = sha256 hex of the raw token, never stored raw
	`CREATE TABLE IF NOT EXISTS sessions (
		id TEXT PRIMARY KEY,
		userid UUID NOT NULL REFERENCES auth(id),
		expires TIMESTAMPTZ NOT NULL,
		crt TIMESTAMPTZ NOT NULL DEFAULT now()
	)`,
	// admin ed25519 public keys (ssh handshake)
	`CREATE TABLE IF NOT EXISTS keys (
		userid UUID PRIMARY KEY REFERENCES auth(id),
		pub TEXT NOT NULL,
		crt TIMESTAMPTZ NOT NULL DEFAULT now()
	)`,
	// one row per sign-in; raw = sanitized original request data (no passwords)
	`CREATE TABLE IF NOT EXISTS logins (
		id UUID PRIMARY KEY,
		userid UUID NOT NULL REFERENCES auth(id),
		provider TEXT NOT NULL,
		raw JSONB NOT NULL DEFAULT '{}',
		crt TIMESTAMPTZ NOT NULL DEFAULT now()
	)`,
	// upload metadata — name/ext/uploaded date live here; blob = object_key
	`CREATE TABLE IF NOT EXISTS files (
		id UUID PRIMARY KEY,
		owner_id TEXT NOT NULL,
		user_id TEXT NULL,
		display_name TEXT NOT NULL,
		object_key TEXT NOT NULL,
		ext TEXT NOT NULL DEFAULT '',
		mime_type TEXT NOT NULL,
		status TEXT NOT NULL DEFAULT 'pending',
		reason TEXT NOT NULL DEFAULT '',
		state TEXT NOT NULL DEFAULT 'protected',
		crt TIMESTAMPTZ NOT NULL DEFAULT now()
	)`,
	// S3 object tracking — every bucket put lands a row here so routine
	// cleanup can find orphans (rows without a final files row / stuck pending)
	`CREATE TABLE IF NOT EXISTS objects (
		id UUID PRIMARY KEY,
		bucket TEXT NOT NULL,
		object_key TEXT NOT NULL,
		size_bytes BIGINT NOT NULL,
		status TEXT NOT NULL DEFAULT 'pending',
		crt TIMESTAMPTZ NOT NULL DEFAULT now()
	)`,
	`CREATE TABLE IF NOT EXISTS products (
		id UUID PRIMARY KEY,
		sku UUID NOT NULL,
		name TEXT NOT NULL,
		"desc" TEXT,
		price NUMERIC(12,4) NOT NULL,
		commision BIGINT NOT NULL,
		variants UUID[] NOT NULL DEFAULT '{}',
		crt TIMESTAMPTZ NOT NULL DEFAULT now(),
		up TIMESTAMPTZ
	)`,

	`CREATE TABLE IF NOT EXISTS orders (
		id UUID PRIMARY KEY,
		userid UUID references  accounts(id),
		sku UUID NOT NULL,
		status VARCHAR(50) NOT NULL DEFAULT 'pending',
		-- this is the upload id
		proff UUID,
		reason TEXT NOT NULL DEFAULT '',
		price NUMERIC(12,4) NOT NULL,
		commision BIGINT NOT NULL,
		claimed BOOL NOT NULL DEFAULT false,
		crt TIMESTAMPTZ NOT NULL DEFAULT now(),
		up TIMESTAMPTZ
	)`,
}

// RunMigrations creates the initial tables. Idempotent.
func RunMigrations(ctx context.Context, db *sql.DB) error {
	for i, m := range migrations {
		if _, err := db.ExecContext(ctx, m); err != nil {
			return fmt.Errorf("migration %d: %w", i, err)
		}
	}
	return nil
}
