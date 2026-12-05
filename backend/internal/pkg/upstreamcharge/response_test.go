package upstreamcharge

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestResponseChargeExplicitEvidenceOnly(t *testing.T) {
	for _, tt := range []struct{ body, amount, source string }{
		{`{"usage":{"actual_cost":"0.0123","cost":1}}`, "0.0123", "usage.actual_cost"},
		{`{"response":{"usage":{"cost":0}}}`, "0", "response.usage.cost"},
		{`{"message":{"usage":{"cost_usd":1e-7}}}`, "0.0000001", "message.usage.cost_usd"},
		{`{"response":{"usageMetadata":{"costUsd":"1.25","currency":"usd"}}}`, "1.25", "response.usageMetadata.costUsd"},
		{`{"usage":{"total_tokens":1000,"quota":250,"total_cost":1}}`, "", ""},
		{`{"cost":1,"choices":[{"message":{"content":"cost 2"}}]}`, "", ""},
		{`{"usage":{"cost":-1}}`, "", ""},
		{`{"usage":{"cost":"NaN"}}`, "", ""},
		{`{"usage":{"cost":true}}`, "", ""},
		{`{"usage":{"cost":1e99}}`, "", ""},
		{`{"usage":{"cost":1e-19}}`, "", ""},
		{`{"usage":{"cost":2,"currency":"CNY"}}`, "", ""},
		{`{"usage":{"cost":2`, "", ""},
	} {
		t.Run(tt.body, func(t *testing.T) {
			var observer Observer
			observer.Observe([]byte(tt.body))
			charge := observer.Charge()
			if tt.amount == "" {
				require.Nil(t, charge)
			} else {
				require.Equal(t, &Charge{Amount: tt.amount, Source: tt.source}, charge)
			}
		})
	}
}

func TestResponseChargeCumulativeAndTurnLocal(t *testing.T) {
	var first Observer
	first.Observe([]byte(`{"usage":{"cost":0.1}}`))
	first.Observe([]byte(`{"usage":{"cost":0.1}}`))
	first.Observe([]byte(`{"usage":{"cost":0.2}}`))
	first.Observe([]byte(`{"usage":{"total_tokens":42}}`))
	require.Equal(t, "0.2", first.Charge().Amount)
	copy := first.Charge()
	copy.Amount = "9"
	require.Equal(t, "0.2", first.Charge().Amount)
	var second Observer
	require.Nil(t, second.Charge())
	first.Observe([]byte(`{"usage":{"cost":0}}`))
	require.Equal(t, "0", first.Charge().Amount)
}
