package service

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	"github.com/QuantumNous/new-api/relaykit/types"
	"github.com/QuantumNous/new-api/setting/model_setting"
	hosttypes "github.com/QuantumNous/new-api/types"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// useTopUpBonusUsageTable adds the hourly table to the shared task-billing
// database, so a missing write is not hidden by a failing one, and isolates
// the cached business day.
func useTopUpBonusUsageTable(t *testing.T) {
	t.Helper()
	require.NoError(t, model.DB.AutoMigrate(&model.TopUpBonusUsageHourly{}, &model.TopUpBonusUsageEvent{}, &model.WalletUsageRecovery{}, &model.SyncUsageReceipt{}, &model.TopUpBonusProgress{}, &model.TopUpBonusConfigVersion{}))
	require.NoError(t, model.DB.Where("1 = 1").Delete(&model.TopUpBonusUsageHourly{}).Error)
	for _, table := range []any{&model.TopUpBonusUsageEvent{}, &model.SyncUsageReceipt{}, &model.TopUpBonusProgress{}, &model.WalletUsageRecovery{}} {
		require.NoError(t, model.DB.Where("1 = 1").Delete(table).Error)
	}
	previousDay := currentTopUpBonusDay.Load()
	ResetTopUpBonusCaches()
	t.Cleanup(func() {
		require.NoError(t, model.DB.Where("1 = 1").Delete(&model.TopUpBonusUsageHourly{}).Error)
		ResetTopUpBonusCaches()
		currentTopUpBonusDay.Store(previousDay)
	})
}

func topUpBonusUsageRows(t *testing.T) []model.TopUpBonusUsageHourly {
	t.Helper()
	_, err := ReconcileTopUpBonusUsage(t.Context())
	require.NoError(t, err)
	var rows []model.TopUpBonusUsageHourly
	require.NoError(t, model.DB.Order("user_id, hour_utc").Find(&rows).Error)
	return rows
}

func taskSubmitInfo(userID, channelID, tokenID, quota int) *relaycommon.RelayInfo {
	return &relaycommon.RelayInfo{
		UserId:          userID,
		TokenId:         tokenID,
		OriginModelName: "test-model",
		ChannelMeta:     &relaycommon.ChannelMeta{ChannelId: channelID},
		TaskRelayInfo:   &relaycommon.TaskRelayInfo{Action: "GENERATE"},
		PriceData:       hosttypes.PriceData{ModelPrice: 0.02, Quota: quota, ChannelRatioInfo: hosttypes.ChannelRatioInfo{ChannelRatio: 1}},
	}
}

// Task billing (tasks and midjourneys) stays out of the top-up bonus window:
// after an earlier synchronous usage S, submission, settlement differences in
// both directions and refunds move used_quota, the wallet and the token as
// before while the hourly table still holds exactly S.
func TestTopUpBonusWindowIgnoresAsyncTaskBilling(t *testing.T) {
	truncate(t)
	useTopUpBonusUsageTable(t)
	ctx := context.Background()
	const userID, tokenID, channelID = 70, 70, 70
	const wallet, tokenRemain = 100_000, 100_000
	seedUser(t, userID, wallet)
	seedToken(t, tokenID, userID, "sk-bonus-async", tokenRemain)
	seedChannel(t, channelID)
	hour := time.Now().Unix() / 3600 * 3600
	const syncUsage = 1234
	synced := model.TopUpBonusUsageHourly{UserID: userID, HourUTC: hour - 3600, Quota: syncUsage}
	require.NoError(t, model.DB.Create(&synced).Error)
	requireOnlySyncUsage := func(step string) {
		t.Helper()
		assert.Equal(t, []model.TopUpBonusUsageHourly{synced}, topUpBonusUsageRows(t), step)
	}

	task := makeTask(userID, channelID, 2000, tokenID, BillingSourceWallet)
	callLogTaskConsumption(t, taskSubmitInfo(userID, channelID, tokenID, 2000), task)
	used, requests := getUserUsageAccounting(t, userID)
	assert.Equal(t, 2000, used, "submission adds used_quota")
	assert.Equal(t, 1, requests, "submission counts one request")
	requireOnlySyncUsage("submission")

	RecalculateTaskQuota(ctx, task, 3000, common.NewMessage("adaptor adjustment"))
	used, requests = getUserUsageAccounting(t, userID)
	assert.Equal(t, 3000, used, "an upward difference adds used_quota")
	assert.Equal(t, wallet-1000, getUserQuota(t, userID), "the wallet pays the upward difference")
	assert.Equal(t, tokenRemain-1000, getTokenRemainQuota(t, tokenID))
	requireOnlySyncUsage("upward difference")

	RecalculateTaskQuota(ctx, task, 2500, common.NewMessage("adaptor adjustment"))
	used, requests = getUserUsageAccounting(t, userID)
	assert.Equal(t, 2500, used, "a downward difference takes used_quota back")
	assert.Equal(t, 1, requests)
	assert.Equal(t, wallet-500, getUserQuota(t, userID))
	requireOnlySyncUsage("downward difference")

	require.NoError(t, model.DB.Create(task).Error)
	assert.True(t, RefundTaskQuota(ctx, task, "task failed"))
	used, requests = getUserUsageAccounting(t, userID)
	assert.Equal(t, 0, used, "the refund takes the settled quota back out of used_quota")
	assert.Equal(t, 1, requests)
	assert.Equal(t, wallet+2000, getUserQuota(t, userID), "the refund returns the settled 2500")
	requireOnlySyncUsage("task refund")

	seedChargedAccounting(t, userID, channelID, 0, 3000, 2)
	mj := &model.Midjourney{UserId: userID, MjId: "mj-bonus-async", Action: "IMAGINE", ChannelId: channelID, Quota: 3000, Progress: "0%"}
	require.NoError(t, mj.Insert())
	assert.True(t, RefundMidjourneyQuota(ctx, mj, "midjourney failed"))
	used, requests = getUserUsageAccounting(t, userID)
	assert.Zero(t, used)
	assert.Equal(t, 2, requests)
	requireOnlySyncUsage("midjourney refund")
}

