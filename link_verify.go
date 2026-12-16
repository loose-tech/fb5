package fb5

import (
	"context"
	"crypto/subtle"
	"errors"
	"fmt"
)

// ---------------------------------------------------------------------------
// codes: login (shop) / verify / reset
// ---------------------------------------------------------------------------

// IssueCode mints a one-time code. prod: random 6-digit via Sender.
// non-prod: fixed 123456. 30s cooldown per email+kind. Returns the code so
// dev/tests can echo it.
func (a *Auth) IssueCode(ctx context.Context, email, kind string) (string, error) {
	email = norm(email)
	if !validEmail(email) {
		return "", errors.New("invalid email")
	}
	key := "auth:cd:" + kind + ":" + email
	if !a.store.setNX(ctx, key, "1", cooldownTTL) {
		return "", ErrCooldown
	}

	code := "123456"
	if a.prod {
		code = randCode()
		subject := "Your code"
		switch kind {
		case "reset":
			subject = "Password reset code"
		case "verify":
			subject = "Email verification code"
		}
		if err := a.sender.SendEmail(ctx, email, subject, "Your code: "+code); err != nil {
			return "", fmt.Errorf("send code: %w", err)
		}
	}

	a.store.set(ctx, "auth:code:"+kind+":"+email, sha256hex(code), codeTTL)
	return code, nil
}

// RedeemCode verifies and burns a code. One-time, but only consumed on a
// correct guess — wrong guesses don't destroy it.
func (a *Auth) RedeemCode(ctx context.Context, email, kind, code string) error {
	key := "auth:code:" + kind + ":" + norm(email)
	v, ok := a.store.get(ctx, key)
	if !ok || subtle.ConstantTimeCompare([]byte(v), []byte(sha256hex(code))) != 1 {
		return ErrBadCode
	}
	a.store.del(ctx, key)
	return nil
}

// IssueLink mints a one-time link token; the stored value is the email.
// prod: the link is mailed via Sender. Same 30s cooldown as codes.
func (a *Auth) IssueLink(ctx context.Context, email, kind string) (string, error) {
	email = norm(email)
	if !validEmail(email) {
		return "", errors.New("invalid email")
	}
	if !a.store.setNX(ctx, "auth:cd:"+kind+":"+email, "1", cooldownTTL) {
		return "", ErrCooldown
	}
	token, err := randToken(32)
	if err != nil {
		return "", err
	}
	a.store.set(ctx, "auth:link:"+kind+":"+token, email, codeTTL)

	if a.prod {
		subject := "Your link"
		switch kind {
		case "reset":
			subject = "Password reset"
		case "verify":
			subject = "Verify your email"
		case "login":
			subject = "Your sign-in link"
		}
		if err := a.sender.SendEmail(ctx, email, subject, "Open: "+a.LinkURL(kind, token)); err != nil {
			return "", fmt.Errorf("send link: %w", err)
		}
	}
	return token, nil
}

// LinkURL builds the clickable URL for a link token.
func (a *Auth) LinkURL(kind, token string) string {
	path := "/shop/confirm"
	switch kind {
	case "reset":
		path = "/reset/confirm"
	case "verify":
		path = "/verify/confirm"
	}
	return a.appURL + path + "?t=" + token
}

// redeemLink consumes a link token and returns the stored email.
func (a *Auth) redeemLink(ctx context.Context, kind, token string) (string, error) {
	key := "auth:link:" + kind + ":" + token
	v, ok := a.store.get(ctx, key)
	if !ok {
		return "", ErrBadCode
	}
	a.store.del(ctx, key)
	return v, nil
}

// VerifyByLink marks the identity verified after a verify link click.
func (a *Auth) VerifyByLink(ctx context.Context, token string) error {
	email, err := a.redeemLink(ctx, "verify", token)
	if err != nil {
		return err
	}
	res, err := a.db.ExecContext(ctx,
		`UPDATE auth SET vfy = true, up = now() WHERE email = $1`, email,
	)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNoUser
	}
	return nil
}

// ResetByLink sets a new password after a reset link click.
func (a *Auth) ResetByLink(ctx context.Context, token, newPass string) error {
	if len(newPass) < 8 {
		return errors.New("password too short (min 8 chars)")
	}
	email, err := a.redeemLink(ctx, "reset", token)
	if err != nil {
		return err
	}
	nh, err := hashPassword(newPass, defaultParams)
	if err != nil {
		return err
	}
	res, err := a.db.ExecContext(ctx,
		`UPDATE auth SET hash = $1, up = now() WHERE email = $2`, nh, email,
	)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNoUser
	}
	return nil
}

// ShopByLink completes a magic sign-in from a clicked link.
func (a *Auth) ShopByLink(ctx context.Context, token, ip, ua string) (*AuthData, *SessionTokens, error) {
	// email, err := a.redeemLink(ctx, "login", token)
	// if err != nil {
	// 	return nil, nil, err
	// }
	// ad, _, err := a.userByEmail(ctx, email)
	// if errors.Is(err, ErrNoUser) {
	// 	id, cerr := a.createUser(ctx, email, "", "", true, true)
	// 	if cerr != nil {
	// 		return nil, nil, cerr
	// 	}
	// 	ad = &AuthData{ID: id, Email: email, Magic: true}
	// } else if err != nil {
	// 	return nil, nil, err
	// }
	// toks, err := a.NewSession(ctx, *ad, "shop", ip, ua)
	// return ad, toks, err
	return nil, nil, nil
}

// Reset sets a new password after a reset code.
func (a *Auth) Reset(ctx context.Context, email, code, newPass string) error {
	if len(newPass) < 8 {
		return errors.New("password too short (min 8 chars)")
	}
	if err := a.RedeemCode(ctx, email, "reset", code); err != nil {
		return err
	}
	nh, err := hashPassword(newPass, defaultParams)
	if err != nil {
		return err
	}
	res, err := a.db.ExecContext(ctx,
		`UPDATE auth SET hash = $1, up = now() WHERE email = $2`, nh, norm(email),
	)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNoUser
	}
	return nil
}
