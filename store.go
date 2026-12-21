package fb5

import (
	"context"
	"errors"
	"fmt"
	"math/rand"
	"time"

	"github.com/google/uuid"
	"github.com/shopspring/decimal"
)

type Product struct {
	Sku         string          `json:"sku"`
	Id          string          `json:"id"`
	Name        string          `json:"name"`
	Description *string         `json:"description"`
	Price       decimal.Decimal `json:"p2"`
	Commision   int64           `json:"commission"`
	Variants    []string        `json:"variants"`
	Crt         time.Time       `json:"crt"`
	Up          *time.Time      `json:"up"`
}

func NewProductManual(sku, id, name, desc string, price decimal.Decimal, commision int64, variants ...string) Product {
	return Product{
		Sku:         sku,
		Id:          id,
		Name:        name,
		Description: &desc,
		Price:       price.Round(4),
		Commision:   commision,
		Variants:    variants,
	}
}

func NewProduct(name, desc string, price decimal.Decimal, commision int64, variants ...string) Product {
	return NewProductManual(uuid.NewString(), uuid.NewString(), name, desc, price, commision, variants...)
}

type ProductDisplay struct {
	Product
	PriceStr string `json:"price"`
	Sold     int64  `json:"sold"`
}

func (p *Product) DisplayWSold(sold int64) ProductDisplay {
	return ProductDisplay{Product: *p, PriceStr: p.Price.Round(4).String(), Sold: sold}
}

func (p *Product) Display() ProductDisplay {
	return ProductDisplay{Product: *p, PriceStr: p.Price.Round(4).String()}
}

type Payment struct {
	Id string
	// pending, approved, caneled
	Status         string
	Proff          string
	CanceledReason string
}

type Order struct {
	Payment
	User      string
	Sku       string
	Claimed   string
	Commision int64
	Price     decimal.Decimal
	Crt       time.Time
	Up        *time.Time
}

var (
	ErrInvalidSku = errors.New("invalid sku")
)

// insert product
func (p *Product) I(db DB, ctx context.Context) error {
	query := `INSERT INTO products (id, sku, name, "desc", price, commision)
	          VALUES ($1, $2, $3, $4, $5, $6) RETURNING crt`
	if p.Id == "" {
		p.Id = uuid.NewString()
	}
	if p.Sku == "" {
		return ErrInvalidSku
	}
	row := db.QueryRowContext(ctx, query, p.Id, p.Sku, p.Name, p.Description, p.Price, p.Commision)
	if err := row.Scan(&p.Crt); err != nil {
		return err
	}
	return nil
}

var ErrMissingUser = errors.New("missing user")

func (o *Order) I(db DB, ctx context.Context) error {
	if o.User == "" {
		return ErrMissingUser
	}
	if o.Id == "" {
		o.Id = uuid.NewString()
	}
	if o.Status == "" {
		o.Status = "pending"
	}

	const q = `
		INSERT INTO orders (id, sku, userid,  price, commision)
		VALUES ($1::uuid, $2, $3::uuid, $4, $5)
	`
	_, err := db.ExecContext(ctx, q, o.Id, o.Sku, o.User, o.Status, o.Price, o.Commision)
	return err
}

func NewOrder(ctx context.Context, productId string, db DB) (*Order, error) {
	p := Product{}
	query := "SELECT sku, id, price, commision FROM products WHERE id = $1"
	row := db.QueryRowContext(ctx, query, productId)
	if err := row.Scan(&p.Sku, &p.Id, &p.Price, &p.Commision); err != nil {
		return nil, err
	}
	return &Order{
		Payment:   Payment{Id: p.Id},
		Sku:       p.Sku,
		Price:     p.Price,
		Commision: p.Commision,
	}, nil
}

// fake data lists for NewRandProduct
var randNames = []string{"shirt", "pants", "hat", "shoes", "bag", "jacket"}
var randDescs = []string{"brand new", "fresh stock", "limited edition", "on sale", "best seller"}

func NewRandProduct() (*Product, error) {
	name := randNames[rand.Intn(len(randNames))] + "-" + uuid.NewString()[:8]
	desc := randDescs[rand.Intn(len(randDescs))]
	p := NewProduct(name, desc, decimal.NewFromFloat(rand.Float64()*1000).Round(4), rand.Int63n(100))
	return &p, nil
}

