package service

import (
	"context"
	"database/sql"
	"strings"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/Wei-Shaw/sub2api/internal/pkg/upstreampricing"
)

type UpstreamPricingService struct{ *upstreampricing.Manager }

type NewAPIGroupRate = upstreampricing.Group

func NewUpstreamPricingService(db *sql.DB, cfg *config.Config, legacy SecretEncryptor, repo UsageLogRepository, upstream HTTPUpstream, prices *PricingService) (*UpstreamPricingService, error) {
	credentials, err := upstreampricing.NewCredentialCipher(cfg.JWT.Secret, legacy)
	if err != nil {
		return nil, err
	}
	m := upstreampricing.NewManager(&upstreampricing.Store{DB: db}, upstreampricing.NewRemote(cfg.Update.ProxyURL), credentials)
	m.Remote.OfficialPrices = prices.upstreamReferencePrices
	if extension, ok := repo.(interface {
		SetUpstreamPricing(*upstreampricing.Manager)
	}); ok {
		extension.SetUpstreamPricing(m)
	}
	if extension, ok := upstream.(interface{ SetRelayUsageObserver(func(int64)) }); ok {
		extension.SetRelayUsageObserver(m.MarkRelayCall)
	}
	m.Start()
	return &UpstreamPricingService{Manager: m}, nil
}

func submitUpstreamPricing(repo UsageLogRepository, row *UsageLog) {
	if row == nil || row.ForkUpstreamUsage == nil {
		return
	}
	if extension, ok := repo.(interface{ RecordUpstreamPricing(*UsageLog) }); ok {
		extension.RecordUpstreamPricing(row)
	}
}

func (s *UsageService) UpstreamEstimates(ctx context.Context, userID int64, records []UsageLog) (map[int64]*upstreampricing.Estimate, error) {
	ids := make([]int64, 0, len(records))
	for _, r := range records {
		if userID == 0 || r.UserID == userID {
			ids = append(ids, r.ID)
		}
	}
	if reader, ok := s.usageRepo.(interface {
		ListUpstreamEstimates(context.Context, int64, []int64) (map[int64]*upstreampricing.Estimate, error)
	}); ok {
		estimates, err := reader.ListUpstreamEstimates(ctx, userID, ids)
		if estimates == nil {
			estimates = map[int64]*upstreampricing.Estimate{}
		}
		return estimates, err
	}
	return map[int64]*upstreampricing.Estimate{}, nil
}

func pricingUsageBase(account *Account, model, upstream string, at time.Time, tier *string) *upstreampricing.Usage {
	if account == nil || account.Type != "apikey" {
		return nil
	}
	if upstream != "" {
		model = upstream
	}
	u := &upstreampricing.Usage{AccountID: account.ID, AccountFingerprint: upstreampricing.AccountFingerprint(account.Type, account.Platform, account.Credentials), Model: model, PricingAt: at}
	if tier != nil {
		u.ServiceTier = strings.TrimSpace(*tier)
	}
	return u
}

// Capture before local ForceCacheBilling and TTL billing overrides mutate usage.
func captureClaudeUpstreamUsage(input *recordUsageCoreInput) *upstreampricing.Usage {
	r := input.Result
	u := pricingUsageBase(input.Account, r.Model, r.UpstreamModel, input.PricingAt, r.ServiceTier)
	if u == nil {
		return nil
	}
	u.Input = r.Usage.InputTokens
	u.ResponseCharge = r.ForkUpstreamCharge.Validated()
	u.Output = r.Usage.OutputTokens
	u.CacheRead = r.Usage.CacheReadInputTokens
	u.CacheWrite = r.Usage.CacheCreationInputTokens
	u.CacheWrite5m = r.Usage.CacheCreation5mTokens
	u.CacheWrite1h = r.Usage.CacheCreation1hTokens
	if r.UpstreamResponseServiceTier != "" {
		u.ServiceTier = r.UpstreamResponseServiceTier
	}
	u.ExtraUnits = r.ImageCount > 0 || r.Usage.ImageOutputTokens > 0 || r.SearchCount > 0 || r.AudioUsage != nil || r.CacheStorageTokenHours > 0
	return u
}

func captureOpenAIUpstreamUsage(input *OpenAIRecordUsageInput) *upstreampricing.Usage {
	r := input.Result
	u := pricingUsageBase(input.Account, r.Model, r.UpstreamModel, input.PricingAt, r.ServiceTier)
	if u == nil {
		return nil
	}
	// New API param("service_tier") reads the outbound request, even when the
	// response reports a different tier. Empty is distinct from missing history.
	requestTier := u.ServiceTier
	u.RequestServiceTier = &requestTier
	u.Input = r.Usage.InputTokens - r.Usage.CacheReadInputTokens - r.Usage.CacheCreationInputTokens
	u.ResponseCharge = r.ForkUpstreamCharge.Validated()
	u.Output = r.Usage.OutputTokens
	u.CacheRead = r.Usage.CacheReadInputTokens
	u.CacheWrite = r.Usage.CacheCreationInputTokens
	u.CacheWrite30m = r.Usage.CacheCreation30mInputTokens
	u.CacheWrite12h = r.Usage.CacheCreation12hInputTokens
	if r.UpstreamResponseServiceTier != "" {
		u.ServiceTier = r.UpstreamResponseServiceTier
	}
	u.ExtraUnits = r.ImageCount > 0 || r.VideoCount > 0 || r.Usage.ImageInputTokens > 0 || r.Usage.ImageOutputTokens > 0 || r.WebSearchCalls > 0 || r.SearchCount > 0 || r.AudioUsage != nil
	return u
}
