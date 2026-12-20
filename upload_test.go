package fb5_test

import (
	"bytes"
	"context"
	"encoding/base64"
	"net/http"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/loose-tech/fb5"
	"github.com/redis/go-redis/v9"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

var validPNG = func() []byte {
	raw, err := base64.StdEncoding.DecodeString("iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mP8z8BQDwAEhQGAhKmMIQAAAABJRU5ErkJggg==")
	if err != nil {
		panic(err)
	}
	return raw
}()

type vaultTestDeps struct {
	ctx   context.Context
	db    fb5.DB
	rdb   redis.Cmdable
	store *fb5.MinioStore
}

func setupVaultTestDeps(t *testing.T) vaultTestDeps {
	t.Helper()

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	t.Cleanup(cancel)

	sqlDB, err := fb5.OpenDB()
	require.NoError(t, err)
	t.Cleanup(func() { _ = sqlDB.Close() })

	rdb, err := fb5.OpenRedis()
	require.NoError(t, err)
	t.Cleanup(func() { _ = rdb.Close() })

	store, err := fb5.ConnectS3(fb5.PRODUCTION)
	require.NoError(t, err)
	require.NoError(t, store.EnsureBucket(ctx, fb5.BUCKETNAME))

	fb5.SetDB(sqlDB)
	fb5.SetRDB(rdb)
	fb5.SetStore(store)
	t.Cleanup(func() { fb5.SetStore(nil) })

	return vaultTestDeps{ctx: ctx, db: sqlDB, rdb: rdb, store: store}
}

func registerCleanup(t *testing.T, deps vaultTestDeps, id, blob string) {
	t.Helper()
	t.Cleanup(func() {
		if id != "" {
			_, _ = deps.db.ExecContext(deps.ctx, `DELETE FROM files WHERE id = $1`, id)
		}
		if blob != "" {
			_ = deps.store.Delete(deps.ctx, fb5.BUCKETNAME, blob)
		}
	})
}

func TestUpload1(t *testing.T) {
	deps := setupVaultTestDeps(t)
	owner := uuid.NewString()

	t.Run("validation edge cases", func(t *testing.T) {
		cases := []struct {
			name string
			item fb5.UploadData
		}{
			{"nil body", fb5.UploadData{Metadata: fb5.Metadata{OriginalName: "empty.png", Owner: owner}, SizeBytes: 10, MIME: "image/png"}},
			{"zero size", fb5.UploadData{Metadata: fb5.Metadata{OriginalName: "zero.png", Owner: owner}, Body: bytes.NewReader(validPNG), SizeBytes: 0, MIME: "image/png"}},
			{"negative size", fb5.UploadData{Metadata: fb5.Metadata{OriginalName: "neg.png", Owner: owner}, Body: bytes.NewReader(validPNG), SizeBytes: -5, MIME: "image/png"}},
			{"exceeds max size", fb5.UploadData{Metadata: fb5.Metadata{OriginalName: "huge.png", Owner: owner}, Body: bytes.NewReader(validPNG), SizeBytes: (20 << 20) + 1, MIME: "image/png"}},
		}

		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				_, err := fb5.Upload(deps.ctx, deps.db, deps.rdb, tc.item)
				assert.ErrorIs(t, err, fb5.ErrInvalidPayload)
			})
		}
	})

	t.Run("uploads and mime fallback", func(t *testing.T) {
		userA, userB := uuid.NewString(), uuid.NewString()
		cases := []struct {
			name     string
			payload  []byte
			mime     string
			wantMIME string
			meta     fb5.Metadata
		}{
			{"public png", validPNG, "image/png", "image/png", fb5.Metadata{OriginalName: "pub.png", Owner: owner, User: userA, Group: "group-1", Index: 0}},
			{"protected pdf", []byte("%PDF-1.4\n"), "application/pdf", "application/pdf", fb5.Metadata{OriginalName: "priv.pdf", Owner: owner, User: userA, Group: "group-2", Index: 1, Protected: true}},
			{"empty mime fallback", []byte("raw-bytes"), "", "application/octet-stream", fb5.Metadata{OriginalName: "raw.bin", Owner: owner, User: userB, Group: "group-3"}},
		}

		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				meta, err := fb5.Upload(deps.ctx, deps.db, deps.rdb, fb5.UploadData{
					Metadata:  tc.meta,
					Body:      bytes.NewReader(tc.payload),
					SizeBytes: int64(len(tc.payload)),
					MIME:      tc.mime,
				})
				require.NoError(t, err)
				registerCleanup(t, deps, meta.Id, meta.Blob)

				assert.Equal(t, tc.meta.Protected, meta.Protected)
				assert.Equal(t, tc.meta.User, meta.User)
				assert.Equal(t, tc.wantMIME, meta.MIME)
			})
		}
	})

	t.Run("missing store fails", func(t *testing.T) {
		orig := deps.store
		fb5.SetStore(nil)
		t.Cleanup(func() { fb5.SetStore(orig) })

		_, err := fb5.Upload(deps.ctx, deps.db, deps.rdb, fb5.UploadData{
			Metadata:  fb5.Metadata{OriginalName: "no-store.png", Owner: owner},
			Body:      bytes.NewReader(validPNG),
			SizeBytes: int64(len(validPNG)),
			MIME:      "image/png",
		})
		require.Error(t, err)
	})
}

