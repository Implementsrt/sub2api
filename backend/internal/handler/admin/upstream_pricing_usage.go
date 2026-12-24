package admin

import (
	"context"
	"os"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/handler/cacheusage"
	"github.com/Wei-Shaw/sub2api/internal/handler/dto"
	"github.com/Wei-Shaw/sub2api/internal/pkg/adminaccess"
	"github.com/Wei-Shaw/sub2api/internal/pkg/personalusage"
	"github.com/Wei-Shaw/sub2api/internal/pkg/response"
	"github.com/Wei-Shaw/sub2api/internal/pkg/upstreampricing"
	"github.com/Wei-Shaw/sub2api/internal/server/middleware"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
)

var adminUsageTitles = personalusage.NewTitleResolver()

func (h *UsageHandler) CacheToday(c *gin.Context) {
	if adminaccess.RestrictedFromContext(c.Request.Context()) != nil {
		response.Forbidden(c, "Cache usage report requires full admin access")
		return
	}
	cacheusage.Today(c, h.usageService, 0, true, h.adminService.GetAccountsByIDs)
}

func (h *UsageHandler) upstreamPricingRows(c *gin.Context, records []service.UsageLog) any {
	if adminaccess.RestrictedFromContext(c.Request.Context()) != nil {
		return adminUsageLogResponses(c, records)
	}
	ctx, cancel := context.WithTimeout(c.Request.Context(), 2*time.Second)
	defer cancel()
	estimates, _ := h.usageService.UpstreamEstimates(ctx, 0, records)
	identityCtx, identityCancel := context.WithTimeout(c.Request.Context(), 2*time.Second)
	identities, identityErr := h.usageService.PersonalUsageIdentities(identityCtx, 0, records)
	identityCancel()
	// Keep predecessor queries scoped to each record's owner, including when
	// an administrator views several users on one page.
	byUser := make(map[int64][]service.UsageLog)
	for _, record := range records {
		byUser[record.UserID] = append(byUser[record.UserID], record)
	}
	alerts := make(map[int64]personalusage.CacheAlert)
	statuses := make(map[int64]string)
	alertCtx, alertCancel := context.WithTimeout(c.Request.Context(), 2*time.Second)
	defer alertCancel()
	for userID, rows := range byUser {
		userAlerts, err := h.usageService.PersonalUsageCacheAlerts(alertCtx, userID, rows, estimates)
		statuses[userID] = "ready"
		if err != nil || identityErr != nil {
			statuses[userID] = "unavailable"
		}
		for id, alert := range userAlerts {
			alerts[id] = alert
		}
	}
	// Local names belong to the operator; other users' session IDs do not
	// authorize reading the operator's desktop metadata.
	subject, authenticated := middleware.GetAuthSubjectFromContext(c)
	titles := map[string]personalusage.SessionInfo{}
	if authenticated && os.Getenv("PERSONAL_USAGE_LOCAL_TITLES") != "false" {
		ids := make([]string, 0, len(records))
		for _, record := range records {
			if record.UserID == subject.UserID {
				ids = append(ids, service.PersonalUsageTitleID(record, identities[record.ID]))
			}
		}
		titleCtx, titleCancel := context.WithTimeout(c.Request.Context(), 2*time.Second)
		titles = adminUsageTitles.ResolveDetails(titleCtx, ids)
		titleCancel()
	}
	type row struct {
		dto.AdminUsageLog
		personalusage.CacheAlert
		SessionIdentity       personalusage.IdentityDisplay `json:"session_identity"`
		SessionName           string                        `json:"session_name,omitempty"`
		CacheMonitoringStatus string                        `json:"cache_monitoring_status"`
		UpstreamEstimate      *upstreampricing.Estimate     `json:"upstream_estimate,omitempty"`
	}
	out := make([]row, 0, len(records))
	for i := range records {
		record := &records[i]
		item := row{AdminUsageLog: *dto.UsageLogFromServiceAdmin(record), CacheAlert: alerts[record.ID], CacheMonitoringStatus: statuses[record.UserID], UpstreamEstimate: estimates[record.ID]}
		var info personalusage.SessionInfo
		if authenticated && record.UserID == subject.UserID {
			info = titles[service.PersonalUsageTitleID(*record, identities[record.ID])]
		}
		item.SessionName = info.Name
		item.SessionIdentity = service.PersonalUsageDisplayIdentity(*record, identities[record.ID], info)
		item.CacheMonitoringStatus = service.PersonalUsageMonitoringStatus(*record, identities[record.ID], statuses[record.UserID])
		if service.IsPersonalUsageTool(*record, identities[record.ID]) {
			item.CacheAlert = personalusage.CacheAlert{}
		}
		if item.SessionIdentity.Subagent == "guardian" {
			item.CacheAlert = personalusage.CacheAlert{}
			item.CacheMonitoringStatus = "not_comparable"
		}
		out = append(out, item)
	}
	return out
}
