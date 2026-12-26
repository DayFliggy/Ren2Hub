package service

import (
	"bytes"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/dto"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/setting/operation_setting"
	"github.com/gin-gonic/gin"
	"github.com/glebarez/sqlite"
	"github.com/shopspring/decimal"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
	gormlogger "gorm.io/gorm/logger"
)

func setupProfitControlServiceEnv(t *testing.T) {
	t.Helper()
	prevDB, prevType := model.DB, common.MainDatabaseType()
	prevMemCache := common.MemoryCacheEnabled
	prevUSD, prevPrice := operation_setting.USDExchangeRate, operation_setting.Price

	db, err := gorm.Open(sqlite.Open(filepath.Join(t.TempDir(), "profit-service.db")), &gorm.Config{Logger: gormlogger.Default.LogMode(gormlogger.Silent)})
	require.NoError(t, err)
	sqlDB, err := db.DB()
	require.NoError(t, err)
	sqlDB.SetMaxOpenConns(1)
	require.NoError(t, db.AutoMigrate(
		&model.Channel{},
		&model.Ability{},
		&model.Token{},
		&model.TokenRouteProfile{},
		&model.TokenRouteEntry{},
		&model.ChannelUpstreamRatio{},
		&model.UpstreamAccount{},
		&model.UpstreamChannelBinding{},
		&model.TopUpBonusConfigVersion{},
		&model.ProfitControlConfigVersion{},
		&model.ChannelProfitConfig{},
	))
	require.NoError(t, db.Create(&model.Token{Id: 7, UserId: 17, Key: "route-fixture"}).Error)
	model.DB = db
	common.SetMainDatabaseType(common.DatabaseTypeSQLite)
	common.MemoryCacheEnabled = true
	operation_setting.Price = 2.0
	operation_setting.USDExchangeRate = 7.3
	model.ResetTopUpBonusSettingsCache()
	model.ResetProfitControlSettingsCache()
	ResetProfitControlCacheForTest()
	resetRouteObservations(t)
	prevConcurrency := gatewayConcurrency
	gatewayConcurrency = NewConcurrencyManager()

	t.Cleanup(func() {
		ResetProfitControlCacheForTest()
		model.ResetProfitControlSettingsCache()
		model.ResetTopUpBonusSettingsCache()
		gatewayConcurrency = prevConcurrency
		operation_setting.USDExchangeRate = prevUSD
		operation_setting.Price = prevPrice
		common.MemoryCacheEnabled = prevMemCache
		model.DB = prevDB
		common.SetMainDatabaseType(prevType)
		_ = sqlDB.Close()
	})
}

func saveProfitGlobalConfig(t *testing.T, cfg model.ProfitControlConfig) *model.ProfitControlSettings {
	t.Helper()
	cur, err := model.CurrentProfitControlSettings()
	require.NoError(t, err)
	encoded, err := common.Marshal(cfg)
	require.NoError(t, err)
	saved, err := model.SaveProfitControlConfig(encoded, cur.Version, 1, time.Now())
	require.NoError(t, err)
	InvalidateProfitControlCache()
	return saved
}

func createProfitChannel(t *testing.T, id int, name, models, channelRatio string, createdTime int64) *model.Channel {
	t.Helper()
	baseURL := fmt.Sprintf("https://up-%d.example.com", id)
	ch := &model.Channel{
		Id:           id,
		Name:         name,
		Type:         constant.ChannelTypeOpenAI,
		Status:       common.ChannelStatusEnabled,
		Key:          fmt.Sprintf("sk-ch-%d", id),
		BaseURL:      &baseURL,
		Models:       models,
		ChannelRatio: channelRatio,
		CreatedTime:  createdTime,
	}
	require.NoError(t, model.DB.Create(ch).Error)
	require.NoError(t, ch.AddAbilities(nil))
	model.InitChannelCache()
	InvalidateProfitControlCache()
	return ch
}

func saveManualUpstreamRatio(t *testing.T, ch *model.Channel, ratio string) {
	t.Helper()
	rec := &model.ChannelUpstreamRatio{
		ChannelId:          ch.Id,
		ChannelCreatedTime: ch.CreatedTime,
		Source:             model.UpstreamRatioSourceNewAPI,
		Mode:               model.UpstreamRatioModeManual,
		Status:             model.UpstreamRatioStatusOK,
		Ratio:              ratio,
		CredentialFP:       upstreamRatioFingerprint(ch),
		ObservedAt:         time.Now().Unix(),
		ReceivedAt:         time.Now().Unix(),
		FreshUntil:         time.Now().Add(time.Hour).Unix(),
	}
	require.NoError(t, model.SaveChannelUpstreamRatio(rec, 0, nil))
	InvalidateProfitControlCache()
}

func mustFilterByProfit(t *testing.T, rows []*model.Channel, name string) ([]*model.Channel, int) {
	t.Helper()
	kept, excluded, err := FilterRouteCandidatesByProfit(rows, name)
	assert.NoError(t, err)
	return kept, excluded
}

