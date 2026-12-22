package fb5

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"database/sql"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"log"
	"log/slog"
	"math/big"
	"os"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	_ "github.com/jackc/pgx/v5/stdlib"
	"github.com/redis/go-redis/v9"
	"golang.org/x/crypto/argon2"
)

var db *sql.DB
var rdb *redis.Client
var jwtSecret = os.Getenv("JWT_SECRET")
var JwtSecret = jwtSecret
var PRODUCTION = os.Getenv("ENV") == "PRODUCTION"
var sender Sender = &TestSender{}
var Secure = false
var APPURL string
var GoogleSecret string = os.Getenv("GOOGLE_CLIENT_SECRET")
var GoogleRedir string = EnvOr("GOOGLE_REDIRECT_URI", "http://localhost:5000/auth/callback")
var GoogleId string = os.Getenv("GOOGLE_CLIENT_ID")

func InitalizeDB(db *sql.DB, rdb *redis.Client) {
	if db == nil || rdb == nil {
		slog.Warn("failed to connect to db")
		panic("db or rdb is nil")
	}
}

func DBs() (*sql.DB, *redis.Client) {
	return db, rdb
}

func InitDbs() (*sql.DB, *redis.Client) {
	Init()
	return db, rdb
}

// the url of the client
var clientUrl = os.Getenv("CLIENT_URL")

func init() {

	if jwtSecret == "" {
		jwtSecret = "jwtSecret"
	}
	if clientUrl == "" {
		clientUrl = "http://localhost:5000"
	}
	APPURL = EnvOr("APP_URL", "https://localhost:5173")

}

// OpenDB opens a pgx pool from DB_URL (default: local bentadb).
// Caller decides what to do on error — no log.Fatal here so tests
// don't require a live database.
func opendb() (*sql.DB, error) {
	dsn := os.Getenv("DB_URL")
	if dsn == "" {
		dsn = "postgres://postgres:Password1@localhost:53809/benta?sslmode=disable"
	}

	var err error
	db, err = sql.Open("pgx", dsn)
	if err != nil {
		return nil, fmt.Errorf("open db: %w", err)
	}

	// tune pool limits to avoid exhausting postgresql connections.
	db.SetMaxOpenConns(10)
	db.SetMaxIdleConns(5)
	db.SetConnMaxLifetime(30 * time.Minute)

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := db.PingContext(ctx); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("ping db: %w", err)
	}

	// bring a fresh database up to schema so tests and tools that open the
	// db directly (./dev test -db) don't need a server boot first
	mctx, mcancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer mcancel()
	if err := RunMigrations(mctx, db); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("migrate db: %w", err)
	}

	return db, nil
}

// open redis
func openrdb() (*redis.Client, error) {
	rawURL := os.Getenv("RDB_URL")
	if rawURL == "" {
		rawURL = "redis://localhost:6379"
	}

	opts, err := redis.ParseURL(rawURL)
	if err != nil {
		return nil, fmt.Errorf("parse redis url: %w", err)
	}

	rdb := redis.NewClient(opts)

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := rdb.Ping(ctx).Err(); err != nil {
		_ = rdb.Close()
		return nil, fmt.Errorf("ping redis: %w", err)
	}

	return rdb, nil
}

func Init() {
	var err error
	db, err = opendb()
	if err != nil {
		panic(fmt.Sprintf("failed to connect to db %s", err.Error()))
	}
	rdb, err = openrdb()
	if err != nil {
		panic(fmt.Sprintf("failed to connect to rdb %s", err.Error()))
	}
}

type DB interface {
	ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error)
	QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error)
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
	Exec(query string, args ...any) (sql.Result, error)
	Query(query string, args ...any) (*sql.Rows, error)
	QueryRow(query string, args ...any) *sql.Row
}

// password hashing

type Argon2Params struct {
	Memory      uint32
	Time        uint32
	Parallelism uint8
	SaltLength  uint32
	KeyLength   uint32
}

var DefaultParams = Argon2Params{
	Memory:      64 * 1024, // 64 MiB
	Time:        3,
	Parallelism: 2,
	SaltLength:  16,
	KeyLength:   32,
}

var defaultParams = DefaultParams

func HashPassword(password string, p Argon2Params) (string, error) {
	salt := make([]byte, p.SaltLength)
	if _, err := rand.Read(salt); err != nil {
		return "", err
	}

	hash := argon2.IDKey([]byte(password), salt, p.Time, p.Memory, p.Parallelism, p.KeyLength)

	encoded := fmt.Sprintf(
		"$argon2id$v=%d$m=%d,t=%d,p=%d$%s$%s",
		argon2.Version,
		p.Memory,
		p.Time,
		p.Parallelism,
		base64.RawStdEncoding.EncodeToString(salt),
		base64.RawStdEncoding.EncodeToString(hash),
	)
	return encoded, nil
}

