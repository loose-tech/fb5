package server

import (
	"database/sql"
	"errors"
	"log/slog"
	"net/http"

	"github.com/gin-gonic/gin"
	"github.com/loose-tech/fb5"
	"github.com/redis/go-redis/v9"
)

var db *sql.DB
var rdb *redis.Client

func Init() {
	db, rdb = fb5.DBs()
}
func GetData(ctx *gin.Context, data any) error {
	if err := ctx.ShouldBindJSON(&data); err != nil {
		ctx.JSON(http.StatusUnprocessableEntity, gin.H{"success": false, "message": "invalid data"})
		return err
	}
	return nil
}

// RESPONSE
type Response struct {
	Success bool   `json:"success"`
	Msg     string `json:"msg,omitempty"`
	Err     string `json:"err,omitempty"`
	Data    any    `json:"data,omitempty"`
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

// handler helpers

func mustLogged(ctx *gin.Context) (*fb5.AuthData, error) {
	id := ctx.GetString("userid")
	if !ctx.GetBool("logged") && id == "" {
		Res().Set("not authenticated", "unauthorized").Send(ctx, http.StatusForbidden)
		return nil, sql.ErrNoRows
	}
	ad, err := fb5.GetAuthDataById(ctx, db, id)
	if err != nil {
		slog.Debug("failed to get auth by id", "err", err)
		if errors.Is(err, sql.ErrNoRows) {
			NF(ctx, "no such account")
			return nil, err
		}
		SW().Send(ctx, 400)
		return nil, err
	}

	return ad, nil
}

// this is the new claims
func getClaims(ctx *gin.Context) (*fb5.Claims, error) {
	c, _ := ctx.Get("claim")
	err, _ := ctx.Get("claim-error")
	return c.(*fb5.Claims), err.(error)
}
