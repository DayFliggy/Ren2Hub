package service

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"sync"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/i18n"
	"github.com/QuantumNous/new-api/logger"
	"github.com/QuantumNous/new-api/model"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	"github.com/QuantumNous/new-api/relaykit/types"

	"github.com/bytedance/gopkg/util/gopool"
	"github.com/gin-gonic/gin"
)

// A handler that outlives the drain deadline can still submit a refund.
// Each non-empty period has its own completion signal, so a late submission
// can never race a WaitGroup being reused by a previous waiter.
var billingRefunds struct {
	mu     sync.Mutex
	active int
	idle   chan struct{}
}

// WaitBillingRefunds joins accepted refunds after their producers stop.
func WaitBillingRefunds(ctx context.Context) error {
	for {
		billingRefunds.mu.Lock()
		idle := billingRefunds.idle
		billingRefunds.mu.Unlock()
		if idle == nil {
			return nil
		}
		if err := common.WaitForShutdown(ctx, idle); err != nil {
			return err
		}
	}
}

// ---------------------------------------------------------------------------
// BillingSession — 统一计费会话
// ---------------------------------------------------------------------------

// BillingSession 封装单次请求的预扣费/结算/退款生命周期。
// 实现 relaycommon.BillingSettler 接口。
type BillingSession struct {
	relayInfo        *relaycommon.RelayInfo
	funding          FundingSource
	preConsumedQuota int // 实际预扣额度
	tokenConsumed    int // 令牌额度实际扣减量
	usageID          string
	settlementDelta  int
	usageRetry       *model.TopUpBonusUsageEvent
	commitErr        error
	settled          bool // Settle 全部完成（资金 + 令牌）
	refunded         bool // Refund 已调用
	mu               sync.Mutex
}

// Settle 根据实际消耗额度进行结算。
// 事务回滚后可重试相同的差额。已交付的请求不能再按失败请求退款。
func (s *BillingSession) Settle(actualQuota int) error { return s.settle(actualQuota, nil) }

func (s *BillingSession) settle(actualQuota int, usage *model.TopUpBonusUsageEvent) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.settled || s.refunded {
		return nil
	}
	if s.relayInfo.RealtimeCommitUnknown {
		return model.ErrSettlementCommitUnknown
	}
	if s.commitErr != nil {
		return s.commitErr
	}
	if actualQuota < 0 {
		return errors.New("actual quota cannot be negative")
	}
	delta := actualQuota - s.GetPreConsumedQuota()
	if s.settlementDelta != 0 && delta != s.settlementDelta {
		return errors.New("cannot change quota during settlement retry")
	}
	if usage == nil && s.usageID != "" {
		usage = model.NewTopUpBonusUsage(s.usageID, s.relayInfo.UserId, actualQuota, time.Now())
	}
	if delta == 0 && usage == nil {
		s.settled = true
		return nil
	}
	s.settlementDelta = delta
	if s.usageRetry != nil {
		usage = s.usageRetry
	}
	if err := s.funding.Settle(delta, settlementToken(s.relayInfo), usage); err != nil {
		if errors.Is(err, model.ErrSettlementCommitUnknown) {
			s.commitErr = err
			if s.usageRetry != nil {
				s.usageRetry.MarkUnknown()
				s.usageRetry.Record()
			}
		} else if usage != nil && s.usageRetry == nil {
			// The caller records only the retained reservation on rollback.
			// An explicit retry can therefore contribute only the difference.
			adjustment := *usage
			adjustment.SettlementID += ":retry"
			adjustment.Quota = int64(delta)
			s.usageRetry = &adjustment
		}
		return err
	}
	s.settled = true
	return nil
}

