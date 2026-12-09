package service

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
)

func TestGeminiForwardNative_NormalizesToolArrayLimitsForAIStudio(t *testing.T) {
	upstream := &geminiCompatHTTPUpstreamStub{
		response: &http.Response{
			StatusCode: http.StatusOK,
			Header:     http.Header{"Content-Type": {"text/event-stream"}},
			Body: io.NopCloser(strings.NewReader(
				"data: {\"candidates\":[{\"content\":{\"role\":\"model\",\"parts\":[{\"text\":\"hello\"}]},\"finishReason\":\"STOP\"}]}\n\n",
			)),
		},
	}
	svc := &GeminiMessagesCompatService{httpUpstream: upstream, cfg: &config.Config{}}
	account := &Account{
		Platform: PlatformGemini,
		Type:     AccountTypeAPIKey,
		Credentials: map[string]any{
			"base_url": "https://relay.example.com",
			"api_key":  "test-key",
		},
	}
	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	c.Request = httptest.NewRequest(http.MethodPost, "/v1beta/models/gemini-4-hydrogen:streamGenerateContent", nil)
	body := []byte(`{
		"contents": [{"role":"user","parts":[{"text":"hello"}]}],
		"tools": [{"functionDeclarations": [{
			"name": "plan",
			"parameters": {"type":"OBJECT","properties":{"steps":{
				"type":"ARRAY","minItems":"0","maxItems":"25","items":{"type":"STRING"}
			}}}
		}]}]
	}`)

	_, err := svc.ForwardNative(context.Background(), c, account, "gemini-4-hydrogen", "streamGenerateContent", true, body)
	require.NoError(t, err)
	require.Equal(t, 1, upstream.calls)
	require.Equal(t, "relay.example.com", upstream.lastReq.URL.Host)
	forwarded, err := upstream.lastReq.GetBody()
	require.NoError(t, err)
	defer forwarded.Close()
	payload, err := io.ReadAll(forwarded)
	require.NoError(t, err)
	steps := gjson.GetBytes(payload, "tools.0.functionDeclarations.0.parameters.properties.steps")
	require.JSONEq(t, `{"type":"ARRAY","minItems":0,"maxItems":25,"items":{"type":"STRING"}}`, steps.Raw)
}

func TestNormalizeGeminiNativeToolArrayLimits(t *testing.T) {
	body := []byte(`{
		"tools": [{"function_declarations": [{
			"parameters": {"properties":{
				"maxItems":{"type":"STRING","default":{"maxItems":"untouched"}},
				"steps":{"type":"ARRAY","min_items":"-1","max_items":"9223372036854775807","items":{
					"anyOf":[
						{"type":"ARRAY","minItems":1.0,"maxItems":2e1},
						{"type":"ARRAY","minItems":null,"maxItems":"2.5"},
						{"type":"ARRAY","maxItems":"9223372036854775808"}
					]
				}}
			}}
		},{
			"parametersJsonSchema":{"type":"array","maxItems":10}
		}]}],
		"generationConfig": {"responseSchema":{"type":"ARRAY","maxItems":"10"}}
	}`)

	normalized := normalizeGeminiNativeToolArrayLimits(body)
	declarations := gjson.GetBytes(normalized, "tools.0.function_declarations")
	steps := declarations.Get("0.parameters.properties.steps")
	require.Equal(t, "9223372036854775807", steps.Get("max_items").Raw)
	require.False(t, steps.Get("min_items").Exists())
	require.JSONEq(t, `[
		{"type":"ARRAY","minItems":1,"maxItems":20},
		{"type":"ARRAY"},
		{"type":"ARRAY"}
	]`, steps.Get("items.anyOf").Raw)
	require.Equal(t, "untouched", declarations.Get("0.parameters.properties.maxItems.default.maxItems").String())
	require.JSONEq(t, `{"type":"array","maxItems":10}`, declarations.Get("1.parametersJsonSchema").Raw)
	require.Equal(t, `"10"`, gjson.GetBytes(normalized, "generationConfig.responseSchema.maxItems").Raw)
	require.Equal(t, normalized, normalizeGeminiNativeToolArrayLimits(normalized))
}
