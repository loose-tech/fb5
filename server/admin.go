package server

import (
	"github.com/gin-gonic/gin"
	"github.com/loose-tech/fb5"
	"github.com/shopspring/decimal"
)

var hello gin.HandlerFunc = func(ctx *gin.Context) {
	ctx.JSON(200, gin.H{"success": true})
	return
}

var CreateProductH gin.HandlerFunc = func(ctx *gin.Context) {
	product := fb5.NewProduct("test product", "this is just sample", decimal.NewFromFloat(99.95), 2000)
	prod := product.Display()
	Res().S().With(prod).Send(ctx, 201)
	return

}

var UpdateProductH gin.HandlerFunc = func(ctx *gin.Context) {
	product := fb5.NewProduct("test product", "this is just sample", decimal.NewFromFloat(99.95), 2000)
	prod := product.Display()
	ctx.JSON(200, gin.H{"success": true, "data": prod})
	return

}

var DeletedProductH gin.HandlerFunc = func(ctx *gin.Context) {
	product := fb5.NewProduct("test product", "this is just sample", decimal.NewFromFloat(99.95), 2000)
	prod := product.Display()
	ctx.JSON(200, gin.H{"success": true, "data": prod})
	return

}

var CreateOrderH gin.HandlerFunc = func(ctx *gin.Context) {
	productId := ctx.Query("product")
	order, err := fb5.NewOrder(ctx, productId, db)
	if err != nil {
		ctx.JSON(400, gin.H{"success": true, "error": err.Error()})
		return
	}
	ctx.JSON(200, gin.H{"success": true, "data": order})
	return

}

var UpdateOrderH gin.HandlerFunc = func(ctx *gin.Context) {
	productId := ctx.Query("product")
	order, err := fb5.NewOrder(ctx, productId, db)
	if err != nil {
		ctx.JSON(400, gin.H{"success": true, "error": err.Error()})
		return
	}
	ctx.JSON(200, gin.H{"success": true, "data": order})
	return

}
var DeleteOrderH gin.HandlerFunc = func(ctx *gin.Context) {
	productId := ctx.Query("product")
	order, err := fb5.NewOrder(ctx, productId, db)
	if err != nil {
		ctx.JSON(400, gin.H{"success": true, "error": err.Error()})
		return
	}
	ctx.JSON(200, gin.H{"success": true, "data": order})
	return

}

var ApproveOrderH gin.HandlerFunc = func(ctx *gin.Context) {
	productId := ctx.Query("product")
	order, err := fb5.NewOrder(ctx, productId, db)
	if err != nil {
		ctx.JSON(400, gin.H{"success": true, "error": err.Error()})
		return
	}
	ctx.JSON(200, gin.H{"success": true, "data": order})
	return

}

func SetupAdmin(e *gin.Engine) {
	group := e.Group("/products")
	group.POST("/new", AdminSignH, CreateProductH)
	group.POST("/update", UpdateProductH)
	group.DELETE("", DeletedProductH)

	group = e.Group("/order")
	group.POST("/new", CreateOrderH)
	group.POST("/update", UpdateOrderH)
	group.DELETE("", DeleteOrderH)
	group.GET("/state", ApproveOrderH)
}
