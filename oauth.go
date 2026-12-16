package fb5

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/url"
)

// GoogleLogin exchanges an authorization code and starts a session. Existing
// email+password identity gets linked via sub; new emails get a google row.
func (a *Auth) GoogleLogin(ctx context.Context, code, ip, ua string) (*AuthData, *SessionTokens, error) {
	form := url.Values{}
	form.Set("grant_type", "authorization_code")
	form.Set("client_id", a.googleId)
	form.Set("client_secret", a.googleSecret)
	form.Set("redirect_uri", a.googleRedir)
	form.Set("code", code)

	resp, err := a.http.PostForm("https://oauth2.googleapis.com/token", form)
	if err != nil {
		return nil, nil, err
	}
	defer resp.Body.Close()
	var tr struct {
		IDToken          string `json:"id_token"`
		Error            string `json:"error"`
		ErrorDescription string `json:"error_description"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&tr); err != nil {
		return nil, nil, err
	}
	if tr.IDToken == "" {
		msg := tr.Error
		if tr.ErrorDescription != "" {
			msg = tr.ErrorDescription
		}
		return nil, nil, fmt.Errorf("google token exchange: %s", msg)
	}

	claims, err := a.verifyGoogleId(ctx, tr.IDToken)
	if err != nil {
		return nil, nil, err
	}

	ad, _, err := a.userByEmail(ctx, claims.Email)
	if errors.Is(err, ErrNoUser) {
		ad = &AuthData{Sub: claims.Sub, Email: norm(claims.Email)}
		if err := ad.I(a.db, "", ctx); err != nil {
			slog.Error("failed to insert authdata", "err", err)
			return nil, nil, err
		}
	} else if err != nil {
		return nil, nil, err
	} else if ad.Sub == "" || ad.Sub != claims.Sub {
		if err := a.LinkSub(ctx, claims.Email, claims.Sub); err != nil {
			return nil, nil, err
		}
		ad.Sub = claims.Sub
	}

	toks, err := a.NewSession(ctx, *ad, "google", ip, ua)
	return ad, toks, err
}
