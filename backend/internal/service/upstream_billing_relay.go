package service

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/pkg/upstreampricing"
)

func (s *UpstreamBillingProbeService) fetchRelayBilling(ctx context.Context, account *Account, now time.Time) (upstreamBillingReply, bool, error) {
	if s.relayPricing == nil {
		return upstreamBillingReply{}, false, nil
	}
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	group, guard, err := s.relayPricing.NewAPIKeyRate(ctx, account.ID, account.GetCredential("api_key"))
	if err != nil {
		message, _ := upstreampricing.PublicMessage(err)
		return upstreamBillingReply{relayGuard: guard}, true, errors.New("relay_rate_sync_failed: " + message)
	}
	if group == nil {
		return upstreamBillingReply{}, false, nil
	}
	body, err := json.Marshal(map[string]any{
		"object": "sub2api.key_billing", "schema_version": 1, "billing_scope": "token",
		"group_rate_multiplier": json.Number(group.Multiplier), "resolved_rate_multiplier": json.Number(group.Multiplier),
		"effective_rate_multiplier": json.Number(group.Multiplier), "peak_rate_enabled": false,
		"group_name": group.Name, "observed_at": now.UTC().Format(time.RFC3339Nano),
	})
	return upstreamBillingReply{body: body, status: http.StatusOK, relayGuard: guard}, true, err
}

// Each snapshot write also verifies the panel identity and Key association.
func relayProbeContext(ctx context.Context, reply upstreamBillingReply) context.Context {
	if reply.relayGuard != nil {
		return upstreampricing.WithRelayRateGuard(ctx, reply.relayGuard)
	}
	return ctx
}
