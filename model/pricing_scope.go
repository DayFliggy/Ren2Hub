package model

import (
	"maps"
	"slices"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/pkg/jsplugin"
	"github.com/QuantumNous/new-api/relaykit/dto"
	"github.com/QuantumNous/new-api/setting/billing_setting"
)

// Price scopes describe possible paths, never the winner of a request. In
// particular, registering a provider does not bind a channel to its prices.
type priceScope struct {
	ordinary  priceBindings
	providers map[string]*priceBindings
	declared  string
	plugins   []*jsplugin.LoadedPlugin
}

type priceBindings struct {
	ids []int
}

func (b *priceBindings) add(a AbilityWithChannel) {
	if !slices.Contains(b.ids, a.ChannelId) {
		b.ids = append(b.ids, a.ChannelId)
	}
}

func pricingProviders(g *jsplugin.RoutingGeneration, name string) (string, []*jsplugin.LoadedPlugin) {
	declared, ok := g.CanonicalModel(name)
	if !ok {
		if target, found := ResolveTaskModelAlias(g, name); found && target.Declared != "" {
			declared = target.Declared
		} else {
			return name, nil
		}
	}
	return declared, g.PluginsByModel(declared)
}

// ChannelServesTaskPlugin applies the same binding rule to a live endpoint
// candidate and to the channel metadata read alongside enabled abilities.
func ChannelServesTaskPlugin(channelType int, setting dto.ChannelSettings, plugin *jsplugin.LoadedPlugin) bool {
	if channelType == constant.ChannelTypeTaskPlugin || channelType == constant.ChannelTypeNewAPI {
		return setting.BindsTaskPlugin(plugin.Meta.Key)
	}
	return slices.Contains(plugin.Meta.ChannelTypes, channelType)
}

func pricingScopes(g *jsplugin.RoutingGeneration, abilities []AbilityWithChannel) map[string]*priceScope {
	scopes := make(map[string]*priceScope)
	settings := make(map[int]dto.ChannelSettings)
	routeToggles := make(map[int]map[string]bool)
	for _, a := range abilities {
		scope := scopes[a.Model]
		if scope == nil {
			declared, providers := pricingProviders(g, a.Model)
			scope = &priceScope{declared: declared, plugins: providers, providers: make(map[string]*priceBindings, len(providers))}
			for _, p := range providers {
				scope.providers[p.Meta.Key] = &priceBindings{}
			}
			scopes[a.Model] = scope
		}
		setting, loaded := settings[a.ChannelId]
		if !loaded && a.TaskSetting != nil && *a.TaskSetting != "" {
			if err := common.UnmarshalJsonStr(*a.TaskSetting, &setting); err != nil {
				common.SysLog(common.LogText("failed to unmarshal setting: channel_id=%d, error=%v", a.ChannelId, err))
				continue
			}
			if a.PluginSettings != nil && *a.PluginSettings != "" {
				var other dto.ChannelOtherSettings
				if err := common.UnmarshalJsonStr(*a.PluginSettings, &other); err != nil {
					common.SysLog(common.LogText("failed to unmarshal setting: channel_id=%d, error=%v", a.ChannelId, err))
					continue
				}
				routeToggles[a.ChannelId] = other.PluginRoutes
			}
			settings[a.ChannelId] = setting
		}
		claimed, relays := false, false
		for _, p := range scope.plugins {
			if !ChannelServesTaskPlugin(a.ChannelType, setting, p) {
				continue
			}
			claimed = true
			relays = relays || len(jsplugin.ModelRelayRoutes(p.Meta, routeToggles[a.ChannelId], a.Model, scope.declared)) > 0
			scope.providers[p.Meta.Key].add(a)
		}
		if !claimed && a.ChannelType == constant.ChannelTypeTaskPlugin {
			if p, ok := g.Get(setting.TaskPluginKey); ok {
				relays = len(jsplugin.ModelRelayRoutes(p.Meta, routeToggles[a.ChannelId], a.Model, scope.declared)) > 0
			}
		}
		if relays || (!claimed && a.ChannelType != constant.ChannelTypeTaskPlugin) {
			scope.ordinary.add(a)
		}
	}
	return scopes
}

// ProviderTaskPriced checks a single executing provider, without borrowing a price from another provider.
func ProviderTaskPriced(p *jsplugin.LoadedPlugin, name, mapped string) bool {
	relays := p.Meta.RelaysModel(name)
	price := billing_setting.ResolveTaskPrice(p.Meta.Key, name, mapped, relays)
	schema, _ := p.Meta.UsageForModels(mapped, name)
	return price.Issue(relays, schema) == ""
}

// ForChannels projects the shared snapshot without modifying the cache. A nil
// scope requests all enabled channels. An empty non-nil scope permits none.
func (p Pricing) ForChannels(ids []int) Pricing {
	if p.taskScope == nil || len(p.taskScope.plugins) == 0 {
		return p
	}
	visible := func(bound []int) bool {
		if ids == nil {
			return len(bound) > 0
		}
		return slices.ContainsFunc(bound, func(id int) bool { return slices.Contains(ids, id) })
	}
	p.OrdinaryPricing = visible(p.taskScope.ordinary.ids) && billing_setting.CurrentPrice(p.ModelName, "").Ordinary()
	variants := p.BillingPluginVariants
	p.BillingPluginVariants = nil
	p.BillingPluginUsageSchemas = maps.Clone(p.BillingPluginUsageSchemas)
	priced := p.OrdinaryPricing
	for _, provider := range p.taskScope.plugins {
		if visible(p.taskScope.providers[provider.Meta.Key].ids) && ProviderTaskPriced(provider, p.ModelName, p.taskScope.declared) {
			priced = true
			break
		}
	}
	for _, v := range variants {
		if visible(v.channelIDs) {
			p.BillingPluginVariants = append(p.BillingPluginVariants, v)
			continue
		}
		if p.BillingPluginUsageSchemas == nil {
			p.BillingPluginUsageSchemas = make(map[string]map[string]jsplugin.UsageFieldSchema)
		}
		p.BillingPluginUsageSchemas[v.PluginKey] = v.BillingUsageSchema
	}
	// A visible override does not make an unrelated model-level rate available.
	// Keep the base only for a visible ordinary path or an inherited rate.
	inherits := slices.ContainsFunc(p.BillingPluginVariants, func(v PricingPluginVariant) bool {
		return v.BillingMode == billing_setting.BillingModeRatio
	})
	p.PriceUnavailable = !priced
	if !priced || (!p.OrdinaryPricing && len(p.BillingPluginVariants) > 0 && !inherits) {
		p.BillingMode, p.BillingExpr = "", ""
		p.QuotaType, p.ModelPrice, p.ModelRatio = 0, 0, 0
	}
	return p
}

// HasTaskProviders distinguishes channel-scoped pricing from ordinary model configuration.
func (p Pricing) HasTaskProviders() bool { return p.taskScope != nil && len(p.taskScope.plugins) > 0 }
