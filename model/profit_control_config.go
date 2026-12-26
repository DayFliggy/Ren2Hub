package model

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"regexp"
	"sync"
	"sync/atomic"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/shopspring/decimal"
	"gorm.io/gorm"
	gormlogger "gorm.io/gorm/logger"
)

// Profit control global configuration lives in its own append-only versioned table,
// mirroring topup_bonus_configs so updates are atomic and strictly validated.

const (
	ProfitBonusModeAutoCap = "auto_cap"
	ProfitBonusModeManual  = "manual"

	ProfitMarginComposeAdditive       = "additive"
	ProfitMarginComposeMultiplicative = "multiplicative"

	ProfitEnforceDisplay = "display"
	ProfitEnforceWarn    = "warn"
	ProfitEnforceExclude = "exclude"

	ProfitAllFailAllowCheapest = "allow_cheapest"
	ProfitAllFailBlock         = "block"

	ProfitUnknownCostPassWarn    = "pass_warn"
	ProfitUnknownCostTreatAsFail = "treat_as_fail"

	ProfitSub2APIPeakEffective = "effective"
	ProfitSub2APIPeakResolved  = "resolved"

	profitControlSchemaVersion = 1
)

var (
	ErrProfitControlInvalidConfig     = errors.New("profit_control_invalid_config")
	ErrProfitControlSchemaUnsupported = errors.New("profit_control_schema_unsupported")
	ErrProfitControlVersionConflict   = errors.New("profit_control_version_conflict")
)

var (
	profitPercentPattern = regexp.MustCompile(`^(0|[1-9][0-9]*)(\.[0-9]{1,4})?$`)
	profitPricePattern   = regexp.MustCompile(`^(0|[1-9][0-9]*)(\.[0-9]{1,6})?$`)
	profitMaxPercent     = decimal.NewFromInt(100)
	profitMaxPriceCNY    = decimal.NewFromInt(1000)
)

// ProfitControlConfig is the editable global profit-control document.
// All numeric rates and prices are decimal strings so JSON numbers never round through float64.
// Site charge price (CNY per $1 list usage) is automatically read from native Price (falling back to USDExchangeRate).
type ProfitControlConfig struct {
	SchemaVersion           int    `json:"schema_version"`
	Enabled                 bool   `json:"enabled"`
	PaymentFeePercent       string `json:"payment_fee_percent"`
	BonusMode               string `json:"bonus_mode"`
	ManualBonusPercent      string `json:"manual_bonus_percent"`
	AffiliateCostPercent    string `json:"affiliate_cost_percent"`
	DefaultRechargePriceCNY string `json:"default_recharge_price_cny"`
	TargetMarginPercent     string `json:"target_margin_percent"`
	BufferPercent           string `json:"buffer_percent"`
	MarginCompose           string `json:"margin_compose"`
	EnforceMode             string `json:"enforce_mode"`
	AllFailPolicy           string `json:"all_fail_policy"`
	UnknownCostPolicy       string `json:"unknown_cost_policy"`
	Sub2APIPeakPolicy       string `json:"sub2api_peak_policy"`
}

// ProfitControlSettings is one validated, immutable global profit-control snapshot.
type ProfitControlSettings struct {
	Version                 int64
	CreatedAt               int64
	CreatedBy               int
	Config                  ProfitControlConfig
	PaymentFeePercent       decimal.Decimal
	ManualBonusPercent      decimal.Decimal
	AffiliateCostPercent    decimal.Decimal
	DefaultRechargePriceCNY decimal.Decimal
	TargetMarginPercent     decimal.Decimal
	BufferPercent           decimal.Decimal
}

// DefaultProfitControlConfig is version 0, used before any configuration is saved.
func DefaultProfitControlConfig() ProfitControlConfig {
	return ProfitControlConfig{
		SchemaVersion:           profitControlSchemaVersion,
		Enabled:                 false,
		PaymentFeePercent:       "0",
		BonusMode:               ProfitBonusModeAutoCap,
		ManualBonusPercent:      "0",
		AffiliateCostPercent:    "0",
		DefaultRechargePriceCNY: "1",
		TargetMarginPercent:     "30",
		BufferPercent:           "5",
		MarginCompose:           ProfitMarginComposeAdditive,
		EnforceMode:             ProfitEnforceDisplay,
		AllFailPolicy:           ProfitAllFailAllowCheapest,
		UnknownCostPolicy:       ProfitUnknownCostPassWarn,
		Sub2APIPeakPolicy:       ProfitSub2APIPeakEffective,
	}
}

func profitControlInvalid(format string, args ...any) error {
	return fmt.Errorf("%w: %s", ErrProfitControlInvalidConfig, fmt.Sprintf(format, args...))
}

