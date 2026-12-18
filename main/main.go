package main

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/loose-tech/fb5"
	"github.com/loose-tech/fb5/server"
	"github.com/redis/go-redis/v9"
)

var db *sql.DB
var rdb *redis.Client

// initStorage ensures the S3 buckets exist and the clean bucket is
// anonymously readable (= CDN). Runs on boot so compose works with no
// manual setup and no e2e test run.
func initStorage() *fb5.MinioStore {
	endpoint := os.Getenv("S3_ENDPOINT")
	if endpoint == "" {
		return nil
	}

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	store, err := fb5.NewMinioStore(endpoint,
		os.Getenv("S3_ACCESS_KEY"),
		os.Getenv("S3_SECRET_KEY"),
		false,
	)
	if err != nil {
		log.Printf("s3: %v", err)
		return nil
	}

	quarantine := fb5.EnvOr("S3_QUARANTINE_BUCKET", "quarantine")
	clean := fb5.EnvOr("S3_CLEAN_BUCKET", "clean-cdn")

	for _, b := range []string{quarantine, clean} {
		if err := store.EnsureBucket(ctx, b); err != nil {
			log.Printf("s3: %v", err)
			return nil
		}
	}

	publicRead := fmt.Sprintf(`{
  "Version": "2012-10-17",
  "Statement": [
    {
      "Effect": "Allow",
      "Principal": {"AWS": ["*"]},
      "Action": ["s3:GetObject"],
      "Resource": ["arn:aws:s3:::%s/*"]
    }
  ]
}`, clean)
	if err := store.SetBucketPolicy(ctx, clean, publicRead); err != nil {
		log.Printf("s3: %v", err)
		return nil
	}

	log.Printf("s3: buckets ready (%s private, %s public CDN)", quarantine, clean)
	return store
}

// cors allows cross-origin calls from the vite dev server (5173) and the
// nginx origin (9008). Echoes the request origin, handles preflight.
func cors() gin.HandlerFunc {
	return func(c *gin.Context) {
		if origin := c.GetHeader("Origin"); origin != "" {
			c.Header("Access-Control-Allow-Origin", origin)
			c.Header("Vary", "Origin")
			c.Header("Access-Control-Allow-Methods", "GET, POST, PUT, DELETE, OPTIONS")
			c.Header("Access-Control-Allow-Headers", "Content-Type, Authorization")
			c.Header("Access-Control-Allow-Credentials", "true")
			c.Header("Access-Control-Max-Age", "600")
		}
		if c.Request.Method == http.MethodOptions {
			c.AbortWithStatus(http.StatusNoContent)
			return
		}
		c.Next()
	}
}

func loadAdminPubKey() string {
	if v := strings.TrimSpace(os.Getenv("ADMIN_PUBKEY")); v != "" {
		return v
	}

	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		log.Fatalf("admin pubkey: missing ADMIN_PUBKEY and failed to resolve home dir: %v", err)
	}

	pubPath := filepath.Join("./", ".ssh", "ssh.pub")
	b, err := os.ReadFile(pubPath)
	if err != nil {
		log.Fatalf("admin pubkey: missing ADMIN_PUBKEY and failed to read %s: %v", pubPath, err)
	}

	pub := strings.TrimSpace(string(b))
	if pub == "" {
		log.Fatalf("admin pubkey: %s is empty", pubPath)
	}
	return pub
}

