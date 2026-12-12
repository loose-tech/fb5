package server

import (
	"net/http"

	"github.com/gin-gonic/gin"
)

func GetData(ctx *gin.Context, data any) error {
	if err := ctx.ShouldBindJSON(&data); err != nil {
		ctx.JSON(http.StatusUnprocessableEntity, gin.H{"success": false, "msg": "invalid data"})
		return err
	}
	return nil
}
