package fb5_test

import (
	"context"
	"database/sql"
	"testing"

	"github.com/google/uuid"
	"github.com/loose-tech/fb5"
	"github.com/shopspring/decimal"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestProductInsert(t *testing.T) {
	ctx := context.Background()
	db, err := fb5.OpenDB()
	require.NoError(t, err)

	p := fb5.NewProduct("tee", "desc", decimal.NewFromFloat(10.5), 100)
	t.Cleanup(func() { _, _ = db.ExecContext(ctx, `DELETE FROM products WHERE id = $1`, p.Id) })

	var found string
	err = db.QueryRowContext(ctx, `SELECT id FROM products WHERE id = $1`, p.Id).Scan(&found)
	require.ErrorIs(t, err, sql.ErrNoRows)

	require.NoError(t, p.I(db, ctx))
	assert.False(t, p.Crt.IsZero())

	require.NoError(t, db.QueryRowContext(ctx, `SELECT id FROM products WHERE id = $1`, p.Id).Scan(&found))
	assert.Equal(t, p.Id, found)
}

func TestProductEdges(t *testing.T) {
	ctx := context.Background()
	db, err := fb5.OpenDB()
	require.NoError(t, err)

	t.Run("empty sku", func(t *testing.T) {
		p := fb5.NewProductManual("", "", "item", "desc", decimal.NewFromInt(5), 1)
		require.ErrorIs(t, p.I(db, ctx), fb5.ErrInvalidSku)
	})

	t.Run("empty id", func(t *testing.T) {
		p := fb5.NewProductManual("SKU-EDGE", "", "item", "desc", decimal.NewFromInt(5), 1)
		t.Cleanup(func() { _, _ = db.ExecContext(ctx, `DELETE FROM products WHERE id = $1`, p.Id) })

		require.NoError(t, p.I(db, ctx))
		assert.NotEmpty(t, p.Id)
	})

	t.Run("duplicate id", func(t *testing.T) {
		p := fb5.NewProduct("dup", "desc", decimal.NewFromInt(12), 2)
		t.Cleanup(func() { _, _ = db.ExecContext(ctx, `DELETE FROM products WHERE id = $1`, p.Id) })

		require.NoError(t, p.I(db, ctx))
		require.Error(t, p.I(db, ctx))
	})
}

func TestOrderEdges(t *testing.T) {
	ctx := context.Background()
	db, err := fb5.OpenDB()
	require.NoError(t, err)

	t.Run("missing product", func(t *testing.T) {
		ord, err := fb5.NewOrder(ctx, "00000000-0000-0000-0000-000000000000", db)
		require.ErrorIs(t, err, sql.ErrNoRows)
		assert.Nil(t, ord)
	})

	t.Run("snapshot immutability", func(t *testing.T) {
		prod, err := fb5.NewRandProduct()
		require.NoError(t, err)
		t.Cleanup(func() { _, _ = db.ExecContext(ctx, `DELETE FROM products WHERE id = $1`, prod.Id) })
		require.NoError(t, prod.I(db, ctx))

		ord, err := fb5.NewOrder(ctx, prod.Id, db)
		require.NoError(t, err)
		origPrice := ord.Price
		origComm := ord.Commision

		newPrice := prod.Price.Add(decimal.NewFromInt(25)).Round(4)
		newComm := prod.Commision + 15
		_, err = db.ExecContext(ctx,
			`UPDATE products SET name = $1, price = $2, commision = $3, up = now() WHERE id = $4`,
			prod.Name+"-upd", newPrice, newComm, prod.Id,
		)
		require.NoError(t, err)

		assert.True(t, origPrice.Equal(ord.Price))
		assert.Equal(t, origComm, ord.Commision)

		next, err := fb5.NewOrder(ctx, prod.Id, db)
		require.NoError(t, err)
		assert.False(t, origPrice.Equal(next.Price))
		assert.NotEqual(t, origComm, next.Commision)
		assert.Equal(t, ord.Sku, next.Sku)
	})

	t.Run("user order", func(t *testing.T) {
		var uid string
		err := db.QueryRowContext(ctx, `SELECT id::text FROM accounts LIMIT 1`).Scan(&uid)
		if err == sql.ErrNoRows {
			t.Skip("no account row")
		}
		require.NoError(t, err)

		prod, err := fb5.NewRandProduct()
		require.NoError(t, err)
		t.Cleanup(func() {
			_, _ = db.ExecContext(ctx, `DELETE FROM orders WHERE sku = $1`, prod.Sku)
			_, _ = db.ExecContext(ctx, `DELETE FROM products WHERE id = $1`, prod.Id)
		})
		require.NoError(t, prod.I(db, ctx))

		ord, err := fb5.NewOrder(ctx, prod.Id, db)
		require.NoError(t, err)
		ord.Id = uuid.NewString()
		ord.User = uid

		require.NoError(t, ord.I(db, ctx))

		var status string
		require.NoError(t, db.QueryRowContext(ctx,
			`SELECT status FROM orders WHERE id = $1::uuid`, ord.Id,
		).Scan(&status))
		assert.Equal(t, "pending", status)

		_, err = db.ExecContext(ctx,
			`UPDATE orders SET status = 'approved', up = now() WHERE id = $1::uuid`,
			ord.Id,
		)
		require.NoError(t, err)

		require.NoError(t, db.QueryRowContext(ctx,
			`SELECT status FROM orders WHERE id = $1::uuid`, ord.Id,
		).Scan(&status))
		assert.Equal(t, "approved", status)

		list, err := fb5.GetOrders(ctx, db, -5, 0)
		require.NoError(t, err)
		assert.Equal(t, 0, list.Offset)
		assert.GreaterOrEqual(t, list.Count, int64(1))
	})
}
