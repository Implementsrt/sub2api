package handler

import (
	"context"
	"os"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/handler/cacheusage"
	"github.com/Wei-Shaw/sub2api/internal/handler/dto"
	"github.com/Wei-Shaw/sub2api/internal/pkg/personalusage"
	"github.com/Wei-Shaw/sub2api/internal/pkg/response"
	"github.com/Wei-Shaw/sub2api/internal/pkg/upstreampricing"
	"github.com/Wei-Shaw/sub2api/internal/server/middleware"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
)

var personalUsageTitles = personalusage.NewTitleResolver()

func (h *UsageHandler) CacheToday(c *gin.Context) {
	subject, ok := middleware.GetAuthSubjectFromContext(c)
	if !ok || subject.UserID <= 0 {
		response.Unauthorized(c, "User not authenticated")
		return
	}
	role, _ := middleware.GetUserRoleFromContext(c)
	cacheusage.Today(c, h.usageService, subject.UserID, role == service.RoleAdmin, nil)
}

// Embedding the upstream DTO keeps the fork additions out of generated models
// and shared admin/public-key responses.
type personalUsageRow struct {
	dto.UsageLog
	personalusage.CacheAlert
	SessionIdentity       personalusage.IdentityDisplay `json:"session_identity"`
	SessionName           string                        `json:"session_name,omitempty"`
	CacheMonitoringStatus string                        `json:"cache_monitoring_status"`
	UpstreamEstimate      *upstreampricing.Estimate     `json:"upstream_estimate,omitempty"`
}

func (h *UsageHandler) personalUsageRows(c *gin.Context, records []service.UsageLog) []personalUsageRow {
	subject, _ := middleware.GetAuthSubjectFromContext(c)
	role, _ := middleware.GetUserRoleFromContext(c)
	var estimates map[int64]*upstreampricing.Estimate
	if role == service.RoleAdmin {
		estimateCtx, estimateCancel := context.WithTimeout(c.Request.Context(), 2*time.Second)
		estimates, _ = h.usageService.UpstreamEstimates(estimateCtx, subject.UserID, records)
		estimateCancel()
	}
	ctx, cancel := context.WithTimeout(c.Request.Context(), 2*time.Second)
	alerts, err := h.usageService.PersonalUsageCacheAlerts(ctx, subject.UserID, records, estimates)
	cancel()
	status := "ready"
	if err != nil {
		status = "unavailable"
	}
	titles := map[string]personalusage.SessionInfo{}
	identityCtx, identityCancel := context.WithTimeout(c.Request.Context(), 2*time.Second)
	identities, identityErr := h.usageService.PersonalUsageIdentities(identityCtx, subject.UserID, records)
	identityCancel()
	if identityErr != nil {
		status = "unavailable"
	}
	// Local desktop titles belong to the operator, not arbitrary platform
	// users. A caller's session header alone does not grant title access.
	if role == service.RoleAdmin && os.Getenv("PERSONAL_USAGE_LOCAL_TITLES") != "false" {
		ids := make([]string, 0, len(records))
		for _, row := range records {
			ids = append(ids, service.PersonalUsageTitleID(row, identities[row.ID]))
		}
		titleCtx, titleCancel := context.WithTimeout(c.Request.Context(), 2*time.Second)
		titles = personalUsageTitles.ResolveDetails(titleCtx, ids)
		titleCancel()
	}
	baseRows := h.userUsageLogs(c, records)
	out := make([]personalUsageRow, 0, len(records))
	for i := range records {
		row := personalUsageRow{UsageLog: baseRows[i], CacheAlert: alerts[records[i].ID], CacheMonitoringStatus: status}
		row.UpstreamEstimate = estimates[records[i].ID]
		info := titles[service.PersonalUsageTitleID(records[i], identities[records[i].ID])]
		row.SessionName = info.Name
		row.SessionIdentity = service.PersonalUsageDisplayIdentity(records[i], identities[records[i].ID], info)
		row.CacheMonitoringStatus = service.PersonalUsageMonitoringStatus(records[i], identities[records[i].ID], status)
		if service.IsPersonalUsageTool(records[i], identities[records[i].ID]) {
			row.CacheAlert = personalusage.CacheAlert{}
		}
		if row.SessionIdentity.Subagent == "guardian" {
			row.CacheAlert = personalusage.CacheAlert{}
			row.CacheMonitoringStatus = "not_comparable"
		}
		out = append(out, row)
	}
	return out
}
