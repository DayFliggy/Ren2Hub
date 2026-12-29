package controller

import (
	"context"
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

func upstreamFailure(c *gin.Context, status int, code string) {
	c.AbortWithStatusJSON(status, gin.H{"success": false, "code": code, "message": code})
}

func writeUpstreamResult(c *gin.Context, data any, err error) {
	if err == nil {
		c.JSON(http.StatusOK, gin.H{"success": true, "data": data})
		return
	}
	if errors.Is(err, gorm.ErrRecordNotFound) {
		upstreamFailure(c, 404, "not_found")
		return
	}
	// Errors from transports and databases can contain URLs, credentials or SQL.
	// Expose only codes in the local contract.
	code := err.Error()
	status := http.StatusInternalServerError
	switch code {
	case "remote_key_already_bound", "remote_key_locate_ambiguous", "upstream_account_changed", "channel_changed", "credential_undecryptable", "reauth_required", "account_inactive", "remote_pat_limit", "upstream_key_inactive":
		status = http.StatusConflict
	case "remote_key_not_found":
		status = http.StatusNotFound
	case "channel_key_mismatch", "invalid_base_url", "invalid_proxy_url", "invalid_upstream_request", "unsupported_platform", "challenge_invalid", "invalid_ratio_sync_factor", "invalid_recharge_price_cny", "invalid_key_name", "invalid_account_name", "invalid_credentials", "invalid_expires_at", "invalid_expired_time", "invalid_verification_code", "upstream_channel_base_url_required", "upstream_models_key_required", "invalid_channel_model_too_long":
		status = http.StatusBadRequest
	case "legacy_user_mismatch", "newapi_password_key_missing", "legacy_login_unavailable":
		status = http.StatusBadRequest
	case "challenge_limit", "upstream_rate_limited":
		status = http.StatusTooManyRequests
		var remote *service.UpstreamRemoteError
		if errors.As(err, &remote) && remote.RetryAfter > 0 {
			c.Header("Retry-After", strconv.FormatInt(int64((remote.RetryAfter+time.Second-1)/time.Second), 10))
		}
	case "upstream_sync_deadline":
		status = http.StatusGatewayTimeout
	case "upstream_pagination_limit_exceeded", "upstream_invalid_response", "upstream_pagination_incomplete", "upstream_timeout", "upstream_unreachable", "upstream_auth_failed", "upstream_request_rejected", "upstream_refresh_unavailable", "token_expired":
		status = http.StatusBadGateway
	case "persistent_secret_required":
		status = http.StatusServiceUnavailable
	default:
		var remote *service.UpstreamRemoteError
		if errors.As(err, &remote) {
			code = "upstream_remote_error"
			status = http.StatusBadGateway
		} else {
			code = "upstream_operation_failed"
		}
	}
	upstreamFailure(c, status, code)
}

const (
	defaultUpstreamBodyLimit = 65536
	channelUpstreamBodyLimit = 1 << 20 // 1 MiB: accommodates up to 5000 models plus mappings and overrides
)

func upstreamBody(c *gin.Context, dst any) bool {
	return upstreamBodyWithLimit(c, dst, defaultUpstreamBodyLimit)
}

func upstreamBodyWithLimit(c *gin.Context, dst any, limit int64) bool {
	dec := json.NewDecoder(http.MaxBytesReader(c.Writer, c.Request.Body, limit))
	dec.DisallowUnknownFields()
	// Decode through a pointer so JSON null cannot pass as an empty object.
	if err := dec.Decode(&dst); err != nil || dst == nil || dec.Decode(&struct{}{}) != io.EOF {
		upstreamFailure(c, 400, "invalid_upstream_request")
		return false
	}
	return true
}

func upstreamIDs(c *gin.Context, extra string) (int, int, bool) {
	id, err := strconv.Atoi(c.Param("id"))
	if err != nil || id <= 0 {
		upstreamFailure(c, 400, "invalid_id")
		return 0, 0, false
	}
	if extra == "" {
		return id, 0, true
	}
	child, err := strconv.Atoi(c.Param(extra))
	if err != nil || child <= 0 {
		upstreamFailure(c, 400, "invalid_id")
		return 0, 0, false
	}
	return id, child, true
}

func RequireUpstreamChannelWrite(c *gin.Context) {
	if !middleware.CanWithAccessToken(c, authz.ChannelSensitiveWrite) {
		upstreamFailure(c, 403, "channel_sensitive_write_required")
		return
	}
	c.Next()
}

func upstreamAccountView(a *model.ManagedUpstreamAccount) (gin.H, error) {
	groups := []service.UpstreamGroup{}
	subscriptions := []service.UpstreamSubscription{}
	var meta service.UpstreamSiteMeta
	for _, snapshot := range []struct {
		raw  string
		dest any
	}{{a.GroupsJSON, &groups}, {a.SubscriptionsJSON, &subscriptions}, {a.SiteMetaJSON, &meta}} {
		if snapshot.raw != "" {
			if err := common.UnmarshalJsonStr(snapshot.raw, snapshot.dest); err != nil {
				return nil, err
			}
		}
	}
	if groups == nil {
		groups = []service.UpstreamGroup{}
	}
	if subscriptions == nil {
		subscriptions = []service.UpstreamSubscription{}
	}
	view := gin.H{"identity": a.Identity(), "id": a.ID, "name": a.Name, "platform": a.Platform, "base_url": a.BaseURL, "has_proxy": a.ProxyURL != "", "status": a.Status, "last_error": a.LastError, "last_sync_at": a.LastSyncAt, "next_sync_at": a.NextSyncAt, "upstream_groups": groups, "subscriptions": subscriptions, "site_meta": meta}
	if a.DefaultRechargePriceCNY != "" {
		view["default_recharge_price_cny"] = a.DefaultRechargePriceCNY
	}
	return view, nil
}

func ListManagedUpstreams(c *gin.Context) {
	rows, err := model.ListManagedUpstreamAccounts(c.Request.Context())
	if err != nil {
		writeUpstreamResult(c, nil, err)
		return
	}
	views := make([]gin.H, 0, len(rows))
	for i := range rows {
		v, err := upstreamAccountView(&rows[i])
		if err != nil {
			writeUpstreamResult(c, nil, err)
			return
		}
		views = append(views, v)
	}
	writeUpstreamResult(c, views, nil)
}
func GetManagedUpstream(c *gin.Context) {
	id, _, ok := upstreamIDs(c, "")
	if !ok {
		return
	}
	row, err := model.GetManagedUpstreamAccount(c.Request.Context(), id)
	if err != nil {
		writeUpstreamResult(c, nil, err)
		return
	}
	v, err := upstreamAccountView(row)
	writeUpstreamResult(c, v, err)
}
func ListUpstreamBindingsForChannels(c *gin.Context) {
	parts := strings.Split(c.Query("channel_ids"), ",")
	if len(parts) > 500 {
		upstreamFailure(c, 400, "invalid_id")
		return
	}
	ids := make([]int, 0, len(parts))
	for _, part := range parts {
		id, err := strconv.Atoi(strings.TrimSpace(part))
		if err != nil || id < 1 {
			upstreamFailure(c, 400, "invalid_id")
			return
		}
		ids = append(ids, id)
	}
	bindings, err := model.ListUpstreamBindingsForChannels(ids)
	writeUpstreamResult(c, bindings, err)
}
func ProbeUpstream(c *gin.Context) {
	var body struct {
		Platform string `json:"platform"`
		BaseURL  string `json:"base_url"`
		ProxyURL string `json:"proxy_url"`
	}
	if upstreamBody(c, &body) {
		caps, err := service.ProbeUpstream(c.Request.Context(), body.Platform, body.BaseURL, body.ProxyURL)
		writeUpstreamResult(c, caps, err)
	}
}
func StartUpstreamAuth(c *gin.Context) {
	var body service.UpstreamAuthRequest
	if !upstreamBody(c, &body) {
		return
	}
	result, err := service.StartUpstreamAuth(c.Request.Context(), c.GetInt("id"), body)
	writeUpstreamResult(c, result, err)
}
func CompleteUpstreamAuth(c *gin.Context) {
	var body struct {
		Challenge string `json:"challenge"`
		Code      string `json:"code"`
	}
	if !upstreamBody(c, &body) {
		return
	}
	result, err := service.CompleteUpstreamAuth(c.Request.Context(), c.GetInt("id"), body.Challenge, body.Code)
	writeUpstreamResult(c, result, err)
}
func EditManagedUpstream(c *gin.Context) {
	id, _, ok := upstreamIDs(c, "")
	if !ok {
		return
	}
	var body struct {
		Name                    *string `json:"name"`
		Enabled                 *bool   `json:"enabled"`
		DefaultRechargePriceCNY *string `json:"default_recharge_price_cny"`
	}
	if !upstreamBody(c, &body) {
		return
	}
	if body.Name == nil && body.Enabled == nil && body.DefaultRechargePriceCNY == nil {
		upstreamFailure(c, 400, "invalid_upstream_request")
		return
	}
	if body.DefaultRechargePriceCNY != nil {
		if _, err := model.NormalizeOptionalRechargePriceCNY(*body.DefaultRechargePriceCNY); err != nil {
			upstreamFailure(c, 400, "invalid_recharge_price_cny")
			return
		}
	}
	force := c.Query("force") == "1"
	var (
		eval    *service.ProfitEvaluateResult
		blocked bool
		evalErr error
	)
	saveErr := service.WithProfitMutationLock(func() error {
		if body.DefaultRechargePriceCNY != nil {
			pc, pcErr := model.CurrentProfitControlSettings()
			if pcErr != nil {
				evalErr = pcErr
				return nil
			}
			if pc.Config.Enabled {
				eval, evalErr = service.EvaluateProfitDraft(service.ProfitEvaluateRequest{
					AccountPriceOverride: &service.ProfitAccountPriceOverride{
						AccountID:               id,
						DefaultRechargePriceCNY: *body.DefaultRechargePriceCNY,
					},
				})
				if evalErr != nil {
					if errors.Is(evalErr, gorm.ErrRecordNotFound) {
						return gorm.ErrRecordNotFound
					}
					return nil
				}
				if eval.Blocked && !force {
					blocked = true
					return nil
				}
			}
		}
		return service.UpdateManagedUpstream(id, body.Name, nil, nil, body.Enabled, body.DefaultRechargePriceCNY)
	})
	if evalErr != nil && !errors.Is(evalErr, gorm.ErrRecordNotFound) {
		respondProfitGateUnavailable(c, "evaluating upstream account default recharge price", evalErr)
		return
	}
	if blocked {
		respondMarginBelowFloor(c, eval.Warnings)
		return
	}
	if saveErr != nil {
		writeUpstreamResult(c, nil, saveErr)
		return
	}
	if body.DefaultRechargePriceCNY != nil {
		recordManageAudit(c, "upstream.account.update", map[string]any{
			"account_id":                 id,
			"default_recharge_price_cny": *body.DefaultRechargePriceCNY,
			"force":                      force,
		})
	}
	resp := gin.H{"success": true, "data": nil}
	if eval != nil && len(eval.Warnings) > 0 {
		resp["margin_warnings"] = redactWarningsForCaller(c, eval.Warnings)
	}
	c.JSON(http.StatusOK, resp)
}
func EditManagedEndpoint(c *gin.Context) {
	id, _, ok := upstreamIDs(c, "")
	if !ok {
		return
	}
	var body struct {
		BaseURL  *string `json:"base_url"`
		ProxyURL *string `json:"proxy_url"`
	}
	if !upstreamBody(c, &body) {
		return
	}
	if body.BaseURL == nil && body.ProxyURL == nil {
		upstreamFailure(c, 400, "invalid_upstream_request")
		return
	}
	writeUpstreamResult(c, nil, service.UpdateManagedUpstream(id, nil, body.BaseURL, body.ProxyURL, nil, nil))
}
func DeleteManagedUpstream(c *gin.Context) {
	id, _, ok := upstreamIDs(c, "")
	if ok {
		writeUpstreamResult(c, nil, service.DeleteManagedUpstream(id))
	}
}
func SyncManagedUpstream(c *gin.Context) {
	id, _, ok := upstreamIDs(c, "")
	if ok {
		writeUpstreamResult(c, nil, service.SyncUpstreamAccount(c.Request.Context(), id))
	}
}
func ListManagedKeys(c *gin.Context) {
	id, _, ok := upstreamIDs(c, "")
	if !ok {
		return
	}
	keys, err := service.ListManagedKeys(c.Request.Context(), id)
	writeUpstreamResult(c, keys, err)
}
func CreateManagedKey(c *gin.Context) {
	id, _, ok := upstreamIDs(c, "")
	if !ok {
		return
	}
	var body service.UpstreamKeyInput
	if !upstreamBody(c, &body) {
		return
	}
	key, err := service.CreateManagedKey(c.Request.Context(), id, body)
	writeUpstreamResult(c, key, err)
}
func EditManagedKey(c *gin.Context) {
	id, key, ok := upstreamIDs(c, "key_id")
	if !ok {
		return
	}
	var body service.UpstreamKeyInput
	if upstreamBody(c, &body) {
		writeUpstreamResult(c, nil, service.UpdateManagedKey(c.Request.Context(), id, key, body))
	}
}
func ToggleManagedKey(c *gin.Context) {
	id, key, ok := upstreamIDs(c, "key_id")
	if !ok {
		return
	}
	var body struct {
		Enabled *bool `json:"enabled"`
	}
	if !upstreamBody(c, &body) {
		return
	}
	if body.Enabled == nil {
		upstreamFailure(c, 400, "invalid_upstream_request")
		return
	}
	writeUpstreamResult(c, nil, service.SetManagedKeyEnabled(c.Request.Context(), id, key, *body.Enabled))
}
func DeleteManagedKey(c *gin.Context) {
	id, key, ok := upstreamIDs(c, "key_id")
	if ok {
		writeUpstreamResult(c, nil, service.DeleteManagedKey(c.Request.Context(), id, key))
	}
}
func ListManagedBindings(c *gin.Context) {
	id, _, ok := upstreamIDs(c, "")
	if !ok {
		return
	}
	rows, err := model.ListUpstreamBindings(id)
	writeUpstreamResult(c, rows, err)
}
func BindManagedChannel(c *gin.Context) {
	id, key, ok := upstreamIDs(c, "key_id")
	if !ok {
		return
	}
	var body struct {
		ChannelID int `json:"channel_id"`
	}
	if !upstreamBody(c, &body) {
		return
	}
	if body.ChannelID < 1 {
		upstreamFailure(c, 400, "invalid_id")
		return
	}
	writeUpstreamResult(c, nil, service.BindManagedChannel(c.Request.Context(), id, key, body.ChannelID))
}
func optionalUpstreamBody(c *gin.Context, dst any) bool {
	if c.Request.Body == nil || c.Request.ContentLength == 0 {
		return true
	}
	raw, err := io.ReadAll(http.MaxBytesReader(c.Writer, c.Request.Body, 65536))
	if err != nil {
		upstreamFailure(c, 400, "invalid_upstream_request")
		return false
	}
	if len(strings.TrimSpace(string(raw))) == 0 {
		return true
	}
	dec := json.NewDecoder(strings.NewReader(string(raw)))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&dst); err != nil || dst == nil || dec.Decode(&struct{}{}) != io.EOF {
		upstreamFailure(c, 400, "invalid_upstream_request")
		return false
	}
	return true
}

