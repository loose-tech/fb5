package fb5

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/base64"
	"encoding/hex"
	"errors"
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
	ErrNoUser     = errors.New("no such user")
	ErrCooldown   = errors.New("too fast — wait 30s and try again")
	ErrBadCode    = errors.New("invalid or expired code")
	ErrBadNonce   = errors.New("invalid or expired nonce")
	ErrBadSig     = errors.New("invalid signature")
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
// small helpers
// ---------------------------------------------------------------------------

func norm(email string) string {
	return strings.ToLower(strings.TrimSpace(email))
}

func validEmail(email string) bool {
	return email != "" && strings.Contains(email, "@") && !strings.ContainsAny(email, " \t\n")
}

func randToken(nBytes int) (string, error) {
	b := make([]byte, nBytes)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(b), nil
}

func randCode() string {
	b := make([]byte, 6)
	if _, err := rand.Read(b); err != nil {
		return "000000"
	}
	for i := range b {
		b[i] = '0' + b[i]%10
	}
	return string(b)
}

func sha256hex(s string) string {
	sum := sha256.Sum256([]byte(s))
	return hex.EncodeToString(sum[:])
}

// ---------------------------------------------------------------------------
// cookies + gin middleware
// ---------------------------------------------------------------------------

func (a *Auth) sameSite() http.SameSite {
	if a.secure {
		return http.SameSiteLaxMode
	}
	return http.SameSiteNoneMode
}

// SetCookies stores access + refresh tokens (cookie names from d.go).
func (a *Auth) SetCookies(c *gin.Context, toks *SessionTokens) {
	http.SetCookie(c.Writer, &http.Cookie{
		Name: accessCookieName, Value: toks.Access, Path: "/",
		HttpOnly: true, Secure: true, SameSite: a.sameSite(),
		MaxAge: int(jwtTTL.Seconds()),
	})
	http.SetCookie(c.Writer, &http.Cookie{
		Name: refreshCookieName, Value: toks.Refresh, Path: "/",
		HttpOnly: true, Secure: true, SameSite: a.sameSite(),
		MaxAge: int(sessTTL.Seconds()),
	})
}

// ClearCookies wipes both auth cookies.
func (a *Auth) ClearCookies(c *gin.Context) {
	for _, name := range []string{accessCookieName, refreshCookieName} {
		http.SetCookie(c.Writer, &http.Cookie{
			Name: name, Value: "", Path: "/",
			HttpOnly: true, Secure: true, SameSite: a.sameSite(),
			MaxAge: -1,
		})
	}
}

// Req is the auth middleware. Access token from cookie or Authorization
// bearer; on ANY access failure it falls back to the refresh cookie, rotates,
// and sets fresh cookies on this response. Sets userid/email/sub/logged_in.
func (a *Auth) Req() gin.HandlerFunc {
	return func(c *gin.Context) {
		token, err := c.Cookie(accessCookieName)
		if err != nil || token == "" {
			if h := c.GetHeader("Authorization"); strings.HasPrefix(h, "Bearer ") {
				token = strings.TrimPrefix(h, "Bearer ")
			}
		}

		ad, err := a.UserFromJWT(c.Request.Context(), token)
		if err != nil {
			if raw, cerr := c.Cookie(refreshCookieName); cerr == nil && raw != "" {
				if toks, rerr := a.Refresh(c.Request.Context(), raw); rerr == nil {
					a.SetCookies(c, toks)
					ad, err = a.UserFromJWT(c.Request.Context(), toks.Access)
				}
			}
		}
		if err != nil || ad == nil {
			c.AbortWithStatusJSON(http.StatusUnauthorized, gin.H{"error": "unauthorized"})
			return
		}

		c.Set("userid", ad.Id)
		c.Set("user_id", ad.Id) // legacy key — view.go/upload.go read this
		c.Set("email", ad.Email)
		c.Set("sub", ad.Sub)
		c.Set("providers", ad.Providers)
		c.Set("vfy", ad.Vfy)
		c.Set("logged_in", true)
		c.Next()
	}
}

// core

// VerifyEmail marks the identity verified after a verify code.
func (a *Auth) VerifyEmail(ctx context.Context, email, code string) error {
	if err := a.RedeemCode(ctx, email, "verify", code); err != nil {
		return err
	}
	res, err := a.db.ExecContext(ctx,
		`UPDATE auth SET vfy = true, up = now() WHERE email = $1`, norm(email),
	)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNoUser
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