// Refund 退还所有预扣费，幂等安全，异步执行。
func (s *BillingSession) Refund(c *gin.Context) {
	s.mu.Lock()
	if s.settled || s.refunded || !s.needsRefundLocked() {
		s.mu.Unlock()
		return
	}
	s.refunded = true
	s.mu.Unlock()

	logger.LogInfo(c, common.LogText("user %d request failed, refunding the pre-consumed quota (token_quota=%s, funding=%s)",
		s.relayInfo.UserId,
		logger.FormatQuota(s.tokenConsumed),
		s.funding.Source(),
	))

	// 复制需要的值到闭包中
	tokenId := s.relayInfo.TokenId
	tokenKey := s.relayInfo.TokenKey
	tokenConsumed := s.tokenConsumed
	funding := s.funding

	billingRefunds.mu.Lock()
	if billingRefunds.active == 0 {
		billingRefunds.idle = make(chan struct{})
	}
	billingRefunds.active++
	billingRefunds.mu.Unlock()
	gopool.Go(func() {
		defer func() {
			billingRefunds.mu.Lock()
			billingRefunds.active--
			if billingRefunds.active == 0 {
				close(billingRefunds.idle)
				billingRefunds.idle = nil
			}
			billingRefunds.mu.Unlock()
		}()
		if s.usageID != "" {
			e := model.NewTopUpBonusUsage(s.usageID, s.relayInfo.UserId, s.relayInfo.RealtimeChargedQuota, time.Now())
			if err := funding.Settle(-tokenConsumed, &model.SettlementToken{ID: tokenId, Key: tokenKey}, e); err != nil {
				e.MarkUnknown()
				e.Record()
				common.SysError("sync refund failed: " + err.Error())
			}
			return
		}
		// 1) 退还资金来源
		if err := funding.Refund(); err != nil {
			common.SysLog(common.LogText("error refunding billing source: %s", err.Error()))
		}
		// 2) 退还令牌额度
		if tokenConsumed > 0 {
			if err := model.IncreaseTokenQuota(tokenId, tokenKey, tokenConsumed); err != nil {
				common.SysLog(common.LogText("error refunding token quota: %s", err.Error()))
			}
		}
	})
}

// NeedsRefund 返回是否存在需要退还的预扣状态。
func (s *BillingSession) NeedsRefund() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.needsRefundLocked()
}

func (s *BillingSession) needsRefundLocked() bool {
	if s.settled || s.refunded || s.commitErr != nil || s.settlementDelta != 0 || s.relayInfo.RealtimeCommitUnknown {
		return false
	}
	if s.tokenConsumed > 0 {
		return true
	}
	return false
}

// GetPreConsumedQuota 返回实际预扣的额度。
func (s *BillingSession) GetPreConsumedQuota() int {
	return s.preConsumedQuota + s.relayInfo.RealtimeChargedQuota
}

// Reserve 把预扣补到 targetQuota。Ren2Hub 的钱包预扣始终要求余额覆盖差额
// （发送前强制预扣），不记欠费，因此与 ReserveBeforeSubmit 语义相同。
func (s *BillingSession) Reserve(targetQuota int) error {
	return s.reserve(targetQuota)
}

// ReserveBeforeSubmit 在发起上游请求前补扣，钱包余额必须覆盖差额。
func (s *BillingSession) ReserveBeforeSubmit(targetQuota int) error {
	return s.reserve(targetQuota)
}

func (s *BillingSession) reserve(targetQuota int) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	if s.commitErr != nil {
		return s.commitErr
	}
	if s.relayInfo.RealtimeCommitUnknown {
		return model.ErrSettlementCommitUnknown
	}
	if s.settled || s.refunded || s.settlementDelta != 0 || targetQuota <= s.preConsumedQuota {
		return nil
	}

	delta := targetQuota - s.preConsumedQuota
	if delta <= 0 {
		return nil
	}

	if s.usageID != "" {
		if err := s.reserveSync(delta, targetQuota); err != nil {
			return err
		}
		return nil
	}
	if err := s.reserveFunding(delta); err != nil {
		return err
	}
	if err := s.reserveToken(delta); err != nil {
		s.rollbackFundingReserve(delta)
		return err
	}

	s.preConsumedQuota += delta
	s.tokenConsumed += delta
	s.syncRelayInfo()
	return nil
}

// ---------------------------------------------------------------------------
// PreConsume — 统一预扣费入口
// ---------------------------------------------------------------------------

