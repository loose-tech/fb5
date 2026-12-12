package main

import (
	"context"
	"fmt"
	"log"
	"net/http"
	"os"
	"strings"
	"sync"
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

// memRepo — sample in-memory fb5.Repo (swap for a DB-backed repo later).
// Public/private comes from the upload request, not forced here.
type memRepo struct {
	mu   sync.Mutex
	recs map[string]fb5.FileRecord
}

func newMemRepo() *memRepo { return &memRepo{recs: make(map[string]fb5.FileRecord)} }

func (m *memRepo) Create(_ context.Context, rec fb5.FileRecord) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.recs[rec.ID] = rec
	return nil
}

func (m *memRepo) Get(_ context.Context, id string) (fb5.FileRecord, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	rec, ok := m.recs[id]
	if !ok {
		return fb5.FileRecord{}, fb5.ErrFileNotFound
	}
	return rec, nil
}

func (m *memRepo) UpdateStatus(_ context.Context, id string, status fb5.SecurityStatus, reason string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	rec, ok := m.recs[id]
	if !ok {
		return fb5.ErrFileNotFound
	}
	rec.Status = status
	rec.Reason = reason
	m.recs[id] = rec
	return nil
}

func (m *memRepo) List() []fb5.FileRecord {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make([]fb5.FileRecord, 0, len(m.recs))
	for _, r := range m.recs {
		out = append(out, r)
	}
	return out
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

	gin.SetMode(gin.ReleaseMode)

	serve := gin.New()
	serve.Use(gin.Logger(), gin.Recovery(), cors())

	// root healthz for the compose healthcheck (wget localhost:8081/healthz)
	serve.GET("/healthz", func(c *gin.Context) {
		c.JSON(http.StatusOK, gin.H{"status": "ok"})
	})

	repo := newMemRepo()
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

	// nginx forwards /api/* as-is (no prefix strip), so routes live under /api
	api := serve.Group("/api")
	{
		api.GET("/healthz", func(c *gin.Context) {
			c.JSON(http.StatusOK, gin.H{"status": "ok"})
		})
		api.GET("/auth", server.AuthH)
		api.POST("/signup", server.AuthenticateH("signup"))
		api.POST("/login", server.AuthenticateH("login"))

		if vault != nil {
			// existing handlers from server/upload.go
			api.POST("/upload", withUser, server.UploadH(vault))
			api.GET("/view", server.NewViewHandler(vault))

			api.POST("/finalize/:id", func(c *gin.Context) {
				status, err := vault.Finalize(c.Request.Context(), c.Param("id"))
				if err != nil {
					c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
					return
				}
				c.JSON(http.StatusOK, gin.H{"status": status})
			})

			// list uploaded files (sample owner = demo)
			api.GET("/files", func(c *gin.Context) {
				type fileInfo struct {
					FileID  string             `json:"fileId"`
					Name    string             `json:"name"`
					Status  fb5.SecurityStatus `json:"status"`
					URL     string             `json:"url"`
					Warning string             `json:"warning,omitempty"`
				}
				out := make([]fileInfo, 0)
				for _, rec := range repo.List() {
					view, err := vault.View(c.Request.Context(), rec.ID, fb5.ViewOptions{ViewerID: "demo"})
					if err != nil && view.URL == "" {
						continue
					}
					out = append(out, fileInfo{
						FileID:  rec.ID,
						Name:    rec.DisplayName,
						Status:  rec.Status,
						URL:     view.URL,
						Warning: view.Warning,
					})
				}
				c.JSON(http.StatusOK, out)
			})
		} else {
			api.GET("/files", func(c *gin.Context) {
				c.JSON(http.StatusServiceUnavailable, gin.H{"error": "s3 not configured"})
			})
		}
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
