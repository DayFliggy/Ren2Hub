package service

import (
	"errors"
	"fmt"
	"maps"
	"math"
	"slices"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/setting/operation_setting"
	"github.com/QuantumNous/new-api/setting/ratio_setting"
	"github.com/shopspring/decimal"
	"gorm.io/gorm"
)

const (
	ProfitStatusOK      = "ok"
	ProfitStatusFail    = "fail"
	ProfitStatusUnknown = "unknown"

	ProfitUpstreamSourceAuto     = "auto"
	ProfitUpstreamSourceManual   = "manual"
	ProfitUpstreamSourceFallback = "fallback"

	ProfitRechargeSourceChannel = "channel"
	ProfitRechargeSourceAccount = "account"
	ProfitRechargeSourceGlobal  = "global"

	ProfitExchangeSourceEpayPrice       = "epay_price"
	ProfitExchangeSourceUSDExchangeRate = "usd_exchange_rate"

	profitInputsCacheTTL       = 60 * time.Second
	profitLoadFailureBackoff   = 10 * time.Second
	profitWarnLogInterval      = 5 * time.Minute
	profitUnknownModelSentinel = "__unknown_cost__"
)

var (
	profitHundred = decimal.NewFromInt(100)
	profitOne     = decimal.NewFromInt(1)

	// ErrProfitTargetRatioUnavailable is returned when an active binding's synced channel_ratio
	// cannot be projected (e.g. Sub2API pre-probe failed), preventing un-gated sync commits.
	ErrProfitTargetRatioUnavailable = errors.New("profit_target_ratio_unavailable")
)

// ResolveSiteChargePriceCNY reads the native site CNY-per-USD revenue rate automatically.
// Primary source is operation_setting.Price (actual payment pricing used by top-up orders);
// if non-positive, it falls back to operation_setting.USDExchangeRate.
func ResolveSiteChargePriceCNY() (decimal.Decimal, string, bool) {
	if p := operation_setting.Price; !math.IsNaN(p) && !math.IsInf(p, 0) && p > 0 {
		return decimal.NewFromFloat(p), ProfitExchangeSourceEpayPrice, true
	}
	if r := operation_setting.USDExchangeRate; !math.IsNaN(r) && !math.IsInf(r, 0) && r > 0 {
		return decimal.NewFromFloat(r), ProfitExchangeSourceUSDExchangeRate, true
	}
	return decimal.Zero, "", false
}

// ResolveEffectiveBonusRate returns the top-up bonus rate (as a decimal fraction, e.g. 0.05 for 5%)
// used in net revenue calculation. In auto_cap mode, inactive bonus settings contribute 0;
// active settings contribute the maximum reachable rate capped by CapRate.
func ResolveEffectiveBonusRate(settings *model.ProfitControlSettings, bonus *model.TopUpBonusSettings) (decimal.Decimal, string) {
	if settings == nil {
		return decimal.Zero, model.ProfitBonusModeAutoCap
	}
	if settings.Config.BonusMode == model.ProfitBonusModeManual {
		return settings.ManualBonusPercent.Div(profitHundred), model.ProfitBonusModeManual
	}
	if bonus == nil || !bonus.Active() {
		return decimal.Zero, model.ProfitBonusModeAutoCap
	}
	sum := bonus.FixedRate
	if bonus.Amount.Mode == model.TopUpBonusModeOn && len(bonus.Amount.Tiers) > 0 {
		sum = sum.Add(bonus.Amount.Tiers[len(bonus.Amount.Tiers)-1].Rate)
	}
	if bonus.Site.Mode == model.TopUpBonusModeOn && len(bonus.Site.Tiers) > 0 {
		sum = sum.Add(bonus.Site.Tiers[len(bonus.Site.Tiers)-1].Rate)
	}
	personalMax := decimal.Zero
	for _, table := range []model.TopUpBonusTable{bonus.Day, bonus.Week, bonus.Month} {
		if table.Mode == model.TopUpBonusModeOn && len(table.Tiers) > 0 {
			top := table.Tiers[len(table.Tiers)-1].Rate
			if top.GreaterThan(personalMax) {
				personalMax = top
			}
		}
	}
	sum = sum.Add(personalMax)
	if sum.GreaterThan(bonus.CapRate) {
		sum = bonus.CapRate
	}
	return sum, model.ProfitBonusModeAutoCap
}

// ProfitCostBasis is the resolved upstream cost basis for one channel.
type ProfitCostBasis struct {
	Known               bool   `json:"known"`
	UpstreamRatio       string `json:"upstream_ratio"`
	UpstreamRatioSource string `json:"upstream_ratio_source"`
	UpstreamRatioStale  bool   `json:"upstream_ratio_stale"`
	PeakApplied         bool   `json:"peak_applied"`
	RechargePriceCNY    string `json:"recharge_price_cny"`
	RechargePriceSource string `json:"recharge_price_source"`
	BaseCostCNY         string `json:"base_cost_cny"`
	UnknownReason       string `json:"unknown_reason,omitempty"`

	upstreamRatioSet bool
	upstreamRatioDec decimal.Decimal
	rechargePriceDec decimal.Decimal
}

type ProfitModelVerdict struct {
	Model      string `json:"model"`
	PriceRatio string `json:"price_ratio"`
	CostCNY    string `json:"cost_cny"`
	MarginPct  string `json:"margin_percent"`
	Status     string `json:"status"`

	costDec decimal.Decimal
}

type ProfitChannelVerdict struct {
	ChannelID           int                  `json:"channel_id"`
	ChannelName         string               `json:"channel_name"`
	ChannelStatus       int                  `json:"channel_status"`
	ChannelType         int                  `json:"channel_type"`
	ChannelRatio        string               `json:"channel_ratio"`
	BoundAccountID      int                  `json:"bound_account_id,omitempty"`
	BoundAccountName    string               `json:"bound_account_name,omitempty"`
	RatioSyncEnabled    bool                 `json:"ratio_sync_enabled"`
	RatioSyncFactor     string               `json:"ratio_sync_factor,omitempty"`
	Exempt              bool                 `json:"exempt"`
	TargetMarginPercent string               `json:"target_margin_percent"`
	BufferPercent       string               `json:"buffer_percent"`
	EnforceMode         string               `json:"enforce_mode"`
	AllFailPolicy       string               `json:"all_fail_policy"`
	CostShare           string               `json:"cost_share"`
	NetRevenueCNY       string               `json:"net_revenue_cny"`
	CostCapCNY          string               `json:"cost_cap_cny"`
	WorstCostCNY        string               `json:"worst_cost_cny"`
	WorstMarginPercent  string               `json:"worst_margin_percent"`
	MinSafeFactor       string               `json:"min_safe_factor,omitempty"`
	Status              string               `json:"status"`
	Basis               ProfitCostBasis      `json:"basis"`
	FailingModels       []string             `json:"failing_models"`
	ModelVerdicts       []ProfitModelVerdict `json:"model_verdicts,omitempty"`

	costCapDec    decimal.Decimal
	baseCostDec   decimal.Decimal
	baseStatus    string
	modelStatuses map[string]profitModelRouteEntry
}

type profitModelRouteEntry struct {
	status string
	cost   decimal.Decimal
	known  bool
}

