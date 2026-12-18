package fb5

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/golang-jwt/jwt/v5"
	"github.com/google/uuid"
)

const (
	jwtTTL      = 15 * time.Minute
	sessTTL     = 30 * 24 * time.Hour
	codeTTL     = 10 * time.Minute
	nonceTTL    = 5 * time.Minute
	cooldownTTL = 30 * time.Second
)

// exported cookie names (defined in d.go) for the server package
const (
	AccessCookieName  = accessCookieName
	RefreshCookieName = refreshCookieName
)

var (
	ErrEmailTaken = errors.New("email already registered")
	ErrBadCreds   = errors.New("invalid email or password")
	ErrCooldown   = errors.New("too fast — wait 30s and try again")
	ErrBadCode    = errors.New("invalid or expired code")
	ErrBadNonce   = errors.New("invalid or expired nonce")
	ErrBadSig     = errors.New("invalid signature")
	ErrUsedSig    = errors.New("invalid used signature")
	ErrNoKey      = errors.New("no public key registered for this user")
	ErrHasPass    = errors.New("account already has a password")
)

// Claims is the access JWT payload.
type Claims struct {
	Id    string  `json:"id"`
	Email string  `json:"email"`
	Sub   *string `json:"sub,omitempty"`
	jwt.RegisteredClaims
}

// AuthData is the one identity shape used everywhere.
type AuthData struct {
	Id        string   `json:"id"`
	Password  string   `json:"string"`
	Sub       string   `json:"sub"`
	Email     string   `json:"email"`
	Magic     bool     `json:"magic"`
	Vfy       bool     `json:"vfy"`
	Providers []string `json:"providers"`
	Crt       time.Time
	Up        *time.Time
}

func AuthByEmail(ctx context.Context, db DB, email string) (*AuthData, string, error) {
	var ad AuthData
	var hash string
	err := db.QueryRowContext(ctx,
		`SELECT id, COALESCE(sub,''), email, magic, vfy, hash FROM auth WHERE email = $1`,
		Norm(email),
	).Scan(&ad.Id, &ad.Sub, &ad.Email, &ad.Magic, &ad.Vfy, &hash)
	ad.Providers = providersOf(hash, ad.Sub, ad.Magic)
	return &ad, hash, err
}

// ---------------------------------------------------------------------------
// own auth: core (password+google) / shop (magic) / admin (ed25519)
// ---------------------------------------------------------------------------
func providersOf(hash, sub string, magic bool) []string {
	var out []string
	if hash != "" {
		out = append(out, "email+password")
	}
	if sub != "" {
		out = append(out, "google")
	}
	if magic {
		out = append(out, "email")
	}
	return out
}

func GetAuthData(ctx context.Context, db *sql.DB, email string) (*AuthData, error) {
	var ad AuthData
	var hash string
	err := db.QueryRowContext(ctx,
		`SELECT id, COALESCE(sub,''), email, magic, vfy, hash FROM auth WHERE email = $1`,
		Norm(email),
	).Scan(&ad.Id, &ad.Sub, &ad.Email, &ad.Magic, &ad.Vfy, &hash)
	if err != nil {
		return nil, err
	}
	ad.Providers = providersOf(hash, ad.Sub, ad.Magic)
	return &ad, nil
}

func GetAuthDataById(ctx context.Context, db DB, id string) (*AuthData, error) {
	var ad AuthData
	var hash string
	err := db.QueryRowContext(ctx,
		`SELECT id, COALESCE(sub,''), email, magic, vfy, hash FROM auth WHERE id = $1`,
		id,
	).Scan(&ad.Id, &ad.Sub, &ad.Email, &ad.Magic, &ad.Vfy, &hash)
	if err != nil {
		return nil, err
	}
	ad.Providers = providersOf(hash, ad.Sub, ad.Magic)
	return &ad, nil
}

// ---------------------------------------------------------------------------
// legacy stubs — make d.go (TokenAuthService) compile. d.go kept per user.
// ---------------------------------------------------------------------------

type CredentialsRequest struct {
	Email    string `json:"email"`
	Password string `json:"password"`
}

type AuthUser struct {
	Id       string
	Email    string
	Password string
}

type AuthStore struct{ db *sql.DB }

func NewAuthStore(db *sql.DB) *AuthStore { return &AuthStore{db: db} }

