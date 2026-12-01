package model

import (
	"errors"
	"fmt"
	"strings"

	"github.com/QuantumNous/new-api/common"
	"github.com/shopspring/decimal"
	"gorm.io/gorm"
)

var (
	ErrChannelProfitInvalid  = errors.New("channel_profit_invalid")
	ErrChannelProfitConflict = errors.New("channel_profit_conflict")
)

const (
	maxChannelProfitModelRatios = 256
	maxChannelProfitModelLen    = 255
)

// ChannelProfitConfig stores per-channel purchase cost parameters and margin overrides
// outside the channels row so channel edits never race profit configuration writes.
// Generation isolation (ChannelCreatedTime) and CAS Version mirror ChannelUpstreamRatio.
type ChannelProfitConfig struct {
	ChannelId             int    `json:"channel_id" gorm:"primaryKey;autoIncrement:false"`
	ChannelCreatedTime    int64  `json:"-" gorm:"column:channel_created_time;bigint;not null;default:0"`
	Version               int64  `json:"version" gorm:"not null;default:0"`
	RechargePriceCNY      string `json:"recharge_price_cny" gorm:"column:recharge_price_cny;type:varchar(64);not null;default:''"`
	FallbackUpstreamRatio string `json:"fallback_upstream_ratio" gorm:"column:fallback_upstream_ratio;type:varchar(64);not null;default:''"`
	ModelPriceRatios      string `json:"model_price_ratios" gorm:"column:model_price_ratios;type:text"`
	Exempt                bool   `json:"exempt" gorm:"not null;default:false"`
	TargetMarginPercent   string `json:"target_margin_percent" gorm:"column:target_margin_percent;type:varchar(32);not null;default:''"`
	BufferPercent         string `json:"buffer_percent" gorm:"column:buffer_percent;type:varchar(32);not null;default:''"`
	EnforceMode           string `json:"enforce_mode" gorm:"column:enforce_mode;type:varchar(16);not null;default:''"`
	AllFailPolicy         string `json:"all_fail_policy" gorm:"column:all_fail_policy;type:varchar(32);not null;default:''"`
	UpdatedAt             int64  `json:"updated_at" gorm:"bigint;not null;default:0"`
	UpdatedBy             int    `json:"updated_by" gorm:"not null;default:0"`
}

func (ChannelProfitConfig) TableName() string {
	return "channel_profit_configs"
}

// BelongsTo reports whether this record belongs to the current generation of channel.
func (c *ChannelProfitConfig) BelongsTo(channel *Channel) bool {
	return c != nil && channel != nil && c.ChannelId == channel.Id && c.ChannelCreatedTime == channel.CreatedTime
}

// ParseModelPriceRatios returns the parsed per-model "upstream list price / our list price" ratios.
func (c *ChannelProfitConfig) ParseModelPriceRatios() map[string]decimal.Decimal {
	result := map[string]decimal.Decimal{}
	if c == nil || strings.TrimSpace(c.ModelPriceRatios) == "" || strings.TrimSpace(c.ModelPriceRatios) == "{}" {
		return result
	}
	var raw map[string]string
	if err := common.UnmarshalJsonStr(c.ModelPriceRatios, &raw); err != nil {
		return result
	}
	for name, val := range raw {
		parsed, ok := ParseBoundedRatio(val)
		if !ok || !parsed.IsPositive() {
			continue
		}
		trimmed := strings.TrimSpace(name)
		if trimmed != "" {
			result[trimmed] = parsed
		}
	}
	return result
}

// NormalizeOptionalRechargePriceCNY validates an optional recharge price ("" means inherit).
// Non-empty values must be strictly positive (> 0) and at most 1000 CNY per $1, max 6 decimal places.
func NormalizeOptionalRechargePriceCNY(raw string) (string, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return "", nil
	}
	parsed, err := parseProfitPriceCNY("recharge_price_cny", trimmed)
	if err != nil {
		return "", fmt.Errorf("%w: %v", ErrChannelProfitInvalid, err)
	}
	if !parsed.IsPositive() {
		return "", fmt.Errorf("%w: recharge_price_cny must be greater than 0 when set", ErrChannelProfitInvalid)
	}
	return parsed.String(), nil
}

