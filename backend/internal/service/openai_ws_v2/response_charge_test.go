package openai_ws_v2

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func TestForkResponseChargeStaysWithWebSocketTurn(t *testing.T) {
	state := &relayState{requestModel: "m"}
	start := time.Now()
	observe := func(body string) observedUpstreamEvent {
		return observeUpstreamMessage(state, []byte(body), start, time.Now, nil)
	}
	observe(`{"type":"response.created","response":{"id":"one","model":"m","usage":{"cost":0.1}}}`)
	completed := observe(`{"type":"response.completed","response":{"id":"one","usage":{"cost":0.2,"input_tokens":1}}}`)
	var turn RelayTurnResult
	emitTurnComplete(func(value RelayTurnResult) { turn = value }, state, completed)
	require.Equal(t, "0.2", turn.ResponseCharge.Amount)
	observe(`{"type":"response.created","response":{"id":"two","model":"m"}}`)
	second := observe(`{"type":"response.completed","response":{"id":"two","usage":{"input_tokens":1}}}`)
	emitTurnComplete(func(value RelayTurnResult) { turn = value }, state, second)
	require.Nil(t, turn.ResponseCharge)
	var result RelayResult
	enrichResult(&result, state, time.Second)
	require.Nil(t, result.ResponseCharge, "connection fallback cannot leak the previous turn's charge")
}
