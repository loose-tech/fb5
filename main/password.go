package main

import (
	"github.com/gin-gonic/gin"
	"github.com/loose-tech/fb5/server"
)

func setupPassword(e *gin.Engine) {
	e.Group("/password")
	// for those who has password that does not exists
	e.POST("/", server.AuthNoProvidersRequiredH, server.AppendPassH)

}
