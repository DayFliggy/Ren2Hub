package model

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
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
		require.False(t, seen[def.AnimalKey], "first cycle of IDs must map without species collision (id=%d key=%s)", id, def.AnimalKey)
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
	require.NoError(t, DB.AutoMigrate(&ChannelIdentity{}, &UpstreamAccount{}, &UpstreamChannelBinding{}, &UpstreamAccountIdentity{}, &Option{}))
	t.Cleanup(func() {
		require.NoError(t, DB.Migrator().DropTable(&ChannelIdentity{}, &UpstreamAccountIdentity{}, &UpstreamChannelBinding{}, &UpstreamAccount{}, &Option{}))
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
	t.Run("account ownership", testAccountIdentityOwnership)
	t.Run("ownership changes serialize channel writes", testChannelIdentityBindingRace)
	require.NoError(t, DB.Migrator().DropTable(&ChannelIdentity{}))
	_, err = ResolveChannelIdentities(t.Context(), []*Channel{{Id: 11}})
	require.Error(t, err, "missing identity storage must fail closed")
}

func testAccountIdentityOwnership(t *testing.T) {
	ctx := context.Background()
	a := UpstreamAccount{ID: 1, CredentialUID: "Provider-A", Name: "provider", Platform: "newapi", Status: "active"}
	require.NoError(t, CreateUpstreamAccount(&a))
	channels := []*Channel{{Id: 11, CreatedTime: 101}, {Id: 22, CreatedTime: 102}}
	for i, ch := range channels {
		require.NoError(t, DB.Create(ch).Error)
		_, err := UpsertChannelIdentity(ctx, ch.Id, []string{"orca", "kingfisher"}[i], "", "")
		require.NoError(t, err)
		require.NoError(t, DB.Model(&ChannelIdentity{}).Where("channel_id = ?", ch.Id).UpdateColumn("updated_at", 100+i).Error)
		binding := &UpstreamChannelBinding{AccountID: a.ID, ChannelID: ch.Id, ChannelCreatedTime: ch.CreatedTime, RemoteKeyID: i + 1}
		require.NoError(t, BindUpstreamChannel(binding, func(*Channel) error { return nil }))
	}
	check := func(key string, customized bool) {
		t.Helper()
		rows, err := ResolveChannelIdentities(ctx, channels)
		require.NoError(t, err)
		for _, ch := range channels {
			row := rows[ch.Id]
			require.Equal(t, ch.Id, row.ChannelID)
			require.Equal(t, key, row.AnimalKey)
			require.Equal(t, "upstream", row.Source)
			require.Equal(t, customized, row.Customized)
		}
	}
	check("red_fox", false)
	_, err := UpsertChannelIdentity(ctx, 11, "red_fox", "", "")
	require.ErrorIs(t, err, ErrChannelIdentityManaged)
	_, err = DeleteChannelIdentity(ctx, 11)
	require.ErrorIs(t, err, ErrChannelIdentityManaged)

	// The newest invalid row must lose to valid rows tied on updated_at.
	require.NoError(t, DB.Create(&UpstreamAccountIdentity{AccountID: a.ID, AccountCredentialUID: "provider-a", AnimalKey: "orca"}).Error)
	check("red_fox", false)
	account, err := GetManagedUpstreamAccount(ctx, a.ID)
	require.NoError(t, err)
	require.Equal(t, defaultAccountIdentity(a.ID), account.Identity())
	for _, id := range []int{33, 44, 55} {
		require.NoError(t, DB.Create(&Channel{Id: id, CreatedTime: 103}).Error)
		require.NoError(t, DB.Create(&UpstreamChannelBinding{AccountID: a.ID, ChannelID: id, ChannelCreatedTime: 103, RemoteKeyID: id}).Error)
		rec := ChannelIdentity{ChannelID: id, ChannelCreatedTime: 103, AnimalKey: "giant_panda", UpdatedAt: 101}
		switch id {
		case 44:
			rec.DisplayName, rec.UpdatedAt = "bad\nname", 102
		case 55:
			rec.DisplayNameEn, rec.UpdatedAt = strings.Repeat("x", 49), 103
		}
		require.NoError(t, DB.Create(&rec).Error)
	}
	// Keep an existing customization for a current account generation.
	other := UpstreamAccount{ID: 2, Name: "customized", Platform: "newapi"}
	require.NoError(t, CreateUpstreamAccount(&other))
	_, err = UpsertUpstreamAccountIdentity(ctx, other.ID, "snow_leopard", "", "")
	require.NoError(t, err)
	require.NoError(t, DB.Create(&Channel{Id: 66, CreatedTime: 104}).Error)
	require.NoError(t, DB.Create(&UpstreamChannelBinding{AccountID: other.ID, ChannelID: 66, ChannelCreatedTime: 104, RemoteKeyID: 66}).Error)
	require.NoError(t, DB.Create(&ChannelIdentity{ChannelID: 66, ChannelCreatedTime: 104, AnimalKey: "orca"}).Error)
	for _, target := range []string{"UpstreamAccountIdentity", "Option"} {
		failure := errors.New("migration write failed")
		require.NoError(t, DB.Callback().Create().Before("gorm:create").Register("test:identity_insert", func(tx *gorm.DB) {
			if tx.Statement.Schema != nil && tx.Statement.Schema.Name == target {
				tx.AddError(failure)
			}
		}))
		err = migrateUpstreamAccountIdentities(DB)
		require.NoError(t, DB.Callback().Create().Remove("test:identity_insert"))
		require.ErrorIs(t, err, failure)
		var prior UpstreamAccountIdentity
		require.NoError(t, DB.First(&prior, a.ID).Error)
		require.Equal(t, "provider-a", prior.AccountCredentialUID)
		var markers int64
		require.NoError(t, DB.Model(&Option{}).Count(&markers).Error)
		require.Zero(t, markers)
	}
	require.NoError(t, migrateUpstreamAccountIdentities(DB))
	check("kingfisher", true)
	accounts, err := ListManagedUpstreamAccounts(ctx)
	require.NoError(t, err)
	require.Len(t, accounts, 2)
	require.Equal(t, int64(101), accounts[0].Identity().UpdatedAt)
	require.Equal(t, "snow_leopard", accounts[1].Identity().AnimalKey)
	// Interleave deletion immediately after the account query. The read must
	// still have the old mapping, while the next read must see no account.
	readCtx, cancel := context.WithCancel(ctx)
	defer cancel()
	require.NoError(t, DB.Callback().Query().After("gorm:query").Register("test:delete_after_read", func(tx *gorm.DB) {
		if tx.Statement.Context == readCtx {
			tx.AddError(DeleteUpstreamAccount(other.ID))
		}
	}))
	beforeDelete, err := GetManagedUpstreamAccount(readCtx, other.ID)
	require.NoError(t, DB.Callback().Query().Remove("test:delete_after_read"))
	require.NoError(t, err)
	require.Equal(t, "snow_leopard", beforeDelete.Identity().AnimalKey)
	_, err = GetManagedUpstreamAccount(ctx, other.ID)
	require.ErrorIs(t, err, gorm.ErrRecordNotFound)
	_, err = UpsertUpstreamAccountIdentity(ctx, a.ID, "invalid", "", "")
	require.ErrorIs(t, err, ErrInvalidAnimalKey)
	_, err = UpsertUpstreamAccountIdentity(ctx, a.ID, "orca", "", "bad\nname")
	require.ErrorIs(t, err, ErrInvalidChannelIdentityName)
	check("kingfisher", true)
	saved, err := UpsertUpstreamAccountIdentity(ctx, a.ID, "giant_panda", "  熊猫  ", "")
	require.NoError(t, err)
	require.Equal(t, "熊猫", saved.DisplayNameEn)
	require.Equal(t, "熊猫", saved.CustomDisplayName)
	require.Empty(t, saved.CustomDisplayNameEn)
	check("giant_panda", true)
	saved, err = UpsertUpstreamAccountIdentity(ctx, a.ID, "orca", "", "")
	require.NoError(t, err)
	require.Equal(t, "Orca", saved.DisplayNameEn)
	require.Empty(t, saved.CustomDisplayName)
	require.Empty(t, saved.CustomDisplayNameEn)
	check("orca", true)
	for range 2 {
		_, err = DeleteUpstreamAccountIdentity(ctx, a.ID)
		require.NoError(t, err)
	}
	require.NoError(t, migrateUpstreamAccountIdentities(DB))
	check("red_fox", false)
	require.NoError(t, DB.Create(&UpstreamAccountIdentity{AccountID: a.ID, AccountCredentialUID: "old-account", AnimalKey: "orca"}).Error)
	check("red_fox", false)
	require.NoError(t, DeleteUpstreamBinding(a.ID, 11))
	rows, err := ResolveChannelIdentities(ctx, channels)
	require.NoError(t, err)
	require.Equal(t, "orca", rows[11].AnimalKey)
	require.Equal(t, "channel", rows[11].Source)
	require.Equal(t, "red_fox", rows[22].AnimalKey)
	require.NoError(t, DB.Model(&Channel{}).Where("id = ?", 22).UpdateColumn("created_time", 777).Error)
	channels[1].CreatedTime = 777
	rows, err = ResolveChannelIdentities(ctx, channels)
	require.NoError(t, err)
	require.Equal(t, DefaultChannelIdentity(22), rows[22])

	start := make(chan struct{})
	written := make(chan error, 1)
	go func() {
		<-start
		_, err := UpsertUpstreamAccountIdentity(ctx, a.ID, "snow_leopard", "", "")
		written <- err
	}()
	close(start)
	err = DeleteUpstreamAccount(a.ID)
	writeErr := <-written
	require.NoError(t, err)
	if writeErr != nil {
		require.ErrorIs(t, writeErr, gorm.ErrRecordNotFound)
	}
	var count int64
	require.NoError(t, DB.Model(&UpstreamAccountIdentity{}).Count(&count).Error)
	require.Zero(t, count)
	_, err = DeleteUpstreamAccountIdentity(ctx, a.ID)
	require.ErrorIs(t, err, gorm.ErrRecordNotFound)
}

func testChannelIdentityBindingRace(t *testing.T) {
	account := UpstreamAccount{ID: 3, Name: "binding", Platform: "newapi"}
	require.NoError(t, CreateUpstreamAccount(&account))
	ch := Channel{Id: 77, CreatedTime: 77}
	require.NoError(t, DB.Create(&ch).Error)
	for _, reverify := range []bool{false, true} {
		if reverify {
			ch.CreatedTime++
			require.NoError(t, DB.Model(&ch).UpdateColumn("created_time", ch.CreatedTime).Error)
		}
		_, err := UpsertChannelIdentity(t.Context(), ch.Id, "orca", "", "")
		require.NoError(t, err)
		writing, done := make(chan struct{}), make(chan error, 1)
		verify := func(*Channel) error {
			// Begin the standalone operation while the binding transaction owns the channel.
			go func() {
				close(writing)
				var writeErr error
				if reverify {
					_, writeErr = DeleteChannelIdentity(t.Context(), ch.Id)
				} else {
					_, writeErr = UpsertChannelIdentity(t.Context(), ch.Id, "kingfisher", "", "")
				}
				done <- writeErr
			}()
			<-writing
			return nil
		}
		if reverify {
			_, err = ReverifyUpstreamBinding(account.ID, ch.Id, "active", verify)
		} else {
			err = BindUpstreamChannel(&UpstreamChannelBinding{AccountID: account.ID, ChannelID: ch.Id, ChannelCreatedTime: ch.CreatedTime, RemoteKeyID: 1}, verify)
		}
		require.NoError(t, err)
		require.ErrorIs(t, <-done, ErrChannelIdentityManaged)
	}
	require.NoError(t, DeleteUpstreamAccount(account.ID))
	rows, err := ResolveChannelIdentities(t.Context(), []*Channel{&ch})
	require.NoError(t, err)
	require.Equal(t, "orca", rows[ch.Id].AnimalKey)
}
