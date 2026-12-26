package service

import (
	"context"
	"fmt"
	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/model"
	"github.com/gin-gonic/gin"
	"github.com/glebarez/sqlite"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
	"net/http/httptest"
	"testing"
)

func setupRouteTest(t *testing.T) *gorm.DB {
	return setupRouteDatabase(t, false)
}

func setupCatalogRouteTest(t *testing.T) *gorm.DB {
	return setupRouteDatabase(t, true)
}

func setupRouteDatabase(t *testing.T, nativeOptions bool) *gorm.DB {
	t.Helper()
	previous, cache, redis, manager := model.DB, common.MemoryCacheEnabled, common.RedisEnabled, gatewayConcurrency
	var db *gorm.DB
	if nativeOptions {
		// Native option queries use dialect columns initialized by InitDB.
		master, sqlitePath := common.IsMasterNode, common.SQLitePath
		mainType, logType := common.MainDatabaseType(), common.LogDatabaseType()
		common.IsMasterNode = false
		common.SQLitePath = t.TempDir() + "/catalog.db"
		t.Setenv("SQL_DSN", "")
		t.Setenv("LOG_SQL_DSN", "")
		t.Cleanup(func() {
			common.IsMasterNode, common.SQLitePath = master, sqlitePath
			common.SetDatabaseTypes(mainType, logType)
		})
		require.NoError(t, model.InitDB())
		db = model.DB
	} else {
		var err error
		db, err = gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
		require.NoError(t, err)
	}
	sqlDB, err := db.DB()
	require.NoError(t, err)
	sqlDB.SetMaxOpenConns(1)
	require.NoError(t, db.AutoMigrate(&model.ProfitControlConfigVersion{}, &model.Channel{}, &model.Ability{}, &model.SystemTask{}, &model.Token{}, &model.TokenRouteProfile{}, &model.TokenRouteEntry{}))
	require.NoError(t, db.AutoMigrate(&model.ChannelIdentity{}, &model.UpstreamAccount{}, &model.UpstreamAccountIdentity{}, &model.UpstreamChannelBinding{}))
	require.NoError(t, db.Create(&model.Token{Id: 7, UserId: 17, Key: "route-fixture"}).Error)
	model.DB = db
	common.MemoryCacheEnabled = false
	common.RedisEnabled = false
	gatewayConcurrency = NewConcurrencyManager()
	t.Cleanup(func() {
		model.DB = previous
		common.MemoryCacheEnabled = cache
		common.RedisEnabled = redis
		gatewayConcurrency = manager
		require.NoError(t, sqlDB.Close())
	})
	return db
}
func createRouteChannel(t *testing.T, db *gorm.DB, id int, name string) {
	t.Helper()
	c := model.Channel{Id: id, Type: constant.ChannelTypeOpenAI, Key: fmt.Sprint("test-", id), Name: fmt.Sprint("channel-", id), Models: name, Status: common.ChannelStatusEnabled, Weight: common.GetPointer(uint(100))}
	require.NoError(t, db.Create(&c).Error)
	require.NoError(t, c.AddAbilities(nil))
}
func routeTestContext(t *testing.T) *gin.Context {
	t.Helper()
	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	c.Request = httptest.NewRequest("POST", "/v1/chat/completions", nil)
	c.Set("token_id", 7)
	c.Set("id", 17)
	c.Set(common.RequestIdKey, common.NewRequestId())
	t.Cleanup(func() { ReleaseRouteChannel(c) })
	return c
}

// resetRouteObservations isolates the process-wide observation store.
func resetRouteObservations(t *testing.T) {
	t.Helper()
	s := &routeObservations
	clearIndex := func() {
		s.breakerOpenUntil.Range(func(k, _ any) bool {
			s.breakerOpenUntil.Delete(k)
			return true
		})
		s.cooldownUntil.Range(func(k, _ any) bool {
			s.cooldownUntil.Delete(k)
			return true
		})
		s.pendingMutations.Range(func(k, _ any) bool {
			s.pendingMutations.Delete(k)
			return true
		})
		s.pendingPublish.Range(func(k, _ any) bool {
			s.pendingPublish.Delete(k)
			return true
		})
	}
	rows, breakers, cooldowns, changed, floor, last := s.rows, s.breakers, s.cooldowns, s.changed, s.staleFloor, s.lastPrune
	savedBreakers := map[routeBreakerKey]int64{}
	s.breakerOpenUntil.Range(func(k, v any) bool {
		savedBreakers[k.(routeBreakerKey)] = v.(int64)
		return true
	})
	savedCooldowns := map[int]int64{}
	s.cooldownUntil.Range(func(k, v any) bool {
		savedCooldowns[k.(int)] = v.(int64)
		return true
	})
	savedVersion := s.configVersion.Load()
	s.rows = map[routeObservationKey]RouteObservationSnapshot{}
	s.breakers = map[routeBreakerKey]routeBreakerState{}
	s.cooldowns = map[int]routeCooldown{}
	s.changed = map[int]uint64{}
	s.staleFloor = 0
	clearIndex()
	s.configVersion.Store(0)
	t.Cleanup(func() {
		s.rows, s.breakers, s.cooldowns, s.changed, s.staleFloor, s.lastPrune = rows, breakers, cooldowns, changed, floor, last
		clearIndex()
		for k, v := range savedBreakers {
			s.breakerOpenUntil.Store(k, v)
		}
		for k, v := range savedCooldowns {
			s.cooldownUntil.Store(k, v)
		}
		s.configVersion.Store(savedVersion)
	})
}
func saveRouteTest(t *testing.T, entries ...int) {
	t.Helper()
	r := model.TokenRouting{TokenRouteProfile: model.TokenRouteProfile{SelectedOnly: true, Mode: model.TokenRouteOrdered}}
	allowed := map[int]bool{}
	for _, id := range entries {
		r.Entries = append(r.Entries, model.TokenRouteEntry{ChannelID: id, Enabled: true})
		allowed[id] = true
	}
	_, err := model.SaveTokenRouting(context.Background(), 17, 7, r, allowed)
	require.NoError(t, err)
}

func seedSelectedRoute(t *testing.T, mode string, entries ...model.TokenRouteEntry) {
	t.Helper()
	var profile model.TokenRouteProfile
	require.NoError(t, common.Unmarshal([]byte(fmt.Sprintf(`{"token_id":7,"mode":%q,"selected_only":true,"version":1}`, mode)), &profile))
	require.NoError(t, model.DB.Create(&profile).Error)
	for i, entry := range entries {
		entry.TokenID, entry.Position = 7, i
		require.NoError(t, model.DB.Create(&entry).Error)
	}
}
