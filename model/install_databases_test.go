package model

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// External targets must be freshly created, isolated acceptance databases.
// Never reset a populated target, including when a previous test run failed.
func TestCoreEmptyDatabaseInitialization(t *testing.T) {
	for _, dialect := range []string{"sqlite", "mysql", "postgres"} {
		t.Run(dialect, func(t *testing.T) {
			envName := "CORE_STARTUP_MYSQL_DSN"
			if dialect == "postgres" {
				envName = "CORE_STARTUP_POSTGRES_DSN"
			}
			if dialect == "sqlite" {
				envName = "CORE_STARTUP_SQLITE_DSN"
				t.Setenv(envName, "local")
				previous := common.SQLitePath
				common.SQLitePath = filepath.Join(t.TempDir(), "fresh.db")
				t.Cleanup(func() { common.SQLitePath = previous })
			} else if os.Getenv(envName) == "" {
				t.Skip(envName + " is not configured")
			}
			db, dbType, err := chooseDB(envName, false)
			require.NoError(t, err)
			sqlDB, err := db.DB()
			require.NoError(t, err)
			sqlDB.SetMaxOpenConns(1)
			t.Cleanup(func() { require.NoError(t, sqlDB.Close()) })
			tables, err := db.Migrator().GetTables()
			require.NoError(t, err)
			require.Empty(t, tables, "acceptance target is not empty; refusing to modify it")
			previousDB, previousLog := DB, LOG_DB
			previousType, previousLogType := common.MainDatabaseType(), common.LogDatabaseType()
			DB, LOG_DB = db, db
			common.SetDatabaseTypes(dbType, dbType)
			initCol()
			t.Cleanup(func() {
				DB, LOG_DB = previousDB, previousLog
				common.SetDatabaseTypes(previousType, previousLogType)
				initCol()
			})
			require.NoError(t, migrateDB())
			require.NoError(t, migrateLOGDB())
			for _, table := range []string{"users", "tokens", "channels", "top_ups", "tasks", "task_plugins", "tickets", "ticket_messages", "ticket_attachments", "token_route_profiles", "token_route_entries", "gmpay_orders", "gmpay_merchant_versions", "topup_bonus_usage_hourly", "topup_bonus_usage_events", "wallet_usage_recoveries", "topup_bonus_progress", "instance_leases", "topup_bonus_configs", "topup_bonus_decisions", "profit_control_configs", "channel_profit_configs", "channel_identities", "upstream_account_identities"} {
				assert.True(t, db.Migrator().HasTable(table), table)
			}
			for _, table := range []string{"billing_schemas", "billing_events", "subscriptions", "subscription_plans", "subscription_orders", "user_subscriptions", "system_instances"} {
				assert.False(t, db.Migrator().HasTable(table), table)
			}
			for _, table := range []string{"users", "tokens", "channels", "abilities"} {
				assert.False(t, db.Migrator().HasColumn(table, "group"), table)
			}
			for _, table := range []string{"affiliate_records", "admin_quota_operations"} {
				assert.True(t, db.Migrator().HasTable(table), table)
			}
			user := User{Username: "restart", Quota: 987654, Setting: `{"language":"zh-CN"}`}
			require.NoError(t, db.Create(&user).Error)
			// Simulate the previous release on an isolated, freshly initialized database.
			for _, column := range []string{"InputTokens", "CacheRateReadTokens"} {
				require.NoError(t, db.Migrator().DropColumn(&QuotaData{}, column))
			}
			legacy := QuotaData{UserID: user.Id, ModelName: "legacy", CreatedAt: 7200, CacheReadTokens: 40, TokenUsed: 70, Quota: 15, Count: 1}
			require.NoError(t, db.Omit("InputTokens", "CacheRateReadTokens").Create(&legacy).Error)
			require.NoError(t, migrateDB())
			var upgraded QuotaData
			require.NoError(t, db.First(&upgraded, legacy.Id).Error)
			require.Zero(t, upgraded.InputTokens)
			require.Zero(t, upgraded.CacheRateReadTokens)
			require.EqualValues(t, 40, upgraded.CacheReadTokens)
			require.Equal(t, 15, upgraded.Quota)
			// Legacy writes after rollback omit the new columns and remain readable.
			legacy.Id = 0
			legacy.CreatedAt = 10800
			require.NoError(t, db.Omit("InputTokens", "CacheRateReadTokens").Create(&legacy).Error)
			require.NoError(t, migrateDB())
			require.NoError(t, migrateLOGDB())
			var afterRollback QuotaData
			require.NoError(t, db.First(&afterRollback, legacy.Id).Error)
			require.Zero(t, afterRollback.InputTokens)
			require.Zero(t, afterRollback.CacheRateReadTokens)
			require.Equal(t, legacy.TokenUsed, afterRollback.TokenUsed)
			require.Equal(t, legacy.Quota, afterRollback.Quota)
			var after User
			require.NoError(t, db.First(&after, user.Id).Error)
			assert.Equal(t, user.Quota, after.Quota)
			assert.Equal(t, user.Setting, after.Setting)
			tablesBefore, err := db.Migrator().GetTables()
			require.NoError(t, err)
			require.NoError(t, db.Exec("CREATE TABLE billing_schemas (id INTEGER PRIMARY KEY, version INTEGER)").Error)
			require.NoError(t, db.Exec("INSERT INTO billing_schemas (id, version) VALUES (1, 5)").Error)
			require.ErrorContains(t, migrateDB(), "separate empty database")
			tablesAfter, err := db.Migrator().GetTables()
			require.NoError(t, err)
			assert.Len(t, tablesAfter, len(tablesBefore)+1)
			require.NoError(t, db.First(&after, user.Id).Error)
			assert.Equal(t, user.Quota, after.Quota)
		})
	}
}
