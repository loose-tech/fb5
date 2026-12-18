package server

import (
	"database/sql"
	"errors"
	"log/slog"
	"net/http"

	"github.com/gin-gonic/gin"
	"github.com/loose-tech/fb5"
)

// NOTE: its a H
func ShopVerifyH(c *gin.Context) {
	code := c.Query("code")
	if code == "" {
		Res().Set("invalid code", "invalid code").Send(c, 400)
		return
	}
	tx := NewTx(c)
	if tx == nil {
		return
	}
	key := fb5.Concat2("shop", code)
	defer tx.Rollback()
	email, err := rdb.Get(c, key).Result()
	if err != nil {
		slog.Error("failed to set verify code", "err", err)
		SW().Send(c, 400)
		return
	}

	ad, _, err := fb5.AuthByEmail(c, db, email)
	if err != nil {
		slog.Error("has error", "err", err)
		if errors.Is(err, sql.ErrNoRows) {
			NF(c, "no such email found")
			return
		}
		SW().Send(c, 400)
		return
	}

	ip, ua := reqInfo(c)

	toks, err := fb5.NewSession(tx, c, *ad, "shop", ip, ua)
	fb5.SetCookies(c, toks)
	if err != nil {
		c.JSON(http.StatusUnauthorized, gin.H{"error": err.Error()})
		return
	}

	if Commit(c, tx) != nil {
		return
	}
	// fb5.SetCookies(c, toks)
	c.JSON(http.StatusOK, gin.H{"message": "logged in", "userid": ad.Id, "email": ad.Email})
}

func ShopLoginH(ctx *gin.Context) {
	var req struct {
		Email string `json:"email"`
	}
	if GetData(ctx, &req) != nil {
		return
	}
	var email = req.Email
	tx := NewTx(ctx)
	if tx == nil {
		return
	}
	defer tx.Rollback()
	ad, _, err := fb5.AuthByEmail(ctx, tx, email)
	if err != nil {
		slog.Error("failed to retrieve account by email", "email", email, "err", err)
		if errors.Is(err, sql.ErrNoRows) {
			ad.Email = email
			ad.Magic = true
			err := ad.I(db, "", ctx)
			if err != nil {
				slog.Error("failed to save auth data", "err", err)
				SW().Send(ctx, 400)
				return
			}
		} else {

			SW().Send(ctx, 400)
			return
		}
	}
	if !ad.Magic {
		res, err := tx.ExecContext(ctx, "UPDATE auth SET magic = true WHERE id = $1", ad.Id)
		if err != nil {
			slog.Error("failed to update magic status", "err", err)
			SW().Send(ctx, 400)
			return
		}

		if aff, _ := res.RowsAffected(); aff == 0 {
			NF(ctx, "no email has such status")
			return
		}
	}
	code := fb5.NewCode()
	fb5.IssueCode(ctx, email, "shop", code)
	// NOTE: change this sender
	fb5.Sender.SendEmail(&fb5.TestSender{}, ctx, email, "shop login", code)
	if Commit(ctx, tx) == nil {
		return
	}
}