type ProfitMatrixView struct {
	Enabled               bool                   `json:"enabled"`
	ConfigVersion         int64                  `json:"config_version"`
	GeneratedAt           int64                  `json:"generated_at"`
	SiteChargePriceCNY    string                 `json:"site_charge_price_cny"`
	SiteChargePriceSource string                 `json:"site_charge_price_source"`
	ExchangeRateValid     bool                   `json:"exchange_rate_valid"`
	PaymentFeePercent     string                 `json:"payment_fee_percent"`
	EffectiveBonusPercent string                 `json:"effective_bonus_percent"`
	BonusSource           string                 `json:"bonus_source"`
	AffiliateCostPercent  string                 `json:"affiliate_cost_percent"`
	NetRevenueFactor      string                 `json:"net_revenue_factor"`
	MarginCompose         string                 `json:"margin_compose"`
	DefaultEnforceMode    string                 `json:"default_enforce_mode"`
	DefaultAllFailPolicy  string                 `json:"default_all_fail_policy"`
	UnknownCostPolicy     string                 `json:"unknown_cost_policy"`
	Sub2APIPeakPolicy     string                 `json:"sub2api_peak_policy"`
	Channels              []ProfitChannelVerdict `json:"channels"`
	Summary               ProfitMatrixSummary    `json:"summary"`
}

type ProfitMatrixSummary struct {
	Total   int `json:"total"`
	OK      int `json:"ok"`
	Fail    int `json:"fail"`
	Unknown int `json:"unknown"`
	Exempt  int `json:"exempt"`
}

// ProfitChannelDetailView combines editable per-channel config with its live verdict.
type ProfitChannelDetailView struct {
	ModelPriceRatiosValid  bool                      `json:"model_price_ratios_valid"`
	Config                 model.ChannelProfitConfig `json:"config"`
	Configured             bool                      `json:"configured"`
	AccountDefaultPriceCNY string                    `json:"account_default_recharge_price_cny"`
	GlobalDefaultPriceCNY  string                    `json:"global_default_recharge_price_cny"`
	SiteChargePriceCNY     string                    `json:"site_charge_price_cny"`
	SiteChargePriceSource  string                    `json:"site_charge_price_source"`
	EffectiveBonusPercent  string                    `json:"effective_bonus_percent"`
	NetRevenueFactor       string                    `json:"net_revenue_factor"`
	Verdict                ProfitChannelVerdict      `json:"verdict"`
}

// ProfitMarginWarning flags one channel whose pricing or cost falls below the margin floor.
type ProfitMarginWarning struct {
	ChannelID      int      `json:"channel_id"`
	ChannelName    string   `json:"channel_name"`
	ChannelRatio   string   `json:"channel_ratio"`
	CostCapCNY     string   `json:"cost_cap_cny"`
	WorstCostCNY   string   `json:"worst_cost_cny"`
	WorstMarginPct string   `json:"worst_margin_percent"`
	MinSafeFactor  string   `json:"min_safe_factor,omitempty"`
	EnforceMode    string   `json:"enforce_mode"`
	FailingModels  []string `json:"failing_models"`
}

type ProfitChannelRatioOverride struct {
	ChannelID    int    `json:"channel_id"`
	ChannelRatio string `json:"channel_ratio"`
}

type ProfitBindingOverride struct {
	ChannelID        int     `json:"channel_id"`
	RatioSyncEnabled *bool   `json:"ratio_sync_enabled,omitempty"`
	RatioSyncFactor  *string `json:"ratio_sync_factor,omitempty"`
}

type ProfitChannelProfitOverride struct {
	ChannelID int                       `json:"channel_id"`
	Config    model.ChannelProfitConfig `json:"config"`
}

type ProfitAccountPriceOverride struct {
	AccountID               int    `json:"account_id"`
	DefaultRechargePriceCNY string `json:"default_recharge_price_cny"`
}

type ProfitEvaluateRequest struct {
	ChannelRatioOverride  *ProfitChannelRatioOverride  `json:"channel_ratio_override,omitempty"`
	BindingOverride       *ProfitBindingOverride       `json:"binding_override,omitempty"`
	ChannelProfitOverride *ProfitChannelProfitOverride `json:"channel_profit_override,omitempty"`
	AccountPriceOverride  *ProfitAccountPriceOverride  `json:"account_price_override,omitempty"`
	TopUpBonusOverride    *model.TopUpBonusConfig      `json:"topup_bonus_override,omitempty"`
	ProfitConfigOverride  *model.ProfitControlConfig   `json:"profit_config_override,omitempty"`
}

type ProfitEvaluateResult struct {
	Enabled  bool                  `json:"enabled"`
	Blocked  bool                  `json:"blocked"`
	Warnings []ProfitMarginWarning `json:"warnings"`
	Verdict  *ProfitChannelVerdict `json:"verdict,omitempty"`
}

// profitControlInputs is the immutable DB snapshot loaded once per rebuild.
type profitControlInputs struct {
	seq            uint64
	settings       *model.ProfitControlSettings
	topUpBonus     *model.TopUpBonusSettings
	channels       []*model.Channel
	profitConfigs  map[int]*model.ChannelProfitConfig
	upstreamRatios map[int]*model.ChannelUpstreamRatio
	bindings       map[int]*model.UpstreamChannelBinding
	accounts       map[int]*model.UpstreamAccount
	loadedAt       time.Time
}

// WithProfitMutationLock serializes cross-module read-evaluate-commit writes that affect
// profit margins (global profit config, channel profit config, top-up bonus, upstream account
// default recharge price, upstream binding ratio sync, and manual channel ratio edits) on this single-node gateway.
var profitMutationGateMu sync.Mutex

func WithProfitMutationLock(fn func() error) error {
	profitMutationGateMu.Lock()
	defer profitMutationGateMu.Unlock()
	return fn()
}

func formatProfitDecimal(d decimal.Decimal, places int32) string {
	return d.Round(places).String()
}

func computeNetRevenueFactor(siteCharge decimal.Decimal, settings *model.ProfitControlSettings, bonusRate decimal.Decimal) decimal.Decimal {
	payFactor := profitOne.Sub(settings.PaymentFeePercent.Div(profitHundred))
	if payFactor.IsNegative() {
		payFactor = decimal.Zero
	}
	affFactor := profitOne.Sub(settings.AffiliateCostPercent.Div(profitHundred))
	if affFactor.IsNegative() {
		affFactor = decimal.Zero
	}
	bonusDivisor := profitOne.Add(bonusRate)
	if !bonusDivisor.IsPositive() {
		return decimal.Zero
	}
	return siteCharge.Mul(payFactor).Mul(affFactor).Div(bonusDivisor)
}

