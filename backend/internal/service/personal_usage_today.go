package service

import (
	"cmp"
	"context"
	"errors"
	"maps"
	"slices"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/pkg/pagination"
	"github.com/Wei-Shaw/sub2api/internal/pkg/personalusage"
	"github.com/Wei-Shaw/sub2api/internal/pkg/timezone"
	"github.com/Wei-Shaw/sub2api/internal/pkg/upstreampricing"
)

type personalUsageDayReader interface {
	ListPersonalUsageDay(context.Context, int64, time.Time, time.Time) ([]UsageLog, error)
}

type CacheUsageTotals struct {
	ExtraCost float64 `json:"extra_cost"`
	Anomalies int     `json:"anomalies"`
	Drops     int     `json:"drops"`
	Unpriced  int     `json:"unpriced"`
}

func (t *CacheUsageTotals) add(alert personalusage.CacheAlert, showAccountCost bool) {
	if alert.CacheDrop != nil {
		t.Drops++
	} else {
		t.Anomalies++
	}
	if !showAccountCost {
		return
	}
	if alert.CacheExtraCost == nil {
		t.Unpriced++
	} else {
		t.ExtraCost += *alert.CacheExtraCost
	}
}

type CacheUsageGroup struct {
	AccountID   int64  `json:"account_id,omitempty"`
	AccountName string `json:"account_name,omitempty"`
	Model       string `json:"model"`
	CacheUsageTotals
}

type CacheUsageDetail struct {
	ID        int64     `json:"id"`
	CreatedAt time.Time `json:"created_at"`
	personalusage.CacheAlert
}

type CacheUsageSelection struct {
	AccountID int64
	Model     string
	Page      pagination.PaginationParams
}

type CacheUsageToday struct {
	CacheUsageTotals
	Groups      []CacheUsageGroup  `json:"groups"`
	Details     []CacheUsageDetail `json:"-"`
	DetailTotal int                `json:"-"`
}

func (s *UsageService) PersonalUsageToday(ctx context.Context, userID int64, now time.Time, selection CacheUsageSelection, showAccountCost bool) (CacheUsageToday, error) {
	start := timezone.StartOfDayInUserLocation(now, "Asia/Shanghai")
	reader, ok := s.usageRepo.(personalUsageDayReader)
	if !ok {
		return CacheUsageToday{}, errors.New("personal usage day unavailable")
	}
	// A qualifying predecessor may have completed before midnight.
	rows, err := reader.ListPersonalUsageDay(ctx, userID, start.Add(-personalusage.MaxGap), now)
	if err != nil {
		return CacheUsageToday{}, err
	}
	identities := make(map[int64]*personalusage.Identity, len(rows))
	for batch := range slices.Chunk(rows, 1000) {
		batchIdentities, err := s.PersonalUsageIdentities(ctx, userID, batch)
		if err != nil {
			return CacheUsageToday{}, err
		}
		for id, identity := range batchIdentities {
			identities[id] = identity
		}
	}
	alerts := detectPersonalUsageCacheAlerts(rows, identities)
	if showAccountCost && len(alerts) > 0 {
		costRows := make([]UsageLog, 0, len(alerts))
		for _, row := range rows {
			if _, ok := alerts[row.ID]; ok && !row.CreatedAt.Before(start) {
				costRows = append(costRows, row)
			}
		}
		estimates := make(map[int64]*upstreampricing.Estimate, len(costRows))
		for batch := range slices.Chunk(costRows, 1000) {
			pricing, _ := s.UpstreamEstimates(ctx, userID, batch)
			maps.Copy(estimates, pricing)
		}
		pricePersonalUsageCacheAlerts(rows, alerts, estimates)
	}
	return summarizePersonalUsageToday(rows, alerts, start, userID, selection, showAccountCost), nil
}

func summarizePersonalUsageToday(rows []UsageLog, alerts map[int64]personalusage.CacheAlert, start time.Time, userID int64, selection CacheUsageSelection, showAccountCost bool) CacheUsageToday {
	type groupKey struct {
		accountID int64
		model     string
	}
	grouped := make(map[groupKey]*CacheUsageGroup)
	report := CacheUsageToday{Groups: []CacheUsageGroup{}, Details: []CacheUsageDetail{}}
	offset, limit := selection.Page.Offset(), selection.Page.Limit()
	for _, row := range rows {
		alert, ok := alerts[row.ID]
		if !ok || row.CreatedAt.Before(start) || (userID != 0 && row.UserID != userID) {
			continue
		}
		key := groupKey{model: cmp.Or(row.RequestedModel, row.Model)}
		if userID == 0 {
			key = groupKey{accountID: row.AccountID, model: personalUsageUpstreamModel(row)}
		}
		if selection.Model != "" {
			if key.model == selection.Model && key.accountID == selection.AccountID {
				if report.DetailTotal >= offset && len(report.Details) < limit {
					report.Details = append(report.Details, CacheUsageDetail{ID: row.ID, CreatedAt: row.CreatedAt, CacheAlert: alert})
				}
				report.DetailTotal++
			}
			continue
		}
		report.add(alert, showAccountCost)
		group := grouped[key]
		if group == nil {
			group = &CacheUsageGroup{AccountID: key.accountID, Model: key.model}
			grouped[key] = group
		}
		group.add(alert, showAccountCost)
	}
	for _, group := range grouped {
		report.Groups = append(report.Groups, *group)
	}
	slices.SortFunc(report.Groups, func(a, b CacheUsageGroup) int {
		return cmp.Or(cmp.Compare(a.AccountID, b.AccountID), cmp.Compare(b.ExtraCost, a.ExtraCost), cmp.Compare(a.Model, b.Model))
	})
	return report
}
