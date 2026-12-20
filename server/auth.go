package server

import (
	"database/sql"
	"errors"
	"fmt"
	"log"
	"log/slog"
	"net/http"
	"net/url"
	"strings"

	"github.com/gin-gonic/gin"
	"github.com/loose-tech/fb5"
	"github.com/redis/go-redis/v9"
)

func SetDB(a *sql.DB) {
	if a == nil {
		log.Fatalf("db is nil")
	}
	db = a
}

func SetRDB(a *redis.Client) {
	if a == nil {
		log.Fatalf("rdb is nil")
	}
	rdb = a
}

// AuthHandlers wires the own-auth service to gin routes:
//
//	core:  POST /signup /login /forgot /reset /verify /pass (auth) GET /auth/google /auth/callback shop:  POST /shop /shop/verify admin: POST /admin/nonce /admin/sign
//	all:   POST /refresh /logout, GET /me (auth)

func reqInfo(c *gin.Context) (ip, ua string) {
	return c.ClientIP(), c.Request.UserAgent()
}

// // NOTE: delte  it after this is shit
// func bindCreds(c *gin.Context) (string, string, bool) {
// 	var req fb5.CredentialsRequest
// 	if err := c.ShouldBindJSON(&req); err != nil || req.Email == "" || req.Password == "" {
// 		c.JSON(http.StatusBadRequest, gin.H{"error": "email and password required"})
// 		return "", "", false
// 	}
// 	return req.Email, req.Password, true
// }
//
// // get code and email
// func bindEmail(c *gin.Context) (string, bool) {
// 	var req struct {
// 		Email string `json:"email"`
// 		Code  string `json:"code"`
// 	}
// 	if err := c.ShouldBindJSON(&req); err != nil || req.Email == "" {
// 		c.JSON(http.StatusBadRequest, gin.H{"error": "email required"})
// 		return "", false
// 	}
// 	return req.Email, true
// }

