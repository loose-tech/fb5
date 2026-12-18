package fb5

import (
	"context"
	"database/sql"
	"log"

	"github.com/google/uuid"
)

// Seed inserts the dev identities. Idempotent.
//
//	test@mail.com / Pass1234  — core (email+password)
func Seed(ctx context.Context, db *sql.DB) error {
	if err := seedUser(ctx, db, "test@mail.com", "Pass1234"); err != nil {
		return err
	}
	return nil
}

func seedUser(ctx context.Context, db *sql.DB, email, pass string) error {
	var id string
	err := db.QueryRowContext(ctx, `SELECT id FROM auth WHERE email = $1`, email).Scan(&id)
	if err == nil {
		return nil // already there
	}
	if err != sql.ErrNoRows {
		return err
	}

	hash, err := HashPassword(pass, defaultParams)
	if err != nil {
		return err
	}
	id = uuid.NewString()
	if _, err := db.ExecContext(ctx,
		`INSERT INTO auth (id, email, hash, vfy) VALUES ($1, $2, $3, true)`, id, email, hash,
	); err != nil {
		return err
	}
	if _, err := db.ExecContext(ctx,
		`INSERT INTO accounts (id) VALUES ($1) ON CONFLICT (id) DO NOTHING`, id,
	); err != nil {
		return err
	}
	log.Printf("seed: user %s ready", email)
	return nil
}
