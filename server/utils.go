package server

import (
	"database/sql"
	"log/slog"
	"net/http"

	"github.com/gin-gonic/gin"
	"github.com/loose-tech/fb5"
)

func GetData(ctx *gin.Context, data any) error {
	if err := ctx.ShouldBindJSON(&data); err != nil {
		ctx.JSON(http.StatusUnprocessableEntity, gin.H{"success": false, "message": "invalid data"})
		return err
	}
	return nil
}

// RESPONSE
type Response struct {
	Success bool
	Msg     string
	Err     string
	Data    any
}

func (r *Response) With(data any) *Response {
	r.Data = data
	return r
}

func (r *Response) S() *Response {
	r.Success = true
	return r
}
func S() *Response {
	return Res().S()
}

func (r *Response) M(msg string) *Response {
	r.Msg = msg
	return r
}

func (r *Response) E(err string) *Response {
	r.Err = err
	return r
}

func (r *Response) Set(msg, err string) *Response {
	r.Msg = msg
	r.Err = err
	return r
}

// something went wrong
func SW() *Response {
	r := Res()
	r.M("something went wrong")
	return r
}
func Res() *Response {
	return &Response{}
}

func (r *Response) Send(ctx *gin.Context, status int) {
	ctx.JSON(status, r)
}

// internal error
func IE(ctx *gin.Context, err string) {
	Res().Set("something went wrong", err).Send(ctx, 500)
}

func NF(ctx *gin.Context, msg string) {
	Res().Set(msg, "data not found").Send(ctx, 404)
}

func NewTx(ctx *gin.Context) *sql.Tx {
	tx := fb5.NewTx()
	if tx == nil {
		IE(ctx, "internal error")
	}
	return tx
}

func Commit(ctx *gin.Context, tx *sql.Tx) error {
	if err := tx.Commit(); err != nil {
		slog.Error("failed to commit tx", "err", err)
		SW().Send(ctx, 400)
		return err
	}
	return nil
}
