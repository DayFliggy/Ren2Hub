package service

import (
	"errors"
	"fmt"
	"net/http"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/logger"
	"github.com/QuantumNous/new-api/model"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	relayconstant "github.com/QuantumNous/new-api/relay/constant"
	"github.com/QuantumNous/new-api/relaykit/dto"
	"github.com/QuantumNous/new-api/relaykit/types"
	"github.com/gin-gonic/gin"
)

const (
	BillingSourceWallet = "wallet"
)

// PreConsumeBilling 创建钱包 BillingSession 并执行预扣费。
// 会话存储在 relayInfo.Billing 上，供后续 Settle / Refund 使用。
// 会话已存在时（任务重试换到另一个渠道）把预扣补到 preConsumedQuota，
// 和首次预扣一样必须由余额覆盖。
func PreConsumeBilling(c *gin.Context, preConsumedQuota int, relayInfo *relaycommon.RelayInfo) *types.NewAPIError {
	return preConsumeBilling(c, preConsumedQuota, relayInfo, true)
}

// Task submissions (including synchronously delivered tasks) keep native accounting.
func PreConsumeTaskBilling(c *gin.Context, preConsumedQuota int, relayInfo *relaycommon.RelayInfo) *types.NewAPIError {
	return preConsumeBilling(c, preConsumedQuota, relayInfo, false)
}
func preConsumeBilling(c *gin.Context, preConsumedQuota int, relayInfo *relaycommon.RelayInfo, synchronous bool) *types.NewAPIError {
	if relayInfo != nil && relayInfo.QuotaClamp != nil {
		return types.NewErrorWithStatusCode(
			relayInfo.QuotaClamp,
			types.ErrorCodeModelPriceError,
			http.StatusBadRequest,
			types.ErrOptionWithSkipRetry(),
		)
	}
	if preConsumedQuota < 0 {
		return types.NewErrorWithStatusCode(
			fmt.Errorf("pre-consume quota cannot be negative: %d", preConsumedQuota),
			types.ErrorCodeModelPriceError,
			http.StatusBadRequest,
			types.ErrOptionWithSkipRetry(),
		)
	}
	if relayInfo != nil && relayInfo.Billing != nil {
		if err := relayInfo.Billing.ReserveBeforeSubmit(preConsumedQuota); err != nil {
			var apiErr *types.NewAPIError
			if errors.As(err, &apiErr) {
				return apiErr
			}
			return types.NewErrorWithStatusCode(err, types.ErrorCodeInsufficientUserQuota, http.StatusForbidden, types.ErrOptionWithSkipRetry())
		}
		return nil
	}
	session, apiErr := newBillingSession(c, relayInfo, preConsumedQuota, synchronous)
	if apiErr != nil {
		return apiErr
	}
	relayInfo.Billing = session
	return nil
}

// ---------------------------------------------------------------------------
// SettleBilling — 后结算辅助函数
// ---------------------------------------------------------------------------

func settlementToken(info *relaycommon.RelayInfo) *model.SettlementToken {
	// Legacy wallet-only calls can have neither a session nor a token.
	if info.Billing == nil && info.TokenId == 0 && info.TokenKey == "" {
		return nil
	}
	return &model.SettlementToken{ID: info.TokenId, Key: info.TokenKey}
}

// isEmptyGenerationFailure 只识别生成失败且没有实际产出的请求。
// 禁止仅凭输出 Token 为 0 免扣费。Embedding、重排、审核等接口本来就可能只计输入，
// Gemini 的生成和向量接口还共用同一个 RelayMode，必须按原始请求类型区分。
func isEmptyGenerationFailure(info *relaycommon.RelayInfo, usage *dto.Usage) bool {
	if info.Generation.HasOutput || info.Generation.DownstreamStopped || info.PerformanceBusinessRejection {
		return false
	}
	switch info.RelayFormat {
	case types.RelayFormatOpenAI:
		if info.RelayMode != relayconstant.RelayModeChatCompletions && info.RelayMode != relayconstant.RelayModeCompletions {
			return false
		}
	case types.RelayFormatClaude, types.RelayFormatOpenAIResponses:
		// Messages and Responses are generation protocols.
	case types.RelayFormatGemini:
		if _, ok := info.Request.(*dto.GeminiChatRequest); !ok || info.RelayMode != relayconstant.RelayModeGemini {
			return false
		}
	default:
		return false
	}
	failed := info.Generation.JSONUnfinished
	if info.StreamStatus != nil {
		failed = info.StreamStatus.FailedOrInterrupted()
	}
	return failed && !hasBillableOutput(info, usage)
}

