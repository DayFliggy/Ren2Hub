package controller

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/middleware"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/service"
	"github.com/QuantumNous/new-api/service/authz"
	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

const (
	profitControlBodyLimit   = 64 << 10
	maxProfitSummaryChannels = 500
	marginBelowFloorCode     = "MARGIN_BELOW_FLOOR"
	profitUnavailableCode    = "profit_control_unavailable"
)

type profitControlConfigView struct {
	Version               int64                     `json:"version"`
	CreatedAt             int64                     `json:"created_at"`
	CreatedBy             int                       `json:"created_by"`
	Config                model.ProfitControlConfig `json:"config"`
	SiteChargePriceCNY    string                    `json:"site_charge_price_cny"`
	SiteChargePriceSource string                    `json:"site_charge_price_source"`
	ExchangeRateValid     bool                      `json:"exchange_rate_valid"`
	EffectiveBonusPercent string                    `json:"effective_bonus_percent"`
	BonusSource           string                    `json:"bonus_source"`
	NetRevenueFactor      string                    `json:"net_revenue_factor"`
}

func buildProfitControlConfigView(settings *model.ProfitControlSettings) (profitControlConfigView, error) {
	bonus, err := model.CurrentTopUpBonusSettings()
	if err != nil {
		return profitControlConfigView{}, err
	}
	matrix := service.BuildProfitMatrix(service.ProfitControlInputsForView(settings, bonus), time.Now())
	return profitControlConfigView{
		Version:               settings.Version,
		CreatedAt:             settings.CreatedAt,
		CreatedBy:             settings.CreatedBy,
		Config:                settings.Config,
		SiteChargePriceCNY:    matrix.SiteChargePriceCNY,
		SiteChargePriceSource: matrix.SiteChargePriceSource,
		ExchangeRateValid:     matrix.ExchangeRateValid,
		EffectiveBonusPercent: matrix.EffectiveBonusPercent,
		BonusSource:           matrix.BonusSource,
		NetRevenueFactor:      matrix.NetRevenueFactor,
	}, nil
}

func redactVerdictForCaller(c *gin.Context, v *service.ProfitChannelVerdict) {
	if !middleware.CanWithAccessToken(c, authz.UpstreamRead) {
		v.BoundAccountID = 0
		v.BoundAccountName = ""
		v.RatioSyncEnabled = false
		v.RatioSyncFactor = ""
	}
	if c.GetInt("role") < common.RoleRootUser {
		v.NetRevenueCNY = ""
		v.CostCapCNY = ""
		v.CostShare = ""
		v.TargetMarginPercent = ""
		v.BufferPercent = ""
		v.MinSafeFactor = ""
		v.WorstMarginPercent = ""
		for i := range v.ModelVerdicts {
			v.ModelVerdicts[i].MarginPct = ""
		}
	}
}

func redactWarningsForCaller(c *gin.Context, warnings []service.ProfitMarginWarning) []service.ProfitMarginWarning {
	if c.GetInt("role") >= common.RoleRootUser || len(warnings) == 0 {
		return warnings
	}
	redacted := make([]service.ProfitMarginWarning, len(warnings))
	for i, w := range warnings {
		w.CostCapCNY = ""
		w.WorstMarginPct = ""
		w.MinSafeFactor = ""
		redacted[i] = w
	}
	return redacted
}

func redactMatrixForCaller(c *gin.Context, m *service.ProfitMatrixView) {
	for i := range m.Channels {
		redactVerdictForCaller(c, &m.Channels[i])
	}
	if c.GetInt("role") < common.RoleRootUser {
		m.PaymentFeePercent = ""
		m.EffectiveBonusPercent = ""
		m.BonusSource = ""
		m.AffiliateCostPercent = ""
		m.SiteChargePriceCNY = ""
		m.SiteChargePriceSource = ""
		m.NetRevenueFactor = ""
	}
}

func redactChannelDetailForCaller(c *gin.Context, detail *service.ProfitChannelDetailView) {
	redactVerdictForCaller(c, &detail.Verdict)
	if !middleware.CanWithAccessToken(c, authz.UpstreamRead) {
		detail.AccountDefaultPriceCNY = ""
	}
	if c.GetInt("role") < common.RoleRootUser {
		detail.GlobalDefaultPriceCNY = ""
		detail.SiteChargePriceCNY = ""
		detail.SiteChargePriceSource = ""
		detail.EffectiveBonusPercent = ""
		detail.NetRevenueFactor = ""
	}
}

