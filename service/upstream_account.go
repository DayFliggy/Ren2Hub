package service

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/pkg/jsplugin"
	"github.com/QuantumNous/new-api/relaykit/dto"
	"gorm.io/gorm"
)

var managedAccountLocks = func() (locks [127]chan struct{}) {
	for i := range locks {
		locks[i] = make(chan struct{}, 1)
	}
	return
}()

func managedAccountLock(id int) chan struct{} {
	return managedAccountLocks[uint(id)%uint(len(managedAccountLocks))]
}

func lockManagedAccount(id int) func() {
	lock := managedAccountLock(id)
	lock <- struct{}{}
	return func() { <-lock }
}

type upstreamRotation struct {
	previous string
	cred     UpstreamCredential
}

var pendingRotations sync.Map // account ID -> upstreamRotation, serialized by lockManagedAccount
func adapterForAccount(ctx context.Context, a *model.UpstreamAccount, force bool) (*upstreamAdapter, error) {
	if a.Status != "active" {
		return nil, errors.New("account_inactive")
	}
	c, err := credentialForAccount(a)
	if err != nil {
		return nil, err
	}
	adapter, err := newUpstreamAdapter(a.Platform, a.BaseURL, a.ProxyURL, c)
	if err != nil || a.Platform != "sub2api" {
		return adapter, err
	}
	pending, ok := pendingRotations.Load(a.ID)
	if ok && pending.(upstreamRotation).previous != a.CredentialCiphertext {
		pendingRotations.Delete(a.ID)
		ok = false
	}
	now := time.Now()
	if !ok && !force && c.AccessExpiresAt >= now.Add(2*time.Hour).Unix() && c.RefreshExpiresAt >= now.Add(7*24*time.Hour).Unix() {
		return adapter, nil
	}
	if ok {
		c = pending.(upstreamRotation).cred
	} else {
		c, err = adapter.Refresh(ctx)
		if err != nil {
			return nil, err
		}
		pendingRotations.Store(a.ID, upstreamRotation{a.CredentialCiphertext, c})
	}
	ciphertext, err := sealUpstreamCredential(a, c)
	if err != nil {
		return nil, err
	}
	for i := 0; i < 3; i++ {
		err = model.UpdateUpstreamAccountCAS(a.ID, a.Version, map[string]any{"credential_ciphertext": ciphertext})
		if err == nil {
			a.Version++
			a.CredentialCiphertext = ciphertext
			pendingRotations.Delete(a.ID)
			adapter.cred = c
			return adapter, nil
		}
		if errors.Is(err, model.ErrUpstreamAccountConflict) || ctx.Err() != nil {
			break
		}
		time.Sleep(time.Duration(i+1) * 10 * time.Millisecond)
	}
	common.SysError(fmt.Sprintf("upstream refresh persistence failed account_id=%d", a.ID))
	return nil, err
}
func withManagedAdapter[T any](ctx context.Context, id int, run func(*upstreamAdapter) (T, error)) (zero T, err error) {
	defer lockManagedAccount(id)()
	a, err := model.GetUpstreamAccount(id)
	if err != nil {
		return
	}
	ad, err := adapterForAccount(ctx, a, false)
	if err != nil {
		return
	}
	v, err := run(ad)
	if err != nil && err.Error() == "token_expired" && a.Platform == "sub2api" {
		ad, err = adapterForAccount(ctx, a, true)
		if err != nil {
			return zero, err
		}
		return run(ad)
	}
	return v, err
}
func ListManagedKeys(ctx context.Context, id int) ([]UpstreamRemoteKey, error) {
	return withManagedAdapter(ctx, id, func(a *upstreamAdapter) ([]UpstreamRemoteKey, error) { return a.ListKeys(ctx) })
}

// UpstreamModelFetchInput specifies optional scope hints when discovering models
// from a managed upstream account prior to creating a local channel.
const (
	UpstreamModelSourceKey          = "key"
	UpstreamModelSourceGroupCatalog = "group_catalog"
	maxChannelModelNameBytes        = 255
)

type UpstreamModelFetchInput struct {
	KeyID   int
	Group   string
	GroupID int
	BaseURL string
}

type UpstreamModelFetchResult struct {
	Models    []string `json:"models"`
	Source    string   `json:"source"`
	Truncated bool     `json:"truncated"`
}

func normalizeAndValidateChannelModels(raw string) (string, error) {
	seen := make(map[string]struct{})
	out := make([]string, 0)
	for _, part := range strings.Split(raw, ",") {
		m := strings.TrimSpace(part)
		if m == "" {
			continue
		}
		if len(m) > maxChannelModelNameBytes {
			return "", errors.New("invalid_channel_model_too_long")
		}
		if hasControlRune(m) {
			return "", errors.New("invalid_upstream_request")
		}
		if _, ok := seen[m]; ok {
			continue
		}
		seen[m] = struct{}{}
		out = append(out, m)
	}
	if len(out) == 0 {
		return "", errors.New("invalid_upstream_request")
	}
	return strings.Join(out, ","), nil
}

func validateSingleManagedChannelKey(raw string) (string, error) {
	key := strings.TrimSpace(raw)
	if key == "" || strings.ContainsAny(key, "\r\n") {
		return "", remoteError("upstream_invalid_response")
	}
	return key, nil
}

