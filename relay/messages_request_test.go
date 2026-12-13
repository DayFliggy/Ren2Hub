package relay

import (
	"testing"

	"github.com/QuantumNous/new-api/constant"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	"github.com/QuantumNous/new-api/relaykit/types"
	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
)

func TestDeepSeekEgressReplay(t *testing.T) {
	body := []byte(`{"messages":[{"role":"assistant","tool_calls":[{"id":"a"}],"reasoning":"prior"}]}`)
	info := &relaycommon.RelayInfo{ChannelMeta: &relaycommon.ChannelMeta{ChannelBaseUrl: "https://api.deepseek.com"}, RelayFormat: types.RelayFormatOpenAI}
	adaptor := GetAdaptor(constant.APITypeDeepSeek)
	got, err := finalizeMessagesRequest(nil, info, adaptor, body)
	require.Nil(t, err)
	require.Equal(t, "prior", gjson.GetBytes(got, "messages.0.reasoning_content").String())
	info.ParamOverride = map[string]any{"thinking": map[string]any{"type": "disabled"}}
	got, err = finalizeMessagesRequest(nil, info, adaptor, body)
	require.Nil(t, err)
	require.Equal(t, "disabled", gjson.GetBytes(got, "thinking.type").String())
	require.False(t, gjson.GetBytes(got, "messages.0.reasoning_content").Exists())
}
