package service

import (
	"context"
	"sync"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
)

// The relay creates the request ID once, across provider retries. A violation
// fee and normal settlement on the same request are distinct charges.
func syncUsageID(info *relaycommon.RelayInfo, kind string) string {
	if info.RequestId == "" {
		info.RequestId = common.NewRequestId()
	}
	return kind + ":" + info.RequestId
}

// Writers serialize batches. Readers validate the database generation without waiting on this lock.
var usageRollupMu sync.Mutex

func ReconcileTopUpBonusUsage(ctx context.Context) (int, error) {
	total := 0
	for ctx.Err() == nil {
		batch, err := reconcileUsageBatch(ctx)
		total += batch.Count
		if err != nil || !batch.More {
			return total, err
		}
	}
	return total, ctx.Err()
}

func reconcileUsageBatch(ctx context.Context) (model.UsageBatch, error) {
	usageRollupMu.Lock()
	defer usageRollupMu.Unlock()
	batch, err := model.AggregateTopUpBonusUsage(ctx)
	if day := currentTopUpBonusDay.Load(); day != nil && (err != nil || batch.Count > 0 && batch.FirstHour < day.cutoff) {
		currentTopUpBonusDay.Store(nil)
	}
	return batch, err
}
