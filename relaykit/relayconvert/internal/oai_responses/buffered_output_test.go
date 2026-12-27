package oairesponses

import (
	"testing"

	"github.com/QuantumNous/new-api/relaykit/dto"
	"github.com/QuantumNous/new-api/relaykit/relayconvert/kitutil"
	"github.com/stretchr/testify/require"
)

func TestBufferedHostedOutputsAndRefusal(t *testing.T) {
	acc := NewResponsesBufferedAccumulator()
	for _, raw := range []string{
		`{"type":"response.output_item.done","output_index":2,"item":{"type":"image_generation_call","id":"img","result":"encoded"}}`,
		`{"type":"response.output_item.added","output_index":1,"item":{"type":"web_search_call","id":"w","status":"in_progress"}}`,
		`{"type":"response.output_item.done","output_index":1,"item":{"type":"web_search_call","id":"w","status":"completed","action":{"query":"term"}}}`,
		`{"type":"response.output_item.done","output_index":2,"item":{"type":"image_generation_call","id":"img","result":"encoded"}}`,
		`{"type":"response.output_text.delta","output_index":0,"delta":"result"}`,
		`{"type":"response.refusal.delta","output_index":3,"delta":"not "}`,
		`{"type":"response.refusal.done","output_index":3,"refusal":"not available"}`,
		`{"type":"response.output_item.done","output_index":4,"item":{"type":"unknown_call","id":"unknown"}}`,
	} {
		var e dto.ResponsesStreamResponse
		require.NoError(t, kitutil.Unmarshal([]byte(raw), &e))
		acc.ProcessEvent(&e)
	}
	resp := &dto.OpenAIResponsesResponse{}
	acc.SupplementResponseOutput(resp)
	acc.SupplementResponseOutput(resp)
	require.Len(t, resp.Output, 4)
	require.Equal(t, "result", resp.Output[0].Content[0].Text)
	require.JSONEq(t, `{"query":"term"}`, string(resp.Output[1].Action))
	require.Equal(t, "encoded", resp.Output[2].Result)
	claude, _, err := ResponsesResponseToClaudeMessagesResponse(resp)
	require.NoError(t, err)
	require.Len(t, claude.Content, 2)
	require.Equal(t, "not available", *claude.Content[1].Text)
	chat, _, err := ResponsesResponseToChatCompletionsResponse(resp, "id")
	require.NoError(t, err)
	encoded, err := kitutil.Marshal(chat.Choices[0].Message)
	require.NoError(t, err)
	require.Contains(t, string(encoded), `"refusal":"not available"`)
	require.Empty(t, chat.Choices[0].Message.ParseToolCalls())
	original := []dto.ResponsesOutput{{Type: "message", ID: "terminal"}}
	resp.Output = original
	acc.SupplementResponseOutput(resp)
	require.Equal(t, original, resp.Output)
}
