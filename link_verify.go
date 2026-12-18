package fb5

import (
	"context"
	"errors"
	"fmt"
)

// ---------------------------------------------------------------------------
// codes: login (shop) / verify / reset
// ---------------------------------------------------------------------------

// IssueCode mints a one-time code. prod: random 6-digit via Sender.
// non-prod: fixed 123456. 30s cooldown per email+kind. Returns the code so
// dev/tests can echo it.
func IssueCode(ctx context.Context, email, kind string) (string, error) {
	email = Norm(email)
	if !ValidEmail(email) {
		return "", errors.New("invalid email")
	}
	key := "auth:cd:" + kind + ":" + email
	if c, _ := rdb.SetNX(ctx, key, "1", cooldownTTL).Result(); !c {
		return "", ErrCooldown
	}

	code := "123456"
	if PRODUCTION {
		code = RandCode()
		subject := "Your code"
		switch kind {
		case "reset":
			subject = "Password reset code"
		case "verify":
			subject = "Email verification code"
		}
		if err := sender.SendEmail(ctx, email, subject, "Your code: "+code); err != nil {
			return "", fmt.Errorf("send code: %w", err)
		}
	}

	// a.store.set(ctx, "auth:code:"+kind+":"+email, Sha256hex(code), codeTTL)
	return code, nil
}
