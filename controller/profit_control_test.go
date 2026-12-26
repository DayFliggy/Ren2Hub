package controller

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/service"
	"github.com/QuantumNous/new-api/setting/operation_setting"
	"github.com/QuantumNous/new-api/setting/system_setting"
	"github.com/gin-gonic/gin"
	"github.com/glebarez/sqlite"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
	gormlogger "gorm.io/gorm/logger"
)

func setupProfitControlControllerDB(t *testing.T) {
	t.Helper()
	prevDB, prevLog, prevType, prevRedis := model.DB, model.LOG_DB, common.MainDatabaseType(), common.RedisEnabled
	prevUSD, prevPrice := operation_setting.USDExchangeRate, operation_setting.Price

	db, err := gorm.Open(sqlite.Open(filepath.Join(t.TempDir(), "profit-ctrl.db")), &gorm.Config{Logger: gormlogger.Default.LogMode(gormlogger.Silent)})
	require.NoError(t, err)
	sqlDB, err := db.DB()
	require.NoError(t, err)
	sqlDB.SetMaxOpenConns(1)
	require.NoError(t, db.AutoMigrate(
		&model.User{},
		&model.AuditLog{},
		&model.Channel{},
		&model.Ability{},
		&model.ChannelUpstreamRatio{},
		&model.UpstreamAccount{},
		&model.UpstreamChannelBinding{},
		&model.TopUpBonusConfigVersion{},
		&model.ProfitControlConfigVersion{},
		&model.ChannelProfitConfig{},
	))
	require.NoError(t, db.Create(&model.User{Id: 1, Username: "root", AffCode: "root", Role: common.RoleRootUser, Status: common.UserStatusEnabled}).Error)
	model.DB, model.LOG_DB = db, db
	common.RedisEnabled = false
	common.SetMainDatabaseType(common.DatabaseTypeSQLite)
	operation_setting.Price = 1.0
	operation_setting.USDExchangeRate = 7.3
	model.ResetTopUpBonusSettingsCache()
	model.ResetProfitControlSettingsCache()
	service.ResetProfitControlCacheForTest()

	t.Cleanup(func() {
		service.ResetProfitControlCacheForTest()
		model.ResetProfitControlSettingsCache()
		model.ResetTopUpBonusSettingsCache()
		operation_setting.USDExchangeRate = prevUSD
		operation_setting.Price = prevPrice
		common.RedisEnabled = prevRedis
		model.DB, model.LOG_DB = prevDB, prevLog
		common.SetMainDatabaseType(prevType)
		_ = sqlDB.Close()
	})
}

func runProfitHandlerWithRole(handler gin.HandlerFunc, method, target, body string, params gin.Params, role int) *httptest.ResponseRecorder {
	gin.SetMode(gin.TestMode)
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request = httptest.NewRequest(method, target, bytes.NewBufferString(body))
	c.Request.Header.Set("Content-Type", "application/json")
	c.Params = params
	c.Set("id", 1)
	c.Set("username", "root")
	c.Set("role", role)
	handler(c)
	return w
}

func runProfitHandler(handler gin.HandlerFunc, method, target, body string, params gin.Params) *httptest.ResponseRecorder {
	return runProfitHandlerWithRole(handler, method, target, body, params, common.RoleRootUser)
}

func TestFrontendContractChannelProfitDetail(t *testing.T) {
	setupProfitControlControllerDB(t)
	ch := &model.Channel{Id: 11, Name: "sample", Status: common.ChannelStatusEnabled, Models: "demo", ChannelRatio: "1", CreatedTime: 1000}
	require.NoError(t, model.DB.Create(ch).Error)
	cfg := &model.ChannelProfitConfig{ChannelId: 11, ChannelCreatedTime: 1000, Version: 1, ModelPriceRatios: `{"demo":"1","demo":"2"}`, UpdatedAt: 1793300000, UpdatedBy: 1}
	require.NoError(t, model.DB.Create(cfg).Error)
	w := runProfitHandler(GetChannelProfitDetail, "GET", "/api/admin/channels/11/profit", "", gin.Params{{Key: "id", Value: "11"}})
	require.Equal(t, 200, w.Code)
	frontendFixture(t, "channel-profit-invalid.get.json", decodeContractBody(t, w))
}

