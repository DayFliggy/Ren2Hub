package deepseek

import (
	"errors"
	"strings"

	relaycommon "github.com/QuantumNous/new-api/relay/common"
	"github.com/QuantumNous/new-api/relaykit/types"
	"github.com/tidwall/gjson"
	"github.com/tidwall/sjson"
)

// FinalizeMessagesRequest runs after overrides, only on converted Chat and
// Messages requests. A single space is a wire placeholder, never model output.
func (*Adaptor) FinalizeMessagesRequest(info *relaycommon.RelayInfo, body []byte) ([]byte, error) {
	if info == nil || !officialEndpoint(info) {
		return body, nil
	}
	claude := info.RelayFormat == types.RelayFormatClaude
	effort := "reasoning_effort"
	if claude {
		effort = "output_config.effort"
	}
	switch gjson.GetBytes(body, "thinking.type").String() {
	case "disabled":
		return body, nil
	case "enabled", "adaptive":
	default:
		if gjson.GetBytes(body, effort).String() == "none" {
			return body, nil
		}
	}
	if !gjson.ValidBytes(body) {
		return nil, errors.New("invalid DeepSeek messages JSON")
	}
	messages := gjson.GetBytes(body, "messages")
	if !messages.IsArray() {
		return body, nil
	}
	// Rewrite individual messages, then splice the array once. Large tool
	// results and numeric arguments never pass through a float64 conversion.
	items := messages.Array()
	raw := make([]string, len(items))
	changed := false
	for i, msg := range items {
		raw[i] = msg.Raw
		if msg.Get("role").String() != "assistant" {
			continue
		}
		var err error
		if claude {
			raw[i], err = replayClaudeToolStep(msg)
		} else if calls := msg.Get("tool_calls"); calls.IsArray() && calls.Get("0").Exists() {
			reasoning := msg.Get("reasoning_content")
			if reasoning.Type == gjson.Null || (reasoning.Type == gjson.String && reasoning.Str == "") {
				value := msg.Get("reasoning")
				text := " "
				if value.Type == gjson.String && value.Str != "" {
					text = value.Str
				}
				raw[i], err = sjson.Set(msg.Raw, "reasoning_content", text)
			}
		}
		if err != nil {
			return nil, err
		}
		changed = changed || raw[i] != msg.Raw
	}
	if !changed {
		return body, nil
	}
	return sjson.SetRawBytes(body, "messages", []byte("["+strings.Join(raw, ",")+"]"))
}

func replayClaudeToolStep(msg gjson.Result) (string, error) {
	content := msg.Get("content")
	if !content.IsArray() {
		return msg.Raw, nil
	}
	hasTool := false
	for _, block := range content.Array() {
		switch block.Get("type").String() {
		case "thinking", "redacted_thinking":
			return msg.Raw, nil
		case "tool_use":
			hasTool = true
		}
	}
	if !hasTool {
		return msg.Raw, nil
	}
	return sjson.SetRaw(msg.Raw, "content", `[{"type":"thinking","thinking":" "},`+content.Raw[1:])
}