// preConsume 执行预扣费：令牌预扣 -> 资金来源预扣。
// 任一步骤失败时原子回滚已完成的步骤。
func (s *BillingSession) preConsume(c *gin.Context, quota int) *types.NewAPIError {
	effectiveQuota := quota

	if effectiveQuota > 0 {
		logger.LogInfo(c, common.LogText("user %d needs pre-consume %s (funding=%s)", s.relayInfo.UserId, logger.FormatQuota(effectiveQuota), s.funding.Source()))
	}

	if s.usageID != "" && effectiveQuota > 0 {
		return s.reserveSync(effectiveQuota, effectiveQuota)
	}
	// ---- 1) 预扣令牌额度 ----
	if effectiveQuota > 0 {
		if err := PreConsumeTokenQuota(s.relayInfo, effectiveQuota); err != nil {
			return types.NewErrorWithStatusCode(err, types.ErrorCodePreConsumeTokenQuotaFailed, http.StatusForbidden, types.ErrOptionWithSkipRetry(), types.ErrOptionWithNoRecordErrorLog())
		}
		s.tokenConsumed = effectiveQuota
	}

	// ---- 2) 预扣资金来源 ----
	if err := s.funding.PreConsume(effectiveQuota); err != nil {
		// 预扣费失败，回滚令牌额度
		if s.tokenConsumed > 0 {
			if rollbackErr := model.IncreaseTokenQuota(s.relayInfo.TokenId, s.relayInfo.TokenKey, s.tokenConsumed); rollbackErr != nil {
				common.SysLog(common.LogText("error rolling back token quota (userId=%d, tokenId=%d, amount=%d, fundingErr=%s): %s",
					s.relayInfo.UserId, s.relayInfo.TokenId, s.tokenConsumed, err.Error(), rollbackErr.Error()))
			}
			s.tokenConsumed = 0
		}
		if errors.Is(err, ErrInsufficientWalletQuota) {
			userQuota, quotaErr := model.GetUserQuota(s.relayInfo.UserId, false)
			if quotaErr != nil {
				userQuota = 0
			}
			return types.NewErrorWithStatusCode(
				errors.New(i18n.T(c, i18n.MsgQuotaUserInsufficient, map[string]any{"Remaining": logger.FormatQuota(userQuota)})),
				types.ErrorCodeInsufficientUserQuota, http.StatusForbidden,
				types.ErrOptionWithSkipRetry(), types.ErrOptionWithNoRecordErrorLog())
		}
		return types.NewError(err, types.ErrorCodeUpdateDataError, types.ErrOptionWithSkipRetry())
	}

	s.preConsumedQuota = effectiveQuota

	// ---- 同步 RelayInfo 兼容字段 ----
	s.syncRelayInfo()

	return nil
}

func (s *BillingSession) reserveFunding(delta int) error {
	if err := s.funding.PreConsume(delta); err != nil {
		if errors.Is(err, ErrInsufficientWalletQuota) {
			return types.NewErrorWithStatusCode(err, types.ErrorCodeInsufficientUserQuota, http.StatusForbidden, types.ErrOptionWithSkipRetry(), types.ErrOptionWithNoRecordErrorLog())
		}
		return types.NewError(err, types.ErrorCodeUpdateDataError, types.ErrOptionWithSkipRetry())
	}
	return nil
}

func (s *BillingSession) rollbackFundingReserve(delta int) {
	switch funding := s.funding.(type) {
	case *WalletFunding:
		if err := model.IncreaseUserQuota(funding.userId, delta, false); err != nil {
			common.SysLog(common.LogText("error rolling back wallet funding reserve: %s", err.Error()))
		} else {
			funding.consumed -= delta
		}
	}
}

func (s *BillingSession) reserveToken(delta int) error {
	if delta <= 0 {
		return nil
	}
	if err := PreConsumeTokenQuota(s.relayInfo, delta); err != nil {
		return types.NewErrorWithStatusCode(err, types.ErrorCodePreConsumeTokenQuotaFailed, http.StatusForbidden, types.ErrOptionWithSkipRetry(), types.ErrOptionWithNoRecordErrorLog())
	}
	return nil
}

