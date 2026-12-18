package fb5

// import (
// 	"context"
// )

// ---------------------------------------------------------------------------
// shop: email-only magic login
// ---------------------------------------------------------------------------

// ShopVerify redeems the login code and finds-or-creates the magic identity.
// func ShopVerify(ctx context.Context, email, code, ip, ua string) (*AuthData, *SessionTokens, error) {
// 	if err := a.RedeemCode(ctx, email, "login", code); err != nil {
// 		return nil, nil, err
// 	}
// 	ad, _, err := a.userByEmail(ctx, email)
// 	if errors.Is(err, ErrNoUser) {
// 		auth := AuthData{
// 			Email: email,
// 		}
// 		id, cerr := a.createUser(ctx, norm(email), "", "", true, true)
// 		if cerr != nil {
// 			return nil, nil, cerr
// 		}
// 		ad = &AuthData{Id: id, Email: Norm(email), Magic: true}
// 	} else if err != nil {
// 		return nil, nil, err
// 	}
// 	return ad, toks, err
// }
