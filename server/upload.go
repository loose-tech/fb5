package server

import (
	"errors"
	"net/http"
	"strconv"
	"strings"

	"context"

	"github.com/gin-gonic/gin"
	"github.com/loose-tech/fb5"
)

// UploadH accepts raw file bytes (no multipart). Content-Type = the file's
// mime; query params: name=<label>, public=true|false.
// Flow: S3 save -> metadata (pending) -> finalize update; response is the
// ViewResult with the signed (protected) or public CDN URL.
func UploadH(vault fb5.FileVault) gin.HandlerFunc {
	return func(ctx *gin.Context) {
		viewerID := ctx.GetString("user_id") // set by your auth middleware
		if viewerID == "" {
			ctx.JSON(http.StatusUnauthorized, gin.H{"error": "unauthorized"})
			return
		}

		name := strings.TrimSpace(ctx.Query("name"))
		mime := ctx.GetHeader("Content-Type")
		size := ctx.Request.ContentLength
		if name == "" || mime == "" || size <= 0 {
			ctx.JSON(http.StatusBadRequest, gin.H{"error": "name, content-type and non-empty body required"})
			return
		}

		// ?public=true -> state public; otherwise user-bound -> useronly, else protected
		state := fb5.StateProtected
		if parseBoolQuery(ctx, "public", false) {
			state = fb5.StatePublic
		} else {
			state = fb5.StateUser // viewer is authenticated, bind to them
		}

		res, err := vault.Upload(ctx.Request.Context(), fb5.UploadRequest{
			OwnerID:      viewerID,
			User:         &viewerID, // bind file to the authenticated account
			DisplayName:  name,
			DeclaredMIME: mime,
			SizeBytes:    size,
			State:        state,
			Body:         ctx.Request.Body,
		})
		if err != nil {
			switch {
			case errors.Is(err, fb5.ErrInvalidPayload):
				ctx.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
			default:
				ctx.JSON(http.StatusInternalServerError, gin.H{"error": "failed to save file"})
			}
			return
		}

		ctx.JSON(http.StatusCreated, res)
	}
}

func parseBoolQuery(ctx *gin.Context, key string, fallback bool) bool {
	raw, exists := ctx.GetQuery(key)
	if !exists || strings.TrimSpace(raw) == "" {
		return fallback
	}
	parsed, err := strconv.ParseBool(strings.TrimSpace(raw))
	if err != nil {
		return fallback
	}
	return parsed
}

// FileLister is the repo subset ViewH needs. *fb5.SQLRepo satisfies it.
type FileLister interface {
	ListPublic(ctx context.Context) ([]fb5.FileRecord, error)
	ListProtected(ctx context.Context) ([]fb5.FileRecord, error)
	ListByUser(ctx context.Context, userID string) ([]fb5.FileRecord, error)
}

// ViewH reads metadata flags via state:
//
//	?state=public    -> not protected, not user-bound (no auth)
//	?state=protected -> everything protected (must be logged in; middleware sets logged_in)
//	?state=useronly  -> files bound to the authenticated user (ctx user_id)
//	?id=<fileId>     -> single file ViewResult (signed/protected or CDN/public)
//
// Only finalized (clean) files appear in lists — pending rows are temporary.
func ViewH(vault fb5.FileVault, repo FileLister) gin.HandlerFunc {
	return func(ctx *gin.Context) {
		if id := ctx.Query("id"); id != "" {
			viewerID := ctx.GetString("user_id")
			res, err := vault.View(ctx.Request.Context(), id, fb5.ViewOptions{ViewerID: viewerID})
			if err != nil {
				writeViewErr(ctx, err, res)
				return
			}
			ctx.JSON(http.StatusOK, res)
			return
		}

		state := ctx.Query("state")
		var recs []fb5.FileRecord
		var err error

		switch state {
		case "public":
			recs, err = repo.ListPublic(ctx.Request.Context())

		case "protected":
			if !ctx.GetBool("logged_in") {
				ctx.JSON(http.StatusForbidden, gin.H{"error": "login required for protected files"})
				return
			}
			recs, err = repo.ListProtected(ctx.Request.Context())

		case "useronly":
			userID := ctx.GetString("user_id")
			if userID == "" {
				ctx.JSON(http.StatusUnauthorized, gin.H{"error": "unauthorized"})
				return
			}
			recs, err = repo.ListByUser(ctx.Request.Context(), userID)

		default:
			ctx.JSON(http.StatusBadRequest, gin.H{"error": "state must be public, protected or useronly (or pass ?id=)"})
			return
		}

		if err != nil {
			ctx.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
			return
		}

		type row struct {
			FileID       string             `json:"fileId"`
			Name         string             `json:"name"`
			Ext          string             `json:"ext"`
			UploadedDate string             `json:"uploadedDate"`
			Status       fb5.SecurityStatus `json:"status"`
			State        fb5.State          `json:"state"`
			URL          string             `json:"url"`         // view link (inline)
			DownloadURL  string             `json:"downloadUrl"` // download link (original name)
			Blob         string             `json:"blob"`        // the name it's saved with
			Warning      string             `json:"warning,omitempty"`
		}

		out := make([]row, 0, len(recs))
		for _, rec := range recs {
			view, verr := vault.View(ctx.Request.Context(), rec.ID, fb5.ViewOptions{ViewerID: rec.OwnerID})
			url, downloadURL, warning := "", "", ""
			if verr == nil {
				url, downloadURL, warning = view.URL, view.DownloadURL, view.Warning
			} else if view.Warning != "" {
				warning = view.Warning
			}
			out = append(out, row{
				FileID:       rec.ID,
				Name:         rec.DisplayName,
				Ext:          rec.Ext,
				UploadedDate: rec.UploadedDate.Format("2006-01-02T15:04:05Z07:00"),
				Status:       rec.Status,
				State:        rec.State,
				URL:          url,
				DownloadURL:  downloadURL,
				Blob:         rec.ObjectKey,
				Warning:      warning,
			})
		}
		ctx.JSON(http.StatusOK, out)
	}
}

func writeViewErr(ctx *gin.Context, err error, res fb5.ViewResult) {
	switch {
	case errors.Is(err, fb5.ErrFileNotFound):
		ctx.JSON(http.StatusNotFound, gin.H{"error": err.Error()})
	case errors.Is(err, fb5.ErrAccessDenied):
		ctx.JSON(http.StatusForbidden, gin.H{"error": err.Error()})
	case errors.Is(err, fb5.ErrFilePending):
		ctx.JSON(http.StatusAccepted, gin.H{"error": err.Error(), "status": fb5.StatusPending})
	case errors.Is(err, fb5.ErrFileInsecure):
		ctx.JSON(http.StatusUnprocessableEntity, gin.H{
			"error":   err.Error(),
			"status":  res.Status,
			"warning": res.Warning,
		})
	default:
		ctx.JSON(http.StatusInternalServerError, gin.H{"error": "failed to view file"})
	}
}