// syncRelayInfo 将 BillingSession 的状态同步到 RelayInfo 的兼容字段上。
func (s *BillingSession) syncRelayInfo() {
	info := s.relayInfo
	info.FinalPreConsumedQuota = s.preConsumedQuota
	info.BillingSource = s.funding.Source()

}

// ---------------------------------------------------------------------------
// NewBillingSession 工厂 — 创建钱包计费会话
// ---------------------------------------------------------------------------

// NewBillingSession 创建钱包 BillingSession。
func NewBillingSession(c *gin.Context, relayInfo *relaycommon.RelayInfo, preConsumedQuota int) (*BillingSession, *types.NewAPIError) {
	return newBillingSession(c, relayInfo, preConsumedQuota, true)
}
func newBillingSession(c *gin.Context, relayInfo *relaycommon.RelayInfo, preConsumedQuota int, synchronous bool) (*BillingSession, *types.NewAPIError) {
	if relayInfo == nil {
		return nil, types.NewError(fmt.Errorf("relayInfo is nil"), types.ErrorCodeInvalidRequest, types.ErrOptionWithSkipRetry())
	}

	userQuota, err := model.GetUserQuota(relayInfo.UserId, false)
	if err != nil {
		return nil, types.NewError(err, types.ErrorCodeQueryDataError, types.ErrOptionWithSkipRetry())
	}
	if userQuota <= 0 {
		return nil, types.NewErrorWithStatusCode(
			errors.New(i18n.T(c, i18n.MsgQuotaUserInsufficient, map[string]any{"Remaining": logger.FormatQuota(userQuota)})),
			types.ErrorCodeInsufficientUserQuota, http.StatusForbidden,
			types.ErrOptionWithSkipRetry(), types.ErrOptionWithNoRecordErrorLog())
	}
	if userQuota-preConsumedQuota < 0 {
		return nil, types.NewErrorWithStatusCode(
			errors.New(i18n.T(c, i18n.MsgQuotaPreConsumeInsufficient, map[string]any{"Remaining": logger.FormatQuota(userQuota), "Required": logger.FormatQuota(preConsumedQuota)})),
			types.ErrorCodeInsufficientUserQuota, http.StatusForbidden,
			types.ErrOptionWithSkipRetry(), types.ErrOptionWithNoRecordErrorLog())
	}
	relayInfo.UserQuota = userQuota

	session := &BillingSession{
		relayInfo: relayInfo,
		funding:   &WalletFunding{userId: relayInfo.UserId},
	}
	if synchronous {
		session.usageID = syncUsageID(relayInfo, "usage")
	}
	if apiErr := session.preConsume(c, preConsumedQuota); apiErr != nil {
		return nil, apiErr
	}
	return session, nil
}

func (s *BillingSession) reserveSync(delta, target int) *types.NewAPIError {
	info := s.relayInfo
	err := model.ReserveSyncQuota(s.usageID, info.UserId, &model.SettlementToken{ID: info.TokenId, Key: info.TokenKey}, delta, target, 0)
	if err != nil {
		switch {
		case errors.Is(err, model.ErrReserveWallet):
			return types.NewErrorWithStatusCode(ErrInsufficientWalletQuota, types.ErrorCodeInsufficientUserQuota, http.StatusForbidden, types.ErrOptionWithSkipRetry(), types.ErrOptionWithNoRecordErrorLog())
		case errors.Is(err, model.ErrReserveToken):
			return types.NewErrorWithStatusCode(err, types.ErrorCodePreConsumeTokenQuotaFailed, http.StatusForbidden, types.ErrOptionWithSkipRetry(), types.ErrOptionWithNoRecordErrorLog())
		case errors.Is(err, model.ErrSettlementCommitUnknown):
			s.commitErr = err
			e := model.NewTopUpBonusUsage(s.usageID, info.UserId, target, time.Now())
			e.MarkUnknown()
			e.Record()
		}
		return types.NewError(err, types.ErrorCodeUpdateDataError, types.ErrOptionWithSkipRetry())
	}
	s.preConsumedQuota = target
	s.tokenConsumed = target
	s.syncRelayInfo()
	return nil
}
