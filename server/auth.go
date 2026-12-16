package server

import (
	"crypto/rand"
	"encoding/base64"
	"errors"
	"net/http"
	"net/url"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/loose-tech/fb5"
)

// AuthHandlers wires the own-auth service to gin routes:
//
//	core:  POST /signup /login /forgot /reset /verify /pass (auth) GET /auth/google /auth/callback shop:  POST /shop /shop/verify admin: POST /admin/nonce /admin/sign
//	all:   POST /refresh /logout, GET /me (auth)
type AuthHandlers struct {
	auth        *fb5.Auth
	frontendURL string
}

func NewAuthHandlers(auth *fb5.Auth, frontendURL string) *AuthHandlers {
	return &AuthHandlers{auth: auth, frontendURL: frontendURL}
}

func reqInfo(c *gin.Context) (ip, ua string) {
	return c.ClientIP(), c.Request.UserAgent()
}

func bindCreds(c *gin.Context) (string, string, bool) {
	var req fb5.CredentialsRequest
	if err := c.ShouldBindJSON(&req); err != nil || req.Email == "" || req.Password == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "email and password required"})
		return "", "", false
	}
	return req.Email, req.Password, true
}

func bindEmail(c *gin.Context) (string, bool) {
	var req struct {
		Email string `json:"email"`
		Code  string `json:"code"`
	}
	if err := c.ShouldBindJSON(&req); err != nil || req.Email == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "email required"})
		return "", false
	}
	return req.Email, true
}

func (h *AuthHandlers) Signup(c *gin.Context) {
	email, password, ok := bindCreds(c)
	if !ok {
		return
	}
	ip, ua := reqInfo(c)
	ad, toks, err := h.auth.SignUp(c.Request.Context(), email, password, ip, ua)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	h.auth.SetCookies(c, toks)

	// kick off email verification as part of signup (link-based)
	token, _ := h.auth.IssueLink(c.Request.Context(), email, "verify")
	resp := gin.H{
		"message":  "signed up — verify your email",
		"userid":   ad.Id,
		"email":    ad.Email,
		"verified": false,
	}
	if !h.auth.IsProd() && token != "" {
		resp["link"] = h.auth.LinkURL("verify", token)
	}
	c.JSON(http.StatusCreated, resp)
}

func (h *AuthHandlers) Login(c *gin.Context) {
	email, password, ok := bindCreds(c)
	if !ok {
		return
	}
	ip, ua := reqInfo(c)
	ad, toks, err := h.auth.Login(c.Request.Context(), email, password, ip, ua)
	if err != nil {
		c.JSON(http.StatusUnauthorized, gin.H{"error": err.Error()})
		return
	}
	h.auth.SetCookies(c, toks)
	c.JSON(http.StatusOK, gin.H{"message": "logged in", "userid": ad.Id, "email": ad.Email})
}

func (h *AuthHandlers) Refresh(c *gin.Context) {
	raw, err := c.Cookie(fb5.RefreshCookieName)
	if err != nil || raw == "" {
		h.auth.ClearCookies(c)
		c.JSON(http.StatusUnauthorized, gin.H{"error": "missing refresh token"})
		return
	}
	toks, err := h.auth.Refresh(c.Request.Context(), raw)
	if err != nil {
		h.auth.ClearCookies(c)
		c.JSON(http.StatusUnauthorized, gin.H{"error": "invalid or expired refresh token"})
		return
	}
	h.auth.SetCookies(c, toks)
	c.JSON(http.StatusOK, gin.H{"message": "refreshed"})
}

func (h *AuthHandlers) Logout(c *gin.Context) {
	if raw, err := c.Cookie(fb5.RefreshCookieName); err == nil {
		h.auth.Logout(c.Request.Context(), raw)
	}
	h.auth.ClearCookies(c)
	c.JSON(http.StatusOK, gin.H{"message": "logged out"})
}

// Me expects the Req middleware before it.
func (h *AuthHandlers) Me(c *gin.Context) {
	c.JSON(http.StatusOK, gin.H{
		"userid":    c.GetString("userid"),
		"email":     c.GetString("email"),
		"sub":       c.GetString("sub"),
		"vfy":       c.GetBool("vfy"),
		"providers": c.GetStringSlice("providers"),
	})
}

