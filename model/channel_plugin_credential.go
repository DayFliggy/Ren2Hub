package model

import (
	"context"
	"errors"
	"slices"
	"sync"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/pkg/jsplugin"
	"github.com/QuantumNous/new-api/relaykit/dto"

	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

// Fixed reasons the host records when it disables a task plugin channel, or
// one of its keys, for a credential only a login can restore. A successful
// login re-enables what was disabled for one of them; a manual disable stays.
const (
	ChannelStatusReasonPluginLoginRequired = "Plugin credential login required"
	ChannelStatusReasonPluginNeedsLogin    = "Plugin credential needs a new login"
)

// ErrChannelKeyChanged reports a channel key that changed while a locked
// update waited, which only a write outside UpdateChannelLocked can do.
var ErrChannelKeyChanged = errors.New("channel key changed during the credential update")

// PluginReadSnapshot 仅在已授权渠道的绑定和选路条件未变时重新读取凭据。
func (candidate *Channel) PluginReadSnapshot(ctx context.Context) (*Channel, error) {
	var channel Channel
	if err := DB.WithContext(ctx).First(&channel, "id = ?", candidate.Id).Error; err != nil {
		return nil, err
	}
	if channel.Type != constant.ChannelTypeTaskPlugin || channel.Status != common.ChannelStatusEnabled ||
		channel.Setting == nil || candidate.Setting == nil || *channel.Setting != *candidate.Setting ||
		channel.OtherSettings != candidate.OtherSettings || channel.GetBaseURL() != candidate.GetBaseURL() ||
		channel.ChannelRatio != candidate.ChannelRatio || channel.Models != candidate.Models {
		return nil, errors.New("plugin channel changed during read")
	}
	return &channel, nil
}

// SQLite serves one node, so process locks stand in for its row locks.
var (
	sqliteChannelKeyLocks sync.Map // channel id -> *sync.Mutex
	sqlitePluginLoginLock sync.Mutex
)

func sqliteChannelKeyLock(channelID int) *sync.Mutex {
	lock, _ := sqliteChannelKeyLocks.LoadOrStore(channelID, &sync.Mutex{})
	return lock.(*sync.Mutex)
}

// UpdateChannelLocked lets update change a channel's key while no other node
// or goroutine can: MySQL and PostgreSQL hold the channel row lock across
// update, and SQLite holds a process lock. update must not wait on the
// network, because the channel's other writers wait on this lock.
// Every write of a channel's key goes through here or through
// UpdateTaskPluginChannelLocked, which takes the same locks; Channel.Update
// never writes it. So the key update reads is the stored one, never a copy a
// refresh has replaced since.
// update receives the stored channel and may change its Key, Status and
// OtherInfo; the changed ones are written together. The
// stored channel afterwards is returned, a new key is published to this
// node's channel cache, and a new status to the channel's abilities.
func UpdateChannelLocked(channelID int, update func(channel *Channel) error) (*Channel, error) {
	defer beginChannelRoutingMutation(channelID)()
	channel, written, err := updateChannelStateAndCache(channelID, update)
	if err != nil {
		return nil, err
	}
	if written {
		defer BumpSyncTopic(SyncTopicChannels)
		if err := publishChannelRoutingIDs([]int{channelID}); err != nil {
			return nil, err
		}
	}
	return channel, nil
}

// Keep raw credentials out of both UPDATE values and SQLite CAS predicates.
// Database errors still propagate to the caller.
func channelCredentialDB() *gorm.DB {
	return DB.Session(&gorm.Session{Logger: logger.Discard})
}

func updateChannelStateAndCache(channelID int, update func(*Channel) error) (*Channel, bool, error) {
	if common.MemoryCacheEnabled {
		channelStatusLock.Lock()
		defer channelStatusLock.Unlock()
	}
	var channel Channel
	var keyChanged, statusChanged, otherChanged, written bool
	// changes runs update on channel and returns the columns it changed.
	changes := func() (map[string]any, error) {
		key, status, otherInfo := channel.Key, channel.Status, channel.OtherInfo
		if err := update(&channel); err != nil {
			return nil, err
		}
		updates := map[string]any{}
		if channel.Key != key {
			updates["key"], keyChanged = channel.Key, true
		}
		if channel.Status != status {
			updates["status"], statusChanged = channel.Status, true
		}
		if channel.OtherInfo != otherInfo {
			updates["other_info"], otherChanged = channel.OtherInfo, true
		}
		return updates, nil
	}
	if common.UsingMainDatabase(common.DatabaseTypeSQLite) {
		lock := sqliteChannelKeyLock(channelID)
		lock.Lock()
		defer lock.Unlock()
		if err := DB.Where("id = ?", channelID).First(&channel).Error; err != nil {
			return nil, false, err
		}
		stored := channel.Key
		updates, err := changes()
		if err != nil {
			if mismatch, ok := err.(*upstreamBindingMismatch); ok {
				err = validateUpstreamBindingDB(mismatch.binding)
				if err == nil {
					err = ErrUpstreamRatioConflict
				}
			}
			return nil, false, err
		}
		if len(updates) > 0 {
			err := channelCredentialDB().Transaction(func(tx *gorm.DB) error {
				result := tx.Model(&Channel{}).Where("id = ?", channelID).Where(map[string]any{"key": stored}).Updates(updates)
				if result.Error != nil {
					return result.Error
				}
				if result.RowsAffected != 1 {
					return ErrChannelKeyChanged
				}
				if statusChanged {
					return writeAbilityStatus(tx, channelID, channel.Status)
				}
				return nil
			})
			if err != nil {
				return nil, false, err
			}
			written = true
		}
	} else {
		err := channelBindingTransaction(channelCredentialDB(), func(tx *gorm.DB) error {
			if err := lockForUpdate(tx).Where("id = ?", channelID).First(&channel).Error; err != nil {
				return err
			}
			updates, err := changes()
			if err != nil || len(updates) == 0 {
				return err
			}
			written = true
			if err := tx.Model(&Channel{}).Where("id = ?", channelID).Updates(updates).Error; err != nil {
				return err
			}
			if statusChanged {
				return writeAbilityStatus(tx, channelID, channel.Status)
			}
			return nil
		})
		if err != nil {
			return nil, false, err
		}
	}
	publishCredentialCache(channelID, &channel, keyChanged, statusChanged, otherChanged)
	return &channel, written, nil
}

// UpdateTaskPluginChannelLocked runs update on a task plugin channel while
// every other task plugin channel is locked too, so a check across channels,
// such as one account per plugin, cannot interleave with another login's
// write. update may change Key, Status and OtherInfo and must not wait on
// the network. The caller reloads the channel cache.
func UpdateTaskPluginChannelLocked(channelID int, update func(channel *Channel, others []*Channel) error) error {
	defer beginChannelRoutingMutation(channelID)()
	if common.UsingMainDatabase(common.DatabaseTypeSQLite) {
		sqlitePluginLoginLock.Lock()
		defer sqlitePluginLoginLock.Unlock()
		keyLock := sqliteChannelKeyLock(channelID)
		keyLock.Lock()
		defer keyLock.Unlock()
	}
	err := channelCredentialDB().Transaction(func(tx *gorm.DB) error {
		var channels []*Channel
		if err := lockForUpdate(tx).Where("type = ?", constant.ChannelTypeTaskPlugin).Order("id").Find(&channels).Error; err != nil {
			return err
		}
		var target *Channel
		others := make([]*Channel, 0, len(channels))
		for _, channel := range channels {
			if channel.Id == channelID {
				target = channel
				continue
			}
			others = append(others, channel)
		}
		if target == nil {
			return gorm.ErrRecordNotFound
		}
		status := target.Status
		if err := update(target, others); err != nil {
			return err
		}
		updates := map[string]any{
			"key":        target.Key,
			"status":     target.Status,
			"other_info": target.OtherInfo,
		}
		if err := tx.Model(&Channel{}).Where("id = ?", channelID).Updates(updates).Error; err != nil {
			return err
		}
		if target.Status != status {
			return writeAbilityStatus(tx, channelID, target.Status)
		}
		return nil
	})
	if err != nil {
		return err
	}
	defer BumpSyncTopic(SyncTopicChannels)
	return publishChannelRoutingIDs([]int{channelID})
}

// CacheUpdateChannelKey publishes a new key for a cached channel. The cached
// channel is replaced by a copy, so a request holding the previous one keeps
// reading a consistent key.
func CacheUpdateChannelKey(id int, key string) {
	if !common.MemoryCacheEnabled {
		return
	}
	channelSyncLock.Lock()
	defer channelSyncLock.Unlock()
	cached, ok := channelsIDM[id]
	if !ok {
		return
	}
	updated := *cached
	updated.Key = key
	channelsIDM[id] = &updated
}

// channelRelayConfig returns the relay routes of a task plugin channel's
// plugin that are on for the channel, nil for any other channel. It reads the
// settings without GetSetting or GetOtherSettings, which clear a stored
// setting when it is invalid, so a pricing read never writes the channel.
func channelRelayConfig(ch *Channel) *dto.AdvancedCustomConfig {
	var setting dto.ChannelSettings
	if ch.Type != constant.ChannelTypeTaskPlugin || ch.Setting == nil || common.UnmarshalJsonStr(*ch.Setting, &setting) != nil {
		return nil
	}
	plugin, ok := jsplugin.DefaultRegistry.Get(setting.TaskPluginKey)
	if !ok {
		return nil
	}
	var otherSettings dto.ChannelOtherSettings
	if ch.OtherSettings != "" {
		_ = common.UnmarshalJsonStr(ch.OtherSettings, &otherSettings)
	}
	return plugin.Meta.ChannelRelayConfig(nil, otherSettings.PluginRoutes)
}

// ChannelEndpointResolver reads a channel snapshot once for all its advertised
// models. Never use the settings getters here: they rewrite malformed settings.
func ChannelEndpointResolver(ch *Channel) func(string) []constant.EndpointType {
	if ch.Type == constant.ChannelTypeTaskPlugin {
		return pluginChannelResolver(jsplugin.DefaultRegistry.Generation(), ch.Setting, &ch.OtherSettings)
	}
	if ch.Type == constant.ChannelTypeAdvancedCustom && ch.OtherSettings != "" {
		var other dto.ChannelOtherSettings
		if common.UnmarshalJsonStr(ch.OtherSettings, &other) != nil {
			return noChannelEndpoints
		}
		if other.AdvancedCustom != nil {
			return other.AdvancedCustom.SupportedEndpointTypesForModel
		}
	}
	return nil
}

func noChannelEndpoints(string) []constant.EndpointType {
	return []constant.EndpointType{}
}

// A nil resolver preserves channel-type defaults for unbound channels. A
// configured channel with no enabled routes explicitly returns zero endpoints.
func pluginChannelResolver(g *jsplugin.RoutingGeneration, raw, other *string) func(string) []constant.EndpointType {
	if raw == nil || *raw == "" {
		return nil
	}
	var setting dto.ChannelSettings
	if common.UnmarshalJsonStr(*raw, &setting) != nil {
		return noChannelEndpoints
	}
	plugin, ok := g.Get(setting.TaskPluginKey)
	if !ok {
		return nil
	}
	var settings dto.ChannelOtherSettings
	if other != nil && *other != "" && common.UnmarshalJsonStr(*other, &settings) != nil {
		return noChannelEndpoints
	}
	toggles := settings.PluginRoutes
	return func(name string) []constant.EndpointType {
		return pluginChannelEndpoints(g, plugin, toggles, name)
	}
}

func pluginChannelEndpoints(g *jsplugin.RoutingGeneration, plugin *jsplugin.LoadedPlugin, toggles map[string]bool, name string) []constant.EndpointType {
	meta := plugin.Meta
	_, declared, owned := ResolveTaskPluginModel(g, name, meta.Models)
	routes := dto.AdvancedCustomConfig{Routes: jsplugin.ModelRelayRoutes(meta, toggles, name, declared)}
	endpoints := routes.SupportedEndpointTypesForModel(name)
	task, explicit := jsplugin.TaskModelBinding(meta, declared)
	if !owned || !task {
		return endpoints
	}
	if !explicit && len(meta.Protocols) == 0 {
		if len(endpoints) == 0 {
			return common.GetEndpointTypesByChannelType(constant.ChannelTypeTaskPlugin, name)
		}
		return endpoints
	}
	protocols := make([]constant.EndpointType, 0, len(meta.Protocols))
	for _, claim := range meta.Protocols {
		if len(claim.Models) > 0 && !slices.Contains(claim.Models, declared) {
			continue
		}
		switch claim.Name {
		case jsplugin.ProtocolOpenAIImage:
			protocols = append(protocols, constant.EndpointTypeImageGeneration)
		case "openai_video":
			protocols = append(protocols, constant.EndpointTypeOpenAIVideo)
		case "openai_responses":
			protocols = append(protocols, constant.EndpointTypeOpenAIResponse)
		}
	}
	for _, ep := range endpoints {
		if !slices.Contains(protocols, ep) {
			protocols = append(protocols, ep)
		}
	}
	return protocols
}

// UpdateScheduledChannelLocked persists a completed scheduled result. update
// only compares the prepared key and applies validated data to the current row;
// it must not run JavaScript or perform network I/O. The key lock and the
// database transaction therefore cover only the short persistence step.
func UpdateScheduledChannelLocked(ctx context.Context, channelID int, update func(channel *Channel) error) (*Channel, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	defer beginChannelRoutingMutation(channelID)()
	if common.UsingMainDatabase(common.DatabaseTypeSQLite) {
		keyLock := sqliteChannelKeyLock(channelID)
		keyLock.Lock()
		defer keyLock.Unlock()
	}
	var channel Channel
	var keyChanged, statusChanged, otherChanged, written bool
	// Failed SQL must not include a credential, including in debug mode.
	db := channelCredentialDB().WithContext(ctx)
	err := db.Transaction(func(tx *gorm.DB) error {
		if err := lockForUpdate(tx).Where("id = ?", channelID).First(&channel).Error; err != nil {
			return err
		}
		key, status, otherInfo := channel.Key, channel.Status, channel.OtherInfo
		if err := update(&channel); err != nil {
			return err
		}
		updates := map[string]any{}
		if channel.Key != key {
			updates["key"], keyChanged = channel.Key, true
		}
		if channel.Status != status {
			updates["status"], statusChanged = channel.Status, true
		}
		if channel.OtherInfo != otherInfo {
			updates["other_info"], otherChanged = channel.OtherInfo, true
		}
		if len(updates) == 0 {
			return nil
		}
		written = true
		if err := tx.Model(&Channel{}).Where("id = ?", channelID).Updates(updates).Error; err != nil {
			return err
		}
		if statusChanged {
			return writeAbilityStatus(tx, channelID, channel.Status)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	if !written {
		return &channel, nil
	}
	defer BumpSyncTopic(SyncTopicChannels)
	publishCredentialCache(channelID, &channel, keyChanged, statusChanged, otherChanged)
	if err := publishChannelRoutingIDs([]int{channelID}); err != nil {
		return nil, err
	}
	return &channel, nil
}

// SetScheduledChannelStatus applies an automatic status transition to the
// channel. Call it only under a channel update lock, after checking
// the key again; a manual disable can never be undone by a plugin.
func SetScheduledChannelStatus(channel *Channel, status int, reason string) bool {
	switch status {
	case common.ChannelStatusEnabled:
		if channel.Status != common.ChannelStatusAutoDisabled {
			return false
		}
	case common.ChannelStatusAutoDisabled:
		if channel.Status != common.ChannelStatusEnabled || !channel.GetAutoBan() {
			return false
		}
	default:
		return false
	}
	channel.Status = status
	info := channel.GetOtherInfo()
	info["status_reason"] = reason
	info["status_time"] = common.GetTimestamp()
	channel.SetOtherInfo(info)
	return true
}

func publishCredentialCache(channelID int, channel *Channel, keyChanged, statusChanged, otherChanged bool) {
	if !common.MemoryCacheEnabled || !(keyChanged || statusChanged || otherChanged) {
		return
	}
	channelSyncLock.Lock()
	defer channelSyncLock.Unlock()
	if cached, ok := channelsIDM[channelID]; ok {
		updated := *cached
		updated.Key, updated.Status, updated.OtherInfo = channel.Key, channel.Status, channel.OtherInfo
		channelsIDM[channelID] = &updated
	}
}