func resolveSub2APIChannelBaseURL(accountBaseURL string, groups []UpstreamGroup, groupID int) (string, error) {
	platform := ""
	for _, g := range groups {
		if g.ID == groupID {
			platform = g.Platform
			break
		}
	}
	switch platform {
	case "antigravity":
		return strings.TrimRight(accountBaseURL, "/") + "/antigravity", nil
	case "openai", "anthropic", "gemini", "composite":
		return accountBaseURL, nil
	default:
		return "", errors.New("upstream_channel_base_url_required")
	}
}

func FetchManagedUpstreamModels(ctx context.Context, id int, in UpstreamModelFetchInput) (UpstreamModelFetchResult, error) {
	baseURL := strings.TrimSpace(in.BaseURL)
	return withManagedAdapter(ctx, id, func(ad *upstreamAdapter) (UpstreamModelFetchResult, error) {
		var zero UpstreamModelFetchResult
		a, err := model.GetUpstreamAccount(id)
		if err != nil {
			return zero, err
		}
		if baseURL != "" {
			if !sameUpstreamOrigin(a.BaseURL, baseURL) {
				return zero, errors.New("invalid_base_url")
			}
			if err := validateUpstreamEndpoint(a.Platform, baseURL, a.ProxyURL); err != nil {
				return zero, err
			}
		}
		// Key-scoped fetch always verifies the key itself via /v1/models and never
		// silently falls back to a group catalog that may include unauthorized models.
		if in.KeyID > 0 {
			key, err := ad.GetKey(ctx, in.KeyID)
			if err != nil {
				return zero, err
			}
			if key.Status != "active" {
				return zero, errors.New("upstream_key_inactive")
			}
			targetURL := baseURL
			if targetURL == "" {
				if a.Platform == "sub2api" {
					groups := []UpstreamGroup{}
					if snap, ok := cachedAccountSnapshot(a); ok {
						groups = snap.Groups
					}
					resolved, resolveErr := resolveSub2APIChannelBaseURL(a.BaseURL, groups, key.UpstreamGroupID)
					if resolveErr != nil {
						snap, snapErr := ad.Snapshot(ctx)
						if snapErr != nil {
							return zero, snapErr
						}
						resolved, resolveErr = resolveSub2APIChannelBaseURL(a.BaseURL, snap.Groups, key.UpstreamGroupID)
					}
					if resolveErr != nil {
						return zero, resolveErr
					}
					targetURL = resolved
				} else {
					targetURL = a.BaseURL
				}
			}
			raw, err := ad.Reveal(ctx, key.ID)
			if err != nil {
				return zero, err
			}
			if a.Platform == "newapi" {
				raw = "sk-" + normalizeNewAPIKey(raw)
			}
			models, truncated, err := ad.fetchOpenAIModelList(ctx, targetURL, raw)
			if err != nil {
				return zero, err
			}
			return UpstreamModelFetchResult{
				Models:    models,
				Source:    UpstreamModelSourceKey,
				Truncated: truncated,
			}, nil
		}

		// Keyless fetch queries the upstream group catalog and marks the source explicitly.
		if a.Platform == "newapi" {
			group := strings.TrimSpace(in.Group)
			if group == "" {
				if snap, ok := cachedAccountSnapshot(a); ok {
					group = strings.TrimSpace(snap.UserGroup)
				}
			}
			models, truncated, err := ad.newAPIModels(ctx, group)
			if err != nil {
				return zero, err
			}
			return UpstreamModelFetchResult{
				Models:    models,
				Source:    UpstreamModelSourceGroupCatalog,
				Truncated: truncated,
			}, nil
		}

		// Sub2API keyless catalog via /api/v1/channels/available (opt-in on upstream).
		models, truncated, err := ad.sub2AvailableModels(ctx, in.GroupID, in.Group)
		if err != nil {
			if err.Error() == "upstream_http_404" || err.Error() == "upstream_http_501" {
				return zero, errors.New("upstream_models_key_required")
			}
			return zero, err
		}
		if len(models) == 0 {
			return zero, errors.New("upstream_models_key_required")
		}
		return UpstreamModelFetchResult{
			Models:    models,
			Source:    UpstreamModelSourceGroupCatalog,
			Truncated: truncated,
		}, nil
	})
}
func CreateManagedKey(ctx context.Context, id int, in UpstreamKeyInput) (UpstreamRemoteKey, error) {
	return withManagedAdapter(ctx, id, func(a *upstreamAdapter) (UpstreamRemoteKey, error) { return a.CreateKey(ctx, in) })
}
func UpdateManagedKey(ctx context.Context, id, keyID int, in UpstreamKeyInput) error {
	_, err := withManagedAdapter(ctx, id, func(a *upstreamAdapter) (bool, error) { return false, a.UpdateKey(ctx, keyID, in) })
	return err
}
func SetManagedKeyEnabled(ctx context.Context, id, keyID int, enabled bool) error {
	_, err := withManagedAdapter(ctx, id, func(a *upstreamAdapter) (bool, error) { return false, a.SetKeyEnabled(ctx, keyID, enabled) })
	return err
}
func DeleteManagedKey(ctx context.Context, id, keyID int) error {
	_, err := withManagedAdapter(ctx, id, func(a *upstreamAdapter) (bool, error) { return false, a.DeleteKey(ctx, keyID) })
	return err
}
func UpdateManagedUpstream(id int, name, baseURL, proxyURL *string, enabled *bool, defaultRechargePriceCNY *string) error {
	defer lockManagedAccount(id)()
	a, err := model.GetUpstreamAccount(id)
	if err != nil {
		return err
	}
	updates := map[string]any{}
	if name != nil {
		v := strings.TrimSpace(*name)
		if v == "" || len(v) > 128 {
			return errors.New("invalid_account_name")
		}
		updates["name"] = v
	}
	if enabled != nil {
		if !*enabled {
			updates["status"] = "disabled"
		} else if a.Status == "disabled" && a.CredentialCiphertext != "" {
			updates["status"] = "active"
		} else if a.Status != "active" {
			return errors.New("reauth_required")
		}
	}
	if baseURL != nil && strings.TrimRight(*baseURL, "/") != a.BaseURL {
		a.BaseURL = strings.TrimRight(*baseURL, "/")
		updates["base_url"] = a.BaseURL
	}
	if proxyURL != nil && *proxyURL != a.ProxyURL {
		a.ProxyURL = *proxyURL
		updates["proxy_url"] = a.ProxyURL
	}
	if defaultRechargePriceCNY != nil {
		normalized, normErr := model.NormalizeOptionalRechargePriceCNY(*defaultRechargePriceCNY)
		if normErr != nil {
			return errors.New("invalid_recharge_price_cny")
		}
		if normalized != a.DefaultRechargePriceCNY {
			updates["default_recharge_price_cny"] = normalized
		}
	}
	if err = validateUpstreamEndpoint(a.Platform, a.BaseURL, a.ProxyURL); err != nil {
		return err
	}
	if len(updates) == 0 {
		return nil
	}
	err = model.UpdateUpstreamAccountCAS(a.ID, a.Version, updates)
	if err == nil {
		if updates["base_url"] != nil || updates["proxy_url"] != nil {
			pendingRotations.Delete(id)
		}
		InvalidateProfitControlCache()
	}
	return err
}
func DeleteManagedUpstream(id int) error {
	defer lockManagedAccount(id)()
	err := model.DeleteUpstreamAccount(id)
	if err == nil {
		pendingRotations.Delete(id)
		routeObservations.configVersion.Add(2)
		InvalidateProfitControlCache()
	}
	return err
}
func DeleteManagedBinding(id, channelID int) error {
	defer lockManagedAccount(id)()
	err := model.DeleteUpstreamBinding(id, channelID)
	if err == nil {
		routeObservations.configVersion.Add(2)
		InvalidateProfitControlCache()
	}
	return err
}
func cachedAccountSnapshot(a *model.UpstreamAccount) (UpstreamSnapshot, bool) {
	if a == nil || a.GroupsJSON == "" {
		return UpstreamSnapshot{}, false
	}
	var groups []UpstreamGroup
	if err := common.UnmarshalJsonStr(a.GroupsJSON, &groups); err != nil {
		return UpstreamSnapshot{}, false
	}
	var meta UpstreamSiteMeta
	if a.SiteMetaJSON != "" {
		_ = common.UnmarshalJsonStr(a.SiteMetaJSON, &meta)
	}
	return UpstreamSnapshot{UpstreamSiteMeta: meta, Groups: groups}, true
}

