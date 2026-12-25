package openai

import (
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	"github.com/QuantumNous/new-api/relaykit/dto"
	"github.com/QuantumNous/new-api/service"
)

// ConvertedWebSearchUsage supplements the upstream Chat/Messages item count.
// The caller still has the original relay mode here. Native Responses uses
// its own action filter and vendor overrides, including an explicit zero.
func ConvertedWebSearchUsage(info *relaycommon.RelayInfo) func([]byte) map[string]int {
	key := info.WebSearchToolKey()
	read := responsesWebSearchUsage(key)
	inferred := key == dto.BuildInToolWebSearchPreview && service.InfersSearchPreview(info.RelayMode, info.GetBillingModelName())
	return func(raw []byte) map[string]int {
		usage := read(raw)
		n := usage[key]
		if inferred {
			// Settlement adds this invocation after restoring the original mode.
			n = min(n, relaycommon.MaxBillableToolCallCount) - 1
		}
		if n <= 0 {
			return nil
		}
		if info.ResponsesUsageInfo != nil {
			if item := info.BuiltInTools[key]; item != nil && item.CallCount >= n {
				return nil
			}
		}
		// ApplyVendorToolUsage replaces the existing count, so return the total.
		usage[key] = n
		return usage
	}
}
