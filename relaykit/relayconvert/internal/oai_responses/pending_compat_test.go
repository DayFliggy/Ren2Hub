//go:build pending_upstream

package oairesponses

import (
	"encoding/json"
	"github.com/QuantumNous/new-api/relaykit/dto"
	"github.com/stretchr/testify/require"
	"testing"
)

func TestPendingTerminalRefusal(t *testing.T) {
	var event dto.ResponsesStreamResponse
	require.NoError(t, json.Unmarshal([]byte(`{"type":"response.completed","response":{"status":"completed","output":[{"type":"message","role":"assistant","content":[{"type":"refusal","refusal":"declined-test"}]}]}}`), &event))
	state := NewResponsesToChatStreamState("test", false)
	chunks, err := ResponsesStreamEventToChatChunks(&event, state)
	require.NoError(t, err)
	raw, err := json.Marshal(append(chunks, FinalizeResponsesToChatStream(state)...))
	require.NoError(t, err)
	require.Contains(t, string(raw), `"refusal":"declined-test"`)
}
