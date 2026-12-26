package model

import (
	"context"
	"errors"
	"sync/atomic"
	"time"

	"github.com/QuantumNous/new-api/common"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

const (
	usageReady   = "ready"
	usageApplied = "applied"
	usageUnknown = "unknown"
)

// One synchronous settlement, never a task or a replay of the wallet debit.
type TopUpBonusUsageEvent struct {
	SettlementID string `gorm:"primaryKey;size:128"`
	UserID       int    `gorm:"not null"`
	HourUTC      int64  `gorm:"not null;index:,composite:state_hour,priority:2"`
	Quota        int64  `gorm:"not null"`
	State        string `gorm:"not null;size:16;index:,composite:state_hour,priority:1"`
}

func (TopUpBonusUsageEvent) TableName() string { return "topup_bonus_usage_events" }

// Independent of the statistics tables. If event insertion fails, the wallet
// transaction leaves an exact copy for reconciliation, even across restarts.
type WalletUsageRecovery TopUpBonusUsageEvent

type TopUpBonusProgress struct {
	ID                int    `gorm:"primaryKey;autoIncrement:false" json:"-"`
	LastAggregatedAt  int64  `json:"last_aggregated_at"`
	LastFailureAt     int64  `json:"last_failure_at"`
	LastFailure       string `gorm:"size:48" json:"last_failure"`
	AggregationFailed bool   `json:"-"`
	Generation        int64  `json:"-" gorm:"not null;default:0"`
	GapHour           int64  `json:"-"`
}

func (TopUpBonusProgress) TableName() string { return "topup_bonus_progress" }

type BonusWindowState struct {
	WindowStatus string `json:"window_status"`
	WindowReason string `json:"window_reason"`
}

type TopUpBonusProgressView struct {
	TopUpBonusProgress
	BonusWindowState
	MetricsAvailable bool  `json:"metrics_available"`
	LastMetricsAt    int64 `json:"last_metrics_at"`
	AffectedEvents   int64 `json:"affected_events"`
	PendingEvents    int64 `json:"pending_events"`
}

func NewTopUpBonusUsage(id string, userID, quota int, at time.Time) *TopUpBonusUsageEvent {
	if userID <= 0 {
		return nil
	}
	return &TopUpBonusUsageEvent{SettlementID: id, UserID: userID, Quota: int64(quota), HourUTC: at.Unix() / 3600 * 3600, State: usageReady}
}

func (e *TopUpBonusUsageEvent) MarkUnknown() {
	if e != nil {
		e.State = usageUnknown
	}
}

func (e *TopUpBonusUsageEvent) Record() {
	if e == nil {
		return
	}
	db, cancel := topUpBonusDB()
	defer cancel()
	if err := fencedTransaction(db, func(tx *gorm.DB) error {
		// A committed final receipt also proves a zero refund, even when the
		// event store was down. Never substitute the pre-charge for that result.
		var r SyncUsageReceipt
		err := tx.Transaction(func(sp *gorm.DB) error {
			return lockForUpdate(sp).Where("settlement_id=?", e.SettlementID).Find(&r).Error
		})
		if err == nil && r.SettlementID != "" {
			if r.State != receiptActive || r.Owner != serverOwner() || r.UserID != e.UserID {
				return nil
			}
			r.State = e.State
			r.HourUTC = e.HourUTC
			r.Quota = e.Quota
			r.Version++
			return finishReceipt(tx, &r, e, false)
		}
		e.recordIn(tx)
		return nil
	}); err != nil {
		// An acknowledgement can be lost even on the marker insert.
		var count int64
		if db.Model(&TopUpBonusUsageEvent{}).Where("settlement_id = ?", e.SettlementID).Count(&count).Error == nil && count == 1 {
			return
		}
		markUsageGap(e.HourUTC)
		rescue, cancel := topUpBonusDB()
		defer cancel()
		if err := fencedTransaction(rescue, func(tx *gorm.DB) error { return saveUsageFailure(tx, "storage_error", e.HourUTC) }); err != nil {
			common.SysError("could not persist top-up usage gap")
		}
	}
}

type usageGap struct {
	db   *gorm.DB
	hour int64
}

var unrecordedHour atomic.Pointer[usageGap]

func currentUsageGap() int64 {
	if gap := unrecordedHour.Load(); gap != nil && gap.db == DB {
		return gap.hour
	}
	return 0
}

func markUsageGap(hour int64) {
	for {
		prev := unrecordedHour.Load()
		if prev != nil && prev.db == DB && prev.hour >= hour {
			break
		}
		if unrecordedHour.CompareAndSwap(prev, &usageGap{DB, hour}) {
			break
		}
	}
	common.SysError("top-up usage and recovery writes failed, window bonuses paused")
}

// Isolate errors with a savepoint, in particular on PostgreSQL where a
// rejected INSERT would otherwise abort the entire wallet transaction.
func (e *TopUpBonusUsageEvent) recordIn(tx *gorm.DB) {
	if e == nil {
		return
	}
	if !e.tryRecord(tx) {
		markUsageGap(e.HourUTC)
		if err := tx.Transaction(func(sp *gorm.DB) error { return saveUsageFailure(sp, "storage_error", e.HourUTC) }); err != nil {
			common.SysError("could not persist top-up usage failure")
		}
	}
}
func (e *TopUpBonusUsageEvent) tryRecord(tx *gorm.DB) bool {
	insert := func(row any) error {
		return tx.Transaction(func(sp *gorm.DB) error { return sp.Clauses(clause.OnConflict{DoNothing: true}).Create(row).Error })
	}
	if err := tx.Transaction(func(sp *gorm.DB) error { return mergeUsageEvent(sp, e) }); err == nil {
		return true
	}
	common.SysError("top-up usage insert failed, queuing wallet recovery")
	recovered := insert((*WalletUsageRecovery)(e)) == nil
	if err := tx.Transaction(func(sp *gorm.DB) error { return saveUsageFailure(sp, "storage_error", 0) }); err != nil {
		common.SysError("could not persist top-up usage failure")
	}
	return recovered
}

func saveUsageFailure(db *gorm.DB, reason string, hour int64) error {
	p := TopUpBonusProgress{ID: 1, LastFailure: reason, LastFailureAt: time.Now().Unix(), GapHour: hour}
	fields := map[string]any{"last_failure": reason, "last_failure_at": p.LastFailureAt}
	if reason == "aggregation_error" {
		p.AggregationFailed = true
		fields["aggregation_failed"] = true
	}
	if hour > 0 {
		gap := clause.Column{Table: clause.CurrentTable, Name: "gap_hour"}
		fields["gap_hour"] = gorm.Expr("CASE WHEN ? > ? THEN ? ELSE ? END", gap, hour, gap, hour)
	}
	return db.Clauses(clause.OnConflict{Columns: []clause.Column{{Name: "id"}}, DoUpdates: clause.Assignments(fields)}).Create(&p).Error
}

const usageBatchSize = 256

type UsageBatch struct {
	Count     int
	FirstHour int64
	More      bool
}

// Each bounded batch atomically repairs missing events, advances the state
// and adds only the rows claimed by this transaction to the existing baseline.
func AggregateTopUpBonusUsage(ctx context.Context) (UsageBatch, error) {
	var batch UsageBatch
	err := fencedTransaction(DB.WithContext(ctx), func(tx *gorm.DB) error {
		restored, err := restoreUsageReceipts(tx)
		if err != nil {
			return err
		}
		var recovery []WalletUsageRecovery
		if err := tx.Limit(usageBatchSize).Find(&recovery).Error; err != nil {
			return err
		}
		for i := range recovery {
			e := (*TopUpBonusUsageEvent)(&recovery[i])
			if err := mergeUsageEvent(tx, e); err != nil {
				return err
			}
			if err := tx.Delete(&recovery[i]).Error; err != nil {
				return err
			}
		}
		var events []TopUpBonusUsageEvent
		if err := tx.Where("state = ?", usageReady).Order("hour_utc, settlement_id").Limit(usageBatchSize).Find(&events).Error; err != nil {
			return err
		}
		if gap := currentUsageGap(); gap > 0 {
			var progress TopUpBonusProgress
			if err := tx.Where("id = 1").Find(&progress).Error; err != nil {
				return err
			}
			if progress.GapHour < gap {
				if err := saveUsageFailure(tx, "storage_error", gap); err != nil {
					return err
				}
			}
		}
		if len(events) == 0 && len(recovery) == 0 && restored == 0 {
			return tx.Model(&TopUpBonusProgress{}).Where("id = 1 AND aggregation_failed = ?", true).Update("aggregation_failed", false).Error
		}
		totals := map[TopUpBonusUsageHourly]int64{}
		ids := make([]string, 0, len(events))
		for _, e := range events {
			ids = append(ids, e.SettlementID)
			totals[TopUpBonusUsageHourly{UserID: e.UserID, HourUTC: e.HourUTC}] += e.Quota
		}
		if len(ids) > 0 {
			r := tx.Model(&TopUpBonusUsageEvent{}).Where("settlement_id IN ? AND state = ?", ids, usageReady).Update("state", usageApplied)
			if r.Error != nil {
				return r.Error
			}
			if int(r.RowsAffected) != len(ids) {
				return errors.New("top-up usage batch changed during aggregation")
			}
			for row, total := range totals {
				if total == 0 {
					continue
				}
				row.Quota = total
				if err := addTopUpBonusUsageHourly(tx, row); err != nil {
					return err
				}
			}
		}
		p := TopUpBonusProgress{ID: 1, Generation: 1, LastAggregatedAt: time.Now().Unix()}
		cols := clause.Assignments(map[string]any{"last_aggregated_at": p.LastAggregatedAt, "aggregation_failed": false, "generation": gorm.Expr("? + 1", clause.Column{Table: clause.CurrentTable, Name: "generation"})})
		batch.Count = len(events)
		batch.More = max(restored, len(events), len(recovery)) == usageBatchSize
		if len(events) > 0 {
			batch.FirstHour = events[0].HourUTC
		}
		return tx.Clauses(clause.OnConflict{Columns: []clause.Column{{Name: "id"}}, DoUpdates: cols}).Create(&p).Error
	})
	if err != nil {
		if ctx.Err() == nil {
			topUpBonusHealth.hourlyWrite.record()
			db, cancel := topUpBonusDB()
			defer cancel()
			err = errors.Join(err, fencedTransaction(db, func(tx *gorm.DB) error { return saveUsageFailure(tx, "aggregation_error", 0) }))
		}
		return UsageBatch{}, err
	}
	return batch, nil
}