// A task submitted before midnight and refunded after it leaves the next
// day's personal windows and the site total at the earlier synchronous usage
// S: the submission is not yesterday's usage and the refund is not today's.
func TestTaskRefundedAcrossMidnightLeavesNextDayWindowsEmpty(t *testing.T) {
	truncate(t)
	useTopUpBonusUsageTable(t)
	const userID, tokenID, channelID = 71, 71, 71
	const quota, syncUsage = 200_000, 50
	seedUser(t, userID, 1_000_000)
	seedToken(t, tokenID, userID, "sk-bonus-midnight", 1_000_000)
	seedChannel(t, channelID)
	settings := topUpBonusTestSettings(t, 1, nil)
	now := time.Now()
	day, err := newTopUpBonusDay(settings.Location, now)
	require.NoError(t, err)
	require.NoError(t, model.DB.Create(&model.TopUpBonusUsageHourly{UserID: userID, HourUTC: day.cutoff - 7200, Quota: syncUsage}).Error)

	task := makeTask(userID, channelID, quota, tokenID, BillingSourceWallet)
	callLogTaskConsumption(t, taskSubmitInfo(userID, channelID, tokenID, quota), task)
	_, err = ReconcileTopUpBonusUsage(t.Context())
	require.NoError(t, err)
	// Whatever the submission wrote belongs to the hour before midnight.
	require.NoError(t, model.DB.Model(&model.TopUpBonusUsageHourly{}).Where("user_id = ? AND hour_utc >= ?", userID, day.cutoff).
		Update("hour_utc", day.cutoff-3600).Error)
	require.NoError(t, model.DB.Create(task).Error)
	assert.True(t, RefundTaskQuota(context.Background(), task, "task failed after midnight"))

	result := mustResolve(t, settings, userID, 10_000, now)
	assert.Equal(t, windows(syncUsage, syncUsage, syncUsage), result.Personal)
	sums, err := model.SumTopUpBonusByUser(day.monthStart, day.cutoff)
	require.NoError(t, err)
	assert.Equal(t, []model.TopUpBonusUserQuota{{UserID: userID, Quota: syncUsage}}, sums, "the site total holds only S")
	used, _ := getUserUsageAccounting(t, userID)
	assert.Zero(t, used)
}