func TestProfitControlHTTPAndMarginFloorGate(t *testing.T) {
	setupProfitControlControllerDB(t)

	baseURL := "https://up.example.com"
	ch := &model.Channel{Id: 11, Name: "ch-11", Type: constant.ChannelTypeOpenAI, Status: common.ChannelStatusEnabled, Key: "sk-11", BaseURL: &baseURL, Models: "gpt-5", ChannelRatio: "1", CreatedTime: 1000}
	require.NoError(t, model.DB.Create(ch).Error)
	require.NoError(t, model.SaveChannelUpstreamRatio(&model.ChannelUpstreamRatio{
		ChannelId:          ch.Id,
		ChannelCreatedTime: ch.CreatedTime,
		Source:             model.UpstreamRatioSourceNewAPI,
		Mode:               model.UpstreamRatioModeManual,
		Status:             model.UpstreamRatioStatusOK,
		Ratio:              "0.5",
		CredentialFP:       model.UpstreamRatioFingerprint(ch),
		FreshUntil:         time.Now().Add(time.Hour).Unix(),
	}, 0, nil))

	// GET config returns version 0 and native Price (epay_price) preferentially over USDExchangeRate.
	w := runProfitHandler(GetProfitControlConfig, http.MethodGet, "/api/option/profit-control", "", nil)
	require.Equal(t, http.StatusOK, w.Code)
	var getResp struct {
		Success bool `json:"success"`
		Data    struct {
			Version               int64  `json:"version"`
			SiteChargePriceCNY    string `json:"site_charge_price_cny"`
			SiteChargePriceSource string `json:"site_charge_price_source"`
		} `json:"data"`
	}
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &getResp))
	assert.True(t, getResp.Success)
	assert.EqualValues(t, 0, getResp.Data.Version)
	assert.Equal(t, "1", getResp.Data.SiteChargePriceCNY)
	assert.Equal(t, service.ProfitExchangeSourceEpayPrice, getResp.Data.SiteChargePriceSource)

	// Enable exclude mode with 30% margin + 0% buffer (cap = 0.7 >= cost 0.5 -> passes without block).
	enableBody := `{"expected_version":0,"config":{"schema_version":1,"enabled":true,"payment_fee_percent":"0","bonus_mode":"auto_cap","manual_bonus_percent":"0","affiliate_cost_percent":"0","default_recharge_price_cny":"1","target_margin_percent":"30","buffer_percent":"0","margin_compose":"additive","enforce_mode":"exclude","all_fail_policy":"allow_cheapest","unknown_cost_policy":"pass_warn","sub2api_peak_policy":"effective"}}`
	w = runProfitHandler(UpdateProfitControlConfig, http.MethodPatch, "/api/option/profit-control", enableBody, nil)
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())

	// Stale expected_version returns 409 profit_control_version_conflict.
	w = runProfitHandler(UpdateProfitControlConfig, http.MethodPatch, "/api/option/profit-control", enableBody, nil)
	require.Equal(t, http.StatusConflict, w.Code)
	assert.Contains(t, w.Body.String(), "profit_control_version_conflict")

	// Updating channel recharge price to 2.0 (cost 1.0 > cap 0.7) is blocked with 409 MARGIN_BELOW_FLOOR.
	costBody := `{"expected_version":0,"recharge_price_cny":"2","fallback_upstream_ratio":"","model_price_ratios":"{}","exempt":false,"target_margin_percent":"","buffer_percent":"","enforce_mode":"","all_fail_policy":""}`
	w = runProfitHandler(UpdateChannelProfitConfig, http.MethodPut, "/api/admin/channels/11/profit", costBody, gin.Params{{Key: "id", Value: "11"}})
	require.Equal(t, http.StatusConflict, w.Code, w.Body.String())
	assert.Contains(t, w.Body.String(), "MARGIN_BELOW_FLOOR")

	// Retrying with ?force=1 persists and returns margin_warnings.
	w = runProfitHandler(UpdateChannelProfitConfig, http.MethodPut, "/api/admin/channels/11/profit?force=1", costBody, gin.Params{{Key: "id", Value: "11"}})
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	assert.Contains(t, w.Body.String(), "margin_warnings")

	// Non-root admin calling EvaluateProfitDraft with global override gets 403 root_required,
	// and matrix hides root-level financial rates from non-root callers.
	w = runProfitHandlerWithRole(EvaluateProfitDraft, http.MethodPost, "/api/admin/profit/evaluate", `{"profit_config_override":{"schema_version":1,"enabled":true,"payment_fee_percent":"0","bonus_mode":"auto_cap","manual_bonus_percent":"0","affiliate_cost_percent":"0","default_recharge_price_cny":"1","target_margin_percent":"30","buffer_percent":"0","margin_compose":"additive","enforce_mode":"exclude","all_fail_policy":"allow_cheapest","unknown_cost_policy":"pass_warn","sub2api_peak_policy":"effective"}}`, nil, common.RoleAdminUser)
	require.Equal(t, http.StatusForbidden, w.Code)
	assert.Contains(t, w.Body.String(), "root_required")

	w = runProfitHandlerWithRole(GetProfitMatrix, http.MethodGet, "/api/admin/profit/matrix", "", nil, common.RoleAdminUser)
	require.Equal(t, http.StatusOK, w.Code)
	assert.Contains(t, w.Body.String(), `"net_revenue_factor":""`)
	assert.Contains(t, w.Body.String(), `"net_revenue_cny":""`)
	assert.Contains(t, w.Body.String(), `"cost_cap_cny":""`)
	assert.Contains(t, w.Body.String(), `"worst_margin_percent":""`)

	// Non-root admin calling EvaluateProfitDraft on a channel must have financial fields redacted from both Verdict and Warnings.
	w = runProfitHandlerWithRole(EvaluateProfitDraft, http.MethodPost, "/api/admin/profit/evaluate", `{"channel_ratio_override":{"channel_id":11,"channel_ratio":"0.5"}}`, nil, common.RoleAdminUser)
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	var evalRedacted struct {
		Data service.ProfitEvaluateResult `json:"data"`
	}
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &evalRedacted))
	require.NotEmpty(t, evalRedacted.Data.Warnings)
	assert.Empty(t, evalRedacted.Data.Warnings[0].CostCapCNY)
	assert.Empty(t, evalRedacted.Data.Warnings[0].WorstMarginPct)
	assert.Empty(t, evalRedacted.Data.Warnings[0].MinSafeFactor)
	if evalRedacted.Data.Verdict != nil {
		assert.Empty(t, evalRedacted.Data.Verdict.WorstMarginPercent)
		assert.Empty(t, evalRedacted.Data.Verdict.CostCapCNY)
		for _, mv := range evalRedacted.Data.Verdict.ModelVerdicts {
			assert.Empty(t, mv.MarginPct)
		}
	}

	// Non-root admin calling GetChannelProfitDetail gets redacted verdict and global price.
	w = runProfitHandlerWithRole(GetChannelProfitDetail, http.MethodGet, "/api/admin/channels/11/profit", "", gin.Params{{Key: "id", Value: "11"}}, common.RoleAdminUser)
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	var detRedacted struct {
		Data service.ProfitChannelDetailView `json:"data"`
	}
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &detRedacted))
	assert.Empty(t, detRedacted.Data.GlobalDefaultPriceCNY)
	assert.Empty(t, detRedacted.Data.NetRevenueFactor)
	assert.Empty(t, detRedacted.Data.Verdict.NetRevenueCNY)
	assert.Empty(t, detRedacted.Data.Verdict.CostCapCNY)
	assert.Empty(t, detRedacted.Data.Verdict.WorstMarginPercent)
	for _, mv := range detRedacted.Data.Verdict.ModelVerdicts {
		assert.Empty(t, mv.MarginPct)
	}

	// Non-root admin triggering 409 MARGIN_BELOW_FLOOR on channel profit write gets redacted warnings.
	w = runProfitHandlerWithRole(
		UpdateChannelProfitConfig,
		http.MethodPut,
		"/api/admin/channels/11/profit",
		`{"expected_version":1,"recharge_price_cny":"3","fallback_upstream_ratio":"","model_price_ratios":"{}","exempt":false,"target_margin_percent":"","buffer_percent":"","enforce_mode":"","all_fail_policy":""}`,
		gin.Params{{Key: "id", Value: "11"}},
		common.RoleAdminUser,
	)
	require.Equal(t, http.StatusConflict, w.Code, w.Body.String())
	var block409 struct {
		Code string                        `json:"code"`
		Data []service.ProfitMarginWarning `json:"data"`
	}
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &block409))
	assert.Equal(t, "MARGIN_BELOW_FLOOR", block409.Code)
	require.NotEmpty(t, block409.Data)
	assert.Empty(t, block409.Data[0].CostCapCNY)
	assert.Empty(t, block409.Data[0].WorstMarginPct)
	assert.Empty(t, block409.Data[0].MinSafeFactor)

	// Raw damage remains visible and cannot be destroyed by an ordinary save.
	params := gin.Params{{Key: "id", Value: "11"}}
	const path = "/api/admin/channels/11/profit"
	require.NoError(t, model.DB.Model(&model.ChannelProfitConfig{}).Where("channel_id=11").Update("model_price_ratios", "{broken").Error)
	w = runProfitHandler(GetChannelProfitDetail, "GET", path, "", params)
	require.Equal(t, 200, w.Code)
	require.Contains(t, w.Body.String(), `"model_price_ratios_valid":false`)
	require.Contains(t, w.Body.String(), "{broken")
	ordinary := strings.Replace(costBody, `"expected_version":0`, `"expected_version":1`, 1)
	w = runProfitHandler(UpdateChannelProfitConfig, "PUT", path+"?force=1", ordinary, params)
	require.Equal(t, 400, w.Code, w.Body.String())
	repair := `{"repair_model_price_ratios":true,` + ordinary[1:]
	w = runProfitHandler(UpdateChannelProfitConfig, "PUT", path, repair, params)
	require.Equal(t, 409, w.Code)
	require.Contains(t, w.Body.String(), "MARGIN_BELOW_FLOOR")
	w = runProfitHandler(UpdateChannelProfitConfig, "PUT", path+"?force=1", repair, params)
	require.Equal(t, 200, w.Code, w.Body.String())
	w = runProfitHandler(UpdateChannelProfitConfig, "PUT", path+"?force=1", repair, params)
	require.Equal(t, 409, w.Code)
	w = runProfitHandler(GetChannelProfitDetail, "GET", path, "", params)
	require.Contains(t, w.Body.String(), `"model_price_ratios_valid":true`)
	// Evaluation failure must reject save with 503 profit_control_unavailable and NOT persist changes.
	require.NoError(t, model.DB.Migrator().DropTable(&model.ChannelUpstreamRatio{}))
	costBody2 := `{"expected_version":2,"recharge_price_cny":"3","fallback_upstream_ratio":"","model_price_ratios":"{}","exempt":false,"target_margin_percent":"","buffer_percent":"","enforce_mode":"","all_fail_policy":""}`
	w = runProfitHandler(UpdateChannelProfitConfig, http.MethodPut, "/api/admin/channels/11/profit", costBody2, gin.Params{{Key: "id", Value: "11"}})
	require.Equal(t, http.StatusServiceUnavailable, w.Code, w.Body.String())
	assert.Contains(t, w.Body.String(), "profit_control_unavailable")
	stored, err := model.GetChannelProfitConfig(11)
	require.NoError(t, err)
	assert.Equal(t, "2", stored.RechargePriceCNY, "failed evaluation must prevent persistence")

	// Missing/unreadable profit_control_configs table must fail closed (503) on topup_bonus too.
	model.ResetProfitControlSettingsCache()
	require.NoError(t, model.DB.Migrator().DropTable(&model.ProfitControlConfigVersion{}))
	bonusDoc, err := common.Marshal(map[string]any{"expected_version": 0, "config": model.DefaultTopUpBonusConfig()})
	require.NoError(t, err)
	w = runProfitHandler(UpdateTopUpBonusConfig, http.MethodPatch, "/api/option/topup_bonus", string(bonusDoc), nil)
	require.Equal(t, http.StatusServiceUnavailable, w.Code, w.Body.String())
	assert.Contains(t, w.Body.String(), "profit_control_unavailable")
}