func FetchManagedUpstreamModels(c *gin.Context) {
	extra := ""
	if c.Param("key_id") != "" {
		extra = "key_id"
	}
	id, keyID, ok := upstreamIDs(c, extra)
	if !ok {
		return
	}
	var body struct {
		Group   string `json:"group"`
		GroupID int    `json:"group_id"`
		BaseURL string `json:"base_url"`
	}
	if !optionalUpstreamBody(c, &body) {
		return
	}
	if body.GroupID < 0 {
		upstreamFailure(c, 400, "invalid_upstream_request")
		return
	}
	models, err := service.FetchManagedUpstreamModels(c.Request.Context(), id, service.UpstreamModelFetchInput{
		KeyID:   keyID,
		Group:   body.Group,
		GroupID: body.GroupID,
		BaseURL: body.BaseURL,
	})
	writeUpstreamResult(c, models, err)
}
func CreateManagedChannel(c *gin.Context) {
	extra := ""
	if c.Param("key_id") != "" {
		extra = "key_id"
	}
	id, key, ok := upstreamIDs(c, extra)
	if !ok {
		return
	}
	var body struct {
		Name                               string                    `json:"name"`
		Models                             string                    `json:"models"`
		BaseURL                            string                    `json:"base_url"`
		NewKey                             *service.UpstreamKeyInput `json:"new_key"`
		ModelMapping                       string                    `json:"model_mapping"`
		Priority                           *int64                    `json:"priority"`
		Weight                             *uint                     `json:"weight"`
		MaxConcurrency                     *int                      `json:"max_concurrency"`
		TestModel                          string                    `json:"test_model"`
		AutoBan                            *int                      `json:"auto_ban"`
		Tag                                string                    `json:"tag"`
		Remark                             string                    `json:"remark"`
		HeaderOverride                     string                    `json:"header_override"`
		ParamOverride                      string                    `json:"param_override"`
		StatusCodeMapping                  string                    `json:"status_code_mapping"`
		SystemPrompt                       string                    `json:"system_prompt"`
		SystemPromptOverride               bool                      `json:"system_prompt_override"`
		UpstreamModelUpdateCheckEnabled    bool                      `json:"upstream_model_update_check_enabled"`
		UpstreamModelUpdateAutoSyncEnabled bool                      `json:"upstream_model_update_auto_sync_enabled"`
		TaskExtendPluginKeys               []string                  `json:"task_extend_plugin_keys"`
	}
	if !upstreamBodyWithLimit(c, &body, channelUpstreamBodyLimit) {
		return
	}
	if (key == 0) != (body.NewKey != nil) {
		upstreamFailure(c, 400, "invalid_upstream_request")
		return
	}
	if len(body.TaskExtendPluginKeys) > 0 && !middleware.CanWithAccessToken(c, authz.TaskPluginBind) {
		upstreamFailure(c, 403, "task_plugin_bind_required")
		return
	}
	opts := &service.UpstreamChannelCreateOptions{
		ModelMapping:                       body.ModelMapping,
		Priority:                           body.Priority,
		Weight:                             body.Weight,
		MaxConcurrency:                     body.MaxConcurrency,
		TestModel:                          body.TestModel,
		AutoBan:                            body.AutoBan,
		Tag:                                body.Tag,
		Remark:                             body.Remark,
		HeaderOverride:                     body.HeaderOverride,
		ParamOverride:                      body.ParamOverride,
		StatusCodeMapping:                  body.StatusCodeMapping,
		SystemPrompt:                       body.SystemPrompt,
		SystemPromptOverride:               body.SystemPromptOverride,
		UpstreamModelUpdateCheckEnabled:    body.UpstreamModelUpdateCheckEnabled,
		UpstreamModelUpdateAutoSyncEnabled: body.UpstreamModelUpdateAutoSyncEnabled,
		TaskExtendPluginKeys:               body.TaskExtendPluginKeys,
	}
	channelID, err := service.CreateManagedChannelWithOptions(c.Request.Context(), id, key, body.NewKey, body.Name, body.Models, body.BaseURL, opts)
	writeUpstreamResult(c, gin.H{"channel_id": channelID}, err)
}
func EditManagedBinding(c *gin.Context) {
	id, ch, ok := upstreamIDs(c, "channel_id")
	if !ok {
		return
	}
	var body struct {
		Enabled *bool   `json:"ratio_sync_enabled"`
		Factor  *string `json:"ratio_sync_factor"`
	}
	if !upstreamBody(c, &body) {
		return
	}
	if body.Enabled == nil && body.Factor == nil {
		upstreamFailure(c, 400, "invalid_upstream_request")
		return
	}
	if body.Factor != nil {
		if _, err := model.NormalizeChannelRatio(*body.Factor); err != nil {
			upstreamFailure(c, 400, "invalid_ratio_sync_factor")
			return
		}
	}
	// Resolve any missing/stale Sub2API upstream ratio BEFORE evaluating the margin floor
	// without mutating binding or channel_ratio. If profit control is active and force is false,
	// commit skips inline re-probing so a failed pre-probe never triggers an un-gated second probe writeback.
	pc, pcErr := model.CurrentProfitControlSettings()
	if pcErr != nil {
		respondProfitGateUnavailable(c, "loading profit control config for binding save", pcErr)
		return
	}
	force := c.Query("force") == "1"
	if pc.Config.Enabled {
		if probeErr := service.PrepareManagedBindingSyncProbe(c.Request.Context(), id, ch, body.Enabled, body.Factor); probeErr != nil {
			writeUpstreamResult(c, nil, probeErr)
			return
		}
	}
	var (
		eval    *service.ProfitEvaluateResult
		blocked bool
		evalErr error
	)
	saveErr := service.WithProfitMutationLock(func() error {
		pcLocked, lockErr := model.CurrentProfitControlSettings()
		if lockErr != nil {
			evalErr = lockErr
			return nil
		}
		allowInlineSub2Probe := true
		if pcLocked.Config.Enabled {
			eval, evalErr = service.EvaluateProfitDraft(service.ProfitEvaluateRequest{
				BindingOverride: &service.ProfitBindingOverride{
					ChannelID:        ch,
					RatioSyncEnabled: body.Enabled,
					RatioSyncFactor:  body.Factor,
				},
			})
			if evalErr != nil {
				if errors.Is(evalErr, gorm.ErrRecordNotFound) {
					return gorm.ErrRecordNotFound
				}
				if errors.Is(evalErr, service.ErrProfitTargetRatioUnavailable) && force {
					evalErr = nil
				} else {
					return nil
				}
			}
			if eval != nil && eval.Blocked && !force {
				blocked = true
				return nil
			}
			if !force {
				allowInlineSub2Probe = false
			}
		}
		return service.UpdateManagedBindingWithProbeControl(c.Request.Context(), id, ch, body.Enabled, body.Factor, allowInlineSub2Probe)
	})
	if evalErr != nil && !errors.Is(evalErr, gorm.ErrRecordNotFound) {
		respondProfitGateUnavailable(c, "evaluating upstream binding save", evalErr)
		return
	}
	if blocked {
		respondMarginBelowFloor(c, eval.Warnings)
		return
	}
	if saveErr != nil {
		writeUpstreamResult(c, nil, saveErr)
		return
	}
	auditPayload := map[string]any{
		"account_id": id,
		"channel_id": ch,
		"force":      force,
	}
	if body.Enabled != nil {
		auditPayload["ratio_sync_enabled"] = *body.Enabled
	}
	if body.Factor != nil {
		auditPayload["ratio_sync_factor"] = *body.Factor
	}
	recordManageAudit(c, "upstream.binding.update", auditPayload)
	resp := gin.H{"success": true, "data": nil}
	if eval != nil && len(eval.Warnings) > 0 {
		resp["margin_warnings"] = redactWarningsForCaller(c, eval.Warnings)
	}
	c.JSON(http.StatusOK, resp)
}
func ReverifyManagedBinding(c *gin.Context) {
	id, ch, ok := upstreamIDs(c, "channel_id")
	if ok {
		writeUpstreamResult(c, nil, service.ReverifyManagedBinding(c.Request.Context(), id, ch))
	}
}
func DeleteManagedBinding(c *gin.Context) {
	id, ch, ok := upstreamIDs(c, "channel_id")
	if ok {
		writeUpstreamResult(c, nil, service.DeleteManagedBinding(id, ch))
	}
}

type upstreamAccountSyncHandler struct{}

func (upstreamAccountSyncHandler) Type() string            { return model.SystemTaskTypeUpstreamAccountSync }
func (upstreamAccountSyncHandler) Enabled() bool           { return true }
func (upstreamAccountSyncHandler) Interval() time.Duration { return time.Minute }
func (upstreamAccountSyncHandler) NewPayload() any         { return nil }
func (upstreamAccountSyncHandler) Run(ctx context.Context, task *model.SystemTask, runnerID string) {
	err := service.SyncDueUpstreams(ctx)
	status := model.SystemTaskStatusSucceeded
	if err != nil {
		status = model.SystemTaskStatusFailed
	}
	finishSystemTaskHandler(task, runnerID, status, nil, err)
}