// other placehorder method
type OrderWCtx struct {
	Order
	ctx context.Context
}

func (*Order) New(ctx context.Context, productId string, db DB) (*Order, error) {
	return NewOrder(ctx, productId, db)
}
func (o *OrderWCtx) New(prouctId string, db DB) (*Order, error) {
	return NewOrder(o.ctx, prouctId, db)
}

//  query

type ProductList struct {
	Items  []ProductDisplay `json:"items"`
	Offset int              `json:"offset"`
	Count  int64            `json:"count"`
}

type OrderList struct {
	Items  []Order `json:"items"`
	Offset int     `json:"offset"`
	Count  int64   `json:"count"`
}

// get products
func GetProducts(ctx context.Context, db DB, offset, limit int) (ProductList, error) {
	if offset < 0 {
		offset = 0
	}
	if limit <= 0 {
		limit = 50
	}

	var count int64
	if err := db.QueryRowContext(ctx, `SELECT COUNT(*) FROM products`).Scan(&count); err != nil {
		return ProductList{}, fmt.Errorf("count products: %w", err)
	}

	const query = `
		SELECT
			p.sku,
			p.id,
			p.name,
			p."desc",
			p.price,
			p.commision,
			p.variants,
			p.crt,
			p.up,
			COALESCE(o.sold, 0) AS sold
		FROM products p
		LEFT JOIN (
			SELECT sku, COUNT(*) AS sold
			FROM orders
			GROUP BY sku
		) o ON o.sku = p.sku
		ORDER BY p.crt DESC, p.id DESC
		LIMIT $1 OFFSET $2
	`

	rows, err := db.QueryContext(ctx, query, limit, offset)
	if err != nil {
		return ProductList{}, fmt.Errorf("query products: %w", err)
	}
	defer rows.Close()

	items := make([]ProductDisplay, 0, limit)
	for rows.Next() {
		var item ProductDisplay
		if err := rows.Scan(
			&item.Sku,
			&item.Id,
			&item.Name,
			&item.Description,
			&item.Price,
			&item.Commision,
			&item.Variants,
			&item.Crt,
			&item.Up,
			&item.Sold,
		); err != nil {
			return ProductList{}, fmt.Errorf("scan product: %w", err)
		}

		item.PriceStr = item.Price.StringFixed(4)
		items = append(items, item)
	}

	if err := rows.Err(); err != nil {
		return ProductList{}, fmt.Errorf("iterate products: %w", err)
	}

	return ProductList{
		Items:  items,
		Offset: offset,
		Count:  count,
	}, nil
}

func GetOrders(ctx context.Context, db DB, offset, limit int) (OrderList, error) {
	if offset < 0 {
		offset = 0
	}
	if limit <= 0 {
		limit = 50
	}

	var count int64
	if err := db.QueryRowContext(ctx, `SELECT COUNT(*) FROM orders`).Scan(&count); err != nil {
		return OrderList{}, fmt.Errorf("count orders: %w", err)
	}

	const query = `
		SELECT
			id,
			userid,
			sku,
			status,
			proff,
			reason,
			price,
			commision,
			claimed,
			crt,
			up
		FROM orders
		ORDER BY crt DESC, id DESC
		LIMIT $1 OFFSET $2
	`

	rows, err := db.QueryContext(ctx, query, limit, offset)
	if err != nil {
		return OrderList{}, fmt.Errorf("query orders: %w", err)
	}
	defer rows.Close()

	items := make([]Order, 0, limit)
	for rows.Next() {
		var item Order
		if err := rows.Scan(
			&item.Id,
			&item.User,
			&item.Sku,
			&item.Status,
			&item.Proff,
			&item.CanceledReason,
			&item.Price,
			&item.Commision,
			&item.Claimed,
			&item.Crt,
			&item.Up,
		); err != nil {
			return OrderList{}, fmt.Errorf("scan order: %w", err)
		}

		items = append(items, item)
	}

	if err := rows.Err(); err != nil {
		return OrderList{}, fmt.Errorf("iterate orders: %w", err)
	}

	return OrderList{
		Items:  items,
		Offset: offset,
		Count:  count,
	}, nil
}
