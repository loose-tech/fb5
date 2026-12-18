package fb5

import (
	"context"
	"crypto/ed25519"
	"encoding/base64"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"golang.org/x/crypto/ssh"
)

const adminNonceTTL = 30 * time.Second

// PUBKEY holds the backend-configured Ed25519 public key used to verify admin signatures.
var PUBKEY ed25519.PublicKey

// SetAdminPubKey parses and stores the Ed25519 public key in PUBKEY.
func SetAdminPubKey(pubStr string) error {
	pub, err := parsePub(pubStr)
	if err != nil {
		return err
	}
	PUBKEY = pub
	return nil
}

// AdminSign verifies a client-generated UUID nonce (valid for 30s, single-use)
// and checks the Ed25519 signature against PUBKEY.
func AdminSign(ctx context.Context, nonce, sigB64 string) error {
	if len(PUBKEY) != ed25519.PublicKeySize {
		return errors.New("admin public key not configured")
	}

	nonce = strings.TrimSpace(nonce)
	if _, err := uuid.Parse(nonce); err != nil {
		return ErrBadNonce
	}

	sig, err := base64.StdEncoding.DecodeString(strings.TrimSpace(sigB64))
	if err != nil || len(sig) != ed25519.SignatureSize {
		return ErrBadSig
	}

	if !ed25519.Verify(PUBKEY, []byte(nonce), sig) {
		return ErrBadSig
	}
	key := "admin:sig:" + sigB64
	exists, err := rdb.Exists(ctx, key).Result()
	if err != nil {
		return err
	}
	if exists > 0 {
		return ErrUsedSig
	}
	if err := rdb.Set(ctx, key, "1", time.Minute*10).Err(); err != nil {
		return err
	}

	return nil
}

func parsePub(s string) (ed25519.PublicKey, error) {
	s = strings.TrimSpace(s)
	if strings.HasPrefix(s, "ssh-") {
		k, _, _, _, err := ssh.ParseAuthorizedKey([]byte(s))
		if err != nil {
			return nil, fmt.Errorf("parse key: %w", err)
		}
		ck, ok := k.(ssh.CryptoPublicKey)
		if !ok {
			return nil, errors.New("key is not a crypto public key")
		}
		ed, ok := ck.CryptoPublicKey().(ed25519.PublicKey)
		if !ok {
			return nil, errors.New("key is not ed25519")
		}
		return ed, nil
	}
	raw, err := base64.StdEncoding.DecodeString(s)
	if err != nil || len(raw) != ed25519.PublicKeySize {
		return nil, errors.New("pub must be base64 ed25519 (32 bytes) or an ssh-ed25519 authorized_keys line")
	}
	return ed25519.PublicKey(raw), nil
}