func TestProfitControlFormulaAndExchangeRate(t *testing.T) {
	setupProfitControlServiceEnv(t)

	// Native actual charge price (Price) takes precedence over display USDExchangeRate.
	rate, src, ok := ResolveSiteChargePriceCNY()
	require.True(t, ok)
	assert.Equal(t, ProfitExchangeSourceEpayPrice, src)
	assert.True(t, rate.Equal(decimal.RequireFromString("2")))

	// When Price <= 0, falls back to USDExchangeRate.
	operation_setting.Price = 0
	rate, src, ok = ResolveSiteChargePriceCNY()
	require.True(t, ok)
	assert.Equal(t, ProfitExchangeSourceUSDExchangeRate, src)
	assert.True(t, rate.Equal(decimal.RequireFromString("7.3")))

	// When both <= 0, exchange rate is invalid.
	operation_setting.USDExchangeRate = 0
	_, _, ok = ResolveSiteChargePriceCNY()
	assert.False(t, ok)

	// Set Price = 1.0 CNY/$1 for clean exact checks.
	operation_setting.Price = 1.0
	operation_setting.USDExchangeRate = 7.3

	cfg := model.DefaultProfitControlConfig()
	cfg.Enabled = true
	cfg.PaymentFeePercent = "2" // payFactor = 0.98
	cfg.AffiliateCostPercent = "0"
	cfg.TargetMarginPercent = "30"
	cfg.BufferPercent = "10" // costShare = 0.60
	cfg.DefaultRechargePriceCNY = "1"
	saveProfitGlobalConfig(t, cfg)

	ch1 := createProfitChannel(t, 1, "ch-1", "gpt-5,claude-opus", "1", 1000)
	saveManualUpstreamRatio(t, ch1, "0.5")

	acc := &model.UpstreamAccount{
		Name:                    "acc-1",
		Platform:                model.UpstreamRatioSourceNewAPI,
		BaseURL:                 "https://up-1.example.com",
		Status:                  "active",
		DefaultRechargePriceCNY: "1.1",
	}
	require.NoError(t, model.CreateUpstreamAccount(acc))
	require.NoError(t, model.DB.Create(&model.UpstreamChannelBinding{
		AccountID:          acc.ID,
		RemoteKeyID:        1,
		ChannelID:          ch1.Id,
		ChannelCreatedTime: ch1.CreatedTime,
		ChannelFP:          upstreamRatioFingerprint(ch1),
		RemoteStatus:       "active",
	}).Error)

	// Include an undeclared model ("unlisted-expensive") in model_price_ratios to prove it is ignored.
	require.NoError(t, model.SaveChannelProfitConfig(&model.ChannelProfitConfig{
		ChannelId:          ch1.Id,
		ChannelCreatedTime: ch1.CreatedTime,
		ModelPriceRatios:   `{"claude-opus":"1.5","unlisted-expensive":"50"}`,
	}, 0))

	matrix, err := GetProfitMatrix(false)
	require.NoError(t, err)
	assert.Equal(t, "0", matrix.EffectiveBonusPercent, "inactive topup_bonus contributes 0 in auto_cap mode")
	assert.Equal(t, "0.98", matrix.NetRevenueFactor)
	require.Len(t, matrix.Channels, 1)
	v := matrix.Channels[0]
	assert.Equal(t, ProfitRechargeSourceAccount, v.Basis.RechargePriceSource)
	assert.Equal(t, "1.1", v.Basis.RechargePriceCNY)
	assert.Equal(t, "0.588", v.CostCapCNY)
	assert.Equal(t, ProfitStatusFail, v.Status)
	assert.Equal(t, []string{"claude-opus"}, v.FailingModels, "undeclared model must not cause failure")

	// Activating topup_bonus with fixed_rate=0.04 and cap_rate=0.10 reflects 4% in auto_cap mode.
	bonusCfg := model.DefaultTopUpBonusConfig()
	bonusCfg.CapRate = "0.1"
	bonusCfg.FixedRate = "0.04"
	bonusBytes, err := common.Marshal(bonusCfg)
	require.NoError(t, err)
	_, err = model.SaveTopUpBonusConfig(bonusBytes, 0, 1, time.Now())
	require.NoError(t, err)
	InvalidateProfitControlCache()

	matrix, err = GetProfitMatrix(false)
	require.NoError(t, err)
	assert.Equal(t, "4", matrix.EffectiveBonusPercent)
	assert.Equal(t, "0.565385", matrix.Channels[0].CostCapCNY)

	// Channel whose declared models all have price_ratio < 1 computes min_safe_factor from actual max (0.5), not clamped to 1.
	chDisc := createProfitChannel(t, 2, "ch-disc", "gpt-5", "1", 1000)
	saveManualUpstreamRatio(t, chDisc, "0.5")
	require.NoError(t, model.SaveChannelProfitConfig(&model.ChannelProfitConfig{
		ChannelId:          chDisc.Id,
		ChannelCreatedTime: chDisc.CreatedTime,
		ModelPriceRatios:   `{"gpt-5":"0.5"}`,
	}, 0))
	detailDisc, err := GetChannelProfitDetail(chDisc.Id)
	require.NoError(t, err)
	// CostCap = 0.5653846..., RechargePrice = 1, maxPriceRatio = 0.5 -> minSafeFactor = 0.5 / 0.5653846... = 0.8844.
	assert.Equal(t, "0.8844", detailDisc.Verdict.MinSafeFactor)
}

func TestProfitControlUpstreamRatioFingerprintAndPeakPolicy(t *testing.T) {
	setupProfitControlServiceEnv(t)
	operation_setting.Price = 1.0

	cfg := model.DefaultProfitControlConfig()
	cfg.Enabled = true
	cfg.TargetMarginPercent = "30"
	cfg.BufferPercent = "0"
	cfg.DefaultRechargePriceCNY = "1"
	cfg.Sub2APIPeakPolicy = model.ProfitSub2APIPeakEffective
	saveProfitGlobalConfig(t, cfg)

	ch := createProfitChannel(t, 20, "sub2-ch", "gpt-5", "1", 1000)
	billing := Sub2APIBilling{
		GroupRate:      0.5,
		ResolvedRate:   0.5,
		PeakEnabled:    true,
		PeakStart:      "00:00",
		PeakEnd:        "23:59",
		PeakRate:       2.0,
		Timezone:       "UTC",
		ObservedAtUnix: time.Now().Unix(),
	}
	detailJSON, err := common.Marshal(billing)
	require.NoError(t, err)
	rec := &model.ChannelUpstreamRatio{
		ChannelId:          ch.Id,
		ChannelCreatedTime: ch.CreatedTime,
		Source:             model.UpstreamRatioSourceSub2API,
		Mode:               model.UpstreamRatioModeAuto,
		Status:             model.UpstreamRatioStatusOK,
		Ratio:              "0.5",
		Detail:             string(detailJSON),
		CredentialFP:       upstreamRatioFingerprint(ch),
		ObservedAt:         time.Now().Unix(),
		ReceivedAt:         time.Now().Unix(),
		FreshUntil:         time.Now().Add(time.Hour).Unix(),
	}
	require.NoError(t, model.SaveChannelUpstreamRatio(rec, 0, nil))
	InvalidateProfitControlCache()

	midday := time.Date(2026, 11, 28, 12, 0, 0, 0, time.UTC)
	in, err := loadProfitControlInputs(false)
	require.NoError(t, err)

	// Peak policy = effective -> upstream ratio = 0.5 * 2 = 1.0 > costCap 0.7 -> fail.
	mEff := BuildProfitMatrix(in, midday)
	require.Len(t, mEff.Channels, 1)
	assert.True(t, mEff.Channels[0].Basis.PeakApplied)
	assert.Equal(t, "1", mEff.Channels[0].Basis.UpstreamRatio)
	assert.Equal(t, ProfitStatusFail, mEff.Channels[0].Status)

	// Zero peak multiplier (free promotional window) is preserved as 0 and passes, not dropped back to resolved.
	zeroPeakBilling := billing
	zeroPeakBilling.PeakRate = 0
	zeroJSON, err := common.Marshal(zeroPeakBilling)
	require.NoError(t, err)
	rec.Detail = string(zeroJSON)
	require.NoError(t, model.SaveChannelUpstreamRatio(rec, 1, nil))
	in, err = loadProfitControlInputs(false)
	require.NoError(t, err)
	mZeroPeak := BuildProfitMatrix(in, midday)
	assert.True(t, mZeroPeak.Channels[0].Basis.Known)
	assert.True(t, mZeroPeak.Channels[0].Basis.PeakApplied)
	assert.Equal(t, "0", mZeroPeak.Channels[0].Basis.UpstreamRatio)
	assert.Equal(t, "0", mZeroPeak.Channels[0].WorstCostCNY)
	assert.Equal(t, ProfitStatusOK, mZeroPeak.Channels[0].Status)

	// Manual zero ratio is also valid (free upstream channel), never falls back to fallback_upstream_ratio.
	chFree := createProfitChannel(t, 21, "free-ch", "gpt-5", "1", 1000)
	saveManualUpstreamRatio(t, chFree, "0")
	require.NoError(t, model.SaveChannelProfitConfig(&model.ChannelProfitConfig{
		ChannelId:             chFree.Id,
		ChannelCreatedTime:    chFree.CreatedTime,
		FallbackUpstreamRatio: "0.9",
	}, 0))
	freeDetail, err := GetChannelProfitDetail(chFree.Id)
	require.NoError(t, err)
	assert.True(t, freeDetail.Verdict.Basis.Known)
	assert.Equal(t, ProfitUpstreamSourceManual, freeDetail.Verdict.Basis.UpstreamRatioSource)
	assert.Equal(t, "0", freeDetail.Verdict.Basis.UpstreamRatio)
	assert.Equal(t, ProfitStatusOK, freeDetail.Verdict.Status)

	// Peak policy = resolved -> restores base 0.5 <= costCap 0.7 -> ok.
	rec.Detail = string(detailJSON)
	require.NoError(t, model.SaveChannelUpstreamRatio(rec, 2, nil))
	cfg.Sub2APIPeakPolicy = model.ProfitSub2APIPeakResolved
	saveProfitGlobalConfig(t, cfg)
	in, err = loadProfitControlInputs(false)
	require.NoError(t, err)
	mRes := BuildProfitMatrix(in, midday)
	var sub2V ProfitChannelVerdict
	for _, c := range mRes.Channels {
		if c.ChannelID == ch.Id {
			sub2V = c
		}
	}
	assert.False(t, sub2V.Basis.PeakApplied)
	assert.Equal(t, "0.5", sub2V.Basis.UpstreamRatio)
	assert.Equal(t, ProfitStatusOK, sub2V.Status)

	// Changing channel key invalidates fingerprint -> stale; falls back to FallbackUpstreamRatio.
	require.NoError(t, model.DB.Model(&model.Channel{}).Where("id = ?", ch.Id).Update("key", "sk-new-key").Error)
	require.NoError(t, model.SaveChannelProfitConfig(&model.ChannelProfitConfig{
		ChannelId:             ch.Id,
		ChannelCreatedTime:    ch.CreatedTime,
		FallbackUpstreamRatio: "0.6",
	}, 0))
	in, err = loadProfitControlInputs(false)
	require.NoError(t, err)
	mStale := BuildProfitMatrix(in, midday)
	for _, c := range mStale.Channels {
		if c.ChannelID == ch.Id {
			sub2V = c
		}
	}
	assert.True(t, sub2V.Basis.UpstreamRatioStale)
	assert.Equal(t, ProfitUpstreamSourceFallback, sub2V.Basis.UpstreamRatioSource)
	assert.Equal(t, "0.6", sub2V.Basis.UpstreamRatio)
	assert.Equal(t, ProfitStatusOK, sub2V.Status)
}

