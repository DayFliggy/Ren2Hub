package openai

import (
	"testing"

	relaycommon "github.com/QuantumNous/new-api/relay/common"
	relayconstant "github.com/QuantumNous/new-api/relay/constant"
	"github.com/QuantumNous/new-api/relaykit/dto"
	"github.com/stretchr/testify/require"
)

func TestConvertedWebSearchUsage(t *testing.T) {
	const key = dto.BuildInToolWebSearchPreview
	info := &relaycommon.RelayInfo{
		RelayMode:        relayconstant.RelayModeChatCompletions,
		BillingModelName: "gpt-4o-search-preview",
	}
	info.VendorToolUsage = ConvertedWebSearchUsage(info)
	info.RelayMode = relayconstant.RelayModeResponses
	apply := func(count string) {
		info.ApplyVendorToolUsage([]byte(`{"tool_usage":{"web_search":{"num_requests":` + count + `}}}`))
	}
	// The model already contributes one search during settlement.
	apply("1")
	require.Nil(t, info.ResponsesUsageInfo)
	info.CountBillableToolCall(dto.BuildInCallWebSearchCall, "")
	apply("2")
	require.Equal(t, 1, info.BuiltInTools[key].CallCount)
	apply("3")
	require.Equal(t, 2, info.BuiltInTools[key].CallCount)
	apply("3")
	apply("0")
	require.Equal(t, 2, info.BuiltInTools[key].CallCount)
	apply("1e30")
	require.Equal(t, relaycommon.MaxBillableToolCallCount-1, info.BuiltInTools[key].CallCount)
}
