package model

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestChannelIdentityCRUDAndDefaultAssignment(t *testing.T) {
	seen := map[string]bool{}
	for id := 1; id <= len(BuiltInAnimalSpecies()); id++ {
		def := DefaultChannelIdentity(id)
		require.Equal(t, id, def.ChannelID)
		require.False(t, def.Customized)
		require.NotEmpty(t, def.AnimalKey)
		require.NotEmpty(t, def.DisplayName)
		require.NotEmpty(t, def.DisplayNameEn)
		require.False(t, seen[def.AnimalKey], "first 24 IDs must map without species collision (id=%d key=%s)", id, def.AnimalKey)
		seen[def.AnimalKey] = true
	}
	secondCycle := DefaultChannelIdentity(len(BuiltInAnimalSpecies()) + 1)
	firstCycle := DefaultChannelIdentity(1)
	require.Equal(t, firstCycle.AnimalKey, secondCycle.AnimalKey)
	require.Equal(t, firstCycle.DisplayName+" 2", secondCycle.DisplayName)
	require.Equal(t, firstCycle.DisplayNameEn+" 2", secondCycle.DisplayNameEn)
}

func TestChannelIdentityDatabaseMatrix(t *testing.T) {
	useScheduledChannelDatabase(t)
	require.NoError(t, DB.AutoMigrate(&Channel{}, &Ability{}, &ChannelIdentity{}))
	t.Cleanup(func() {
		require.NoError(t, DB.Migrator().DropTable(&ChannelIdentity{}))
	})

	ch := Channel{Name: "secret-upstream-gateway-alpha", Models: "gpt-5", Key: "test-key", CreatedTime: 1800000100}
	require.NoError(t, DB.Create(&ch).Error)

	// 1. Default assignment before customization.
	resolved, err := ResolveChannelIdentities(context.Background(), []*Channel{&ch})
	require.NoError(t, err)
	def := DefaultChannelIdentity(ch.Id)
	require.Equal(t, def, resolved[ch.Id])

	// 2. Reject invalid species and control characters.
	_, err = UpsertChannelIdentity(context.Background(), ch.Id, "unicorn_invalid", "独角兽", "Unicorn")
	require.ErrorIs(t, err, ErrInvalidAnimalKey)
	_, err = UpsertChannelIdentity(context.Background(), ch.Id, "red_fox", "bad\nname", "")
	require.ErrorIs(t, err, ErrInvalidChannelIdentityName)

	// 3. Upsert custom animal & bilingual display name.
	saved, err := UpsertChannelIdentity(context.Background(), ch.Id, "snow_leopard", "极地雪豹", "Alpine Leopard")
	require.NoError(t, err)
	require.True(t, saved.Customized)
	require.Equal(t, "snow_leopard", saved.AnimalKey)
	require.Equal(t, "极地雪豹", saved.DisplayName)
	require.Equal(t, "Alpine Leopard", saved.DisplayNameEn)
	require.Positive(t, saved.UpdatedAt)

	resolved, err = ResolveChannelIdentities(context.Background(), []*Channel{&ch})
	require.NoError(t, err)
	require.Equal(t, saved, resolved[ch.Id])

	// 4. Update existing customization (conflict upsert path across dialects).
	updated, err := UpsertChannelIdentity(context.Background(), ch.Id, "kingfisher", "", "")
	require.NoError(t, err)
	require.Equal(t, "kingfisher", updated.AnimalKey)
	require.Equal(t, "翠鸟", updated.DisplayName)
	require.Equal(t, "Kingfisher", updated.DisplayNameEn)

	// 5. Channel generation change invalidates stale identity row.
	require.NoError(t, DB.Model(&Channel{}).Where("id = ?", ch.Id).Update("created_time", 1800000999).Error)
	ch.CreatedTime = 1800000999
	resolved, err = ResolveChannelIdentities(context.Background(), []*Channel{&ch})
	require.NoError(t, err)
	require.False(t, resolved[ch.Id].Customized)
	require.Equal(t, def.AnimalKey, resolved[ch.Id].AnimalKey)

	// 6. Reset removes row and returns default.
	reset, err := DeleteChannelIdentity(context.Background(), ch.Id)
	require.NoError(t, err)
	require.False(t, reset.Customized)
	require.Equal(t, def.AnimalKey, reset.AnimalKey)

	// 7. Deleting a channel cleans up its ChannelIdentity row in the same transaction.
	_, err = UpsertChannelIdentity(context.Background(), ch.Id, "giant_panda", "国宝熊猫", "Giant Panda")
	require.NoError(t, err)
	deleted, err := DeleteChannels([]int{ch.Id})
	require.NoError(t, err)
	require.Len(t, deleted, 1)
	var remaining int64
	require.NoError(t, DB.Model(&ChannelIdentity{}).Where("channel_id = ?", ch.Id).Count(&remaining).Error)
	require.Zero(t, remaining)
}