func init() {
	logger := slog.New(slog.NewTextHandler(os.Stdout, &slog.HandlerOptions{
		AddSource: true,
	}))
	slog.SetDefault(logger)
	fb5.SetAdminPubKey(loadAdminPubKey())
}
func main() {
	store := initStorage()

	port := os.Getenv("PORT")
	if port == "" {
		port = "5000"
	}

	serve := gin.New()
	serve.Use(gin.Logger(), gin.Recovery(), cors())

	// postgres from compose — metadata + migrations live here
	var err error
	db, err = fb5.OpenDB()
	if err != nil {
		log.Fatalf("db: %v", err)
	}
	server.SetDB(db)
	fb5.SetDB(db)
	rdb, err = fb5.OpenRedis()
	if err != nil {
		log.Fatalf("rdb: %v", err)
	}
	fb5.SetRDB(rdb)
	server.SetRDB(rdb)
	defer db.Close()
	defer rdb.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	if err := fb5.RunMigrations(ctx, db); err != nil {
		cancel()
		log.Fatalf("migrations: %v", err)
	}
	cancel()

	repo := fb5.NewSQLRepo(db)
	var vault fb5.FileVault
	if store != nil {
		vault = fb5.NewVaultService(fb5.VaultServiceConfig{
			Repo:             repo,
			Store:            store,
			QuarantineBucket: fb5.EnvOr("S3_QUARANTINE_BUCKET", "quarantine"),
			CleanBucket:      fb5.EnvOr("S3_CLEAN_BUCKET", "clean-cdn"),
			CDNBaseURL:       fb5.EnvOr("CDN_BASE_URL", "http://localhost:9008/cdn"),
			SigningSecret:    []byte(fb5.EnvOr("CDN_SIGNING_SECRET", "dev-secret-change-in-prod")),
			MaxSizeBytes:     20 << 20,
		})
	}

	// own auth: core (password+google) / shop (magic) / admin (ed25519)
	// authSvc := fb5.NewAuth(
	// 	db,
	// 	fb5.EnvOr("AUTH_JWT_SECRET", "dev-jwt-secret"),
	// 	true,
	// 	os.Getenv("APP_ENV") == "production",
	// 	os.Getenv("GOOGLE_CLIENT_ID"),
	// 	os.Getenv("GOOGLE_CLIENT_SECRET"),
	// 	"",
	// 	fb5.EnvOr("APP_URL", "http://localhost:5173"),
	// 	fb5.EnvOr("REDIS_ADDR", "localhost:6379"),
	// 	fb5.NewSender(),
	// )

	// dev seed: test@mail.com / Pass1234 + ADMIN_PUBKEY admin (idempotent)
	if os.Getenv("ENV") != "PRODUCTION" {
		seedCtx, seedCancel := context.WithTimeout(context.Background(), 30*time.Second)
		if err := fb5.Seed(seedCtx, db); err != nil {
			log.Printf("seed: %v", err)
		}
		seedCancel()
	}

	serve.GET("/healthz", func(c *gin.Context) {
		c.JSON(http.StatusOK, gin.H{"status": "ok"})
	})

	// ah := server.NewAuthHandlers(authSvc, fb5.EnvOr("APP_URL", "http://localhost:5173"))
	serve.POST("/signup", server.SignupH)
	serve.POST("/login", server.LoginH)
	serve.POST("/refresh", server.Refresh)
	serve.POST("/logout", server.AuthH, server.LogoutH)
	serve.GET("/me", server.AuthH, MeH)
	// serve.GET("/reset/confirm", server.ResetConfirm)
	// serve.GET("/verify/confirm", server.VerifyConfirm)
	serve.GET("/shop/confirm", server.ShopConfirm)
	// serve.POST("/verify/send", server.VerifySend)
	serve.POST("/verify", server.VerifyH)
	serve.GET("/auth/google", server.GoogleStart)
	serve.GET("/auth/callback", server.GoogleCallback)
	serve.POST("/shop", server.ShopLoginH)
	serve.GET("/shop/verify", server.ShopVerifyH)

	if vault != nil {
		// file -> send -> saveFile; view states read metadata flags
		serve.POST("/upload", server.AuthH, server.UploadH(vault))
		serve.GET("/view", server.AuthH, server.ViewH(vault, repo))
	} else {
		serve.GET("/view", func(c *gin.Context) {
			c.JSON(http.StatusServiceUnavailable, gin.H{"error": "s3 not configured"})
		})
	}

	group := serve.Group("/account")
	group.POST("/invite", server.InvitedH)
	group.POST("/update", server.UpdateAccountH)
	group.POST("/purchase", server.PurchaseTicketsH)

	// admin group
	group = serve.Group("/admin")
	group.POST("/sign", server.AdminSignH, func(ctx *gin.Context) {
		server.S().With(gin.H{"verified": true}).Send(ctx, 200)
		return
	})

	group.GET("/sign", server.AdminSignH, func(ctx *gin.Context) {
		server.S().With(gin.H{"verified": true}).Send(ctx, 200)
		return
	})

	server.SetupAdmin(serve)
	srv := &http.Server{
		Addr:              fmt.Sprintf(":%s", port),
		Handler:           serve,
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       15 * time.Second,
		WriteTimeout:      30 * time.Second,
		IdleTimeout:       60 * time.Second,
	}
	if err := srv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
		log.Fatalf("server: %v", err)
	}
}

func MeH(ctx *gin.Context) {
	userid := ctx.GetString("userid")
	fmt.Scanf("the userid is %s", userid)
	acc, err := fb5.GetAccountById(ctx, db, userid)
	if err != nil {
		slog.Error("failed to get account by id", "err", err)
		if errors.Is(err, sql.ErrNoRows) {
			ctx.JSON(404, gin.H{"success": false, "error": fmt.Errorf("account not found")})
			return
		}
	}

	ctx.JSON(200, gin.H{"success": false, "data": acc})
	return
}
