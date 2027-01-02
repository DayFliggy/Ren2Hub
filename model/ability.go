package model

import (
	"slices"
	"sync"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/setting/ratio_setting"

	"github.com/samber/lo"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

type Ability struct {
	Model     string  `json:"model" gorm:"type:varchar(255);primaryKey;autoIncrement:false"`
	ChannelId int     `json:"channel_id" gorm:"primaryKey;autoIncrement:false;index"`
	Enabled   bool    `json:"enabled"`
	Priority  *int64  `json:"priority" gorm:"bigint;default:0;index"`
	Weight    uint    `json:"weight" gorm:"default:0;index"`
	Tag       *string `json:"tag" gorm:"index"`
}

type AbilityWithChannel struct {
	Ability
	ChannelType    int     `json:"channel_type"`
	TaskSetting    *string `json:"-"`
	PluginSettings *string `json:"-"`
}

func GetAllEnableAbilityWithChannels() ([]AbilityWithChannel, error) {
	return enabledPricingAbilities(nil)
}

func enabledPricingAbilities(models []string) ([]AbilityWithChannel, error) {
	var abilities []AbilityWithChannel
	query := DB.Table("abilities")
	if len(models) > 0 && len(models) <= 1000 {
		query = query.Where("abilities.model IN ?", models)
	}
	err := query.
		// Read bindings in the same snapshot as enabled models. A later
		// channel-cache lookup can miss a just-enabled provider.
		Select("abilities.*, channels.type as channel_type, CASE WHEN channels.type IN (?, ?) THEN channels.setting END as task_setting, "+
			"CASE WHEN channels.type = ? THEN channels.settings END as plugin_settings",
			constant.ChannelTypeTaskPlugin, constant.ChannelTypeNewAPI, constant.ChannelTypeTaskPlugin).
		Joins("left join channels on abilities.channel_id = channels.id").
		Where("abilities.enabled = ?", true).
		Scan(&abilities).Error
	return abilities, err
}

func GetEnabledModels() []string {
	var models []string
	// Find distinct models
	DB.Table("abilities").Where("enabled = ?", true).Distinct("model").Pluck("model", &models)
	return models
}

// IsModelConfigured checks enabled and disabled channel abilities for the
// requested model and its routing name using exact case-sensitive matching so
// MySQL collations agree with SQLite, PostgreSQL, and route candidate selection.
// A non-nil channelIDs slice restricts the check to those channels.
func IsModelConfigured(modelName string, channelIDs []int) (bool, error) {
	if channelIDs != nil && len(channelIDs) == 0 {
		return false, nil
	}
	names := []string{modelName}
	if normalized := ratio_setting.RoutingMatchModelName(modelName); normalized != "" && normalized != modelName {
		names = append(names, normalized)
	}
	query := DB.Model(&Ability{}).Distinct("model").Where("model IN ?", names)
	if channelIDs != nil {
		query = query.Where("channel_id IN ?", channelIDs)
	}
	var matched []string
	if err := query.Pluck("model", &matched).Error; err != nil {
		return false, err
	}
	for _, stored := range matched {
		if slices.Contains(names, stored) {
			return true, nil
		}
	}
	return false, nil
}

func (channel *Channel) AddAbilities(tx *gorm.DB) error {
	models_ := channel.GetModels()
	abilitySet := make(map[string]struct{})
	abilities := make([]Ability, 0, len(models_))
	for _, model := range models_ {
		if _, exists := abilitySet[model]; exists {
			continue
		}
		abilitySet[model] = struct{}{}
		abilities = append(abilities, Ability{Model: model, ChannelId: channel.Id, Enabled: channel.Status == common.ChannelStatusEnabled, Priority: channel.Priority, Weight: uint(channel.GetWeight()), Tag: channel.Tag})
	}
	if len(abilities) == 0 {
		return nil
	}
	// choose DB or provided tx
	useDB := DB
	if tx != nil {
		useDB = tx
	}
	for _, chunk := range lo.Chunk(abilities, 50) {
		err := useDB.Clauses(clause.OnConflict{DoNothing: true}).Create(&chunk).Error
		if err != nil {
			return err
		}
	}
	return nil
}

func (channel *Channel) DeleteAbilities() error {
	return DB.Where("channel_id = ?", channel.Id).Delete(&Ability{}).Error
}

// UpdateAbilities updates abilities of this channel.
// Make sure the channel is completed before calling this function.
func (channel *Channel) UpdateAbilities(tx *gorm.DB) error {
	isNewTx := false
	// 如果没有传入事务，创建新的事务
	if tx == nil {
		tx = DB.Begin()
		if tx.Error != nil {
			return tx.Error
		}
		isNewTx = true
		defer func() {
			if r := recover(); r != nil {
				tx.Rollback()
			}
		}()
	}

	// First delete all abilities of this channel
	err := tx.Where("channel_id = ?", channel.Id).Delete(&Ability{}).Error
	if err != nil {
		if isNewTx {
			tx.Rollback()
		}
		return err
	}

	// Then add new abilities
	models_ := channel.GetModels()
	abilitySet := make(map[string]struct{})
	abilities := make([]Ability, 0, len(models_))
	for _, model := range models_ {
		if _, exists := abilitySet[model]; exists {
			continue
		}
		abilitySet[model] = struct{}{}
		abilities = append(abilities, Ability{Model: model, ChannelId: channel.Id, Enabled: channel.Status == common.ChannelStatusEnabled, Priority: channel.Priority, Weight: uint(channel.GetWeight()), Tag: channel.Tag})
	}

	if len(abilities) > 0 {
		for _, chunk := range lo.Chunk(abilities, 50) {
			err = tx.Clauses(clause.OnConflict{DoNothing: true}).Create(&chunk).Error
			if err != nil {
				if isNewTx {
					tx.Rollback()
				}
				return err
			}
		}
	}

	// 如果是新创建的事务，需要提交
	if isNewTx {
		return tx.Commit().Error
	}

	return nil
}

func UpdateAbilityStatus(channelId int, status bool) error {
	return updateAbilityStatus(DB.Where("channel_id = ?", channelId), status)
}

func UpdateAbilityStatusByTag(tag string, status bool) error {
	return updateAbilityStatus(DB.Where("tag = ?", tag), status)
}

func updateAbilityStatus(query *gorm.DB, status bool) error {
	return query.Model(&Ability{}).Select("enabled").Update("enabled", status).Error
}

func UpdateAbilityByTag(tag string, newTag *string, priority *int64, weight *uint) error {
	ability := Ability{}
	if newTag != nil {
		ability.Tag = newTag
	}
	if priority != nil {
		ability.Priority = priority
	}
	if weight != nil {
		ability.Weight = *weight
	}
	return DB.Model(&Ability{}).Where("tag = ?", tag).Updates(ability).Error
}

func updateAbilityFields(query *gorm.DB, tag *string, priority *int64, weight *uint) error {
	values := map[string]any{}
	if tag != nil {
		values["tag"] = *tag
	}
	if priority != nil {
		values["priority"] = *priority
	}
	if weight != nil {
		values["weight"] = *weight
	}
	return query.Model(&Ability{}).Updates(values).Error
}

var fixLock = sync.Mutex{}

func FixAbility() (int, int, error) {
	lock := fixLock.TryLock()
	if !lock {
		return 0, 0, common.NewMessage("A repair task is already running. Please try again later")
	}
	defer fixLock.Unlock()

	// truncate abilities table
	if common.UsingMainDatabase(common.DatabaseTypeSQLite) {
		err := DB.Exec("DELETE FROM abilities").Error
		if err != nil {
			common.SysLog(common.LogText("Delete abilities failed: %s", err.Error()))
			return 0, 0, err
		}
	} else {
		err := DB.Exec("TRUNCATE TABLE abilities").Error
		if err != nil {
			common.SysLog(common.LogText("Truncate abilities failed: %s", err.Error()))
			return 0, 0, err
		}
	}
	var channels []*Channel
	// Find all channels
	err := DB.Model(&Channel{}).Find(&channels).Error
	if err != nil {
		return 0, 0, err
	}
	if len(channels) == 0 {
		return 0, 0, nil
	}
	successCount := 0
	failCount := 0
	for _, chunk := range lo.Chunk(channels, 50) {
		ids := lo.Map(chunk, func(c *Channel, _ int) int { return c.Id })
		// Delete all abilities of this channel
		err = DB.Where("channel_id IN ?", ids).Delete(&Ability{}).Error
		if err != nil {
			common.SysLog(common.LogText("Delete abilities failed: %s", err.Error()))
			failCount += len(chunk)
			continue
		}
		// Then add new abilities
		for _, channel := range chunk {
			err = channel.AddAbilities(nil)
			if err != nil {
				common.SysLog(common.LogText("Add abilities for channel %d failed: %s", channel.Id, err.Error()))
				failCount++
			} else {
				successCount++
			}
		}
	}
	InitChannelCache()
	BumpSyncTopic(SyncTopicChannels)
	return successCount, failCount, nil
}

func GetAllEnableAbilities() []Ability {
	var abilities []Ability
	DB.Find(&abilities, "enabled = ?", true)
	return abilities
}
