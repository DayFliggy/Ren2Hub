package service

import (
	"fmt"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/relaykit/types"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

func TestLateAutomaticChannelStatusIgnoresReplacedCredential(t *testing.T) {
	db := setupAffinityChannels(t)
	old, err := model.GetChannelById(11, true)
	require.NoError(t, err)
	_, err = model.UpdateChannelLocked(11, func(ch *model.Channel) error {
		ch.Key = "replacement"
		return nil
	})
	require.NoError(t, err)
	DisableChannel(*types.NewChannelError(11, old.Type, old.Name, old.Key, true), "late failure")
	var current model.Channel
	require.NoError(t, db.First(&current, 11).Error)
	require.Equal(t, common.ChannelStatusEnabled, current.Status)
	require.True(t, model.UpdateChannelStatusDetailed(11, "", common.ChannelStatusAutoDisabled, "current failure").Changed)
	EnableChannel(11, old.Key, old.Name)
	require.NoError(t, db.First(&current, 11).Error)
	require.Equal(t, common.ChannelStatusAutoDisabled, current.Status)
}

func TestAutomaticChannelStatusSourcesSkipCachedNoOps(t *testing.T) {
	for _, status := range []int{common.ChannelStatusEnabled, common.ChannelStatusAutoDisabled, common.ChannelStatusManuallyDisabled} {
		t.Run(fmt.Sprint(status), func(t *testing.T) {
			db := setupAffinityChannels(t)
			common.MemoryCacheEnabled = true
			require.NoError(t, model.ReloadChannelCache())
			model.CacheUpdateChannelStatus(11, status)
			queries := 0
			require.NoError(t, db.Callback().Query().Before("gorm:query").Register("source:no_query", func(*gorm.DB) { queries++ }))
			t.Cleanup(func() { db.Callback().Query().Remove("source:no_query") })
			// Empty keys are valid for this single-key gateway. Source, not key or
			// target status, decides whether automatic changes may use the fast path.
			if status == common.ChannelStatusEnabled {
				EnableChannel(11, "", "automatic recovery")
			} else {
				DisableChannel(types.ChannelError{ChannelId: 11, AutoBan: true}, "automatic disable")
			}
			require.Zero(t, queries)
		})
	}
}
