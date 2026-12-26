package model

import (
	"errors"
	"fmt"
	"sort"
	"time"

	"github.com/QuantumNous/new-api/common"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// SyncUsageReceipt belongs to the wallet transaction. It describes only the
// latest stage of one synchronous charge, never a balance or a replay job.
type SyncUsageReceipt struct {
	SettlementID  string `gorm:"primaryKey;size:128"`
	UserID        int
	TokenID       int
	Owner         string `gorm:"size:64"`
	State         string `gorm:"size:16;index:,composite:receipt_state_hour,priority:1"`
	HourUTC       int64  `gorm:"index:,composite:receipt_state_hour,priority:2"`
	Reserved      int64
	Realtime      int64
	Sequence      int64
	Quota         int64
	Version       int64
	OriginalQuota int64
	OriginalState string `gorm:"size:16"`
	Evidence      string `gorm:"type:text"`
	ResolvedAt    int64
	ResolvedBy    int
}

const (
	receiptActive    = "active"
	receiptDelivered = "delivered"
	receiptResolved  = "resolved"
)

var (
	ErrUsageConflict = errors.New("settlement_state_conflict")
	ErrReserveWallet = errors.New("wallet quota insufficient")
	ErrReserveToken  = errors.New("token quota insufficient")
)

type syncReservation struct{ target, sequence int64 }

// ReserveSyncQuota covers both reserve-to-target and a numbered realtime
// debit. Sequences start at one. Only the final net amount is aggregated.
func ReserveSyncQuota(id string, userID int, token *SettlementToken, delta, target int, sequence int64) error {
	if delta <= 0 || target < 0 || sequence < 0 || id == "" || token == nil {
		return ErrUsageConflict
	}
	e := NewTopUpBonusUsage(id, userID, delta, time.Now())
	if e == nil {
		return ErrUsageConflict
	}
	return settleWallet(userID, delta, token, e, &syncReservation{int64(target), sequence})
}

// A previous transaction may have published its final event while the
// receipt table was unavailable. Check both stores independently: a failed
// query on one must not hide proof of the debit on the other (including PG).
func priorUsage(tx *gorm.DB, e *TopUpBonusUsageEvent, reserving bool) (bool, error) {
	for _, table := range []any{&TopUpBonusUsageEvent{}, &WalletUsageRecovery{}} {
		var prior TopUpBonusUsageEvent
		err := tx.Transaction(func(sp *gorm.DB) error {
			return sp.Model(table).Where("settlement_id=?", e.SettlementID).Find(&prior).Error
		})
		if err != nil || prior.SettlementID == "" {
			continue
		}
		if reserving || prior.SettlementID != e.SettlementID || prior.UserID != e.UserID || prior.Quota != e.Quota || (prior.State != usageReady && prior.State != usageApplied) {
			return false, ErrUsageConflict
		}
		return true, nil
	}
	return false, nil
}

// Serialize the state check with both wallet mutations. A storage error is
// isolated by the savepoint; a conflicting identity is never a storage error.
func prepareReceipt(tx *gorm.DB, e *TopUpBonusUsageEvent, tok *SettlementToken, op *syncReservation, delta int) (r *SyncUsageReceipt, duplicate bool, err error) {
	if e == nil {
		return nil, false, nil
	}
	tokenID := 0
	if tok != nil {
		tokenID = tok.ID
	}
	var row SyncUsageReceipt
	err = tx.Transaction(func(sp *gorm.DB) error {
		return lockForUpdate(sp).Where("settlement_id=?", e.SettlementID).Find(&row).Error
	})
	if row.SettlementID == "" || (row.State == receiptActive && op == nil) {
		if found, conflict := priorUsage(tx, e, op != nil); conflict != nil || found {
			return nil, found, conflict
		}
	}
	if err != nil {
		common.SysError("synchronous usage receipt unavailable")
		return nil, false, nil
	}
	if row.SettlementID == "" {
		row = SyncUsageReceipt{SettlementID: e.SettlementID, UserID: e.UserID, TokenID: tokenID, Owner: serverOwner(), State: receiptActive}
	}
	if row.UserID != e.UserID || row.TokenID != tokenID || row.SettlementID != e.SettlementID {
		return nil, false, ErrUsageConflict
	}
	if row.State != receiptActive {
		if op == nil && row.OriginalState != usageUnknown && row.Quota == e.Quota && (row.State == usageReady || row.State == receiptDelivered) {
			return nil, true, nil
		}
		return nil, false, ErrUsageConflict
	}
	if row.Owner != serverOwner() {
		return nil, false, ErrUsageConflict
	}
	if op != nil {
		if op.sequence > 0 {
			if op.sequence <= row.Sequence {
				return nil, true, nil
			}
			if op.sequence != row.Sequence+1 && row.Version > 0 {
				return nil, false, ErrUsageConflict
			}
			row.Sequence = op.sequence
			row.Realtime += int64(delta)
		} else {
			if op.target <= row.Reserved {
				return nil, true, nil
			}
			if row.Version > 0 && op.target-row.Reserved != int64(delta) {
				return nil, false, ErrUsageConflict
			}
			row.Reserved = op.target
		}
		row.Quota = row.Realtime + row.Reserved
	} else {
		row.Quota = e.Quota
		row.State = usageReady
	}
	row.HourUTC = e.HourUTC
	row.Version++
	return &row, false, nil
}

func finishReceipt(tx *gorm.DB, r *SyncUsageReceipt, e *TopUpBonusUsageEvent, reserving bool) error {
	if e == nil {
		return nil
	}
	delivered := !reserving && e.tryRecord(tx)
	if r != nil {
		if e.State == usageUnknown {
			r.OriginalState = usageUnknown
		}
		if delivered {
			r.State = receiptDelivered
		}
		if err := tx.Transaction(func(sp *gorm.DB) error {
			if r.Version == 1 {
				return sp.Create(r).Error
			}
			return sp.Select("*").Omit("settlement_id").Where("settlement_id=?", r.SettlementID).Updates(r).Error
		}); err == nil {
			return nil
		}
		// A conflicting first insert is an identity collision, not an outage.
		if r.Version == 1 {
			var existing SyncUsageReceipt
			if err := tx.Transaction(func(sp *gorm.DB) error {
				return lockForUpdate(sp).Where("settlement_id=?", r.SettlementID).Find(&existing).Error
			}); err == nil && existing.SettlementID != "" {
				return ErrUsageConflict
			}
		}
		common.SysError("synchronous usage receipt update failed")
	}
	if delivered {
		return nil
	}
	// The ordinary statistics tables and the independent receipt are down.
	// Persist the affected hours on the wallet row, outside the failed savepoints.
	if err := markWalletGap(tx, e.UserID, e.HourUTC); err != nil {
		return fmt.Errorf("persist wallet usage gap: %w", err)
	}
	common.SysError("usage detail unavailable; recorded affected wallet hour")
	return nil
}

func markWalletGap(tx *gorm.DB, user int, hour int64) error {
	var u User
	if err := lockForUpdate(tx.Unscoped()).Select("id,bonus_gap_hours").Take(&u, user).Error; err != nil {
		return err
	}
	var hours []int64
	if u.BonusGapHours != "" {
		if err := common.UnmarshalJsonStr(u.BonusGapHours, &hours); err != nil {
			return err
		}
	}
	hours = append(hours, hour)
	sort.Slice(hours, func(i, j int) bool { return hours[i] < hours[j] })
	cutoff := hours[len(hours)-1] - 91*86400
	kept := hours[:0]
	for _, h := range hours {
		if h >= cutoff && (len(kept) == 0 || kept[len(kept)-1] != h) {
			kept = append(kept, h)
		}
	}
	raw, err := common.Marshal(kept)
	if err != nil {
		return err
	}
	return tx.Exec("UPDATE users SET bonus_gap_hours=?, bonus_gap_latest=? WHERE id=?", string(raw), kept[len(kept)-1], user).Error
}

// No active reservation on a previous lease can still be in flight. Only
// confirmed realtime debits with no unclosed reservation have a known net.
func restoreUsageReceipts(tx *gorm.DB) (int, error) {
	var rows []SyncUsageReceipt
	if err := lockForUpdate(tx).Where("state IN ? OR (state=? AND owner<>?)", []string{usageReady, usageUnknown}, receiptActive, serverOwner()).Order("hour_utc,settlement_id").Limit(usageBatchSize).Find(&rows).Error; err != nil {
		return 0, err
	}
	for _, r := range rows {
		e := TopUpBonusUsageEvent{SettlementID: r.SettlementID, UserID: r.UserID, HourUTC: r.HourUTC, Quota: r.Quota, State: usageReady}
		if r.State == usageUnknown || r.State == receiptActive && (r.Reserved != 0 || r.Sequence == 0) {
			e.State = usageUnknown
		}
		if err := mergeUsageEvent(tx, &e); err != nil {
			return 0, err
		}
		if err := tx.Model(&r).Updates(map[string]any{"state": receiptDelivered, "original_state": e.State}).Error; err != nil {
			return 0, err
		}
	}
	return len(rows), nil
}
func mergeUsageEvent(tx *gorm.DB, e *TopUpBonusUsageEvent) error {
	if err := tx.Clauses(clause.OnConflict{DoNothing: true}).Create(e).Error; err != nil {
		return err
	}
	if e.State == usageReady {
		return tx.Model(&TopUpBonusUsageEvent{}).Where("settlement_id=? AND state=?", e.SettlementID, usageUnknown).Updates(map[string]any{"state": usageReady, "hour_utc": e.HourUTC, "quota": e.Quota, "user_id": e.UserID}).Error
	}
	return nil
}