func (s *AuthStore) Register(email, password string) error {
	return errors.New("legacy AuthStore disabled — use Auth")
}

func (s *AuthStore) Authenticate(email, password string) (*AuthUser, error) {
	return nil, errors.New("legacy AuthStore disabled — use Auth")
}

// ---------------------------------------------------------------------------
// cookies + gin middleware
// ---------------------------------------------------------------------------

func sameSite() http.SameSite {
	if Secure {
		return http.SameSiteLaxMode
	}
	return http.SameSiteNoneMode
}

// SetCookies stores access + refresh tokens (cookie names from d.go).
func SetCookies(c *gin.Context, toks *SessionTokens) {
	http.SetCookie(c.Writer, &http.Cookie{
		Name: accessCookieName, Value: toks.Access, Path: "/",
		HttpOnly: true, Secure: true, SameSite: sameSite(),
		MaxAge: int(jwtTTL.Seconds()),
	})

	http.SetCookie(c.Writer, &http.Cookie{
		Name: refreshCookieName, Value: toks.Refresh, Path: "/",
		HttpOnly: true, Secure: true, SameSite: sameSite(),
		MaxAge: int(sessTTL.Seconds()),
	})
}

// ClearCookies wipes both auth cookies.
func ClearCookies(c *gin.Context) {
	for _, name := range []string{accessCookieName, refreshCookieName} {
		http.SetCookie(c.Writer, &http.Cookie{
			Name: name, Value: "", Path: "/",
			HttpOnly: true, Secure: true, SameSite: sameSite(),
			MaxAge: -1,
		})
	}
}

// Req is the auth middleware. Access token from cookie or Authorization
// bearer; on ANY access failure it falls back to the refresh cookie, rotates,
// and sets fresh cookies on this response. Sets userid/email/sub/logged_in.

// core

// VerifyEmail marks the identity verified after a verify code.
func VerifyEmailByCode(ctx context.Context, email, code string) error {
	if err := RedeemCode(ctx, email, "verify", code); err != nil {
		return err
	}
	res, err := db.ExecContext(ctx,
		`UPDATE auth SET vfy = true, up = now() WHERE email = $1`, Norm(email),
	)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return sql.ErrNoRows
	}
	return nil
}

// createUser inserts auth + accounts rows sharing one id. Returns the id.
func (r *AuthData) I(db DB, hash string, ctx context.Context) error {
	if r.Id == "" {
		r.Id = uuid.NewString()
	}
	q := `INSERT INTO auth (id, email, hash, sub, magic, vfy)
	      VALUES ($1, $2, $3, NULLIF($4, ''), $5, $6)
	      RETURNING crt`
	err := db.QueryRowContext(ctx, q, r.Id, r.Email, hash, r.Sub, r.Magic, r.Vfy).Scan(&r.Crt)
	if err != nil {
		if strings.Contains(err.Error(), "duplicate key") {
			return ErrEmailTaken
		}
		return err
	}
	return nil
}

// PASSWORD
// NOTE: this is under review
// ChangePass swaps the password after checking the old one.
func ChangePass(db DB, ctx context.Context, userid, oldPass, newPass string) error {
	if len(newPass) < 8 {
		return errors.New("password too short (min 8 chars)")
	}
	var hash string
	err := db.QueryRowContext(ctx, `SELECT hash FROM auth WHERE id = $1`, userid).Scan(&hash)
	if err != nil {
		return err
	}
	ok, err := VerifyPassword(oldPass, hash)
	if err != nil || !ok {
		return ErrBadCreds
	}
	nh, err := HashPassword(newPass, defaultParams)
	if err != nil {
		return err
	}
	_, err = db.ExecContext(ctx, `UPDATE auth SET hash = $1, up = now() WHERE id = $2`, nh, userid)
	return err
}

// Refresh rotates a refresh token into a new pair. Old token dies immediately.
func Refresh(db DB, ctx context.Context, raw string) (*SessionTokens, error) {
	if raw == "" {
		return nil, errors.New("missing refresh token")
	}
	id := Sha256Hex(raw)
	var userid string
	err := db.QueryRowContext(ctx,
		`SELECT userid FROM sessions WHERE id = $1 AND expires > now()`, id,
	).Scan(&userid)
	if err != nil {
		return nil, errors.New("invalid or expired refresh token")
	}
	if _, err := db.ExecContext(ctx, `DELETE FROM sessions WHERE id = $1`, id); err != nil {
		return nil, err
	}
	ad, err := GetAuthDataById(ctx, db, userid)
	if err != nil {
		return nil, err
	}
	return NewSession(db, ctx, *ad, "", "", "")
}