// echoLink includes the clickable link in the response when not in
// production (dev has no mail — the link stands in for the email).
func (h *AuthHandlers) echoLink(c *gin.Context, kind, token, msg string) {
	if h.auth.IsProd() {
		c.JSON(http.StatusOK, gin.H{"message": msg})
		return
	}
	c.JSON(http.StatusOK, gin.H{"message": msg, "link": h.auth.LinkURL(kind, token)})
}

// sendLink is the shared issue path for forgot/shop/verify-send.
func (h *AuthHandlers) sendLink(c *gin.Context, kind, msg string) {
	email, ok := bindEmail(c)
	if !ok {
		return
	}
	token, err := h.auth.IssueLink(c.Request.Context(), email, kind)
	if err != nil {
		if errors.Is(err, fb5.ErrCooldown) {
			c.JSON(http.StatusTooManyRequests, gin.H{"error": err.Error()})
			return
		}
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	h.echoLink(c, kind, token, msg)
}

func (h *AuthHandlers) Forgot(c *gin.Context) {
	h.sendLink(c, "reset", "reset link sent")
}

func (h *AuthHandlers) VerifySend(c *gin.Context) {
	h.sendLink(c, "verify", "verification link sent")
}

func (h *AuthHandlers) ShopLogin(c *gin.Context) {
	h.sendLink(c, "login", "sign-in link sent")
}

// Reset accepts {email, code, password} (legacy) or {token, password} (link).
func (h *AuthHandlers) Reset(c *gin.Context) {
	var req struct {
		Email    string `json:"email"`
		Code     string `json:"code"`
		Token    string `json:"token"`
		Password string `json:"password"`
	}
	if err := c.ShouldBindJSON(&req); err != nil || req.Password == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "password required"})
		return
	}
	var err error
	if req.Token != "" {
		err = h.auth.ResetByLink(c.Request.Context(), req.Token, req.Password)
	} else if req.Email != "" && req.Code != "" {
		err = h.auth.Reset(c.Request.Context(), req.Email, req.Code, req.Password)
	} else {
		c.JSON(http.StatusBadRequest, gin.H{"error": "token or (email + code) required"})
		return
	}
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"message": "password reset — log in with the new password"})
}

// VerifyConfirm is the link target for email verification.
func (h *AuthHandlers) VerifyConfirm(c *gin.Context) {
	if err := h.auth.VerifyByLink(c.Request.Context(), c.Query("t")); err != nil {
		c.Redirect(http.StatusFound, h.frontendURL+"/auth/core?err="+url.QueryEscape("verify link invalid or expired"))
		return
	}
	c.Redirect(http.StatusFound, h.frontendURL+"/auth/core?verified=1")
}

// ResetConfirm is the link target for password reset — hands the token to the
// forgot page which collects the new password.
func (h *AuthHandlers) ResetConfirm(c *gin.Context) {
	t := c.Query("t")
	if t == "" {
		c.Redirect(http.StatusFound, h.frontendURL+"/auth/forgot?err="+url.QueryEscape("missing token"))
		return
	}
	c.Redirect(http.StatusFound, h.frontendURL+"/auth/forgot?t="+url.QueryEscape(t))
}

// ShopConfirm is the link target for magic sign-in — logs in and lands home.
func (h *AuthHandlers) ShopConfirm(c *gin.Context) {
	ip, ua := reqInfo(c)
	if _, toks, err := h.auth.ShopByLink(c.Request.Context(), c.Query("t"), ip, ua); err != nil {
		c.Redirect(http.StatusFound, h.frontendURL+"/auth/magic?err="+url.QueryEscape("sign-in link invalid or expired"))
		return
	} else {
		h.auth.SetCookies(c, toks)
	}
	c.Redirect(http.StatusFound, h.frontendURL+"/")
}

func (h *AuthHandlers) Verify(c *gin.Context) {
	var req struct {
		Email string `json:"email"`
		Code  string `json:"code"`
	}
	if err := c.ShouldBindJSON(&req); err != nil || req.Email == "" || req.Code == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "email and code required"})
		return
	}
	if err := h.auth.VerifyEmail(c.Request.Context(), req.Email, req.Code); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"message": "email verified"})
}

