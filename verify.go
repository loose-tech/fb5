package fb5

import (
	"context"
	"crypto/subtle"
	"database/sql"
	"errors"
	"fmt"
	"log/slog"
	"strings"

	"github.com/google/uuid"
	"github.com/redis/go-redis/v9"
)

// RedeemCode verifies and burns a code. One-time, but only consumed on a
// correct guess — wrong guesses don't destroy it.
func RedeemCode(ctx context.Context, email, kind, code string) error {
	key := "auth:code:" + kind + ":" + Norm(email)
	v, err := rdb.Get(ctx, key).Result()
	if err != nil || subtle.ConstantTimeCompare([]byte(v), []byte(Sha256Hex(code))) != 1 {
		slog.Error("failed to reterive the code for")
		return ErrBadCode
	}
	rdb.Del(ctx, key)
	return nil
}

// VerifyByLink marks the identity verified after a verify link click.
func VerifyEmail(ctx context.Context, email, token string) error {
	if err := RedeemCode(ctx, email, "verify", token); err != nil {
		slog.Error("failed to claim code at email verification")
		return err
	}
	res, err := db.ExecContext(ctx,
		`UPDATE auth SET vfy = true, up = now() WHERE email = $1`, email,
	)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return sql.ErrNoRows
	}
	return nil
}

// RESET
type RestPassData struct {
	Email  string
	Id     string
	UsedId string
}

func RestPass(data string) (RestPassData, error) {
	split := strings.Split(data, ":")
	if len(split) != 3 {
		return RestPassData{}, fmt.Errorf("data is not \"%s\" 3 part", data)
	}
	return RestPassData{
		Email:  split[0],
		Id:     split[1],
		UsedId: split[2],
	}, nil
}

// ResetByLink sets a new password after a reset link click.
func PrepareForReset(db DB, rdb redis.Cmdable, ctx context.Context, email string, code string) error {
	id := fmt.Sprintf("reset:%s", uuid.NewString())
	data := fmt.Sprintf("%s:%s:%s", email, code, id)
	if err := rdb.Set(ctx, id, data, 300).Err(); err != nil {
		slog.Error("failed to set data for preapration to rest")
	}
	return nil
}

var (
	ErrInvalidResetID = errors.New("invalid or expired reset id")
	ErrBadResetData   = errors.New("malformed reset payload")
)

func ResetPassword(ctx context.Context, db DB, rdb redis.Cmdable, id, newPassword string, p Argon2Params) error {
	if err := CheckPassword(newPassword); err != nil {
		return err
	}

	raw, err := rdb.Get(ctx, id).Result()
	defer rdb.Del(ctx, id)
	if errors.Is(err, redis.Nil) {
		return ErrInvalidResetID
	}
	if err != nil {
		return fmt.Errorf("read reset token: %w", err)
	}

	resetData, err := RestPass(raw)
	if err != nil {
		return err
	}

	encoded, err := HashPassword(newPassword, p)
	if err != nil {
		return fmt.Errorf("hash password: %w", err)
	}

	_, err = db.ExecContext(ctx, `
		UPDATE auth
		SET hash = $1, up = now()
		WHERE email = $2
	`, encoded, resetData.Email)
	if err != nil {
		return fmt.Errorf("update password hash: %w", err)
	}

	return nil
}
