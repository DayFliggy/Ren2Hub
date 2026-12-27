package service

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/stretchr/testify/require"
)

func TestUpstreamAuthPATPersistFailureKeepsOldAndCleansNew(t *testing.T) {
	for _, secondFactor := range []bool{false, true} {
		t.Run(fmt.Sprintf("two_factor_%t", secondFactor), func(t *testing.T) {
			db := setupUpstreamRatioTest(t)
			t.Setenv("CRYPTO_SECRET", "fixture")
			const previous = 7
			var a model.UpstreamAccount
			var issued, revoked, logouts atomic.Int32
			issued.Store(previous)
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				var data any
				switch r.URL.Path {
				case "/api/user/login/encryption-key":
					data = map[string]bool{"enabled": false}
				case "/api/user/login":
					if secondFactor {
						data = map[string]any{"require_verification": true, "flow_token": "flow"}
					} else {
						data = map[string]string{"access_token": "session"}
					}
				case "/api/user/login/verify":
					data = map[string]string{"access_token": "session"}
				case "/api/verify":
					data = map[string]string{"proof_token": "proof"}
				case "/api/user/access_tokens":
					id := issued.Add(1)
					data = map[string]any{"item": map[string]int32{"id": id}, "token": fmt.Sprintf("nap_fixture_%d", id)}
				case "/api/user/auth/logout":
					logouts.Add(1)
				default:
					id, err := strconv.Atoi(strings.TrimPrefix(r.URL.Path, "/api/user/access_tokens/"))
					if err != nil || r.Method != "DELETE" {
						t.Error("unexpected endpoint", r.Method, r.URL.Path)
						w.WriteHeader(400)
						return
					}
					saved, e := model.GetUpstreamAccount(a.ID)
					if e != nil {
						t.Error(e)
						return
					}
					cred, e := openUpstreamCredential(saved)
					if e != nil || cred.RemotePATID == id {
						t.Error("revoked locally active credential", id, e)
					}
					revoked.Store(int32(id))
				}
				b, err := common.Marshal(map[string]any{"success": true, "data": data})
				if err != nil {
					t.Error(err)
					return
				}
				_, _ = w.Write(b)
			}))
			t.Cleanup(server.Close)
			a = model.UpstreamAccount{Name: "fixture", Platform: "newapi", BaseURL: server.URL, CredentialUID: "12345678-uid", Status: "active"}
			var err error
			a.CredentialCiphertext, err = sealUpstreamCredential(&a, UpstreamCredential{PAT: "nap_old", RemotePATID: previous})
			require.NoError(t, err)
			require.NoError(t, model.CreateUpstreamAccount(&a))
			run := func() error {
				out, err := StartUpstreamAuth(context.Background(), 1, UpstreamAuthRequest{AccountID: a.ID, Username: "u", Password: "p"})
				if err != nil {
					return err
				}
				if secondFactor {
					require.NotEmpty(t, out.Challenge)
					out, err = CompleteUpstreamAuth(context.Background(), 1, out.Challenge, "001234")
				}
				if err == nil {
					require.Equal(t, a.ID, out.AccountID)
				}
				return err
			}
			require.NoError(t, db.Exec("CREATE TRIGGER fail_reauth BEFORE UPDATE OF credential_ciphertext ON upstream_accounts BEGIN SELECT RAISE(ABORT, 'write failed'); END").Error)
			require.Error(t, run())
			require.EqualValues(t, 8, revoked.Load())
			require.EqualValues(t, 1, logouts.Load())
			saved, e := model.GetUpstreamAccount(a.ID)
			require.NoError(t, e)
			require.Equal(t, a.CredentialCiphertext, saved.CredentialCiphertext)
			require.NoError(t, db.Exec("DROP TRIGGER fail_reauth").Error)
			require.NoError(t, run())
			require.EqualValues(t, previous, revoked.Load())
			require.EqualValues(t, 2, logouts.Load())
			saved, e = model.GetUpstreamAccount(a.ID)
			require.NoError(t, e)
			cred, e := openUpstreamCredential(saved)
			require.NoError(t, e)
			require.Equal(t, "nap_fixture_9", cred.PAT)
		})
	}
}

func TestUpstreamAuthInvalidVerificationPreservesChallenge(t *testing.T) {
	setupUpstreamRatioTest(t)
	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { calls.Add(1); w.WriteHeader(400) }))
	defer server.Close()
	challenge, e := storeUpstreamChallenge(upstreamChallenge{admin: 7, platform: "sub2api", base: server.URL, token: "flow"})
	require.NoError(t, e)
	for _, code := range []string{"", "12345", "1234567", "12345a", "+12345", "12 345", "１２３４５６"} {
		_, e = CompleteUpstreamAuth(context.Background(), 7, challenge.Challenge, code)
		require.EqualError(t, e, "invalid_verification_code")
	}
	require.Zero(t, calls.Load())
	_, e = CompleteUpstreamAuth(context.Background(), 7, challenge.Challenge, "001234")
	require.EqualError(t, e, "upstream_http_400")
	_, e = CompleteUpstreamAuth(context.Background(), 7, challenge.Challenge, "001234")
	require.EqualError(t, e, "challenge_invalid")
	require.EqualValues(t, 1, calls.Load())
}

