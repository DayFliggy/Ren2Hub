package openai

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/relaykit/types"
	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
)

func TestMislabelledChatUsesJSONHandler(t *testing.T) {
	body := `{"id":"r","model":"test","choices":[{"message":{"role":"assistant","content":"answer"}}],"usage":{"prompt_tokens":5,"completion_tokens":2,"total_tokens":7}}`
	c, rec, resp, info := newResponsesChatTestContext(t, body, false)
	info.ChannelType = constant.ChannelTypeOpenAI
	ok, err := DetectJSONResponse(resp)
	require.NoError(t, err)
	require.True(t, ok)
	usage, apiErr := OpenaiHandler(c, info, resp)
	require.Nil(t, apiErr)
	require.Equal(t, 7, usage.TotalTokens)
	require.Equal(t, "answer", gjson.Get(rec.Body.String(), "choices.0.message.content").String())
	require.Equal(t, "application/json", rec.Header().Get("Content-Type"))
	for _, bad := range []string{"", `{"usage":`, `{"error":{"type":"failed","message":"failure"}}`} {
		c, rec, resp, info = newResponsesChatTestContext(t, bad, false)
		usage, apiErr = OaiResponsesToChatBufferedStreamHandler(c, info, resp)
		require.NotNil(t, apiErr)
		require.Nil(t, usage)
		require.Empty(t, rec.Body.String())
	}
	// A true SSE stream still includes the first event, even on a short read.
	sse := "data: {}\n\n"
	resp = httptest.NewRecorder().Result()
	resp.Body = io.NopCloser(strings.NewReader(sse))
	resp.Header.Set("Content-Type", "text/event-stream")
	ok, err = DetectJSONResponse(resp)
	require.NoError(t, err)
	require.False(t, ok)
	data, err := io.ReadAll(resp.Body)
	require.NoError(t, err)
	require.Equal(t, sse, string(data))
	require.Equal(t, http.StatusOK, resp.StatusCode)
}

func TestResponsesBufferedJSONAndRefusal(t *testing.T) {
	for _, tc := range []struct{ name, body, want string }{
		{"mislabelled JSON", " \n" + `{"model":"gpt-test","output":[{"type":"message","role":"assistant","content":[{"type":"output_text","text":"from-json"}]}],"usage":{"input_tokens":7,"output_tokens":4,"total_tokens":11}}`, "from-json"},
		{"SSE refusal", `data: {"type":"response.output_item.done","output_index":0,"item":{"type":"message","id":"r","content":[{"type":"refusal","refusal":"not available"}]}}
data: {"type":"response.completed","response":{"output":[],"usage":{"input_tokens":7,"output_tokens":4,"total_tokens":11}}}
`, "not available"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c, rec, resp, info := newResponsesChatTestContext(t, tc.body, false)
			usage, err := OaiResponsesToChatBufferedStreamHandler(c, info, resp)
			require.Nil(t, err)
			require.Equal(t, 11, usage.TotalTokens)
			require.Contains(t, rec.Body.String(), tc.want)
			require.Contains(t, rec.Header().Get("Content-Type"), "application/json")
		})
	}
}

func TestXAIHostedToolsStayServerSide(t *testing.T) {
	oldTimeout := constant.StreamingTimeout
	constant.StreamingTimeout = 30
	t.Cleanup(func() { constant.StreamingTimeout = oldTimeout })
	const hosted = `{"type":"custom_tool_call","id":"s","call_id":"xs_123","name":"hosted_search","input":"term"}`
	const attachment = `{"type":"custom_tool_call","id":"a","call_id":"as_123","name":"hosted_attachment","input":"doc"}`
	const local = `{"type":"function_call","id":"f","call_id":"xs_keep","name":"local_fn","arguments":"{}"}`
	const custom = `{"type":"custom_tool_call","id":"c","call_id":"call_xs_keep","name":"local_custom","input":"doc"}`
	const final = `{"status":"completed","model":"test","output":[` + hosted + "," + attachment + "," + local + "," + custom + `],"usage":{"input_tokens":5,"output_tokens":2,"total_tokens":7}}`
	for _, mode := range []string{"json", "buffered", "stream"} {
		for _, provider := range []int{constant.ChannelTypeXai, constant.ChannelTypeOpenAI} {
			t.Run(mode+"/"+constant.GetChannelTypeName(provider), func(t *testing.T) {
				body := final
				if mode != "json" {
					body = strings.Join([]string{
						`data: {"type":"response.created","response":{"model":"test"}}`,
						`data: {"type":"response.output_item.added","output_index":0,"item":` + hosted + `}`,
						`data: {"type":"response.custom_tool_call_input.delta","output_index":0,"item_id":"s","delta":"term"}`,
						`data: {"type":"response.output_item.done","output_index":0,"item":` + hosted + `}`,
						`data: {"type":"response.output_item.done","output_index":1,"item":` + attachment + `}`,
						`data: {"type":"response.output_item.done","output_index":2,"item":` + local + `}`,
						`data: {"type":"response.output_item.done","output_index":3,"item":` + custom + `}`,
						`data: {"type":"response.completed","response":` + final + `}`,
						"data: [DONE]", ""}, "\n")
				}
				c, rec, resp, info := newResponsesChatTestContext(t, body, mode == "stream")
				info.ChannelType = provider
				info.RelayFormat = types.RelayFormatClaude
				handler := OaiResponsesToChatHandler
				if mode == "stream" {
					handler = OaiResponsesToChatStreamHandler
				}
				if mode == "buffered" {
					handler = OaiResponsesToChatBufferedStreamHandler
				}
				usage, err := handler(c, info, resp)
				require.Nil(t, err)
				require.Equal(t, 7, usage.TotalTokens)
				got := rec.Body.String()
				require.Contains(t, got, "local_fn")
				require.Contains(t, got, "local_custom")
				for _, name := range []string{"hosted_search", "hosted_attachment"} {
					require.Equal(t, provider != constant.ChannelTypeXai, strings.Contains(got, name))
				}
			})
		}
	}
}
