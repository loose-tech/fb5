package main

import (
	"context"
	"fmt"
	"log"
	"net/http"
	"os"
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

	// sample auth middleware — swap for real session middleware later
	withUser := func(c *gin.Context) {
		c.Set("user_id", "demo")
		c.Next()
	}

	serve.GET("/healthz", func(c *gin.Context) {
		c.JSON(http.StatusOK, gin.H{"status": "ok"})
	})
	serve.GET("/auth", server.AuthH, func(ctx *gin.Context) { ctx.AbortWithStatus(200) })
	serve.POST("/signup", server.AuthenticateH("signup"))
	serve.POST("/login", server.AuthenticateH("login"))

	if vault != nil {
		// file -> send -> saveFile; view states read metadata flags
		serve.POST("/upload", withUser, server.UploadH(vault))
		serve.GET("/view", withUser, server.ViewH(vault, repo))
	} else {
		serve.GET("/view", func(c *gin.Context) {
			c.JSON(http.StatusServiceUnavailable, gin.H{"error": "s3 not configured"})
		})
	}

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
