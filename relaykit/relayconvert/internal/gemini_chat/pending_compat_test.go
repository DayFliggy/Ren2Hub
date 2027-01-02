//go:build pending_upstream

package geminichat

import (
	"encoding/json"
	"github.com/QuantumNous/new-api/relaykit/dto"
	"github.com/stretchr/testify/require"
	"testing"
)

func TestPendingGeminiJSONSchema(t *testing.T) {
	var req dto.GeminiChatRequest
	require.NoError(t, json.Unmarshal([]byte(`{"contents":[{"role":"user","parts":[{"text":"hello"}]}],"tools":[{"functionDeclarations":[{"name":"lookup","parametersJsonSchema":{"type":"object","properties":{"city":{"type":"string"}}}}]}]}`), &req))
	got, err := GeminiGenerateContentRequestToOpenAIChat(t.Context(), &req, nil)
	require.NoError(t, err)
	require.Len(t, got.Tools, 1)
	require.JSONEq(t, `{"type":"object","properties":{"city":{"type":"string"}}}`, string(got.Tools[0].Function.Parameters))
}
