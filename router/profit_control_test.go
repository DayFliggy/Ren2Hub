package router

import (
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/service"
	"github.com/QuantumNous/new-api/service/authz"
	"github.com/QuantumNous/new-api/setting/operation_setting"
	"github.com/gin-gonic/gin"
	"github.com/glebarez/sqlite"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
	gormlogger "gorm.io/gorm/logger"
)

func TestProfitControlRoutesAuthAndPermissions(t *testing.T) {
	oldDB, oldLog, oldRedis, oldSecret := model.DB, model.LOG_DB, common.RedisEnabled, common.SessionSecret
	oldType := common.MainDatabaseType()
	oldUSD := operation_setting.USDExchangeRate

	db, err := gorm.Open(sqlite.Open(filepath.Join(t.TempDir(), "profit-router.db")), &gorm.Config{Logger: gormlogger.Default.LogMode(gormlogger.Silent)})
	require.NoError(t, err)
	sqlDB, err := db.DB()
	require.NoError(t, err)
	sqlDB.SetMaxOpenConns(1)
	require.NoError(t, db.AutoMigrate(
		&model.User{},
		&model.UserSession{},
		&model.UserAccessToken{},
		&model.AuditLog{},
		&model.Option{},
		&model.CasbinRule{},
		&model.AuthzRole{},
		&model.Channel{},
		&model.Ability{},
		&model.ChannelUpstreamRatio{},
		&model.UpstreamAccount{},
		&model.UpstreamChannelBinding{},
		&model.TopUpBonusConfigVersion{}, &model.TopUpBonusUsageHourly{}, &model.TopUpBonusUsageEvent{}, &model.WalletUsageRecovery{}, &model.SyncUsageReceipt{}, &model.TopUpBonusProgress{},
		&model.ProfitControlConfigVersion{},
		&model.ChannelProfitConfig{},
	))
	model.DB, model.LOG_DB = db, db
	common.RedisEnabled = false
	common.SessionSecret = "profit-control-router-secret"
	common.SetMainDatabaseType(common.DatabaseTypeSQLite)
	operation_setting.USDExchangeRate = 7.2
	model.ResetProfitControlSettingsCache()
	model.ResetTopUpBonusSettingsCache()
	service.InvalidateProfitControlCache()
	require.NoError(t, authz.Init(db))

	t.Cleanup(func() {
		service.InvalidateProfitControlCache()
		model.ResetProfitControlSettingsCache()
		model.ResetTopUpBonusSettingsCache()
		operation_setting.USDExchangeRate = oldUSD
		model.DB, model.LOG_DB = oldDB, oldLog
		common.RedisEnabled = oldRedis
		common.SessionSecret = oldSecret
		common.SetMainDatabaseType(oldType)
		_ = sqlDB.Close()
	})

	commonUser := model.User{Username: "user1", AffCode: "u1", Role: common.RoleCommonUser, Status: common.UserStatusEnabled, AuthVersion: 1}
	rootUser := model.User{Username: "root1", AffCode: "r1", Role: common.RoleRootUser, Status: common.UserStatusEnabled, AuthVersion: 1}
	require.NoError(t, db.Create(&commonUser).Error)
	require.NoError(t, db.Create(&rootUser).Error)
	require.NoError(t, db.Create(&model.Channel{Id: 5, Name: "ch-5", Type: constant.ChannelTypeOpenAI, Status: common.ChannelStatusEnabled, Key: "sk-5", Models: "gpt-5", ChannelRatio: "1", CreatedTime: 1000}).Error)

	userSess, err := service.CreateLoginSession(commonUser.Id, "password", "127.0.0.1", "test")
	require.NoError(t, err)
	rootSess, err := service.CreateLoginSession(rootUser.Id, "password", "127.0.0.1", "test")
	require.NoError(t, err)

	readPATRaw := "nap_profit-read-only-pat"
	readPAT := model.UserAccessToken{UserId: rootUser.Id, Name: "channel read", TokenHash: model.AccessTokenFingerprint(readPATRaw), ExpiresAt: time.Now().Add(time.Hour).Unix(), CreatedAt: time.Now().Unix()}
	require.NoError(t, readPAT.SetScopes([]string{"channel:read"}))
	require.NoError(t, db.Create(&readPAT).Error)

	writePATRaw := "nap_profit-write-pat"
	writePAT := model.UserAccessToken{UserId: rootUser.Id, Name: "channel write", TokenHash: model.AccessTokenFingerprint(writePATRaw), ExpiresAt: time.Now().Add(time.Hour).Unix(), CreatedAt: time.Now().Unix()}
	require.NoError(t, writePAT.SetScopes([]string{"channel:read", "channel:write"}))
	require.NoError(t, db.Create(&writePAT).Error)

	optionPATRaw := "nap_" + common.GetRandomString(32)
	optionPAT := model.UserAccessToken{UserId: rootUser.Id, Name: "option read/write", TokenHash: model.AccessTokenFingerprint(optionPATRaw), ExpiresAt: time.Now().Add(time.Hour).Unix(), CreatedAt: time.Now().Unix()}
	require.NoError(t, optionPAT.SetScopes([]string{"option:read", "option:write"}))
	require.NoError(t, db.Create(&optionPAT).Error)

	gin.SetMode(gin.TestMode)
	engine := gin.New()
	SetApiRouter(engine)

	putBody := `{"expected_version":0,"recharge_price_cny":"0.8","fallback_upstream_ratio":"","model_price_ratios":"{}","exempt":false,"target_margin_percent":"","buffer_percent":"","enforce_mode":"","all_fail_policy":""}`
	cases := []struct {
		name, method, path, token, body string
		status                          int
	}{
		{"anonymous user cannot preview bonuses", http.MethodGet, "/api/user/topup-bonus", "", "", http.StatusUnauthorized},
		{"user session can read own bonuses", http.MethodGet, "/api/user/topup-bonus", userSess.AccessToken, "", http.StatusOK},
		{"user cannot read reconciliation", http.MethodGet, "/api/option/topup_bonus/reconciliation", userSess.AccessToken, "", http.StatusForbidden},
		{"user cannot resolve reconciliation", http.MethodPost, "/api/option/topup_bonus/reconciliation/a/resolve", userSess.AccessToken, "{}", http.StatusForbidden},
		{"root option PAT can read bonus health", http.MethodGet, "/api/option/topup_bonus/status", optionPATRaw, "", http.StatusOK},
		{"root option PAT cannot read reconciliation", http.MethodGet, "/api/option/topup_bonus/reconciliation", optionPATRaw, "", http.StatusForbidden},
		{"root option PAT cannot resolve reconciliation", http.MethodPost, "/api/option/topup_bonus/reconciliation/a/resolve", optionPATRaw, "{}", http.StatusForbidden},
		{"root can read reconciliation", http.MethodGet, "/api/option/topup_bonus/reconciliation", rootSess.AccessToken, "", http.StatusOK},
		{"user cannot read bonus health", http.MethodGet, "/api/option/topup_bonus/status", userSess.AccessToken, "", http.StatusForbidden},
		{"root session can read bonus health", http.MethodGet, "/api/option/topup_bonus/status", rootSess.AccessToken, "", http.StatusOK},
		{"anon option denied", http.MethodGet, "/api/option/profit-control", "", "", http.StatusUnauthorized},
		{"anon matrix denied", http.MethodGet, "/api/admin/profit/matrix", "", "", http.StatusUnauthorized},
		{"common user option denied", http.MethodGet, "/api/option/profit-control", userSess.AccessToken, "", http.StatusForbidden},
		{"common user matrix denied", http.MethodGet, "/api/admin/profit/matrix", userSess.AccessToken, "", http.StatusForbidden},
		{"common user channel profit denied", http.MethodGet, "/api/admin/channels/5/profit", userSess.AccessToken, "", http.StatusForbidden},
		{"PAT rejected on session-only option route", http.MethodGet, "/api/option/profit-control", writePATRaw, "", http.StatusForbidden},
		{"channel:read PAT allowed on matrix", http.MethodGet, "/api/admin/profit/matrix", readPATRaw, "", http.StatusOK},
		{"channel:read PAT allowed on evaluate", http.MethodPost, "/api/admin/profit/evaluate", readPATRaw, `{}`, http.StatusOK},
		{"channel:read PAT allowed on summaries", http.MethodGet, "/api/admin/profit/channels?ids=5", readPATRaw, "", http.StatusOK},
		{"channel:read PAT allowed on detail", http.MethodGet, "/api/admin/channels/5/profit", readPATRaw, "", http.StatusOK},
		{"channel:read PAT denied on channel profit write", http.MethodPut, "/api/admin/channels/5/profit", readPATRaw, putBody, http.StatusForbidden},
		{"channel:write PAT allowed on channel profit write", http.MethodPut, "/api/admin/channels/5/profit", writePATRaw, putBody, http.StatusOK},
		{"root session allowed on option read", http.MethodGet, "/api/option/profit-control", rootSess.AccessToken, "", http.StatusOK},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			req := httptest.NewRequest(tc.method, tc.path, strings.NewReader(tc.body))
			req.Header.Set("Content-Type", "application/json")
			if tc.token != "" {
				req.Header.Set("Authorization", "Bearer "+tc.token)
			}
			rec := httptest.NewRecorder()
			engine.ServeHTTP(rec, req)
			assert.Equal(t, tc.status, rec.Code, rec.Body.String())
			if tc.status == http.StatusOK && strings.HasSuffix(tc.path, "/reconciliation") {
				assert.Contains(t, rec.Body.String(), `"items":[]`)
			} else if tc.status == http.StatusOK && strings.Contains(tc.path, "topup") {
				assert.Contains(t, rec.Body.String(), `"window_status":"ok"`)
				assert.Equal(t, strings.HasSuffix(tc.path, "/status"), strings.Contains(rec.Body.String(), "pending_events"))
			}
		})
	}
}

