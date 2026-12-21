package fb5

import (
	"bytes"
	"context"
	"database/sql"
	"fmt"
	"log"
	"log/slog"
	"math/rand"

	"github.com/google/uuid"
	"github.com/redis/go-redis/v9"
	"github.com/shopspring/decimal"
)

var png1x1 = []byte{
	0x89, 0x50, 0x4e, 0x47, 0x0d, 0x0a, 0x1a, 0x0a,
	0x00, 0x00, 0x00, 0x0d, 0x49, 0x48, 0x44, 0x52,
	0x00, 0x00, 0x00, 0x01, 0x00, 0x00, 0x00, 0x01,
	0x08, 0x06, 0x00, 0x00, 0x00, 0x1f, 0x15, 0xc4,
	0x89, 0x00, 0x00, 0x00, 0x0a, 0x49, 0x44, 0x41,
	0x54, 0x78, 0x9c, 0x63, 0x00, 0x01, 0x00, 0x00,
	0x05, 0x00, 0x01, 0x0d, 0x0a, 0x2d, 0xb4, 0x00,
	0x00, 0x00, 0x00, 0x49, 0x45, 0x4e, 0x44, 0xae,
	0x42, 0x60, 0x82,
}

var seedSKUs = []string{
	"SKU-TEE-01",
	"SKU-PANTS-02",
	"SKU-HAT-03",
	"SKU-SHOES-04",
	"SKU-BAG-05",
	"SKU-JACKET-06",
}

func Seed(ctx context.Context, db *sql.DB, rdb redis.Cmdable) ([]string, error) {
	emails := []string{"test@mail.com"}
	for i := 1; i <= 10; i++ {
		emails = append(emails, fmt.Sprintf("test%d@mail.com", i))
	}

	var uids []string
	for _, e := range emails {
		uid, err := seedUser(ctx, db, e, "Pass1234")
		if err != nil {
			return nil, err
		}
		uids = append(uids, uid)
	}

	skus, err := SeedProducts(ctx, db, rdb, seedSKUs)
	if err != nil {
		return nil, err
	}

	for _, uid := range uids {
		if err := seedOrders(ctx, db, uid, skus); err != nil {
			return nil, err
		}
	}

	return skus, nil
}

func SeedProducts(ctx context.Context, db *sql.DB, rdb redis.Cmdable, skus []string) ([]string, error) {
	out := make([]string, 0, len(skus))

	for _, sku := range skus {
		var id string
		err := db.QueryRowContext(ctx, `SELECT id::text FROM products WHERE sku = $1 LIMIT 1`, sku).Scan(&id)
		if err == nil {
			out = append(out, sku)
			continue
		}
		if err != sql.ErrNoRows {
			return nil, err
		}

		p := NewProductManual(
			sku,
			uuid.NewString(),
			randNames[rand.Intn(len(randNames))]+"-"+sku[len(sku)-2:],
			randDescs[rand.Intn(len(randDescs))],
			decimal.NewFromFloat(50+rand.Float64()*950).Round(4),
			rand.Int63n(100)+1,
		)
		if err := p.I(db, ctx); err != nil {
			return nil, err
		}

		for k := 0; k < 2; k++ {
			if _, err := Upload(ctx, db, rdb, UploadData{
				Metadata: Metadata{
					Id:           uuid.NewString(),
					Owner:        p.Id,
					Group:        "product",
					Index:        int64(k),
					OriginalName: fmt.Sprintf("%s-%d.png", sku, k+1),
				},
				Body:      bytes.NewReader(png1x1),
				SizeBytes: int64(len(png1x1)),
				MIME:      "image/png",
			}); err != nil {
				return nil, err
			}
		}

		out = append(out, sku)
	}

	return out, nil
}

func seedOrders(ctx context.Context, db *sql.DB, userID string, skus []string) error {
	if len(skus) == 0 {
		return nil
	}

	target := 5 + rand.Intn(6) // 5..10 orders per account
	var existing int
	if err := db.QueryRowContext(ctx, `SELECT COUNT(*) FROM orders WHERE userid = $1::uuid`, userID).Scan(&existing); err != nil {
		return err
	}

	for i := existing; i < target; i++ {
		sku := skus[rand.Intn(len(skus))]

		var prodID string
		if err := db.QueryRowContext(ctx, `SELECT id::text FROM products WHERE sku = $1 LIMIT 1`, sku).Scan(&prodID); err != nil {
			return err
		}

		o, err := NewOrder(ctx, prodID, db)
		if err != nil {
			return err
		}
		o.Id = uuid.NewString()
		o.User = userID
		if err := o.I(db, ctx); err != nil {
			return err
		}
	}

	return nil
}

func seedUser(ctx context.Context, db *sql.DB, email, pass string) (string, error) {
	var id string
	err := db.QueryRowContext(ctx, `SELECT id::text FROM auth WHERE email = $1`, email).Scan(&id)
	if err == nil {
		return id, nil
	}
	if err != sql.ErrNoRows {
		return "", err
	}

	hash, err := HashPassword(pass, defaultParams)
	if err != nil {
		return "", err
	}
	id = uuid.NewString()
	if _, err := db.ExecContext(ctx,
		`INSERT INTO auth (id, email, hash, vfy) VALUES ($1, $2, $3, true)`, id, email, hash,
	); err != nil {
		return "", err
	}

	acc, err := NewAccount(id)
	if err != nil {
		slog.Error("failed to create new account", "err", err)
		return "", err
	}
	log.Printf("seed: user %s ready", email)
	return id, acc.I(db, ctx)
}