func TestProfitControlEvaluateDraftAndMinSafeFactor(t *testing.T) {
	setupProfitControlServiceEnv(t)
	operation_setting.Price = 1.0

	cfg := model.DefaultProfitControlConfig()
	cfg.Enabled = true
	cfg.TargetMarginPercent = "30"
	cfg.BufferPercent = "5" // costShare = 0.65
	cfg.DefaultRechargePriceCNY = "1"
	cfg.EnforceMode = model.ProfitEnforceExclude
	saveProfitGlobalConfig(t, cfg)

	ch := createProfitChannel(t, 30, "sync-ch", "gpt-5,claude-opus", "1", 1000)
	saveManualUpstreamRatio(t, ch, "0.5")

	// MinSafeFactor = 1 / (1.0 * 0.65) = 1.538461... -> RoundCeil(4) = 1.5385.
	detail, err := GetChannelProfitDetail(ch.Id)
	require.NoError(t, err)
	assert.Equal(t, "1.5385", detail.Verdict.MinSafeFactor)

	// Verify channel_ratio = upstreamRatio * minSafeFactor passes costCap.
	safeRatio := decimal.RequireFromString("0.5").Mul(decimal.RequireFromString(detail.Verdict.MinSafeFactor)).String()
	safeEval, err := EvaluateProfitDraft(ProfitEvaluateRequest{
		ChannelRatioOverride: &ProfitChannelRatioOverride{ChannelID: ch.Id, ChannelRatio: safeRatio},
	})
	require.NoError(t, err)
	assert.False(t, safeEval.Blocked)
	assert.Empty(t, safeEval.Warnings)

	// Lowering channel_ratio to 0.7 (costCap = 0.455 < cost 0.5) blocks in exclude mode.
	badEval, err := EvaluateProfitDraft(ProfitEvaluateRequest{
		ChannelRatioOverride: &ProfitChannelRatioOverride{ChannelID: ch.Id, ChannelRatio: "0.7"},
	})
	require.NoError(t, err)
	assert.True(t, badEval.Blocked)
	require.Len(t, badEval.Warnings, 1)

	// Non-worst failing model worsening triggers block (claude-opus=2.0, gpt-5=1.0 -> gpt-5=1.5).
	require.NoError(t, model.SaveChannelProfitConfig(&model.ChannelProfitConfig{
		ChannelId:          ch.Id,
		ChannelCreatedTime: ch.CreatedTime,
		ModelPriceRatios:   `{"claude-opus":"4","gpt-5":"2"}`,
	}, 0))
	InvalidateProfitControlCache()
	worsenNonWorst, err := EvaluateProfitDraft(ProfitEvaluateRequest{
		ChannelProfitOverride: &ProfitChannelProfitOverride{
			ChannelID: ch.Id,
			Config: model.ChannelProfitConfig{
				ModelPriceRatios: `{"claude-opus":"4","gpt-5":"3"}`,
			},
		},
	})
	require.NoError(t, err)
	assert.True(t, worsenNonWorst.Blocked, "worsening a non-worst failing model must still block")

	// Enabling profit control or switching display->exclude or pass_warn->treat_as_fail triggers block.
	cfg.Enabled = false
	cfg.EnforceMode = model.ProfitEnforceDisplay
	saveProfitGlobalConfig(t, cfg)
	chUnknown := createProfitChannel(t, 31, "unknown-ch", "gpt-5", "1", 1000)
	_ = chUnknown

	enableAndExclude := cfg
	enableAndExclude.Enabled = true
	enableAndExclude.EnforceMode = model.ProfitEnforceExclude
	enableEval, err := EvaluateProfitDraft(ProfitEvaluateRequest{ProfitConfigOverride: &enableAndExclude})
	require.NoError(t, err)
	assert.True(t, enableEval.Blocked, "enabling profit control in exclude mode with failing channels must block")

	enableAndExclude.UnknownCostPolicy = model.ProfitUnknownCostTreatAsFail
	unknownFailEval, err := EvaluateProfitDraft(ProfitEvaluateRequest{ProfitConfigOverride: &enableAndExclude})
	require.NoError(t, err)
	assert.True(t, unknownFailEval.Blocked)
	assert.GreaterOrEqual(t, len(unknownFailEval.Warnings), 2, "treat_as_fail must flag unknown-cost channel too")

	// Disabled upstream account binding does NOT project synced ratio and must not falsely block.
	cfg.Enabled = true
	cfg.EnforceMode = model.ProfitEnforceExclude
	cfg.UnknownCostPolicy = model.ProfitUnknownCostPassWarn
	saveProfitGlobalConfig(t, cfg)
	chBound := createProfitChannel(t, 32, "disabled-acc-ch", "gpt-5", "2", 1000)
	saveManualUpstreamRatio(t, chBound, "0.5")
	disabledAcc := &model.UpstreamAccount{Name: "disabled-up", Platform: model.UpstreamRatioSourceNewAPI, BaseURL: "https://up-32.example.com", Status: "disabled"}
	require.NoError(t, model.CreateUpstreamAccount(disabledAcc))
	require.NoError(t, model.DB.Create(&model.UpstreamChannelBinding{
		AccountID:          disabledAcc.ID,
		RemoteKeyID:        1,
		ChannelID:          chBound.Id,
		ChannelCreatedTime: chBound.CreatedTime,
		ChannelFP:          upstreamRatioFingerprint(chBound),
		RemoteStatus:       "active",
		RatioSyncEnabled:   false,
		RatioSyncFactor:    "1",
	}).Error)
	syncTrue := true
	lowFactor := "0.1"
	disabledEval, err := EvaluateProfitDraft(ProfitEvaluateRequest{
		BindingOverride: &ProfitBindingOverride{ChannelID: chBound.Id, RatioSyncEnabled: &syncTrue, RatioSyncFactor: &lowFactor},
	})
	require.NoError(t, err)
	assert.False(t, disabledEval.Blocked, "disabled account binding does not rewrite channel_ratio")

	// AccountPriceOverride evaluates bound channels inheriting the account's recharge price.
	activeAcc := &model.UpstreamAccount{Name: "active-up", Platform: model.UpstreamRatioSourceNewAPI, BaseURL: "https://up-33.example.com", Status: "active", DefaultRechargePriceCNY: "0.5"}
	require.NoError(t, model.CreateUpstreamAccount(activeAcc))
	chInherit := createProfitChannel(t, 33, "inherit-ch", "gpt-5", "1", 1000)
	saveManualUpstreamRatio(t, chInherit, "0.5")
	require.NoError(t, model.DB.Create(&model.UpstreamChannelBinding{
		AccountID:          activeAcc.ID,
		RemoteKeyID:        2,
		ChannelID:          chInherit.Id,
		ChannelCreatedTime: chInherit.CreatedTime,
		ChannelFP:          upstreamRatioFingerprint(chInherit),
		RemoteStatus:       "active",
	}).Error)
	accPriceEval, err := EvaluateProfitDraft(ProfitEvaluateRequest{
		AccountPriceOverride: &ProfitAccountPriceOverride{AccountID: activeAcc.ID, DefaultRechargePriceCNY: "2"},
	})
	require.NoError(t, err)
	assert.True(t, accPriceEval.Blocked)
	require.Len(t, accPriceEval.Warnings, 1)
	assert.Equal(t, chInherit.Id, accPriceEval.Warnings[0].ChannelID)

	// Global bonus raise must NOT be falsely blocked by an already-excluded channel whose failing model set does not expand.
	alreadyFailCh := createProfitChannel(t, 34, "already-fail", "gpt-5", "1", 1000)
	saveManualUpstreamRatio(t, alreadyFailCh, "5") // fails before & after
	// Exempt other test channels so only alreadyFailCh is failing prior to bonus change.
	for _, cid := range []int{ch.Id, chUnknown.Id, chBound.Id, chInherit.Id} {
		if existing, _ := model.GetChannelProfitConfig(cid); existing != nil {
			existing.Exempt = true
			require.NoError(t, model.SaveChannelProfitConfig(existing, existing.Version))
		} else {
			require.NoError(t, model.SaveChannelProfitConfig(&model.ChannelProfitConfig{ChannelId: cid, ChannelCreatedTime: 1000, Exempt: true}, 0))
		}
	}
	InvalidateProfitControlCache()
	bonusRaise := model.DefaultTopUpBonusConfig()
	bonusRaise.CapRate = "0.1"
	bonusRaise.FixedRate = "0.05"
	globalBonusEval, err := EvaluateProfitDraft(ProfitEvaluateRequest{TopUpBonusOverride: &bonusRaise})
	require.NoError(t, err)
	assert.False(t, globalBonusEval.Blocked, "already-excluded channel with unchanged failing models must not block global bonus edit")
}

