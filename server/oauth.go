package server

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"math/big"
	"net/http"
	"net/url"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/golang-jwt/jwt/v5"
	"github.com/loose-tech/fb5"
	"github.com/redis/go-redis/v9"
)

const oauthStateCookie = "oauth_state"

var frontendURL = fb5.APPURL

func GoogleStart(c *gin.Context) {
	shop := c.Query("mode") == "shop"
	name := oauthStateCookie
	if shop {
		name = name + "_" + "shop"
	}
	raw := make([]byte, 32)
	if _, err := rand.Read(raw); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "could not start oauth"})
		Res().E("could not start oauth").Send(c, 500)
		return
	}
	state := base64.RawURLEncoding.EncodeToString(raw)

	http.SetCookie(c.Writer, &http.Cookie{
		Name: oauthStateCookie, Value: state, Path: "/auth/callback",
		HttpOnly: true, Secure: true, SameSite: http.SameSiteLaxMode,
		MaxAge: int((10 * time.Minute).Seconds()),
	})

	authURL, err := GoogleURL(state, shop)
	if err != nil {
		c.JSON(http.StatusServiceUnavailable, gin.H{"error": err.Error()})
		return
	}
	c.Redirect(http.StatusFound, authURL)
}

func GoogleCallback(c *gin.Context) {

	if oauthErr := c.Query("error"); oauthErr != "" {
		c.Redirect(http.StatusFound, fb5.APPURL+"/auth?err="+url.QueryEscape(oauthErr))
		slog.Error("failed to run here", "err", oauthErr)
		return
	}

	// start tx
	tx := NewTx(c)
	if tx == nil {
		return
	}
	defer tx.Rollback()

	code := c.Query("code")
	state := c.Query("state")
	mode := c.Query("mode")
	stateCookie, err := c.Cookie(oauthStateCookie)
	if code == "" || err != nil || stateCookie == "" || stateCookie != state {
		c.Redirect(http.StatusFound, frontendURL+"/auth?err="+url.QueryEscape("oauth state mismatch"))
		return
	}
	http.SetCookie(c.Writer, &http.Cookie{
		Name: oauthStateCookie, Value: "", Path: "/auth/callback",
		HttpOnly: true, Secure: true, SameSite: http.SameSiteLaxMode,
		MaxAge: -1,
	})

	ip, ua := reqInfo(c)
	ad, toks, err := GoogleLogin(tx, c, code, ip, ua, mode == "shop")
	if err != nil {
		slog.Error("failed login by google", "err", err)
		c.Redirect(http.StatusFound, frontendURL+"/auth?err="+url.QueryEscape("google login failed"))
		return
	}
	fb5.SetCookies(c, toks)
	if err := tx.Commit(); err != nil {
		slog.Error("failed to commit tx", "err", err)
		Res().Set("something went wrong", "something went wrong").Send(c, 400)
		return
	}
	c.Redirect(http.StatusFound, frontendURL+"/auth?userid="+url.QueryEscape(ad.Id))
}

var hclient *http.Client = &http.Client{Timeout: 15 * time.Second}

func GoogleURL(state string, shop bool) (string, error) {
	enabled := fb5.GoogleId != "" && fb5.GoogleSecret != "" && fb5.GoogleRedir != ""
	if !enabled {
		slog.Error("google not enabled", "id", fb5.GoogleId, "secret", fb5.GoogleSecret, "redir", fb5.GoogleRedir)
		return "", errors.New("google auth not configured")
	}
	q := url.Values{}
	q.Set("client_id", fb5.GoogleId)
	q.Set("redirect_uri", fb5.GoogleRedir)
	q.Set("response_type", "code")
	q.Set("scope", "openid email profile")
	q.Set("state", state)
	if shop {
		q.Set("mode", "shop")
	}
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
func parseGoogleJWKS(raw []byte) (map[string]any, error) {
	var jwks struct {
		Keys []struct {
			Kid string `json:"kid"`
			Kty string `json:"kty"`
			N   string `json:"n"`
			E   string `json:"e"`
		} `json:"keys"`
	}
	if err := json.Unmarshal(raw, &jwks); err != nil {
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
	return keys, nil
}

func googleJWKS(ctx context.Context, rdb redis.Cmdable) (map[string]any, error) {
	const cacheKey = "google:jwks"
	const cacheTTL = time.Hour

	if rdb != nil {
		if cached, err := rdb.Get(ctx, cacheKey).Bytes(); err == nil {
			if keys, err := parseGoogleJWKS(cached); err == nil {
				return keys, nil
			}
		}
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodGet,
		"https://www.googleapis.com/oauth2/v3/certs", nil)
	if err != nil {
		return nil, err
	}
	resp, err := hclient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("google jwks: %s", resp.Status)
	}

	body, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return nil, fmt.Errorf("google jwks: read: %w", err)
	}

	keys, err := parseGoogleJWKS(body)
	if err != nil {
		return nil, err
	}

	if rdb != nil {
		_ = rdb.Set(ctx, cacheKey, body, cacheTTL).Err()
	}
	return keys, nil
}

