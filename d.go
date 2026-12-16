package fb5

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/golang-jwt/jwt/v5"
)

const (
	accessCookieName  = "access_token"
	refreshCookieName = "refresh_token"
	accessTTL         = 15 * time.Minute
	refreshTTL        = 7 * 24 * time.Hour
)

type contextKey string

const userEmailKey contextKey = "userEmail"

type RefreshRecord struct {
	Email     string
	ExpiresAt time.Time
}

func writeJSON(w http.ResponseWriter, status int, payload any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(payload)
}

type TokenAuthService struct {
	store         *AuthStore
	jwtSecret     []byte
	secureCookies bool

	mu            sync.RWMutex
	refreshTokens map[string]RefreshRecord // key: sha256 hex of raw refresh token
}

func NewTokenAuthService(store *AuthStore, jwtSecret []byte, secureCookies bool) *TokenAuthService {
	return &TokenAuthService{
		store:         store,
		jwtSecret:     jwtSecret,
		secureCookies: secureCookies,
		refreshTokens: make(map[string]RefreshRecord),
	}
}

func hashRefreshToken(rawToken string) string {
	sum := sha256.Sum256([]byte(rawToken))
	return hex.EncodeToString(sum[:])
}

func generateRandomToken(numBytes int) (string, error) {
	b := make([]byte, numBytes)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(b), nil
}

func (s *TokenAuthService) signAccessToken(email string) (string, error) {
	now := time.Now()
	claims := jwt.MapClaims{
		"sub": email,
		"iat": now.Unix(),
		"exp": now.Add(accessTTL).Unix(),
	}
	token := jwt.NewWithClaims(jwt.SigningMethodHS256, claims)
	return token.SignedString(s.jwtSecret)
}

func (s *TokenAuthService) parseAccessToken(rawToken string) (string, error) {
	token, err := jwt.Parse(rawToken, func(t *jwt.Token) (any, error) {
		if _, ok := t.Method.(*jwt.SigningMethodHMAC); !ok {
			return nil, errors.New("unexpected signing method")
		}
		return s.jwtSecret, nil
	})
	if err != nil || !token.Valid {
		return "", errors.New("invalid or expired access token")
	}

	claims, ok := token.Claims.(jwt.MapClaims)
	if !ok {
		return "", errors.New("invalid token claims")
	}

	email, ok := claims["sub"].(string)
	if !ok || email == "" {
		return "", errors.New("missing subject")
	}
	return email, nil
}

func (s *TokenAuthService) setTokenCookies(w http.ResponseWriter, email string) error {
	accessToken, err := s.signAccessToken(email)
	if err != nil {
		return err
	}

	rawRefresh, err := generateRandomToken(32)
	if err != nil {
		return err
	}

	s.mu.Lock()
	s.refreshTokens[hashRefreshToken(rawRefresh)] = RefreshRecord{
		Email:     email,
		ExpiresAt: time.Now().Add(refreshTTL),
	}
	s.mu.Unlock()

	http.SetCookie(w, &http.Cookie{
		Name:     accessCookieName,
		Value:    accessToken,
		Path:     "/",
		HttpOnly: true,
		Secure:   s.secureCookies,
		SameSite: http.SameSiteLaxMode,
		MaxAge:   int(accessTTL.Seconds()),
	})

	http.SetCookie(w, &http.Cookie{
		Name:     refreshCookieName,
		Value:    rawRefresh,
		Path:     "/refresh",
		HttpOnly: true,
		Secure:   s.secureCookies,
		SameSite: http.SameSiteLaxMode,
		MaxAge:   int(refreshTTL.Seconds()),
	})

	return nil
}

func (s *TokenAuthService) clearTokenCookies(w http.ResponseWriter) {
	http.SetCookie(w, &http.Cookie{
		Name:     accessCookieName,
		Value:    "",
		Path:     "/",
		HttpOnly: true,
		Secure:   s.secureCookies,
		SameSite: http.SameSiteLaxMode,
		MaxAge:   -1,
	})

	http.SetCookie(w, &http.Cookie{
		Name:     refreshCookieName,
		Value:    "",
		Path:     "/refresh",
		HttpOnly: true,
		Secure:   s.secureCookies,
		SameSite: http.SameSiteLaxMode,
		MaxAge:   -1,
	})
}

func (s *TokenAuthService) Register(w http.ResponseWriter, r *http.Request) {
	var req CredentialsRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid request body"})
		return
	}
	if err := s.store.Register(req.Email, req.Password); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusCreated, map[string]string{"message": "registered"})
}

func (s *TokenAuthService) Login(w http.ResponseWriter, r *http.Request) {
	var req CredentialsRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid request body"})
		return
	}

	user, err := s.store.Authenticate(req.Email, req.Password)
	if err != nil {
		writeJSON(w, http.StatusUnauthorized, map[string]string{"error": err.Error()})
		return
	}

	email := strings.ToLower(strings.TrimSpace(user.Email))
	if err := s.setTokenCookies(w, email); err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "could not issue tokens"})
		return
	}

	writeJSON(w, http.StatusOK, map[string]string{"message": "logged in"})
}

func (s *TokenAuthService) Refresh(w http.ResponseWriter, r *http.Request) {
	cookie, err := r.Cookie(refreshCookieName)
	if err != nil || cookie.Value == "" {
		writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "missing refresh token"})
		return
	}

	hashed := hashRefreshToken(cookie.Value)

	s.mu.Lock()
	rec, exists := s.refreshTokens[hashed]
	if exists {
		// Rotate: delete used refresh token immediately
		delete(s.refreshTokens, hashed)
	}
	s.mu.Unlock()

	if !exists || time.Now().After(rec.ExpiresAt) {
		s.clearTokenCookies(w)
		writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "invalid or expired refresh token"})
		return
	}

	if err := s.setTokenCookies(w, rec.Email); err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "could not rotate tokens"})
		return
	}

	writeJSON(w, http.StatusOK, map[string]string{"message": "refreshed"})
}

func (s *TokenAuthService) Logout(w http.ResponseWriter, r *http.Request) {
	if cookie, err := r.Cookie(refreshCookieName); err == nil && cookie.Value != "" {
		s.mu.Lock()
		delete(s.refreshTokens, hashRefreshToken(cookie.Value))
		s.mu.Unlock()
	}
	s.clearTokenCookies(w)
	writeJSON(w, http.StatusOK, map[string]string{"message": "logged out"})
}

func (s *TokenAuthService) RequireAuth(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		cookie, err := r.Cookie(accessCookieName)
		if err != nil || cookie.Value == "" {
			writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "unauthorized"})
			return
		}

		email, err := s.parseAccessToken(cookie.Value)
		if err != nil {
			writeJSON(w, http.StatusUnauthorized, map[string]string{"error": err.Error()})
			return
		}

		ctx := context.WithValue(r.Context(), userEmailKey, email)
		next(w, r.WithContext(ctx))
	}
}

func (s *TokenAuthService) Me(w http.ResponseWriter, r *http.Request) {
	email, _ := r.Context().Value(userEmailKey).(string)
	writeJSON(w, http.StatusOK, map[string]string{"email": email})
}