// PrepareManagedBindingSyncProbe refreshes a missing or stale Sub2API upstream ratio
// record before profit-floor evaluation runs without mutating the binding or channel_ratio.
func PrepareManagedBindingSyncProbe(ctx context.Context, id, channelID int, enabled *bool, factor *string) error {
	defer lockManagedAccount(id)()
	rows, err := model.ListUpstreamBindings(id)
	if err != nil {
		return err
	}
	var target *model.UpstreamChannelBinding
	for i := range rows {
		if rows[i].ChannelID == channelID {
			target = &rows[i]
			break
		}
	}
	if target == nil {
		return nil
	}
	willEnable := target.RatioSyncEnabled
	if enabled != nil {
		willEnable = *enabled
	}
	if target.Stale || !willEnable || target.RemoteStatus != "active" {
		return nil
	}
	a, err := model.GetUpstreamAccount(id)
	if err != nil || a.Status != "active" || a.Platform != model.UpstreamRatioSourceSub2API {
		return err
	}
	defer lockUpstreamRatioChannel(channelID)()
	ch, err := model.GetChannelById(channelID, true)
	if err != nil {
		return handleBindingError(*target, err)
	}
	rec, err := model.GetChannelUpstreamRatio(channelID)
	if err != nil {
		return err
	}
	now := time.Now()
	needsSub2Probe := rec == nil || !rec.BelongsTo(ch) ||
		(rec.Mode != model.UpstreamRatioModeManual &&
			(rec.Status != model.UpstreamRatioStatusOK || rec.CredentialFP != upstreamRatioFingerprint(ch) || now.Unix() > rec.FreshUntil))
	if !needsSub2Probe {
		return nil
	}
	probeCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	_, _, _, err = probeAndSaveUpstreamRatioOnlyLocked(probeCtx, channelID, false, UpstreamRatioKindSub2API)
	return err
}

func UpdateManagedBinding(ctx context.Context, id, channelID int, enabled *bool, factor *string) error {
	return UpdateManagedBindingWithProbeControl(ctx, id, channelID, enabled, factor, true)
}

