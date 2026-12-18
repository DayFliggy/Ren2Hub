package router

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/i18n"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/pkg/jsplugin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestEarlyNativeErrorInProductionPluginRouter(t *testing.T) {
	setupRelayRouterTestDB(t)
	require.NoError(t, i18n.Init())
	plugin, err := jsplugin.CompilePlugin(`export const meta = {apiVersion: 1, key: "early-router", name: "Early", version: "1.0.0", author: {name: "Test"}, models: ["early"], fetchMode: "per_task", earlyNativeError: true, routes: [{method: "POST", path: "/early/submit", type: "submit", decode: "decode", render: "render"}]};
export function buildSubmitRequest() { return {url: "https://example.com"}; }
export function parseSubmitResponse() { return {taskId: "one"}; }
export function buildQueryRequest() { return {url: "https://example.com"}; }
export function parseTaskResult() { return {status: "SUCCESS"}; }
export const native = {decode() { throw new Error("decode must not run"); }, render(_ctx, task) { return task; }, error(_ctx, error) { return {vendor: "early-router", code: error.code, status: error.httpStatus}; }};`, jsplugin.Options{})
	require.NoError(t, err)
	activeUser := model.User{Username: "early-router-active", AffCode: "early-router-active", Status: common.UserStatusEnabled, Quota: 100}
	require.NoError(t, model.DB.Create(&activeUser).Error)
	bannedUser := model.User{Username: "early-router-banned", AffCode: "early-router-banned", Status: common.UserStatusDisabled, Quota: 100}
	require.NoError(t, model.DB.Create(&bannedUser).Error)
	deletedUser := model.User{Username: "early-router-deleted", AffCode: "early-router-deleted", Status: common.UserStatusEnabled, Quota: 100}
	require.NoError(t, model.DB.Create(&deletedUser).Error)
	for _, token := range []model.Token{
		{UserId: activeUser.Id, Key: "earlyactive", Status: common.TokenStatusEnabled, ExpiredTime: -1, UnlimitedQuota: true},
		{UserId: bannedUser.Id, Key: "earlybanned", Status: common.TokenStatusEnabled, ExpiredTime: -1, UnlimitedQuota: true},
		{UserId: deletedUser.Id, Key: "earlydeleted", Status: common.TokenStatusEnabled, ExpiredTime: -1, UnlimitedQuota: true},
	} {
		require.NoError(t, model.DB.Create(&token).Error)
	}
	require.NoError(t, model.DB.Delete(&deletedUser).Error)

	outer, registry := newPluginRouterTest(t, []*jsplugin.LoadedPlugin{plugin}, productionPluginRouteHandlers)
	outer.NoRoute((&pluginRouteDispatcher{registry: registry}).dispatch)
	for _, tc := range []struct {
		name                      string
		auth                      string
		status                    int
		code                      string
		wantSpecificChannelHeader bool
	}{
		{name: "missing token", status: http.StatusUnauthorized, code: "authentication_error"},
		{name: "banned user", auth: "Bearer sk-earlybanned", status: http.StatusForbidden, code: "permission_denied"},
		{name: "deleted user", auth: "Bearer sk-earlydeleted", status: http.StatusUnauthorized, code: "authentication_error"},
		{name: "regular user specific channel", auth: "Bearer sk-earlyactive-1", status: http.StatusForbidden, code: "permission_denied", wantSpecificChannelHeader: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			recorder := httptest.NewRecorder()
			request := httptest.NewRequest(http.MethodPost, "/early/submit", strings.NewReader(`{}`))
			request.RemoteAddr = "192.0.2.10:1234"
			if tc.auth != "" {
				request.Header.Set("Authorization", tc.auth)
			}
			outer.ServeHTTP(recorder, request)

			assert.Equal(t, tc.status, recorder.Code)
			assert.JSONEq(t, fmt.Sprintf(`{"vendor":"early-router","code":%q,"status":%d}`, tc.code, tc.status), recorder.Body.String())
			assert.NotContains(t, recorder.Body.String(), "new_api_error")
			assert.NotContains(t, recorder.Body.String(), "decode must not run")
			if tc.wantSpecificChannelHeader {
				assert.Equal(t, "701e3ae1dc3f7975556d354e0675168d004891c8", recorder.Header().Get("specific_channel_version"))
			}
		})
	}
}