// set an admin expectations
func AuthH(c *gin.Context) {
	token, err := c.Cookie(fb5.AccessCookieName)
	if err != nil || token == "" {
		if h := c.GetHeader("Authorization"); strings.HasPrefix(h, "Bearer ") {
			token = strings.TrimPrefix(h, "Bearer ")
		}
	}

	ad, err := fb5.UserFromJWT(db, c.Request.Context(), token)
	if err != nil {
		slog.Error("failed to get user from jwt", "err", err)
		if raw, cerr := c.Cookie(fb5.RefreshCookieName); cerr == nil && raw != "" {
			if toks, rerr := fb5.Refresh(db, c.Request.Context(), raw); rerr == nil {
				fb5.SetCookies(c, toks)
				ad, err = fb5.UserFromJWT(db, c.Request.Context(), toks.Access)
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
	fmt.Printf("%+v", ad)
	c.Next()

}

func IsAuthH(ctx *gin.Context) error {
	token, err := ctx.Cookie(fb5.AccessCookieName)
	if err != nil || token == "" {
		if h := ctx.GetHeader("Authorization"); strings.HasPrefix(h, "Bearer ") {
			token = strings.TrimPrefix(h, "Bearer ")
		}
		return err
	}
	ad, err := fb5.UserFromJWT(db, ctx, token)
	if err != nil {
		slog.Error("failed to get user from jwt", "err", err)
		if raw, cerr := ctx.Cookie(fb5.RefreshCookieName); cerr == nil && raw != "" {
			if toks, rerr := fb5.Refresh(db, ctx.Request.Context(), raw); rerr == nil {
				fb5.SetCookies(ctx, toks)
				ad, err = fb5.UserFromJWT(db, ctx.Request.Context(), toks.Access)
				return err
			}
		}
		return err
	}
	if err != nil || ad == nil {
		return err
	}
	ctx.Set("userid", ad.Id)
	ctx.Set("user_id", ad.Id) // legacy key — view.go/upload.go read this
	ctx.Set("email", ad.Email)
	ctx.Set("sub", ad.Sub)
	ctx.Set("logged", true)
	ctx.Next()
	return nil
}

// the signup
func SignupH(ctx *gin.Context) {
	info := fb5.AuthInfo{}
	if GetData(ctx, &info) != nil {
		return
	}
	email := fb5.Norm(info.Email)
	if !fb5.ValidEmail(email) {
		Res().E("invalid email").Send(ctx, http.StatusBadRequest)
		return
	}
	// do the passowrd
	if err := fb5.CheckPassword(info.Password); err != nil {
		Res().E(err.Error()).Send(ctx, http.StatusBadRequest)
		return
	}

	// has password
	hash, err := fb5.HashPassword(info.Password, fb5.DefaultParams)
	if err != nil {
		Res().E(err.Error()).Send(ctx, http.StatusInternalServerError)
		return
	}

	ad := &fb5.AuthData{Email: email}
	acc, err := fb5.NewAccount("")
	if err != nil {
		Res().E(err.Error()).Send(ctx, http.StatusInternalServerError)
		return
	}

	ad.Id = acc.Id
	tx, err := db.BeginTx(ctx.Request.Context(), nil)
	if err != nil {
		Res().E(err.Error()).Send(ctx, http.StatusInternalServerError)
		return
	}
	defer tx.Rollback()

	if err := ad.I(tx, hash, ctx); err != nil {
		Res().E(err.Error()).Send(ctx, http.StatusBadRequest)
		return
	}
	if err := acc.I(tx, ctx); err != nil {
		Res().E(err.Error()).Send(ctx, http.StatusInternalServerError)
		return
	}
	if err := tx.Commit(); err != nil {
		Res().E(err.Error()).Send(ctx, http.StatusInternalServerError)
		return
	}

	ip, ua := reqInfo(ctx)
	toks, err := fb5.NewSession(db, ctx, *ad, "core", ip, ua)
	if err != nil {
		Res().E(err.Error()).Send(ctx, http.StatusInternalServerError)
		return
	}
	fb5.SetCookies(ctx, toks)

	code := fb5.NewCode()
	// send email for verify
	fb5.IssueCode(ctx, email, "auth", code)
	// NOTE: send it
	resp := gin.H{
		"message":  "signed up — verify your email",
		"userid":   ad.Id,
		"email":    ad.Email,
		"verified": false,
	}
	S().With(resp).Send(ctx, 201)
	return
}

func LoginH(ctx *gin.Context) {
	info := fb5.AuthInfo{}
	if GetData(ctx, &info) != nil {
		return
	}
	email := fb5.Norm(info.Email)
	if !fb5.ValidEmail(email) {
		Res().E("invalid email").Send(ctx, http.StatusBadRequest)
		return
	}
	ip, ua := reqInfo(ctx)
	ad, hash, err := fb5.AuthByEmail(ctx, db, email)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			Res().Set(fmt.Sprintf("\"%s\" not found", info.Email), "email not found").Send(ctx, 404)
			return
		}
	}
	ok, err := fb5.VerifyPassword(info.Password, hash)
	if !ok {
		Res().Set("password does not match", "invalid password").Send(ctx, 400)
		return
	}
	toks, err := fb5.NewSession(db, ctx, *ad, "core", ip, ua)
	fb5.SetCookies(ctx, toks)

	ctx.JSON(http.StatusOK, gin.H{"message": "logged in", "userid": ad.Id, "email": ad.Email})
}

func Refresh(c *gin.Context) {
	raw, err := c.Cookie(fb5.RefreshCookieName)
	if err != nil || raw == "" {
		fb5.ClearCookies(c)
		c.JSON(http.StatusUnauthorized, gin.H{"error": "missing refresh token"})
		return
	}
	toks, err := fb5.Refresh(db, c.Request.Context(), raw)
	if err != nil {
		fb5.ClearCookies(c)
		c.JSON(http.StatusUnauthorized, gin.H{"error": "invalid or expired refresh token"})
		return
	}
	fb5.SetCookies(c, toks)
	c.JSON(http.StatusOK, gin.H{"message": "refreshed"})
}

var LogoutH gin.HandlerFunc = func(ctx *gin.Context) {
	_, _ = db.ExecContext(ctx, `DELETE FROM sessions WHERE id = $1`, fb5.Sha256Hex(ctx.GetString("userid")))
	fb5.ClearCookies(ctx)
	ctx.JSON(http.StatusOK, gin.H{"message": "logged out"})
}

// echoLink includes the clickable link in the response when not in
// production (dev has no mail — the link stands in for the email).
// func echoLink(c *gin.Context, kind, token, msg string) {
// 	if fb5.PRODUCTION {
// 		c.JSON(http.StatusOK, gin.H{"message": msg})
// 		return
// 	}
// 	c.JSON(http.StatusOK, gin.H{"message": msg, "link": fb5.LinkURL(kind, token)})
// }

// func Forgot(c *gin.Context) {
// 	sendLink(c, "reset", "reset link sent")
// }
//
// func VerifySend(c *gin.Context) {
// 	sendLink(c, "verify", "verification link sent")
// }
//

// NOTE: this is to verify it using the data types and everythng this is email verification sent by link

// // VerifyConfirm is the link target for email verification.
// func (h *AuthHandlers) VerifyConfirm(c *gin.Context) {
// 	// if err := h.auth.VerifyByLink(c.Request.Context(), c.Query("t")); err != nil {
// 	// 	c.Redirect(http.StatusFound, h.frontendURL+"/auth/core?err="+url.QueryEscape("verify link invalid or expired"))
// 	// 	return
// 	// }
// 	// c.Redirect(http.StatusFound, h.frontendURL+"/auth/core?verified=1")
// 	// should know if its core or shop
// }
//
// // ResetConfirm is the link target for password reset — hands the token to the
// // forgot page which collects the new password.
// // NOTE: this is going to be reset to do it
// func (h *AuthHandlers) ResetConfirm(c *gin.Context) {
// 	t := c.Query("t")
// 	if t == "" {
// 		c.Redirect(http.StatusFound, h.frontendURL+"/auth/forgot?err="+url.QueryEscape("missing token"))
// 		return
// 	}
// 	c.Redirect(http.StatusFound, h.frontendURL+"/auth/forgot?t="+url.QueryEscape(t))
// }

// SHOP VEIFY

// ShopConfirm is the link target for magic sign-in — logs in and lands home.
// NOTE: this is an H this completes the shop login
func ShopConfirm(c *gin.Context) {
	ctx := c.Request.Context()
	ip, ua := reqInfo(c)
	token := c.Query("t")
	email := c.Query("email")
	if email == "" {
		email = c.Query("e")
	}

	if err := fb5.RedeemCode(ctx, fb5.Concat2("login", email), token); err != nil {
		c.Redirect(http.StatusFound, frontendURL+"/auth/magic?err="+url.QueryEscape("sign-in link invalid or expired"))
		return
	}

	ad, _, err := fb5.AuthByEmail(ctx, db, email)
	if errors.Is(err, sql.ErrNoRows) {
		ad = &fb5.AuthData{Email: email, Magic: true}
		if err := ad.I(db, "", ctx); err != nil {
			slog.Error("failed to save new auth", "err", err)
			c.Redirect(http.StatusFound, frontendURL+"/auth/magic?err="+url.QueryEscape("failed to save account"))
			return
		}
	} else if err != nil {
		c.Redirect(http.StatusFound, frontendURL+"/auth/magic?err="+url.QueryEscape("sign-in link invalid or expired"))
		return
	}

	toks, err := fb5.NewSession(db, ctx, *ad, "shop", ip, ua)
	if err != nil {
		c.Redirect(http.StatusFound, frontendURL+"/auth/magic?err="+url.QueryEscape("failed to start session"))
		return
	}

	fb5.SetCookies(c, toks)
	c.Redirect(http.StatusFound, frontendURL+"/")
}

var VerifyH gin.HandlerFunc = func(ctx *gin.Context) {
	code := ctx.Query("code")
	if code == "" {
		SW().Send(ctx, 400)
		return
	}
	if err := fb5.VerifyEmail(ctx, "auth", code); err != nil {
		slog.Error("failed to verify email", "code", code, "err", err)
		SW().Send(ctx, 400)
		return
	}
	ctx.JSON(http.StatusOK, gin.H{"message": "email verified"})
	return
}

// signing as a admin
func AdminSignH(ctx *gin.Context) {
	var req struct {
		Nonce string `json:"nonce"`
		Sig   string `json:"sig"`
	}
	req.Nonce = ctx.Query("nonce")
	req.Sig = ctx.Query("sig")
	if req.Nonce == "" || req.Sig == "" {
		ctx.JSON(http.StatusBadRequest, gin.H{"error": "nonce and sig required"})
		return
	}
	if err := fb5.AdminSign(ctx.Request.Context(), req.Nonce, req.Sig); err != nil {
		ctx.AbortWithStatusJSON(http.StatusUnauthorized, gin.H{"error": err.Error()})
		return
	}
	ctx.Set("is_admin", true)
	ctx.Next()
}

func IsAdminH(ctx *gin.Context) {
	var req struct {
		Nonce string `json:"nonce"`
		Sig   string `json:"sig"`
	}
	req.Nonce = ctx.Query("nonce")
	req.Sig = ctx.Query("sig")
	if req.Nonce == "" || req.Sig == "" {
		ctx.JSON(http.StatusBadRequest, gin.H{"error": "nonce and sig required"})
		return
	}
	if err := fb5.AdminSign(ctx, req.Nonce, req.Sig); err != nil {
		return
	}
	ctx.Set("is_admin", true)
	ctx.Next()
}