func resolveChannelUpstreamCostBasis(
	ch *model.Channel,
	profitCfg *model.ChannelProfitConfig,
	ratioRec *model.ChannelUpstreamRatio,
	binding *model.UpstreamChannelBinding,
	account *model.UpstreamAccount,
	settings *model.ProfitControlSettings,
	now time.Time,
) ProfitCostBasis {
	basis := ProfitCostBasis{}
	if profitCfg != nil && !profitCfg.BelongsTo(ch) {
		profitCfg = nil
	}

	// 1. Upstream ratio from channel_upstream_ratios (generation + fingerprint guarded).
	// Legitimate zero ratios (manual 0, resolved 0, or zero peak multiplier) are valid non-negative rates.
	if ratioRec != nil && ratioRec.BelongsTo(ch) {
		fpMatch := ratioRec.CredentialFP == upstreamRatioFingerprint(ch)
		switch ratioRec.Mode {
		case model.UpstreamRatioModeManual:
			if fpMatch && ratioRec.Ratio != "" {
				if parsed, err := decimal.NewFromString(ratioRec.Ratio); err == nil && !parsed.IsNegative() {
					basis.upstreamRatioSet = true
					basis.upstreamRatioDec = parsed
					basis.UpstreamRatio = parsed.String()
					basis.UpstreamRatioSource = ProfitUpstreamSourceManual
				}
			} else if !fpMatch {
				basis.UpstreamRatioStale = true
			}
		case model.UpstreamRatioModeAuto:
			fresh := now.Unix() <= ratioRec.FreshUntil
			if fpMatch && fresh && ratioRec.Ratio != "" {
				resolved, err := decimal.NewFromString(ratioRec.Ratio)
				if err == nil && !resolved.IsNegative() {
					chosen := resolved
					if settings.Config.Sub2APIPeakPolicy == model.ProfitSub2APIPeakEffective && ratioRec.Source == model.UpstreamRatioSourceSub2API {
						sub, reason := storedSub2APIDetail(ratioRec)
						if sub == nil {
							basis.UnknownReason = reason
						} else if eff, ok := sub.effectiveRateAt(now); ok {
							chosen = decimal.NewFromFloat(eff)
							basis.PeakApplied = !chosen.Equal(resolved)
						} else {
							basis.UnknownReason = "invalid_peak_config"
						}
					}
					if basis.UnknownReason == "" {
						basis.upstreamRatioSet = true
						basis.upstreamRatioDec = chosen
						basis.UpstreamRatio = chosen.Round(8).String()
						basis.UpstreamRatioSource = ProfitUpstreamSourceAuto
					}
				}
			} else if !fpMatch || (ratioRec.Ratio != "" && !fresh) {
				basis.UpstreamRatioStale = true
			}
		}
	}

	if !basis.upstreamRatioSet && profitCfg != nil && profitCfg.FallbackUpstreamRatio != "" {
		if fb, err := decimal.NewFromString(profitCfg.FallbackUpstreamRatio); err == nil && fb.IsPositive() {
			basis.upstreamRatioSet = true
			basis.upstreamRatioDec = fb
			basis.UpstreamRatio = fb.String()
			basis.UpstreamRatioSource = ProfitUpstreamSourceFallback
		}
	}

	// 2. Recharge price CNY inheritance: channel -> bound upstream account -> global default.
	if profitCfg != nil && profitCfg.RechargePriceCNY != "" {
		if p, err := decimal.NewFromString(profitCfg.RechargePriceCNY); err == nil && p.IsPositive() {
			basis.rechargePriceDec = p
			basis.RechargePriceCNY = p.String()
			basis.RechargePriceSource = ProfitRechargeSourceChannel
		}
	}
	if !basis.rechargePriceDec.IsPositive() && binding != nil && !binding.Stale && account != nil && account.DefaultRechargePriceCNY != "" {
		if p, err := decimal.NewFromString(account.DefaultRechargePriceCNY); err == nil && p.IsPositive() {
			basis.rechargePriceDec = p
			basis.RechargePriceCNY = p.String()
			basis.RechargePriceSource = ProfitRechargeSourceAccount
		}
	}
	if !basis.rechargePriceDec.IsPositive() && settings.DefaultRechargePriceCNY.IsPositive() {
		basis.rechargePriceDec = settings.DefaultRechargePriceCNY
		basis.RechargePriceCNY = settings.DefaultRechargePriceCNY.String()
		basis.RechargePriceSource = ProfitRechargeSourceGlobal
	}

	if basis.upstreamRatioSet && basis.rechargePriceDec.IsPositive() {
		basis.Known = true
		basis.UnknownReason = ""
		basis.BaseCostCNY = formatProfitDecimal(basis.upstreamRatioDec.Mul(basis.rechargePriceDec), 6)
	} else if basis.UnknownReason == "" {
		if !basis.upstreamRatioSet {
			basis.UnknownReason = "missing_upstream_ratio"
		} else {
			basis.UnknownReason = "missing_recharge_price"
		}
	}
	return basis
}

func resolveChannelEffectiveParams(settings *model.ProfitControlSettings, cfg *model.ChannelProfitConfig) (margin, buffer decimal.Decimal, enforceMode, allFailPolicy string, exempt bool) {
	margin = settings.TargetMarginPercent
	buffer = settings.BufferPercent
	enforceMode = settings.Config.EnforceMode
	allFailPolicy = settings.Config.AllFailPolicy
	if cfg == nil {
		return
	}
	exempt = cfg.Exempt
	if cfg.TargetMarginPercent != "" {
		if parsed, err := decimal.NewFromString(cfg.TargetMarginPercent); err == nil {
			margin = parsed
		}
	}
	if cfg.BufferPercent != "" {
		if parsed, err := decimal.NewFromString(cfg.BufferPercent); err == nil {
			buffer = parsed
		}
	}
	if cfg.EnforceMode != "" {
		enforceMode = cfg.EnforceMode
	}
	if cfg.AllFailPolicy != "" {
		allFailPolicy = cfg.AllFailPolicy
	}
	return
}

