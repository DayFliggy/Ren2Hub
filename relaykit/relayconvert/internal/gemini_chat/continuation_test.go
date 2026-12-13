package geminichat

import (
	"encoding/json"
	"testing"

	"github.com/QuantumNous/new-api/relaykit/dto"
	"github.com/QuantumNous/new-api/relaykit/types"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestDedicatedFinishChunk(t *testing.T) {
	for reason, want := range map[string]string{"STOP": types.FinishReasonToolCalls, "CONTINUATION": types.FinishReasonLength} {
		t.Run(reason, func(t *testing.T) {
			state := NewGeminiToChatStreamState("test", 1)
			frame := &dto.GeminiChatResponse{Candidates: []dto.GeminiChatCandidate{{
				Content:      dto.GeminiChatContent{Role: "model", Parts: []dto.GeminiPart{{FunctionCall: &dto.FunctionCall{FunctionName: "lookup"}}}},
				FinishReason: &reason,
			}}}
			chunks, err := state.ConvertChunk(frame, "model", nil)
			require.NoError(t, err)
			require.Len(t, chunks, 2)
			require.Len(t, chunks[0].Choices[0].Delta.ToolCalls, 1)
			assert.Nil(t, chunks[0].Choices[0].FinishReason)
			assert.Empty(t, chunks[1].Choices[0].Delta.ToolCalls)
			assert.Equal(t, &want, chunks[1].Choices[0].FinishReason)
			repeated, err := state.ConvertChunk(frame, "model", nil)
			require.NoError(t, err)
			assert.Empty(t, repeated)
			last, err := state.Finalize("model")
			require.NoError(t, err)
			assert.Empty(t, last)
		})
	}
}

func TestContinuationMapsToLengthInStreamAndResponse(t *testing.T) {
	finish := "CONTINUATION"
	response := &dto.GeminiChatResponse{Candidates: []dto.GeminiChatCandidate{{
		Content:      dto.GeminiChatContent{Role: "model", Parts: []dto.GeminiPart{{Text: "partial"}}},
		FinishReason: &finish, ContinuationToken: json.RawMessage(`{"opaque":"next"}`),
	}}}
	nonstream := ResponseGeminiChat2OpenAI("test", 1, response)
	require.Len(t, nonstream.Choices, 1)
	assert.Equal(t, types.FinishReasonLength, nonstream.Choices[0].FinishReason)
	stream, stopped := StreamResponseGeminiChat2OpenAI(response)
	require.False(t, stopped, "CONTINUATION must retain its explicit length finish reason")
	require.Len(t, stream.Choices, 1)
	require.NotNil(t, stream.Choices[0].FinishReason)
	assert.Equal(t, types.FinishReasonLength, *stream.Choices[0].FinishReason)
	assert.JSONEq(t, `{"opaque":"next"}`, string(response.Candidates[0].ContinuationToken))
}
