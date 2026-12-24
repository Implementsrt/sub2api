package cacheusage

import (
	"context"
	"strconv"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/pkg/pagination"
	"github.com/Wei-Shaw/sub2api/internal/pkg/response"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
)

func Today(c *gin.Context, usage *service.UsageService, userID int64, showAccountCost bool, getAccounts func(context.Context, []int64) ([]*service.Account, error)) {
	page, size := response.ParsePagination(c)
	selection := service.CacheUsageSelection{
		Model: c.Query("model"),
		Page:  pagination.PaginationParams{Page: page, PageSize: size},
	}
	if value := c.Query("account_id"); value != "" {
		accountID, err := strconv.ParseInt(value, 10, 64)
		if err != nil || accountID <= 0 || userID != 0 || selection.Model == "" {
			response.BadRequest(c, "Invalid account_id")
			return
		}
		selection.AccountID = accountID
	}
	if userID == 0 && selection.Model != "" && selection.AccountID == 0 {
		response.BadRequest(c, "Missing account_id")
		return
	}

	ctx, cancel := context.WithTimeout(c.Request.Context(), 10*time.Second)
	defer cancel()
	report, err := usage.PersonalUsageToday(ctx, userID, time.Now(), selection, showAccountCost)
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}
	c.Header("Cache-Control", "no-store")
	if selection.Model != "" {
		response.Paginated(c, report.Details, int64(report.DetailTotal), page, size)
		return
	}
	if getAccounts != nil && len(report.Groups) > 0 {
		ids := make([]int64, 0, len(report.Groups))
		for _, group := range report.Groups {
			if len(ids) == 0 || ids[len(ids)-1] != group.AccountID {
				ids = append(ids, group.AccountID)
			}
		}
		// Keep the report usable for deleted accounts and if names cannot load.
		if accounts, err := getAccounts(ctx, ids); err == nil {
			names := make(map[int64]string, len(accounts))
			for _, account := range accounts {
				names[account.ID] = account.Name
			}
			for i := range report.Groups {
				report.Groups[i].AccountName = names[report.Groups[i].AccountID]
			}
		}
	}
	response.Success(c, report)
}
