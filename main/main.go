package main

import (
	"context"
	"fmt"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/loose-tech/fb5"
	"github.com/loose-tech/fb5/server"
)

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

	quarantine := envOr("S3_QUARANTINE_BUCKET", "quarantine")
	clean := envOr("S3_CLEAN_BUCKET", "clean-cdn")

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

func envOr(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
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
	db, err := fb5.OpenDB()
	if err != nil {
		log.Fatalf("db: %v", err)
	}
	defer db.Close()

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
			QuarantineBucket: envOr("S3_QUARANTINE_BUCKET", "quarantine"),
			CleanBucket:      envOr("S3_CLEAN_BUCKET", "clean-cdn"),
			CDNBaseURL:       envOr("CDN_BASE_URL", "http://localhost:9008/cdn"),
			SigningSecret:    []byte(envOr("CDN_SIGNING_SECRET", "dev-secret-change-in-prod")),
			MaxSizeBytes:     20 << 20,
		})
	}

	// own auth: core (password+google) / shop (magic) / admin (ed25519)
	authSvc := fb5.NewAuth(
		db,
		envOr("AUTH_JWT_SECRET", "dev-jwt-secret"),
		envOr("AUTH_COOKIE_SAMESITE", "none") == "lax",
		os.Getenv("APP_ENV") == "production",
		os.Getenv("GOOGLE_CLIENT_ID"),
		os.Getenv("GOOGLE_CLIENT_SECRET"),
		envOr("GOOGLE_REDIRECT_URI", "http://localhost:5000/auth/callback"),
		envOr("APP_URL", "http://localhost:5173"),
		envOr("REDIS_ADDR", "localhost:6379"),
		fb5.NewSender(),
	)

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

	ah := server.NewAuthHandlers(authSvc, envOr("APP_URL", "http://localhost:5173"))
	serve.POST("/signup", ah.Signup)
	serve.POST("/login", ah.Login)
	serve.POST("/refresh", ah.Refresh)
	serve.POST("/logout", ah.Logout)
	serve.GET("/me", authSvc.Req(), ah.Me)
	serve.POST("/forgot", ah.Forgot)
	serve.POST("/reset", ah.Reset)
	serve.GET("/reset/confirm", ah.ResetConfirm)
	serve.GET("/verify/confirm", ah.VerifyConfirm)
	serve.GET("/shop/confirm", ah.ShopConfirm)
	serve.POST("/verify/send", ah.VerifySend)
	serve.POST("/verify", ah.Verify)
	serve.POST("/pass", authSvc.Req(), ah.Pass)
	serve.POST("/pass/add", authSvc.Req(), ah.PassAdd)
	serve.GET("/auth/google", ah.GoogleStart)
	serve.GET("/auth/callback", ah.GoogleCallback)
	serve.POST("/shop", ah.ShopLogin)
	serve.POST("/shop/verify", ah.ShopVerify)

	if vault != nil {
		// file -> send -> saveFile; view states read metadata flags
		serve.POST("/upload", authSvc.Req(), server.UploadH(vault))
		serve.GET("/view", authSvc.Req(), server.ViewH(vault, repo))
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

	group.POST("/sign", server.AdminSign)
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
