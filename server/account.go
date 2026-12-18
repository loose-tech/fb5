package server

import (
	"github.com/gin-gonic/gin"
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
