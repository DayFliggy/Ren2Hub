package service

import (
	"errors"
	"slices"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/model"
	"github.com/gin-gonic/gin"
)

// PluginReadChannels uses the token's route snapshot without reserving a relay
// slot. Opaque upstream resources cannot be narrowed to a set of models.
func PluginReadChannels(c *gin.Context, upstream bool, pin int) ([]*model.Channel, map[int][]string, error) {
	scope, err := requestRouteScope(c)
	if err != nil {
		return nil, nil, err
	}
	if upstream && (scope.limitsEnabled || common.GetContextKeyBool(c, constant.ContextKeyTokenModelLimitEnabled)) {
		return nil, nil, ErrPluginReadRestricted
	}
	rows, advertised, err := model.ReadRouteChannelsAndModels(c.Request.Context())
	if err != nil {
		return nil, nil, err
	}
	var channels []*model.Channel
	for _, row := range rows {
		if row.Type != constant.ChannelTypeTaskPlugin || (pin != 0 && row.Id != pin) || routeChannelReason(row, scope.route, true) != "" {
			continue
		}
		declared := row.GetModels()
		names := slices.DeleteFunc(advertised[row.Id], func(name string) bool { return !slices.Contains(declared, name) })
		if len(names) == 0 {
			continue
		}
		advertised[row.Id] = visibleRouteModels(names, scope.limitsEnabled, scope.limits)
		channels = append(channels, row)
	}
	if scope.route.EffectiveMode() == model.TokenRouteOrdered {
		orderSelectedChannels(channels, scope.route)
	} else if upstream {
		orderAutomaticRoutes(channels, c.GetString(common.RequestIdKey), "", 0, false)
	}
	return channels, advertised, nil
}

var ErrPluginReadRestricted = errors.New("plugin resource cannot enforce model limits")