const legacyNewAPIStatus = `{"success":true,"data":{"version":"v0.0.0","turnstile_check":false,"password_login_enabled":true}}`

func TestLegacyNewAPIImportAndSync(t *testing.T) {
	setupUpstreamRatioTest(t)
	t.Setenv("CRYPTO_SECRET", "fixture")
	ctx := context.Background()
	var lists atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "GET" || r.Header.Get("Cookie") != "" {
			t.Error("unexpected request or login cookie")
		}
		auth, uid := r.Header.Get("Authorization"), r.Header.Get("New-Api-User")
		if r.URL.Path == "/api/status" {
			if auth != "" || uid != "" {
				t.Error("public status must be anonymous")
			}
			fmt.Fprint(w, legacyNewAPIStatus)
			return
		}
		if auth != "Bearer fixture" || (uid != "42" && uid != "99") {
			w.WriteHeader(401)
			return
		}
		switch r.URL.Path {
		case "/api/user/self":
			fmt.Fprint(w, `{"success":true,"data":{"id":42,"username":"test","group":"default","quota":1000}}`)
		case "/api/user/self/groups":
			fmt.Fprint(w, `{"success":true,"data":{"default":{"ratio":1}}}`)
		case "/api/token/":
			lists.Add(1)
			fmt.Fprint(w, `{"success":true,"data":{"items":[],"total":0,"page":1,"page_size":100}}`)
		default:
			t.Error("unexpected endpoint", r.URL.Path)
			w.WriteHeader(404)
		}
	}))
	t.Cleanup(server.Close)
	var input UpstreamAuthRequest
	require.NoError(t, common.Unmarshal([]byte(`{"platform":"newapi","name":"test","pat":"fixture","legacy_user_id":42}`), &input))
	input.BaseURL = server.URL
	out, err := StartUpstreamAuth(ctx, 1, input)
	require.NoError(t, err)
	require.Positive(t, out.AccountID)
	require.NoError(t, SyncUpstreamAccount(ctx, out.AccountID))
	require.EqualValues(t, 1, lists.Load())
	before, err := model.GetUpstreamAccount(out.AccountID)
	require.NoError(t, err)
	cred, err := openUpstreamCredential(before)
	require.NoError(t, err)
	require.Equal(t, UpstreamCredential{PAT: "fixture", LegacyUserID: 42}, cred)
	var reauth UpstreamAuthRequest
	require.NoError(t, common.Unmarshal([]byte(`{"pat":"fixture","legacy_user_id":99}`), &reauth))
	reauth.AccountID = out.AccountID
	_, err = StartUpstreamAuth(ctx, 1, reauth)
	require.EqualError(t, err, "legacy_user_mismatch")
	after, err := model.GetUpstreamAccount(out.AccountID)
	require.NoError(t, err)
	require.Equal(t, before.CredentialCiphertext, after.CredentialCiphertext)
	input.AccountID = out.AccountID
	input.BaseURL, input.Platform = "", ""
	result, err := StartUpstreamAuth(ctx, 1, input)
	require.NoError(t, err)
	require.Equal(t, out, result)
	_, err = ListManagedKeys(ctx, out.AccountID)
	require.NoError(t, err)
	require.EqualValues(t, 2, lists.Load())
}

