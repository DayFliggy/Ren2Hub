package model

import (
	"context"
	"encoding/base64"
	"fmt"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unicode/utf8"

	"github.com/QuantumNous/new-api/common"
	"gorm.io/gorm"
)

// The same settlement can have both an uncertain acknowledgement and a
// recovery. Count it once. An active request belongs to the current process.
const pendingUsageSQL = `SELECT e.settlement_id,e.user_id,e.hour_utc,e.quota,
 CASE WHEN e.state='unknown' THEN 'unknown' ELSE 'pending' END AS state,0 AS recovering
 FROM topup_bonus_usage_events e WHERE e.state IN ('unknown','ready')
 AND NOT EXISTS (SELECT 1 FROM wallet_usage_recoveries w WHERE w.settlement_id=e.settlement_id)
 AND NOT EXISTS (SELECT 1 FROM sync_usage_receipts r WHERE r.settlement_id=e.settlement_id AND r.state IN ('ready','unknown'))
 UNION ALL SELECT w.settlement_id,w.user_id,w.hour_utc,w.quota,'pending',1 FROM wallet_usage_recoveries w
 UNION ALL SELECT r.settlement_id,r.user_id,r.hour_utc,r.quota,'pending',1 FROM sync_usage_receipts r
 WHERE (r.state IN ('ready','unknown') OR (r.state='active' AND r.owner<>? AND NOT EXISTS (SELECT 1 FROM topup_bonus_usage_events e WHERE e.settlement_id=r.settlement_id)))
 AND NOT EXISTS (SELECT 1 FROM wallet_usage_recoveries w WHERE w.settlement_id=r.settlement_id)`

type UsageReconciliation struct {
	ID            string `json:"id"`
	UserID        int    `json:"user_id"`
	HourUTC       int64  `json:"hour_utc"`
	State         string `json:"state"`
	Quota         int64  `json:"quota"`
	OriginalQuota int64  `json:"original_quota"`
	Version       int64  `json:"version"`
	ResolvedBy    int    `json:"resolved_by"`
	ResolvedAt    int64  `json:"resolved_at"`
	Evidence      string `json:"evidence"`
}

type UsageReconciliationFilter struct {
	Page  int    `form:"page,default=1" binding:"min=1,max=10000000"`
	Size  int    `form:"page_size,default=20" binding:"min=1,max=100"`
	State string `form:"state" binding:"omitempty,oneof=unknown pending gap resolved"`
	Start int64  `form:"start" binding:"min=0"`
	End   int64  `form:"end" binding:"min=0"`
}

func visitUsageGaps(db *gorm.DB, legacy int64, visit func(int, int64)) error {
	if legacy > 0 {
		visit(0, legacy)
	}
	if h := currentUsageGap(); h > 0 && h != legacy {
		visit(0, h)
	}
	var users []User
	return db.Unscoped().Select("id,bonus_gap_hours").Where("bonus_gap_latest>0").FindInBatches(&users, usageBatchSize, func(_ *gorm.DB, _ int) error {
		for _, u := range users {
			var hours []int64
			if err := common.UnmarshalJsonStr(u.BonusGapHours, &hours); err != nil {
				return err
			}
			for _, h := range hours {
				visit(u.Id, h)
			}
		}
		return nil
	}).Error
}

type usageMetricsRead struct {
	db *gorm.DB
	at int64
}

var lastUsageMetrics atomic.Pointer[usageMetricsRead]

func ReadTopUpBonusProgress(start, cutoff int64) TopUpBonusProgressView {
	ctx, cancel := context.WithTimeout(context.Background(), topUpBonusQueryTimeout)
	defer cancel()
	return ReadTopUpBonusProgressContext(ctx, start, cutoff)
}
func ReadTopUpBonusProgressContext(ctx context.Context, start, cutoff int64) TopUpBonusProgressView {
	db := DB.WithContext(ctx)
	v := TopUpBonusProgressView{BonusWindowState: BonusWindowState{WindowStatus: "incomplete", WindowReason: "storage_error"}}
	if last := lastUsageMetrics.Load(); last != nil && last.db == DB {
		v.LastMetricsAt = last.at
	}
	if db.Where("id=1").Find(&v.TopUpBonusProgress).Error != nil {
		return v
	}
	var rows []struct {
		State                       string
		Recovering, Total, Affected int64
	}
	if db.Table("("+pendingUsageSQL+") q", serverOwner()).Select("state,recovering,COUNT(*) AS total,SUM(CASE WHEN hour_utc>=? AND hour_utc<? THEN 1 ELSE 0 END) AS affected", start, cutoff).Group("state,recovering").Scan(&rows).Error != nil {
		return v
	}
	var storage, unknown bool
	for _, r := range rows {
		v.PendingEvents += r.Total
		v.AffectedEvents += r.Affected
		if r.Affected > 0 {
			storage = storage || r.Recovering > 0
			unknown = unknown || r.State == usageUnknown
		}
	}
	if visitUsageGaps(db, v.GapHour, func(_ int, h int64) {
		v.PendingEvents++
		if h >= start && h < cutoff {
			v.AffectedEvents++
			storage = true
		}
	}) != nil {
		return v
	}
	v.MetricsAvailable = true
	v.LastMetricsAt = time.Now().Unix()
	lastUsageMetrics.Store(&usageMetricsRead{DB, v.LastMetricsAt})
	switch {
	case storage:
	case unknown:
		v.WindowReason = "settlement_unknown"
	case v.AffectedEvents > 0:
		v.WindowReason = "pending"
	default:
		v.WindowStatus = "ok"
		v.WindowReason = ""
	}
	return v
}
func UsageGenerationMatches(ctx context.Context, generation int64) bool {
	var p TopUpBonusProgress
	return DB.WithContext(ctx).Select("generation").Where("id=1").Find(&p).Error == nil && p.Generation == generation
}