// UpdateManagedBindingWithProbeControl commits binding sync settings and optionally runs an inline
// Sub2API probe. Callers that already ran PrepareManagedBindingSyncProbe and passed the profit gate
// pass allowSub2Probe=false so a failed pre-probe never triggers an un-gated second probe writeback.
func UpdateManagedBindingWithProbeControl(ctx context.Context, id, channelID int, enabled *bool, factor *string, allowSub2Probe bool) error {
	defer lockManagedAccount(id)()
	updates := map[string]any{}
	if enabled != nil {
		updates["ratio_sync_enabled"] = *enabled
		if !*enabled {
			updates["ratio_sync_error"] = ""
		}
	}
	if factor != nil {
		v, err := model.NormalizeChannelRatio(*factor)
		if err != nil {
			return errors.New("invalid_ratio_sync_factor")
		}
		updates["ratio_sync_factor"] = v
	}
	rows, err := model.ListUpstreamBindings(id)
	if err != nil {
		return err
	}
	var target *model.UpstreamChannelBinding
	for i := range rows {
		if rows[i].ChannelID == channelID {
			target = &rows[i]
			break
		}
	}
	if target == nil {
		return gorm.ErrRecordNotFound
	}
	// Level 1 -> Level 2 before the commit: a probe holding the channel lock finishes first,
	// and later probes read the committed sync settings.
	defer lockUpstreamRatioChannel(channelID)()
	if err := model.UpdateUpstreamBinding(target.ID, updates); err != nil {
		return err
	}
	InvalidateProfitControlCache()
	if enabled != nil {
		target.RatioSyncEnabled = *enabled
		if !*enabled {
			target.RatioSyncError = ""
		}
	}
	if factor != nil {
		target.RatioSyncFactor = updates["ratio_sync_factor"].(string)
	}
	if target.Stale || !target.RatioSyncEnabled || target.RemoteStatus != "active" {
		return nil
	}
	a, err := model.GetUpstreamAccount(id)
	if err != nil {
		return err
	}
	if a.Status != "active" {
		return nil
	}
	ch, err := model.GetChannelById(channelID, true)
	if err != nil {
		return handleBindingError(*target, err)
	}
	rec, err := model.GetChannelUpstreamRatio(channelID)
	if err != nil {
		return err
	}
	now := time.Now()
	needsSub2Probe := allowSub2Probe && a.Platform == model.UpstreamRatioSourceSub2API &&
		(rec == nil || !rec.BelongsTo(ch) ||
			(rec.Mode != model.UpstreamRatioModeManual &&
				(rec.Status != model.UpstreamRatioStatusOK || rec.CredentialFP != upstreamRatioFingerprint(ch) || now.Unix() > rec.FreshUntil)))
	if needsSub2Probe {
		// The probe records upstream failures in the ratio record and applies the bound ratio itself.
		probeCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
		defer cancel()
		_, err := probeAndSaveUpstreamRatioLocked(probeCtx, channelID, false, UpstreamRatioKindSub2API)
		return err
	}
	return applyImmediateBoundRatioLocked(target, ch, rec, now)
}

func ReverifyManagedBinding(ctx context.Context, id, channelID int) error {
	_, err := withManagedAdapter(ctx, id, func(ad *upstreamAdapter) (bool, error) {
		a, err := model.GetUpstreamAccount(id)
		if err != nil {
			return false, err
		}
		rows, err := model.ListUpstreamBindings(id)
		if err != nil {
			return false, err
		}
		var binding *model.UpstreamChannelBinding
		for i := range rows {
			if rows[i].ChannelID == channelID {
				binding = &rows[i]
				break
			}
		}
		if binding == nil {
			return false, gorm.ErrRecordNotFound
		}
		key, err := ad.GetKey(ctx, binding.RemoteKeyID)
		if err != nil {
			return false, err
		}
		var raw string
		if ad.platform == "newapi" {
			raw, err = ad.Reveal(ctx, binding.RemoteKeyID)
			if err != nil {
				return false, err
			}
		}
		updated, err := model.ReverifyUpstreamBinding(id, channelID, key.Status, func(current *model.Channel) error {
			sum := sha256.Sum256([]byte(current.Key))
			if ad.platform == "sub2api" && hex.EncodeToString(sum[:]) != key.KeySHA256 ||
				ad.platform == "newapi" && normalizeNewAPIKey(current.Key) != normalizeNewAPIKey(raw) {
				return errors.New("channel_key_mismatch")
			}
			return nil
		})
		if err != nil {
			return false, err
		}
		routeObservations.configVersion.Add(2)
		if key.Status != "active" {
			return false, nil
		}
		if ad.platform == "newapi" {
			snap, err := ad.Snapshot(ctx)
			if err != nil {
				return false, err
			}
			syncErr := syncUpstreamBinding(a, *updated, key, snap)
			InvalidateProfitControlCache()
			return false, syncErr
		}
		// Sub2API: Level 1 -> Level 2; the probe records upstream failures and applies the bound ratio.
		defer lockUpstreamRatioChannel(channelID)()
		probeCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
		defer cancel()
		_, err = probeAndSaveUpstreamRatioLocked(probeCtx, channelID, false, UpstreamRatioKindSub2API)
		InvalidateProfitControlCache()
		return false, err
	})
	return err
}