func parseProfitPercent(field, value string) (decimal.Decimal, error) {
	if !profitPercentPattern.MatchString(value) {
		return decimal.Zero, profitControlInvalid("%s must be a decimal string with at most 4 fraction digits", field)
	}
	parsed := decimal.RequireFromString(value)
	if parsed.IsNegative() || parsed.GreaterThan(profitMaxPercent) {
		return decimal.Zero, profitControlInvalid("%s must be between 0 and 100", field)
	}
	return parsed, nil
}

func parseProfitPriceCNY(field, value string) (decimal.Decimal, error) {
	if !profitPricePattern.MatchString(value) {
		return decimal.Zero, profitControlInvalid("%s must be a decimal string with at most 6 fraction digits", field)
	}
	parsed := decimal.RequireFromString(value)
	if parsed.IsNegative() || parsed.GreaterThan(profitMaxPriceCNY) {
		return decimal.Zero, profitControlInvalid("%s must be between 0 and 1000", field)
	}
	return parsed, nil
}

// ParseProfitControlConfig strictly decodes and validates a global profit-control JSON document.
func ParseProfitControlConfig(data []byte) (*ProfitControlSettings, error) {
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	var config ProfitControlConfig
	if err := decoder.Decode(&config); err != nil {
		return nil, fmt.Errorf("%w: %v", ErrProfitControlInvalidConfig, err)
	}
	if err := decoder.Decode(&struct{}{}); !errors.Is(err, io.EOF) {
		return nil, fmt.Errorf("%w: expected a single JSON object", ErrProfitControlInvalidConfig)
	}
	return BuildProfitControlSettings(config)
}

// BuildProfitControlSettings validates a decoded document and canonicalizes decimal strings.
func BuildProfitControlSettings(config ProfitControlConfig) (*ProfitControlSettings, error) {
	if config.SchemaVersion != profitControlSchemaVersion {
		return nil, fmt.Errorf("%w: schema_version %d", ErrProfitControlSchemaUnsupported, config.SchemaVersion)
	}
	paymentFee, err := parseProfitPercent("payment_fee_percent", config.PaymentFeePercent)
	if err != nil {
		return nil, err
	}
	switch config.BonusMode {
	case ProfitBonusModeAutoCap, ProfitBonusModeManual:
	default:
		return nil, profitControlInvalid("bonus_mode must be auto_cap or manual")
	}
	manualBonus, err := parseProfitPercent("manual_bonus_percent", config.ManualBonusPercent)
	if err != nil {
		return nil, err
	}
	affiliateCost, err := parseProfitPercent("affiliate_cost_percent", config.AffiliateCostPercent)
	if err != nil {
		return nil, err
	}
	defaultRecharge, err := parseProfitPriceCNY("default_recharge_price_cny", config.DefaultRechargePriceCNY)
	if err != nil {
		return nil, err
	}
	targetMargin, err := parseProfitPercent("target_margin_percent", config.TargetMarginPercent)
	if err != nil {
		return nil, err
	}
	buffer, err := parseProfitPercent("buffer_percent", config.BufferPercent)
	if err != nil {
		return nil, err
	}
	switch config.MarginCompose {
	case ProfitMarginComposeAdditive, ProfitMarginComposeMultiplicative:
	default:
		return nil, profitControlInvalid("margin_compose must be additive or multiplicative")
	}
	switch config.EnforceMode {
	case ProfitEnforceDisplay, ProfitEnforceWarn, ProfitEnforceExclude:
	default:
		return nil, profitControlInvalid("enforce_mode must be display, warn or exclude")
	}
	switch config.AllFailPolicy {
	case ProfitAllFailAllowCheapest, ProfitAllFailBlock:
	default:
		return nil, profitControlInvalid("all_fail_policy must be allow_cheapest or block")
	}
	switch config.UnknownCostPolicy {
	case ProfitUnknownCostPassWarn, ProfitUnknownCostTreatAsFail:
	default:
		return nil, profitControlInvalid("unknown_cost_policy must be pass_warn or treat_as_fail")
	}
	switch config.Sub2APIPeakPolicy {
	case ProfitSub2APIPeakEffective, ProfitSub2APIPeakResolved:
	default:
		return nil, profitControlInvalid("sub2api_peak_policy must be effective or resolved")
	}

	config.PaymentFeePercent = paymentFee.String()
	config.ManualBonusPercent = manualBonus.String()
	config.AffiliateCostPercent = affiliateCost.String()
	config.DefaultRechargePriceCNY = defaultRecharge.String()
	config.TargetMarginPercent = targetMargin.String()
	config.BufferPercent = buffer.String()

	return &ProfitControlSettings{
		Config:                  config,
		PaymentFeePercent:       paymentFee,
		ManualBonusPercent:      manualBonus,
		AffiliateCostPercent:    affiliateCost,
		DefaultRechargePriceCNY: defaultRecharge,
		TargetMarginPercent:     targetMargin,
		BufferPercent:           buffer,
	}, nil
}