// TestProfitControlFailSafeSnapshotOnDBError verifies P1-2: after cache invalidation,
// if DB loading fails, routing retains the last good snapshot instead of failing open.
func TestProfitControlFailSafeSnapshotOnDBError(t *testing.T) {
	setupProfitControlServiceEnv(t)
	operation_setting.Price = 1.0

	cfg := model.DefaultProfitControlConfig()
	cfg.Enabled = true
	cfg.TargetMarginPercent = "30"
	cfg.BufferPercent = "0"
	cfg.DefaultRechargePriceCNY = "1"
	cfg.EnforceMode = model.ProfitEnforceExclude
	cfg.AllFailPolicy = model.ProfitAllFailBlock
	saveProfitGlobalConfig(t, cfg)

	chOK := createProfitChannel(t, 401, "ok-401", "gpt-5", "1", 1000)
	chFail := createProfitChannel(t, 402, "fail-402", "gpt-5", "1", 1000)
	saveManualUpstreamRatio(t, chOK, "0.4")
	saveManualUpstreamRatio(t, chFail, "0.9")
	rows := []*model.Channel{chOK, chFail}

	// Warm the routing snapshot so chFail is excluded.
	kept, excluded := mustFilterByProfit(t, rows, "gpt-5")
	require.Len(t, kept, 1)
	assert.Equal(t, chOK.Id, kept[0].Id)
	assert.Equal(t, 1, excluded)

	// Invalidate cache and simulate DB failure on reload: MUST retain last good snapshot and still exclude chFail.
	InvalidateProfitControlCache()
	require.NoError(t, model.DB.Migrator().DropTable(&model.ChannelUpstreamRatio{}))

	keptDuringOutage, excludedDuringOutage := mustFilterByProfit(t, rows, "gpt-5")
	assert.Len(t, keptDuringOutage, 1, "DB failure after invalidation must retain prior exclude snapshot rather than failing open")
	assert.Equal(t, chOK.Id, keptDuringOutage[0].Id)
	assert.Equal(t, 1, excludedDuringOutage)

	// Verify invalid Sub2API peak rule under effective policy does NOT silently underestimate cost via resolved rate.
	badPeakJSON := `{"group_rate_multiplier":0.3,"resolved_rate_multiplier":0.3,"peak_rate_enabled":true,"peak_start":"23:00","peak_end":"01:00","peak_rate_multiplier":5,"timezone":"Invalid/Zone","observed_at":1800000000}`
	badBasis := resolveChannelUpstreamCostBasis(
		chOK,
		nil,
		&model.ChannelUpstreamRatio{
			ChannelId:          chOK.Id,
			ChannelCreatedTime: chOK.CreatedTime,
			Source:             model.UpstreamRatioSourceSub2API,
			Mode:               model.UpstreamRatioModeAuto,
			Status:             model.UpstreamRatioStatusOK,
			Ratio:              "0.3",
			Detail:             badPeakJSON,
			CredentialFP:       upstreamRatioFingerprint(chOK),
			FreshUntil:         time.Now().Add(time.Hour).Unix(),
		},
		nil,
		nil,
		func() *model.ProfitControlSettings {
			s, _ := model.CurrentProfitControlSettings()
			return s
		}(),
		time.Now(),
	)
	assert.False(t, badBasis.Known)
	assert.Equal(t, "invalid_peak_config", badBasis.UnknownReason)

	// When fallback_upstream_ratio is configured alongside an invalid peak rule, Known=true and UnknownReason must be empty.
	fbBasis := resolveChannelUpstreamCostBasis(
		chOK,
		&model.ChannelProfitConfig{ChannelId: chOK.Id, ChannelCreatedTime: chOK.CreatedTime, FallbackUpstreamRatio: "0.5"},
		&model.ChannelUpstreamRatio{
			ChannelId:          chOK.Id,
			ChannelCreatedTime: chOK.CreatedTime,
			Source:             model.UpstreamRatioSourceSub2API,
			Mode:               model.UpstreamRatioModeAuto,
			Status:             model.UpstreamRatioStatusOK,
			Ratio:              "0.3",
			Detail:             badPeakJSON,
			CredentialFP:       upstreamRatioFingerprint(chOK),
			FreshUntil:         time.Now().Add(time.Hour).Unix(),
		},
		nil,
		nil,
		func() *model.ProfitControlSettings {
			s, _ := model.CurrentProfitControlSettings()
			return s
		}(),
		time.Now(),
	)
	assert.True(t, fbBasis.Known)
	assert.Empty(t, fbBasis.UnknownReason)
	assert.Equal(t, ProfitUpstreamSourceFallback, fbBasis.UpstreamRatioSource)

	// P3-b regression: GetChannelProfitDetail must propagate non-NotFound errors from GetUpstreamAccount
	// instead of silently falling back to the global default recharge price.
	setupProfitControlServiceEnv(t)
	chAccErr := createProfitChannel(t, 405, "acc-err-405", "gpt-5", "1", 1000)
	require.NoError(t, model.DB.Create(&model.UpstreamChannelBinding{
		AccountID:          77,
		RemoteKeyID:        1,
		ChannelID:          chAccErr.Id,
		ChannelCreatedTime: chAccErr.CreatedTime,
		ChannelFP:          upstreamRatioFingerprint(chAccErr),
		RemoteStatus:       "active",
	}).Error)
	require.NoError(t, model.DB.Migrator().DropTable(&model.UpstreamAccount{}))
	_, detailErr := GetChannelProfitDetail(chAccErr.Id)
	require.Error(t, detailErr, "GetChannelProfitDetail must not swallow DB error when reading bound upstream account")
}

