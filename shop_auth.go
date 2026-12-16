package fb5

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"sync"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/google/uuid"
	"github.com/redis/go-redis/v9"
)

// ---------------------------------------------------------------------------
// own auth: core (password+google) / shop (magic) / admin (ed25519)
// ---------------------------------------------------------------------------
// providersOf lists the sign-in methods this identity has:
// "email+password", "google", "email" (magic).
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
		norm(email),
	).Scan(&ad.Id, &ad.Sub, &ad.Email, &ad.Magic, &ad.Vfy, &hash)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNoUser
	}
	if err != nil {
		return nil, err
	}
	ad.Providers = providersOf(hash, ad.Sub, ad.Magic)
	return &ad, nil
}

func GetAuthDataById(ctx context.Context, db *sql.DB, id string) (*AuthData, error) {
	var ad AuthData
	var hash string
	err := db.QueryRowContext(ctx,
		`SELECT id, COALESCE(sub,''), email, magic, vfy, hash FROM auth WHERE id = $1`,
		id,
	).Scan(&ad.Id, &ad.Sub, &ad.Email, &ad.Magic, &ad.Vfy, &hash)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNoUser
	}
	if err != nil {
		return nil, err
	}
	ad.Providers = providersOf(hash, ad.Sub, ad.Magic)
	return &ad, nil
}

// SessionTokens is the cookie pair handed to the client.
type SessionTokens struct {
	Access  string
	Refresh string
}

// Auth owns identity, sessions, codes, and the admin handshake.
type Auth struct {
	db           *sql.DB
	jwtKey       []byte
	secure       bool // true -> SameSite=Lax (prod); false -> None (dev cross-origin)
	prod         bool // true -> random codes via Sender; false -> fixed 123456
	googleId     string
	googleSecret string
	googleRedir  string
	appURL       string
	store        *codeStore
	sender       Sender
	http         *http.Client
	gmu          sync.Mutex
	gkeys        map[string]any
	gkeysAt      time.Time
}

func NewAuth(db *sql.DB, jwtSecret string, secure, prod bool, googleId, googleSecret, googleRedir, appURL, redisAddr string, sender Sender) *Auth {
	return &Auth{
		db:           db,
		jwtKey:       []byte(jwtSecret),
		secure:       secure,
		prod:         prod,
		googleId:     googleId,
		googleSecret: googleSecret,
		googleRedir:  googleRedir,
		appURL:       appURL,
		store:        newCodeStore(redisAddr),
		sender:       sender,
		http:         &http.Client{Timeout: 15 * time.Second},
		gkeys:        make(map[string]any),
	}
}

// IsProd reports whether codes are mailed (true) or fixed 123456 (false).
func (a *Auth) IsProd() bool { return a.prod }

// GoogleEnabled reports whether the Google OAuth flow can start.
func (a *Auth) GoogleEnabled() bool {
	return a.googleId != "" && a.googleSecret != "" && a.googleRedir != ""
}

// ---------------------------------------------------------------------------
// redis-backed code/nonce store with in-memory fallback
// ---------------------------------------------------------------------------

type memItem struct {
	val string
	exp time.Time
}

type codeStore struct {
	rdb *redis.Client
	mu  sync.Mutex
	mem map[string]memItem
}

func newCodeStore(addr string) *codeStore {
	s := &codeStore{mem: make(map[string]memItem)}
	if addr == "" {
		return s
	}
	rdb := redis.NewClient(&redis.Options{
		Addr: addr, DialTimeout: 2 * time.Second, ReadTimeout: 2 * time.Second, WriteTimeout: 2 * time.Second,
	})
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	if err := rdb.Ping(ctx).Err(); err != nil {
		_ = rdb.Close()
		return s
	}
	s.rdb = rdb
	return s
}