func TestTopUpBonusAndBindingMarginFloorGate(t *testing.T) {
	setupProfitControlControllerDB(t)

	baseURL := "https://up.example.com"
	ch := &model.Channel{Id: 21, Name: "ch-21", Type: constant.ChannelTypeOpenAI, Status: common.ChannelStatusEnabled, Key: "sk-21", BaseURL: &baseURL, Models: "gpt-5", ChannelRatio: "1", CreatedTime: 1000}
	require.NoError(t, model.DB.Create(ch).Error)
	require.NoError(t, model.SaveChannelUpstreamRatio(&model.ChannelUpstreamRatio{
		ChannelId:          ch.Id,
		ChannelCreatedTime: ch.CreatedTime,
		Source:             model.UpstreamRatioSourceNewAPI,
		Mode:               model.UpstreamRatioModeManual,
		Status:             model.UpstreamRatioStatusOK,
		Ratio:              "0.60",
		CredentialFP:       model.UpstreamRatioFingerprint(ch),
		FreshUntil:         time.Now().Add(time.Hour).Unix(),
	}, 0, nil))

	acc := &model.UpstreamAccount{Name: "up-acc", Platform: model.UpstreamRatioSourceNewAPI, BaseURL: baseURL, Status: "active"}
	require.NoError(t, model.CreateUpstreamAccount(acc))
	require.NoError(t, model.DB.Create(&model.UpstreamChannelBinding{
		AccountID:          acc.ID,
		RemoteKeyID:        7,
		ChannelID:          ch.Id,
		ChannelCreatedTime: ch.CreatedTime,
		ChannelFP:          model.UpstreamRatioFingerprint(ch),
		RemoteStatus:       "active",
		RatioSyncEnabled:   false,
		RatioSyncFactor:    "1",
	}).Error)

	// Enable exclude mode: costCap = 0.70, initial cost = 0.60.
	cfg := model.DefaultProfitControlConfig()
	cfg.Enabled = true
	cfg.TargetMarginPercent = "30"
	cfg.BufferPercent = "0"
	cfg.DefaultRechargePriceCNY = "1"
	cfg.EnforceMode = model.ProfitEnforceExclude
	cfgBytes, err := common.Marshal(cfg)
	require.NoError(t, err)
	_, err = model.SaveProfitControlConfig(cfgBytes, 0, 1, time.Now())
	require.NoError(t, err)
	service.InvalidateProfitControlCache()

	// 1. Cross-module concurrency test:
	// Request A raises topup_bonus to 10% (costCap -> 0.63636 >= 0.60 individually OK);
	// Request B raises channel recharge price to 1.1 (cost -> 0.66 <= 0.70 individually OK).
	// Combined (0.66 > 0.63636) breaches floor: serialized by WithProfitMutationLock, one succeeds and the second MUST get 409 MARGIN_BELOW_FLOOR!
	bonus := model.DefaultTopUpBonusConfig()
	bonus.CapRate = "0.1"
	bonus.FixedRate = "0.1"
	bonusDoc, err := common.Marshal(map[string]any{"expected_version": 0, "config": bonus})
	require.NoError(t, err)
	priceDoc := `{"expected_version":0,"recharge_price_cny":"1.1","fallback_upstream_ratio":"","model_price_ratios":"{}","exempt":false,"target_margin_percent":"","buffer_percent":"","enforce_mode":"","all_fail_policy":""}`

	var wg sync.WaitGroup
	var resA, resB *httptest.ResponseRecorder
	wg.Add(2)
	go func() {
		defer wg.Done()
		resA = runProfitHandler(UpdateTopUpBonusConfig, http.MethodPatch, "/api/option/topup_bonus", string(bonusDoc), nil)
	}()
	go func() {
		defer wg.Done()
		resB = runProfitHandler(UpdateChannelProfitConfig, http.MethodPut, "/api/admin/channels/21/profit", priceDoc, gin.Params{{Key: "id", Value: "21"}})
	}()
	wg.Wait()

	codes := []int{resA.Code, resB.Code}
	assert.ElementsMatch(t, []int{http.StatusOK, http.StatusConflict}, codes, "concurrent cross-module saves must serialize and block the second breaching write")
	if resA.Code == http.StatusConflict {
		assert.Contains(t, resA.Body.String(), "MARGIN_BELOW_FLOOR")
		// Force-save A so subsequent tests have known state.
		wForce := runProfitHandler(UpdateTopUpBonusConfig, http.MethodPatch, "/api/option/topup_bonus?force=1", string(bonusDoc), nil)
		require.Equal(t, http.StatusOK, wForce.Code)
	} else {
		assert.Contains(t, resB.Body.String(), "MARGIN_BELOW_FLOOR")
	}

	// 2. Updating upstream account default_recharge_price_cny rejects invalid price and enforces margin floor gate.
	w := runProfitHandler(EditManagedUpstream, http.MethodPatch, "/api/admin/upstreams/1", `{"default_recharge_price_cny":"0"}`, gin.Params{{Key: "id", Value: "1"}})
	require.Equal(t, http.StatusBadRequest, w.Code)
	assert.Contains(t, w.Body.String(), "invalid_recharge_price_cny")

	// Clear channel-specific recharge price so ch-21 inherits account default_recharge_price_cny.
	if curCfg, err := model.GetChannelProfitConfig(21); err == nil && curCfg != nil {
		clearBody := `{"expected_version":1,"recharge_price_cny":"","fallback_upstream_ratio":"","model_price_ratios":"{}","exempt":false,"target_margin_percent":"","buffer_percent":"","enforce_mode":"","all_fail_policy":""}`
		wClear := runProfitHandler(UpdateChannelProfitConfig, http.MethodPut, "/api/admin/channels/21/profit?force=1", clearBody, gin.Params{{Key: "id", Value: "21"}})
		require.Equal(t, http.StatusOK, wClear.Code)
	}

	// Raising account default_recharge_price_cny to 1.5 (cost 0.60*1.5 = 0.90 > cap 0.636) blocks with 409.
	w = runProfitHandler(EditManagedUpstream, http.MethodPatch, "/api/admin/upstreams/1", `{"default_recharge_price_cny":"1.5"}`, gin.Params{{Key: "id", Value: "1"}})
	require.Equal(t, http.StatusConflict, w.Code, w.Body.String())
	assert.Contains(t, w.Body.String(), "MARGIN_BELOW_FLOOR")

	// Retrying account price with ?force=1 succeeds.
	w = runProfitHandler(EditManagedUpstream, http.MethodPatch, "/api/admin/upstreams/1?force=1", `{"default_recharge_price_cny":"1.5"}`, gin.Params{{Key: "id", Value: "1"}})
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	assert.Contains(t, w.Body.String(), `"margin_warnings"`)

	// 3. Enabling binding ratio sync with too-low factor blocks with 409, and ?force=1 succeeds.
	bindBody := `{"ratio_sync_enabled":true,"ratio_sync_factor":"0.5"}`
	params := gin.Params{{Key: "id", Value: "1"}, {Key: "channel_id", Value: "21"}}
	w = runProfitHandler(EditManagedBinding, http.MethodPatch, "/api/admin/upstreams/1/bindings/21", bindBody, params)
	require.Equal(t, http.StatusConflict, w.Code, w.Body.String())
	assert.Contains(t, w.Body.String(), "MARGIN_BELOW_FLOOR")

	w = runProfitHandler(EditManagedBinding, http.MethodPatch, "/api/admin/upstreams/1/bindings/21?force=1", bindBody, params)
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	assert.Contains(t, w.Body.String(), `"margin_warnings"`)
}