func evaluateChannelProfit(
	ch *model.Channel,
	in profitControlInputs,
	siteCharge decimal.Decimal,
	exchangeRateValid bool,
	netRevenueFactor decimal.Decimal,
	now time.Time,
) ProfitChannelVerdict {
	cfg := in.profitConfigs[ch.Id]
	if cfg != nil && !cfg.BelongsTo(ch) {
		cfg = nil
	}
	ratioRec := in.upstreamRatios[ch.Id]
	binding := in.bindings[ch.Id]
	var account *model.UpstreamAccount
	if binding != nil && !binding.Stale && binding.ChannelCreatedTime == ch.CreatedTime {
		account = in.accounts[binding.AccountID]
	} else {
		binding = nil
	}

	basis := resolveChannelUpstreamCostBasis(ch, cfg, ratioRec, binding, account, in.settings, now)
	marginPct, bufferPct, enforceMode, allFailPolicy, exempt := resolveChannelEffectiveParams(in.settings, cfg)
	costShare := in.settings.CostShare(marginPct, bufferPct)

	channelRatioStr := strings.TrimSpace(ch.ChannelRatio)
	if channelRatioStr == "" {
		channelRatioStr = "1"
	}
	channelRatioDec, ratioErr := decimal.NewFromString(channelRatioStr)
	ratioValid := ratioErr == nil && channelRatioDec.IsPositive()

	var netRevenueDec, costCapDec decimal.Decimal
	revenueKnown := exchangeRateValid && ratioValid
	if revenueKnown {
		netRevenueDec = channelRatioDec.Mul(netRevenueFactor)
		costCapDec = netRevenueDec.Mul(costShare)
	}
	priceRatios, priceErr := cfg.ParseModelPriceRatios()
	if !exchangeRateValid {
		basis.Known = false
		basis.UnknownReason = "exchange_rate_unavailable"
	} else if !ratioValid {
		basis.Known = false
		basis.UnknownReason = "invalid_channel_ratio"
	} else if priceErr != nil {
		basis.Known = false
		basis.UnknownReason = "invalid_model_price_ratios"
	}

	verdict := ProfitChannelVerdict{
		ChannelID:           ch.Id,
		ChannelName:         ch.Name,
		ChannelStatus:       ch.Status,
		ChannelType:         ch.Type,
		ChannelRatio:        channelRatioStr,
		Exempt:              exempt,
		TargetMarginPercent: marginPct.String(),
		BufferPercent:       bufferPct.String(),
		EnforceMode:         enforceMode,
		AllFailPolicy:       allFailPolicy,
		CostShare:           formatProfitDecimal(costShare, 6),
		Basis:               basis,
		FailingModels:       []string{},
		costCapDec:          costCapDec,
		modelStatuses:       map[string]profitModelRouteEntry{},
	}
	if binding != nil {
		verdict.BoundAccountID = binding.AccountID
		verdict.RatioSyncEnabled = binding.RatioSyncEnabled
		verdict.RatioSyncFactor = binding.RatioSyncFactor
		if account != nil {
			verdict.BoundAccountName = account.Name
		}
	}
	if revenueKnown {
		verdict.NetRevenueCNY = formatProfitDecimal(netRevenueDec, 6)
		verdict.CostCapCNY = formatProfitDecimal(costCapDec, 6)
	}

	// Only models actually declared on the channel participate in channel verdicts and min_safe_factor.
	modelSet := map[string]struct{}{}
	for _, m := range ch.GetModels() {
		m = strings.TrimSpace(m)
		if m != "" {
			modelSet[m] = struct{}{}
		}
	}
	models := slices.Sorted(maps.Keys(modelSet))

	// Compute maxPriceRatio over declared models (default 1 when channel has no declared models).
	maxPriceRatio := profitOne
	if len(models) > 0 {
		maxPriceRatio = decimal.Zero
		for _, m := range models {
			pr, ok := priceRatios[m]
			if !ok {
				pr = profitOne
			}
			if pr.GreaterThan(maxPriceRatio) {
				maxPriceRatio = pr
			}
		}
	}
	if priceErr == nil && exchangeRateValid && basis.rechargePriceDec.IsPositive() && netRevenueFactor.IsPositive() && costShare.IsPositive() && maxPriceRatio.IsPositive() {
		denom := netRevenueFactor.Mul(costShare)
		minFactor := basis.rechargePriceDec.Mul(maxPriceRatio).Div(denom).RoundCeil(4)
		verdict.MinSafeFactor = minFactor.String()
	}

	// Base evaluation (price_ratio = 1), used when a runtime model is not explicitly listed.
	baseCost := basis.upstreamRatioDec.Mul(basis.rechargePriceDec)
	baseStatus := ProfitStatusUnknown
	if basis.Known {
		if baseCost.LessThanOrEqual(costCapDec) {
			baseStatus = ProfitStatusOK
		} else {
			baseStatus = ProfitStatusFail
		}
	}
	verdict.baseCostDec = baseCost
	verdict.baseStatus = baseStatus

	worstStatus := baseStatus
	worstCost := baseCost
	if len(models) > 0 {
		worstStatus = ProfitStatusOK
		worstCost = decimal.Zero
	}

	for _, modelName := range models {
		pr, hasPR := priceRatios[modelName]
		if !hasPR {
			pr = profitOne
		}
		cost := basis.upstreamRatioDec.Mul(pr).Mul(basis.rechargePriceDec)
		status := ProfitStatusUnknown
		marginStr := ""
		if basis.Known {
			if cost.LessThanOrEqual(costCapDec) {
				status = ProfitStatusOK
			} else {
				status = ProfitStatusFail
			}
			if netRevenueDec.IsPositive() {
				marginStr = formatProfitDecimal(profitOne.Sub(cost.Div(netRevenueDec)).Mul(profitHundred), 2)
			}
		}
		verdict.modelStatuses[modelName] = profitModelRouteEntry{status: status, cost: cost, known: basis.Known}
		if status == ProfitStatusFail {
			verdict.FailingModels = append(verdict.FailingModels, modelName)
		}
		if (hasPR && !pr.Equal(profitOne)) || status == ProfitStatusFail {
			mv := ProfitModelVerdict{
				Model:      modelName,
				PriceRatio: pr.String(),
				Status:     status,
				MarginPct:  marginStr,
				costDec:    cost,
			}
			if basis.Known {
				mv.CostCNY = formatProfitDecimal(cost, 6)
			}
			verdict.ModelVerdicts = append(verdict.ModelVerdicts, mv)
		}
		if basis.Known && cost.GreaterThan(worstCost) {
			worstCost = cost
		}
		if status == ProfitStatusFail || (status == ProfitStatusUnknown && worstStatus == ProfitStatusOK) {
			worstStatus = status
		}
	}

	sort.Slice(verdict.ModelVerdicts, func(i, j int) bool {
		return verdict.ModelVerdicts[i].Model < verdict.ModelVerdicts[j].Model
	})
	verdict.Status = worstStatus
	if basis.Known {
		verdict.WorstCostCNY = formatProfitDecimal(worstCost, 6)
		if netRevenueDec.IsPositive() {
			verdict.WorstMarginPercent = formatProfitDecimal(profitOne.Sub(worstCost.Div(netRevenueDec)).Mul(profitHundred), 2)
		}
	}
	return verdict
}

// BuildProfitMatrix evaluates all channels in inputs at timestamp now.
func BuildProfitMatrix(in profitControlInputs, now time.Time) *ProfitMatrixView {
	siteCharge, exchangeSource, exchangeValid := ResolveSiteChargePriceCNY()
	bonusRate, bonusSource := ResolveEffectiveBonusRate(in.settings, in.topUpBonus)
	netRevFactor := decimal.Zero
	if exchangeValid {
		netRevFactor = computeNetRevenueFactor(siteCharge, in.settings, bonusRate)
	}

	view := &ProfitMatrixView{
		Enabled:               in.settings.Config.Enabled,
		ConfigVersion:         in.settings.Version,
		GeneratedAt:           now.Unix(),
		SiteChargePriceSource: exchangeSource,
		ExchangeRateValid:     exchangeValid,
		PaymentFeePercent:     in.settings.PaymentFeePercent.String(),
		EffectiveBonusPercent: formatProfitDecimal(bonusRate.Mul(profitHundred), 4),
		BonusSource:           bonusSource,
		AffiliateCostPercent:  in.settings.AffiliateCostPercent.String(),
		NetRevenueFactor:      formatProfitDecimal(netRevFactor, 6),
		MarginCompose:         in.settings.Config.MarginCompose,
		DefaultEnforceMode:    in.settings.Config.EnforceMode,
		DefaultAllFailPolicy:  in.settings.Config.AllFailPolicy,
		UnknownCostPolicy:     in.settings.Config.UnknownCostPolicy,
		Sub2APIPeakPolicy:     in.settings.Config.Sub2APIPeakPolicy,
		Channels:              make([]ProfitChannelVerdict, 0, len(in.channels)),
	}
	if exchangeValid {
		view.SiteChargePriceCNY = formatProfitDecimal(siteCharge, 6)
	}

	for _, ch := range in.channels {
		v := evaluateChannelProfit(ch, in, siteCharge, exchangeValid, netRevFactor, now)
		view.Channels = append(view.Channels, v)
		view.Summary.Total++
		if v.Exempt {
			view.Summary.Exempt++
			continue
		}
		switch v.Status {
		case ProfitStatusOK:
			view.Summary.OK++
		case ProfitStatusFail:
			view.Summary.Fail++
		default:
			view.Summary.Unknown++
		}
	}
	return view
}

// ProfitControlInputsForView creates an empty-channel inputs wrapper so config views
// reuse the exact net-revenue formula without scanning channel rows.
func ProfitControlInputsForView(settings *model.ProfitControlSettings, bonus *model.TopUpBonusSettings) profitControlInputs {
	return profitControlInputs{
		settings:   settings,
		topUpBonus: bonus,
	}
}

func loadProfitControlInputs(includeDisabled bool) (profitControlInputs, error) {
	seq := profitInputsSeq.Load()
	settings, err := model.CurrentProfitControlSettings()
	if err != nil {
		return profitControlInputs{}, err
	}
	bonus, err := model.CurrentTopUpBonusSettings()
	if err != nil {
		return profitControlInputs{}, err
	}
	var channels []*model.Channel
	query := model.DB.Order("id")
	if !includeDisabled {
		query = query.Where("status = ?", common.ChannelStatusEnabled)
	}
	if err := query.Find(&channels).Error; err != nil {
		return profitControlInputs{}, err
	}
	profitCfgs, err := model.ListChannelProfitConfigs()
	if err != nil {
		return profitControlInputs{}, err
	}
	ids := make([]int, 0, len(channels))
	for _, ch := range channels {
		ids = append(ids, ch.Id)
	}
	ratios, err := model.GetChannelUpstreamRatios(ids)
	if err != nil {
		return profitControlInputs{}, err
	}
	bindings, err := listUpstreamBindingsMap(ids)
	if err != nil {
		return profitControlInputs{}, err
	}
	accounts, err := listUpstreamAccountsMap()
	if err != nil {
		return profitControlInputs{}, err
	}

	cfgMap := make(map[int]*model.ChannelProfitConfig, len(profitCfgs))
	for i := range profitCfgs {
		cfgMap[profitCfgs[i].ChannelId] = &profitCfgs[i]
	}
	ratioMap := make(map[int]*model.ChannelUpstreamRatio, len(ratios))
	for i := range ratios {
		ratioMap[ratios[i].ChannelId] = &ratios[i]
	}
	return profitControlInputs{
		seq:            seq,
		settings:       settings,
		topUpBonus:     bonus,
		channels:       channels,
		profitConfigs:  cfgMap,
		upstreamRatios: ratioMap,
		bindings:       bindings,
		accounts:       accounts,
		loadedAt:       time.Now(),
	}, nil
}

