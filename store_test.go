package fb5_test

import (
	"context"
	"database/sql"
	"testing"

	"github.com/loose-tech/fb5"
	"github.com/shopspring/decimal"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestProductInsert(t *testing.T) {
	db, err := fb5.OpenDB()
	require.NoError(t, err, "failed to open db")

	product := fb5.NewProduct("productName", "this is description", decimal.NewFromFloat(10.5), 100)

	// idempotent reruns: clean up before insert
	_, err = db.Exec("DELETE FROM products WHERE id = $1", product.Id)
	require.NoError(t, err, "cleanup delete")

	tquery := `SELECT id FROM products WHERE id = $1`
	var id string
	row := db.QueryRow(tquery, product.Id)
	err = row.Scan(&id)
	require.ErrorIs(t, err, sql.ErrNoRows, "should be no rows before insert")
	assert.Empty(t, id)

	require.NoError(t, product.I(db, context.Background()), "should have saved")

	row = db.QueryRow(tquery, product.Id)
	require.NoError(t, row.Scan(&id))
	assert.NotEmpty(t, id)
	assert.Equal(t, product.Id, id)
	t.Logf("id is %s", id)
}

// this is something added
func TestProductAndOrderNew(t *testing.T) {
	ctx := context.Background()
	db, err := fb5.OpenDB()
	require.NoError(t, err, "failed to open db")

	product, err := fb5.NewRandProduct()
	require.NoError(t, err)
	require.NotNil(t, product, "shouldnt be nil")

	t.Cleanup(func() {
		_, _ = db.ExecContext(ctx, "DELETE FROM products WHERE id = $1", product.Id)
	})

	require.NoError(t, product.I(db, ctx), "failed to insert product")

	order, err := fb5.NewOrder(ctx, product.Id, db)
	require.NoError(t, err)
	require.NotNil(t, order)

	origPrice := order.Price
	origCommision := order.Commision
	origSku := order.Sku

	t.Run("after updating product price and commission", func(t *testing.T) {
		newPrice := product.Price.Add(decimal.NewFromInt(25)).Round(4)
		newCommision := product.Commision + 15
		newName := product.Name + "-updated"

		_, err := db.ExecContext(ctx,
			`UPDATE products SET name = $1, price = $2, commision = $3, up = now() WHERE id = $4`,
			newName, newPrice, newCommision, product.Id,
		)
		require.NoError(t, err, "failed to update product")

		assert.True(t, origPrice.Equal(order.Price), "order price should stay unchanged")
		assert.Equal(t, origCommision, order.Commision, "order commission should stay unchanged")
		assert.Equal(t, origSku, order.Sku, "order sku should stay unchanged")
	})

	t.Run("new order after product update reflects updated values", func(t *testing.T) {
		updatedOrder, err := fb5.NewOrder(ctx, product.Id, db)
		require.NoError(t, err)
		assert.False(t, origPrice.Equal(updatedOrder.Price), "new order should pick up updated product price")
		assert.NotEqual(t, origCommision, updatedOrder.Commision, "new order should pick up updated product commission")
		assert.Equal(t, origSku, updatedOrder.Sku)
	})
}