// verifyGoogleId checks an id_token's signature and claims.
func verifyGoogleId(ctx context.Context, rdb redis.Cmdable, idToken string) (*googleIdClaims, error) {
	keys, err := googleJWKS(ctx, rdb)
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
	if claims.Aud != fb5.GoogleId {
		return nil, errors.New("id token audience mismatch")
	}
	if claims.Email == "" || !claims.EmailVerified {
		return nil, errors.New("id token email not verified")
	}
	return &claims, nil
}

// LinkSub ties a google subject to an existing identity (by email).
// Idempotent — relinking the same sub is a no-op.
func LinkSub(db fb5.DB, ctx context.Context, email, sub string) error {
	email = fb5.Norm(email)
	var cur string
	err := db.QueryRowContext(ctx,
		`SELECT COALESCE(sub,'') FROM auth WHERE email = $1`, email,
	).Scan(&cur)
	if err != nil {
		return err
	}
	if cur == sub {
		return nil
	}
	res, err := db.ExecContext(ctx,
		`UPDATE auth SET sub = $1, vfy = true, up = now() WHERE email = $2`,
		sub, email,
	)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return sql.ErrNoRows
	}
	return nil
}

// GoogleLogin exchanges an authorization code and starts a session. Existing
// email+password identity gets linked via sub; new emails get a google row.
func GoogleLogin(db fb5.DB, ctx context.Context, code, ip, ua string, shop bool) (*fb5.AuthData, *fb5.SessionTokens, error) {
	form := url.Values{}
	form.Set("grant_type", "authorization_code")
	form.Set("client_id", fb5.GoogleId)
	form.Set("client_secret", fb5.GoogleSecret)
	form.Set("redirect_uri", fb5.GoogleRedir)
	form.Set("code", code)

	resp, err := hclient.PostForm("https://oauth2.googleapis.com/token", form)
	if err != nil {
		slog.Error("failed postform", "err", err)
		return nil, nil, err
	}
	defer resp.Body.Close()
	var tr struct {
		IDToken          string `json:"id_token"`
		Error            string `json:"error"`
		ErrorDescription string `json:"error_description"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&tr); err != nil {
		slog.Error("failed to decode of google oauth", "err", err)
		return nil, nil, err
	}
	if tr.IDToken == "" {
		msg := tr.Error
		if tr.ErrorDescription != "" {
			msg = tr.ErrorDescription
		}
		return nil, nil, fmt.Errorf("google token exchange: %s", msg)
	}

	// verify google id
	claims, err := verifyGoogleId(ctx, rdb, tr.IDToken)
	if err != nil {
		slog.Error("failed to verify google", "err", err)
		return nil, nil, err
	}

	ad, _, err := fb5.AuthByEmail(ctx, db, claims.Email)
	if errors.Is(err, sql.ErrNoRows) {
		acc, err := fb5.NewAccount("")
		if err != nil {
			slog.Error("failed to create new account", "err", err)
			return nil, nil, err
		}
		ad = &fb5.AuthData{
			Sub:   claims.Sub,
			Email: fb5.Norm(claims.Email),
		}

		// Use *sql.DB BeginTx if fb5.DB is an interface/wrapper that exposes it,
		// or ensure ad.I + acc.I both write to the same committed db.
		if err := ad.I(db, "", ctx); err != nil {
			slog.Error("failed to insert authdata", "err", err)
			return nil, nil, err
		}
		acc.Id = ad.Id
		if err := acc.I(db, ctx); err != nil {
			slog.Error("failed save new account", "err", err)
			return nil, nil, err
		}
	} else if err != nil {
		return nil, nil, err
	} else if ad.Sub == "" || ad.Sub != claims.Sub {
		if err := LinkSub(db, ctx, ad.Email, claims.Sub); err != nil {
			return nil, nil, err
		}
		ad.Sub = claims.Sub
	}

	var issuer = "google"
	if shop {
		issuer = issuer + "-" + "shop"
	}
	toks, err := fb5.NewSession(db, ctx, *ad, "google", ip, ua)
	return ad, toks, err
}
