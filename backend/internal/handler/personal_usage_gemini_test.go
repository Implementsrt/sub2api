//go:build unit

package handler

import (
	"net/http"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

func TestGeminiPersonalUsagePreservesAntigravityLabels(t *testing.T) {
	upstream := &boundRetryUpstream{}
	env := newBoundRetryEnv(t, upstream)
	const session = "aaaaaaaa-bbbb-cccc-dddd-eeeeeeeeeeee"
	const thread = "11111111-2222-3333-4444-555555555555"
	rec := env.serve(http.MethodPost, "/v1beta/models/gemini-2.5-pro:generateContent",
		`{"labels":{"cascade_id":"`+thread+`","root_cascade_id":"`+session+`","parent_cascade_id":"`+session+`","subagent_type":"task","request_id":"per-call-id"},"cachedContent":"cachedContents/abc","contents":[{"role":"user","parts":[{"text":"hi"}]}]}`,
		gin.Params{{Key: "modelAction", Value: "/gemini-2.5-pro:generateContent"}}, env.h.GeminiV1BetaModels)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	require.Eventually(t, func() bool { return len(env.usage.totals()) == 1 }, time.Second, 10*time.Millisecond)
	log := env.usage.first()
	require.NotNil(t, log.SessionID)
	require.Equal(t, thread, *log.SessionID)
	require.NotNil(t, log.ForkIdentity, "native Gemini must preserve explicit execution identity before request rewriting")
	require.Equal(t, thread, log.ForkIdentity.ThreadID)
	require.Equal(t, "task", log.ForkIdentity.Subagent)
	require.Equal(t, "antigravity_labels_v1", log.ForkIdentity.Source)
}
