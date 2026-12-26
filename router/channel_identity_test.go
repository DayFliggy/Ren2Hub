package router

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/service/authz"
	"github.com/stretchr/testify/require"
)

func TestChannelIdentityRoutesAuthz(t *testing.T) {
	engine, db := setupDashboardSystemStatusRouter(t)
	master := common.IsMasterNode
	common.IsMasterNode = true
	t.Cleanup(func() { common.IsMasterNode = master })
	require.NoError(t, db.AutoMigrate(&model.Channel{}, &model.ChannelIdentity{}, &model.UpstreamAccount{}, &model.UpstreamAccountIdentity{}, &model.UpstreamChannelBinding{}, &model.CasbinRule{}, &model.AuthzRole{}))
	require.NoError(t, authz.Init(db))

	root, rootSession := createSystemStatusSession(t, db, 92201, "ci-root", common.RoleRootUser)
	_, adminSession := createSystemStatusSession(t, db, 92202, "ci-admin", common.RoleAdminUser)
	_, userSession := createSystemStatusSession(t, db, 92203, "ci-user", common.RoleCommonUser)
	readOnlyAdmin, readOnlySession := createSystemStatusSession(t, db, 92204, "ci-ro-admin", common.RoleAdminUser)
	require.NoError(t, authz.SetUserPermissions(readOnlyAdmin.Id, authz.PermissionsMap{
		"channel": {"read": true, "write": false},
	}))

	readPAT := "nap_channel-identity-read-only"
	pat := model.UserAccessToken{UserId: root.Id, Name: "ci-read", TokenHash: model.AccessTokenFingerprint(readPAT), ExpiresAt: time.Now().Add(time.Hour).Unix()}
	require.NoError(t, pat.SetScopes([]string{"channel:read"}))
	require.NoError(t, db.Create(&pat).Error)

	ch := model.Channel{Key: "sk-ci-test", Name: "Internal Raw Name", Models: "gpt-5", Status: common.ChannelStatusEnabled, CreatedTime: 1800000100}
	require.NoError(t, db.Create(&ch).Error)

	call := func(method, path, token, body string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(method, "/api/admin/channel-identities"+path, strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		if token != "" {
			req.Header.Set("Authorization", "Bearer "+token)
		}
		w := httptest.NewRecorder()
		engine.ServeHTTP(w, req)
		return w
	}

	// Unauthenticated & normal user rejected.
	require.Equal(t, http.StatusUnauthorized, call(http.MethodGet, "", "", "").Code)
	require.Equal(t, http.StatusForbidden, call(http.MethodGet, "", userSession, "").Code)
	require.Equal(t, http.StatusForbidden, call(http.MethodPut, "/1", userSession, `{"animal_key":"red_fox"}`).Code)

	// Read-only admin and channel:read PAT can list, cannot mutate.
	require.Equal(t, http.StatusOK, call(http.MethodGet, "", readOnlySession, "").Code)
	require.Equal(t, http.StatusOK, call(http.MethodGet, "", readPAT, "").Code)
	require.Equal(t, http.StatusForbidden, call(http.MethodPut, "/1", readOnlySession, `{"animal_key":"red_fox"}`).Code)
	require.Equal(t, http.StatusForbidden, call(http.MethodPut, "/1", readPAT, `{"animal_key":"red_fox"}`).Code)
	require.Equal(t, http.StatusForbidden, call(http.MethodDelete, "/1", readOnlySession, "").Code)

	// Default admin (has channel:write) and root can update and reset.
	w := call(http.MethodPut, "/1", adminSession, `{"animal_key":"peregrine","display_name":"游隼快线"}`)
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	w = call(http.MethodDelete, "/1", rootSession, "")
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
}
