package router

import (
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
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
		&model.TopUpBonusConfigVersion{},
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

	gin.SetMode(gin.TestMode)
	engine := gin.New()
	SetApiRouter(engine)

	putBody := `{"expected_version":0,"recharge_price_cny":"0.8","fallback_upstream_ratio":"","model_price_ratios":"{}","exempt":false,"target_margin_percent":"","buffer_percent":"","enforce_mode":"","all_fail_policy":""}`
	cases := []struct {
		name, method, path, token, body string
		status                          int
	}{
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
		})
	}
}