// settleUsageQuota 在定价后、扣款和更新用量前统一判断「无输出失败不扣费」。
// 协议层只记录响应事实，不能为免扣费改写响应或触发重试。命中后仍须以 0 结算，
// 提前返回会留下预扣额度。消费日志必须使用本函数返回的实际扣费金额。
//
// 结算回滚时只扣了预扣额。提交结果未知时保留预扣额和预期扣费金额，供管理员核对。
func settleUsageQuota(ctx *gin.Context, info *relaycommon.RelayInfo, usage *dto.Usage, quota int, billable bool) (int, map[string]any) {
	info.EmptyFailure = isEmptyGenerationFailure(info, usage)
	if info.EmptyFailure && info.HasChannelMeta() && info.ChannelSetting.NoChargeEmptyFailure {
		quota, billable = 0, false
	}
	var admin map[string]any
	at := time.Now()
	id := syncUsageID(info, "usage")
	event := model.NewTopUpBonusUsage(id, info.UserId, quota, at)
	if err := settleBilling(ctx, info, quota, event); err != nil {
		logger.LogError(ctx, common.LogText("error settling billing: %s", err.Error()))
		reserved := info.FinalPreConsumedQuota
		if info.Billing != nil {
			reserved = info.Billing.GetPreConsumedQuota()
		}
		unknown := errors.Is(err, model.ErrSettlementCommitUnknown)
		admin = map[string]any{
			"settlement_failure": map[string]any{
				"expected_quota": quota, "pre_consumed_quota": reserved, "commit_unknown": unknown,
			},
		}
		if !unknown {
			quota = reserved
			event = model.NewTopUpBonusUsage(id, info.UserId, reserved, at)
		} else {
			// An event committed with the debit wins over this marker. Never
			// count an uncertain amount or retry the wallet delta.
			if quota == 0 {
				event = model.NewTopUpBonusUsage(id, info.UserId, reserved, at)
			}
			event.MarkUnknown()
		}
		if !errors.Is(err, model.ErrUsageConflict) {
			event.Record()
		}
	}
	if billable || quota > 0 {
		model.UpdateUserUsedQuotaAndRequestCount(info.UserId, quota)
		model.UpdateChannelUsedQuota(info.ChannelId, quota)
	}
	return quota, admin
}

// SettleBilling 执行调用方确定的最终扣款。不要在这里重新判断免扣费，
// 否则扣款会和 settleUsageQuota 记录的用量、消费日志不一致。
// 如果 RelayInfo 上有 BillingSession 则通过 session 结算，
// 否则回退到旧的 PostConsumeQuota 路径（兼容按次计费等场景）。
func SettleBilling(ctx *gin.Context, relayInfo *relaycommon.RelayInfo, actualQuota int) error {
	return settleBilling(ctx, relayInfo, actualQuota, nil)
}

func settleBilling(ctx *gin.Context, relayInfo *relaycommon.RelayInfo, actualQuota int, event *model.TopUpBonusUsageEvent) error {
	if relayInfo.RealtimeCommitUnknown {
		return model.ErrSettlementCommitUnknown
	}
	if actualQuota < 0 {
		return errors.New("actual quota cannot be negative")
	}
	if relayInfo.Billing != nil {
		preConsumed := relayInfo.Billing.GetPreConsumedQuota()
		delta := actualQuota - preConsumed

		if delta > 0 {
			logger.LogInfo(ctx, common.LogText("charging the difference after pre-consume: %s (actual %s, pre-consumed %s)",
				logger.FormatQuota(delta),
				logger.FormatQuota(actualQuota),
				logger.FormatQuota(preConsumed),
			))
		} else if delta < 0 {
			logger.LogInfo(ctx, common.LogText("refunding the difference after pre-consume: %s (actual %s, pre-consumed %s)",
				logger.FormatQuota(-delta),
				logger.FormatQuota(actualQuota),
				logger.FormatQuota(preConsumed),
			))
		} else {
			logger.LogInfo(ctx, common.LogText("pre-consumed quota matches the actual quota, no adjustment: %s (per-request billing)",
				logger.FormatQuota(actualQuota),
			))
		}

		if session, ok := relayInfo.Billing.(*BillingSession); ok {
			if err := session.settle(actualQuota, event); err != nil {
				return err
			}
		} else if err := relayInfo.Billing.Settle(actualQuota); err != nil {
			return err
		} else {
			event.Record()
		}

		// 发送钱包额度通知
		if actualQuota != 0 {
			checkAndSendQuotaNotify(relayInfo)
		}
		return nil
	}

	// 回退：无 BillingSession 时使用旧路径
	quotaDelta := actualQuota - relayInfo.FinalPreConsumedQuota
	if quotaDelta == 0 && event == nil {
		return nil
	}
	return postConsumeQuota(relayInfo, quotaDelta, relayInfo.FinalPreConsumedQuota, true, event)
}