func VerifyPassword(password, encodedHash string) (bool, error) {
	parts := strings.Split(encodedHash, "$")
	if len(parts) != 6 || parts[1] != "argon2id" {
		return false, errors.New("invalid argon2id hash format")
	}

	var version int
	if _, err := fmt.Sscanf(parts[2], "v=%d", &version); err != nil || version != argon2.Version {
		return false, errors.New("unsupported argon2 version")
	}

	var p Argon2Params
	for _, param := range strings.Split(parts[3], ",") {
		kv := strings.SplitN(param, "=", 2)
		if len(kv) != 2 {
			return false, errors.New("invalid argon2 parameter")
		}
		switch kv[0] {
		case "m":
			v, err := strconv.ParseUint(kv[1], 10, 32)
			if err != nil {
				return false, err
			}
			p.Memory = uint32(v)
		case "t":
			v, err := strconv.ParseUint(kv[1], 10, 32)
			if err != nil {
				return false, err
			}
			p.Time = uint32(v)
		case "p":
			v, err := strconv.ParseUint(kv[1], 10, 8)
			if err != nil {
				return false, err
			}
			p.Parallelism = uint8(v)
		}
	}

	salt, err := base64.RawStdEncoding.DecodeString(parts[4])
	if err != nil {
		return false, err
	}
	expectedHash, err := base64.RawStdEncoding.DecodeString(parts[5])
	if err != nil {
		return false, err
	}

	computedHash := argon2.IDKey([]byte(password), salt, p.Time, p.Memory, p.Parallelism, uint32(len(expectedHash)))
	return subtle.ConstantTimeCompare(expectedHash, computedHash) == 1, nil
}

func GenCode() string {
	// randCode returns a zero-padded 6-digit numeric code ("000000"-"999999").
	n, err := rand.Int(rand.Reader, big.NewInt(1_000_000))
	if err != nil {
		log.Fatal(err)
	}
	return fmt.Sprintf("%06d", n.Int64())

}

// for referral

const lowerAlpha = "abcdefghijklmnopqrstuvwxyz"

func randLower() (byte, error) {
	n, err := rand.Int(rand.Reader, big.NewInt(int64(len(lowerAlpha))))
	if err != nil {
		return 0, err
	}
	return lowerAlpha[n.Int64()], nil
}

// RandRef returns a reference string in the format "aaa-0000a".
func RandRef() (string, error) {
	var p1 [3]byte
	for i := range p1 {
		c, err := randLower()
		if err != nil {
			return "", err
		}
		p1[i] = c
	}

	digits, err := rand.Int(rand.Reader, big.NewInt(10_000))
	if err != nil {
		return "", err
	}

	last, err := randLower()
	if err != nil {
		return "", err
	}

	return fmt.Sprintf("%s-%04d%c", string(p1[:]), digits.Int64(), last), nil
}

// password strenght
var (
	ErrPasswordTooShort = errors.New("password must be at least 8 characters")
	ErrPasswordNoUpper  = errors.New("password must contain at least one uppercase letter")
	ErrPasswordNoDigit  = errors.New("password must contain at least one number")
)

func CheckPassword(password string) error {
	if utf8.RuneCountInString(password) < 8 {
		return ErrPasswordTooShort
	}

	var hasUpper, hasDigit bool
	for _, r := range password {
		switch {
		case unicode.IsUpper(r):
			hasUpper = true
		case unicode.IsDigit(r):
			hasDigit = true
		}
		if hasUpper && hasDigit {
			return nil
		}
	}

	if !hasUpper {
		return ErrPasswordNoUpper
	}
	return ErrPasswordNoDigit
}

func EnvOr(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}

// the auth

func Norm(email string) string {
	return strings.ToLower(strings.TrimSpace(email))
}

func ValidEmail(email string) bool {
	return email != "" && strings.Contains(email, "@") && !strings.ContainsAny(email, " \t\n")
}

func RandToken(nBytes int) (string, error) {
	b := make([]byte, nBytes)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(b), nil
}

func RandCode() string {
	b := make([]byte, 6)
	if _, err := rand.Read(b); err != nil {
		return "000000"
	}
	for i := range b {
		b[i] = '0' + b[i]%10
	}
	return string(b)
}

func Sha256Hex(s string) string {
	sum := sha256.Sum256([]byte(s))
	return hex.EncodeToString(sum[:])
}

// tx and db

// tx with response
func NewTx() *sql.Tx {
	tx, err := db.Begin()
	if err != nil {
		slog.Error("failed to start tx", "err", err)
		return nil
	}
	return tx
}

func Concat(sep string, values ...any) string {
	if len(values) > 0 {
		text := ""
		for _, value := range values {
			toappend := fmt.Sprintf("%s%s", sep, value)
			text += toappend
		}
		return text
	}
	return ""
}

// concat
func Concat2(values ...any) string {
	return Concat(":", values...)
}
