package server

import (
	"database/sql"

	"github.com/redis/go-redis/v9"
)

var db *sql.DB
var rdb *redis.Client

func Init(_db *sql.DB) {
	db = _db
}