func listUpstreamBindingsMap(channelIDs []int) (map[int]*model.UpstreamChannelBinding, error) {
	result := map[int]*model.UpstreamChannelBinding{}
	if len(channelIDs) == 0 {
		return result, nil
	}
	rows, err := model.ListUpstreamBindingsForChannels(channelIDs)
	if err != nil {
		return nil, err
	}
	for i := range rows {
		result[rows[i].ChannelID] = &rows[i]
	}
	return result, nil
}

func listUpstreamAccountsMap() (map[int]*model.UpstreamAccount, error) {
	rows, err := model.ListUpstreamAccounts()
	if err != nil {
		return nil, err
	}
	result := make(map[int]*model.UpstreamAccount, len(rows))
	for i := range rows {
		result[rows[i].ID] = &rows[i]
	}
	return result, nil
}

// GetProfitMatrix returns the live profit evaluation matrix for enabled channels (or all when requested).
func GetProfitMatrix(includeDisabled bool) (*ProfitMatrixView, error) {
	in, err := loadProfitControlInputs(includeDisabled)
	if err != nil {
		return nil, err
	}
	return BuildProfitMatrix(in, time.Now()), nil
}

// ListChannelProfitSummaries returns profit verdicts for all enabled channels (or specific IDs if provided).
func ListChannelProfitSummaries(channelIDs []int) ([]ProfitChannelVerdict, error) {
	in, err := loadProfitControlInputs(len(channelIDs) > 0)
	if err != nil {
		return nil, err
	}
	if len(channelIDs) > 0 {
		want := make(map[int]struct{}, len(channelIDs))
		for _, id := range channelIDs {
			want[id] = struct{}{}
		}
		filtered := make([]*model.Channel, 0, len(channelIDs))
		for _, ch := range in.channels {
			if _, ok := want[ch.Id]; ok {
				filtered = append(filtered, ch)
			}
		}
		in.channels = filtered
	}
	matrix := BuildProfitMatrix(in, time.Now())
	return matrix.Channels, nil
}

// GetChannelProfitDetail loads a single channel's editable cost config and its live verdict.
func GetChannelProfitDetail(channelID int) (*ProfitChannelDetailView, error) {
	ch, err := model.GetChannelById(channelID, true)
	if err != nil {
		return nil, err
	}
	settings, err := model.CurrentProfitControlSettings()
	if err != nil {
		return nil, err
	}
	bonus, err := model.CurrentTopUpBonusSettings()
	if err != nil {
		return nil, err
	}
	cfg, err := model.GetChannelProfitConfig(channelID)
	if err != nil {
		return nil, err
	}
	configured := cfg != nil && cfg.BelongsTo(ch)
	if !configured {
		cfg = &model.ChannelProfitConfig{
			ChannelId:          ch.Id,
			ChannelCreatedTime: ch.CreatedTime,
			ModelPriceRatios:   "{}",
		}
	}
	ratioRec, err := model.GetChannelUpstreamRatio(channelID)
	if err != nil {
		return nil, err
	}
	binding, err := model.GetUpstreamBindingForChannel(channelID)
	if err != nil {
		return nil, err
	}
	var account *model.UpstreamAccount
	accountDefaultPrice := ""
	if binding != nil && !binding.Stale && binding.ChannelCreatedTime == ch.CreatedTime {
		a, accErr := model.GetUpstreamAccount(binding.AccountID)
		if accErr != nil && !errors.Is(accErr, gorm.ErrRecordNotFound) {
			return nil, accErr
		}
		if a != nil {
			account = a
			accountDefaultPrice = a.DefaultRechargePriceCNY
		}
	}

	in := profitControlInputs{
		settings:       settings,
		topUpBonus:     bonus,
		channels:       []*model.Channel{ch},
		profitConfigs:  map[int]*model.ChannelProfitConfig{ch.Id: cfg},
		upstreamRatios: map[int]*model.ChannelUpstreamRatio{},
		bindings:       map[int]*model.UpstreamChannelBinding{},
		accounts:       map[int]*model.UpstreamAccount{},
	}
	if ratioRec != nil {
		in.upstreamRatios[ch.Id] = ratioRec
	}
	if binding != nil {
		in.bindings[ch.Id] = binding
	}
	if account != nil {
		in.accounts[account.ID] = account
	}

	now := time.Now()
	matrix := BuildProfitMatrix(in, now)
	_, priceErr := cfg.ParseModelPriceRatios()
	return &ProfitChannelDetailView{ModelPriceRatiosValid: priceErr == nil,
		Config:                 *cfg,
		Configured:             configured,
		AccountDefaultPriceCNY: accountDefaultPrice,
		GlobalDefaultPriceCNY:  settings.Config.DefaultRechargePriceCNY,
		SiteChargePriceCNY:     matrix.SiteChargePriceCNY,
		SiteChargePriceSource:  matrix.SiteChargePriceSource,
		EffectiveBonusPercent:  matrix.EffectiveBonusPercent,
		NetRevenueFactor:       matrix.NetRevenueFactor,
		Verdict:                matrix.Channels[0],
	}, nil
}

// channelEffectiveFailModels returns the models (or unknown-cost sentinel) that fail
// under the given unknown_cost_policy.
func channelEffectiveFailModels(v ProfitChannelVerdict, unknownPolicy string, exchangeRateValid bool) []string {
	if v.Exempt {
		return nil
	}
	if len(v.FailingModels) > 0 {
		return v.FailingModels
	}
	if !v.Basis.Known && exchangeRateValid && unknownPolicy == model.ProfitUnknownCostTreatAsFail {
		return []string{profitUnknownModelSentinel}
	}
	return nil
}

func channelWouldExclude(enabled bool, v ProfitChannelVerdict, failModels []string) bool {
	return enabled && !v.Exempt && v.EnforceMode == model.ProfitEnforceExclude && len(failModels) > 0
}

// profitVerdictWorsened compares routing exclusion state and per-model exact decimal cost.
// When globalChange is true (modifying topup_bonus or global profit config), an already-excluded
// channel whose failing model set did not expand does not re-block unrelated global saves;
// newly excluded channels or newly failing models still block.
// For targeted channel/account edits (globalChange=false), worsening any individual failing
// model's cost or cap also blocks.
func profitVerdictWorsened(
	beforeEnabled bool,
	beforeUnknownPolicy string,
	before ProfitChannelVerdict,
	afterEnabled bool,
	afterUnknownPolicy string,
	after ProfitChannelVerdict,
	exchangeRateValid bool,
	globalChange bool,
) bool {
	beforeFails := channelEffectiveFailModels(before, beforeUnknownPolicy, exchangeRateValid)
	afterFails := channelEffectiveFailModels(after, afterUnknownPolicy, exchangeRateValid)
	if len(afterFails) == 0 {
		return false
	}
	beforeExcluded := channelWouldExclude(beforeEnabled, before, beforeFails)
	afterExcluded := channelWouldExclude(afterEnabled, after, afterFails)
	if !beforeExcluded && afterExcluded {
		return true
	}
	if len(beforeFails) == 0 {
		return true
	}
	for _, m := range afterFails {
		if !slices.Contains(beforeFails, m) {
			return true
		}
	}
	if globalChange && beforeExcluded && afterExcluded {
		return false
	}
	if after.costCapDec.LessThan(before.costCapDec) {
		return true
	}
	// Check every failing model's exact decimal cost individually, not just worst cost.
	for _, m := range afterFails {
		if m == profitUnknownModelSentinel {
			continue
		}
		aEntry, aOK := after.modelStatuses[m]
		bEntry, bOK := before.modelStatuses[m]
		if aOK && aEntry.known && (!bOK || !bEntry.known || aEntry.cost.GreaterThan(bEntry.cost)) {
			return true
		}
	}
	return false
}