func NewSession(db DB, ctx context.Context, ad AuthData, provider, ip, ua string) (*SessionTokens, error) {
	now := time.Now()
	var sub *string
	if ad.Sub != "" {
		sub = &ad.Sub
	}
	claims := Claims{
		Id:    ad.Id,
		Email: ad.Email,
		Sub:   sub,
		RegisteredClaims: jwt.RegisteredClaims{
			ExpiresAt: jwt.NewNumericDate(now.Add(jwtTTL)),
			IssuedAt:  jwt.NewNumericDate(now),
		},
	}
	access, err := jwt.NewWithClaims(jwt.SigningMethodHS256, claims).SignedString([]byte(jwtSecret))
	if err != nil {
		return nil, err
	}

	raw, err := RandToken(32)
	if err != nil {
		return nil, err
	}

	fmt.Printf("\n\n\n this is the data to be saved\n\n\n  id=%s userid=%s expires=%v", Sha256Hex(raw), ad.Id, now.Add(sessTTL))
	if _, err := db.ExecContext(ctx,
		`INSERT INTO sessions (id, userid, expires) VALUES ($1, $2, $3)`,
		Sha256Hex(raw), ad.Id, now.Add(sessTTL),
	); err != nil {
		return nil, err
	}

	if provider != "" {
		rawJSON, _ := json.Marshal(map[string]string{
			"email": ad.Email, "provider": provider, "ip": ip, "ua": ua,
		})
		if _, err := db.ExecContext(ctx,
			`INSERT INTO logins (id, userid, provider, raw) VALUES ($1, $2, $3, $4)`,
			uuid.NewString(), ad.Id, provider, string(rawJSON),
		); err != nil {
			return nil, fmt.Errorf("login audit: %w", err)
		}
	}

	return &SessionTokens{Access: access, Refresh: raw}, nil
}

// UserFromJWT verifies an access token and returns live identity from the db.
func UserFromJWT(db DB, ctx context.Context, token string) (*AuthData, error) {
	var claims Claims
	t, err := jwt.ParseWithClaims(token, &claims, func(t *jwt.Token) (any, error) {
		if _, ok := t.Method.(*jwt.SigningMethodHMAC); !ok {
			return nil, errors.New("unexpected signing method")
		}
		return []byte(jwtSecret), nil
	}, jwt.WithExpirationRequired())
	if err != nil || !t.Valid || claims.Id == "" {
		return nil, errors.New("invalid or expired access token")
	}
	return GetAuthDataById(ctx, db, claims.Id)
}

// SessionTokens is the cookie pair handed to the client.
type SessionTokens struct {
	Access  string
	Refresh string
}

type AccData2 struct {
	Account
	Password  string   `json:"string"`
	Sub       string   `json:"sub"`
	Email     string   `json:"email"`
	Magic     bool     `json:"magic"`
	Vfy       bool     `json:"vfy"`
	Providers []string `json:"providers"`
}

func GetAccountById(ctx context.Context, db DB, id string) (*AccData2, error) {
	var d AccData2
	var hash string
	var bday sql.NullTime

	err := db.QueryRowContext(ctx, `
		SELECT
			acc.id,
			acc.ref,
			acc.iby,
			acc.bday,
			acc.pts,
			acc.tkts,
			acc.crt,
			acc.up,
			COALESCE(au.email, ''),
			COALESCE(au.sub, ''),
			COALESCE(au.magic, false),
			COALESCE(au.vfy, false),
			COALESCE(au.hash, '')
		FROM accounts acc
		LEFT JOIN auth au ON au.id = acc.id
		WHERE acc.id = $1
	`, id).Scan(
		&d.Id,
		&d.Ref,
		&d.By,
		&bday,
		&d.Pts,
		&d.Tkts,
		&d.Crt,
		&d.Up,
		&d.Email,
		&d.Sub,
		&d.Magic,
		&d.Vfy,
		&hash,
	)
	if err != nil {
		return nil, err
	}

	if bday.Valid {
		d.Bday = bday.Time
	}
	d.Providers = providersOf(hash, d.Sub, d.Magic)

	return &d, nil
}
