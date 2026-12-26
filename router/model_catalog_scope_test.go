package router

import (
	"net/http"
	"net/http/httptest"
	"strconv"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/service"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

// A model catalog filtered by token_id shows that Key's model limits and
// routing, the same projection as /api/token/:id/routing/channels. A scoped
// personal access token therefore needs routing:read for it, like that route;
// profile:read alone still reads the unfiltered catalog, and a browser session
// is unchanged.
func TestModelCatalogForAKeyRequiresRoutingReadScope(t *testing.T) {
	setupRelayRouterTestDB(t)
	db := model.DB
	require.NoError(t, db.AutoMigrate(&model.UserSession{}, &model.UserAccessToken{}, &model.AuditLog{}))
	require.NoError(t, db.AutoMigrate(&model.ChannelIdentity{}, &model.UpstreamAccount{}, &model.UpstreamAccountIdentity{}, &model.UpstreamChannelBinding{}))
	previousSecret := common.SessionSecret
	common.SessionSecret = "catalog-scope-test-secret"
	t.Cleanup(func() { common.SessionSecret = previousSecret })
	engine := gin.New()
	SetApiRouter(engine)
	user, session := createSystemStatusSession(t, db, 91201, "catalog-scope", common.RoleCommonUser)
	key := model.Token{UserId: user.Id, Key: "catalogscopekey", Name: "limited", Status: common.TokenStatusEnabled, ExpiredTime: -1, ModelLimitsEnabled: true, ModelLimits: "private-model"}
	require.NoError(t, db.Create(&key).Error)
	channel := model.Channel{Type: 1, Key: "provider-key", Name: "catalog-channel", Status: common.ChannelStatusEnabled, Models: "private-model,other-model", ChannelRatio: "1"}
	require.NoError(t, db.Create(&channel).Error)
	require.NoError(t, channel.AddAbilities(nil))
	pat := func(scopes ...string) string {
		suffix, err := common.GenerateRandomCharsKey(43)
		require.NoError(t, err)
		raw := model.AccessTokenPrefix + suffix
		token := &model.UserAccessToken{Name: "catalog", TokenHash: model.AccessTokenFingerprint(raw), TokenHint: model.AccessTokenHint(raw)}
		require.NoError(t, token.SetScopes(scopes))
		require.NoError(t, model.CreateUserAccessToken(user.Id, token, service.AccessTokenMaxPerUser))
		return raw
	}
	catalog := func(bearer, query string) *httptest.ResponseRecorder {
		request := httptest.NewRequest(http.MethodGet, "/api/user/model-catalog"+query, nil)
		request.Header.Set("Authorization", "Bearer "+bearer)
		response := httptest.NewRecorder()
		engine.ServeHTTP(response, request)
		return response
	}
	forKey := "?token_id=" + strconv.Itoa(key.Id)
	profileOnly := pat("profile:read")
	withRouting := pat("profile:read", "routing:read")

	denied := catalog(profileOnly, forKey)
	require.Equal(t, http.StatusForbidden, denied.Code, denied.Body.String())
	require.Contains(t, denied.Body.String(), `"code":"ACCESS_TOKEN_SCOPE_DENIED"`)
	require.NotContains(t, denied.Body.String(), "private-model")
	for name, response := range map[string]*httptest.ResponseRecorder{
		"profile and routing scopes": catalog(withRouting, forKey),
		"browser session":            catalog(session, forKey),
		"profile scope without key":  catalog(profileOnly, ""),
	} {
		require.Equal(t, http.StatusOK, response.Code, name+": "+response.Body.String())
		require.Contains(t, response.Body.String(), `"success":true`, name)
	}
}

func TestModelSquareUsageRouteRequiresAdminAndLogReadScope(t *testing.T) {
	setupRelayRouterTestDB(t)
	db := model.DB
	require.NoError(t, db.AutoMigrate(&model.UserSession{}, &model.UserAccessToken{}, &model.AuditLog{}, &model.Model{}, &model.Vendor{}, &model.QuotaData{}))
	previousSecret := common.SessionSecret
	previousDataExport := common.DataExportEnabled
	common.SessionSecret = "square-usage-scope-secret"
	common.DataExportEnabled = false
	t.Cleanup(func() {
		common.SessionSecret = previousSecret
		common.DataExportEnabled = previousDataExport
		model.InvalidatePricingCache()
	})
	engine := gin.New()
	SetApiRouter(engine)
	commonUser, commonSession := createSystemStatusSession(t, db, 91211, "square-user", common.RoleCommonUser)
	adminUser, adminSession := createSystemStatusSession(t, db, 91212, "square-admin", common.RoleAdminUser)
	_ = commonUser
	pat := func(userID int, scopes ...string) string {
		suffix, err := common.GenerateRandomCharsKey(43)
		require.NoError(t, err)
		raw := model.AccessTokenPrefix + suffix
		token := &model.UserAccessToken{Name: "square", TokenHash: model.AccessTokenFingerprint(raw), TokenHint: model.AccessTokenHint(raw)}
		require.NoError(t, token.SetScopes(scopes))
		require.NoError(t, model.CreateUserAccessToken(userID, token, service.AccessTokenMaxPerUser))
		return raw
	}
	call := func(bearer, query string) *httptest.ResponseRecorder {
		request := httptest.NewRequest(http.MethodGet, "/api/models/square_usage"+query, nil)
		request.Header.Set("Authorization", "Bearer "+bearer)
		response := httptest.NewRecorder()
		engine.ServeHTTP(response, request)
		return response
	}

	userDenied := call(commonSession, "?days=7")
	require.Equal(t, http.StatusForbidden, userDenied.Code, userDenied.Body.String())

	modelReadOnly := pat(adminUser.Id, "model:read")
	scopeDenied := call(modelReadOnly, "?days=7")
	require.Equal(t, http.StatusForbidden, scopeDenied.Code, scopeDenied.Body.String())
	require.Contains(t, scopeDenied.Body.String(), `"code":"ACCESS_TOKEN_SCOPE_DENIED"`)

	withLogRead := pat(adminUser.Id, "log:read")
	for name, response := range map[string]*httptest.ResponseRecorder{
		"admin browser session": call(adminSession, "?days=7"),
		"admin log:read PAT":    call(withLogRead, "?days=7"),
	} {
		require.Equal(t, http.StatusOK, response.Code, name+": "+response.Body.String())
		require.Contains(t, response.Body.String(), `"success":true`, name)
	}

	badDays := call(adminSession, "?days=9")
	require.Equal(t, http.StatusBadRequest, badDays.Code, badDays.Body.String())
}
