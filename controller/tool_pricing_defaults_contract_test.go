package controller

import (
	"net/http"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/setting/operation_setting"
	"github.com/stretchr/testify/require"
)

func TestFrontendContractToolPricingDefaults(t *testing.T) {
	engine := contractEngine(1, common.RoleRootUser)
	engine.GET("/api/option/tool_pricing/defaults", GetToolPricingDefaults)
	recorder := contractRequest(t, engine, http.MethodGet, "/api/option/tool_pricing/defaults", nil)
	require.Equal(t, http.StatusOK, recorder.Code, recorder.Body.String())
	body := decodeContractBody(t, recorder)
	require.Equal(t, true, body["success"])
	data := body["data"].(map[string]any)
	require.Equal(t, float64(10), data["web_search"])
	require.Equal(t, float64(25), data["web_search_preview:gpt-4o*"])
	require.Equal(t, len(operation_setting.GetBuiltInToolPrices()), len(data))
	frontendFixture(t, "tool-pricing-defaults.get.json", body)
}
