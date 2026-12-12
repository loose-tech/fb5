package fb5

import (
	"errors"
	"slices"
	"time"

	"github.com/shopspring/decimal"
)

var InvalidAuthErr = errors.New("Invalid Error Auth")
var NoAvailableAccountErr = errors.New("No Available accounts")
var ErrInvalidEmail = errors.New("Invalid Email")
var ErrIvalidPassword = errors.New("Invalid Password")

type Auth struct{}

// NOTE: this is only a test
var Logged = false
var Signed = false

func (a *Auth) Auth(id string) error {
	if Logged {
		return nil
	}
	return InvalidAuthErr
}

type AuthInfo struct {
	Password  string
	RPassword *string
	Email     string
}

func Login(method string, info AuthInfo) error {
	avMenthods := []string{"login", "signup"}
	if slices.Contains(avMenthods, method) == false {
		return NoAvailableAccountErr
	}

	var signed = func() error {
		if info.Email == "test@mail.com" || info.Email == "test@mail1.com" {
			return nil
		}
		return ErrInvalidEmail
	}

	var checkEmail = func() error {
		if method == "login" {
			if Signed && signed() != nil {
				return ErrInvalidEmail
			}
			if info.Email == "test@mail.com" {
				return nil
			}
		} else {
			if info.Email == "test1@mail.com" {
				return nil
			}
		}
		return ErrInvalidEmail
	}
	if err := checkEmail(); err != nil {
		return err
	}

	if info.Password != "Pass1234" {
		return ErrIvalidPassword
	}

	return nil

}

// account
type Account struct {
	Points  decimal.Decimal
	Orders  int64
	Tickets int64
	Crt     time.Time
}

func (a *Account) I() (int64, error) {
	return 0, nil
}
