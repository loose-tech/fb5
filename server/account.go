package server

import (
	"database/sql"
	"errors"
	"fmt"
	"log/slog"

	"github.com/gin-gonic/gin"
	"github.com/loose-tech/fb5"
)

var UpdateAccountH gin.HandlerFunc = func(ctx *gin.Context) {}
var PurchaseTicketsH gin.HandlerFunc = func(ctx *gin.Context) {}
var InvitedH gin.HandlerFunc = func(ctx *gin.Context) {}

// use the reset password that we made
var ResetH gin.HandlerFunc = func(ctx *gin.Context) {
	// var email = ctx.Query("email")
	// type resetData struct {
	// 	Pass string
	// }
	//
	// if err := a.RedeemCode(ctx, email, "reset", code); err != nil {
	// 	return err
	// }
	// nh, err := fb5.HashPassword(newPass, defaultParams)
	// if err != nil {
	// 	return err
	// }
	// res, err := a.db.ExecContext(ctx,
	// 	`UPDATE auth SET hash = $1, up = now() WHERE email = $2`, nh, norm(email),
	// )
	// if err != nil {
	// 	return err
	// }
	// if n, _ := res.RowsAffected(); n == 0 {
	// 	return ErrNoUser
	// }
}

func MeH(ctx *gin.Context) {
	userid := ctx.GetString("userid")
	fmt.Scanf("the userid is %s", userid)
	acc, err := fb5.GetAccountById(ctx, db, userid)
	if err != nil {
		slog.Error("failed to get account by id", "err", err)
		if errors.Is(err, sql.ErrNoRows) {
			ctx.JSON(404, gin.H{"success": false, "error": fmt.Errorf("account not found")})
			return
		}
	}

	ctx.JSON(200, gin.H{"success": false, "data": acc})
	return
}