func normalizeNewAPIKey(k string) string { return strings.TrimPrefix(strings.TrimSpace(k), "sk-") }
func BindManagedChannel(ctx context.Context, id, keyID, channelID int) error {
	_, err := withManagedAdapter(ctx, id, func(ad *upstreamAdapter) (bool, error) {
		a, err := model.GetUpstreamAccount(id)
		if err != nil {
			return false, err
		}
		key, err := ad.GetKey(ctx, keyID)
		if err != nil {
			return false, err
		}
		var raw string
		if ad.platform == "newapi" {
			raw, err = ad.Reveal(ctx, keyID)
			if err != nil {
				return false, err
			}
		}
		ch, err := model.GetChannelById(channelID, true)
		if err != nil {
			return false, err
		}
		b := &model.UpstreamChannelBinding{AccountID: id, RemoteKeyID: keyID, ChannelID: channelID, ChannelCreatedTime: ch.CreatedTime, RemoteStatus: key.Status}
		err = model.BindUpstreamChannel(b, func(current *model.Channel) error {
			sum := sha256.Sum256([]byte(current.Key))
			if ad.platform == "sub2api" && hex.EncodeToString(sum[:]) != key.KeySHA256 || ad.platform == "newapi" && normalizeNewAPIKey(current.Key) != normalizeNewAPIKey(raw) {
				return errors.New("channel_key_mismatch")
			}
			b.ChannelFP = upstreamRatioFingerprint(current)
			return nil
		})
		if err != nil {
			return false, err
		}
		routeObservations.configVersion.Add(2)
		if a.Platform == "newapi" && key.Status == "active" {
			if snap, ok := cachedAccountSnapshot(a); ok {
				_, err := managedRatioRecord(a, ch, *b, key, snap, b.Verify)
				logManagedRatioRecordError(ch.Id, err)
			}
		}
		InvalidateProfitControlCache()
		return false, nil
	})
	return err
}

type UpstreamChannelCreateOptions struct {
	ModelMapping                       string   `json:"model_mapping,omitempty"`
	Priority                           *int64   `json:"priority,omitempty"`
	Weight                             *uint    `json:"weight,omitempty"`
	MaxConcurrency                     *int     `json:"max_concurrency,omitempty"`
	TestModel                          string   `json:"test_model,omitempty"`
	AutoBan                            *int     `json:"auto_ban,omitempty"`
	Tag                                string   `json:"tag,omitempty"`
	Remark                             string   `json:"remark,omitempty"`
	HeaderOverride                     string   `json:"header_override,omitempty"`
	ParamOverride                      string   `json:"param_override,omitempty"`
	StatusCodeMapping                  string   `json:"status_code_mapping,omitempty"`
	SystemPrompt                       string   `json:"system_prompt,omitempty"`
	SystemPromptOverride               bool     `json:"system_prompt_override,omitempty"`
	UpstreamModelUpdateCheckEnabled    bool     `json:"upstream_model_update_check_enabled,omitempty"`
	UpstreamModelUpdateAutoSyncEnabled bool     `json:"upstream_model_update_auto_sync_enabled,omitempty"`
	TaskExtendPluginKeys               []string `json:"task_extend_plugin_keys,omitempty"`
}

func validateAndApplyUpstreamChannelOptions(ch *model.Channel, platform, accountProxyURL string, opts *UpstreamChannelCreateOptions) error {
	setting := dto.ChannelSettings{}
	hasSetting := false
	if accountProxyURL != "" {
		setting.Proxy = accountProxyURL
		hasSetting = true
	}
	if opts != nil {
		if mm := strings.TrimSpace(opts.ModelMapping); mm != "" {
			var parsed map[string]string
			if err := common.UnmarshalJsonStr(mm, &parsed); err != nil {
				return errors.New("invalid_upstream_request")
			}
			ch.ModelMapping = &mm
		}
		if opts.Priority != nil {
			v := *opts.Priority
			ch.Priority = &v
		}
		if opts.Weight != nil {
			if *opts.Weight > 1_000_000 {
				return errors.New("invalid_upstream_request")
			}
			v := *opts.Weight
			ch.Weight = &v
		}
		if opts.MaxConcurrency != nil {
			if *opts.MaxConcurrency < 0 {
				return errors.New("invalid_upstream_request")
			}
			ch.MaxConcurrency = *opts.MaxConcurrency
		}
		if tm := strings.TrimSpace(opts.TestModel); tm != "" {
			ch.TestModel = &tm
		}
		if opts.AutoBan != nil {
			if *opts.AutoBan != 0 && *opts.AutoBan != 1 {
				return errors.New("invalid_upstream_request")
			}
			v := *opts.AutoBan
			ch.AutoBan = &v
		}
		if tag := strings.TrimSpace(opts.Tag); tag != "" {
			ch.Tag = &tag
		}
		if remark := strings.TrimSpace(opts.Remark); remark != "" {
			if len([]rune(remark)) > 255 {
				return errors.New("invalid_upstream_request")
			}
			ch.Remark = &remark
		}
		if ho := strings.TrimSpace(opts.HeaderOverride); ho != "" {
			var parsed map[string]any
			if err := common.UnmarshalJsonStr(ho, &parsed); err != nil {
				return errors.New("invalid_upstream_request")
			}
			ch.HeaderOverride = &ho
		}
		if po := strings.TrimSpace(opts.ParamOverride); po != "" {
			var parsed map[string]any
			if err := common.UnmarshalJsonStr(po, &parsed); err != nil {
				return errors.New("invalid_upstream_request")
			}
			ch.ParamOverride = &po
		}
		if scm := strings.TrimSpace(opts.StatusCodeMapping); scm != "" {
			if len(scm) > 1024 {
				return errors.New("invalid_upstream_request")
			}
			var parsed map[string]any
			if err := common.UnmarshalJsonStr(scm, &parsed); err != nil {
				return errors.New("invalid_upstream_request")
			}
			ch.StatusCodeMapping = &scm
		}
		if opts.SystemPrompt != "" {
			setting.SystemPrompt = opts.SystemPrompt
			hasSetting = true
		}
		if opts.SystemPromptOverride {
			setting.SystemPromptOverride = true
			hasSetting = true
		}
		if len(opts.TaskExtendPluginKeys) > 0 {
			if platform != "newapi" || len(opts.TaskExtendPluginKeys) > 32 {
				return errors.New("invalid_upstream_request")
			}
			bound := make(map[string]struct{}, len(opts.TaskExtendPluginKeys))
			cleaned := make([]string, 0, len(opts.TaskExtendPluginKeys))
			for _, key := range opts.TaskExtendPluginKeys {
				if key == "" || key != strings.TrimSpace(key) || len(key) > 30 {
					return errors.New("invalid_upstream_request")
				}
				if _, dup := bound[key]; dup {
					return errors.New("invalid_upstream_request")
				}
				plugin, ok := jsplugin.DefaultRegistry.Get(key)
				if !ok || !plugin.Meta.SupportsUpstream(jsplugin.UpstreamKindNewAPI) {
					return errors.New("invalid_upstream_request")
				}
				bound[key] = struct{}{}
				cleaned = append(cleaned, key)
			}
			setting.TaskExtendPluginKeys = cleaned
			hasSetting = true
		}
		if opts.UpstreamModelUpdateCheckEnabled {
			other := dto.ChannelOtherSettings{
				UpstreamModelUpdateCheckEnabled:    true,
				UpstreamModelUpdateAutoSyncEnabled: opts.UpstreamModelUpdateAutoSyncEnabled,
			}
			ch.SetOtherSettings(other)
		}
	}
	if hasSetting {
		ch.SetSetting(setting)
	}
	if ch.ChannelRatio == "" {
		ch.ChannelRatio = "1"
	}
	if err := ch.ValidateRoutingFields(); err != nil {
		return errors.New("invalid_upstream_request")
	}
	return nil
}

