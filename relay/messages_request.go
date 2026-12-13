package relay

import (
	"github.com/QuantumNous/new-api/relay/channel"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	"github.com/QuantumNous/new-api/relaykit/types"
	"github.com/gin-gonic/gin"
)

type messagesRequestFinalizer interface {
	FinalizeMessagesRequest(*relaycommon.RelayInfo, []byte) ([]byte, error)
}

func finalizeMessagesRequest(c *gin.Context, info *relaycommon.RelayInfo, adaptor channel.Adaptor, body []byte) ([]byte, *types.NewAPIError) {
	var err error
	if len(info.ParamOverride) > 0 {
		body, err = relaycommon.ApplyParamOverrideWithRelayInfo(body, info)
		if err != nil {
			return nil, newAPIErrorFromParamOverride(err)
		}
	}
	if finalizer, ok := adaptor.(messagesRequestFinalizer); ok {
		body, err = finalizer.FinalizeMessagesRequest(info, body)
		if err != nil {
			return nil, newConvertRequestFailedError(c, info, err)
		}
	}
	return body, nil
}
