package router

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/stretchr/testify/require"
)

func TestToolPricingDefaultsIsRootOnly(t *testing.T) {
	engine, db := setupDashboardSystemStatusRouter(t)
	request := func(token string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodGet, "/api/option/tool_pricing/defaults", nil)
		if token != "" {
			req.Header.Set("Authorization", "Bearer "+token)
		}
		response := httptest.NewRecorder()
		engine.ServeHTTP(response, req)
		return response
	}

	require.Equal(t, http.StatusUnauthorized, request("").Code)
	_, userToken := createSystemStatusSession(t, db, 92001, "tool-price-user", common.RoleCommonUser)
	require.Equal(t, http.StatusForbidden, request(userToken).Code)
	_, rootToken := createSystemStatusSession(t, db, 92002, "tool-price-root", common.RoleRootUser)
	root := request(rootToken)
	require.Equal(t, http.StatusOK, root.Code, root.Body.String())
	require.Contains(t, root.Body.String(), `"web_search":10`)
}