func TestLegacyNewAPILogin(t *testing.T) {
	for _, twoFactor := range []bool{false, true} {
		t.Run(fmt.Sprintf("two_factor_%t", twoFactor), func(t *testing.T) {
			var logouts, logins atomic.Int32
			server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Header.Get("Authorization") != "" || r.Header.Get("New-Api-User") != "" {
					t.Error("unexpected management headers")
				}
				switch r.Method + " " + r.URL.Path {
				case "GET /api/status":
					fmt.Fprint(w, legacyNewAPIStatus)
				case "GET /api/user/login/encryption-key":
					http.NotFound(w, r)
				case "POST /api/user/login":
					logins.Add(1)
					var fields map[string]string
					if err := common.DecodeJson(r.Body, &fields); err != nil || fields["username"] != "demo" || fields["password"] != "fixture" || len(fields) != 2 {
						t.Error("unexpected login fields")
					}
					http.SetCookie(w, &http.Cookie{Name: "session", Value: "fixture", Secure: true, Path: "/"})
					if twoFactor {
						fmt.Fprint(w, `{"success":true,"data":{"require_2fa":true}}`)
						return
					}
					fmt.Fprint(w, `{"success":true,"data":{"id":42}}`)
				case "POST /api/user/login/2fa":
					var fields map[string]string
					if err := common.DecodeJson(r.Body, &fields); err != nil || fields["code"] != "004200" || r.Header.Get("Cookie") != "session=fixture" || !twoFactor {
						t.Error("invalid verification request")
					}
					fmt.Fprint(w, `{"success":true,"data":{"id":42}}`)
				case "GET /api/user/logout":
					if r.Header.Get("Cookie") != "session=fixture" {
						t.Error("missing session")
					}
					logouts.Add(1)
					fmt.Fprint(w, `{"success":true}`)
				default:
					if r.Method == http.MethodGet && !strings.HasPrefix(r.URL.Path, "/api/") {
						http.NotFound(w, r)
						return
					}
					t.Error("unexpected endpoint", r.URL.Path)
					w.WriteHeader(404)
				}
			}))
			t.Cleanup(server.Close)
			adapter := func() *upstreamAdapter {
				a, err := newUpstreamAdapter("newapi", server.URL, "", UpstreamCredential{})
				require.NoError(t, err)
				a.client.Transport = server.Client().Transport
				return a
			}
			a := adapter()
			ctx := context.Background()
			caps, err := a.Probe(ctx)
			require.NoError(t, err)
			require.True(t, caps.LegacyNewAPI && caps.PasswordLoginAvailable)
			_, err = a.Login(ctx, "demo", "fixture", "test-uid", 0, func(UpstreamCredential) error { t.Fatal("unexpected persistence"); return nil })
			require.EqualError(t, err, "newapi_password_key_missing")
			require.Zero(t, logins.Load())
			id, pending, err := a.legacyNewAPILogin(ctx, "demo", "fixture")
			require.NoError(t, err)
			require.Equal(t, twoFactor, pending)
			if pending {
				require.Zero(t, id)
				require.Zero(t, logouts.Load())
				challenge, err := storeUpstreamChallenge(upstreamChallenge{admin: 7, legacyJar: a.client.Jar})
				require.NoError(t, err)
				_, err = consumeUpstreamChallenge(8, challenge.Challenge, "004200")
				require.EqualError(t, err, "challenge_invalid")
				c, err := consumeUpstreamChallenge(7, challenge.Challenge, "004200")
				require.NoError(t, err)
				next := adapter()
				next.client.Jar = c.legacyJar
				id, err = next.completeLegacyNewAPILogin(ctx, "004200")
				require.NoError(t, err)
				_, err = consumeUpstreamChallenge(7, challenge.Challenge, "004200")
				require.EqualError(t, err, "challenge_invalid")
			}
			require.Equal(t, 42, id)
			require.EqualValues(t, 1, logins.Load())
			require.EqualValues(t, 1, logouts.Load())
		})
	}
}

func TestLegacyNewAPIRejectsUnsafeLogin(t *testing.T) {
	for _, tc := range []struct {
		name, status string
		keyStatus    int
		wantErr      string
	}{
		{"http", legacyNewAPIStatus, 404, "legacy_login_unavailable"},
		{"modern", strings.Replace(legacyNewAPIStatus, `"version"`, `"password_login_encryption_enabled":true,"version"`, 1), 404, "legacy_login_unavailable"},
		{"captcha", strings.Replace(legacyNewAPIStatus, "false", "true", 1), 404, "legacy_login_unavailable"},
		{"forbidden", legacyNewAPIStatus, 403, "upstream_auth_failed"},
		{"malformed key", legacyNewAPIStatus, 200, "upstream_invalid_response"},
		{"modern key", legacyNewAPIStatus, 200, "legacy_login_unavailable"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				switch r.Method + " " + r.URL.Path {
				case "GET /api/status":
					fmt.Fprint(w, tc.status)
				case "GET /api/user/login/encryption-key":
					w.WriteHeader(tc.keyStatus)
					if tc.name == "modern key" {
						fmt.Fprint(w, `{"success":true,"data":{"enabled":false}}`)
					}
				default:
					t.Error("unexpected request", r.URL.Path)
				}
			})
			server := httptest.NewUnstartedServer(handler)
			if tc.name == "http" {
				server.Start()
			} else {
				server.StartTLS()
			}
			t.Cleanup(server.Close)
			a, err := newUpstreamAdapter("newapi", server.URL, "", UpstreamCredential{})
			require.NoError(t, err)
			a.client.Transport = server.Client().Transport
			_, _, err = a.legacyNewAPILogin(context.Background(), "demo", "fixture")
			require.EqualError(t, err, tc.wantErr)
		})
	}
}

func TestLegacyNewAPIRejectsMixedCredentials(t *testing.T) {
	t.Setenv("CRYPTO_SECRET", "fixture")
	id, zero := 42, 0
	for _, in := range []UpstreamAuthRequest{
		{Platform: "newapi", PAT: "fixture", LegacyUserID: &zero},
		{Platform: "newapi", LegacyUserID: &id},
		{Platform: "newapi", LegacyLogin: true, PAT: "fixture", Username: "u", Password: "p"},
		{Platform: "newapi", LegacyLogin: true, Username: "u", Password: "p", LegacyUserID: &id},
		{Platform: "sub2api", LegacyLogin: true, Username: "u", Password: "p"},
		{Platform: "sub2api", RefreshToken: "fixture", LegacyUserID: &id},
	} {
		in.Name, in.BaseURL = "test", "https://example.invalid"
		_, err := StartUpstreamAuth(context.Background(), 1, in)
		require.EqualError(t, err, "invalid_credentials")
	}
}