// A violation fee is synchronous billing: it enters the bonus window once,
// with the amount it adds to used_quota.
func TestViolationFeeEntersTheTopUpBonusWindow(t *testing.T) {
	truncate(t)
	useTopUpBonusUsageTable(t)
	settings := model_setting.GetGrokSettings()
	previous := *settings
	settings.ViolationDeductionEnabled, settings.ViolationDeductionAmount = true, 0.05
	t.Cleanup(func() { *settings = previous })
	const userID, tokenID, channelID = 72, 72, 72
	seedUser(t, userID, 1_000_000)
	seedToken(t, tokenID, userID, "sk-bonus-violation", 1_000_000)
	seedChannel(t, channelID)
	gin.SetMode(gin.TestMode)
	ctx, _ := gin.CreateTestContext(httptest.NewRecorder())
	ctx.Request = httptest.NewRequest(http.MethodPost, "/v1/chat/completions", nil)
	info := &relaycommon.RelayInfo{UserId: userID, TokenId: tokenID, TokenKey: "sk-bonus-violation", OriginModelName: "grok-test",
		ChannelMeta: &relaycommon.ChannelMeta{ChannelId: channelID}, StartTime: time.Now(),
		PriceData: hosttypes.PriceData{ChannelRatioInfo: hosttypes.ChannelRatioInfo{ChannelRatio: 1}}}
	apiErr := types.NewErrorWithStatusCode(errors.New("blocked"), types.ErrorCodeViolationFeeGrokCSAM, http.StatusBadRequest)

	require.True(t, ChargeViolationFeeIfNeeded(ctx, info, apiErr))

	const fee = 25_000 // 0.05 x 500000 x channel ratio 1
	used, requests := getUserUsageAccounting(t, userID)
	assert.Equal(t, fee, used)
	assert.Equal(t, 1, requests)
	hour := time.Now().Unix() / 3600 * 3600
	assert.Equal(t, []model.TopUpBonusUsageHourly{{UserID: userID, HourUTC: hour, Quota: fee}}, topUpBonusUsageRows(t))
}

func TestTopUpBonusWalletRecovery(t *testing.T) {
	for _, mode := range []string{"normal", "event_failure", "hourly_failure", "commit_ack_lost", "rollback", "retry"} {
		t.Run(mode, func(t *testing.T) {
			setupTokenSettlementDB(t)
			const id = 982
			seedUser(t, id, 1000)
			seedToken(t, id, id, "bonus-wallet", 1000)
			seedChannel(t, id)
			info := &relaycommon.RelayInfo{UserId: id, TokenId: id, TokenKey: "bonus-wallet", ChannelMeta: &relaycommon.ChannelMeta{ChannelId: id}}
			ctx, _ := gin.CreateTestContext(httptest.NewRecorder())
			ctx.Request = httptest.NewRequest("POST", "/v1/chat/completions", nil)
			require.Nil(t, PreConsumeBilling(ctx, 100, info))
			want := 250
			switch mode {
			case "event_failure":
				require.NoError(t, model.DB.Migrator().DropTable(&model.TopUpBonusUsageEvent{}))
			case "hourly_failure":
				require.NoError(t, model.DB.Migrator().DropTable(&model.TopUpBonusUsageHourly{}))
			case "commit_ack_lost":
				hookSettlementCommit(t, nil, loseSettlementAcknowledgement)
			case "rollback", "retry":
				failSettlementTokenWrites(t, false)
				want = 100
			}
			got, _ := settleUsageQuota(ctx, info, nil, 250, true)
			require.Equal(t, want, got)
			require.Equal(t, 1000-want, getUserQuota(t, id))
			require.Equal(t, want, getTokenUsedQuota(t, id))
			if mode == "hourly_failure" {
				_, err := ReconcileTopUpBonusUsage(t.Context())
				require.Error(t, err)
				require.NoError(t, model.DB.AutoMigrate(&model.TopUpBonusUsageHourly{}))
				require.Equal(t, "pending", model.ReadTopUpBonusProgress(0, time.Now().Unix()+1).WindowReason)
			}
			if mode == "event_failure" {
				require.NoError(t, model.DB.AutoMigrate(&model.TopUpBonusUsageEvent{}))
				require.Equal(t, "storage_error", model.ReadTopUpBonusProgress(0, time.Now().Unix()).WindowReason)
			}
			if mode == "normal" {
				require.NoError(t, info.Billing.Settle(250))
			}
			if mode == "commit_ack_lost" {
				var event model.TopUpBonusUsageEvent
				require.NoError(t, model.DB.Take(&event).Error)
				require.Equal(t, "ready", event.State)
				require.EqualValues(t, want, event.Quota)
				return
			}
			ResetTopUpBonusCaches()
			rows := topUpBonusUsageRows(t)
			require.Len(t, rows, 1)
			require.EqualValues(t, want, rows[0].Quota)
			require.Equal(t, rows, topUpBonusUsageRows(t))
			if mode == "retry" {
				require.NoError(t, model.DB.Callback().Update().Remove("fail_settlement_token"))
				for range 2 {
					require.NoError(t, info.Billing.Settle(250))
				}
				require.Equal(t, 750, getUserQuota(t, id))
				require.EqualValues(t, 250, topUpBonusUsageRows(t)[0].Quota)
			}
		})
	}
}

