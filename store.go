package fb5

import (
	"context"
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
	Price       decimal.Decimal `json:"-"`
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

// insert product
func (p *Product) I(db DB, ctx context.Context) error {
	query := `INSERT INTO products (id, sku, name, "desc", price, commision)
	          VALUES ($1, $2, $3, $4, $5, $6) RETURNING id`
	row := db.QueryRowContext(ctx, query, p.Id, p.Sku, p.Name, p.Description, p.Price, p.Commision)
	if err := row.Scan(&p.Id); err != nil {
		return err
	}
	return nil
}

func (o *Order) I(db DB, ctx context.Context) error {
	id := o.Id
	if id == "" {
		id = uuid.NewString()
	}
	query := `INSERT INTO orders (id, price, commision) VALUES ($1, $2, $3)`
	_, err := db.ExecContext(ctx, query, id, o.Price, o.Commision)
	if err != nil {
		return err
	}
	o.Id = id
	return nil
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
