package controller

import (
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/QuantumNous/new-api/relaykit/types"
	"github.com/QuantumNous/new-api/setting/model_setting"
	"github.com/QuantumNous/new-api/setting/operation_setting"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// The native Responses path accepts vendor overrides. Chat and Messages retain
// the upstream item charges and only fill in missing reported requests.
func TestResponsesSearchBillingAcrossFormats(t *testing.T) {
	settings := model_setting.GetGlobalSettings()
	old := settings.ChatCompletionsToResponsesPolicy
	settings.ChatCompletionsToResponsesPolicy = model_setting.ChatCompletionsToResponsesPolicy{Enabled: true, AllChannels: true, ModelPatterns: []string{"^ws-billing$"}}
	t.Cleanup(func() { settings.ChatCompletionsToResponsesPolicy = old })
	const tool = "web_search_preview"
	operation_setting.SetToolPriceForTest(tool, 1)
	t.Cleanup(func() { operation_setting.DeleteToolPriceForTest(tool) })
	const search = `{"type":"web_search_call","id":"s","status":"completed","action":{"type":"search"}}`
	const opened = `{"type":"web_search_call","id":"p","status":"completed","action":{"type":"open_page"}}`
	for _, format := range []types.RelayFormat{types.RelayFormatOpenAIResponses, types.RelayFormatOpenAI, types.RelayFormatClaude} {
		for _, transport := range []string{"json", "sse", "buffered-sse"} {
			if transport == "buffered-sse" && format == types.RelayFormatOpenAIResponses {
				continue // Only conversion buffers upstream events into a JSON reply.
			}
			for _, tc := range []struct {
				name, items, reported string
				direct, converted     int
			}{
				{"reported zero", search, "0", 1000, 1500},
				{"open page", opened, "", 1000, 1500},
				{"reported two", "", "2", 2000, 2000},
				{"one missing", search, "2", 2000, 2000},
				{"already counted", search, "1", 1500, 1500},
				{"fewer than items", search + "," + opened, "1", 1500, 2000},
				{"invalid count", search, "2.5", 1500, 1500},
			} {
				t.Run(fmt.Sprintf("%s/%s/%s", format, transport, tc.name), func(t *testing.T) {
					f := newResponsesWSBillingTest(t, `tier("tokens",p*2+c*20)`, nil)
					const path = "/v1/responses"
					fields := `"output":[` + tc.items + `]`
					if tc.reported != "" {
						fields += `,"tool_usage":{"web_search":{"num_requests":` + tc.reported + `}}`
					}
					raw := `{"id":"r","status":"completed",` + fields + `,"usage":{"input_tokens":1000}}`
					if transport != "json" {
						var events []string
						if strings.HasPrefix(tc.items, search) {
							// The terminal output repeats the same search ID.
							events = append(events, `{"type":"response.output_item.done","output_index":0,"item":`+search+"}")
						}
						events = append(events, `{"type":"response.completed","response":`+raw+"}")
						require.Equal(t, http.StatusOK, f.relayTextEvents(t, format, transport == "sse", path, events).Code)
					} else {
						f.httpUpstream = func(w http.ResponseWriter, r *http.Request) {
							assert.Equal(t, path, r.URL.Path)
							w.Header().Set("Content-Type", "application/json")
							_, _ = io.WriteString(w, raw)
						}
						require.Equal(t, http.StatusOK, f.relayText(t, format, false).Code)
					}
					want := tc.converted
					if format == types.RelayFormatOpenAIResponses {
						want = tc.direct
					}
					assertResponsesWSAccounting(t, f, []int{want})
				})
			}
		}
	}
}
