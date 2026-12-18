package server

import (
	"net/http"

	"github.com/gin-gonic/gin"
	"github.com/loose-tech/fb5"
)

// change passwordh
var ChangePassH gin.HandlerFunc = func(ctx *gin.Context) {
	var req struct {
		Old string `json:"old"`
		New string `json:"new"`
	}
	if err := ctx.ShouldBindJSON(&req); err != nil || req.Old == "" || req.New == "" {
		ctx.JSON(http.StatusBadRequest, gin.H{"error": "old and new password required"})
		return
	}
	if err := fb5.ChangePass(db, ctx.Request.Context(), ctx.GetString("userid"), req.Old, req.New); err != nil {
		ctx.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	ctx.JSON(http.StatusOK, gin.H{"message": "password changed"})
}

// PassAdd sets a password for accounts that have none (google/shop).
var AppendPassH gin.HandlerFunc = func(ctx *gin.Context) {
	var req struct {
		New string `json:"new"`
	}
	if err := ctx.ShouldBindJSON(&req); err != nil || req.New == "" {
		ctx.JSON(http.StatusBadRequest, gin.H{"error": "new password required"})
		return
	}

	nh, err := fb5.HashPassword(req.New, fb5.DefaultParams)
	if err != nil {
		ctx.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
	}
	_, err = db.ExecContext(ctx, `UPDATE auth SET hash = $1, up = now() WHERE id = $2 WHERE hash = ''`, nh, ctx.GetString("userid"))
	ctx.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
	return

	ctx.JSON(http.StatusOK, gin.H{"message": "password added"})
}

// reset password
