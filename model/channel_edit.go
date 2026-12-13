package model

import (
	"github.com/QuantumNous/new-api/common"
	"gorm.io/gorm"
)

// The UPDATE takes the channel row lock before the ability snapshot is read.
// SQLite shares the same process lock as status and credential updates.
func (channel *Channel) writeWithAbilities(write func(*gorm.DB) error) error {
	if common.UsingMainDatabase(common.DatabaseTypeSQLite) {
		lock := sqliteChannelKeyLock(channel.Id)
		lock.Lock()
		defer lock.Unlock()
	}
	return DB.Transaction(func(tx *gorm.DB) error {
		if err := write(tx); err != nil {
			return err
		}
		var stored Channel
		if err := tx.Select("id", "models", "status", "priority", "weight", "tag").
			Where("id = ?", channel.Id).Take(&stored).Error; err != nil {
			return err
		}
		return stored.UpdateAbilities(tx)
	})
}

// SaveUpstreamModels persists both the detected model list and its pending changes.
func (channel *Channel) SaveUpstreamModels() error {
	return channel.writeWithAbilities(func(tx *gorm.DB) error {
		return tx.Model(&Channel{}).Where("id = ?", channel.Id).Updates(map[string]any{
			"settings": channel.OtherSettings, "models": channel.Models,
		}).Error
	})
}
