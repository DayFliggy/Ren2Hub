package model

import (
	"path/filepath"
	"testing"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/glebarez/sqlite"
	"github.com/shopspring/decimal"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

func setupProfitControlModelDB(t *testing.T) {
	t.Helper()
	prevDB, prevType := DB, common.MainDatabaseType()
	db, err := gorm.Open(sqlite.Open(filepath.Join(t.TempDir(), "profit-model.db")), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	require.NoError(t, err)
	sqlDB, err := db.DB()
	require.NoError(t, err)
	sqlDB.SetMaxOpenConns(1)
	require.NoError(t, db.AutoMigrate(&Channel{}, &ProfitControlConfigVersion{}, &ChannelProfitConfig{}, &UpstreamAccount{}))
	DB = db
	common.SetMainDatabaseType(common.DatabaseTypeSQLite)
	ResetProfitControlSettingsCache()
	t.Cleanup(func() {
		ResetProfitControlSettingsCache()
		DB = prevDB
		common.SetMainDatabaseType(prevType)
		_ = sqlDB.Close()
	})
}

func TestProfitControlConfigValidationAndVersioning(t *testing.T) {
	setupProfitControlModelDB(t)

	// Empty table returns version 0 defaults.
	settings, err := CurrentProfitControlSettings()
	require.NoError(t, err)
	assert.EqualValues(t, 0, settings.Version)
	assert.False(t, settings.Config.Enabled)
	assert.Equal(t, ProfitBonusModeAutoCap, settings.Config.BonusMode)
	assert.Equal(t, ProfitSub2APIPeakEffective, settings.Config.Sub2APIPeakPolicy)

	// CostShare additive vs multiplicative and floor at 0.
	assert.True(t, settings.CostShare(decimal.NewFromInt(30), decimal.NewFromInt(5)).Equal(decimal.RequireFromString("0.65")))
	assert.True(t, settings.CostShare(decimal.NewFromInt(80), decimal.NewFromInt(30)).Equal(decimal.Zero))
	mulCfg := DefaultProfitControlConfig()
	mulCfg.MarginCompose = ProfitMarginComposeMultiplicative
	mulSettings, err := BuildProfitControlSettings(mulCfg)
	require.NoError(t, err)
	assert.True(t, mulSettings.CostShare(decimal.NewFromInt(60), decimal.NewFromInt(10)).Equal(decimal.RequireFromString("0.36")))

	// Reject unknown fields, trailing JSON, bad schema, bad ranges, bad enums.
	invalidPayloads := []struct {
		name string
		body string
		want error
	}{
		{"unknown field", `{"schema_version":1,"unknown":true}`, ErrProfitControlInvalidConfig},
		{"trailing json", `{"schema_version":1}{} `, ErrProfitControlInvalidConfig},
		{"wrong schema", `{"schema_version":2}`, ErrProfitControlSchemaUnsupported},
		{"negative fee", `{"schema_version":1,"enabled":true,"payment_fee_percent":"-1","bonus_mode":"auto_cap","manual_bonus_percent":"0","affiliate_cost_percent":"0","default_recharge_price_cny":"1","target_margin_percent":"30","buffer_percent":"5","margin_compose":"additive","enforce_mode":"display","all_fail_policy":"allow_cheapest","unknown_cost_policy":"pass_warn","sub2api_peak_policy":"effective"}`, ErrProfitControlInvalidConfig},
		{"fee > 100", `{"schema_version":1,"enabled":true,"payment_fee_percent":"100.01","bonus_mode":"auto_cap","manual_bonus_percent":"0","affiliate_cost_percent":"0","default_recharge_price_cny":"1","target_margin_percent":"30","buffer_percent":"5","margin_compose":"additive","enforce_mode":"display","all_fail_policy":"allow_cheapest","unknown_cost_policy":"pass_warn","sub2api_peak_policy":"effective"}`, ErrProfitControlInvalidConfig},
		{"bad peak policy", `{"schema_version":1,"enabled":true,"payment_fee_percent":"1.5","bonus_mode":"auto_cap","manual_bonus_percent":"0","affiliate_cost_percent":"0","default_recharge_price_cny":"1","target_margin_percent":"30","buffer_percent":"5","margin_compose":"additive","enforce_mode":"display","all_fail_policy":"allow_cheapest","unknown_cost_policy":"pass_warn","sub2api_peak_policy":"peak"}`, ErrProfitControlInvalidConfig},
	}
	for _, tc := range invalidPayloads {
		t.Run(tc.name, func(t *testing.T) {
			_, err := ParseProfitControlConfig([]byte(tc.body))
			assert.ErrorIs(t, err, tc.want)
		})
	}

	// CAS save and version conflict.
	doc := `{"schema_version":1,"enabled":true,"payment_fee_percent":"1.80","bonus_mode":"manual","manual_bonus_percent":"4.5","affiliate_cost_percent":"2","default_recharge_price_cny":"0.600","target_margin_percent":"35","buffer_percent":"5","margin_compose":"additive","enforce_mode":"exclude","all_fail_policy":"block","unknown_cost_policy":"treat_as_fail","sub2api_peak_policy":"resolved"}`
	now := time.Unix(1_800_000_000, 0)
	saved, err := SaveProfitControlConfig([]byte(doc), 0, 1, now)
	require.NoError(t, err)
	assert.EqualValues(t, 1, saved.Version)
	assert.Equal(t, "1.8", saved.Config.PaymentFeePercent)
	assert.Equal(t, "0.6", saved.Config.DefaultRechargePriceCNY)

	_, err = SaveProfitControlConfig([]byte(doc), 0, 1, now)
	assert.ErrorIs(t, err, ErrProfitControlVersionConflict)

	ResetProfitControlSettingsCache()
	reloaded, err := CurrentProfitControlSettings()
	require.NoError(t, err)
	assert.EqualValues(t, 1, reloaded.Version)
	assert.True(t, reloaded.Config.Enabled)
	assert.Equal(t, ProfitSub2APIPeakResolved, reloaded.Config.Sub2APIPeakPolicy)
}

func TestChannelProfitConfigValidationAndGeneration(t *testing.T) {
	setupProfitControlModelDB(t)

	ch := &Channel{Id: 10, Name: "ch-10", Key: "sk-test", Models: "gpt-5,claude-opus", CreatedTime: 1000, ChannelRatio: "1"}
	require.NoError(t, DB.Create(ch).Error)

	// Invalid inputs rejected.
	badCases := []ChannelProfitConfig{
		{ChannelId: 10, RechargePriceCNY: "0"},
		{ChannelId: 10, RechargePriceCNY: "-1"},
		{ChannelId: 10, FallbackUpstreamRatio: "0"},
		{ChannelId: 10, FallbackUpstreamRatio: "1001"},
		{ChannelId: 10, TargetMarginPercent: "101"},
		{ChannelId: 10, EnforceMode: "invalid"},
		{ChannelId: 10, AllFailPolicy: "invalid"},
		{ChannelId: 10, ModelPriceRatios: `{" gpt-5 ":"1.5","gpt-5":"2"}`},
		{ChannelId: 10, ModelPriceRatios: `{"gpt-5":"0"}`},
	}
	for i := range badCases {
		err := badCases[i].Validate()
		assert.ErrorIs(t, err, ErrChannelProfitInvalid, "case %d", i)
	}

	// Valid save normalizes keys & values and enforces CAS + generation isolation.
	rec := &ChannelProfitConfig{
		ChannelId:             10,
		ChannelCreatedTime:    1000,
		RechargePriceCNY:      "0.550",
		FallbackUpstreamRatio: "0.20",
		ModelPriceRatios:      `{" claude-opus ":"1.50"}`,
		TargetMarginPercent:   "0",
		EnforceMode:           ProfitEnforceExclude,
		UpdatedAt:             2000,
		UpdatedBy:             1,
	}
	require.NoError(t, SaveChannelProfitConfig(rec, 0))
	assert.EqualValues(t, 1, rec.Version)
	assert.Equal(t, "0.55", rec.RechargePriceCNY)
	assert.Equal(t, "0.2", rec.FallbackUpstreamRatio)
	assert.Equal(t, "0", rec.TargetMarginPercent)
	ratios, err := rec.ParseModelPriceRatios()
	require.NoError(t, err)
	assert.Equal(t, map[string]decimal.Decimal{"claude-opus": decimal.RequireFromString("1.5")}, ratios)

	// Stale version rejected.
	require.ErrorIs(t, SaveChannelProfitConfig(rec, 0), ErrChannelProfitConflict)

	// Channel recreated with same ID and new CreatedTime: old record no longer BelongsTo,
	// stale generation write is rejected, version 0 replaces cleanly.
	require.NoError(t, DB.Model(&Channel{}).Where("id = ?", 10).Update("created_time", 2000).Error)
	stored, err := GetChannelProfitConfig(10)
	require.NoError(t, err)
	assert.False(t, stored.BelongsTo(&Channel{Id: 10, CreatedTime: 2000}))

	inflightOld := &ChannelProfitConfig{ChannelId: 10, ChannelCreatedTime: 1000, RechargePriceCNY: "0.9"}
	require.ErrorIs(t, SaveChannelProfitConfig(inflightOld, 1), ErrChannelProfitConflict)

	replacement := &ChannelProfitConfig{ChannelId: 10, ChannelCreatedTime: 2000, RechargePriceCNY: "0.7"}
	require.NoError(t, SaveChannelProfitConfig(replacement, 0))
	assert.EqualValues(t, 1, replacement.Version)
	stored, err = GetChannelProfitConfig(10)
	require.NoError(t, err)
	assert.Equal(t, "0.7", stored.RechargePriceCNY)

	// Orphan cleanup removes records for deleted channels.
	require.NoError(t, DB.Delete(&Channel{}, 10).Error)
	removed, err := DeleteOrphanChannelProfitConfigs()
	require.NoError(t, err)
	assert.EqualValues(t, 1, removed)
	gone, err := GetChannelProfitConfig(10)
	require.NoError(t, err)
	assert.Nil(t, gone)
}
