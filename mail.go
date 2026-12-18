package fb5

import (
	"context"
	"time"

	"github.com/google/uuid"
)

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

// IssueCode mints a one-time code. prod: random 6-digit via Sender.
// non-prod: fixed 123456. 30s cooldown per email+kind. Returns the code so
// dev/tests can echo it.
func IssueCode(ctx context.Context, code string, keys ...any) error {
	key := Concat2(keys...)
	keyTTL := key + "-ttl"
	if c, _ := rdb.SetNX(ctx, keyTTL, code, time.Second*30).Result(); !c {
		return ErrCooldown
	}

	if _, err := rdb.Set(ctx, key, code, time.Minute*5).Result(); err != nil {
		return err
	}
	return nil
}

func NewCode() string {
	if !PRODUCTION {
		return "00000000-0000-0000-0000-000000000000"
	}
	return uuid.NewString()
}