func TestProfitControlUnavailableWithoutSnapshotFailsClosed(t *testing.T) {
	setupProfitControlServiceEnv(t)
	ch := createProfitChannel(t, 406, "cold-load", "route-model", "1", 1000)
	// A confirmed disabled setting must not need any of the cost tables.
	require.NoError(t, model.DB.Migrator().DropTable(&model.ChannelUpstreamRatio{}))
	ctx := routeTestContext(t)
	selected, failure := SelectChannelForRequest(ctx, "route-model", nil)
	require.Nil(t, failure)
	require.Equal(t, ch.Id, selected.Id)
	ReleaseRouteChannel(ctx)

	cfg := model.DefaultProfitControlConfig()
	cfg.Enabled = true
	cfg.EnforceMode = model.ProfitEnforceExclude
	saveProfitGlobalConfig(t, cfg)
	check := func(t *testing.T, selected *model.Channel, failure *ChannelSelectError) {
		t.Helper()
		require.Nil(t, selected)
		require.NotNil(t, failure)
		require.Equal(t, http.StatusServiceUnavailable, failure.StatusCode)
		require.EqualValues(t, "channel_temporarily_unavailable", failure.Code)
		require.NotContains(t, failure.Message, "profit")
	}
	for range 2 {
		selected, failure = SelectChannelForRequest(routeTestContext(t), "route-model", nil)
		check(t, selected, failure)
	}
	selected, failure = ReacquireSelectedRouteChannel(routeTestContext(t), ch.Id, "route-model")
	check(t, selected, failure)
	for _, mode := range []string{"prefer", "strict"} {
		t.Run(mode, func(t *testing.T) {
			ctx, key := enableRouteAffinity(t, mode, ch.Id)
			selected, failure := SelectChannelForRequest(ctx, "route-model", nil)
			check(t, selected, failure)
			bound, ok := affinityBinding(t, key)
			require.True(t, ok)
			require.Equal(t, ch.Id, bound)
		})
	}
	saveRouteTest(t, ch.Id)
	selected, failure = SelectChannelForRequest(routeTestContext(t), "route-model", nil)
	check(t, selected, failure)
	selected, failure = ReacquireSelectedRouteChannel(routeTestContext(t), ch.Id, "route-model")
	check(t, selected, failure)
	require.NoError(t, model.DB.AutoMigrate(&model.ChannelUpstreamRatio{}))
	saveManualUpstreamRatio(t, ch, "0.1")
	selected, failure = SelectChannelForRequest(routeTestContext(t), "route-model", nil)
	require.Nil(t, failure)
	require.Equal(t, ch.Id, selected.Id)
}

