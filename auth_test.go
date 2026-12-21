package fb5_test

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/loose-tech/fb5"
	"github.com/loose-tech/fb5/server"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func openAuthDB(t *testing.T) *sql.DB {
	t.Helper()

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	db, err := fb5.OpenDB()
	if err != nil {
		t.Skipf("no SQL DB: %v", err)
	}
	require.NoError(t, db.PingContext(ctx))

	fb5.SetDB(db)
	server.Init(db)
	server.SetDB(db)
	if rdb, rerr := fb5.OpenRedis(); rerr == nil {
		fb5.SetRDB(rdb)
		server.SetRDB(rdb)
	}
	return db
}

func TestAuthLifecycle(t *testing.T) {
	gin.SetMode(gin.TestMode)
	db := openAuthDB(t)
	ctx := context.Background()

	email := fmt.Sprintf("auth-%d@example.com", time.Now().UnixNano())
	var uid string
	t.Cleanup(func() {
		if uid != "" {
			_ = fb5.DeleteAccount(db, context.Background(), uid)
		}
	})

	r := gin.New()
	r.POST("/signup", server.SignupH)
	r.POST("/login", server.LoginH)
	authed := r.Group("/", server.AuthH(server.CoreProvider, true))
	authed.POST("/logout", server.LogoutH)

	payload, err := json.Marshal(fb5.AuthInfo{Email: email, Password: "Pass1234"})
	require.NoError(t, err)

	//signup
	req := httptest.NewRequest(http.MethodPost, "/signup", bytes.NewReader(payload))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	require.Equal(t, http.StatusCreated, rec.Code, rec.Body.String())

	var out map[string]any
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &out))
	data, ok := out["data"].(map[string]any)
	require.True(t, ok)
	uid, _ = data["userid"].(string)

	require.NotEmpty(t, uid)

	req = httptest.NewRequest(http.MethodPost, "/login", bytes.NewReader(payload))
	req.Header.Set("Content-Type", "application/json")
	rec = httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	cookies := rec.Result().Cookies()
	require.NotEmpty(t, cookies, "set-cookie=%v body=%s", rec.Header().Values("Set-Cookie"), rec.Body.String())

	req = httptest.NewRequest(http.MethodPost, "/logout", nil)
	for _, c := range cookies {
		req.AddCookie(c)
	}
	rec = httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	assert.Equal(t, http.StatusOK, rec.Code, rec.Body.String())

	var sessions int
	require.NoError(t, db.QueryRowContext(ctx, `SELECT COUNT(*) FROM sessions WHERE userid = $1`, uid).Scan(&sessions))
	assert.NotZero(t, sessions)
}

func TestAuthProviders(t *testing.T) {
	gin.SetMode(gin.TestMode)
	db := openAuthDB(t)
	ctx := context.Background()

	ad := fb5.AuthData{Id: uuid.NewString(), Email: fmt.Sprintf("prov-%d@example.com", time.Now().UnixNano())}
	require.NoError(t, ad.I(db, "", ctx))
	t.Cleanup(func() {
		_ = fb5.DeleteAccount(db, context.Background(), ad.Id)
	})

	mint := func(provider string) string {
		toks, err := fb5.NewSession(db, ctx, ad, provider, "127.0.0.1", "test")
		require.NoError(t, err)
		return toks.Access
	}

	coreTok := mint("core")
	googleTok := mint("google")
	shopTok := mint("shop")

	cases := []struct {
		name      string
		providers []string
		required  bool
		token     string
		bearer    bool
		wantCode  int
	}{
		{"core_allows_core_cookie", server.CoreProvider, true, coreTok, false, http.StatusOK},
		{"core_allows_google_bearer", server.CoreProvider, true, googleTok, true, http.StatusOK},
		{"core_blocks_shop", server.CoreProvider, true, shopTok, false, http.StatusForbidden},
		{"shop_allows_shop", server.ShopProvider, true, shopTok, false, http.StatusOK},
		{"shop_blocks_core", server.ShopProvider, true, coreTok, false, http.StatusForbidden},
		{"required_missing_token", server.CoreProvider, true, "", false, http.StatusBadRequest},
		{"optional_allows_shop", nil, false, shopTok, false, http.StatusOK},
		{"optional_missing", nil, false, "", false, http.StatusOK},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			r := gin.New()
			r.Use(server.AuthH(tc.providers, tc.required))
			r.GET("/p", func(c *gin.Context) { c.Status(http.StatusOK) })

			req := httptest.NewRequest(http.MethodGet, "/p", nil)
			if tc.token != "" {
				if tc.bearer {
					req.Header.Set("Authorization", "Bearer "+tc.token)
				} else {
					req.AddCookie(&http.Cookie{Name: fb5.AccessCookieName, Value: tc.token})
				}
			}
			rec := httptest.NewRecorder()

			require.NotPanics(t, func() { r.ServeHTTP(rec, req) })
			assert.Equal(t, tc.wantCode, rec.Code, rec.Body.String())
		})
	}
}

func TestAuthAdminGate(t *testing.T) {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	server.SetupAdmin(r)

	for _, tc := range []struct {
		path string
		want int
	}{
		{"/admin/sign", http.StatusBadRequest},
		{"/admin/sign?nonce=x&sig=y", http.StatusUnauthorized},
		{"/products/new?nonce=x&sig=y", http.StatusUnauthorized},
	} {
		req := httptest.NewRequest(http.MethodPost, tc.path, nil)
		rec := httptest.NewRecorder()
		r.ServeHTTP(rec, req)
		assert.Equal(t, tc.want, rec.Code, tc.path)
	}
}

func TestAuthAdminSignature(t *testing.T) {
	gin.SetMode(gin.TestMode)
	_ = openAuthDB(t)

	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	require.NoError(t, err)

	prevPub := fb5.PUBKEY
	fb5.PUBKEY = pub
	t.Cleanup(func() { fb5.PUBKEY = prevPub })

	r := gin.New()
	server.SetupAdmin(r)

	nonce := uuid.NewString()
	sig := base64.StdEncoding.EncodeToString(ed25519.Sign(priv, []byte(nonce)))
	q := fmt.Sprintf("?nonce=%s&sig=%s", url.QueryEscape(nonce), url.QueryEscape(sig))

	// 1. Valid signature succeeds (200)
	req := httptest.NewRequest(http.MethodGet, "/admin/sign"+q, nil)
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())

	// 2. Replay of the same signature is rejected (401)
	req = httptest.NewRequest(http.MethodGet, "/admin/sign"+q, nil)
	rec = httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	assert.Equal(t, http.StatusUnauthorized, rec.Code, rec.Body.String())

	// 3. Bad nonce / bad sig / missing params
	for _, tc := range []struct {
		path string
		want int
	}{
		{"/admin/sign", http.StatusBadRequest},
		{"/admin/sign?nonce=not-a-uuid&sig=" + url.QueryEscape(sig), http.StatusUnauthorized},
		{"/admin/sign?nonce=" + uuid.NewString() + "&sig=bad", http.StatusUnauthorized},
	} {
		req = httptest.NewRequest(http.MethodGet, tc.path, nil)
		rec = httptest.NewRecorder()
		r.ServeHTTP(rec, req)
		assert.Equal(t, tc.want, rec.Code, tc.path)
	}
}
