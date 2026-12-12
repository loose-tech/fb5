package server

import (
	"errors"
	"net/http"
	"strconv"
	"strings"

	"github.com/gin-gonic/gin"
	"github.com/loose-tech/fb5"
)

type uploadQueryRequest struct {
	DisplayName  string `json:"name"`
	DeclaredMIME string `json:"mime"`
	SizeBytes    int64  `json:"size"`
}

func UploadH(vault fb5.FileVault) gin.HandlerFunc {
	return func(ctx *gin.Context) {
		viewerID := ctx.GetString("user_id") // set by your auth middleware
		if viewerID == "" {
			ctx.JSON(http.StatusUnauthorized, gin.H{"error": "unauthorized"})
			return
		}

		isPublic := parseBoolQuery(ctx, "public", false)

		var body uploadQueryRequest
		if err := ctx.ShouldBindJSON(&body); err != nil {
			ctx.JSON(http.StatusBadRequest, gin.H{"error": "invalid json payload"})
			return
		}

		ticket, err := vault.Upload(ctx.Request.Context(), fb5.UploadRequest{
			OwnerID:      viewerID,
			DisplayName:  body.DisplayName,
			DeclaredMIME: body.DeclaredMIME,
			SizeBytes:    body.SizeBytes,
			IsPublic:     isPublic,
		})
		if err != nil {
			switch {
			case errors.Is(err, fb5.ErrInvalidPayload):
				ctx.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
			default:
				ctx.JSON(http.StatusInternalServerError, gin.H{"error": "failed to initiate upload"})
			}
			return
		}

		ctx.JSON(http.StatusCreated, gin.H{
			"ticket": ticket,
			"public": isPublic,
		})
	}

}

// NewViewHandler builds ViewH using query params for view settings.
// Query params:
//   - id=<file_id> (or path param :id fallback if attached)
//   - allow_insecure=true|false (default: false) -> opts into quarantine forced-download URL for insecure files
//   - download=true|false (default: false) -> hint for client/UI to treat response as download
func NewViewHandler(vault fb5.FileVault) gin.HandlerFunc {
	var ViewH gin.HandlerFunc = func(ctx *gin.Context) {
		viewerID := ctx.GetString("user_id") // optional if public file; required for private/insecure checks
		fileID := strings.TrimSpace(ctx.Query("id"))
		if fileID == "" {
			fileID = strings.TrimSpace(ctx.Param("id"))
		}
		if fileID == "" {
			ctx.JSON(http.StatusBadRequest, gin.H{"error": "missing id query parameter"})
			return
		}

		allowInsecure := parseBoolQuery(ctx, "allow_insecure", false)
		forceDownload := parseBoolQuery(ctx, "download", false)

		res, err := vault.View(ctx.Request.Context(), fileID, fb5.ViewOptions{
			ViewerID:      viewerID,
			AllowInsecure: allowInsecure,
		})
		if err != nil {
			switch {
			case errors.Is(err, fb5.ErrFileNotFound):
				ctx.JSON(http.StatusNotFound, gin.H{"error": err.Error()})
			case errors.Is(err, fb5.ErrAccessDenied):
				ctx.JSON(http.StatusForbidden, gin.H{"error": err.Error()})
			case errors.Is(err, fb5.ErrFilePending):
				ctx.JSON(http.StatusAccepted, gin.H{"error": err.Error(), "status": fb5.StatusPending})
			case errors.Is(err, fb5.ErrFileInsecure):
				ctx.JSON(http.StatusUnprocessableEntity, gin.H{
					"error":         err.Error(),
					"status":        res.Status,
					"warning":       res.Warning,
					"allowInsecure": false,
				})
			default:
				ctx.JSON(http.StatusInternalServerError, gin.H{"error": "failed to view file"})
			}
			return
		}

		// Pass through recommended security headers onto the JSON/metadata response if desired
		for k, v := range res.Headers {
			ctx.Header(k, v)
		}

		ctx.JSON(http.StatusOK, gin.H{
			"fileId":   res.FileID,
			"name":     res.DisplayName,
			"status":   res.Status,
			"url":      res.URL,
			"warning":  res.Warning,
			"download": forceDownload || res.Status == fb5.StatusInsecure,
		})
	}

	return ViewH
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
