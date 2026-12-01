package model

import (
	"fmt"
	"os"
	"testing"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/glebarez/sqlite"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/mysql"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
	"gorm.io/gorm/schema"
)

// TestProfitControlDatabaseMatrix verifies global config CAS versioning,
// per-channel profit config CAS & generation isolation, orphan cleanup, and
// upstream account default_recharge_price_cny persistence across SQLite, MySQL and PostgreSQL.
func TestProfitControlDatabaseMatrix(t *testing.T) {
	for _, dialect := range []string{"sqlite", "mysql", "postgres"} {
		t.Run(dialect, func(t *testing.T) {
			var driver gorm.Dialector = sqlite.Open(":memory:")
			dbType := common.DatabaseTypeSQLite
			if dialect != "sqlite" {
				key := "REN2HUB_EXTENSION_TEST_MYSQL_DSN"
				if dialect == "postgres" {
					key = "REN2HUB_EXTENSION_TEST_POSTGRES_DSN"
				}
				dsn := os.Getenv(key)
				if dsn == "" {
					t.Skip(key + " is not configured; isolated database required")
				}
				driver, dbType = mysql.Open(dsn), common.DatabaseTypeMySQL
				if dialect == "postgres" {
					driver, dbType = postgres.Open(dsn), common.DatabaseTypePostgreSQL
				}
			}
			db, err := gorm.Open(driver, &gorm.Config{
				NamingStrategy: schema.NamingStrategy{TablePrefix: fmt.Sprintf("pc_%d_", time.Now().UnixNano())},
				Logger:         logger.Default.LogMode(logger.Silent),
			})
			require.NoError(t, err)
			sqlDB, err := db.DB()
			require.NoError(t, err)
			if dialect == "sqlite" {
				sqlDB.SetMaxOpenConns(1)
			}
			prevDB, prevType := DB, common.MainDatabaseType()
			DB = db
			common.SetMainDatabaseType(dbType)
			ResetProfitControlSettingsCache()
			t.Cleanup(func() {
				ResetProfitControlSettingsCache()
				DB = prevDB
				common.SetMainDatabaseType(prevType)
				require.NoError(t, db.Migrator().DropTable(&ChannelProfitConfig{}, &ProfitControlConfigVersion{}, &UpstreamChannelBinding{}, &UpstreamAccount{}, &Channel{}))
				require.NoError(t, sqlDB.Close())
			})
			require.NoError(t, db.AutoMigrate(&Channel{}, &UpstreamAccount{}, &UpstreamChannelBinding{}, &ProfitControlConfigVersion{}, &ChannelProfitConfig{}))

			// 1. Global config versioning and CAS.
			v0, err := CurrentProfitControlSettings()
			require.NoError(t, err)
			require.EqualValues(t, 0, v0.Version)

			doc, err := common.Marshal(ProfitControlConfig{
				SchemaVersion:           1,
				Enabled:                 true,
				PaymentFeePercent:       "1.8",
				BonusMode:               ProfitBonusModeAutoCap,
				ManualBonusPercent:      "0",
				AffiliateCostPercent:    "2.5",
				DefaultRechargePriceCNY: "0.65",
				TargetMarginPercent:     "35",
				BufferPercent:           "5",
				MarginCompose:           ProfitMarginComposeAdditive,
				EnforceMode:             ProfitEnforceExclude,
				AllFailPolicy:           ProfitAllFailAllowCheapest,
				UnknownCostPolicy:       ProfitUnknownCostPassWarn,
				Sub2APIPeakPolicy:       ProfitSub2APIPeakEffective,
			})
			require.NoError(t, err)
			v1, err := SaveProfitControlConfig(doc, 0, 1, time.Unix(1_800_000_000, 0))
			require.NoError(t, err)
			require.EqualValues(t, 1, v1.Version)
			_, err = SaveProfitControlConfig(doc, 0, 1, time.Unix(1_800_000_001, 0))
			require.ErrorIs(t, err, ErrProfitControlVersionConflict)

			// 2. UpstreamAccount default_recharge_price_cny round-trip.
			account := &UpstreamAccount{
				Name:                    "up-1",
				Platform:                UpstreamRatioSourceSub2API,
				BaseURL:                 "https://up.example.com",
				Status:                  "active",
				DefaultRechargePriceCNY: "0.52",
			}
			require.NoError(t, CreateUpstreamAccount(account))
			loadedAcc, err := GetUpstreamAccount(account.ID)
			require.NoError(t, err)
			require.Equal(t, "0.52", loadedAcc.DefaultRechargePriceCNY)
			require.NoError(t, UpdateUpstreamAccountCAS(account.ID, loadedAcc.Version, map[string]any{"default_recharge_price_cny": "0.48"}))
			loadedAcc, err = GetUpstreamAccount(account.ID)
			require.NoError(t, err)
			require.Equal(t, "0.48", loadedAcc.DefaultRechargePriceCNY)

			// 3. Per-channel profit config CAS, generation replacement, and orphan sweep.
			require.NoError(t, db.Create(&Channel{Id: 1, Name: "ch-1", Key: "k", Models: "gpt-5", CreatedTime: 100, ChannelRatio: "1"}).Error)
			require.NoError(t, db.Create(&Channel{Id: 2, Name: "ch-2", Key: "k", Models: "gpt-5", CreatedTime: 200, ChannelRatio: "1"}).Error)

			c1 := &ChannelProfitConfig{
				ChannelId:             1,
				ChannelCreatedTime:    100,
				RechargePriceCNY:      "0.6",
				FallbackUpstreamRatio: "0.25",
				ModelPriceRatios:      `{"gpt-5":"1.2"}`,
				EnforceMode:           ProfitEnforceExclude,
			}
			require.NoError(t, SaveChannelProfitConfig(c1, 0))
			require.EqualValues(t, 1, c1.Version)
			require.ErrorIs(t, SaveChannelProfitConfig(c1, 0), ErrChannelProfitConflict)

			c1.RechargePriceCNY = "0.55"
			require.NoError(t, SaveChannelProfitConfig(c1, 1))
			require.EqualValues(t, 2, c1.Version)

			// Channel 2 recreated with new CreatedTime: stale write rejected, v0 replaces old row.
			c2Old := &ChannelProfitConfig{ChannelId: 2, ChannelCreatedTime: 200, RechargePriceCNY: "0.8"}
			require.NoError(t, SaveChannelProfitConfig(c2Old, 0))
			require.NoError(t, db.Model(&Channel{}).Where("id = ?", 2).Update("created_time", 300).Error)
			require.ErrorIs(t, SaveChannelProfitConfig(&ChannelProfitConfig{ChannelId: 2, ChannelCreatedTime: 200, RechargePriceCNY: "0.9"}, 1), ErrChannelProfitConflict)
			c2New := &ChannelProfitConfig{ChannelId: 2, ChannelCreatedTime: 300, RechargePriceCNY: "0.5"}
			require.NoError(t, SaveChannelProfitConfig(c2New, 0))
			storedC2, err := GetChannelProfitConfig(2)
			require.NoError(t, err)
			require.Equal(t, "0.5", storedC2.RechargePriceCNY)
			require.EqualValues(t, 300, storedC2.ChannelCreatedTime)

			// Orphan cleanup deletes rows for missing or older-generation channels.
			require.NoError(t, db.Create(&ChannelProfitConfig{ChannelId: 99, ChannelCreatedTime: 100, ModelPriceRatios: "{}"}).Error)
			removed, err := DeleteOrphanChannelProfitConfigs()
			require.NoError(t, err)
			require.EqualValues(t, 1, removed)
			listed, err := ListChannelProfitConfigs()
			require.NoError(t, err)
			require.Len(t, listed, 2)
		})
	}
}