// EvaluateProfitDraft performs a pure what-if evaluation for save-time margin-floor checks
// and frontend live preview.
func EvaluateProfitDraft(req ProfitEvaluateRequest) (*ProfitEvaluateResult, error) {
	in, err := loadProfitControlInputs(true)
	if err != nil {
		return nil, err
	}
	now := time.Now()
	beforeMatrix := BuildProfitMatrix(in, now)
	beforeByID := make(map[int]ProfitChannelVerdict, len(beforeMatrix.Channels))
	for _, v := range beforeMatrix.Channels {
		beforeByID[v.ChannelID] = v
	}

	after := cloneProfitInputs(in)
	targetChannelID := 0
	var scopedChannelIDs map[int]struct{}

	if req.ProfitConfigOverride != nil {
		nextSettings, err := model.BuildProfitControlSettings(*req.ProfitConfigOverride)
		if err != nil {
			return nil, err
		}
		after.settings = nextSettings
	}
	if req.TopUpBonusOverride != nil {
		nextBonus, err := model.BuildTopUpBonusSettings(*req.TopUpBonusOverride)
		if err != nil {
			return nil, err
		}
		after.topUpBonus = nextBonus
	}
	if req.AccountPriceOverride != nil {
		acc := after.accounts[req.AccountPriceOverride.AccountID]
		if acc == nil {
			return nil, gorm.ErrRecordNotFound
		}
		normalized, normErr := model.NormalizeOptionalRechargePriceCNY(req.AccountPriceOverride.DefaultRechargePriceCNY)
		if normErr != nil {
			return nil, errors.New("invalid_recharge_price_cny")
		}
		accCopy := *acc
		accCopy.DefaultRechargePriceCNY = normalized
		after.accounts[accCopy.ID] = &accCopy

		scopedChannelIDs = map[int]struct{}{}
		for chID, b := range after.bindings {
			if b != nil && !b.Stale && b.AccountID == accCopy.ID {
				scopedChannelIDs[chID] = struct{}{}
			}
		}
	}
	if req.ChannelRatioOverride != nil {
		targetChannelID = req.ChannelRatioOverride.ChannelID
		normalized, err := model.NormalizeChannelRatio(req.ChannelRatioOverride.ChannelRatio)
		if err != nil {
			return nil, fmt.Errorf("%w: invalid channel_ratio", model.ErrChannelProfitInvalid)
		}
		if err := overrideChannelRatioInInputs(&after, targetChannelID, normalized); err != nil {
			return nil, err
		}
	}
	if req.BindingOverride != nil {
		targetChannelID = req.BindingOverride.ChannelID
		if err := overrideBindingInInputs(&after, *req.BindingOverride, now); err != nil {
			return nil, err
		}
	}
	if req.ChannelProfitOverride != nil {
		targetChannelID = req.ChannelProfitOverride.ChannelID
		cfgCopy := req.ChannelProfitOverride.Config
		cfgCopy.ChannelId = targetChannelID
		if err := cfgCopy.Validate(); err != nil {
			return nil, err
		}
		ch := findChannelInSlice(after.channels, targetChannelID)
		if ch == nil {
			return nil, gorm.ErrRecordNotFound
		}
		cfgCopy.ChannelCreatedTime = ch.CreatedTime
		after.profitConfigs[targetChannelID] = &cfgCopy
	}

	afterMatrix := BuildProfitMatrix(after, now)
	result := &ProfitEvaluateResult{
		Enabled:  after.settings.Config.Enabled,
		Warnings: []ProfitMarginWarning{},
	}

	beforeEnabled := in.settings.Config.Enabled
	beforeUnknown := in.settings.Config.UnknownCostPolicy
	afterEnabled := after.settings.Config.Enabled
	afterUnknown := after.settings.Config.UnknownCostPolicy

	for _, afterV := range afterMatrix.Channels {
		if targetChannelID > 0 && afterV.ChannelID != targetChannelID {
			continue
		}
		if scopedChannelIDs != nil {
			if _, ok := scopedChannelIDs[afterV.ChannelID]; !ok {
				continue
			}
		}
		if targetChannelID > 0 && afterV.ChannelID == targetChannelID {
			copyV := afterV
			result.Verdict = &copyV
		}
		if afterV.ChannelStatus != common.ChannelStatusEnabled && targetChannelID == 0 {
			continue
		}
		afterFails := channelEffectiveFailModels(afterV, afterUnknown, afterMatrix.ExchangeRateValid)
		if afterV.Exempt || len(afterFails) == 0 {
			continue
		}

		prev, hadPrev := beforeByID[afterV.ChannelID]
		globalChange := targetChannelID == 0 && scopedChannelIDs == nil
		worsened := !hadPrev || profitVerdictWorsened(
			beforeEnabled, beforeUnknown, prev,
			afterEnabled, afterUnknown, afterV,
			afterMatrix.ExchangeRateValid,
			globalChange,
		)
		if targetChannelID == 0 && !worsened {
			continue
		}

		displayModels := afterV.FailingModels
		if len(displayModels) == 0 && slices.Contains(afterFails, profitUnknownModelSentinel) {
			displayModels = []string{"(unknown cost)"}
		}
		warning := ProfitMarginWarning{
			ChannelID:      afterV.ChannelID,
			ChannelName:    afterV.ChannelName,
			ChannelRatio:   afterV.ChannelRatio,
			CostCapCNY:     afterV.CostCapCNY,
			WorstCostCNY:   afterV.WorstCostCNY,
			WorstMarginPct: afterV.WorstMarginPercent,
			MinSafeFactor:  afterV.MinSafeFactor,
			EnforceMode:    afterV.EnforceMode,
			FailingModels:  displayModels,
		}
		result.Warnings = append(result.Warnings, warning)
		if afterEnabled && afterV.EnforceMode == model.ProfitEnforceExclude && worsened {
			result.Blocked = true
		}
	}
	return result, nil
}

func cloneProfitInputs(in profitControlInputs) profitControlInputs {
	clonedChannels := make([]*model.Channel, len(in.channels))
	for i, ch := range in.channels {
		cp := *ch
		clonedChannels[i] = &cp
	}
	clonedBindings := make(map[int]*model.UpstreamChannelBinding, len(in.bindings))
	for id, b := range in.bindings {
		cp := *b
		clonedBindings[id] = &cp
	}
	clonedAccounts := make(map[int]*model.UpstreamAccount, len(in.accounts))
	for id, a := range in.accounts {
		cp := *a
		clonedAccounts[id] = &cp
	}
	return profitControlInputs{
		seq:            in.seq,
		settings:       in.settings,
		topUpBonus:     in.topUpBonus,
		channels:       clonedChannels,
		profitConfigs:  maps.Clone(in.profitConfigs),
		upstreamRatios: maps.Clone(in.upstreamRatios),
		bindings:       clonedBindings,
		accounts:       clonedAccounts,
		loadedAt:       in.loadedAt,
	}
}

func findChannelInSlice(channels []*model.Channel, id int) *model.Channel {
	for _, ch := range channels {
		if ch.Id == id {
			return ch
		}
	}
	return nil
}

