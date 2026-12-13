package openai

import (
	"bufio"
	"io"
	"net/http"
	"slices"
	"strings"

	"github.com/QuantumNous/new-api/constant"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	"github.com/QuantumNous/new-api/relaykit/dto"
)

// DetectJSONResponse is only used when a non-streaming caller received an
// event-stream header. The regular JSON handler still validates the whole body.
func DetectJSONResponse(resp *http.Response) (bool, error) {
	if resp == nil || resp.Body == nil {
		return false, io.ErrUnexpectedEOF
	}
	reader := bufio.NewReader(resp.Body)
	resp.Body = struct {
		io.Reader
		io.Closer
	}{reader, resp.Body}
	for {
		b, err := reader.ReadByte()
		if err != nil {
			return false, err
		}
		switch b {
		case ' ', '\t', '\r', '\n':
			continue
		}
		if err := reader.UnreadByte(); err != nil {
			return false, err
		}
		if b != '{' {
			return false, nil
		}
		if resp.Header == nil {
			resp.Header = make(http.Header)
		}
		resp.Header.Set("Content-Type", "application/json")
		return true, nil
	}
}

// xAI executes search calls itself. Keep the original response available
// for accounting; suppress these calls only at the client conversion boundary.
func xaiSearch(item dto.ResponsesOutput) bool {
	return item.Type == "custom_tool_call" && (strings.HasPrefix(item.CallId, "xs_") || strings.HasPrefix(item.CallId, "as_"))
}

func filterHostedSearch(info *relaycommon.RelayInfo, resp *dto.OpenAIResponsesResponse) {
	if info.ChannelMeta != nil && info.ChannelType == constant.ChannelTypeXai && resp != nil {
		resp.Output = slices.DeleteFunc(resp.Output, xaiSearch)
	}
}

type hostedSearchStream struct {
	ids     map[string]bool
	indexes map[int]bool
}

func (s *hostedSearchStream) skip(info *relaycommon.RelayInfo, event *dto.ResponsesStreamResponse) bool {
	if info.ChannelMeta == nil || info.ChannelType != constant.ChannelTypeXai {
		return false
	}
	filterHostedSearch(info, event.Response)
	if event.Item != nil {
		if !xaiSearch(*event.Item) {
			return false
		}
		if s.ids == nil {
			s.ids = make(map[string]bool)
			s.indexes = make(map[int]bool)
		}
		if event.Item.ID != "" {
			s.ids[event.Item.ID] = true
		}
		if event.OutputIndex != nil {
			s.indexes[*event.OutputIndex] = true
		}
		return true
	}
	switch event.Type {
	case "response.custom_tool_call_input.delta", "response.custom_tool_call_input.done":
		return s.ids[event.ItemID] || (event.OutputIndex != nil && s.indexes[*event.OutputIndex])
	}
	return false
}
