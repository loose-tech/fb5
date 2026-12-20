package server

import (
	"database/sql"
	"errors"
	"net/http"
	"strconv"
	"strings"

	"github.com/gin-gonic/gin"
	"github.com/loose-tech/fb5"
)

func FilterH(c *gin.Context) {
	var f fb5.Filter
	if u := strings.TrimSpace(c.Query("user")); u != "" {
		f.User = u
	} else if c.Query("mine") == "1" || c.Query("mine") == "true" {
		f.User = strings.TrimSpace(c.GetString("userid"))
	}
	f.Of = strings.TrimSpace(c.Query("of"))
	limit, _ := strconv.Atoi(c.Query("limit"))
	offset, _ := strconv.Atoi(c.Query("offset"))
	f.Limit = int64(limit)
	f.Offset = int64(offset)

	if c.Query("pp") != "" {
		f.Public = true
		f.Protected = true
	} else {
		f.Public = c.Query("p") != ""
		f.Protected = c.Query("pr") != ""
	}

	c.Set("filter", f)
	c.Next()
}

func filterFrom(c *gin.Context) fb5.Filter {
	if f, ok := c.Get("filter"); ok {
		return f.(fb5.Filter)
	}
	return fb5.Filter{}
}

func ListH(c *gin.Context) {
	items, err := fb5.List(c, db, filterFrom(c))
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"items": items})

}

func ViewH(c *gin.Context) {
	ctx := c.Request.Context()
	id := strings.TrimSpace(c.Query("id"))
	if id == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "id is required"})
		return
	}

	meta, err := fb5.Retrive(id)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			NF(c, "no such file")
			return
		}
		SW().Send(c, 400)
		return
	}
	viewed, err := fb5.View(ctx, *meta)
	if err != nil {
		c.JSON(http.StatusBadGateway, gin.H{"error": err.Error()})
		return
	}

	c.Redirect(http.StatusTemporaryRedirect, viewed.URL)
}

func UploadH(c *gin.Context) {
	ctx := c.Request.Context()
	owner := strings.TrimSpace(c.Query("owner"))
	userID, _ := c.Get("userid")
	userStr, _ := userID.(string)
	protected := c.Query("protected") == "1" || c.Query("protected") == "true"

	form, err := c.MultipartForm()
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid multipart form"})
		return
	}
	files := form.File["files"]
	if len(files) == 0 {
		files = form.File["file"]
	}
	if len(files) == 0 {
		c.JSON(http.StatusBadRequest, gin.H{"error": fb5.ErrInvalidPayload.Error()})
		return
	}

	items := make([]fb5.Metadata, 0, len(files))
	var errs []string

	for _, fh := range files {
		f, err := fh.Open()
		if err != nil {
			errs = append(errs, err.Error())
			continue
		}
		meta, err := fb5.Upload(ctx, db, rdb, fb5.UploadData{
			Metadata: fb5.Metadata{
				OriginalName: fh.Filename,
				Owner:        owner,
				User:         userStr,
				Protected:    protected,
			},
			Body:      f,
			SizeBytes: fh.Size,
			MIME:      fh.Header.Get("Content-Type"),
		})
		_ = f.Close()
		if err != nil {
			errs = append(errs, err.Error())
			continue
		}
		items = append(items, meta)
	}

	code := http.StatusOK
	if len(items) == 0 && len(errs) > 0 {
		code = http.StatusBadRequest
	} else if len(errs) > 0 {
		code = http.StatusMultiStatus
	}

	resp := gin.H{"items": items}
	if len(errs) > 0 {
		resp["errors"] = errs
	}
	c.JSON(code, resp)
}