// TestSub2APIBindingPreProbeFailureNeverBypassesGate protects GPT P1-1 and P2-1:
//  1. When pre-probe fails with 502, committing the binding does NOT re-probe and write an un-gated channel_ratio.
//  2. When pre-probe succeeds on an already-synced stale binding and the new factor is blocked (409),
//     channel_ratio is NOT prematurely mutated by the pre-probe.
func TestSub2APIBindingPreProbeFailureNeverBypassesGate(t *testing.T) {
	setupProfitControlControllerDB(t)
	prevSSRF := systemSettingSSRFForTest(t, false)
	_ = prevSSRF

	probeCalls := 0
	sub2Server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		probeCalls++
		if probeCalls == 1 {
			w.WriteHeader(http.StatusBadGateway)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"object":"sub2api.key_billing","schema_version":1,"billing_scope":"token","group_rate_multiplier":0.5,"resolved_rate_multiplier":0.5,"peak_rate_enabled":false,"peak_rate_multiplier":1,"applied_peak_multiplier":1,"effective_rate_multiplier":0.5,"observed_at":"2026-11-29T00:00:00Z"}`))
	}))
	defer sub2Server.Close()

	// Profit control: Price=1.0, target_margin=30%, buffer=0% -> costCap = 0.7 * channel_ratio.
	cfg := model.DefaultProfitControlConfig()
	cfg.Enabled = true
	cfg.TargetMarginPercent = "30"
	cfg.BufferPercent = "0"
	cfg.DefaultRechargePriceCNY = "1"
	cfg.EnforceMode = model.ProfitEnforceExclude
	cfgBytes, err := common.Marshal(cfg)
	require.NoError(t, err)
	_, err = model.SaveProfitControlConfig(cfgBytes, 0, 1, time.Now())
	require.NoError(t, err)
	service.InvalidateProfitControlCache()

	baseURL := sub2Server.URL
	ch := &model.Channel{Id: 31, Name: "sub2-ch", Type: constant.ChannelTypeSub2API, Status: common.ChannelStatusEnabled, Key: "sk-sub2", BaseURL: &baseURL, Models: "gpt-5", ChannelRatio: "1", CreatedTime: 1000}
	require.NoError(t, model.DB.Create(ch).Error)
	// Fallback upstream ratio 0.5 makes current channel_ratio=1 pass (0.5 <= 0.7), but synced ratio=0.5 would breach (0.5 > 0.35).
	require.NoError(t, model.SaveChannelProfitConfig(&model.ChannelProfitConfig{
		ChannelId:             ch.Id,
		ChannelCreatedTime:    ch.CreatedTime,
		FallbackUpstreamRatio: "0.5",
	}, 0))
	acc := &model.UpstreamAccount{Name: "sub2-acc", Platform: model.UpstreamRatioSourceSub2API, BaseURL: baseURL, Status: "active"}
	require.NoError(t, model.CreateUpstreamAccount(acc))
	require.NoError(t, model.DB.Create(&model.UpstreamChannelBinding{
		AccountID:          acc.ID,
		RemoteKeyID:        1,
		ChannelID:          ch.Id,
		ChannelCreatedTime: ch.CreatedTime,
		ChannelFP:          model.UpstreamRatioFingerprint(ch),
		RemoteStatus:       "active",
		RatioSyncEnabled:   false,
		RatioSyncFactor:    "1",
	}).Error)

	// 1. Pre-probe hits 502 (call #1). Target synced selling ratio cannot be projected -> MUST fail closed with 503
	// profit_control_unavailable, MUST NOT commit ratio_sync_enabled=true (preventing delayed writeback),
	// MUST NOT perform call #2, and MUST keep channel_ratio unchanged.
	params := gin.Params{{Key: "id", Value: "1"}, {Key: "channel_id", Value: "31"}}
	w := runProfitHandler(EditManagedBinding, http.MethodPatch, "/api/admin/upstreams/1/bindings/31", `{"ratio_sync_enabled":true,"ratio_sync_factor":"1"}`, params)
	require.Equal(t, http.StatusServiceUnavailable, w.Code, w.Body.String())
	assert.Contains(t, w.Body.String(), "profit_control_unavailable")
	assert.Equal(t, 1, probeCalls, "failed pre-probe must not re-probe inline")
	after1, err := model.GetChannelById(ch.Id, false)
	require.NoError(t, err)
	assert.Equal(t, "1", after1.ChannelRatio, "channel_ratio must stay unchanged when pre-probe failed")
	bAfter1, err := model.GetUpstreamBindingForChannel(ch.Id)
	require.NoError(t, err)
	assert.False(t, bAfter1.RatioSyncEnabled, "binding must NOT be committed when pre-probe failed without force")

	// 2. Enable sync with a safe factor=2 via pre-probe OK (call #2 -> 0.5, synced channel_ratio=1.0 -> passes),
	// then mark ratio record expired and attempt unsafe factor=0.8 (target channel_ratio=0.4 -> costCap=0.28 < cost=0.5):
	// pre-probe refreshes ratio (call #3) WITHOUT prematurely writing channel_ratio, and gate blocks with 409!
	w = runProfitHandler(EditManagedBinding, http.MethodPatch, "/api/admin/upstreams/1/bindings/31", `{"ratio_sync_enabled":true,"ratio_sync_factor":"2"}`, params)
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	require.NoError(t, model.DB.Model(&model.ChannelUpstreamRatio{}).Where("channel_id = ?", ch.Id).Update("fresh_until", 1).Error)

	w = runProfitHandler(EditManagedBinding, http.MethodPatch, "/api/admin/upstreams/1/bindings/31", `{"ratio_sync_factor":"0.8"}`, params)
	require.Equal(t, http.StatusConflict, w.Code, w.Body.String())
	assert.Contains(t, w.Body.String(), "MARGIN_BELOW_FLOOR")
	after2, err := model.GetChannelById(ch.Id, false)
	require.NoError(t, err)
	assert.Equal(t, "1", after2.ChannelRatio, "pre-probe must never prematurely mutate channel_ratio before gate blocks with 409")
	bAfter2, err := model.GetUpstreamBindingForChannel(ch.Id)
	require.NoError(t, err)
	assert.Equal(t, "2", bAfter2.RatioSyncFactor, "blocked factor must not be committed")
}

func systemSettingSSRFForTest(t *testing.T, enabled bool) bool {
	t.Helper()
	fs := system_setting.GetFetchSetting()
	prev := fs.EnableSSRFProtection
	fs.EnableSSRFProtection = enabled
	t.Cleanup(func() { fs.EnableSSRFProtection = prev })
	return prev
}