func CreateManagedChannel(ctx context.Context, id, keyID int, newKey *UpstreamKeyInput, name, models, baseURL string) (int, error) {
	return CreateManagedChannelWithOptions(ctx, id, keyID, newKey, name, models, baseURL, nil)
}

func CreateManagedChannelWithOptions(ctx context.Context, id, keyID int, newKey *UpstreamKeyInput, name, models, baseURL string, opts *UpstreamChannelCreateOptions) (int, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return 0, errors.New("invalid_upstream_request")
	}
	normalizedModels, err := normalizeAndValidateChannelModels(models)
	if err != nil {
		return 0, err
	}
	models = normalizedModels
	// Creating a key has remote side effects. Never replay the composite operation.
	defer lockManagedAccount(id)()
	a, err := model.GetUpstreamAccount(id)
	if err != nil {
		return 0, err
	}
	// Validate optional channel fields before creating any remote key.
	probeChannel := &model.Channel{ChannelRatio: "1"}
	if err := validateAndApplyUpstreamChannelOptions(probeChannel, a.Platform, a.ProxyURL, opts); err != nil {
		return 0, err
	}
	ad, err := adapterForAccount(ctx, a, false)
	if err != nil {
		return 0, err
	}
	if baseURL != "" {
		if !sameUpstreamOrigin(a.BaseURL, baseURL) {
			return 0, errors.New("invalid_base_url")
		}
		if err := validateUpstreamEndpoint(a.Platform, baseURL, a.ProxyURL); err != nil {
			return 0, err
		}
	}
	snapshot, err := ad.Snapshot(ctx)
	if err != nil {
		return 0, err
	}
	var key UpstreamRemoteKey
	if newKey != nil {
		key, err = ad.CreateKey(ctx, *newKey)
	} else {
		key, err = ad.GetKey(ctx, keyID)
	}
	if err != nil {
		return 0, err
	}
	if baseURL == "" {
		if a.Platform == "sub2api" {
			resolved, resolveErr := resolveSub2APIChannelBaseURL(a.BaseURL, snapshot.Groups, key.UpstreamGroupID)
			if resolveErr != nil {
				return 0, resolveErr
			}
			baseURL = resolved
		} else {
			baseURL = a.BaseURL
		}
	}
	raw, err := ad.Reveal(ctx, key.ID)
	if err != nil {
		return 0, err
	}
	raw, err = validateSingleManagedChannelKey(raw)
	if err != nil {
		return 0, err
	}
	kind := constant.ChannelTypeSub2API
	if a.Platform == "newapi" {
		kind = constant.ChannelTypeNewAPI
		raw = "sk-" + normalizeNewAPIKey(raw)
	}
	ch := &model.Channel{Type: kind, Name: name, Models: models, BaseURL: &baseURL, Key: raw, Status: common.ChannelStatusEnabled, CreatedTime: time.Now().Unix(), ChannelRatio: "1"}
	if err := validateAndApplyUpstreamChannelOptions(ch, a.Platform, a.ProxyURL, opts); err != nil {
		return 0, err
	}
	if key.Status != "active" {
		ch.Status = common.ChannelStatusAutoDisabled
		ch.SetOtherInfo(map[string]any{"status_reason": "Upstream key " + key.Status, "status_time": time.Now().Unix()})
	}
	b := &model.UpstreamChannelBinding{AccountID: id, RemoteKeyID: key.ID, RemoteStatus: key.Status}
	err = model.CreateBoundUpstreamChannel(b, ch, upstreamRatioFingerprint)
	if err != nil {
		return 0, err
	}
	routeObservations.configVersion.Add(2)
	if a.Platform == "newapi" && key.Status == "active" {
		_, recordErr := managedRatioRecord(a, ch, *b, key, snapshot, b.Verify)
		logManagedRatioRecordError(ch.Id, recordErr)
	}
	return ch.Id, nil
}

