package server

import (
	"crypto/rand"
	"encoding/base64"
	"log/slog"
	"net/http"
	"net/url"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/loose-tech/fb5"
)

const oauthStateCookie = "oauth_state"

var frontendURL = fb5.APPURL

func GoogleStart(c *gin.Context) {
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

	authURL, err := fb5.GoogleURL(state)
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
	ad, toks, err := fb5.GoogleLogin(tx, c, code, ip, ua)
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
