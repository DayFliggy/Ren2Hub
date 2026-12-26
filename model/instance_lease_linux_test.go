package model

import (
	"os"
	"os/exec"
	"path/filepath"
	"syscall"
	"testing"
	"time"

	"github.com/glebarez/sqlite"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

// Use a separate process and a file-backed database. A fake clock cannot
// exercise a suspended process or prove durability across hard termination.
func TestInstanceLeaseProcessTakeover(t *testing.T) {
	dir := os.Getenv("REN2HUB_LEASE_CHILD_DIR")
	child := dir != ""
	if !child {
		dir = t.TempDir()
	}
	db, err := gorm.Open(sqlite.Open(filepath.Join(dir, "lease.db")), &gorm.Config{})
	require.NoError(t, err)
	old := DB
	DB = db
	defer func() { DB = old; sql, _ := db.DB(); _ = sql.Close() }()
	ready := filepath.Join(dir, "ready")
	rejected := filepath.Join(dir, "rejected")
	if child {
		l, err := acquireInstanceLease(db)
		require.NoError(t, err)
		g := &serverLease{owner: l.Owner}
		g.extend(time.Now())
		currentServerLease.Store(g)
		require.NoError(t, SettleWalletQuotaWithUsage(1, 30, nil, NewTopUpBonusUsage("finished", 1, 30, time.Now())))
		require.NoError(t, ReserveSyncQuota("interrupted", 1, &SettlementToken{ID: 1}, 5, 5, 0))
		require.NoError(t, os.WriteFile(ready, nil, 0600))
		require.NoError(t, syscall.Kill(os.Getpid(), syscall.SIGSTOP))
		// Signals may be delivered asynchronously after Kill returns. Wait for
		// the parent to confirm successful acquisition before the late write.
		require.Eventually(t, func() bool { _, err := os.Stat(filepath.Join(dir, "taken")); return err == nil }, 50*time.Second, 10*time.Millisecond)
		require.False(t, ServerLeaseValid())
		require.ErrorIs(t, SettleWalletQuotaWithUsage(1, 10, nil, NewTopUpBonusUsage("late", 1, 10, time.Now())), ErrInstanceLeaseLost)
		require.NoError(t, os.WriteFile(rejected, nil, 0600))
		time.Sleep(time.Minute)
		return
	}
	require.NoError(t, db.AutoMigrate(&InstanceLease{}, &User{}, &Token{}, &SyncUsageReceipt{}, &TopUpBonusUsageEvent{}, &WalletUsageRecovery{}, &TopUpBonusProgress{}, &TopUpBonusUsageHourly{}))
	require.NoError(t, db.Create(&User{Id: 1, Username: "lease", Quota: 100}).Error)
	require.NoError(t, db.Create(&Token{Id: 1, UserId: 1, RemainQuota: 100, Key: "lease"}).Error)
	exe, err := os.Executable()
	require.NoError(t, err)
	cmd := exec.Command(exe, "-test.run=^TestInstanceLeaseProcessTakeover$")
	cmd.Env = append(os.Environ(), "REN2HUB_LEASE_CHILD_DIR="+dir)
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	require.NoError(t, cmd.Start())
	defer func() {
		if cmd.ProcessState == nil {
			_ = cmd.Process.Kill()
			_ = cmd.Wait()
		}
	}()
	wait := func(path string) {
		require.Eventually(t, func() bool { _, err := os.Stat(path); return err == nil }, 4*time.Second, 20*time.Millisecond)
	}
	wait(ready)
	_, err = acquireInstanceLease(db)
	require.ErrorIs(t, err, ErrInstanceLeaseHeld)
	time.Sleep((leaseLifetimeSeconds + 1) * time.Second)
	l, err := acquireInstanceLease(db)
	require.NoError(t, err)
	defer l.release(db)
	g := &serverLease{owner: l.Owner}
	g.extend(time.Now())
	defer currentServerLease.Store(currentServerLease.Load())
	currentServerLease.Store(g)
	require.NoError(t, os.WriteFile(filepath.Join(dir, "taken"), nil, 0600))
	require.NoError(t, cmd.Process.Signal(syscall.SIGCONT))
	wait(rejected)
	require.NoError(t, cmd.Process.Kill())
	require.Error(t, cmd.Wait())
	for range 2 {
		_, err = AggregateTopUpBonusUsage(t.Context())
		require.NoError(t, err)
	}
	require.Equal(t, 65, getUserQuotaFromDB(t, 1))
	require.Equal(t, 95, getTokenFromDB(t, 1).RemainQuota)
	var hour TopUpBonusUsageHourly
	require.NoError(t, db.Take(&hour).Error)
	require.EqualValues(t, 30, hour.Quota)
	var e TopUpBonusUsageEvent
	require.NoError(t, db.Where("settlement_id=?", "interrupted").Take(&e).Error)
	require.Equal(t, usageUnknown, e.State)
}
