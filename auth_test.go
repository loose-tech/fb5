package fb5_test

// import (
// 	"context"
// 	"crypto/ed25519"
// 	"database/sql"
// 	"encoding/base64"
// 	"encoding/json"
// 	"errors"
// 	"fmt"
// 	"testing"
// 	"time"
//
// 	"github.com/google/uuid"
// 	"github.com/loose-tech/fb5"
// 	"github.com/stretchr/testify/require"
// 	"golang.org/x/crypto/ssh"
// )
//
// func newTestAuth(t *testing.T) (*fb5.Auth, *sql.DB) {
// 	t.Helper()
// 	db, err := fb5.OpenDB()
// 	require.NoError(t, err, "open db (run via ./dev test -db)")
// 	t.Cleanup(func() { _ = db.Close() })
// 	// redis empty -> in-memory fallback (tests must not depend on redis)
// 	a := fb5.NewAuth(db, "test-secret", false, false,
// 		"", "", "http://localhost:5000/auth/callback", "http://localhost:5173", "", fb5.NewSender())
// 	return a, db
// }
//
// func uniqEmail(prefix string) string {
// 	return fmt.Sprintf("%s-%d@test.com", prefix, time.Now().UnixNano())
// }
//
// func TestSignupLogin(t *testing.T) {
// 	a, db := newTestAuth(t)
// 	ctx := context.Background()
// 	email := uniqEmail("core")
//
// 	ad, toks, err := a.SignUp(ctx, email, "Pass1234", "127.0.0.1", "go-test")
// 	require.NoError(t, err)
// 	require.NotEmpty(t, ad.Id)
// 	require.NotEmpty(t, toks.Access)
// 	require.NotEmpty(t, toks.Refresh)
//
// 	// duplicate email
// 	_, _, err = a.SignUp(ctx, email, "Pass1234", "", "")
// 	require.ErrorIs(t, err, fb5.ErrEmailTaken)
//
// 	// wrong password
// 	_, _, err = a.Login(ctx, email, "WrongPass99", "", "")
// 	require.ErrorIs(t, err, fb5.ErrBadCreds)
//
// 	// correct login
// 	ad2, toks2, err := a.Login(ctx, email, "Pass1234", "127.0.0.1", "go-test")
// 	require.NoError(t, err)
// 	require.Equal(t, ad.Id, ad2.Id)
//
// 	// jwt roundtrip
// 	got, err := a.UserFromJWT(ctx, toks2.Access)
// 	require.NoError(t, err)
// 	require.Equal(t, email, got.Email)
//
// 	// accounts binding row exists with same id
// 	var n int
// 	err = db.QueryRowContext(ctx, `SELECT count(*) FROM accounts WHERE id = $1`, ad.Id).Scan(&n)
// 	require.NoError(t, err)
// 	require.Equal(t, 1, n)
// }
//
// // func TestCodeCooldownAndRedeem(t *testing.T) {
// // 	a, _ := newTestAuth(t)
// // 	ctx := context.Background()
// // 	email := uniqEmail("codes")
// //
// // 	// non-prod -> fixed 123456
// // 	code, err := a.IssueCode(ctx, email, "login")
// // 	require.NoError(t, err)
// // 	require.Equal(t, "123456", code)
// //
// // 	// immediate re-issue blocked by cooldown
// // 	_, err = a.IssueCode(ctx, email, "login")
// // 	require.ErrorIs(t, err, fb5.ErrCooldown)
// //
// // 	// wrong code fails
// // 	require.ErrorIs(t, a.RedeemCode(ctx, email, "login", "000000"), fb5.ErrBadCode)
// //
// // 	// right code works once
// // 	require.NoError(t, a.RedeemCode(ctx, email, "login", "123456"))
// // 	require.ErrorIs(t, a.RedeemCode(ctx, email, "login", "123456"), fb5.ErrBadCode)
// // }
//
// // func TestVerifyForgotResetChangePass(t *testing.T) {
// // 	a, db := newTestAuth(t)
// // 	ctx := context.Background()
// // 	email := uniqEmail("life")
// //
// // 	_, _, err := a.SignUp(ctx, email, "Pass1234", "", "")
// // 	require.NoError(t, err)
// //
// // 	// verify email
// // 	_, err = a.IssueCode(ctx, email, "verify")
// // 	require.NoError(t, err)
// // 	require.NoError(t, a.VerifyEmail(ctx, email, "123456"))
// // 	var vfy bool
// // 	err = db.QueryRowContext(ctx, `SELECT vfy FROM auth WHERE email = $1`, email).Scan(&vfy)
// // 	require.NoError(t, err)
// // 	require.True(t, vfy)
// //
// // 	// forgot -> reset
// // 	_, err = a.Forgot(ctx, email)
// // 	require.NoError(t, err)
// // 	require.NoError(t, a.Reset(ctx, email, "123456", "NewPass123"))
// // 	_, _, err = a.Login(ctx, email, "NewPass123", "", "")
// // 	require.NoError(t, err)
// // 	_, _, err = a.Login(ctx, email, "Pass1234", "", "")
// // 	require.ErrorIs(t, err, fb5.ErrBadCreds)
// //
// // 	// change pass
// // 	ad, _ := fb5.GetAuthData(ctx, db, email)
// // 	require.NoError(t, a.ChangePass(ctx, ad.Id, "NewPass123", "FinalPass99"))
// // 	_, _, err = a.Login(ctx, email, "FinalPass99", "", "")
// // 	require.NoError(t, err)
// // 	require.ErrorIs(t, a.ChangePass(ctx, ad.Id, "wrong-old", "Xyz12345"), fb5.ErrBadCreds)
// // }
//
// func TestShopMagic(t *testing.T) {
// 	a, db := newTestAuth(t)
// 	ctx := context.Background()
// 	email := uniqEmail("shop")
//
// 	_, err := a.ShopLogin(ctx, email)
// 	require.NoError(t, err)
//
// 	ad, toks, err := a.ShopVerify(ctx, email, "123456", "127.0.0.1", "go-test")
// 	require.NoError(t, err)
// 	require.True(t, ad.Magic)
// 	require.NotEmpty(t, toks.Access)
//
// 	// immediate re-issue blocked by cooldown (by design)
// 	_, err = a.ShopLogin(ctx, email)
// 	require.ErrorIs(t, err, fb5.ErrCooldown)
//
// 	// magic user has no password
// 	_, _, err = a.Login(ctx, email, "anything1", "", "")
// 	require.ErrorIs(t, err, fb5.ErrBadCreds)
//
// 	// helper lookup
// 	got, err := fb5.GetAuthData(ctx, db, email)
// 	require.NoError(t, err)
// 	require.Equal(t, ad.Id, got.Id)
// 	got2, err := fb5.GetAuthDataById(ctx, db, ad.Id)
// 	require.NoError(t, err)
// 	require.Equal(t, email, got2.Email)
// }
//
// func TestDevAdminHandshake(t *testing.T) {
// 	ctx := context.Background()
//
// 	pub, priv, err := ed25519.GenerateKey(nil)
// 	require.NoError(t, err)
//
// 	prevPub := fb5.PUBKEY
// 	t.Cleanup(func() { fb5.PUBKEY = prevPub })
//
// 	sshPub, err := ssh.NewPublicKey(pub)
// 	require.NoError(t, err)
// 	require.NoError(t, fb5.SetAdminPubKey(string(ssh.MarshalAuthorizedKey(sshPub))))
//
// 	// 1. Non-UUId nonce rejected
// 	badUUIdSig := ed25519.Sign(priv, []byte("not-a-uuid"))
// 	require.ErrorIs(t, fb5.AdminSign(ctx, "not-a-uuid", base64.StdEncoding.EncodeToString(badUUIdSig)), fb5.ErrBadNonce)
//
// 	// 2. Bad signature fails and does not burn the nonce
// 	nonce := uuid.NewString()
// 	wrongSig := ed25519.Sign(priv, []byte("wrong"))
// 	require.ErrorIs(t, fb5.AdminSign(ctx, nonce, base64.StdEncoding.EncodeToString(wrongSig)), fb5.ErrBadSig)
//
// 	// 3. Valid signature over UUId succeeds once, then replay within 30s fails
// 	goodSig := ed25519.Sign(priv, []byte(nonce))
// 	require.NoError(t, fb5.AdminSign(ctx, nonce, base64.StdEncoding.EncodeToString(goodSig)))
// 	require.ErrorIs(t, fb5.AdminSign(ctx, nonce, base64.StdEncoding.EncodeToString(goodSig)), fb5.ErrBadNonce)
// }
// func TestRefreshLogout(t *testing.T) {
// 	a, _ := newTestAuth(t)
// 	ctx := context.Background()
// 	email := uniqEmail("sess")
//
// 	_, toks, err := a.SignUp(ctx, email, "Pass1234", "", "")
// 	require.NoError(t, err)
//
// 	// rotate
// 	toks2, err := a.Refresh(ctx, toks.Refresh)
// 	require.NoError(t, err)
// 	require.NotEqual(t, toks.Refresh, toks2.Refresh)
//
// 	// old refresh is dead after rotation
// 	_, err = a.Refresh(ctx, toks.Refresh)
// 	require.Error(t, err)
//
// 	// new refresh works
// 	_, err = a.Refresh(ctx, toks2.Refresh)
// 	require.NoError(t, err)
//
// 	// logout kills it
// 	a.Logout(ctx, toks2.Refresh)
// 	_, err = a.Refresh(ctx, toks2.Refresh)
// 	require.Error(t, err)
// }
//
// func TestLoginsRawRow(t *testing.T) {
// 	a, db := newTestAuth(t)
// 	ctx := context.Background()
// 	email := uniqEmail("audit")
//
// 	ad, _, err := a.SignUp(ctx, email, "Pass1234", "203.0.113.7", "curl/8")
// 	require.NoError(t, err)
//
// 	var raw []byte
// 	var provider string
// 	err = db.QueryRowContext(ctx,
// 		`SELECT provider, raw FROM logins WHERE userid = $1 ORDER BY crt DESC LIMIT 1`,
// 		ad.Id,
// 	).Scan(&provider, &raw)
// 	require.NoError(t, err)
// 	require.Equal(t, "core", provider)
//
// 	var m map[string]string
// 	require.NoError(t, json.Unmarshal(raw, &m))
// 	require.Equal(t, email, m["email"])
// 	require.Equal(t, "203.0.113.7", m["ip"])
// 	require.Equal(t, "curl/8", m["ua"])
// 	// never passwords in audit
// 	require.NotContains(t, string(raw), "Pass1234")
// }
//
// // func TestAddPass(t *testing.T) {
// // 	a, db := newTestAuth(t)
// // 	ctx := context.Background()
// //
// // 	// google-like identity: no hash
// // 	email := uniqEmail("nopass")
// // 	id := uuid.NewString()
// // 	_, err := db.ExecContext(ctx,
// // 		`INSERT INTO auth (id, email, sub, vfy) VALUES ($1, $2, 'gs-x', true)`, id, email)
// // 	require.NoError(t, err)
// //
// // 	// password login impossible before
// // 	_, _, err = a.Login(ctx, email, "Pass1234", "", "")
// // 	require.Error(t, err)
// //
// // 	// add password
// // 	require.NoError(t, a.AddPass(ctx, id, "Pass1234"))
// //
// // 	// now login works + providers show it
// // 	_, _, err = a.Login(ctx, email, "Pass1234", "", "")
// // 	require.NoError(t, err)
// // 	ad, err := fb5.GetAuthData(ctx, db, email)
// // 	require.NoError(t, err)
// // 	require.Contains(t, ad.Providers, "email+password")
// // 	require.Contains(t, ad.Providers, "google")
// //
// // 	// second add -> conflict
// // 	require.ErrorIs(t, a.AddPass(ctx, id, "AnotherPass1"), fb5.ErrHasPass)
// // }
//
// //
// // func TestLinks(t *testing.T) {
// // 	a, db := newTestAuth(t)
// // 	ctx := context.Background()
// //
// // 	// verify link
// // 	vemail := uniqEmail("vlink")
// // 	_, _, err := a.SignUp(ctx, vemail, "Pass1234", "", "")
// // 	require.NoError(t, err)
// // 	token, err := a.IssueLink(ctx, vemail, "verify")
// // 	require.NoError(t, err)
// // 	require.Contains(t, a.LinkURL("verify", token), "/verify/confirm?t=")
// // 	require.NoError(t, a.VerifyByLink(ctx, token))
// // 	// one-time
// // 	require.ErrorIs(t, a.VerifyByLink(ctx, token), fb5.ErrBadCode)
// // 	var vfy bool
// // 	err = db.QueryRowContext(ctx, `SELECT vfy FROM auth WHERE email = $1`, vemail).Scan(&vfy)
// // 	require.NoError(t, err)
// // 	require.True(t, vfy)
// //
// // 	// reset link
// // 	remail := uniqEmail("rlink")
// // 	_, _, err = a.SignUp(ctx, remail, "Pass1234", "", "")
// // 	require.NoError(t, err)
// // 	token, err = a.IssueLink(ctx, remail, "reset")
// // 	require.NoError(t, err)
// // 	require.NoError(t, a.ResetByLink(ctx, token, "NewPass123"))
// // 	_, _, err = a.Login(ctx, remail, "NewPass123", "", "")
// // 	require.NoError(t, err)
// // 	_, _, err = a.Login(ctx, remail, "Pass1234", "", "")
// // 	require.ErrorIs(t, err, fb5.ErrBadCreds)
// //
// // 	// shop link: creates magic user + session
// // 	semail := uniqEmail("slink")
// // 	token, err = a.IssueLink(ctx, semail, "login")
// // 	require.NoError(t, err)
// // 	ad, toks, err := a.ShopByLink(ctx, token, "127.0.0.1", "go-test")
// // 	require.NoError(t, err)
// // 	require.True(t, ad.Magic)
// // 	require.NotEmpty(t, toks.Access)
// //
// // 	// link token is one-time: reuse fails
// // 	_, _, err = a.ShopByLink(ctx, token, "", "")
// // 	require.ErrorIs(t, err, fb5.ErrBadCode)
// // }
//
// func TestLinkSub(t *testing.T) {
// 	a, db := newTestAuth(t)
// 	ctx := context.Background()
// 	email := uniqEmail("link")
//
// 	_, _, err := a.SignUp(ctx, email, "Pass1234", "", "")
// 	require.NoError(t, err)
//
// 	sub := "gs-" + uniqEmail("")
// 	require.NoError(t, a.LinkSub(ctx, email, sub))
// 	require.NoError(t, a.LinkSub(ctx, email, sub)) // idempotent
// 	ad, err := fb5.GetAuthData(ctx, db, email)
// 	require.NoError(t, err)
// 	require.Equal(t, sub, ad.Sub)
//
// 	require.True(t, errors.Is(a.LinkSub(ctx, uniqEmail("ghost"), "x"), fb5.ErrNoUser))
// }
//
// func TestAccount(t *testing.T) {
// 	a, db := newTestAuth(t)
// 	ctx := t.Context()
//
// 	t.Run("create and insert account", func(t *testing.T) {
// 		email := uniqEmail("core")
// 		ad, _, err := a.SignUp(ctx, email, "Pass1234", "127.0.0.1", "go-test")
// 		require.NoError(t, err)
// 		require.NotEmpty(t, ad.Id)
//
// 		acc, err := fb5.NewAccount(ad.Id)
// 		require.NoError(t, err, "should have created a new account")
// 		require.NoError(t, acc.I(db, ctx))
//
// 		t.Cleanup(func() {
// 			_ = a.DeleteAccount(context.Background(), ad.Id)
// 		})
// 	})
//
// 	t.Run("exists in auth and accounts", func(t *testing.T) {
// 		email := uniqEmail("exists")
// 		ad, _, err := a.SignUp(ctx, email, "Pass1234", "127.0.0.1", "go-test")
// 		require.NoError(t, err)
//
// 		acc, err := fb5.NewAccount(ad.Id)
// 		require.NoError(t, err)
// 		require.NoError(t, acc.I(db, ctx))
//
// 		// Check auth row exists
// 		got, err := fb5.GetAuthDataById(ctx, db, ad.Id)
// 		require.NoError(t, err)
// 		require.Equal(t, email, got.Email)
//
// 		// Check accounts row exists
// 		var accId string
// 		err = db.QueryRowContext(ctx, `SELECT id FROM accounts WHERE id = $1`, ad.Id).Scan(&accId)
// 		require.NoError(t, err)
// 		require.Equal(t, ad.Id, accId)
//
// 		require.NoError(t, a.DeleteAccount(ctx, ad.Id))
// 	})
//
// 	t.Run("delete removes account and sessions", func(t *testing.T) {
// 		email := uniqEmail("delete")
// 		ad, toks, err := a.SignUp(ctx, email, "Pass1234", "127.0.0.1", "go-test")
// 		require.NoError(t, err)
// 		require.NotEmpty(t, toks.Refresh)
//
// 		acc, err := fb5.NewAccount(ad.Id)
// 		require.NoError(t, err)
// 		require.NoError(t, acc.I(db, ctx))
//
// 		require.NoError(t, a.DeleteAccount(ctx, ad.Id))
//
// 		// Verify auth user is gone
// 		_, err = fb5.GetAuthDataById(ctx, db, ad.Id)
// 		require.ErrorIs(t, err, fb5.ErrNoUser)
//
// 		// Verify refresh session no longer works
// 		_, err = a.Refresh(ctx, toks.Refresh)
// 		require.Error(t, err)
//
// 		// Verify accounts row is gone (if DeleteAccount deletes from accounts)
// 		var exists bool
// 		err = db.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM accounts WHERE id = $1)`, ad.Id).Scan(&exists)
// 		require.NoError(t, err)
// 		require.False(t, exists)
// 	})
//
// 	t.Run("delete nonexistent user returns ErrNoUser", func(t *testing.T) {
// 		err := a.DeleteAccount(ctx, "00000000-0000-0000-0000-000000000000")
// 		require.ErrorIs(t, err, fb5.ErrNoUser)
// 	})
// }
