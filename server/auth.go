package server

import (
	"net/http"

	"github.com/gin-gonic/gin"
	"github.com/loose-tech/fb5"
)

var AuthH gin.HandlerFunc = func(ctx *gin.Context) {
	if !fb5.Logged {
		ctx.AbortWithStatus(400)
	}
	ctx.Next()
}

func AuthenticateH(t string) gin.HandlerFunc {
	return func(ctx *gin.Context) {
		var data fb5.AuthInfo
		if err := GetData(ctx, &data); err != nil {
			return
		}
		if err := fb5.Login(t, data); err != nil {
			ctx.AbortWithStatusJSON(http.StatusBadRequest, gin.H{"success": false, "err": err.Error()})
			return
		}
		data.Password = ""
		*data.RPassword = ""
		fb5.Logged = true
		ctx.AbortWithStatusJSON(http.StatusOK, gin.H{"success": true, "data": data})
	}
}
