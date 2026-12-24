package service

import (
	"context"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/pkg/pagination"
	"github.com/Wei-Shaw/sub2api/internal/pkg/personalusage"
	"github.com/stretchr/testify/require"
)

func TestPersonalUsageCacheExtraCost(t *testing.T) {
	previous := UsageLog{Model: "gpt", InputTokens: 10000, InputCost: .02, CacheReadTokens: 90000, CacheReadCost: .018}
	current := UsageLog{Model: "gpt", InputTokens: 2300, InputCost: .0046, CacheReadTokens: 97700, CacheReadCost: .01954, TotalCost: .02414, ActualCost: .01207}
	anomaly := personalusage.CacheAlert{CacheShortfallTokens: 2300}
	extra := personalUsageCacheExtraCost(&current, &previous, anomaly)
	require.NotNil(t, extra)
	require.InDelta(t, .00207, *extra, 1e-10)

	drop := personalusage.CacheAlert{CacheDrop: &personalusage.CacheDrop{PreviousHitRate: .9, CurrentInputTotal: 100000}}
	current.InputTokens, current.InputCost = 100000, .2
	current.CacheReadTokens, current.CacheReadCost = 0, 0
	current.TotalCost, current.ActualCost = .2, .2
	extra = personalUsageCacheExtraCost(&current, &previous, drop)
	require.NotNil(t, extra)
	require.InDelta(t, .162, *extra, 1e-10)

	current.LongContextBillingApplied = true
	require.Nil(t, personalUsageCacheExtraCost(&current, &previous, drop))
	current.LongContextBillingApplied = false
	current.InputCost = .25
	require.Nil(t, personalUsageCacheExtraCost(&current, &previous, drop))

	current.InputTokens, current.InputCost = 1000, .002
	current.CacheReadTokens, current.CacheReadCost = 4000, .0008
	current.CacheCreationTokens, current.CacheCreationCost = 5000, .0125
	current.TotalCost, current.ActualCost = .0153, .0153
	extra = personalUsageCacheExtraCost(&current, &previous, personalusage.CacheAlert{CacheShortfallTokens: 7000})
	require.NotNil(t, extra)
	require.InDelta(t, .0133, *extra, 1e-10)
	mode := string(BillingModePerRequest)
	current.BillingMode = &mode
	require.Nil(t, personalUsageCacheExtraCost(&current, &previous, drop))
}

type personalCacheDayRepo struct {
	UsageLogRepository
	rows       []UsageLog
	userID     int64
	start, end time.Time
}

func (r *personalCacheDayRepo) ListPersonalUsageDay(_ context.Context, userID int64, start, end time.Time) ([]UsageLog, error) {
	r.userID, r.start, r.end = userID, start, end
	return r.rows, nil
}

func (r *personalCacheDayRepo) ListPersonalUsageIdentities(_ context.Context, _ int64, rows []UsageLog) (map[int64]*personalusage.Identity, error) {
	result := make(map[int64]*personalusage.Identity, len(rows))
	for _, row := range rows {
		result[row.ID] = &personalusage.Identity{ThreadID: "test-thread", Kind: "root"}
	}
	return result, nil
}

func TestPersonalUsageTodayGroupsAndDetails(t *testing.T) {
	midnight := time.Date(2026, 12, 14, 16, 0, 0, 0, time.UTC)
	duration := 1000
	upstream := "upstream-model"
	otherModel := "other-model"
	previous := UsageLog{
		ID: 1, UserID: 42, APIKeyID: 4, AccountID: 7, Model: "client", UpstreamModel: &upstream,
		CreatedAt: midnight.Add(-time.Minute), DurationMs: &duration,
		InputTokens: 5000, InputCost: .01, CacheReadTokens: 95000, CacheReadCost: .019, TotalCost: .029, ActualCost: .029,
	}
	anomaly := previous
	anomaly.ID, anomaly.CreatedAt = 2, midnight.Add(time.Minute)
	anomaly.InputTokens, anomaly.InputCost = 3300, .0066
	anomaly.CacheReadTokens, anomaly.CacheReadCost = 97700, .01954
	anomaly.TotalCost, anomaly.ActualCost = .02614, .02614
	drop := anomaly
	drop.ID, drop.CreatedAt = 3, midnight.Add(2*time.Minute)
	drop.InputTokens, drop.CacheReadTokens, drop.TotalCost = 50000, 51000, 0
	otherAccountPrevious, otherAccount := previous, anomaly
	otherAccountPrevious.ID, otherAccountPrevious.UserID, otherAccountPrevious.AccountID = 4, 43, 8
	otherAccount.ID, otherAccount.UserID, otherAccount.AccountID = 5, 43, 8
	otherModelPrevious, otherModelAlert := previous, anomaly
	otherModelPrevious.ID, otherModelPrevious.APIKeyID, otherModelPrevious.UpstreamModel = 6, 5, &otherModel
	otherModelAlert.ID, otherModelAlert.APIKeyID, otherModelAlert.UpstreamModel = 7, 5, &otherModel
	repo := &personalCacheDayRepo{rows: []UsageLog{drop, otherModelAlert, otherAccount, anomaly, otherModelPrevious, otherAccountPrevious, previous}}
	svc := NewUsageService(repo, nil, nil, nil)
	now := midnight.Add(time.Hour)

	report, err := svc.PersonalUsageToday(context.Background(), 0, now, CacheUsageSelection{})
	require.NoError(t, err)
	require.True(t, midnight.Add(-personalusage.MaxGap).Equal(repo.start))
	require.Equal(t, now, repo.end)
	require.Equal(t, int64(0), repo.userID)
	require.Equal(t, 3, report.Anomalies)
	require.Equal(t, 1, report.Drops)
	require.Equal(t, 1, report.Unpriced)
	require.InDelta(t, 3*.00414, report.ExtraCost, 1e-10)
	require.Len(t, report.Groups, 3)
	require.Equal(t, int64(7), report.Groups[0].AccountID)
	require.Equal(t, otherModel, report.Groups[0].Model)
	require.Equal(t, upstream, report.Groups[1].Model)
	require.Equal(t, int64(8), report.Groups[2].AccountID)

	own, err := svc.PersonalUsageToday(context.Background(), 42, now, CacheUsageSelection{})
	require.NoError(t, err)
	require.Equal(t, int64(42), repo.userID)
	require.Equal(t, 2, own.Anomalies)
	require.Len(t, own.Groups, 1)
	require.Zero(t, own.Groups[0].AccountID)
	require.Equal(t, "client", own.Groups[0].Model)

	page, err := svc.PersonalUsageToday(context.Background(), 0, now, CacheUsageSelection{
		AccountID: 7,
		Model:     upstream,
		Page:      pagination.PaginationParams{Page: 2, PageSize: 1},
	})
	require.NoError(t, err)
	require.Equal(t, 2, page.DetailTotal)
	require.Len(t, page.Details, 1)
	require.Equal(t, anomaly.ID, page.Details[0].ID)
	require.InDelta(t, .00414, *page.Details[0].CacheExtraCost, 1e-10)
}