func decodeProfitBody(c *gin.Context, target any) bool {
	decoder := json.NewDecoder(http.MaxBytesReader(c.Writer, c.Request.Body, profitControlBodyLimit))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(target); err != nil {
		return rejectProfitBody(c, err, "invalid request body")
	}
	if err := decoder.Decode(&struct{}{}); !errors.Is(err, io.EOF) {
		return rejectProfitBody(c, err, "expected a single JSON object")
	}
	return true
}

func rejectProfitBody(c *gin.Context, err error, message string) bool {
	status := http.StatusBadRequest
	var tooLarge *http.MaxBytesError
	if errors.As(err, &tooLarge) {
		status, message = http.StatusRequestEntityTooLarge, "request body is too large"
	}
	common.ApiErrorStatus(c, status, errors.New(message), gin.H{"code": model.ErrProfitControlInvalidConfig.Error()})
	return false
}

func respondProfitControlError(c *gin.Context, err error) {
	for _, known := range []struct {
		err    error
		status int
		code   string
	}{
		{model.ErrProfitControlInvalidConfig, http.StatusBadRequest, model.ErrProfitControlInvalidConfig.Error()},
		{model.ErrProfitControlSchemaUnsupported, http.StatusBadRequest, model.ErrProfitControlSchemaUnsupported.Error()},
		{model.ErrProfitControlVersionConflict, http.StatusConflict, model.ErrProfitControlVersionConflict.Error()},
		{model.ErrChannelProfitInvalid, http.StatusBadRequest, model.ErrChannelProfitInvalid.Error()},
		{model.ErrChannelProfitConflict, http.StatusConflict, model.ErrChannelProfitConflict.Error()},
		{model.ErrTopUpBonusInvalidConfig, http.StatusBadRequest, model.ErrTopUpBonusInvalidConfig.Error()},
		{model.ErrTopUpBonusSchemaUnsupported, http.StatusBadRequest, model.ErrTopUpBonusSchemaUnsupported.Error()},
		{gorm.ErrRecordNotFound, http.StatusNotFound, "channel_not_found"},
		{service.ErrProfitTargetRatioUnavailable, http.StatusServiceUnavailable, profitUnavailableCode},
	} {
		if errors.Is(err, known.err) {
			common.ApiErrorStatus(c, known.status, err, gin.H{"code": known.code})
			return
		}
	}
	if err != nil && (err.Error() == "invalid_ratio_sync_factor" || err.Error() == "invalid_recharge_price_cny") {
		common.ApiErrorStatus(c, http.StatusBadRequest, err, gin.H{"code": err.Error()})
		return
	}
	common.ApiErrorStatus(c, http.StatusInternalServerError, err)
}

func respondMarginBelowFloor(c *gin.Context, warnings []service.ProfitMarginWarning) {
	c.JSON(http.StatusConflict, gin.H{
		"success": false,
		"code":    marginBelowFloorCode,
		"message": "channel profit would fall below the margin floor; confirm with force=1 to save anyway",
		"data":    redactWarningsForCaller(c, warnings),
	})
}

func respondProfitGateUnavailable(c *gin.Context, contextLabel string, err error) {
	common.SysError("profit control: " + contextLabel + " failed: " + err.Error())
	common.ApiErrorStatus(
		c,
		http.StatusServiceUnavailable,
		errors.New("profit control evaluation is temporarily unavailable; please retry"),
		gin.H{"code": profitUnavailableCode},
	)
}

func GetProfitControlConfig(c *gin.Context) {
	settings, err := model.CurrentProfitControlSettings()
	if err != nil {
		common.ApiErrorStatus(c, http.StatusInternalServerError, err)
		return
	}
	view, err := buildProfitControlConfigView(settings)
	if err != nil {
		common.ApiErrorStatus(c, http.StatusInternalServerError, err)
		return
	}
	common.ApiSuccess(c, view)
}

