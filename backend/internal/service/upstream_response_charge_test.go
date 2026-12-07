package service

import (
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

func TestForkResponseChargeObservationWithoutObserver(t *testing.T) {
	// Some forwarding paths have no optional observation context. Cost/model
	// declarations must still pass through without interrupting the response.
	var observer *upstreamResponseModelObserver
	t.Run("openai", func(t *testing.T) {
		require.NotPanics(t, func() {
			observer.ObserveOpenAI([]byte(`{"response":{"model":"m","usage":{"cost":0.01}}}`), "response.completed")
		})
	})
	t.Run("anthropic", func(t *testing.T) {
		require.NotPanics(t, func() {
			observer.ObserveAnthropic([]byte(`{"message":{"model":"m","usage":{"actual_cost":0.02}}}`))
		})
	})
	t.Run("gemini", func(t *testing.T) {
		require.NotPanics(t, func() {
			observer.ObserveGemini([]byte(`{"modelVersion":"m","usageMetadata":{"costUsd":0.03}}`))
		})
	})
	require.Nil(t, observer.Charge())
}

func TestForkResponseChargeObserversAndAttemptReset(t *testing.T) {
	context := &gin.Context{}
	observer := beginUpstreamResponseModelObservation(context)
	observeOpenAISSEBody(observer, "data: {\"model\":\"m\",\"choices\":[]}\n\ndata: {\"usage\":{\"cost\":0.125}}\n\ndata: [DONE]\n\n")
	require.Equal(t, "0.125", observedUpstreamResponseCharge(context).Amount, "model-free final usage is still observed")
	beginUpstreamResponseModelObservation(context)
	require.Nil(t, observedUpstreamResponseCharge(context), "a retry cannot reuse the prior attempt's charge")
	observer = upstreamResponseModelObserverFromContext(context)
	observer.ObserveAnthropic([]byte(`{"type":"message_delta","usage":{"actual_cost":"0.02"}}`))
	require.Equal(t, "0.02", observer.Charge().Amount)
	observer = beginUpstreamResponseModelObservation(context)
	observer.ObserveGemini([]byte(`{"response":{"usageMetadata":{"costUsd":0.03}}}`))
	require.Equal(t, "0.03", observer.Charge().Amount)
	require.Nil(t, observedUpstreamResponseCharge(nil))
}

func TestForkResponseChargeCaptureDoesNotChangeBilling(t *testing.T) {
	account := &Account{ID: 7, Type: "apikey"}
	charge := &ForkUpstreamCharge{Amount: "0", Source: "usage.cost"}
	claude := &ForwardResult{ForkUpstreamCharge: charge, Usage: ClaudeUsage{InputTokens: 5}}
	openai := &OpenAIForwardResult{ForkUpstreamCharge: charge, Usage: OpenAIUsage{InputTokens: 5}}
	first := captureClaudeUpstreamUsage(&recordUsageCoreInput{Account: account, Result: claude})
	second := captureOpenAIUpstreamUsage(&OpenAIRecordUsageInput{Account: account, Result: openai})
	require.Equal(t, charge, first.ResponseCharge)
	require.Equal(t, charge, second.ResponseCharge)
	charge.Amount = "9"
	require.Equal(t, "0", first.ResponseCharge.Amount, "immutable usage snapshot")
	require.Equal(t, 5, claude.Usage.InputTokens)
	require.Equal(t, 5, openai.Usage.InputTokens)
}
