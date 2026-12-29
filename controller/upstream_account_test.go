package controller

import (
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/service"
	"github.com/QuantumNous/new-api/setting/system_setting"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

func TestFrontendContractUpstreams(t *testing.T) {
	setupTaskPluginBindChannelTest(t)
	require.NoError(t, model.DB.AutoMigrate(&model.UpstreamAccount{}, &model.UpstreamAccountIdentity{}, &model.UpstreamChannelBinding{}))
	a := model.UpstreamAccount{ID: 4, Name: "演示账号", Platform: "newapi", BaseURL: "https://example.invalid", ProxyURL: "http://user:password@proxy.invalid", Status: "active", CredentialCiphertext: "private-fixture-ciphertext", GroupsJSON: `[{"name":"standard","ratio":"1.25"}]`, SiteMetaJSON: `{"username":"demo","balance":"300","upstream_group":"standard"}`, NextSyncAt: 1800000120, LastSyncAt: 1800000000}
	require.NoError(t, model.CreateUpstreamAccount(&a))
	require.NoError(t, model.DB.Create(&model.UpstreamAccountIdentity{
		AccountID: a.ID, AccountCredentialUID: a.CredentialUID, AnimalKey: "snow_leopard",
		DisplayName: "雪豹专线", DisplayNameEn: "Snow Leopard Prime", UpdatedAt: 1800000100,
	}).Error)
	b := model.UpstreamChannelBinding{ID: 1, AccountID: a.ID, ChannelID: 9, RemoteKeyID: 14, ChannelCreatedTime: 1799999900, ChannelFP: "private-fingerprint", RemoteStatus: "active", RatioSyncFactor: "1.25"}
	require.NoError(t, model.DB.Create(&b).Error)
	engine := contractEngine(1, common.RoleRootUser)
	engine.GET("/api/admin/upstreams", ListManagedUpstreams)
	engine.GET("/api/admin/upstreams/:id", GetManagedUpstream)
	engine.GET("/api/admin/upstreams/:id/bindings", ListManagedBindings)
	engine.GET("/api/admin/upstreams/:id/identity", GetUpstreamAccountIdentity)
	fixture := gin.H{}
	for _, tc := range []struct{ name, path string }{{"list", ""}, {"detail", "/4"}, {"identity", "/4/identity"}, {"bindings", "/4/bindings"}} {
		w := contractRequest(t, engine, "GET", "/api/admin/upstreams"+tc.path, nil)
		require.Equal(t, 200, w.Code)
		body := decodeContractBody(t, w)
		require.Equal(t, true, body["success"])
		for _, s := range []string{"ciphertext", "fingerprint", "proxy.invalid", "credential_uid"} {
			require.NotContains(t, w.Body.String(), s)
		}
		fixture[tc.name] = body
	}
	identity := fixture["identity"].(map[string]any)["data"].(map[string]any)
	require.Equal(t, "upstream", identity["source"])
	require.Equal(t, "snow_leopard", identity["animal_key"])
	require.Equal(t, "雪豹专线", identity["custom_display_name"])
	require.Equal(t, "Snow Leopard Prime", identity["custom_display_name_en"])
	require.Equal(t, identity, fixture["detail"].(map[string]any)["data"].(map[string]any)["identity"])
	require.Equal(t, identity, fixture["list"].(map[string]any)["data"].([]any)[0].(map[string]any)["identity"])
	_, err := model.UpsertUpstreamAccountIdentity(t.Context(), a.ID, "orca", "", "")
	require.NoError(t, err)
	w := contractRequest(t, engine, "GET", "/api/admin/upstreams/4/identity", nil)
	require.Equal(t, http.StatusOK, w.Code)
	updated := decodeContractBody(t, w)["data"].(map[string]any)
	require.Equal(t, "Orca", updated["display_name_en"])
	require.Equal(t, "", updated["custom_display_name"])
	require.Equal(t, "", updated["custom_display_name_en"])
	require.NoError(t, model.DeleteUpstreamAccount(a.ID))
	for _, path := range []string{"/4", "/4/identity"} {
		w = contractRequest(t, engine, "GET", "/api/admin/upstreams"+path, nil)
		require.Equal(t, http.StatusNotFound, w.Code)
	}
	w = contractRequest(t, engine, "GET", "/api/admin/upstreams", nil)
	require.Equal(t, []any{}, decodeContractBody(t, w)["data"])
	addUpstreamEditorFixtures(t, fixture)
	frontendFixture(t, "upstreams.get.json", fixture)
}

func allowUpstreamTestServer(t *testing.T) {
	t.Helper()
	fetch := system_setting.GetFetchSetting()
	prev := *fetch
	fetch.AllowPrivateIp = true
	fetch.AllowedPorts = []string{"1-65535"}
	t.Cleanup(func() { *fetch = prev })
	t.Setenv("CRYPTO_SECRET", "upstream-contract-test")
}

// Exercise the editor contract against both remote protocols. List and update
// use the real account credential flow, so redaction and platform units are
// visible in the same envelopes consumed by the client.
func addUpstreamEditorFixtures(t *testing.T, fixture gin.H) {
	t.Helper()
	allowUpstreamTestServer(t)
	const newKey = `{"id":1,"name":"limited","key":"synthetic-private-key-for-tests","status":1,"expired_time":-1,"remain_quota":9000,"used_quota":1000,"unlimited_quota":false,"group":"standard","allow_ips":"","model_limits":"","model_limits_enabled":false,"cross_group_retry":false}`
	const subKey = `{"id":1,"name":"metered","key":"synthetic-private-key-for-tests","status":"active","group_id":7,"quota":30.5,"quota_used":4.75,"expires_at":"2099-01-01T00:00:00Z"}`
	const prefix = "/api/admin/upstreams"
	var newUpdate, subUpdate map[string]any
	mux := http.NewServeMux()
	const tinyLogo = "data:image/png;base64,iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mP8/5+hHgAHggJ/PchI7wAAAABJRU5ErkJggg=="
	newAPI := map[string]string{
		"GET /api/status":           `{"version":"1.0.0-rc.51","password_login_enabled":true,"turnstile_check":true,"system_name":"test-newapi","logo":"` + tinyLogo + `","password_login_encryption_enabled":true,"quota_display_type":"CNY","quota_per_unit":1000,"usd_exchange_rate":7,"secret":"synthetic-private-key-for-tests"}`,
		"GET /api/user/self":        `{"username":"editor","quota":9000,"group":"standard"}`,
		"GET /api/user/self/groups": `{"standard":{"ratio":1}}`,
		"GET /api/token/":           `{"page":1,"page_size":100,"total":1,"items":[` + newKey + `]}`,
		"GET /api/token/1":          newKey,
	}
	for route, data := range newAPI {
		mux.HandleFunc(route, func(w http.ResponseWriter, r *http.Request) { fmt.Fprintf(w, `{"success":true,"data":%s}`, data) })
	}
	sub2API := map[string]string{
		"GET /api/v1/settings/public": `{"site_name":"test","site_logo":"` + tinyLogo + `","version":"0.2.25","turnstile_enabled":false,"totp_enabled":true,"backend_mode_enabled":false}`,
		"POST /api/v1/auth/refresh":   `{"access_token":"test-access","refresh_token":"test-refresh","expires_in":86400}`,
		"GET /api/v1/keys":            `{"page":1,"page_size":200,"pages":1,"total":1,"items":[` + subKey + `]}`,
	}
	for route, data := range sub2API {
		mux.HandleFunc(route, func(w http.ResponseWriter, r *http.Request) { fmt.Fprintf(w, `{"code":0,"data":%s}`, data) })
	}
	mux.HandleFunc("PUT /api/token/", func(w http.ResponseWriter, r *http.Request) {
		if err := common.DecodeJsonBody(r.Body, &newUpdate); err != nil {
			t.Error(err)
		}
		fmt.Fprint(w, `{"success":true}`)
	})
	mux.HandleFunc("PUT /api/v1/keys/1", func(w http.ResponseWriter, r *http.Request) {
		if err := common.DecodeJsonBody(r.Body, &subUpdate); err != nil {
			t.Error(err)
		}
		fmt.Fprint(w, `{"code":0}`)
	})
	server := httptest.NewServer(mux)
	t.Cleanup(server.Close)
	engine := contractEngine(1, common.RoleRootUser)
	engine.GET(prefix+"/:id", GetManagedUpstream)
	engine.POST(prefix+"/probe", ProbeUpstream)
	engine.POST(prefix+"/auth", StartUpstreamAuth)
	engine.GET(prefix+"/:id/keys", ListManagedKeys)
	engine.PATCH(prefix+"/:id/keys/:key_id", EditManagedKey)
	engine.POST(prefix+"/:id/sync", SyncManagedUpstream)
	call := func(method, path string, body any) map[string]any {
		var raw []byte
		if body != nil {
			var err error
			raw, err = common.Marshal(body)
			require.NoError(t, err)
		}
		w := contractRequest(t, engine, method, prefix+path, raw)
		require.Equal(t, 200, w.Code, w.Body.String())
		require.NotContains(t, w.Body.String(), "synthetic-private-key-for-tests")
		require.NotContains(t, strings.ToLower(w.Body.String()), "sha256")
		return decodeContractBody(t, w)
	}
	for _, platform := range []string{"newapi", "sub2api"} {
		auth := gin.H{"platform": platform, "base_url": server.URL}
		probe := call("POST", "/probe", auth)
		fixture[platform+"_probe"] = probe
		caps := probe["data"].(map[string]any)
		require.Equal(t, platform == "sub2api", caps["password_login_available"])
		auth["name"] = "editor"
		if platform == "newapi" {
			auth["pat"] = "test-pat"
		} else {
			auth["refresh_token"] = "test-refresh"
		}
		data := call("POST", "/auth", auth)["data"].(map[string]any)
		path := "/" + strconv.Itoa(int(data["account_id"].(float64)))
		if platform == "newapi" {
			call("POST", path+"/sync", nil)
			meta := call("GET", path, nil)["data"].(map[string]any)["site_meta"].(map[string]any)
			require.Equal(t, float64(1000), meta["quota_per_unit"])
			require.Equal(t, "9000", meta["balance"])
			fixture["newapi_site_meta"] = meta
		}
		keys := call("GET", path+"/keys", nil)
		fixture[platform+"_keys"] = keys
		key := keys["data"].([]any)[0].(map[string]any)
		input := gin.H{"name": "renamed"}
		if platform == "newapi" {
			for _, name := range []string{"expired_time", "remain_quota", "unlimited_quota"} {
				input[name] = key[name]
			}
			call("PATCH", path+"/keys/1", input)
			require.Equal(t, float64(9000), newUpdate["remain_quota"])
			require.Equal(t, false, newUpdate["unlimited_quota"])
			require.Equal(t, float64(-1), newUpdate["expired_time"])
		} else {
			input["quota"], input["expires_at"] = key["quota"], key["expires_at"]
			call("PATCH", path+"/keys/1", input)
			require.Equal(t, 30.5, subUpdate["quota"])
			require.Equal(t, "2099-01-01T00:00:00Z", subUpdate["expires_at"])
			require.Equal(t, 4.75, key["quota_used"])
		}
	}
}

func TestUpstreamControllerAuditRedactionAndDualPermissions(t *testing.T) {
	setupTaskPluginBindChannelTest(t)
	engine := contractEngine(4, common.RoleAdminUser)
	ran := false
	engine.PATCH("/binding", RequireUpstreamChannelWrite, func(c *gin.Context) { ran = true })
	res := contractRequest(t, engine, "PATCH", "/binding", []byte(`{"password":"private-test-value"}`))
	require.Equal(t, 403, res.Code)
	require.False(t, ran)
	require.NotContains(t, res.Body.String(), "private-test-value")
	w := httptest.NewRecorder()
	ctx, _ := gin.CreateTestContext(w)
	writeUpstreamResult(ctx, nil, errors.New("private-test-value"))
	require.Equal(t, 500, w.Code)
	require.NotContains(t, w.Body.String(), "private-test-value")
}

func TestLegacyNewAPIAuthErrors(t *testing.T) {
	allowUpstreamTestServer(t)
	engine := contractEngine(1, common.RoleRootUser)
	engine.POST("/auth", StartUpstreamAuth)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.Method + " " + r.URL.Path {
		case "GET /api/status":
			fmt.Fprint(w, `{"success":true,"data":{"version":"v0.0.0","turnstile_check":false,"password_login_enabled":true}}`)
		case "GET /api/user/login/encryption-key":
			http.NotFound(w, r)
		case "GET /api/user/self":
			fmt.Fprint(w, `{"success":true,"data":{"id":43}}`)
		default:
			t.Error("unexpected endpoint", r.URL.Path)
		}
	}))
	t.Cleanup(server.Close)
	for code, input := range map[string]gin.H{
		"newapi_password_key_missing": {"username": "demo", "password": "fixture"},
		"legacy_login_unavailable":    {"legacy_login": true, "username": "demo", "password": "fixture"},
		"legacy_user_mismatch":        {"legacy_user_id": 42, "pat": "fixture"},
	} {
		input["base_url"], input["platform"], input["name"] = server.URL, "newapi", "test"
		b, err := common.Marshal(input)
		require.NoError(t, err)
		res := contractRequest(t, engine, "POST", "/auth", b)
		require.Equal(t, 400, res.Code)
		require.Contains(t, res.Body.String(), code)
		require.NotContains(t, res.Body.String(), "fixture")
	}
}

