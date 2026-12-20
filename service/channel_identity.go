package service

import (
	"context"
	"sort"

	"github.com/QuantumNous/new-api/model"
)

// AdminChannelIdentityItem combines admin-only channel metadata with its
// resolved public animal identity and optional upstream account link.
type AdminChannelIdentityItem struct {
	ChannelID         int    `json:"channel_id"`
	ChannelName       string `json:"channel_name"`
	ChannelType       int    `json:"channel_type"`
	ChannelStatus     int    `json:"channel_status"`
	UpstreamAccountID int    `json:"upstream_account_id"`
	AnimalKey         string `json:"animal_key"`
	DisplayName       string `json:"display_name"`
	DisplayNameEn     string `json:"display_name_en"`
	Customized        bool   `json:"customized"`
	UpdatedAt         int64  `json:"updated_at"`
}

// AdminChannelIdentityList is the payload for GET /api/admin/channel-identities.
type AdminChannelIdentityList struct {
	Species []model.AnimalSpecies      `json:"species"`
	Items   []AdminChannelIdentityItem `json:"items"`
}

func ListAdminChannelIdentities(ctx context.Context, filterIDs []int) (AdminChannelIdentityList, error) {
	query := model.DB.WithContext(ctx).Model(&model.Channel{}).
		Select("id", "name", "type", "status", "created_time").
		Order("id asc")
	if len(filterIDs) > 0 {
		query = query.Where("id IN ?", filterIDs)
	}
	var channels []*model.Channel
	if err := query.Find(&channels).Error; err != nil {
		return AdminChannelIdentityList{}, err
	}
	identities, err := model.ResolveChannelIdentities(ctx, channels)
	if err != nil {
		return AdminChannelIdentityList{}, err
	}
	ids := make([]int, 0, len(channels))
	for _, ch := range channels {
		if ch != nil && ch.Id > 0 {
			ids = append(ids, ch.Id)
		}
	}
	accountByChannel := map[int]int{}
	if len(ids) > 0 && model.DB.Migrator().HasTable(&model.UpstreamChannelBinding{}) {
		if bindings, bindErr := model.ListUpstreamBindingsForChannels(ids); bindErr == nil {
			for _, b := range bindings {
				accountByChannel[b.ChannelID] = b.AccountID
			}
		}
	}
	items := make([]AdminChannelIdentityItem, 0, len(channels))
	for _, ch := range channels {
		if ch == nil || ch.Id <= 0 {
			continue
		}
		idn := identities[ch.Id]
		items = append(items, AdminChannelIdentityItem{
			ChannelID:         ch.Id,
			ChannelName:       ch.Name,
			ChannelType:       ch.Type,
			ChannelStatus:     ch.Status,
			UpstreamAccountID: accountByChannel[ch.Id],
			AnimalKey:         idn.AnimalKey,
			DisplayName:       idn.DisplayName,
			DisplayNameEn:     idn.DisplayNameEn,
			Customized:        idn.Customized,
			UpdatedAt:         idn.UpdatedAt,
		})
	}
	sort.Slice(items, func(i, j int) bool { return items[i].ChannelID < items[j].ChannelID })
	return AdminChannelIdentityList{
		Species: model.BuiltInAnimalSpecies(),
		Items:   items,
	}, nil
}

func UpdateChannelIdentity(ctx context.Context, channelID int, animalKey, displayName, displayNameEn string) (model.ResolvedChannelIdentity, error) {
	resolved, err := model.UpsertChannelIdentity(ctx, channelID, animalKey, displayName, displayNameEn)
	if err != nil {
		return model.ResolvedChannelIdentity{}, err
	}
	routeObservations.configVersion.Add(2)
	return resolved, nil
}

func ResetChannelIdentity(ctx context.Context, channelID int) (model.ResolvedChannelIdentity, error) {
	resolved, err := model.DeleteChannelIdentity(ctx, channelID)
	if err != nil {
		return model.ResolvedChannelIdentity{}, err
	}
	routeObservations.configVersion.Add(2)
	return resolved, nil
}