func TestUpload1MetadataInsert(t *testing.T) {
	deps := setupVaultTestDeps(t)
	owner, user := uuid.NewString(), uuid.NewString()

	t.Run("inserts metadata and lists public", func(t *testing.T) {
		m := fb5.Metadata{
			OriginalName: "inserted.png",
			Blob:         uuid.NewString() + ".png",
			Ext:          ".png",
			Owner:        owner,
			User:         user,
		}
		require.NoError(t, m.I(deps.ctx, deps.db))
		registerCleanup(t, deps, m.Id, m.Blob)

		rows, err := fb5.List(deps.ctx, deps.db, fb5.Filter{Of: owner, Public: true})
		require.NoError(t, err)
		require.Len(t, rows, 1)
		assert.Equal(t, "inserted.png", rows[0].OriginalName)
		assert.Equal(t, user, rows[0].User)
		assert.Equal(t, "application/octet-stream", rows[0].MIME)
	})

	t.Run("allows empty owner and user", func(t *testing.T) {
		m := fb5.Metadata{
			OriginalName: "anon.bin",
			Blob:         uuid.NewString() + ".bin",
			MIME:         "application/octet-stream",
		}
		require.NoError(t, m.I(deps.ctx, deps.db))
		registerCleanup(t, deps, m.Id, m.Blob)
	})
}

func TestUpload1List(t *testing.T) {
	deps := setupVaultTestDeps(t)
	owner := uuid.NewString()
	userA, userB := uuid.NewString(), uuid.NewString()

	seeds := []fb5.Metadata{
		{OriginalName: "pub-a.png", Owner: owner, User: userA, Group: "pub", Index: 1},
		{OriginalName: "priv-a.png", Owner: owner, User: userA, Group: "priv", Index: 2, Protected: true},
		{OriginalName: "pub-b.png", Owner: owner, User: userB, Group: "pub-b", Index: 1},
	}
	for _, s := range seeds {
		meta, err := fb5.Upload(deps.ctx, deps.db, deps.rdb, fb5.UploadData{
			Metadata:  s,
			Body:      bytes.NewReader(validPNG),
			SizeBytes: int64(len(validPNG)),
			MIME:      "image/png",
		})
		require.NoError(t, err)
		registerCleanup(t, deps, meta.Id, meta.Blob)
	}

	cases := []struct {
		name   string
		filter fb5.Filter
		want   int
	}{
		{"public only", fb5.Filter{Of: owner, Public: true}, 2},
		{"protected only", fb5.Filter{Of: owner, Protected: true}, 1},
		{"both", fb5.Filter{Of: owner, Public: true, Protected: true}, 3},
		{"user and public", fb5.Filter{Of: owner, User: userA, Public: true}, 1},
		{"pagination", fb5.Filter{Of: owner, Public: true, Protected: true, Limit: 1, Offset: 1}, 1},
		{"unknown owner", fb5.Filter{Of: uuid.NewString(), Public: true, Protected: true}, 0},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			rows, err := fb5.List(deps.ctx, deps.db, tc.filter)
			require.NoError(t, err)
			assert.Len(t, rows, tc.want)
		})
	}
}

func TestUpload1ViewLifecycle(t *testing.T) {
	deps := setupVaultTestDeps(t)
	owner, user := uuid.NewString(), uuid.NewString()

	for _, protected := range []bool{false, true} {
		meta, err := fb5.Upload(deps.ctx, deps.db, deps.rdb, fb5.UploadData{
			Metadata:  fb5.Metadata{OriginalName: "lifecycle.png", Owner: owner, User: user, Protected: protected},
			Body:      bytes.NewReader(validPNG),
			SizeBytes: int64(len(validPNG)),
			MIME:      "image/png",
		})
		require.NoError(t, err)
		registerCleanup(t, deps, meta.Id, meta.Blob)
	}

	rows, err := fb5.List(deps.ctx, deps.db, fb5.Filter{Of: owner, Public: true, Protected: true})
	require.NoError(t, err)
	require.Len(t, rows, 2)

	for _, row := range rows {
		viewed, err := fb5.View(deps.ctx, row)
		require.NoError(t, err)
		assert.Contains(t, viewed.URL, row.Blob)
		assert.Contains(t, viewed.URL, "X-Amz-Signature")
		if resp, err := http.Get(viewed.URL); err == nil {
			_ = resp.Body.Close()
			assert.Less(t, resp.StatusCode, 400)
		}
	}

	orig := deps.store
	fb5.SetStore(nil)
	t.Cleanup(func() { fb5.SetStore(orig) })
	_, err = fb5.View(deps.ctx, rows[0])
	require.Error(t, err)
}