// Validate normalizes and checks all editable fields of ChannelProfitConfig.
func (c *ChannelProfitConfig) Validate() error {
	price, err := NormalizeOptionalRechargePriceCNY(c.RechargePriceCNY)
	if err != nil {
		return err
	}
	c.RechargePriceCNY = price

	fallback := strings.TrimSpace(c.FallbackUpstreamRatio)
	if fallback != "" {
		normalized, err := NormalizeChannelRatio(fallback)
		if err != nil {
			return fmt.Errorf("%w: fallback_upstream_ratio must be a positive decimal up to 1000", ErrChannelProfitInvalid)
		}
		c.FallbackUpstreamRatio = normalized
	} else {
		c.FallbackUpstreamRatio = ""
	}

	if margin := strings.TrimSpace(c.TargetMarginPercent); margin != "" {
		parsed, err := parseProfitPercent("target_margin_percent", margin)
		if err != nil {
			return fmt.Errorf("%w: %v", ErrChannelProfitInvalid, err)
		}
		c.TargetMarginPercent = parsed.String()
	} else {
		c.TargetMarginPercent = ""
	}

	if buffer := strings.TrimSpace(c.BufferPercent); buffer != "" {
		parsed, err := parseProfitPercent("buffer_percent", buffer)
		if err != nil {
			return fmt.Errorf("%w: %v", ErrChannelProfitInvalid, err)
		}
		c.BufferPercent = parsed.String()
	} else {
		c.BufferPercent = ""
	}

	switch strings.TrimSpace(c.EnforceMode) {
	case "", ProfitEnforceDisplay, ProfitEnforceWarn, ProfitEnforceExclude:
		c.EnforceMode = strings.TrimSpace(c.EnforceMode)
	default:
		return fmt.Errorf("%w: invalid enforce_mode %q", ErrChannelProfitInvalid, c.EnforceMode)
	}

	switch strings.TrimSpace(c.AllFailPolicy) {
	case "", ProfitAllFailAllowCheapest, ProfitAllFailBlock:
		c.AllFailPolicy = strings.TrimSpace(c.AllFailPolicy)
	default:
		return fmt.Errorf("%w: invalid all_fail_policy %q", ErrChannelProfitInvalid, c.AllFailPolicy)
	}

	rawModels := strings.TrimSpace(c.ModelPriceRatios)
	if rawModels == "" || rawModels == "{}" {
		c.ModelPriceRatios = "{}"
		return nil
	}
	var parsedModels map[string]string
	if err := common.UnmarshalJsonStr(rawModels, &parsedModels); err != nil {
		return fmt.Errorf("%w: model_price_ratios must be a JSON object of model name to positive decimal string", ErrChannelProfitInvalid)
	}
	if len(parsedModels) > maxChannelProfitModelRatios {
		return fmt.Errorf("%w: model_price_ratios exceeds %d entries", ErrChannelProfitInvalid, maxChannelProfitModelRatios)
	}
	normalizedModels := make(map[string]string, len(parsedModels))
	for rawName, rawRatio := range parsedModels {
		name := strings.TrimSpace(rawName)
		if name == "" || len(name) > maxChannelProfitModelLen {
			return fmt.Errorf("%w: model name %q is invalid", ErrChannelProfitInvalid, rawName)
		}
		if _, dup := normalizedModels[name]; dup {
			return fmt.Errorf("%w: duplicate model name %q", ErrChannelProfitInvalid, name)
		}
		ratio, err := NormalizeChannelRatio(strings.TrimSpace(rawRatio))
		if err != nil {
			return fmt.Errorf("%w: model price ratio for %q must be a positive decimal up to 1000", ErrChannelProfitInvalid, name)
		}
		normalizedModels[name] = ratio
	}
	encoded, err := common.Marshal(normalizedModels)
	if err != nil {
		return err
	}
	c.ModelPriceRatios = string(encoded)
	return nil
}

func GetChannelProfitConfig(channelID int) (*ChannelProfitConfig, error) {
	var record ChannelProfitConfig
	err := DB.Where("channel_id = ?", channelID).Take(&record).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &record, nil
}

func ListChannelProfitConfigs() ([]ChannelProfitConfig, error) {
	var records []ChannelProfitConfig
	err := DB.Order("channel_id").Find(&records).Error
	return records, err
}

// SaveChannelProfitConfig persists a channel's profit configuration with channel row lock,
// generation verification, and version CAS.
func SaveChannelProfitConfig(record *ChannelProfitConfig, expectedVersion int64) error {
	if err := record.Validate(); err != nil {
		return err
	}
	if common.UsingMainDatabase(common.DatabaseTypeSQLite) {
		lock := sqliteChannelKeyLock(record.ChannelId)
		lock.Lock()
		defer lock.Unlock()
	}
	return DB.Transaction(func(tx *gorm.DB) error {
		var channel Channel
		if err := lockForUpdate(tx).Where("id = ?", record.ChannelId).Take(&channel).Error; err != nil {
			return err
		}
		if record.ChannelCreatedTime != channel.CreatedTime {
			return ErrChannelProfitConflict
		}
		record.Version = expectedVersion + 1
		if expectedVersion == 0 {
			if err := tx.Where("channel_id = ? AND channel_created_time <> ?", record.ChannelId, channel.CreatedTime).
				Delete(&ChannelProfitConfig{}).Error; err != nil {
				return err
			}
			var count int64
			if err := tx.Model(&ChannelProfitConfig{}).Where("channel_id = ?", record.ChannelId).Count(&count).Error; err != nil {
				return err
			}
			if count > 0 {
				return ErrChannelProfitConflict
			}
			return tx.Create(record).Error
		}
		result := tx.Model(&ChannelProfitConfig{}).
			Where("channel_id = ? AND version = ? AND channel_created_time = ?", record.ChannelId, expectedVersion, channel.CreatedTime).
			Select("*").Omit("channel_id").Updates(record)
		if result.Error != nil {
			return result.Error
		}
		if result.RowsAffected != 1 {
			return ErrChannelProfitConflict
		}
		return nil
	})
}

func orphanChannelProfitConfigs(db *gorm.DB) *gorm.DB {
	current := DB.Model(&Channel{}).Select("id, COALESCE(created_time, 0)")
	return db.Where("(channel_id, channel_created_time) NOT IN (?)", current)
}

// DeleteOrphanChannelProfitConfigs removes profit configs whose channel was deleted or recreated.
func DeleteOrphanChannelProfitConfigs() (int64, error) {
	result := orphanChannelProfitConfigs(DB).Delete(&ChannelProfitConfig{})
	return result.RowsAffected, result.Error
}

// HasOrphanChannelProfitConfigs reports whether any channel_profit_configs row no longer matches a live channel generation.
func HasOrphanChannelProfitConfigs() (bool, error) {
	var count int64
	err := orphanChannelProfitConfigs(DB.Model(&ChannelProfitConfig{})).Count(&count).Error
	return count > 0, err
}