func TestFetchManagedUpstreamModelsController(t *testing.T) {
	setupTaskPluginBindChannelTest(t)
	allowUpstreamTestServer(t)
	require.NoError(t, model.DB.AutoMigrate(&model.UpstreamAccount{}, &model.UpstreamAccountIdentity{}, &model.UpstreamChannelBinding{}))
	engine := contractEngine(1, common.RoleRootUser)
	engine.POST("/api/admin/upstreams/:id/models", FetchManagedUpstreamModels)
	engine.POST("/api/admin/upstreams/:id/keys/:key_id/models", FetchManagedUpstreamModels)

	// Unknown JSON field rejected with 400
	w := contractRequest(t, engine, "POST", "/api/admin/upstreams/1/models", []byte(`{"unknown":true}`))
	require.Equal(t, http.StatusBadRequest, w.Code)

	// Negative group_id rejected with 400
	w = contractRequest(t, engine, "POST", "/api/admin/upstreams/1/models", []byte(`{"group_id":-1}`))
	require.Equal(t, http.StatusBadRequest, w.Code)

	// Invalid key_id rejected with 400
	w = contractRequest(t, engine, "POST", "/api/admin/upstreams/1/keys/0/models", nil)
	require.Equal(t, http.StatusBadRequest, w.Code)

	// Non-existent account returns 404 even with empty body
	w = contractRequest(t, engine, "POST", "/api/admin/upstreams/999/models", nil)
	require.Equal(t, http.StatusNotFound, w.Code)

	// upstream_models_key_required and invalid_channel_model_too_long map to 400
	for _, code := range []string{"upstream_models_key_required", "invalid_channel_model_too_long"} {
		wRec := httptest.NewRecorder()
		ctx, _ := gin.CreateTestContext(wRec)
		writeUpstreamResult(ctx, nil, errors.New(code))
		require.Equal(t, http.StatusBadRequest, wRec.Code)
		require.Contains(t, wRec.Body.String(), code)
	}

	// upstream_key_inactive maps to 409
	wInactive := httptest.NewRecorder()
	ctxInactive, _ := gin.CreateTestContext(wInactive)
	writeUpstreamResult(ctxInactive, nil, errors.New("upstream_key_inactive"))
	require.Equal(t, http.StatusConflict, wInactive.Code)
	require.Contains(t, wInactive.Body.String(), "upstream_key_inactive")

	// UpstreamRemoteError(upstream_http_503) maps to 502 upstream_remote_error
	wRemote := httptest.NewRecorder()
	ctxRemote, _ := gin.CreateTestContext(wRemote)
	writeUpstreamResult(ctxRemote, nil, &service.UpstreamRemoteError{Code: "upstream_http_503"})
	require.Equal(t, http.StatusBadGateway, wRemote.Code)
	require.Contains(t, wRemote.Body.String(), "upstream_remote_error")
}

