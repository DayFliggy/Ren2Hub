package model

import (
	"errors"
	"sync"

	"github.com/QuantumNous/new-api/common"
	"gorm.io/gorm"
)

// Reservations must not race a detached batch or another cache debit that has
// not yet entered the batch. This is the single-node quota persistence boundary.
var quotaReserveBatchLocks [2][256]sync.Mutex
var quotaCacheNeedsReload [2]sync.Map

func quotaReservationLock(kind, id int) *sync.Mutex {
	return &quotaReserveBatchLocks[kind][uint(id)%256]
}

func lockQuotaReservation(kind, id int) func() {
	lock := quotaReservationLock(kind, id)
	lock.Lock()
	return lock.Unlock
}

// The caller holds the reservation lock for this balance. Database work must
// not hold the shared batch lock; a failed detached delta is merged back.
func flushPendingQuota(kind, id int) error {
	return flushPendingQuotaDB(DB, kind, id)
}

func takeBatchDelta(kind, id int) int {
	batchUpdateLocks[kind].Lock()
	defer batchUpdateLocks[kind].Unlock()
	delta := batchUpdateStores[kind][id]
	delete(batchUpdateStores[kind], id)
	return delta
}

func flushPendingQuotaDB(db *gorm.DB, kind, id int) error {
	delta := takeBatchDelta(kind, id)
	if delta == 0 {
		return nil
	}
	err := settlementTransactionDB(db, func(tx *gorm.DB) error {
		// Soft deletion does not cancel charges or refunds already accepted.
		result := writeQuotaBatch(tx.Unscoped(), kind, id, delta)
		if result.Error == nil && result.RowsAffected == 0 {
			common.SysError(common.LogText("discarding quota batch for deleted record: type=%d id=%d delta=%d", kind, id, delta))
		}
		return result.Error
	})
	if errors.Is(err, ErrSettlementCommitUnknown) {
		quotaCacheNeedsReload[kind].Store(id, true)
	} else if err != nil {
		addNewRecord(kind, id, delta)
	}
	return err
}

func writeQuotaBatch(db *gorm.DB, kind, id, delta int) *gorm.DB {
	if kind == BatchUpdateTypeUserQuota {
		return db.Model(&User{}).Where("id = ?", id).Update("quota", gorm.Expr("quota + ?", delta))
	}
	return db.Model(&Token{}).Where("id = ?", id).Updates(map[string]any{
		"remain_quota":  gorm.Expr("remain_quota + ?", delta),
		"used_quota":    gorm.Expr("used_quota - ?", delta),
		"accessed_time": common.GetTimestamp(),
	})
}

func prepareQuotaCache(kind, id int, key string) error {
	if _, dirty := quotaCacheNeedsReload[kind].Load(id); !dirty {
		return nil
	}
	if err := flushPendingQuota(kind, id); err != nil {
		return err
	}
	return invalidateQuotaCache(kind, id, key)
}

func invalidateQuotaCache(kind, id int, key string) error {
	var err error
	if kind == BatchUpdateTypeUserQuota {
		err = invalidateUserCache(id)
	} else {
		err = invalidateTokenCacheForMutation(key)
	}
	if err == nil {
		quotaCacheNeedsReload[kind].Delete(id)
	}
	return err
}

func quotaCacheDirty(kind, id int) bool {
	_, dirty := quotaCacheNeedsReload[kind].Load(id)
	return dirty
}

// Cache mutation and queue publication share the same boundary as hydration
// and reservation. A missing cache is safe: the queued delta is flushed before
// hydration. An uncertain Redis result must invalidate before any future debit.
func queueQuotaDelta(kind, id int, key string, delta int) error {
	unlock := lockQuotaReservation(kind, id)
	defer unlock()
	updateQuotaCacheLocked(kind, id, key, delta, false)
	addNewRecord(kind, id, delta)
	return nil
}
