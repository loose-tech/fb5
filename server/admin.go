package server

import (
	"database/sql"
	"errors"
	"log/slog"
	"strconv"

	"github.com/gin-gonic/gin"
	"github.com/loose-tech/fb5"
	"github.com/shopspring/decimal"
)

var hello gin.HandlerFunc = func(ctx *gin.Context) {
	ctx.JSON(200, gin.H{"success": true})
	return
}

var CreateProductH gin.HandlerFunc = func(ctx *gin.Context) {
	var data fb5.Product
	if GetData(ctx, &data) != nil {
		return
	}
	if err := data.I(db, ctx); err != nil {
		slog.Error("failed to save new product", "err", err)
		SW().Send(ctx, 400)
		return
	}
	prod := data.Display()
	Res().S().With(prod).Send(ctx, 201)
	return
}

var UpdateProductH gin.HandlerFunc = func(ctx *gin.Context) {
	id := ctx.Query("id")
	if id == "" {
		Res().Set("required id", "no id provided").Send(ctx, 400)
		return
	}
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

// get  products

var GetProductH gin.HandlerFunc = func(ctx *gin.Context) {
	offset, _ := strconv.Atoi(ctx.Query("offset"))
	limit, _ := strconv.Atoi(ctx.Query("limit"))
	if limit == 0 {
		limit = 100
	}
	prod, err := fb5.GetProducts(ctx, db, offset, limit)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			S().With(fb5.ProductList{Items: []fb5.ProductDisplay{}}).Send(ctx, 200)
			return
		}
		SW().Send(ctx, 200)
		slog.Error("failed to get products", "err", err)
		return
	}

	S().With(prod).Send(ctx, 200)

}

func SetupAdmin(e *gin.Engine) {

	group := e.Group("/products")
	// admin

	group.POST("/new", AdminSignH, CreateProductH)
	group.POST("/update", UpdateProductH)
	group.DELETE("", DeletedProductH)
	group.GET("", GetProductH)

	group = e.Group("/order")
	group.POST("/new", CreateOrderH)
	group.POST("/update", UpdateOrderH)
	group.DELETE("", DeleteOrderH)
	group.GET("/state", ApproveOrderH)

	group = e.Group("/admin")

	group.POST("/sign", AdminSignH, func(ctx *gin.Context) {
		S().With(gin.H{"verified": true}).Send(ctx, 200)
		return
	})

	group.GET("/sign", AdminSignH, func(ctx *gin.Context) {
		S().With(gin.H{"verified": true}).Send(ctx, 200)
		return
	})
}
