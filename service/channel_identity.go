package service

import (
	"context"

	"github.com/QuantumNous/new-api/model"
)

// AdminChannelIdentityItem combines admin-only channel metadata with its
// resolved public animal identity and optional upstream account link.
type AdminChannelIdentityItem struct {
	ChannelID           int    `json:"channel_id"`
	ChannelName         string `json:"channel_name"`
	ChannelType         int    `json:"channel_type"`
	ChannelStatus       int    `json:"channel_status"`
	UpstreamAccountID   int    `json:"upstream_account_id"`
	AnimalKey           string `json:"animal_key"`
	DisplayName         string `json:"display_name"`
	DisplayNameEn       string `json:"display_name_en"`
	CustomDisplayName   string `json:"custom_display_name"`
	CustomDisplayNameEn string `json:"custom_display_name_en"`
	Customized          bool   `json:"customized"`
	Source              string `json:"source"`
	UpdatedAt           int64  `json:"updated_at"`
}

// AdminChannelIdentityList is the payload for GET /api/admin/channel-identities.
type AdminChannelIdentityList struct {
	Species []model.AnimalSpecies      `json:"species"`
	Items   []AdminChannelIdentityItem `json:"items"`
}

func ListAdminChannelIdentities(ctx context.Context, filterIDs []int) (AdminChannelIdentityList, error) {
	channels, identities, err := model.ReadAdminChannelIdentities(ctx, filterIDs)
	if err != nil {
		return AdminChannelIdentityList{}, err
	}
	items := make([]AdminChannelIdentityItem, 0, len(channels))
	for _, ch := range channels {
		if ch == nil || ch.Id <= 0 {
			continue
		}
		idn := identities[ch.Id]
		items = append(items, AdminChannelIdentityItem{
			ChannelID:           ch.Id,
			ChannelName:         ch.Name,
			ChannelType:         ch.Type,
			ChannelStatus:       ch.Status,
			UpstreamAccountID:   idn.AccountID,
			Source:              idn.Source,
			AnimalKey:           idn.AnimalKey,
			DisplayName:         idn.DisplayName,
			DisplayNameEn:       idn.DisplayNameEn,
			CustomDisplayName:   idn.CustomDisplayName,
			CustomDisplayNameEn: idn.CustomDisplayNameEn,
			Customized:          idn.Customized,
			UpdatedAt:           idn.UpdatedAt,
		})
	}
	return AdminChannelIdentityList{
		Species: model.BuiltInAnimalSpecies(),
		Items:   items,
	}, nil
}

func identityChanged(resolved model.ResolvedChannelIdentity, err error) (model.ResolvedChannelIdentity, error) {
	if err == nil {
		routeObservations.configVersion.Add(2)
	}
	return resolved, err
}

func UpdateChannelIdentity(ctx context.Context, channelID int, animalKey, displayName, displayNameEn string) (model.ResolvedChannelIdentity, error) {
	return identityChanged(model.UpsertChannelIdentity(ctx, channelID, animalKey, displayName, displayNameEn))
}

func ResetChannelIdentity(ctx context.Context, channelID int) (model.ResolvedChannelIdentity, error) {
	return identityChanged(model.DeleteChannelIdentity(ctx, channelID))
}

func GetUpstreamAccountIdentity(ctx context.Context, accountID int) (model.ResolvedChannelIdentity, error) {
	account, err := model.GetManagedUpstreamAccount(ctx, accountID)
	if err != nil {
		return model.ResolvedChannelIdentity{}, err
	}
	return account.Identity(), nil
}

func UpdateUpstreamAccountIdentity(ctx context.Context, accountID int, key, zh, en string) (model.ResolvedChannelIdentity, error) {
	return identityChanged(model.UpsertUpstreamAccountIdentity(ctx, accountID, key, zh, en))
}

func ResetUpstreamAccountIdentity(ctx context.Context, accountID int) (model.ResolvedChannelIdentity, error) {
	return identityChanged(model.DeleteUpstreamAccountIdentity(ctx, accountID))
}
