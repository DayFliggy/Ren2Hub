package model

import (
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/stretchr/testify/require"
)

func TestWalletReminderUsesSettledQuotaOncePerDrop(t *testing.T) {
	for _, backend := range []string{"batch", "redis"} {
		t.Run(backend, func(t *testing.T) {
			truncateTables(t)
			resetBatchUpdateTestState(t)
			oldThreshold, oldRedis := common.QuotaRemindThreshold, common.RedisEnabled
			t.Cleanup(func() { common.QuotaRemindThreshold, common.RedisEnabled = oldThreshold, oldRedis })
			common.QuotaRemindThreshold, common.RedisEnabled, common.BatchUpdateEnabled = 50, false, true
			if backend == "redis" {
				useUserCacheMiniRedis(t)
			}
			user := createReserveTestUser(t, 100)
			t.Cleanup(func() { require.NoError(t, ClearWalletQuotaReminder(user.Id)) })
			require.NoError(t, DecreaseUserQuota(user.Id, 60, false))
			balance, err := GetSettledUserQuota(user.Id)
			require.NoError(t, err)
			require.Equal(t, 40, balance)
			var claimed atomic.Int32
			var group sync.WaitGroup
			for range 8 {
				group.Go(func() {
					ok, err := ClaimWalletQuotaReminder(user.Id, balance < 50)
					if err != nil {
						t.Error(err)
						return
					}
					if ok {
						claimed.Add(1)
					}
				})
			}
			group.Wait()
			require.EqualValues(t, 1, claimed.Load())
			require.NoError(t, IncreaseUserQuota(user.Id, 9, false))
			due, err := ClaimWalletQuotaReminder(user.Id, true)
			require.NoError(t, err)
			require.False(t, due)
			require.NoError(t, IncreaseUserQuota(user.Id, 1, false))
			require.NoError(t, DecreaseUserQuota(user.Id, 1, false))
			require.NoError(t, batchUpdate())
			balance, err = GetSettledUserQuota(user.Id)
			require.NoError(t, err)
			require.Equal(t, 49, balance)
			due, err = ClaimWalletQuotaReminder(user.Id, balance < 50)
			require.NoError(t, err)
			require.True(t, due)
		})
	}
}

func TestWalletReminderSkipsInFlightFlush(t *testing.T) {
	resetBatchUpdateTestState(t)
	oldRedis, oldBatch := common.RedisEnabled, common.BatchUpdateEnabled
	t.Cleanup(func() { common.RedisEnabled, common.BatchUpdateEnabled = oldRedis, oldBatch })
	common.RedisEnabled, common.BatchUpdateEnabled = false, true
	user := createReserveTestUser(t, 1000)
	unlock := lockQuotaReservation(BatchUpdateTypeUserQuota, user.Id)
	done := make(chan error, 1)
	go func() { _, err := GetSettledUserQuota(user.Id); done <- err }()
	select {
	case err := <-done:
		unlock()
		require.ErrorIs(t, err, ErrQuotaReminderBusy)
	case <-time.After(time.Second):
		unlock()
		<-done
		t.Fatal("reminder blocked behind a wallet flush")
	}
	balance, err := GetSettledUserQuota(user.Id)
	require.NoError(t, err)
	require.Equal(t, 1000, balance)
}
