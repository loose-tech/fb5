package fb5

// import (
// 	"context"
// 	"errors"
// 	"log/slog"
// )

type AuthInfo struct {
	Email    string `json:"email"`
	Password string `json:"password"`
}

// SignUp registers an email+password identity and logs it in.
// func SignUp(ctx context.Context, email, password, ip, ua string) (*AuthData, *SessionTokens, error) {
// 	email = Norm(email)
//
// 	if !ValidEmail(email) {
// 		return nil, nil, errors.New("invalid email")
// 	}
// 	err := CheckPassword(password)
// 	hash, err := HashPassword(password, defaultParams)
// 	if err != nil {
// 		return nil, nil, err
// 	}
// 	ad := &AuthData{Email: email}
// 	if err := ad.I(a.db, hash, ctx); err != nil {
// 		return nil, nil, err
// 	}
// 	acc, err := NewAccount(ad.Id)
// 	if err != nil {
// 		return nil, nil, err
// 	}
// 	if err := acc.I(a.db, ctx); err != nil {
// 		slog.Error("failed to save acc", "err", err)
// 		return nil, nil, err
// 	}
// 	toks, err := NewSession(ctx, *ad, "core", ip, ua)
// 	return ad, toks, err
// }