func TestRouteProfitControlExclusionAndTieCheapest(t *testing.T) {
	setupProfitControlServiceEnv(t)
	operation_setting.Price = 1.0

	cfg := model.DefaultProfitControlConfig()
	cfg.Enabled = true
	cfg.TargetMarginPercent = "30"
	cfg.BufferPercent = "0" // costCap = 0.7 * channelRatio
	cfg.DefaultRechargePriceCNY = "1"
	cfg.EnforceMode = model.ProfitEnforceExclude
	cfg.AllFailPolicy = model.ProfitAllFailAllowCheapest
	saveProfitGlobalConfig(t, cfg)

	ch1 := createProfitChannel(t, 101, "cheap-ok", "gpt-5,claude-opus", "1", 1000)
	ch2 := createProfitChannel(t, 102, "mid-fail-a", "gpt-5,claude-opus", "1", 1000)
	ch3 := createProfitChannel(t, 103, "mid-fail-b", "gpt-5,claude-opus", "1", 1000)
	ch4 := createProfitChannel(t, 104, "expensive-fail", "gpt-5,claude-opus", "1", 1000)
	saveManualUpstreamRatio(t, ch1, "0.5")
	saveManualUpstreamRatio(t, ch2, "0.8")
	saveManualUpstreamRatio(t, ch3, "0.8")
	saveManualUpstreamRatio(t, ch4, "0.95")

	require.NoError(t, model.SaveChannelProfitConfig(&model.ChannelProfitConfig{
		ChannelId:          ch1.Id,
		ChannelCreatedTime: ch1.CreatedTime,
		ModelPriceRatios:   `{"claude-opus":"2"}`,
	}, 0))
	InvalidateProfitControlCache()

	rows := []*model.Channel{ch1, ch2, ch3, ch4}

	// gpt-5: ch1 passes; ch2, ch3, ch4 excluded.
	kept, excluded := mustFilterByProfit(t, rows, "gpt-5")
	assert.Equal(t, 3, excluded)
	require.Len(t, kept, 1)
	assert.Equal(t, ch1.Id, kept[0].Id)

	// Retry regression: after ch1 fails (use_channel=["101"]), retry MUST NOT rescue ch2/ch3 via allow_cheapest.
	gin.SetMode(gin.TestMode)
	cRetry, _ := gin.CreateTestContext(httptest.NewRecorder())
	cRetry.Request = httptest.NewRequest(http.MethodPost, "/v1/chat/completions", nil)
	common.SetContextKey(cRetry, constant.ContextKeyTokenId, 0)
	AppendUsedChannel(cRetry, ch1.Id)
	retrySel, retryErr := SelectChannelForRequest(cRetry, "gpt-5", nil)
	assert.Nil(t, retrySel, "retry must not bypass exclude mode onto failing channels")
	require.NotNil(t, retryErr)
	assert.Equal(t, http.StatusServiceUnavailable, retryErr.StatusCode)

	// claude-opus: all 4 fail; allow_cheapest retains BOTH tied cheapest channels (ch2 & ch3, cost 0.8).
	keptOpus, excludedOpus := mustFilterByProfit(t, rows, "claude-opus")
	assert.Equal(t, 2, excludedOpus)
	require.Len(t, keptOpus, 2)
	assert.ElementsMatch(t, []int{ch2.Id, ch3.Id}, []int{keptOpus[0].Id, keptOpus[1].Id})

	// Switch all_fail_policy to block -> claude-opus excludes all 4 candidates.
	cfg.AllFailPolicy = model.ProfitAllFailBlock
	saveProfitGlobalConfig(t, cfg)
	keptBlocked, excludedBlocked := mustFilterByProfit(t, rows, "claude-opus")
	assert.Empty(t, keptBlocked)
	assert.Equal(t, 4, excludedBlocked)

	// When exchange rate is misconfigured (Price=0, USDExchangeRate=0) even with treat_as_fail + block, routing fails open.
	cfg.UnknownCostPolicy = model.ProfitUnknownCostTreatAsFail
	saveProfitGlobalConfig(t, cfg)
	operation_setting.Price = 0
	operation_setting.USDExchangeRate = 0
	keptInvalidRate, excludedInvalidRate := mustFilterByProfit(t, rows, "claude-opus")
	assert.Len(t, keptInvalidRate, 4)
	assert.Equal(t, 0, excludedInvalidRate)
	operation_setting.Price = 1.0
	operation_setting.USDExchangeRate = 7.3
	cfg.UnknownCostPolicy = model.ProfitUnknownCostPassWarn
	saveProfitGlobalConfig(t, cfg)

	// Verify SelectChannelForRequest records ProfitExcluded on admin scan and hides profit details on 503.
	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	c.Request = httptest.NewRequest(http.MethodPost, "/v1/chat/completions", nil)
	common.SetContextKey(c, constant.ContextKeyTokenId, 0)
	selected, selErr := SelectChannelForRequest(c, "gpt-5", nil)
	require.Nil(t, selErr)
	require.NotNil(t, selected)
	assert.Equal(t, ch1.Id, selected.Id)
	ReleaseRouteChannel(c)

	events := RequestPolicy(c).Events()
	require.NotEmpty(t, events)
	require.NotNil(t, events[0].Scan)
	assert.Equal(t, 3, events[0].Scan.ProfitExcluded)

	c2, _ := gin.CreateTestContext(httptest.NewRecorder())
	c2.Request = httptest.NewRequest(http.MethodPost, "/v1/chat/completions", nil)
	common.SetContextKey(c2, constant.ContextKeyTokenId, 0)
	selected2, selErr2 := SelectChannelForRequest(c2, "claude-opus", nil)
	assert.Nil(t, selected2)
	require.NotNil(t, selErr2)
	assert.Equal(t, http.StatusServiceUnavailable, selErr2.StatusCode)
	assert.NotContains(t, selErr2.Message, "profit")
	assert.NotContains(t, selErr2.Message, "margin")
}

func TestRouteProfitControlAffinityAndPinExempt(t *testing.T) {
	setupProfitControlServiceEnv(t)
	operation_setting.Price = 1.0

	cfg := model.DefaultProfitControlConfig()
	cfg.Enabled = true
	cfg.TargetMarginPercent = "30"
	cfg.BufferPercent = "0"
	cfg.DefaultRechargePriceCNY = "1"
	cfg.EnforceMode = model.ProfitEnforceExclude
	cfg.AllFailPolicy = model.ProfitAllFailBlock
	saveProfitGlobalConfig(t, cfg)

	chOK := createProfitChannel(t, 201, "ok-ch", "route-model", "1", 1000)
	chFail := createProfitChannel(t, 202, "fail-ch", "route-model", "1", 1000)
	saveManualUpstreamRatio(t, chOK, "0.4")
	saveManualUpstreamRatio(t, chFail, "0.9")

	gin.SetMode(gin.TestMode)

	// 1. Explicit token pin is exempt from profit exclusion.
	cPin, _ := gin.CreateTestContext(httptest.NewRecorder())
	cPin.Request = httptest.NewRequest(http.MethodPost, "/v1/chat/completions", nil)
	GetChannelConstraints(cPin).AddPin(dto.ChannelPin{Source: dto.PinSourceToken, ChannelId: chFail.Id})
	pinSel, pinErr := SelectChannelForRequest(cPin, "route-model", nil)
	require.Nil(t, pinErr)
	require.NotNil(t, pinSel)
	assert.Equal(t, chFail.Id, pinSel.Id)
	ReleaseRouteChannel(cPin)

	// 2. Origin task continuation pin is exempt from profit exclusion.
	cOrigin, _ := gin.CreateTestContext(httptest.NewRecorder())
	cOrigin.Request = httptest.NewRequest(http.MethodPost, "/v1/videos", nil)
	GetChannelConstraints(cOrigin).AddPin(dto.ChannelPin{Source: dto.PinSourceOriginTask, ChannelId: chFail.Id})
	originSel, originErr := SelectChannelForRequest(cOrigin, "route-model", nil)
	require.Nil(t, originErr)
	require.NotNil(t, originSel)
	assert.Equal(t, chFail.Id, originSel.Id)
	ReleaseRouteChannel(cOrigin)

	// 3. Prefer affinity pointing to profit-excluded channel falls back to chOK and clears binding;
	// strict affinity returns 503 strict_session_binding_unavailable.
	cPrefer, preferKey := enableRouteAffinity(t, "prefer", chFail.Id)
	preferSel, preferErr := SelectChannelForRequest(cPrefer, "route-model", nil)
	require.Nil(t, preferErr)
	require.NotNil(t, preferSel)
	assert.Equal(t, chOK.Id, preferSel.Id)
	_, stillBound := affinityBinding(t, preferKey)
	assert.False(t, stillBound)
	ReleaseRouteChannel(cPrefer)

	cStrict, _ := enableRouteAffinity(t, "strict", chFail.Id)
	strictSel, strictErr := SelectChannelForRequest(cStrict, "route-model", nil)
	assert.Nil(t, strictSel)
	require.NotNil(t, strictErr)
	assert.Equal(t, http.StatusServiceUnavailable, strictErr.StatusCode)
	assert.Equal(t, "strict_session_binding_unavailable", strictErr.Message)
}

