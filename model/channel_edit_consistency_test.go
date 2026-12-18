package model

import (
	"errors"
	"strings"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

func TestChannelEditPreservesUnsubmittedRoutingFieldsDatabaseMatrix(t *testing.T) {
	useScheduledChannelDatabase(t)
	channel := Channel{Type: 1, Key: "fixture", Name: "before", Models: "model-a", ChannelRatio: "1", MaxConcurrency: 3, Status: common.ChannelStatusEnabled}
	require.NoError(t, channel.Insert())

	// Model an upstream sync landing after the editor read its old channel.
	require.NoError(t, DB.Model(&Channel{}).Where("id = ?", channel.Id).Updates(map[string]any{
		"channel_ratio": "1.75", "max_concurrency": 9,
	}).Error)
	stale := channel
	stale.Name = "renamed"
	updated, err := UpdateChannelWithRoutingFields(&stale, false, false)
	require.NoError(t, err)
	require.True(t, updated)

	var saved Channel
	require.NoError(t, DB.First(&saved, channel.Id).Error)
	require.Equal(t, "renamed", saved.Name)
	require.Equal(t, "1.75", saved.ChannelRatio)
	require.Equal(t, 9, saved.MaxConcurrency)
}

func TestAutomaticChannelCredentialDatabaseMatrix(t *testing.T) {
	useScheduledChannelDatabase(t)
	previous := common.MemoryCacheEnabled
	common.MemoryCacheEnabled = true
	t.Cleanup(func() { common.MemoryCacheEnabled = previous })
	ch := Channel{Type: 1, Key: "original", Models: "m", Status: common.ChannelStatusEnabled}
	require.NoError(t, ch.Insert())
	require.NoError(t, ReloadChannelCache())
	_, err := UpdateChannelLocked(ch.Id, func(stored *Channel) error {
		stored.Key = "replacement"
		return nil
	})
	require.NoError(t, err)
	pub := recordChannelPublications(t, nil)
	for _, key := range []string{ch.Key, ""} {
		result := UpdateChannelStatusAutomatic(ch.Id, key, common.ChannelStatusAutoDisabled, "late failure")
		require.NoError(t, result.Err)
		require.False(t, result.Changed)
	}
	require.Empty(t, *pub)
	requireChannelAndAbilities(t, ch.Id, common.ChannelStatusEnabled)
	for _, changed := range []bool{true, false} {
		result := UpdateChannelStatusAutomatic(ch.Id, "replacement", common.ChannelStatusAutoDisabled, "failure")
		require.NoError(t, result.Err)
		require.Equal(t, changed, result.Changed)
	}
	require.Len(t, *pub, 1)
	requireChannelAndAbilities(t, ch.Id, common.ChannelStatusAutoDisabled)
	require.True(t, UpdateChannelStatusDetailed(ch.Id, "", common.ChannelStatusManuallyDisabled, "admin").Changed)
	require.False(t, UpdateChannelStatusAutomatic(ch.Id, "replacement", common.ChannelStatusEnabled, "late recovery").Changed)
	requireChannelAndAbilities(t, ch.Id, common.ChannelStatusManuallyDisabled)
}

func TestChannelEditAbilitiesDatabaseMatrix(t *testing.T) {
	useScheduledChannelDatabase(t)
	ch := Channel{Type: 1, Key: "fixture", Name: "before", Models: "before", ChannelRatio: "1", Status: common.ChannelStatusEnabled}
	require.NoError(t, ch.Insert())
	patch := Channel{Id: ch.Id, Models: "after", ChannelRatio: "1"}
	failure := errors.New("ability rebuild interrupted")
	require.NoError(t, DB.Callback().Create().Before("gorm:create").Register("edit:reject", func(tx *gorm.DB) {
		if strings.HasSuffix(tx.Statement.Table, "abilities") {
			tx.AddError(failure)
		}
	}))
	published := recordChannelPublications(t, nil)
	err := patch.Update()
	require.NoError(t, DB.Callback().Create().Remove("edit:reject"))
	require.ErrorIs(t, err, failure)
	var stored Channel
	require.NoError(t, DB.First(&stored, ch.Id).Error)
	require.Equal(t, "before", stored.Models)
	require.Empty(t, *published)
	requireChannelAndAbilities(t, ch.Id, common.ChannelStatusEnabled)

	// An administrator disabled the channel while the editor held its old copy.
	require.True(t, UpdateChannelStatusDetailed(ch.Id, "", common.ChannelStatusManuallyDisabled, "manual").Changed)
	ch.Models = "after"
	seen := recordChannelPublications(t, func(id int) error {
		var abilities []Ability
		require.NoError(t, DB.Where("channel_id = ?", id).Find(&abilities).Error)
		require.Len(t, abilities, 1)
		require.Equal(t, "after", abilities[0].Model)
		require.False(t, abilities[0].Enabled)
		return nil
	})
	require.NoError(t, ch.Update())
	require.Equal(t, []int{ch.Id}, *seen)
	requireChannelAndAbilities(t, ch.Id, common.ChannelStatusManuallyDisabled)
}