func UpdateProfitControlConfig(c *gin.Context) {
	var request struct {
		ExpectedVersion *int64          `json:"expected_version"`
		Config          json.RawMessage `json:"config"`
	}
	if !decodeProfitBody(c, &request) {
		return
	}
	if request.ExpectedVersion == nil || len(request.Config) == 0 {
		common.ApiErrorStatus(c, http.StatusBadRequest, errors.New("expected_version and config are required"), gin.H{"code": model.ErrProfitControlInvalidConfig.Error()})
		return
	}
	parsed, err := model.ParseProfitControlConfig(request.Config)
	if err != nil {
		respondProfitControlError(c, err)
		return
	}
	force := c.Query("force") == "1"
	var (
		eval     *service.ProfitEvaluateResult
		settings *model.ProfitControlSettings
		blocked  bool
		evalErr  error
	)
	saveErr := service.WithProfitMutationLock(func() error {
		eval, evalErr = service.EvaluateProfitDraft(service.ProfitEvaluateRequest{
			ProfitConfigOverride: &parsed.Config,
		})
		if evalErr != nil {
			return nil
		}
		if eval.Blocked && !force {
			blocked = true
			return nil
		}
		var err error
		settings, err = model.SaveProfitControlConfig(request.Config, *request.ExpectedVersion, c.GetInt("id"), time.Now())
		if err != nil {
			return err
		}
		service.InvalidateProfitControlCache()
		return nil
	})
	if evalErr != nil {
		respondProfitGateUnavailable(c, "evaluating global config save", evalErr)
		return
	}
	if blocked {
		respondMarginBelowFloor(c, eval.Warnings)
		return
	}
	if saveErr != nil {
		respondProfitControlError(c, saveErr)
		return
	}
	recordManageAudit(c, "profit_control.config.update", map[string]any{
		"from_version": *request.ExpectedVersion,
		"to_version":   settings.Version,
		"enabled":      settings.Config.Enabled,
		"enforce_mode": settings.Config.EnforceMode,
		"force":        force,
	})
	view, err := buildProfitControlConfigView(settings)
	if err != nil {
		common.ApiErrorStatus(c, http.StatusInternalServerError, err)
		return
	}
	resp := gin.H{"success": true, "message": "", "data": view}
	if eval != nil && len(eval.Warnings) > 0 {
		resp["margin_warnings"] = eval.Warnings
	}
	c.JSON(http.StatusOK, resp)
}

func GetProfitMatrix(c *gin.Context) {
	includeDisabled := c.Query("include_disabled") == "true" || c.Query("include_disabled") == "1"
	matrix, err := service.GetProfitMatrix(includeDisabled)
	if err != nil {
		common.ApiErrorStatus(c, http.StatusInternalServerError, err)
		return
	}
	redactMatrixForCaller(c, matrix)
	common.ApiSuccess(c, matrix)
}

func EvaluateProfitDraft(c *gin.Context) {
	var request service.ProfitEvaluateRequest
	if !decodeProfitBody(c, &request) {
		return
	}
	if (request.ProfitConfigOverride != nil || request.TopUpBonusOverride != nil) && c.GetInt("role") < common.RoleRootUser {
		common.ApiErrorStatus(c, http.StatusForbidden, errors.New("root permission is required to evaluate global config overrides"), gin.H{"code": "root_required"})
		return
	}
	if (request.BindingOverride != nil || request.AccountPriceOverride != nil) && !middleware.CanWithAccessToken(c, authz.UpstreamRead) {
		common.ApiErrorStatus(c, http.StatusForbidden, errors.New("upstream read permission is required"), gin.H{"code": "upstream_read_required"})
		return
	}
	result, err := service.EvaluateProfitDraft(request)
	if err != nil {
		respondProfitControlError(c, err)
		return
	}
	if result.Verdict != nil {
		redactVerdictForCaller(c, result.Verdict)
	}
	result.Warnings = redactWarningsForCaller(c, result.Warnings)
	common.ApiSuccess(c, result)
}

func ListChannelProfitSummaries(c *gin.Context) {
	rawIDs := strings.TrimSpace(c.Query("ids"))
	var ids []int
	if rawIDs != "" {
		parts := strings.Split(rawIDs, ",")
		if len(parts) > maxProfitSummaryChannels {
			common.ApiErrorStatus(c, http.StatusBadRequest, errors.New("ids must contain at most 500 channel ids"), gin.H{"code": model.ErrChannelProfitInvalid.Error()})
			return
		}
		ids = make([]int, 0, len(parts))
		for _, p := range parts {
			id, err := strconv.Atoi(strings.TrimSpace(p))
			if err != nil || id <= 0 {
				common.ApiErrorStatus(c, http.StatusBadRequest, errors.New("invalid channel id"), gin.H{"code": model.ErrChannelProfitInvalid.Error()})
				return
			}
			ids = append(ids, id)
		}
	}
	summaries, err := service.ListChannelProfitSummaries(ids)
	if err != nil {
		common.ApiErrorStatus(c, http.StatusInternalServerError, err)
		return
	}
	for i := range summaries {
		redactVerdictForCaller(c, &summaries[i])
	}
	common.ApiSuccess(c, summaries)
}