func (s *codeStore) set(ctx context.Context, key, val string, ttl time.Duration) {
	if s.rdb != nil {
		_ = s.rdb.Set(ctx, key, val, ttl).Err()
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.mem[key] = memItem{val: val, exp: time.Now().Add(ttl)}
}

func (s *codeStore) get(ctx context.Context, key string) (string, bool) {
	if s.rdb != nil {
		v, err := s.rdb.Get(ctx, key).Result()
		if err != nil {
			return "", false
		}
		return v, true
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	it, ok := s.mem[key]
	if !ok || time.Now().After(it.exp) {
		delete(s.mem, key)
		return "", false
	}
	return it.val, true
}

func (s *codeStore) del(ctx context.Context, key string) {
	if s.rdb != nil {
		_ = s.rdb.Del(ctx, key).Err()
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.mem, key)
}

func (s *codeStore) getDel(ctx context.Context, key string) (string, bool) {
	if s.rdb != nil {
		v, err := s.rdb.GetDel(ctx, key).Result()
		if err != nil {
			return "", false
		}
		return v, true
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	it, ok := s.mem[key]
	if !ok {
		return "", false
	}
	delete(s.mem, key)
	if time.Now().After(it.exp) {
		return "", false
	}
	return it.val, true
}

func (s *codeStore) setNX(ctx context.Context, key, val string, ttl time.Duration) bool {
	if s.rdb != nil {
		ok, err := s.rdb.SetNX(ctx, key, val, ttl).Result()
		return err == nil && ok
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if it, ok := s.mem[key]; ok && time.Now().Before(it.exp) {
		return false
	}
	s.mem[key] = memItem{val: val, exp: time.Now().Add(ttl)}
	return true
}

// ---------------------------------------------------------------------------
// sessions
// ---------------------------------------------------------------------------

// NewSession mints access JWT + refresh token. provider=="" skips the logins
// row (refresh rotation isn't a login).
func (a *Auth) NewSession(ctx context.Context, ad AuthData, provider, ip, ua string) (*SessionTokens, error) {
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
	access, err := jwt.NewWithClaims(jwt.SigningMethodHS256, claims).SignedString(a.jwtKey)
	if err != nil {
		return nil, err
	}

	raw, err := randToken(32)
	if err != nil {
		return nil, err
	}
	if _, err := a.db.ExecContext(ctx,
		`INSERT INTO sessions (id, userid, expires) VALUES ($1, $2, $3)`,
		sha256hex(raw), ad.Id, now.Add(sessTTL),
	); err != nil {
		return nil, err
	}

	if provider != "" {
		rawJSON, _ := json.Marshal(map[string]string{
			"email": ad.Email, "provider": provider, "ip": ip, "ua": ua,
		})
		if _, err := a.db.ExecContext(ctx,
			`INSERT INTO logins (id, userid, provider, raw) VALUES ($1, $2, $3, $4)`,
			uuid.NewString(), ad.Id, provider, string(rawJSON),
		); err != nil {
			return nil, fmt.Errorf("login audit: %w", err)
		}
	}

	return &SessionTokens{Access: access, Refresh: raw}, nil
}

// Refresh rotates a refresh token into a new pair. Old token dies immediately.
func (a *Auth) Refresh(ctx context.Context, raw string) (*SessionTokens, error) {
	if raw == "" {
		return nil, errors.New("missing refresh token")
	}
	id := sha256hex(raw)
	var userid string
	err := a.db.QueryRowContext(ctx,
		`SELECT userid FROM sessions WHERE id = $1 AND expires > now()`, id,
	).Scan(&userid)
	if err != nil {
		return nil, errors.New("invalid or expired refresh token")
	}
	if _, err := a.db.ExecContext(ctx, `DELETE FROM sessions WHERE id = $1`, id); err != nil {
		return nil, err
	}
	ad, err := GetAuthDataById(ctx, a.db, userid)
	if err != nil {
		return nil, err
	}
	return a.NewSession(ctx, *ad, "", "", "")
}

// Logout kills the refresh token server-side. Best-effort.
func (a *Auth) Logout(ctx context.Context, raw string) {
	if raw == "" {
		return
	}
	_, _ = a.db.ExecContext(ctx, `DELETE FROM sessions WHERE id = $1`, sha256hex(raw))
}

// UserFromJWT verifies an access token and returns live identity from the db.
func (a *Auth) UserFromJWT(ctx context.Context, token string) (*AuthData, error) {
	var claims Claims
	t, err := jwt.ParseWithClaims(token, &claims, func(t *jwt.Token) (any, error) {
		if _, ok := t.Method.(*jwt.SigningMethodHMAC); !ok {
			return nil, errors.New("unexpected signing method")
		}
		return a.jwtKey, nil
	}, jwt.WithExpirationRequired())
	if err != nil || !t.Valid || claims.Id == "" {
		return nil, errors.New("invalid or expired access token")
	}
	return GetAuthDataById(ctx, a.db, claims.Id)
}

// ---------------------------------------------------------------------------
// core: password
// ---------------------------------------------------------------------------

func (a *Auth) userByEmail(ctx context.Context, email string) (*AuthData, string, error) {
	var ad AuthData
	var hash string
	err := a.db.QueryRowContext(ctx,
		`SELECT id, COALESCE(sub,''), email, magic, vfy, hash FROM auth WHERE email = $1`,
		norm(email),
	).Scan(&ad.Id, &ad.Sub, &ad.Email, &ad.Magic, &ad.Vfy, &hash)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, "", ErrNoUser
	}
	if err != nil {
		return nil, "", err
	}
	ad.Providers = providersOf(hash, ad.Sub, ad.Magic)
	return &ad, hash, nil
}

// ---------------------------------------------------------------------------
// shop: email-only magic login
// ---------------------------------------------------------------------------

// ShopLogin sends (prod) or mints (dev) a login code.
func (a *Auth) ShopLogin(ctx context.Context, email string) (string, error) {
	return a.IssueCode(ctx, email, "login")
}

// ShopVerify redeems the login code and finds-or-creates the magic identity.
func (a *Auth) ShopVerify(ctx context.Context, email, code, ip, ua string) (*AuthData, *SessionTokens, error) {
	// if err := a.RedeemCode(ctx, email, "login", code); err != nil {
	// 	return nil, nil, err
	// }
	// ad, _, err := a.userByEmail(ctx, email)
	// if errors.Is(err, ErrNoUser) {
	// 	auth := AuthData{
	// 		Email: email,
	// 	}
	// 	id, cerr := a.createUser(ctx, norm(email), "", "", true, true)
	// 	if cerr != nil {
	// 		return nil, nil, cerr
	// 	}
	// 	ad = &AuthData{Id: id, Email: norm(email), Magic: true}
	// } else if err != nil {
	// 	return nil, nil, err
	// }
	// toks, err := a.NewSession(ctx, *ad, "shop", ip, ua)
	// return ad, toks, err
	return nil, nil, nil
}
