package fb5

import (
	"context"
	"crypto/rsa"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math/big"
	"net/http"
	"net/url"
	"time"

	"github.com/golang-jwt/jwt/v5"
)

// ---------------------------------------------------------------------------
// google oauth (linked to password identity by email)
// ---------------------------------------------------------------------------

func (a *Auth) GoogleURL(state string) (string, error) {
	if !a.GoogleEnabled() {
		return "", errors.New("google auth not configured (need GOOGLE_CLIENT_Id, GOOGLE_CLIENT_SECRET, GOOGLE_REDIRECT_URI)")
	}
	q := url.Values{}
	q.Set("client_id", a.googleId)
	q.Set("redirect_uri", a.googleRedir)
	q.Set("response_type", "code")
	q.Set("scope", "openid email profile")
	q.Set("state", state)
	return "https://accounts.google.com/o/oauth2/v2/auth?" + q.Encode(), nil
}

type googleIdClaims struct {
	Iss           string `json:"iss"`
	Aud           string `json:"aud"`
	Sub           string `json:"sub"`
	Email         string `json:"email"`
	EmailVerified bool   `json:"email_verified"`
	jwt.RegisteredClaims
}

// googleJWKS fetches (cached 1h) Google's signing keys.
func (a *Auth) googleJWKS(ctx context.Context) (map[string]any, error) {
	a.gmu.Lock()
	defer a.gmu.Unlock()
	if len(a.gkeys) > 0 && time.Since(a.gkeysAt) < time.Hour {
		return a.gkeys, nil
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodGet,
		"https://www.googleapis.com/oauth2/v3/certs", nil)
	if err != nil {
		return nil, err
	}
	resp, err := a.http.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("google jwks: %s", resp.Status)
	}

	var jwks struct {
		Keys []struct {
			Kid string `json:"kid"`
			Kty string `json:"kty"`
			N   string `json:"n"`
			E   string `json:"e"`
		} `json:"keys"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&jwks); err != nil {
		return nil, fmt.Errorf("google jwks: decode: %w", err)
	}

	keys := make(map[string]any, len(jwks.Keys))
	for _, k := range jwks.Keys {
		if k.Kty != "RSA" || k.N == "" || k.E == "" {
			continue
		}
		nb, err := base64.RawURLEncoding.DecodeString(k.N)
		if err != nil {
			continue
		}
		eb, err := base64.RawURLEncoding.DecodeString(k.E)
		if err != nil {
			continue
		}
		e := 0
		for _, b := range eb {
			e = e<<8 + int(b)
		}
		keys[k.Kid] = &rsa.PublicKey{N: new(big.Int).SetBytes(nb), E: e}
	}
	if len(keys) == 0 {
		return nil, errors.New("google jwks: no RSA keys")
	}
	a.gkeys = keys
	a.gkeysAt = time.Now()
	return keys, nil
}

// verifyGoogleId checks an id_token's signature and claims.
func (a *Auth) verifyGoogleId(ctx context.Context, idToken string) (*googleIdClaims, error) {
	keys, err := a.googleJWKS(ctx)
	if err != nil {
		return nil, err
	}
	var claims googleIdClaims
	tok, err := jwt.ParseWithClaims(idToken, &claims, func(t *jwt.Token) (any, error) {
		if t.Method.Alg() != "RS256" {
			return nil, errors.New("unexpected signing method")
		}
		kid, _ := t.Header["kid"].(string)
		key, ok := keys[kid]
		if !ok {
			return nil, fmt.Errorf("unknown signing key %q", kid)
		}
		return key, nil
	}, jwt.WithExpirationRequired())
	if err != nil || !tok.Valid {
		return nil, errors.New("invalid or expired id token")
	}
	if claims.Iss != "accounts.google.com" && claims.Iss != "https://accounts.google.com" {
		return nil, errors.New("id token issuer mismatch")
	}
	if claims.Aud != a.googleId {
		return nil, errors.New("id token audience mismatch")
	}
	if claims.Email == "" || !claims.EmailVerified {
		return nil, errors.New("id token email not verified")
	}
	return &claims, nil
}

// LinkSub ties a google subject to an existing identity (by email).
// Idempotent — relinking the same sub is a no-op.
func (a *Auth) LinkSub(ctx context.Context, email, sub string) error {
	email = norm(email)
	var cur string
	err := a.db.QueryRowContext(ctx,
		`SELECT COALESCE(sub,'') FROM auth WHERE email = $1`, email,
	).Scan(&cur)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrNoUser
	}
	if err != nil {
		return err
	}
	if cur == sub {
		return nil
	}
	res, err := a.db.ExecContext(ctx,
		`UPDATE auth SET sub = $1, vfy = true, up = now() WHERE email = $2`,
		sub, email,
	)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNoUser
	}
	return nil
}