func TestProfitControlSnapshotConcurrentReadAndInvalidation(t *testing.T) {
	setupProfitControlServiceEnv(t)
	operation_setting.Price = 1.0

	cfg := model.DefaultProfitControlConfig()
	cfg.Enabled = true
	cfg.TargetMarginPercent = "30"
	cfg.BufferPercent = "0"
	cfg.DefaultRechargePriceCNY = "1"
	cfg.EnforceMode = model.ProfitEnforceExclude
	saveProfitGlobalConfig(t, cfg)

	ch1 := createProfitChannel(t, 301, "conc-1", "gpt-5", "1", 1000)
	ch2 := createProfitChannel(t, 302, "conc-2", "gpt-5", "1", 1000)
	saveManualUpstreamRatio(t, ch1, "0.4")
	saveManualUpstreamRatio(t, ch2, "0.9")
	rows := []*model.Channel{ch1, ch2}

	// Simulate an older inputs snapshot (seq < current) stored before invalidation:
	// the next read must detect seq mismatch and reload fresh DB cost immediately.
	oldSnap, err := loadProfitControlInputs(false)
	require.NoError(t, err)
	require.NoError(t, model.SaveChannelProfitConfig(&model.ChannelProfitConfig{
		ChannelId:          ch2.Id,
		ChannelCreatedTime: ch2.CreatedTime,
		Exempt:             true,
	}, 0))
	InvalidateProfitControlCache()
	// Even if a stale loader tried to store oldSnap after invalidation, seq mismatch forces fresh reload.
	profitInputsPtr.Store(&oldSnap)
	keptAfterStaleStore, _ := mustFilterByProfit(t, rows, "gpt-5")
	assert.Len(t, keptAfterStaleStore, 2, "stale input snapshot with older seq must never be reused under newer seq")

	// Reset ch2 exempt back to false and stress concurrent reads + invalidations.
	require.NoError(t, model.SaveChannelProfitConfig(&model.ChannelProfitConfig{
		ChannelId:          ch2.Id,
		ChannelCreatedTime: ch2.CreatedTime,
		Exempt:             false,
	}, 1))
	InvalidateProfitControlCache()

	var wg sync.WaitGroup
	for range 8 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for range 40 {
				kept, _ := mustFilterByProfit(t, rows, "gpt-5")
				assert.Len(t, kept, 1)
			}
		}()
	}
	wg.Add(1)
	go func() {
		defer wg.Done()
		for range 20 {
			InvalidateProfitControlCache()
		}
	}()
	wg.Wait()
}

func TestRouteProfitControlUnknownCostsBlockAllowCheapest(t *testing.T) {
	setupProfitControlServiceEnv(t)
	operation_setting.Price = 1
	cfg := model.DefaultProfitControlConfig()
	cfg.Enabled = true
	cfg.EnforceMode = model.ProfitEnforceExclude
	cfg.UnknownCostPolicy = model.ProfitUnknownCostTreatAsFail
	cfg.AllFailPolicy = model.ProfitAllFailAllowCheapest
	saveProfitGlobalConfig(t, cfg)
	a := createProfitChannel(t, 407, "unknown-a", "gpt-5", "1", 1000)
	b := createProfitChannel(t, 408, "unknown-b", "gpt-5", "1", 1000)
	rows := []*model.Channel{a, b}
	kept, excluded := mustFilterByProfit(t, rows, "gpt-5")
	require.Empty(t, kept)
	require.Equal(t, 2, excluded)
	selected, failure := SelectChannelForRequest(routeTestContext(t), "gpt-5", nil)
	require.Nil(t, selected)
	require.NotNil(t, failure)
	require.Equal(t, http.StatusServiceUnavailable, failure.StatusCode)
	require.True(t, failure.NoAvailableChannel)

	saveManualUpstreamRatio(t, b, "0.9")
	kept, excluded = mustFilterByProfit(t, rows, "gpt-5")
	require.Equal(t, []*model.Channel{b}, kept)
	require.Equal(t, 1, excluded)
	cfg.UnknownCostPolicy = model.ProfitUnknownCostPassWarn
	saveProfitGlobalConfig(t, cfg)
	kept, excluded = mustFilterByProfit(t, rows, "gpt-5")
	require.Equal(t, []*model.Channel{a}, kept)
	require.Equal(t, 1, excluded)
}

func TestProfitControlOutageRejectsChangedChannels(t *testing.T) {
	setupProfitControlServiceEnv(t)
	operation_setting.Price = 1
	cfg := model.DefaultProfitControlConfig()
	cfg.Enabled = true
	cfg.EnforceMode = model.ProfitEnforceExclude
	cfg.AllFailPolicy = model.ProfitAllFailBlock
	saveProfitGlobalConfig(t, cfg)
	ch := createProfitChannel(t, 409, "stable", "gpt-5", "1", 1000)
	saveManualUpstreamRatio(t, ch, "0.1")
	rows := []*model.Channel{ch}
	kept, _ := mustFilterByProfit(t, rows, "gpt-5")
	require.Equal(t, rows, kept)

	model.ResetProfitControlSettingsCache()
	require.NoError(t, model.DB.Migrator().DropTable(&model.ProfitControlConfigVersion{}))
	for _, changed := range []*model.Channel{
		{Id: ch.Id + 1, CreatedTime: ch.CreatedTime, ChannelRatio: "1"},
		{Id: ch.Id, CreatedTime: ch.CreatedTime + 1, ChannelRatio: "1"},
		{Id: ch.Id, CreatedTime: ch.CreatedTime, ChannelRatio: "0.1"},
	} {
		kept, excluded := mustFilterByProfit(t, []*model.Channel{ch, changed}, "gpt-5")
		require.Equal(t, rows, kept)
		require.Equal(t, 1, excluded)
		unavailable, _, err := FilterRouteCandidatesByProfit([]*model.Channel{changed}, "gpt-5")
		require.ErrorIs(t, err, errProfitControlUnavailable)
		require.Empty(t, unavailable)
	}
}

