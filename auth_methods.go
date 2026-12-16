package fb5

import (
	"context"
	"database/sql"
	"errors"
	"log/slog"
)

// SignUp registers an email+password identity and logs it in.
func (a *Auth) SignUp(ctx context.Context, email, password, ip, ua string) (*AuthData, *SessionTokens, error) {
	email = norm(email)
	if !validEmail(email) {
		return nil, nil, errors.New("invalid email")
	}
	if len(password) < 8 {
		return nil, nil, errors.New("password too short (min 8 chars)")
	}
	hash, err := hashPassword(password, defaultParams)
	if err != nil {
		return nil, nil, err
	}
	ad := &AuthData{Email: email}
	if err := ad.I(a.db, hash, ctx); err != nil {
		return nil, nil, err
	}
	acc, err := NewAccount(ad.Id)
	if err != nil {
		return nil, nil, err
	}
	if err := acc.I(a.db, ctx); err != nil {
		slog.Error("failed to save acc", "err", err)
		return nil, nil, err
	}
	toks, err := a.NewSession(ctx, *ad, "core", ip, ua)
	return ad, toks, err
}

// Login checks email+password and starts a session.
func (a *Auth) Login(ctx context.Context, email, password, ip, ua string) (*AuthData, *SessionTokens, error) {
	ad, hash, err := a.userByEmail(ctx, email)
	if err != nil {
		return nil, nil, ErrBadCreds
	}
	ok, err := verifyPassword(password, hash)
	if err != nil || !ok {
		return nil, nil, ErrBadCreds
	}
	toks, err := a.NewSession(ctx, *ad, "core", ip, ua)
	return ad, toks, err
}

// AddPass sets a password for identities that have none (google/shop).
// Fails if the account already has one.
func (a *Auth) AddPass(ctx context.Context, userid, newPass string) error {
	if len(newPass) < 8 {
		return errors.New("password too short (min 8 chars)")
	}
	var hash string
	err := a.db.QueryRowContext(ctx, `SELECT hash FROM auth WHERE id = $1`, userid).Scan(&hash)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrNoUser
	}
	if err != nil {
		return err
	}
	if hash != "" {
		return ErrHasPass
	}
	nh, err := hashPassword(newPass, defaultParams)
	if err != nil {
		return err
	}
	_, err = a.db.ExecContext(ctx, `UPDATE auth SET hash = $1, up = now() WHERE id = $2`, nh, userid)
	return err
}

// ChangePass swaps the password after checking the old one.
func (a *Auth) ChangePass(ctx context.Context, userid, oldPass, newPass string) error {
	if len(newPass) < 8 {
		return errors.New("password too short (min 8 chars)")
	}
	var hash string
	err := a.db.QueryRowContext(ctx, `SELECT hash FROM auth WHERE id = $1`, userid).Scan(&hash)
	if err != nil {
		return ErrNoUser
	}
	ok, err := verifyPassword(oldPass, hash)
	if err != nil || !ok {
		return ErrBadCreds
	}
	nh, err := hashPassword(newPass, defaultParams)
	if err != nil {
		return err
	}
	_, err = a.db.ExecContext(ctx, `UPDATE auth SET hash = $1, up = now() WHERE id = $2`, nh, userid)
	return err
}
