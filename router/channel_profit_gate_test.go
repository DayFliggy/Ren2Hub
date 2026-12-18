package router

import (
	"errors"
	"fmt"
	"net/http"
	"testing"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/service"
	"github.com/QuantumNous/new-api/setting/operation_setting"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

func TestChannelUpdatePreservesConcurrentRoutingFields(t *testing.T) {
	for _, field := range []string{"channel_ratio", "max_concurrency"} {
		t.Run(field, func(t *testing.T) {
			engine, db, root, _, channel := channelSecurityFixture(t)
			oldMutation, oldPublish := model.ChannelRoutingMutating, model.ChannelRoutingChanged
			model.ChannelRoutingChanged = nil
			t.Cleanup(func() {
				model.ChannelRoutingMutating, model.ChannelRoutingChanged = oldMutation, oldPublish
			})
			model.ChannelRoutingMutating = func(ids []int) func() {
				require.Equal(t, []int{channel.Id}, ids)
				if field == "channel_ratio" {
					changed, err := model.UpdateChannelRatioFromUpstreamSyncLocked(channel.Id, channel.CreatedTime, func(*model.Channel) error { return nil }, "1.35")
					require.NoError(t, err)
					require.True(t, changed)
				} else {
					require.NoError(t, db.Model(&model.Channel{}).Where("id = ?", channel.Id).Update("max_concurrency", 7).Error)
				}
				return func() {}
			}

			response := channelSecurityRequest(t, engine, root, http.MethodPut, "/api/channel/", fmt.Sprintf(`{"id":%d,"name":"renamed"}`, channel.Id))
			require.Equal(t, http.StatusOK, response.Code, response.Body.String())
			var saved model.Channel
			require.NoError(t, db.First(&saved, channel.Id).Error)
			require.Equal(t, "renamed", saved.Name)
			if field == "channel_ratio" {
				require.Equal(t, "1.35", saved.ChannelRatio)
			} else {
				require.Equal(t, 7, saved.MaxConcurrency)
			}
		})
	}
}

func configureChannelProfitGate(t *testing.T, db *gorm.DB, channel model.Channel) {
	t.Helper()
	require.NoError(t, db.AutoMigrate(
		&model.AuditLog{}, &model.ChannelUpstreamRatio{}, &model.UpstreamAccount{},
		&model.UpstreamChannelBinding{}, &model.TopUpBonusConfigVersion{},
		&model.ProfitControlConfigVersion{}, &model.ChannelProfitConfig{},
	))
	previousPrice := operation_setting.Price
	operation_setting.Price = 1
	t.Cleanup(func() {
		operation_setting.Price = previousPrice
		model.ResetProfitControlSettingsCache()
		model.ResetTopUpBonusSettingsCache()
		service.ResetProfitControlCacheForTest()
	})
	model.ResetProfitControlSettingsCache()
	model.ResetTopUpBonusSettingsCache()
	service.ResetProfitControlCacheForTest()
	config := model.DefaultProfitControlConfig()
	config.Enabled = true
	config.EnforceMode = model.ProfitEnforceExclude
	config.TargetMarginPercent = "30"
	config.BufferPercent = "5"
	config.DefaultRechargePriceCNY = "1"
	encoded, err := common.Marshal(config)
	require.NoError(t, err)
	_, err = model.SaveProfitControlConfig(encoded, 0, 1, time.Now())
	require.NoError(t, err)
	require.NoError(t, model.SaveChannelUpstreamRatio(&model.ChannelUpstreamRatio{
		ChannelId: channel.Id, ChannelCreatedTime: channel.CreatedTime,
		Source: model.UpstreamRatioSourceNewAPI, Mode: model.UpstreamRatioModeManual,
		Status: model.UpstreamRatioStatusOK, Ratio: "0.5",
		CredentialFP: model.UpstreamRatioFingerprint(&channel),
		FreshUntil:   time.Now().Add(time.Hour).Unix(),
	}, 0, nil))
	service.InvalidateProfitControlCache()
}

func TestChannelRatioUpdateEnforcesProfitFloorAtServer(t *testing.T) {
	engine, db, root, _, channel := channelSecurityFixture(t)
	configureChannelProfitGate(t, db, channel)
	body := fmt.Sprintf(`{"id":%d,"channel_ratio":"0.7"}`, channel.Id)

	unauthorized := channelSecurityRequest(t, engine, "nap_channel_security_write", http.MethodPut, "/api/channel/", body)
	require.Equal(t, http.StatusOK, unauthorized.Code)
	require.NotContains(t, unauthorized.Body.String(), `"success":true`)
	var saved model.Channel
	require.NoError(t, db.First(&saved, channel.Id).Error)
	require.Equal(t, "1", saved.ChannelRatio)

	blocked := channelSecurityRequest(t, engine, root, http.MethodPut, "/api/channel/", body)
	require.Equal(t, http.StatusConflict, blocked.Code, blocked.Body.String())
	require.Contains(t, blocked.Body.String(), `"code":"MARGIN_BELOW_FLOOR"`)
	require.NoError(t, db.First(&saved, channel.Id).Error)
	require.Equal(t, "1", saved.ChannelRatio)

	confirmed := channelSecurityRequest(t, engine, root, http.MethodPut, "/api/channel/?force=1", body)
	require.Equal(t, http.StatusOK, confirmed.Code, confirmed.Body.String())
	require.Contains(t, confirmed.Body.String(), `"success":true`)
	require.NoError(t, db.First(&saved, channel.Id).Error)
	require.Equal(t, "0.7", saved.ChannelRatio)
	var audits []model.AuditLog
	require.NoError(t, db.Where("action = ?", "channel.update").Find(&audits).Error)
	require.Len(t, audits, 1)
	require.NotNil(t, audits[0].Other.Op)
	encodedParams, err := common.Marshal(audits[0].Other.Op.Params)
	require.NoError(t, err)
	var auditParams struct {
		Force bool `json:"force"`
	}
	require.NoError(t, common.Unmarshal(encodedParams, &auditParams))
	require.True(t, auditParams.Force)
}

func TestChannelRatioUpdateFailsClosedWhenProfitInputsCannotBeRead(t *testing.T) {
	engine, db, root, _, channel := channelSecurityFixture(t)
	configureChannelProfitGate(t, db, channel)
	const callback = "channel_profit_gate:fail_upstream_ratio_read"
	require.NoError(t, db.Callback().Query().Before("gorm:query").Register(callback, func(tx *gorm.DB) {
		if tx.Statement.Table == "channel_upstream_ratios" {
			tx.AddError(fmt.Errorf("synthetic profit input read failure"))
		}
	}))
	t.Cleanup(func() { _ = db.Callback().Query().Remove(callback) })
	response := channelSecurityRequest(t, engine, root, http.MethodPut, "/api/channel/", fmt.Sprintf(`{"id":%d,"channel_ratio":"0.7"}`, channel.Id))
	require.Equal(t, http.StatusServiceUnavailable, response.Code, response.Body.String())
	require.Contains(t, response.Body.String(), `"code":"profit_control_unavailable"`)
	require.NotContains(t, response.Body.String(), "synthetic profit input read failure")
	var saved model.Channel
	require.NoError(t, db.First(&saved, channel.Id).Error)
	require.Equal(t, "1", saved.ChannelRatio)
}

func TestChannelUpdateReportsPartialCredentialCommit(t *testing.T) {
	engine, db, root, _, channel := channelSecurityFixture(t)
	const callback = "channel_profit_gate:fail_ability_rebuild"
	require.NoError(t, db.Callback().Delete().Before("gorm:delete").Register(callback, func(tx *gorm.DB) {
		if tx.Statement.Schema != nil && tx.Statement.Schema.Name == "Ability" {
			tx.AddError(errors.New("synthetic ability rebuild failure"))
		}
	}))
	t.Cleanup(func() { _ = db.Callback().Delete().Remove(callback) })
	response := channelSecurityRequest(t, engine, root, http.MethodPut, "/api/channel/", fmt.Sprintf(`{"id":%d,"name":"must-not-save","key":"replacement-key"}`, channel.Id))
	require.Equal(t, http.StatusInternalServerError, response.Code, response.Body.String())
	require.Contains(t, response.Body.String(), `"code":"CHANNEL_UPDATE_PARTIAL"`)
	require.Contains(t, response.Body.String(), `"updated":false`)
	require.Contains(t, response.Body.String(), `"credential_updated":true`)
	require.NotContains(t, response.Body.String(), "synthetic ability rebuild failure")
	channelSecurityContract(t, "update_partial_failure", response)
	var saved model.Channel
	require.NoError(t, db.First(&saved, channel.Id).Error)
	require.Equal(t, "replacement-key", saved.Key)
	require.Equal(t, channel.Name, saved.Name, "the rolled-back channel edit must remain unchanged")
	var audit model.AuditLog
	require.NoError(t, db.Where("action = ?", "channel.update").First(&audit).Error)
	require.NotNil(t, audit.Other.Op)
	encodedParams, err := common.Marshal(audit.Other.Op.Params)
	require.NoError(t, err)
	var auditParams struct {
		ChangedFields []string `json:"changed_fields"`
	}
	require.NoError(t, common.Unmarshal(encodedParams, &auditParams))
	require.Equal(t, []string{"key"}, auditParams.ChangedFields)
}

func TestChannelUpdateReportsRoutingPublicationFailureAfterCommit(t *testing.T) {
	engine, db, root, _, channel := channelSecurityFixture(t)
	previous := model.ChannelRoutingChanged
	model.ChannelRoutingChanged = func(int) error { return errors.New("synthetic route publication failure") }
	t.Cleanup(func() { model.ChannelRoutingChanged = previous })
	response := channelSecurityRequest(t, engine, root, http.MethodPut, "/api/channel/", fmt.Sprintf(`{"id":%d,"name":"saved-before-publication-failure"}`, channel.Id))
	require.Equal(t, http.StatusInternalServerError, response.Code, response.Body.String())
	require.Contains(t, response.Body.String(), `"code":"CHANNEL_UPDATE_PUBLICATION_FAILED"`)
	require.Contains(t, response.Body.String(), `"updated":true`)
	require.NotContains(t, response.Body.String(), "synthetic route publication failure")
	channelSecurityContract(t, "update_publication_failure", response)
	var saved model.Channel
	require.NoError(t, db.First(&saved, channel.Id).Error)
	require.Equal(t, "saved-before-publication-failure", saved.Name)
}