func TestProfitControlUnavailableReturns503FromRelay(t *testing.T) {
	var calls atomic.Int32
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		calls.Add(1)
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"inputTokens":17,"totalTokens":17,"totalBillableCharacters":5,"promptTokensDetails":[]}`))
	}))
	defer upstream.Close()
	engine, user, token, channel := nativeCountFixture(t, constant.ChannelTypeGemini, upstream.URL)
	service.ResetProfitControlCacheForTest()
	model.ResetProfitControlSettingsCache()
	t.Cleanup(service.ResetProfitControlCacheForTest)
	t.Cleanup(model.ResetProfitControlSettingsCache)
	require.NoError(t, model.DB.Migrator().DropTable(&model.ProfitControlConfigVersion{}))
	server := httptest.NewServer(engine)
	defer server.Close()
	send := func(path, body string, status int) []byte {
		t.Helper()
		req, err := http.NewRequest(http.MethodPost, server.URL+path, strings.NewReader(body))
		require.NoError(t, err)
		req.Header.Set("Authorization", "Bearer "+token.Key)
		req.Header.Set("Content-Type", "application/json")
		res, err := server.Client().Do(req)
		require.NoError(t, err)
		defer res.Body.Close()
		data, err := io.ReadAll(res.Body)
		require.NoError(t, err)
		require.Equal(t, status, res.StatusCode)
		return data
	}
	const countPath = "/v1beta/models/gemini-2.0-flash:countTokens"
	const body = `{"contents":[{"parts":[{"text":"hello"}]}]}`
	for range 2 {
		raw := send("/v1/chat/completions", `{"model":"gemini-2.0-flash","messages":[{"role":"user","content":"hello"}]}`, http.StatusServiceUnavailable)
		var failure struct{ Error struct{ Code string } }
		require.NoError(t, common.Unmarshal(raw, &failure))
		require.Equal(t, "channel_temporarily_unavailable", failure.Error.Code)
		require.NotContains(t, strings.ToLower(string(raw)), "profit")
		require.NotContains(t, strings.ToLower(string(raw)), "sql")
	}
	send(countPath, body, http.StatusServiceUnavailable)
	require.Zero(t, calls.Load())
	require.Zero(t, service.ChannelInFlight(channel.Id))
	var after model.User
	require.NoError(t, model.DB.First(&after, user.Id).Error)
	require.Equal(t, user.Quota, after.Quota)
	require.Zero(t, after.RequestCount)
	var afterToken model.Token
	require.NoError(t, model.DB.First(&afterToken, token.Id).Error)
	require.Equal(t, token.RemainQuota, afterToken.RemainQuota)

	require.NoError(t, model.DB.AutoMigrate(&model.ProfitControlConfigVersion{}))
	service.InvalidateProfitControlCache()
	require.Contains(t, string(send(countPath, body, http.StatusOK)), "totalTokens")
	require.EqualValues(t, 1, calls.Load())
}