func overrideChannelRatioInInputs(in *profitControlInputs, channelID int, normalizedRatio string) error {
	ch := findChannelInSlice(in.channels, channelID)
	if ch == nil {
		return gorm.ErrRecordNotFound
	}
	ch.ChannelRatio = normalizedRatio
	return nil
}

func overrideBindingInInputs(in *profitControlInputs, override ProfitBindingOverride, now time.Time) error {
	ch := findChannelInSlice(in.channels, override.ChannelID)
	if ch == nil {
		return gorm.ErrRecordNotFound
	}
	b := in.bindings[override.ChannelID]
	if b == nil {
		return gorm.ErrRecordNotFound
	}
	if override.RatioSyncEnabled != nil {
		b.RatioSyncEnabled = *override.RatioSyncEnabled
	}
	if override.RatioSyncFactor != nil {
		v, err := model.NormalizeChannelRatio(*override.RatioSyncFactor)
		if err != nil {
			return errors.New("invalid_ratio_sync_factor")
		}
		b.RatioSyncFactor = v
	}
	// Mirror UpdateManagedBinding exactly: only project a synced channel_ratio when the bound account is active.
	// If sync would be active but the upstream ratio is missing/failed/stale so no target selling ratio can be
	// projected, fail closed with ErrProfitTargetRatioUnavailable so an un-gated sync rule is never committed.
	account := in.accounts[b.AccountID]
	if b.RatioSyncEnabled && !b.Stale && b.RemoteStatus == "active" && account != nil && account.Status == "active" {
		rec := in.upstreamRatios[ch.Id]
		if rec == nil {
			return ErrProfitTargetRatioUnavailable
		}
		target, code := upstreamTargetRatio(buildUpstreamRatioView(ch, rec, false, now), b.RatioSyncFactor)
		if code != "" || target == "" {
			return fmt.Errorf("%w: %s", ErrProfitTargetRatioUnavailable, code)
		}
		ch.ChannelRatio = target
	}
	return nil
}

// ── Lock-free routing snapshot & filter ─────────────────────────────────────

type profitRouteChannelEntry struct {
	createdTime   int64
	channelRatio  string
	exempt        bool
	enforceMode   string
	allFailPolicy string
	baseStatus    string
	baseCost      decimal.Decimal
	baseKnown     bool
	unknownReason string
	models        map[string]profitModelRouteEntry
}

type profitRoutingSnapshot struct {
	enabled           bool
	exchangeRateValid bool
	unknownCostPolicy string
	inputsSeq         uint64
	validUntil        int64
	minuteBucket      int64
	usdExchangeRate   float64
	epayPrice         float64
	settingsVersion   int64
	topUpBonusVersion int64
	channels          map[int]profitRouteChannelEntry
}

var (
	profitInputsPtr    atomic.Pointer[profitControlInputs]
	profitInputsSeq    atomic.Uint64
	profitRoutingPtr   atomic.Pointer[profitRoutingSnapshot]
	profitRebuildLock  sync.Mutex
	profitLoadFailedAt atomic.Int64

	errProfitControlUnavailable = errors.New("profit_control_unavailable")
	profitDisabled              = &profitRoutingSnapshot{}

	profitWarnMu      sync.Mutex
	profitWarnLastLog = map[string]time.Time{}
)

// InvalidateProfitControlCache bumps the cache sequence so the next route selection rebuilds
// immediately while retaining the last good routing snapshot as a fail-safe if DB loading fails.
func InvalidateProfitControlCache() {
	profitInputsSeq.Add(1)
	profitLoadFailedAt.Store(0)
}

// ResetProfitControlCacheForTest clears cached pointers completely when tests swap databases.
func ResetProfitControlCacheForTest() {
	profitWarnMu.Lock()
	clear(profitWarnLastLog)
	profitWarnMu.Unlock()
	profitInputsSeq.Add(1)
	profitInputsPtr.Store(nil)
	profitRoutingPtr.Store(nil)
	profitLoadFailedAt.Store(0)
}

func profitSnapshotOnError(now time.Time, err error) *profitRoutingSnapshot {
	if profitLoadFailedAt.CompareAndSwap(0, now.UnixNano()) {
		common.SysError("profit control: snapshot load failed: " + err.Error())
	}
	return fallbackProfitSnapshot(now)
}

// A nil snapshot means no reliable decision is available. Only a confirmed
// disabled setting can bypass the filter. Never reuse that state after enable.
func getOrRebuildProfitRoutingSnapshot(now time.Time, driftFromSnap *profitRoutingSnapshot) *profitRoutingSnapshot {
	if lastFail := profitLoadFailedAt.Load(); lastFail > 0 {
		if now.UnixNano()-lastFail < int64(profitLoadFailureBackoff) {
			return fallbackProfitSnapshot(now)
		}
		profitLoadFailedAt.CompareAndSwap(lastFail, 0)
	}
	settings, err := model.CurrentProfitControlSettings()
	if err != nil {
		return profitSnapshotOnError(now, err)
	}
	if !settings.Config.Enabled {
		profitRoutingPtr.Store(nil)
		return profitDisabled
	}
	bonus, err := model.CurrentTopUpBonusSettings()
	if err != nil {
		return profitSnapshotOnError(now, err)
	}
	bucket := now.Unix() / 60
	usdRate := operation_setting.USDExchangeRate
	epayPrice := operation_setting.Price
	fresh := func(snap *profitRoutingSnapshot, seq uint64) bool {
		return snap != nil && snap != driftFromSnap && snap.inputsSeq == seq &&
			snap.minuteBucket == bucket && now.Unix() < snap.validUntil && snap.usdExchangeRate == usdRate && snap.epayPrice == epayPrice &&
			snap.settingsVersion == settings.Version && snap.topUpBonusVersion == bonus.Version
	}
	if snap := profitRoutingPtr.Load(); fresh(snap, profitInputsSeq.Load()) {
		return snap
	}

	profitRebuildLock.Lock()
	defer profitRebuildLock.Unlock()

	seq := profitInputsSeq.Load()
	if snap := profitRoutingPtr.Load(); fresh(snap, seq) {
		return snap
	}

	inPtr := profitInputsPtr.Load()
	needsLoad := driftFromSnap != nil || inPtr == nil || inPtr.seq != seq || now.Sub(inPtr.loadedAt) >= profitInputsCacheTTL ||
		inPtr.settings.Version != settings.Version || inPtr.topUpBonus.Version != bonus.Version
	if needsLoad {
		if lastFail := profitLoadFailedAt.Load(); lastFail > 0 && now.UnixNano()-lastFail < int64(profitLoadFailureBackoff) {
			return fallbackProfitSnapshot(now)
		}
		var loaded profitControlInputs
		var err error
		for attempt := 0; attempt < 2; attempt++ {
			loaded, err = loadProfitControlInputs(false)
			if err != nil {
				return profitSnapshotOnError(now, err)
			}
			// Guard against concurrent invalidation during DB load: never publish a stale snapshot under a newer seq.
			if profitInputsSeq.Load() == loaded.seq {
				break
			}
		}
		profitLoadFailedAt.Store(0)
		inPtr = &loaded
		if profitInputsSeq.Load() == loaded.seq {
			profitInputsPtr.Store(inPtr)
		}
	}
	if !inPtr.settings.Config.Enabled {
		profitRoutingPtr.Store(nil)
		return profitDisabled
	}

	snap := buildRoutingSnapshot(inPtr, now)
	if profitInputsSeq.Load() == inPtr.seq {
		profitRoutingPtr.Store(snap)
	}
	return snap
}