func TestCreateManagedChannelControllerOptionsAndValidation(t *testing.T) {
	setupTaskPluginBindChannelTest(t)
	allowUpstreamTestServer(t)
	require.NoError(t, model.DB.AutoMigrate(&model.UpstreamAccount{}, &model.UpstreamAccountIdentity{}, &model.UpstreamChannelBinding{}))

	// Non-root admin without task_plugin:bind cannot submit task_extend_plugin_keys
	adminEngine := contractEngine(4, common.RoleAdminUser)
	adminEngine.POST("/api/admin/upstreams/:id/keys/:key_id/channel", CreateManagedChannel)
	w := contractRequest(t, adminEngine, "POST", "/api/admin/upstreams/1/keys/7/channel", []byte(`{"name":"x","models":"gpt-5","task_extend_plugin_keys":["kling"]}`))
	require.Equal(t, http.StatusForbidden, w.Code)
	require.Contains(t, w.Body.String(), "task_plugin_bind_required")

	// Payload > 64 KiB (e.g., 5000 models) is accepted by the 1 MiB body limit instead of failing JSON decode with 400.
	rootEngine := contractEngine(1, common.RoleRootUser)
	rootEngine.POST("/api/admin/upstreams/:id/keys/:key_id/channel", CreateManagedChannel)
	models := make([]string, 5000)
	for i := range models {
		models[i] = fmt.Sprintf("model-name-%04d", i)
	}
	bigBody, err := common.Marshal(gin.H{"name": "big", "models": strings.Join(models, ",")})
	require.NoError(t, err)
	require.Greater(t, len(bigBody), 65536)
	wBig := contractRequest(t, rootEngine, "POST", "/api/admin/upstreams/999/keys/7/channel", bigBody)
	// Account 999 does not exist, proving the 80 KiB body passed decoding and reached the service layer (404, not 400).
	require.Equal(t, http.StatusNotFound, wBig.Code)
}
