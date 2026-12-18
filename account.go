package fb5

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"github.com/google/uuid"
	"github.com/shopspring/decimal"
)

var (
	NoAvailableAccountErr = errors.New("No Available accounts")
	ErrInvalidEmail       = errors.New("Invalid Email")
	ErrIvalidPassword     = errors.New("Invalid Password")
)

// account

type Account struct {
	Id   string          `json:"id"`
	Ref  string          `json:"ref"`
	By   *string         `json:"invitedBy"`
	Bday time.Time       `json:"birthdate"`
	Pts  decimal.Decimal `json:"points"`
	Tkts int64           `json:"tickets"`
	Crt  time.Time       `json:"createdAt"`
	Up   *time.Time      `json:"updatedAt"`
}

func NewAccount(id string) (*Account, error) {
	if id == "" {
		id = uuid.NewString()
	}
	ref, err := RandRef()
	if err != nil {
		return nil, err
	}

	return &Account{
		Id:  id,
		Ref: ref,
		Crt: time.Now(),
	}, nil
}

type AccountInfo struct {
	Account
	Refs   int64           `json:"referrals"`
	Emails []string        `json:"referralEmails"`
	Ords   int64           `json:"orders"`
	Earn   decimal.Decimal `json:"earnings"`
}

func (a *Account) I(db DB, ctx context.Context) error {
	if a.Id == "" {
		a.Id = uuid.NewString()
	}
	if a.Ref == "" {
		ref, err := RandRef()
		if err != nil {
			return err
		}
		a.Ref = ref
	}
	q := `INSERT INTO accounts (id, ref, iby, bday, pts, tkts)
	      VALUES ($1, $2, $3, $4, $5, $6)
	      ON CONFLICT (id) DO NOTHING
	      RETURNING crt`
	return db.QueryRowContext(ctx, q, a.Id, a.Ref, a.By, a.Bday, a.Pts, a.Tkts).Scan(&a.Crt)
}

// DeleteAccount permanently removes an identity and its active sessions by user ID.
func DeleteAccount(db *sql.DB, ctx context.Context, userid string) error {
	if userid == "" {
		return sql.ErrNoRows
	}

	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()

	if _, err := tx.ExecContext(ctx, `DELETE FROM sessions WHERE userid = $1`, userid); err != nil {
		return err
	}

	// If your schema does not cascade `accounts` from `auth`, uncomment this:
	// if _, err := tx.ExecContext(ctx, `DELETE FROM accounts WHERE id = $1`, userid); err != nil {
	// 	return err
	// }

	res, err := tx.ExecContext(ctx, `DELETE FROM auth WHERE id = $1`, userid)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return sql.ErrNoRows
	}

	return tx.Commit()
}
