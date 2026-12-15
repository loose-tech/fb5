package server

import (
	"errors"
	"net/http"
	"strconv"
	"strings"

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