func (h *AuthHandlers) Pass(c *gin.Context) {
	var req struct {
		Old string `json:"old"`
		New string `json:"new"`
	}
	if err := c.ShouldBindJSON(&req); err != nil || req.Old == "" || req.New == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "old and new password required"})
		return
	}
	if err := h.auth.ChangePass(c.Request.Context(), c.GetString("userid"), req.Old, req.New); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"message": "password changed"})
}

// PassAdd sets a password for accounts that have none (google/shop).
func (h *AuthHandlers) PassAdd(c *gin.Context) {
	var req struct {
		New string `json:"new"`
	}
	if err := c.ShouldBindJSON(&req); err != nil || req.New == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "new password required"})
		return
	}
	if err := h.auth.AddPass(c.Request.Context(), c.GetString("userid"), req.New); err != nil {
		status := http.StatusBadRequest
		if errors.Is(err, fb5.ErrHasPass) {
			status = http.StatusConflict
		}
		c.JSON(status, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"message": "password added"})
}

func (h *AuthHandlers) ShopVerify(c *gin.Context) {
	var req struct {
		Email string `json:"email"`
		Code  string `json:"code"`
	}
	if err := c.ShouldBindJSON(&req); err != nil || req.Email == "" || req.Code == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "email and code required"})
		return
	}
	ip, ua := reqInfo(c)
	ad, toks, err := h.auth.ShopVerify(c.Request.Context(), req.Email, req.Code, ip, ua)
	if err != nil {
		c.JSON(http.StatusUnauthorized, gin.H{"error": err.Error()})
		return
	}
	h.auth.SetCookies(c, toks)
	c.JSON(http.StatusOK, gin.H{"message": "logged in", "userid": ad.Id, "email": ad.Email})
}

func AdminSign(c *gin.Context) {
	var req struct {
		Nonce string `json:"nonce"`
		Sig   string `json:"sig"`
	}
	if err := c.ShouldBindJSON(&req); err != nil || req.Nonce == "" || req.Sig == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "nonce and sig required"})
		return
	}
	if err := fb5.AdminSign(c.Request.Context(), req.Nonce, req.Sig); err != nil {
		c.JSON(http.StatusUnauthorized, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"message": "verified"})
}

const oauthStateCookie = "oauth_state"

func (h *AuthHandlers) GoogleStart(c *gin.Context) {
	raw := make([]byte, 32)
	if _, err := rand.Read(raw); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "could not start oauth"})
		return
	}
	state := base64.RawURLEncoding.EncodeToString(raw)

	http.SetCookie(c.Writer, &http.Cookie{
		Name: oauthStateCookie, Value: state, Path: "/auth/callback",
		HttpOnly: true, Secure: true, SameSite: http.SameSiteLaxMode,
		MaxAge: int((10 * time.Minute).Seconds()),
	})

	authURL, err := h.auth.GoogleURL(state)
	if err != nil {
		c.JSON(http.StatusServiceUnavailable, gin.H{"error": err.Error()})
		return
	}
	c.Redirect(http.StatusFound, authURL)
}

func (h *AuthHandlers) GoogleCallback(c *gin.Context) {
	if oauthErr := c.Query("error"); oauthErr != "" {
		c.Redirect(http.StatusFound, h.frontendURL+"/auth?err="+url.QueryEscape(oauthErr))
		return
	}

	code := c.Query("code")
	state := c.Query("state")
	stateCookie, err := c.Cookie(oauthStateCookie)
	if code == "" || err != nil || stateCookie == "" || stateCookie != state {
		c.Redirect(http.StatusFound, h.frontendURL+"/auth?err="+url.QueryEscape("oauth state mismatch"))
		return
	}
	http.SetCookie(c.Writer, &http.Cookie{
		Name: oauthStateCookie, Value: "", Path: "/auth/callback",
		HttpOnly: true, Secure: true, SameSite: http.SameSiteLaxMode,
		MaxAge: -1,
	})

	ip, ua := reqInfo(c)
	ad, toks, err := h.auth.GoogleLogin(c.Request.Context(), code, ip, ua)
	if err != nil {
		c.Redirect(http.StatusFound, h.frontendURL+"/auth?err="+url.QueryEscape("google login failed"))
		return
	}
	h.auth.SetCookies(c, toks)
	c.Redirect(http.StatusFound, h.frontendURL+"/auth?userid="+url.QueryEscape(ad.Id))
}
