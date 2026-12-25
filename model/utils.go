package model

import (
	"context"
	"errors"
	"math"
	"sync"
	"time"

	"github.com/QuantumNous/new-api/common"

	"github.com/bytedance/gopkg/util/gopool"
	"gorm.io/gorm"
)

const (
	BatchUpdateTypeUserQuota = iota
	BatchUpdateTypeTokenQuota
	BatchUpdateTypeUsedQuota
	BatchUpdateTypeChannelUsedQuota
	BatchUpdateTypeRequestCount
	BatchUpdateTypeCount // if you add a new type, you need to add a new map and a new lock
)

var batchUpdateStores []map[int]int
var batchUpdateLocks []sync.Mutex

func init() {
	for range BatchUpdateTypeCount {
		batchUpdateStores = append(batchUpdateStores, make(map[int]int))
		batchUpdateLocks = append(batchUpdateLocks, sync.Mutex{})
	}
}

func InitBatchUpdater() func(context.Context) error {
	periodic, cancel := context.WithCancel(context.Background())
	stop := make(chan context.Context, 1)
	done := make(chan error, 1)
	ticker := time.NewTicker(time.Duration(max(1, common.BatchUpdateInterval)) * time.Second)
	gopool.Go(func() {
		defer ticker.Stop()
		var interruptedCommit error
		for {
			select {
			case <-ticker.C:
				retryErr, commitErr := flushBatch(periodic)
				if periodic.Err() != nil {
					// Failed writes are queued for shutdown. Unknown commits are not.
					if commitErr != nil {
						interruptedCommit = commitErr
					}
					continue
				}
				if err := errors.Join(retryErr, commitErr); err != nil {
					common.SysError(common.LogText("batch update failed: %v", err))
				}
			case ctx := <-stop:
				done <- errors.Join(interruptedCommit, drainBatch(ctx))
				return
			}
		}
	})
	return func(ctx context.Context) error {
		stop <- ctx
		cancel()
		select {
		case err := <-done:
			return err
		case <-ctx.Done():
			return ctx.Err()
		}
	}
}

func addNewRecord(type_ int, id int, value int) {
	batchUpdateLocks[type_].Lock()
	defer batchUpdateLocks[type_].Unlock()
	old, ok := batchUpdateStores[type_][id]
	if !ok {
		batchUpdateStores[type_][id] = value
		return
	}

	sum := old + value
	if (value > 0 && sum < old) || (value < 0 && sum > old) {
		common.SysError(common.LogText("batch update overflow: type=%d id=%d old=%d value=%d", type_, id, old, value))
		if value > 0 {
			sum = math.MaxInt
		} else {
			sum = math.MinInt
		}
	}
	batchUpdateStores[type_][id] = sum
}

func pendingBatchUpdateDelta(type_ int, id int) int {
	if !common.BatchUpdateEnabled {
		return 0
	}
	batchUpdateLocks[type_].Lock()
	delta := batchUpdateStores[type_][id]
	batchUpdateLocks[type_].Unlock()
	return delta
}

// Only rolled-back rows rejoin the queue. Keep an uncertain commit visible
// even when every retryable row eventually succeeds.
func drainBatch(ctx context.Context) error {
	var uncertain error
	backoff := 200 * time.Millisecond
	for {
		retryErr, commitErr := flushBatch(ctx)
		if commitErr != nil {
			uncertain = commitErr
		}
		if retryErr == nil {
			return uncertain
		}
		select {
		case <-ctx.Done():
			return errors.Join(ctx.Err(), retryErr, uncertain)
		case <-time.After(backoff):
			backoff = min(2*backoff, time.Second)
		}
	}
}

func flushBatch(ctx context.Context) (retryErr, commitErr error) {
	for kind := range BatchUpdateTypeCount {
		batchUpdateLocks[kind].Lock()
		ids := make([]int, 0, len(batchUpdateStores[kind]))
		for id := range batchUpdateStores[kind] {
			ids = append(ids, id)
		}
		batchUpdateLocks[kind].Unlock()
		for _, id := range ids {
			if err := ctx.Err(); err != nil {
				return errors.Join(retryErr, err), commitErr
			}
			var err error
			if kind <= BatchUpdateTypeTokenQuota {
				unlock := lockQuotaReservation(kind, id)
				err = flushPendingQuotaDB(DB.WithContext(ctx), kind, id)
				unlock()
			} else {
				delta := takeBatchDelta(kind, id)
				err = settlementTransactionDB(DB.WithContext(ctx), func(tx *gorm.DB) error {
					switch kind {
					case BatchUpdateTypeChannelUsedQuota:
						return updateChannelUsedQuota(tx, id, delta)
					case BatchUpdateTypeUsedQuota:
						return updateUserQuotaUsedQuotaAndRequestCount(tx, id, 0, delta, 0)
					default:
						return updateUserQuotaUsedQuotaAndRequestCount(tx, id, 0, 0, delta)
					}
				})
				if err != nil && !errors.Is(err, ErrSettlementCommitUnknown) {
					addNewRecord(kind, id, delta)
				}
			}
			if errors.Is(err, ErrSettlementCommitUnknown) {
				commitErr = errors.Join(commitErr, err)
			} else if err != nil {
				retryErr = errors.Join(retryErr, err)
			}
		}
	}
	return
}

func RecordExist(err error) (bool, error) {
	if err == nil {
		return true, nil
	}
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return false, nil
	}
	return false, err
}

func shouldUpdateRedis(fromDB bool, err error) bool {
	return common.RedisEnabled && fromDB && err == nil
}