// logManagedRatioRecordError reports a failed initial ratio record after the binding is
// already committed; the next account sync rewrites the record, so the bind still succeeds.
func logManagedRatioRecordError(channelID int, err error) {
	if err != nil {
		common.SysLog(common.LogText("channel %d initial upstream ratio record failed: %v", channelID, err))
	}
}
func sameUpstreamOrigin(base, channel string) bool {
	a, e := url.Parse(base)
	if e != nil {
		return false
	}
	b, e := url.Parse(channel)
	return e == nil && strings.EqualFold(a.Host, b.Host) && a.Scheme == b.Scheme
}

func SyncDueUpstreams(ctx context.Context) error { return RunUpstreamAccountSyncCycle(ctx) }

func RunUpstreamAccountSyncCycle(ctx context.Context) error {
	if err := model.CheckUpstreamBindingIdentities(ctx, 0); err != nil {
		return err
	}
	rows, err := model.GetDueUpstreamAccounts(time.Now().Unix(), 20)
	if err != nil {
		return err
	}
	var failures []error
	for _, a := range rows {
		if err := ctx.Err(); err != nil {
			return err
		}
		if err := SyncUpstreamAccount(ctx, a.ID); err != nil {
			failures = append(failures, fmt.Errorf("account %d: %w", a.ID, err))
		}
	}
	return errors.Join(append(failures, refreshSub2APIBoundRatios(ctx))...)
}
func SyncUpstreamAccount(ctx context.Context, id int) error {
	ctx, cancel := context.WithTimeout(ctx, time.Minute)
	defer cancel()
	lock := managedAccountLock(id)
	select {
	case lock <- struct{}{}:
		defer func() { <-lock }()
	case <-ctx.Done():
		if errors.Is(ctx.Err(), context.DeadlineExceeded) {
			return remoteError("upstream_sync_deadline")
		}
		return ctx.Err()
	}
	a, err := model.GetUpstreamAccount(id)
	if err != nil {
		return err
	}
	if err := model.CheckUpstreamBindingIdentities(ctx, id); err != nil {
		return err
	}
	defer InvalidateProfitControlCache()
	if a.Status != "active" {
		return errors.New("account_inactive")
	}
	ad, err := adapterForAccount(ctx, a, false)
	if err == nil {
		err = syncManagedAccount(ctx, a, ad)
	}
	if err != nil && err.Error() == "token_expired" && a.Platform == "sub2api" {
		ad, err = adapterForAccount(ctx, a, true)
		if err == nil {
			err = syncManagedAccount(ctx, a, ad)
		}
	}
	if errors.Is(ctx.Err(), context.DeadlineExceeded) && err != nil {
		err = remoteError("upstream_sync_deadline")
	}
	if err == nil {
		InvalidateProfitControlCache()
		return nil
	}
	var remote *UpstreamRemoteError
	delay := 5 * time.Minute
	code := "upstream_sync_failed"
	if errors.As(err, &remote) {
		code = remote.Code
		if remote.RetryAfter > delay {
			delay = remote.RetryAfter
		}
	}
	// Decryption failure has already published a terminal status.
	if err.Error() != "credential_undecryptable" {
		saveErr := model.UpdateUpstreamAccountCAS(id, a.Version, map[string]any{"next_sync_at": time.Now().Add(delay).Unix(), "last_error": code})
		if saveErr != nil {
			return errors.Join(err, saveErr)
		}
	}
	return err
}
func syncManagedAccount(ctx context.Context, a *model.UpstreamAccount, ad *upstreamAdapter) error {
	snapshot, err := ad.Snapshot(ctx)
	if err != nil {
		return err
	}
	keys, err := ad.ListKeys(ctx)
	if err != nil {
		return err
	}
	bindings, err := model.ListUpstreamBindings(a.ID)
	if err != nil {
		return err
	}
	byID := make(map[int]UpstreamRemoteKey, len(keys))
	for _, k := range keys {
		byID[k.ID] = k
	}
	// Resolve every absence before the first write. Even the last confirmation
	// can be rate-limited or return an inconclusive proxy response.
	for _, b := range bindings {
		if b.Stale {
			continue
		}
		if _, ok := byID[b.RemoteKeyID]; ok {
			continue
		}
		k, e := ad.GetKey(ctx, b.RemoteKeyID)
		if e != nil {
			if e.Error() != "remote_key_not_found" {
				return e
			}
			k = UpstreamRemoteKey{ID: b.RemoteKeyID, Status: "missing"}
		}
		byID[k.ID] = k
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	for _, b := range bindings {
		if b.Stale {
			continue
		}
		if err := syncUpstreamBinding(a, b, byID[b.RemoteKeyID], snapshot); err != nil {
			return err
		}
	}
	groups, err := common.Marshal(snapshot.Groups)
	if err != nil {
		return err
	}
	subs, err := common.Marshal(snapshot.Subscriptions)
	if err != nil {
		return err
	}
	meta, err := common.Marshal(snapshot.UpstreamSiteMeta)
	if err != nil {
		return err
	}
	return model.UpdateUpstreamAccountCAS(a.ID, a.Version, map[string]any{"groups_json": string(groups), "subscriptions_json": string(subs), "site_meta_json": string(meta), "last_sync_at": time.Now().Unix(), "next_sync_at": time.Now().Add(30 * time.Minute).Unix(), "last_error": ""})
}

func syncUpstreamBinding(a *model.UpstreamAccount, b model.UpstreamChannelBinding, k UpstreamRemoteKey, s UpstreamSnapshot) error {
	if b.Stale || a.Status != "active" {
		return nil
	}
	verify := b.Verify
	ch, err := model.UpdateChannelLocked(b.ChannelID, func(ch *model.Channel) error {
		if err := verify(ch); err != nil {
			return err
		}
		info := map[string]any{}
		if ch.OtherInfo != "" {
			if err := common.UnmarshalJsonStr(ch.OtherInfo, &info); err != nil {
				return err
			}
			if info == nil {
				info = map[string]any{}
			}
		}
		reason, _ := info["status_reason"].(string)
		switch k.Status {
		case "active":
			if ch.Status != common.ChannelStatusAutoDisabled || !strings.HasPrefix(reason, "Upstream key ") {
				return nil
			}
			ch.Status = common.ChannelStatusEnabled
			delete(info, "status_reason")
		case "inactive", "expired", "exhausted", "missing":
			if ch.Status != common.ChannelStatusEnabled {
				return nil
			}
			ch.Status = common.ChannelStatusAutoDisabled
			info["status_reason"] = "Upstream key " + k.Status
		default:
			return errors.New("upstream_invalid_response")
		}
		info["status_time"] = time.Now().Unix()
		ch.SetOtherInfo(info)
		return nil
	})
	if err != nil {
		return handleBindingError(b, err)
	}
	updates := map[string]any{"remote_status": k.Status}
	if k.Status == "active" {
		rec, err := managedRatioRecord(a, ch, b, k, s, verify)
		if err != nil {
			if errors.Is(err, model.ErrUpstreamRatioConflict) {
				return err
			}
			return handleBindingError(b, err)
		}
		if b.RatioSyncEnabled {
			code, err := writeBoundRatio(b, ch, rec, time.Now())
			if err != nil {
				return handleBindingError(b, err)
			}
			updates["ratio_sync_error"] = code
		}
	}
	return model.UpdateUpstreamBinding(b.ID, updates)
}
func managedRatioRecord(a *model.UpstreamAccount, ch *model.Channel, b model.UpstreamChannelBinding, k UpstreamRemoteKey, s UpstreamSnapshot, verify func(*model.Channel) error) (*model.ChannelUpstreamRatio, error) {
	defer lockUpstreamRatioChannel(ch.Id)()
	rec, err := model.GetChannelUpstreamRatio(ch.Id)
	if err != nil {
		return nil, err
	}
	if a.Platform != "newapi" {
		return rec, nil
	}
	if rec == nil || !rec.BelongsTo(ch) {
		rec = newUpstreamRatioRecord(ch.Id)
	}
	if rec.Mode == model.UpstreamRatioModeManual {
		return rec, nil
	}
	group := k.UpstreamGroup
	if group == "" {
		group = s.UserGroup
	}
	rec.GroupName, rec.Mapping, rec.TokenName = group, "account", k.Name
	rec.CredentialFP, rec.ChannelCreatedTime, rec.Source = b.ChannelFP, ch.CreatedTime, model.UpstreamRatioSourceNewAPI
	rec.Status, rec.Ratio = model.UpstreamRatioStatusNeedsMapping, ""
	detail := NewAPIDetail{}
	for _, g := range s.Groups {
		row := NewAPIGroup{Name: g.Name}
		if r, ok := model.ParseBoundedRatio(g.Ratio); ok {
			f, _ := r.Float64()
			row.Ratio = &f
			if g.Name == group && group != "auto" {
				rec.Ratio = r.String()
				rec.Status = model.UpstreamRatioStatusOK
			}
		}
		detail.Groups = append(detail.Groups, row)
	}
	data, err := common.Marshal(detail)
	if err != nil {
		return nil, err
	}
	if len(data) > 65535 {
		return nil, errors.New("detail_too_large")
	}
	rec.Detail = string(data)
	now := time.Now()
	rec.ObservedAt, rec.ReceivedAt, rec.UpdatedAt = now.Unix(), now.Unix(), now.Unix()
	rec.FreshUntil = now.Add(time.Hour).Unix()
	rec.NextProbeAt = now.Add(30 * time.Minute).Unix()
	rec.LastError = ""
	rec.FailureCount = 0
	rec.HTTPStatus = 200
	err = model.SaveChannelUpstreamRatio(rec, rec.Version, verify)
	if err == nil {
		InvalidateProfitControlCache()
	}
	return rec, err
}
func upstreamTargetRatio(view ChannelUpstreamRatioView, factor string) (string, string) {
	if view.Stale || (view.Mode != model.UpstreamRatioModeManual && view.Status != model.UpstreamRatioStatusOK) {
		return "", "upstream_ratio_unavailable"
	}
	r, ok := model.ParseBoundedRatio(view.EffectiveRatio)
	if !ok || !r.IsPositive() {
		return "", "upstream_ratio_unavailable"
	}
	f, ok := model.ParseBoundedRatio(factor)
	if !ok {
		return "", "ratio_out_of_range"
	}
	v, err := model.NormalizeChannelRatio(r.Mul(f).Round(8).String())
	if err != nil {
		return "", "ratio_out_of_range"
	}
	return v, ""
}
