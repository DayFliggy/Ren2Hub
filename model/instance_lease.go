package model

import (
	"context"
	"errors"
	"fmt"
	"sync/atomic"
	"time"

	"github.com/QuantumNous/new-api/common"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// Only the server acquires the singleton. Use the database clock for all
// comparisons so a different host clock cannot shorten another owner's lease.
type InstanceLease struct {
	ID        int    `gorm:"primaryKey;autoIncrement:false"`
	Owner     string `gorm:"size:64;not null"`
	ExpiresAt int64  `gorm:"not null"`
	Revision  int64  `gorm:"not null"`
}

const leaseLifetimeSeconds = 45

var (
	ErrInstanceLeaseHeld = errors.New("another Ren2Hub server holds the database lease")
	ErrInstanceLeaseLost = errors.New("Ren2Hub database lease lost or expired")
)

func leaseClock(db *gorm.DB) string {
	switch db.Dialector.Name() {
	case "mysql":
		return "UNIX_TIMESTAMP()"
	case "postgres":
		return "FLOOR(EXTRACT(EPOCH FROM clock_timestamp()))::bigint"
	default:
		return "CAST(strftime('%s','now') AS INTEGER)"
	}
}

func acquireInstanceLease(db *gorm.DB) (*InstanceLease, error) {
	if !db.Migrator().HasTable(&InstanceLease{}) {
		if err := db.Migrator().CreateTable(&InstanceLease{}); err != nil && !db.Migrator().HasTable(&InstanceLease{}) {
			return nil, err
		}
	}
	lease := &InstanceLease{ID: 1, Owner: common.GetUUID()}
	err := db.Transaction(func(tx *gorm.DB) error {
		if err := tx.Clauses(clause.OnConflict{DoNothing: true}).Create(&InstanceLease{ID: 1}).Error; err != nil {
			return err
		}
		now := leaseClock(tx)
		r := tx.Model(&InstanceLease{}).Where("id = 1 AND expires_at <= " + now).Updates(map[string]any{"owner": lease.Owner, "expires_at": gorm.Expr(now+" + ?", leaseLifetimeSeconds)})
		if r.Error != nil {
			return r.Error
		}
		if r.RowsAffected != 1 {
			return ErrInstanceLeaseHeld
		}
		return nil
	})
	return lease, err
}

func (l *InstanceLease) renew(db *gorm.DB) error {
	now := leaseClock(db)
	r := db.Model(&InstanceLease{}).Where("id = 1 AND owner = ? AND expires_at > "+now, l.Owner).Updates(map[string]any{"expires_at": gorm.Expr(now+" + ?", leaseLifetimeSeconds), "revision": gorm.Expr("revision + 1")})
	if r.Error != nil {
		return r.Error
	}
	if r.RowsAffected != 1 {
		return ErrInstanceLeaseLost
	}
	return nil
}

func (l *InstanceLease) release(db *gorm.DB) error {
	return db.Where("id = 1 AND owner = ?", l.Owner).Delete(&InstanceLease{}).Error
}

// Start renewal before migrations. On lost ownership stop immediately: an
// ordinary HTTP drain could continue writing well past the end of the lease.
func guardServerInstance(db *gorm.DB) (func() error, error) {
	started := time.Now()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	lease, err := acquireInstanceLease(db.WithContext(ctx))
	cancel()
	if err != nil {
		return nil, err
	}
	guard := &serverLease{owner: lease.Owner}
	guard.extend(started)
	currentServerLease.Store(guard)
	stop, done := make(chan struct{}), make(chan struct{})
	go func() {
		defer close(done)
		ticker := time.NewTicker(10 * time.Second)
		defer ticker.Stop()
		for {
			select {
			case <-stop:
				return
			case <-ticker.C:
				started := time.Now()
				ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
				err := lease.renew(db.WithContext(ctx))
				cancel()
				if err != nil {
					guard.deadline.Store(nil)
					common.FatalLog(fmt.Errorf("server lease renewal failed: %w", err))
					return
				}
				guard.extend(started)
			}
		}
	}()
	return func() error {
		close(stop)
		<-done
		guard.deadline.Store(nil)
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		return lease.release(db.WithContext(ctx))
	}, nil
}

// InitServerDB holds the lease through the entire service lifetime, including
// graceful shutdown. Non-server database users do not start a renewal loop.
func InitServerDB() (func() error, error) {
	var release func() error
	err := initDB(func(db *gorm.DB) error {
		var err error
		release, err = guardServerInstance(db)
		return err
	})
	if err != nil && release != nil {
		return nil, errors.Join(err, release())
	}
	return release, err
}

// A nil guard is reserved for tools which do not run the HTTP server. A stopped
// server keeps its closed guard so late goroutines cannot write after release.
type serverLease struct {
	owner    string
	deadline atomic.Pointer[time.Time]
}

var currentServerLease atomic.Pointer[serverLease]

func (g *serverLease) extend(start time.Time) {
	end := start.Add((leaseLifetimeSeconds - 1) * time.Second)
	g.deadline.Store(&end)
}
func ServerLeaseValid() bool {
	g := currentServerLease.Load()
	if g == nil {
		return true
	}
	d := g.deadline.Load()
	return d != nil && time.Now().Before(*d)
}
func serverOwner() string {
	if g := currentServerLease.Load(); g != nil {
		return g.owner
	}
	return ""
}

// Lock before checking the DB clock, since waiting for a competing owner can
// take us past expiry. Hold the lock through commit, including on SQLite.
func fenceServerWrite(tx *gorm.DB) error {
	g := currentServerLease.Load()
	if g == nil {
		return nil
	}
	if !ServerLeaseValid() {
		return ErrInstanceLeaseLost
	}
	if tx.Dialector.Name() == "sqlite" {
		if err := tx.Exec("UPDATE instance_leases SET revision=revision WHERE id=1").Error; err != nil {
			return err
		}
	} else {
		var row InstanceLease
		if err := tx.Clauses(clause.Locking{Strength: "SHARE"}).Where("id = 1").Take(&row).Error; err != nil {
			return err
		}
		if row.Owner != g.owner {
			return ErrInstanceLeaseLost
		}
	}
	var count int64
	if err := tx.Model(&InstanceLease{}).Where("id=1 AND owner=? AND expires_at > "+leaseClock(tx), g.owner).Count(&count).Error; err != nil {
		return err
	}
	if count != 1 {
		return ErrInstanceLeaseLost
	}
	return nil
}
func fencedTransaction(db *gorm.DB, fn func(*gorm.DB) error) error {
	return db.Transaction(func(tx *gorm.DB) error {
		if err := fenceServerWrite(tx); err != nil {
			return err
		}
		return fn(tx)
	})
}
