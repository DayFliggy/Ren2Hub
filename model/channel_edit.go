package model

import (
	"errors"
	"fmt"

	"github.com/QuantumNous/new-api/common"
	"gorm.io/gorm"
)

var ErrChannelUpdateReadback = errors.New("channel update read-back failed")

// UpdateChannelWithRoutingFields commits a channel edit and reports whether
// the transaction committed, even when later routing publication or read-back
// fails. Routing values are written only when the request explicitly includes
// them, so a stale edit cannot restore a newer synchronized value.
func UpdateChannelWithRoutingFields(channel *Channel, updateRatio, updateConcurrency bool) (bool, error) {
	if channel == nil {
		return false, fmt.Errorf("channel update requires a channel")
	}
	if channel.ChannelRatio == "" {
		existing, err := GetChannelById(channel.Id, true)
		if err != nil {
			return false, err
		}
		channel.ChannelRatio = existing.ChannelRatio
	}
	if err := channel.ValidateRoutingFields(); err != nil {
		return false, err
	}
	defer beginChannelRoutingMutation(channel.Id)()

	err := channel.writeWithAbilities(func(tx *gorm.DB) error {
		if err := tx.Model(channel).
			Omit("key", "status", "other_info", "channel_ratio", "max_concurrency").
			Updates(channel).Error; err != nil {
			return err
		}
		routingFields := make(map[string]any, 2)
		if updateRatio {
			routingFields["channel_ratio"] = channel.ChannelRatio
		}
		if updateConcurrency {
			routingFields["max_concurrency"] = channel.MaxConcurrency
		}
		if len(routingFields) == 0 {
			return nil
		}
		return tx.Model(channel).Updates(routingFields).Error
	})
	if err != nil {
		return false, err
	}
	defer BumpSyncTopic(SyncTopicChannels)
	var routingErr error
	if ChannelRoutingChanged != nil {
		routingErr = ChannelRoutingChanged(channel.Id)
	}
	if err := DB.First(channel, "id = ?", channel.Id).Error; err != nil {
		return true, errors.Join(routingErr, fmt.Errorf("%w: %w", ErrChannelUpdateReadback, err))
	}
	return true, routingErr
}

// The UPDATE takes the channel row lock before the ability snapshot is read.
// SQLite shares the same process lock as status and credential updates.
func (channel *Channel) writeWithAbilities(write func(*gorm.DB) error) error {
	if common.UsingMainDatabase(common.DatabaseTypeSQLite) {
		lock := sqliteChannelKeyLock(channel.Id)
		lock.Lock()
		defer lock.Unlock()
	}
	return fencedTransaction(DB, func(tx *gorm.DB) error {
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
