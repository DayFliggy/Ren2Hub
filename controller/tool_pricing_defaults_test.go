package controller

import (
	"net/http"
	"testing"

	"github.com/QuantumNous/new-api/setting/operation_setting"
	"github.com/stretchr/testify/require"
)

func TestGetToolPricingDefaultsReturnsBuiltInPrices(t *testing.T) {
	var response struct {
		Success bool               `json:"success"`
		Data    map[string]float64 `json:"data"`
	}
	recorder := modelManagementRequest(t, GetToolPricingDefaults, http.MethodGet, "/api/option/tool_pricing/defaults", nil, &response)
	require.Equal(t, http.StatusOK, recorder.Code, recorder.Body.String())
	require.True(t, response.Success)
	require.Equal(t, 10.0, response.Data["web_search"])
	require.Equal(t, 25.0, response.Data["web_search_preview:gpt-4o*"])
	require.True(t, operation_setting.IsBuiltInToolPriceKey("web_search"))

	// The response is a copy of the seed, so a caller cannot mutate the billing
	// fallback by retaining the decoded map.
	response.Data["web_search"] = 0
	var second struct {
		Data map[string]float64 `json:"data"`
	}
	modelManagementRequest(t, GetToolPricingDefaults, http.MethodGet, "/api/option/tool_pricing/defaults", nil, &second)
	require.Equal(t, 10.0, second.Data["web_search"])
}