func ListUsageReconciliation(ctx context.Context, f UsageReconciliationFilter) ([]UsageReconciliation, int64, error) {
	db := DB.WithContext(ctx)
	offset := int64((f.Page - 1) * f.Size)
	items := make([]UsageReconciliation, 0, f.Size)
	var total int64
	if f.State != "gap" {
		// List a resolution immediately, including during the short interval until
		// aggregation. It still counts as pending in the operational metrics.
		q := db.Table(`(SELECT q.settlement_id AS id,q.user_id,q.hour_utc,q.state,q.quota,q.quota AS original_quota,1 AS version,0 AS resolved_at,0 AS resolved_by,'' AS evidence FROM (`+pendingUsageSQL+`) q
 WHERE NOT EXISTS (SELECT 1 FROM sync_usage_receipts r WHERE r.settlement_id=q.settlement_id AND r.state='resolved')
 UNION ALL SELECT settlement_id,user_id,hour_utc,state,quota,original_quota,version,resolved_at,resolved_by,evidence FROM sync_usage_receipts WHERE state='resolved') a`, serverOwner()).Where("hour_utc>=?", f.Start)
		if f.End > 0 {
			q = q.Where("hour_utc<?", f.End)
		}
		if f.State != "" {
			q = q.Where("state=?", f.State)
		}
		if err := q.Count(&total).Error; err != nil {
			return nil, 0, err
		}
		if offset < total {
			if err := q.Order("hour_utc DESC,id").Offset(int(offset)).Limit(f.Size).Scan(&items).Error; err != nil {
				return nil, 0, err
			}
			for i := range items {
				items[i].ID = base64.RawURLEncoding.EncodeToString([]byte(items[i].ID))
			}
		}
	}
	if f.State == "" || f.State == "gap" {
		var p TopUpBonusProgress
		if err := db.Where("id=1").Find(&p).Error; err != nil {
			return nil, 0, err
		}
		err := visitUsageGaps(db, p.GapHour, func(user int, h int64) {
			if h < f.Start || f.End > 0 && h >= f.End {
				return
			}
			if total >= offset && len(items) < f.Size {
				items = append(items, UsageReconciliation{ID: fmt.Sprintf("gap.%d.%d", user, h), UserID: user, HourUTC: h, State: "gap"})
			}
			total++
		})
		if err != nil {
			return nil, 0, err
		}
	}
	return items, total, nil
}

// Serialize writers on SQLite too. No money or order mutation is permitted.
var resolutionMu sync.Mutex

func ResolveUsageReconciliation(ctx context.Context, id string, version, quota int64, evidence string, actor int) (UsageReconciliation, error) {
	var result UsageReconciliation
	raw, err := base64.RawURLEncoding.DecodeString(id)
	evidence = strings.TrimSpace(evidence)
	if err != nil || len(raw) == 0 || len(raw) > 128 || actor <= 0 || version <= 0 || quota < 0 || quota > 1<<53-1 || evidence == "" || utf8.RuneCountInString(evidence) > 500 {
		return result, ErrUsageConflict
	}
	key := string(raw)
	resolutionMu.Lock()
	defer resolutionMu.Unlock()
	err = fencedTransaction(DB.WithContext(ctx), func(tx *gorm.DB) error {
		var r SyncUsageReceipt
		if err := lockForUpdate(tx).Where("settlement_id=?", key).Find(&r).Error; err != nil {
			return err
		}
		if r.SettlementID != "" && r.SettlementID != key {
			return ErrUsageConflict
		}
		if r.State == receiptResolved {
			if r.Quota != quota || r.Evidence != evidence {
				return ErrUsageConflict
			}
		} else {
			if version != 1 || r.State != "" && r.State != receiptDelivered {
				return ErrUsageConflict
			}
			var e TopUpBonusUsageEvent
			if err := lockForUpdate(tx).Where("settlement_id=?", key).Find(&e).Error; err != nil {
				return err
			}
			if e.SettlementID != key || e.State != usageUnknown {
				return ErrUsageConflict
			}
			var n int64
			if err := tx.Model(&WalletUsageRecovery{}).Where("settlement_id=?", key).Count(&n).Error; err != nil {
				return err
			}
			if n != 0 {
				return ErrUsageConflict
			}
			original := e.Quota
			upd := tx.Model(&e).Where("state=?", usageUnknown).Updates(map[string]any{"state": usageReady, "quota": quota})
			if upd.Error != nil {
				return upd.Error
			}
			if upd.RowsAffected != 1 {
				return ErrUsageConflict
			}
			r.SettlementID = key
			r.UserID = e.UserID
			r.HourUTC = e.HourUTC
			r.State = receiptResolved
			r.Version = version + 1
			r.Quota = quota
			r.OriginalQuota = original
			r.OriginalState = usageUnknown
			r.ResolvedAt = time.Now().Unix()
			r.ResolvedBy = actor
			r.Evidence = evidence
			if err := tx.Save(&r).Error; err != nil {
				return err
			}
		}
		result = UsageReconciliation{ID: id, UserID: r.UserID, HourUTC: r.HourUTC, State: r.State, Quota: r.Quota, OriginalQuota: r.OriginalQuota, Version: r.Version, ResolvedAt: r.ResolvedAt, ResolvedBy: r.ResolvedBy, Evidence: r.Evidence}
		return nil
	})
	return result, err
}