// Exercise real database errors inside the wallet transaction, including the
// PostgreSQL case where a failed statement poisons the transaction until rollback.
func testBonusStorageOutage(t *testing.T) {
	db := model.DB
	user := model.User{Username: "bonus_outage", Quota: 1000, Status: common.UserStatusEnabled}
	require.NoError(t, db.Create(&user).Error)
	t.Cleanup(func() { require.NoError(t, db.Unscoped().Delete(&user).Error) })
	token := model.Token{UserId: user.Id, Key: "bonus-outage-test", RemainQuota: 1000, Status: common.TokenStatusEnabled}
	require.NoError(t, db.Create(&token).Error)
	t.Cleanup(func() { require.NoError(t, db.Unscoped().Delete(&token).Error) })
	previous := currentTopUpBonusDay.Swap(nil)
	t.Cleanup(func() { currentTopUpBonusDay.Store(previous) })
	settings := topUpBonusTestSettings(t, 1, func(c *model.TopUpBonusConfig) {
		c.ExcludedUserIDs = nil
		c.Amount = model.TopUpBonusTableConfig{Mode: model.TopUpBonusModeOn, Tiers: topUpBonusTiers("10:0.02")}
	})
	event := model.NewTopUpBonusUsage("outage", user.Id, 250, time.Unix(topUpBonusTestCutoff-1, 0))
	func() {
		for _, table := range []string{"topup_bonus_usage_events", "wallet_usage_recoveries", "topup_bonus_progress"} {
			require.NoError(t, db.Migrator().RenameTable(table, table+"_offline"))
			defer func() { require.NoError(t, db.Migrator().RenameTable(table+"_offline", table)) }()
		}
		require.NoError(t, model.SettleWalletQuotaWithUsage(user.Id, 250, &model.SettlementToken{ID: token.Id, Key: token.Key}, event))
	}()
	require.NoError(t, db.First(&user, user.Id).Error)
	require.NoError(t, db.First(&token, token.Id).Error)
	require.Equal(t, 750, user.Quota)
	require.Equal(t, 750, token.RemainQuota)
	d := mustResolve(t, settings, user.Id, 1000, topUpBonusTestNow).Decision
	require.Equal(t, "storage_error", d.WindowReason)
	require.EqualValues(t, 30, d.BonusQuota)
	for range 2 {
		rows := topUpBonusUsageRows(t)
		require.Len(t, rows, 1)
		require.EqualValues(t, 250, rows[0].Quota)
	}
	require.Equal(t, "ok", mustResolve(t, settings, user.Id, 1000, topUpBonusTestNow).Decision.WindowStatus)
	for i, h := range []int64{event.HourUTC - 86400, event.HourUTC + 3600} {
		func() {
			for _, table := range []string{"topup_bonus_usage_events", "wallet_usage_recoveries", "topup_bonus_progress", "sync_usage_receipts"} {
				require.NoError(t, db.Migrator().RenameTable(table, table+"_offline"))
				defer func() { require.NoError(t, db.Migrator().RenameTable(table+"_offline", table)) }()
			}
			e := model.NewTopUpBonusUsage(time.Unix(h, 0).String(), user.Id, i+1, time.Unix(h, 0))
			require.NoError(t, model.SettleWalletQuotaWithUsage(user.Id, i+1, &model.SettlementToken{ID: token.Id, Key: token.Key}, e))
		}()
	}
	require.Equal(t, "storage_error", model.ReadTopUpBonusProgress(event.HourUTC-86400, event.HourUTC).WindowReason)
	require.Equal(t, "ok", model.ReadTopUpBonusProgress(event.HourUTC, event.HourUTC+3600).WindowStatus)
	require.NoError(t, db.First(&user, user.Id).Error)
	require.Equal(t, 747, user.Quota)

}

func TestTopUpBonusZeroCommitRecovery(t *testing.T) {
	setupTokenSettlementDB(t)
	const id = 986
	seedUser(t, id, 1000)
	seedToken(t, id, id, "zero-ack", 1000)
	seedChannel(t, id)
	info := &relaycommon.RelayInfo{UserId: id, TokenId: id, TokenKey: "zero-ack", ChannelMeta: &relaycommon.ChannelMeta{ChannelId: id}}
	ctx, _ := gin.CreateTestContext(httptest.NewRecorder())
	ctx.Request = httptest.NewRequest("POST", "/v1/chat/completions", nil)
	require.Nil(t, PreConsumeBilling(ctx, 100, info))
	hookSettlementCommit(t, nil, loseSettlementAcknowledgement)
	settleUsageQuota(ctx, info, nil, 0, false)
	require.Equal(t, 1000, getUserQuota(t, id))
	require.Zero(t, getTokenUsedQuota(t, id))
	var e model.TopUpBonusUsageEvent
	require.NoError(t, model.DB.Take(&e).Error)
	require.Equal(t, "ready", e.State)
	require.Zero(t, e.Quota)
}
