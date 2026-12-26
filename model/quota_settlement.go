package model

import (
	"context"
	"database/sql/driver"
	"errors"
	"fmt"
	"time"

	"github.com/QuantumNous/new-api/common"
	"gorm.io/gorm"
)

// A failed COMMIT may have reached the server. Replaying the delta could
// charge twice even though both writes were part of the same transaction.
var ErrSettlementCommitUnknown = errors.New("quota settlement commit outcome unknown")

// SettlementToken identifies the token charged alongside the funding source.
type SettlementToken struct {
	ID  int
	Key string
}

// A failed callback never attempted COMMIT. Once it has succeeded, the
// transaction error alone cannot tell us whether COMMIT took effect.
func settlementTransactionDB(db *gorm.DB, apply func(*gorm.DB) error) error {
	// 取消只中断 BEGIN 和 UPDATE，防止 database/sql 在提交前自行回滚。
	ctx := db.Statement.Context
	sqlCtx, cancel := context.WithCancel(context.WithoutCancel(ctx))
	defer cancel()
	stop := context.AfterFunc(ctx, cancel)
	defer stop()
	readyToCommit := false
	err := db.WithContext(sqlCtx).Transaction(func(tx *gorm.DB) error {
		if err := fenceServerWrite(tx); err != nil {
			return err
		}
		if err := apply(tx); err != nil {
			return err
		}
		stop()
		if err := ctx.Err(); err != nil {
			return err
		}
		readyToCommit = true
		return nil
	})
	if err != nil && readyToCommit && !errors.Is(err, driver.ErrBadConn) {
		return fmt.Errorf("%w: %w", ErrSettlementCommitUnknown, err)
	}
	return err
}

// SettleWalletQuota charges the full difference, including wallet arrears.
func SettleWalletQuota(userID, delta int, token *SettlementToken) error {
	return SettleWalletQuotaWithUsage(userID, delta, token, nil)
}

func SettleWalletQuotaWithUsage(userID, delta int, token *SettlementToken, usage *TopUpBonusUsageEvent) error {
	return settleWallet(userID, delta, token, usage, nil)
}
func settleWallet(userID, delta int, token *SettlementToken, usage *TopUpBonusUsageEvent, op *syncReservation) (err error) {
	if usage != nil && (usage.UserID != userID || usage.SettlementID == "") {
		return ErrUsageConflict
	}
	if delta == 0 && usage == nil {
		return nil
	}
	if delta < -common.MaxWalletQuota {
		return ErrWalletQuotaLimitExceeded
	}
	if userID <= 0 || (token != nil && (token.ID <= 0 || delta < -common.MaxQuota || delta > common.MaxQuota)) {
		return errors.New("invalid wallet settlement")
	}
	if delta < 0 {
		defer func() {
			if err == nil {
				rearmWalletQuotaReminderIfRecovered(userID)
			}
		}()
	}
	// 和水合、批量落库共用单节点锁。按钱包、令牌顺序持锁到提交和缓存发布结束。
	defer lockQuotaReservation(BatchUpdateTypeUserQuota, userID)()
	if token != nil {
		defer lockQuotaReservation(BatchUpdateTypeTokenQuota, token.ID)()
	}
	if err := flushPendingQuota(BatchUpdateTypeUserQuota, userID); err != nil {
		return err
	}
	if token != nil {
		if err := flushPendingQuota(BatchUpdateTypeTokenQuota, token.ID); err != nil {
			return err
		}
	}
	for attempt := range 2 {
		tokenWriteFailed := false
		err := settlementTransactionDB(DB, func(tx *gorm.DB) error {
			receipt, duplicate, err := prepareReceipt(tx, usage, token, op, delta)
			if err != nil || duplicate {
				return err
			}
			switch {
			case delta == 0:
				return finishReceipt(tx, receipt, usage, false)
			case op != nil:
				r := tx.Model(&User{}).Where("id=? AND quota>=?", userID, delta).Update("quota", gorm.Expr("quota - ?", delta))
				if r.Error != nil {
					return r.Error
				}
				if r.RowsAffected != 1 {
					return ErrReserveWallet
				}
			case delta > 0:
				err = applyUserQuotaDelta(tx, userID, -int(delta))
			default:
				err = increaseUserQuota(tx, userID, -int(delta))
			}
			if err != nil {
				return err
			}
			if token != nil {
				// Soft deletion during an in-flight request must not cancel
				// its charge. This update leaves the deletion marker intact.
				target := tx.Unscoped()
				if op != nil {
					target = tx.Where("user_id=? AND (unlimited_quota=? OR remain_quota>=?)", userID, true, delta)
				}
				if err := applyTokenQuotaDelta(target, token.ID, -int(delta)); err != nil {
					if op != nil && errors.Is(err, gorm.ErrRecordNotFound) {
						return ErrReserveToken
					}
					tokenWriteFailed = true
					return err
				}
			}

			return finishReceipt(tx, receipt, usage, op != nil)
		})
		if err == nil {
			break
		}
		// The relay normally calls Settle just once. Retry a failed token
		// write once, only when COMMIT was never attempted.
		if tokenWriteFailed && attempt == 0 && !errors.Is(err, gorm.ErrRecordNotFound) {
			time.Sleep(50 * time.Millisecond)
			continue
		}
		if errors.Is(err, ErrSettlementCommitUnknown) && common.RedisEnabled {
			quotaCacheNeedsReload[BatchUpdateTypeUserQuota].Store(userID, true)
			if token != nil {
				quotaCacheNeedsReload[BatchUpdateTypeTokenQuota].Store(token.ID, true)
			}
		}
		return err
	}
	updateQuotaCacheLocked(BatchUpdateTypeUserQuota, userID, "", 0, true)
	if token != nil {
		updateQuotaCacheLocked(BatchUpdateTypeTokenQuota, token.ID, token.Key, 0, true)
	}
	return nil
}
