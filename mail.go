package fb5

import (
	"context"
	"errors"
	"fmt"
)

// IssueLink mints a one-time link token; the stored value is the email.
func IssueLink(ctx context.Context, email, kind string) (string, error) {
	email = Norm(email)
	if !ValidEmail(email) {
		return "", errors.New("invalid email")
	}
	res, err := rdb.SetNX(ctx, "auth:cd:"+kind+":"+email, "1", cooldownTTL).Result()
	if err != nil {
		return "", err
	}
	if !res {
		return "", ErrCooldown
	}
	token, err := RandToken(32)
	if err != nil {
		return "", err
	}
	rdb.Set(ctx, "auth:link:"+kind+":"+token, email, codeTTL)

	if PRODUCTION {
		subject := "Your link"
		switch kind {
		case "reset":
			subject = "Password reset"
		case "verify":
			subject = "Verify your email"
		case "login":
			subject = "Your sign-in link"
		}
		if err := sender.SendEmail(ctx, email, subject, "Open: "+LinkURL(kind, token)); err != nil {
			return "", fmt.Errorf("send link: %w", err)
		}
	}
	return token, nil
}

// LinkURL builds the clickable URL for a link token.
func LinkURL(kind, token string) string {
	path := "/shop/confirm"
	switch kind {
	case "reset":
		path = "/reset/confirm"
	case "verify":
		path = "/verify/confirm"
	}
	return clientUrl + path + "?t=" + token
}
