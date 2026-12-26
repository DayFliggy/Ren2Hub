package controller

import (
	"net/http"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/model"
	"github.com/stretchr/testify/require"
)

func TestFrontendContractChannelIdentities(t *testing.T) {
	setupTaskPluginBindChannelTest(t)
	require.NoError(t, model.DB.AutoMigrate(&model.Channel{}, &model.ChannelIdentity{}, &model.UpstreamAccount{}, &model.UpstreamAccountIdentity{}, &model.UpstreamChannelBinding{}))
	ch1 := model.Channel{Id: 9, Name: "Claude 生产专线", Type: constant.ChannelTypeNewAPI, Status: common.ChannelStatusEnabled, Key: "sk-hidden-9", Models: "claude-sonnet-4-5", CreatedTime: 1799999900}
	ch2 := model.Channel{Id: 12, Name: "VIP 备用通道", Type: constant.ChannelTypeSub2API, Status: common.ChannelStatusAutoDisabled, Key: "sk-hidden-12", Models: "gpt-5", CreatedTime: 1799999950}
	require.NoError(t, model.DB.Create(&ch1).Error)
	require.NoError(t, model.DB.Create(&ch2).Error)
	account := model.UpstreamAccount{ID: 4, Name: "account", Platform: "newapi"}
	require.NoError(t, model.CreateUpstreamAccount(&account))
	require.NoError(t, model.DB.Create(&model.UpstreamAccountIdentity{
		AccountID:            account.ID,
		AccountCredentialUID: account.CredentialUID,
		AnimalKey:            "snow_leopard",
		DisplayName:          "雪豹专线",
		DisplayNameEn:        "Snow Leopard Prime",
		UpdatedAt:            1800000100,
	}).Error)
	require.NoError(t, model.DB.Create(&model.UpstreamChannelBinding{
		ID:                 1,
		AccountID:          4,
		RemoteKeyID:        14,
		ChannelID:          ch1.Id,
		ChannelCreatedTime: ch1.CreatedTime,
		ChannelFP:          "fixture-fp",
		RemoteStatus:       "active",
		RatioSyncFactor:    "1.25",
	}).Error)

	engine := contractEngine(1, common.RoleRootUser)
	engine.GET("/api/admin/channel-identities", ListChannelIdentities)
	engine.PUT("/api/admin/channel-identities/:channel_id", UpdateChannelIdentity)
	engine.DELETE("/api/admin/channel-identities/:channel_id", ResetChannelIdentity)

	w := contractRequest(t, engine, http.MethodGet, "/api/admin/channel-identities", nil)
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	require.NotContains(t, w.Body.String(), "sk-hidden")
	body := decodeContractBody(t, w)
	require.Equal(t, true, body["success"])
	items := body["data"].(map[string]any)["items"].([]any)
	require.Equal(t, "upstream", items[0].(map[string]any)["source"])
	require.Equal(t, "snow_leopard", items[0].(map[string]any)["animal_key"])
	require.Equal(t, "default", items[1].(map[string]any)["source"])
	require.Equal(t, "", items[1].(map[string]any)["custom_display_name"])
	frontendFixture(t, "channel-identities.get.json", body)

	// Verify update & reset round-trip.
	w = contractRequest(t, engine, http.MethodPut, "/api/admin/channel-identities/12", []byte(`{"animal_key":"red_fox","display_name":"赤狐节点","display_name_en":"Red Fox Node"}`))
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	putBody := decodeContractBody(t, w)
	putData := putBody["data"].(map[string]any)
	require.Equal(t, "red_fox", putData["animal_key"])
	require.Equal(t, "赤狐节点", putData["display_name"])
	require.Equal(t, "赤狐节点", putData["custom_display_name"])
	require.Equal(t, "Red Fox Node", putData["custom_display_name_en"])
	require.Equal(t, true, putData["customized"])

	// Invalid species returns 400 with stable business code.
	w = contractRequest(t, engine, http.MethodPut, "/api/admin/channel-identities/12", []byte(`{"animal_key":"dragon"}`))
	require.Equal(t, http.StatusBadRequest, w.Code)
	require.Contains(t, w.Body.String(), "invalid_animal_key")

	// Reset restores default deterministic identity.
	w = contractRequest(t, engine, http.MethodDelete, "/api/admin/channel-identities/12", nil)
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	delBody := decodeContractBody(t, w)
	delData := delBody["data"].(map[string]any)
	require.Equal(t, false, delData["customized"])
	require.Equal(t, model.DefaultChannelIdentity(12).AnimalKey, delData["animal_key"])

	for _, method := range []string{http.MethodPut, http.MethodDelete} {
		w = contractRequest(t, engine, method, "/api/admin/channel-identities/9", []byte(`{"animal_key":"orca"}`))
		require.Equal(t, http.StatusConflict, w.Code)
		require.Contains(t, w.Body.String(), "channel_identity_managed_by_upstream")
	}
}