// CostShare computes k, the maximum share of net revenue a channel may cost.
func (s *ProfitControlSettings) CostShare(targetMarginPercent, bufferPercent decimal.Decimal) decimal.Decimal {
	hundred := decimal.NewFromInt(100)
	m := targetMarginPercent.Div(hundred)
	b := bufferPercent.Div(hundred)
	one := decimal.NewFromInt(1)
	var k decimal.Decimal
	if s.Config.MarginCompose == ProfitMarginComposeMultiplicative {
		k = one.Sub(m).Mul(one.Sub(b))
	} else {
		k = one.Sub(m).Sub(b)
	}
	if k.IsNegative() {
		return decimal.Zero
	}
	return k
}

// ProfitControlConfigVersion is one saved version in profit_control_configs.
type ProfitControlConfigVersion struct {
	Version   int64  `gorm:"column:version;primaryKey;autoIncrement:false"`
	Config    string `gorm:"column:config;type:text;not null"`
	CreatedBy int    `gorm:"column:created_by;not null"`
	CreatedAt int64  `gorm:"column:created_at;not null"`
}

func (ProfitControlConfigVersion) TableName() string {
	return "profit_control_configs"
}

var (
	profitControlSettings      atomic.Pointer[ProfitControlSettings]
	profitControlSettingsMutex sync.Mutex
)

// ResetProfitControlSettingsCache clears the cached settings (for tests or DB swaps).
func ResetProfitControlSettingsCache() {
	profitControlSettings.Store(nil)
}

// CurrentProfitControlSettings returns the cached global profit-control settings, loading once from DB.
func CurrentProfitControlSettings() (*ProfitControlSettings, error) {
	if settings := profitControlSettings.Load(); settings != nil {
		return settings, nil
	}
	profitControlSettingsMutex.Lock()
	defer profitControlSettingsMutex.Unlock()
	if settings := profitControlSettings.Load(); settings != nil {
		return settings, nil
	}
	settings, err := loadProfitControlSettings(DB)
	if err != nil {
		return nil, err
	}
	profitControlSettings.Store(settings)
	return settings, nil
}

func loadProfitControlSettings(db *gorm.DB) (*ProfitControlSettings, error) {
	if db == nil {
		return nil, errors.New("load profit control config: database is not initialized")
	}
	var rows []ProfitControlConfigVersion
	if err := db.Session(&gorm.Session{Logger: gormlogger.Discard}).Order("version DESC").Limit(1).Find(&rows).Error; err != nil {
		return nil, fmt.Errorf("load profit control config: %w", err)
	}
	if len(rows) == 0 {
		return BuildProfitControlSettings(DefaultProfitControlConfig())
	}
	settings, err := ParseProfitControlConfig([]byte(rows[0].Config))
	if err != nil {
		return nil, fmt.Errorf("stored profit control config version %d: %w", rows[0].Version, err)
	}
	settings.Version, settings.CreatedAt, settings.CreatedBy = rows[0].Version, rows[0].CreatedAt, rows[0].CreatedBy
	return settings, nil
}

// SaveProfitControlConfig validates and stores a new version using expectedVersion CAS.
func SaveProfitControlConfig(data []byte, expectedVersion int64, operatorID int, now time.Time) (*ProfitControlSettings, error) {
	settings, err := ParseProfitControlConfig(data)
	if err != nil {
		return nil, err
	}
	encoded, err := common.Marshal(settings.Config)
	if err != nil {
		return nil, err
	}
	profitControlSettingsMutex.Lock()
	defer profitControlSettingsMutex.Unlock()
	settings.Version, settings.CreatedAt, settings.CreatedBy = expectedVersion+1, now.Unix(), operatorID
	err = fencedTransaction(DB, func(tx *gorm.DB) error {
		var current int64
		if err := tx.Model(&ProfitControlConfigVersion{}).Select("COALESCE(MAX(version), 0)").Scan(&current).Error; err != nil {
			return err
		}
		if current != expectedVersion {
			return ErrProfitControlVersionConflict
		}
		return tx.Create(&ProfitControlConfigVersion{
			Version: settings.Version, Config: string(encoded), CreatedBy: operatorID, CreatedAt: settings.CreatedAt,
		}).Error
	})
	if err != nil {
		return nil, err
	}
	profitControlSettings.Store(settings)
	return settings, nil
}
