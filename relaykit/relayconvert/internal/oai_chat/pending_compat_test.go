//go:build pending_upstream

package oaichat

import (
	"encoding/json"
	"github.com/QuantumNous/new-api/relaykit/dto"
	"github.com/stretchr/testify/require"
	"testing"
)

func TestPendingToolStrict(t *testing.T) {
	for _, strict := range []*bool{nil, new(true), new(false)} {
		req := &dto.GeneralOpenAIRequest{Model: "test", Messages: []dto.Message{{Role: "user", Content: "hello"}}, Tools: []dto.ToolCallRequest{{Type: "function", Function: dto.FunctionRequest{Name: "lookup", Parameters: []byte(`{"type":"object"}`), Strict: strict}}}}
		got, err := ChatCompletionsRequestToResponsesRequest(t.Context(), nil, req)
		require.NoError(t, err)
		var tools []map[string]any
		require.NoError(t, json.Unmarshal(got.Tools, &tools))
		require.Len(t, tools, 1)
		if strict == nil {
			require.NotContains(t, tools[0], "strict")
		} else {
			if tools[0]["strict"] != *strict {
				t.Errorf("expected explicit strict=%t, got %v", *strict, tools[0]["strict"])
			}
		}
	}
}
