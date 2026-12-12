package fb5

import (
	"time"

	"github.com/shopspring/decimal"
)

type Product struct {
	Sku         string
	Name        string
	Description *string
	Id          string
	Price       decimal.Decimal
	Commision   int64
	Variants    []string
	Crt         time.Time
	Up          *time.Time
}

type Order struct {
	Sku       string
	Id        string
	Paid      string
	Proff     string
	Status    string
	Claimed   string
	Commision int64
	Price     decimal.Decimal
	Crt       time.Time
	Up        *time.Time
}

type CartId string

type Payment struct {
	Id     string
	Status string
	Proff  string
	Crt    time.Time
	Up     *time.Time
}
