package server

import (
	"database/sql"
	"errors"
	"io"
	"log/slog"
	"mime/multipart"
	"net/http"
	"strconv"
	"strings"
	"sync"

	"github.com/gin-gonic/gin"
	"github.com/loose-tech/fb5"
)

func FilterH(c *gin.Context) {
	var f fb5.Filter
	if c.Query("mine") != "" {
		ad, err := mustLogged(c)
		if err != nil {
			return
		}
		f.User = ad.Id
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
	filter := filterFrom(c)
	items, err := fb5.List(c, db, filter)
	if err != nil {
		SW().E(err.Error()).Send(c, 400)
		return
	}
	S().With(gin.H{"items": items, "filter": filter}).Send(c, 200)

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

func UploadH(ctx *gin.Context) {
	filter := filterFrom(ctx)
	form, err := ctx.MultipartForm()
	if err != nil {
		Res().Set("invalid data", "invalid multipart files").Send(ctx, 400)
		return
	}

	files := form.File["files"]
	if len(files) == 0 {
		files = form.File["file"]
	}
	if len(files) == 0 {
		Res().E(fb5.ErrInvalidPayload.Error()).Send(ctx, 400)
		return
	}

	reqCtx := ctx.Request.Context()

	var (
		mu       sync.Mutex
		errs     []string
		itemList = make([]fb5.Metadata, 0, len(files))
		wg       sync.WaitGroup
	)

	addErr := func(e error) {
		mu.Lock()
		errs = append(errs, e.Error())
		mu.Unlock()
	}

	addItem := func(m fb5.Metadata) {
		mu.Lock()
		itemList = append(itemList, m)
		mu.Unlock()
	}

	uploadFile := func(fh *multipart.FileHeader, i int64) {
		defer wg.Done()

		f, err := fh.Open()
		if err != nil {
			addErr(err)
			return
		}
		defer f.Close()

		const attempts = 3
		var endError error
		var meta fb5.Metadata

		for attempt := range attempts {
			if attempt > 0 {
				if _, seekErr := f.Seek(0, io.SeekStart); seekErr != nil {
					endError = seekErr
					break
				}
			}
			meta, endError = fb5.Upload(reqCtx, db, rdb, fb5.UploadData{
				Metadata: fb5.Metadata{
					OriginalName: fh.Filename,
					Owner:        filter.Of,
					User:         filter.User,
					Protected:    filter.Protected,
					Index:        i,
				},
				Body:      f,
				SizeBytes: fh.Size,
				MIME:      fh.Header.Get("Content-Type"),
			})
			slog.Info("protected", "pr", filter.Protected, "Meta", meta.Protected)
			if endError == nil {
				break
			}
		}

		if endError != nil {
			addErr(endError)
			return
		}
		addItem(meta)
	}

	for i, fh := range files {
		wg.Add(1)
		go uploadFile(fh, int64(i))
	}
	wg.Wait()

	code := http.StatusOK
	if len(itemList) == 0 && len(errs) > 0 {
		code = http.StatusBadRequest
	} else if len(errs) > 0 {
		code = http.StatusMultiStatus
	}

	resp := gin.H{"items": itemList}
	if len(errs) > 0 {
		resp["errors"] = errs
	}
	S().With(resp).Send(ctx, code)
}