func GetChannelProfitDetail(c *gin.Context) {
	channelID, err := strconv.Atoi(c.Param("id"))
	if err != nil || channelID <= 0 {
		common.ApiErrorStatus(c, http.StatusBadRequest, errors.New("invalid channel id"), gin.H{"code": model.ErrChannelProfitInvalid.Error()})
		return
	}
	detail, err := service.GetChannelProfitDetail(channelID)
	if err != nil {
		respondProfitControlError(c, err)
		return
	}
	redactChannelDetailForCaller(c, detail)
	common.ApiSuccess(c, detail)
}

type updateChannelProfitRequest struct {
	RepairModelPriceRatios bool   `json:"repair_model_price_ratios"`
	ExpectedVersion        *int64 `json:"expected_version"`
	RechargePriceCNY       string `json:"recharge_price_cny"`
	FallbackUpstreamRatio  string `json:"fallback_upstream_ratio"`
	ModelPriceRatios       string `json:"model_price_ratios"`
	Exempt                 bool   `json:"exempt"`
	TargetMarginPercent    string `json:"target_margin_percent"`
	BufferPercent          string `json:"buffer_percent"`
	EnforceMode            string `json:"enforce_mode"`
	AllFailPolicy          string `json:"all_fail_policy"`
}

func UpdateChannelProfitConfig(c *gin.Context) {
	channelID, err := strconv.Atoi(c.Param("id"))
	if err != nil || channelID <= 0 {
		common.ApiErrorStatus(c, http.StatusBadRequest, errors.New("invalid channel id"), gin.H{"code": model.ErrChannelProfitInvalid.Error()})
		return
	}
	var req updateChannelProfitRequest
	if !decodeProfitBody(c, &req) {
		return
	}
	if req.ExpectedVersion == nil || *req.ExpectedVersion < 0 {
		common.ApiErrorStatus(c, http.StatusBadRequest, errors.New("expected_version is required"), gin.H{"code": model.ErrChannelProfitInvalid.Error()})
		return
	}
	force := c.Query("force") == "1"
	var (
		eval    *service.ProfitEvaluateResult
		record  *model.ChannelProfitConfig
		blocked bool
		evalErr error
	)
	saveErr := service.WithProfitMutationLock(func() error {
		ch, err := model.GetChannelById(channelID, false)
		if err != nil {
			return err
		}
		record = &model.ChannelProfitConfig{
			ChannelId:             channelID,
			ChannelCreatedTime:    ch.CreatedTime,
			RechargePriceCNY:      req.RechargePriceCNY,
			FallbackUpstreamRatio: req.FallbackUpstreamRatio,
			ModelPriceRatios:      req.ModelPriceRatios,
			Exempt:                req.Exempt,
			TargetMarginPercent:   req.TargetMarginPercent,
			BufferPercent:         req.BufferPercent,
			EnforceMode:           req.EnforceMode,
			AllFailPolicy:         req.AllFailPolicy,
			UpdatedAt:             time.Now().Unix(),
			UpdatedBy:             c.GetInt("id"),
		}
		if err := record.Validate(); err != nil {
			return err
		}
		eval, evalErr = service.EvaluateProfitDraft(service.ProfitEvaluateRequest{
			ChannelProfitOverride: &service.ProfitChannelProfitOverride{
				ChannelID: channelID,
				Config:    *record,
			},
		})
		if evalErr != nil {
			return nil
		}
		if eval.Blocked && !force {
			blocked = true
			return nil
		}
		if err := model.SaveChannelProfitConfigWithRepair(record, *req.ExpectedVersion, req.RepairModelPriceRatios); err != nil {
			return err
		}
		service.InvalidateProfitControlCache()
		return nil
	})
	if evalErr != nil {
		respondProfitGateUnavailable(c, "evaluating channel profit save", evalErr)
		return
	}
	if blocked {
		respondMarginBelowFloor(c, eval.Warnings)
		return
	}
	if saveErr != nil {
		respondProfitControlError(c, saveErr)
		return
	}
	recordManageAudit(c, "channel.profit_config.update", map[string]any{
		"channel_id":                channelID,
		"from_version":              *req.ExpectedVersion,
		"to_version":                record.Version,
		"exempt":                    record.Exempt,
		"repair_model_price_ratios": req.RepairModelPriceRatios,
		"enforce_mode":              record.EnforceMode,
		"force":                     force,
	})
	detail, err := service.GetChannelProfitDetail(channelID)
	if err != nil {
		common.ApiErrorStatus(c, http.StatusInternalServerError, err)
		return
	}
	redactChannelDetailForCaller(c, detail)
	resp := gin.H{"success": true, "message": "", "data": detail}
	if eval != nil && len(eval.Warnings) > 0 {
		resp["margin_warnings"] = redactWarningsForCaller(c, eval.Warnings)
	}
	c.JSON(http.StatusOK, resp)
}