// Reprice coherent inputs at the current time, even during a DB outage.
func fallbackProfitSnapshot(now time.Time) *profitRoutingSnapshot {
	snap := profitRoutingPtr.Load()
	if snap == nil || now.Unix() < snap.validUntil && now.Unix()/60 == snap.minuteBucket {
		return snap
	}
	in := profitInputsPtr.Load()
	if in == nil || in.seq != snap.inputsSeq {
		return nil
	}
	return buildRoutingSnapshot(in, now)
}
func buildRoutingSnapshot(inPtr *profitControlInputs, now time.Time) *profitRoutingSnapshot {
	bucket := now.Unix() / 60
	usdRate, epayPrice := operation_setting.USDExchangeRate, operation_setting.Price
	matrix := BuildProfitMatrix(*inPtr, now)
	entries := make(map[int]profitRouteChannelEntry, len(matrix.Channels))
	byID := make(map[int]*model.Channel, len(inPtr.channels))
	for _, ch := range inPtr.channels {
		byID[ch.Id] = ch
	}
	for _, v := range matrix.Channels {
		var createdTime int64
		if ch := byID[v.ChannelID]; ch != nil {
			createdTime = ch.CreatedTime
		}
		entries[v.ChannelID] = profitRouteChannelEntry{
			createdTime:   createdTime,
			channelRatio:  v.ChannelRatio,
			exempt:        v.Exempt,
			enforceMode:   v.EnforceMode,
			allFailPolicy: v.AllFailPolicy,
			baseStatus:    v.baseStatus,
			baseCost:      v.baseCostDec,
			baseKnown:     v.Basis.Known,
			unknownReason: v.Basis.UnknownReason,
			models:        v.modelStatuses,
		}
	}
	expires := (bucket + 1) * 60
	for _, r := range inPtr.upstreamRatios {
		if r.Mode == model.UpstreamRatioModeAuto && r.FreshUntil >= now.Unix() && r.FreshUntil < expires {
			expires = r.FreshUntil + 1
		}
	}
	return &profitRoutingSnapshot{validUntil: expires,
		enabled:           true,
		exchangeRateValid: matrix.ExchangeRateValid,
		unknownCostPolicy: inPtr.settings.Config.UnknownCostPolicy,
		inputsSeq:         inPtr.seq,
		minuteBucket:      bucket,
		usdExchangeRate:   usdRate,
		epayPrice:         epayPrice,
		settingsVersion:   inPtr.settings.Version,
		topUpBonusVersion: inPtr.topUpBonus.Version,
		channels:          entries,
	}
}

func (e profitRouteChannelEntry) modelVerdict(modelName string) profitModelRouteEntry {
	exact, hasExact := e.models[modelName]
	normalized := ratio_setting.RoutingMatchModelName(modelName)
	var norm profitModelRouteEntry
	hasNorm := false
	if normalized != modelName {
		norm, hasNorm = e.models[normalized]
	}
	switch {
	case hasExact && hasNorm:
		// Apply the stricter status and higher cost across exact and wildcard fallback names.
		chosen := exact
		if norm.status == ProfitStatusFail || (norm.status == ProfitStatusUnknown && chosen.status == ProfitStatusOK) {
			chosen.status = norm.status
		}
		if norm.known && (!chosen.known || norm.cost.GreaterThan(chosen.cost)) {
			chosen.cost = norm.cost
			chosen.known = true
		}
		return chosen
	case hasExact:
		return exact
	case hasNorm:
		return norm
	default:
		return profitModelRouteEntry{status: e.baseStatus, cost: e.baseCost, known: e.baseKnown}
	}
}

func logProfitControlWarn(channelID int, modelName, reason string, cost decimal.Decimal) {
	now := time.Now()
	key := fmt.Sprintf("%d:%s:%s", channelID, reason, modelName)
	profitWarnMu.Lock()
	if last, ok := profitWarnLastLog[key]; ok && now.Sub(last) < profitWarnLogInterval {
		profitWarnMu.Unlock()
		return
	}
	if len(profitWarnLastLog) > 1024 {
		maps.DeleteFunc(profitWarnLastLog, func(_ string, ts time.Time) bool {
			return now.Sub(ts) >= profitWarnLogInterval
		})
	}
	profitWarnLastLog[key] = now
	profitWarnMu.Unlock()
	if reason != "" {
		message := "unknown cost"
		if reason == "exchange_rate_unavailable" {
			message = "profit decision inactive, routing allowed"
		}
		common.SysLog(fmt.Sprintf("profit control: channel #%d for model %q: %s (%s)", channelID, modelName, message, reason))
		return
	}
	common.SysLog(fmt.Sprintf("profit control: channel #%d for model %s is below margin floor (cost %s CNY/$1)", channelID, modelName, formatProfitDecimal(cost, 6)))
}

func (s *profitRoutingSnapshot) matches(ch *model.Channel) bool {
	entry, ok := s.channels[ch.Id]
	ratio := strings.TrimSpace(ch.ChannelRatio)
	if ratio == "" {
		ratio = "1"
	}
	return ok && entry.createdTime == ch.CreatedTime && entry.channelRatio == ratio
}

// FilterRouteCandidatesByProfit checks the full request scope before retry
// exclusions. A failed read is distinct from a successful empty selection.
func FilterRouteCandidatesByProfit(rows []*model.Channel, modelName string) ([]*model.Channel, int, error) {
	if len(rows) == 0 {
		return rows, 0, nil
	}
	now := time.Now()
	snap := getOrRebuildProfitRoutingSnapshot(now, nil)
	if snap != nil && snap.enabled {
		// Rebuild at most once if any live candidate changed since the last read.
		for _, ch := range rows {
			if !snap.matches(ch) {
				snap = getOrRebuildProfitRoutingSnapshot(now, snap)
				break
			}
		}
	}
	if snap == nil {
		return nil, 0, errProfitControlUnavailable
	}
	if !snap.enabled {
		return rows, 0, nil
	}
	if !snap.exchangeRateValid {
		for _, ch := range rows {
			if snap.matches(ch) && !snap.channels[ch.Id].exempt {
				logProfitControlWarn(ch.Id, modelName, "exchange_rate_unavailable", decimal.Zero)
			}
		}
		return rows, 0, nil
	}

	kept := make([]*model.Channel, 0, len(rows))
	var cheapest []*model.Channel
	var minCost decimal.Decimal
	missing := false
	for _, ch := range rows {
		// On a failed refresh an old verdict cannot authorize a new channel,
		// a reused ID or a different selling ratio.
		if !snap.matches(ch) {
			missing = true
			continue
		}
		entry := snap.channels[ch.Id]
		mv := entry.modelVerdict(modelName)
		if !entry.exempt && mv.status == ProfitStatusUnknown && snap.unknownCostPolicy == model.ProfitUnknownCostPassWarn {
			logProfitControlWarn(ch.Id, modelName, entry.unknownReason, mv.cost)
		}
		failed := mv.status == ProfitStatusFail ||
			(mv.status == ProfitStatusUnknown && snap.unknownCostPolicy == model.ProfitUnknownCostTreatAsFail)
		if !entry.exempt && failed {
			switch entry.enforceMode {
			case model.ProfitEnforceExclude:
				if entry.allFailPolicy == model.ProfitAllFailAllowCheapest && mv.known && !mv.cost.IsNegative() {
					if len(cheapest) == 0 || mv.cost.LessThan(minCost) {
						minCost = mv.cost
						cheapest = cheapest[:0]
					}
					if mv.cost.Equal(minCost) {
						cheapest = append(cheapest, ch)
					}
				}
				continue
			case model.ProfitEnforceWarn:
				logProfitControlWarn(ch.Id, modelName, entry.unknownReason, mv.cost)
			}
		}
		kept = append(kept, ch)
	}
	if len(kept) == 0 {
		if missing {
			return nil, 0, errProfitControlUnavailable
		}
		kept = cheapest
	}
	return kept, len(rows) - len(kept), nil
}