func TestProfitControlUnknownCostWarnings(t *testing.T) {
	setupProfitControlServiceEnv(t)
	var output bytes.Buffer
	common.LogWriterMu.Lock()
	old := gin.DefaultWriter
	gin.DefaultWriter = &output
	common.LogWriterMu.Unlock()
	t.Cleanup(func() { common.LogWriterMu.Lock(); gin.DefaultWriter = old; common.LogWriterMu.Unlock() })
	cfg := model.DefaultProfitControlConfig()
	cfg.UnknownCostPolicy = model.ProfitUnknownCostPassWarn
	ch := createProfitChannel(t, 71231, "warn", "gpt-5", "1", 1000)
	saveManualUpstreamRatio(t, ch, "0.2")
	rec := model.ChannelProfitConfig{ChannelId: ch.Id, ChannelCreatedTime: ch.CreatedTime, ModelPriceRatios: "null", RechargePriceCNY: "1"}
	require.NoError(t, model.DB.Create(&rec).Error)
	check := func() { kept, _ := mustFilterByProfit(t, []*model.Channel{ch}, "gpt-5"); require.Len(t, kept, 1) }
	cfg.Enabled = false
	saveProfitGlobalConfig(t, cfg)
	check()
	require.NotContains(t, output.String(), "profit control:")
	cfg.Enabled = true
	saveProfitGlobalConfig(t, cfg)
	for _, bad := range []string{"null", "{", `{"a":"0"}`, `{"a":"1", " a":"2"}`, `{"a":3}`, `{"a":"1","a":"2"}`, `{"a":"1","\u0061":"2"}`, `{} {}`, `{"a":null}`} {
		require.NoError(t, model.DB.Model(&rec).Update("model_price_ratios", bad).Error)
		InvalidateProfitControlCache()
		v, err := GetProfitMatrix(true)
		require.NoError(t, err)
		require.Len(t, v.Channels, 1)
		require.Equal(t, "invalid_model_price_ratios", v.Channels[0].Basis.UnknownReason, bad)
		require.Empty(t, v.Channels[0].MinSafeFactor)
		require.Empty(t, v.Channels[0].WorstCostCNY)
		check()
	}
	require.Equal(t, 1, strings.Count(output.String(), "invalid_model_price_ratios"))
	require.NotContains(t, output.String(), "CNY/$1")
	operation_setting.Price, operation_setting.USDExchangeRate = 0, 0
	check()
	check()
	require.Equal(t, 1, strings.Count(output.String(), "exchange_rate_unavailable"))
	require.NoError(t, model.DB.Model(&rec).Update("exempt", true).Error)
	InvalidateProfitControlCache()
	output.Reset()
	mustFilterByProfit(t, []*model.Channel{ch}, "other")
	require.NotContains(t, output.String(), "profit control:")
}

func TestProfitControlMalformedStoredDetail(t *testing.T) {
	setupProfitControlServiceEnv(t)
	cfg := model.DefaultProfitControlConfig()
	cfg.Enabled = true
	cfg.Sub2APIPeakPolicy = model.ProfitSub2APIPeakEffective
	cfg.DefaultRechargePriceCNY = "1"
	saveProfitGlobalConfig(t, cfg)
	ch := createProfitChannel(t, 57, "detail", "gpt-5", "1", 1000)
	rec := &model.ChannelUpstreamRatio{ChannelId: ch.Id, ChannelCreatedTime: ch.CreatedTime, Source: model.UpstreamRatioSourceSub2API, Mode: model.UpstreamRatioModeAuto, Ratio: "0.5", CredentialFP: upstreamRatioFingerprint(ch), FreshUntil: time.Now().Unix() + 100}
	settings, err := model.CurrentProfitControlSettings()
	require.NoError(t, err)
	for _, detail := range []string{"{}", "", "[", `{"group_rate_multiplier":0.5,"resolved_rate_multiplier":0.5,"observed_at":1}`, `{"group_rate_multiplier":0,"resolved_rate_multiplier":0,"observed_at":1,"peak_rate_enabled":false}`} {
		rec.Detail = detail
		basis := resolveChannelUpstreamCostBasis(ch, nil, rec, nil, nil, settings, time.Now())
		require.False(t, basis.Known, detail)
		require.Empty(t, buildUpstreamRatioView(ch, rec, false, time.Now()).EffectiveRatio)
	}
}

func TestProfitControlExactExpiry(t *testing.T) {
	setupProfitControlServiceEnv(t)
	operation_setting.Price = 1
	cfg := model.DefaultProfitControlConfig()
	cfg.Enabled = true
	cfg.DefaultRechargePriceCNY = "1"
	saveProfitGlobalConfig(t, cfg)
	ch := createProfitChannel(t, 101, "expiry", "gpt-5", "1", 1000)
	now := time.Now().Truncate(time.Minute).Add(5 * time.Second)
	rec := &model.ChannelUpstreamRatio{ChannelId: ch.Id, ChannelCreatedTime: ch.CreatedTime, Source: model.UpstreamRatioSourceNewAPI, Mode: model.UpstreamRatioModeAuto, Status: model.UpstreamRatioStatusOK, Ratio: "0.5", CredentialFP: upstreamRatioFingerprint(ch), ObservedAt: now.Unix(), ReceivedAt: now.Unix(), FreshUntil: now.Unix() + 5}
	require.NoError(t, model.SaveChannelUpstreamRatio(rec, 0, nil))
	InvalidateProfitControlCache()
	first := getOrRebuildProfitRoutingSnapshot(now, nil)
	require.NotNil(t, first)
	require.True(t, first.channels[ch.Id].baseKnown)
	require.Equal(t, rec.FreshUntil+1, first.validUntil)
	require.Same(t, first, getOrRebuildProfitRoutingSnapshot(now.Add(5*time.Second), nil))
	require.False(t, getOrRebuildProfitRoutingSnapshot(now.Add(6*time.Second), nil).channels[ch.Id].baseKnown)
	rec.FreshUntil += 10
	require.NoError(t, model.SaveChannelUpstreamRatio(rec, rec.Version, nil))
	InvalidateProfitControlCache()
	renewed := getOrRebuildProfitRoutingSnapshot(now.Add(6*time.Second), nil)
	require.True(t, renewed.channels[ch.Id].baseKnown)
	require.NoError(t, model.DB.Migrator().DropTable(&model.ChannelUpstreamRatio{}))
	InvalidateProfitControlCache()
	failed := getOrRebuildProfitRoutingSnapshot(now.Add(16*time.Second), nil)
	require.NotNil(t, failed)
	require.False(t, failed.channels[ch.Id].baseKnown)
}
