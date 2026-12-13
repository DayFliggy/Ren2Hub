package deepseek

import (
	"testing"

	relaycommon "github.com/QuantumNous/new-api/relay/common"
	"github.com/QuantumNous/new-api/relaykit/types"
	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
)

func TestDeepSeekToolHistoryReplay(t *testing.T) {
	finalizer := &Adaptor{}
	for _, tc := range []struct {
		name, body, path, preserved string
	}{
		{"chat", `{"messages":[{"role":"assistant","tool_calls":[{"id":"call"}]},{"role":"assistant","tool_calls":[{}],"reasoning_content":"kept"},{"role":"assistant","content":"plain"}],"n":9007199254740993}`, "messages.0.reasoning_content", "messages.1.reasoning_content"},
		{"claude", `{"messages":[{"role":"assistant","content":[{"type":"tool_use","id":"call","input":{"n":9007199254740993}}]},{"role":"assistant","content":[{"type":"thinking","thinking":"kept"},{"type":"tool_use"}]},{"role":"assistant","content":"plain"},{"role":"assistant","content":[{"type":"redacted_thinking"},{"type":"tool_use"}]}]}`, "messages.0.content.0.thinking", "messages.1.content.0.thinking"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			info := &relaycommon.RelayInfo{ChannelMeta: &relaycommon.ChannelMeta{ChannelBaseUrl: "https://api.deepseek.com:443"}, RelayFormat: types.RelayFormatOpenAI}
			if tc.name == "claude" {
				info.RelayFormat = types.RelayFormatClaude
			}
			got, err := finalizer.FinalizeMessagesRequest(info, []byte(tc.body))
			require.NoError(t, err)
			require.Equal(t, " ", gjson.GetBytes(got, tc.path).String())
			require.Equal(t, "kept", gjson.GetBytes(got, tc.preserved).String())
			require.Contains(t, string(got), "9007199254740993")
			require.Equal(t, gjson.Get(tc.body, "messages.2").Raw, gjson.GetBytes(got, "messages.2").Raw)
			require.Equal(t, gjson.Get(tc.body, "messages.3").Raw, gjson.GetBytes(got, "messages.3").Raw)
			again, err := finalizer.FinalizeMessagesRequest(info, got)
			require.NoError(t, err)
			require.Equal(t, got, again)
			for _, prefix := range []string{`"thinking":{"type":"disabled"},`, `"reasoning_effort":"none","output_config":{"effort":"none"},`} {
				body := []byte("{" + prefix + tc.body[1:])
				unchanged, err := finalizer.FinalizeMessagesRequest(info, body)
				require.NoError(t, err)
				require.Equal(t, body, unchanged)
			}
			info.ChannelBaseUrl = "https://api.deepseek.com.example.org"
			unchanged, err := finalizer.FinalizeMessagesRequest(info, []byte(tc.body))
			require.NoError(t, err)
			require.Equal(t, tc.body, string(unchanged))
		})
	}
}
