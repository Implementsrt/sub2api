package admin

import (
	"context"
	"database/sql"
	"errors"
	"log/slog"
	"math"
	"strconv"
	"strings"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/pkg/adminaccess"
	"github.com/Wei-Shaw/sub2api/internal/pkg/response"
	"github.com/Wei-Shaw/sub2api/internal/pkg/upstreampricing"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
)

func (h *UpstreamPricingHandler) relayAccess(c *gin.Context) bool {
	if adminaccess.RestrictedFromContext(c.Request.Context()) != nil {
		response.Forbidden(c, "中转站账号仅供完整管理员管理")
		return false
	}
	if h.pricing == nil || h.pricing.Manager == nil {
		response.Error(c, 503, "中转站账号服务未启用")
		return false
	}
	return true
}
func (h *UpstreamPricingHandler) relayID(c *gin.Context) (int64, bool) {
	if !h.relayAccess(c) {
		return 0, false
	}
	id, err := strconv.ParseInt(c.Param("relayId"), 10, 64)
	if err != nil || id <= 0 {
		response.BadRequest(c, "中转站账号 ID 无效")
		return 0, false
	}
	return id, true
}
func (h *UpstreamPricingHandler) Relays(c *gin.Context) {
	if !h.relayAccess(c) {
		return
	}
	v, err := h.pricing.Store.Relays(c.Request.Context())
	if err == nil {
		err = h.pricing.Store.LoadRelayWalletSpend(c.Request.Context(), v, time.Now())
	}
	if err != nil {
		pricingError(c, err)
		return
	}
	c.Header("Cache-Control", "no-store")
	response.Success(c, v)
}
func (h *UpstreamPricingHandler) ReorderRelays(c *gin.Context) {
	if !h.relayAccess(c) {
		return
	}
	var body struct {
		IDs []int64 `json:"ids"`
	}
	if c.ShouldBindJSON(&body) != nil {
		response.BadRequest(c, "排序列表格式无效")
		return
	}
	if err := h.pricing.Store.ReorderRelays(c.Request.Context(), body.IDs); err != nil {
		pricingError(c, err)
		return
	}
	response.Success(c, gin.H{"saved": true})
}
func (h *UpstreamPricingHandler) SaveRelay(c *gin.Context) {
	if !h.relayAccess(c) {
		return
	}
	var v upstreampricing.RelayAccount
	if c.ShouldBindJSON(&v) != nil {
		response.BadRequest(c, "中转站账号格式无效")
		return
	}
	v.ID = 0
	if c.Param("relayId") != "" {
		id, ok := h.relayID(c)
		if !ok {
			return
		}
		v.ID = id
	}
	v.Credential = "" // Credentials from input are accepted through token only.
	result, err := h.pricing.SaveRelay(c.Request.Context(), v)
	if err != nil {
		pricingError(c, err)
		return
	}
	snapshots := []upstreampricing.RelayAccount{*result}
	if h.pricing.Store.LoadRelayWalletSpend(c.Request.Context(), snapshots, time.Now()) == nil {
		result = &snapshots[0]
	}
	c.Header("Cache-Control", "no-store")
	response.Success(c, result)
}
func (h *UpstreamPricingHandler) RelayKeys(c *gin.Context) {
	id, ok := h.relayID(c)
	if !ok {
		return
	}
	page, err := strconv.Atoi(c.DefaultQuery("page", "1"))
	if err != nil {
		response.BadRequest(c, "页码无效")
		return
	}
	v, err := h.pricing.CachedRelayKeys(c.Request.Context(), id, page, c.Query("refresh") == "1")
	if err != nil {
		pricingError(c, err)
		return
	}
	c.Header("Cache-Control", "no-store")
	response.Success(c, v)
}
func (h *UpstreamPricingHandler) RevealRelayKey(c *gin.Context) {
	id, ok := h.relayID(c)
	if !ok {
		return
	}
	key, err := h.pricing.RelayKeySecret(c.Request.Context(), id, c.Param("keyId"))
	if err != nil {
		pricingError(c, err)
		return
	}
	c.Header("Cache-Control", "no-store")
	response.Success(c, gin.H{"key": key})
}
func (h *UpstreamPricingHandler) RefreshRelayWallet(c *gin.Context) {
	id, ok := h.relayID(c)
	if !ok {
		return
	}
	ctx, cancel := context.WithTimeout(c.Request.Context(), 40*time.Second)
	defer cancel()
	if err := h.pricing.SyncRelayWallet(ctx, id, true, time.Now()); err != nil {
		pricingError(c, err)
		return
	}
	v, err := h.pricing.Store.Relay(ctx, id)
	if err != nil {
		pricingError(c, err)
		return
	}
	snapshots := []upstreampricing.RelayAccount{*v}
	if h.pricing.Store.LoadRelayWalletSpend(ctx, snapshots, time.Now()) == nil {
		v = &snapshots[0]
	}
	response.Success(c, v)
}
func (h *AccountHandler) BindRelayAccount(pricing *UpstreamPricingHandler) gin.HandlerFunc {
	return func(c *gin.Context) {
		id, ok := pricing.relayID(c)
		if !ok {
			return
		}
		var body struct {
			AccountID   int64  `json:"account_id"`
			RemoteKeyID string `json:"remote_key_id"`
		}
		if c.ShouldBindJSON(&body) != nil || body.AccountID <= 0 {
			response.BadRequest(c, "请选择已有 API Key 账号")
			return
		}
		var bindErr error
		if body.RemoteKeyID != "" {
			account, err := h.adminService.GetAccount(c.Request.Context(), body.AccountID)
			if err != nil {
				response.ErrorFrom(c, err)
				return
			}
			key, err := pricing.pricing.ResolveRelayKey(c.Request.Context(), id, body.RemoteKeyID, account.GetCredential("api_key"))
			if err != nil {
				pricingError(c, err)
				return
			}
			bindErr = pricing.pricing.BindRelayKey(c.Request.Context(), id, body.AccountID, body.RemoteKeyID, key)
		} else {
			bindErr = pricing.pricing.BindRelay(c.Request.Context(), id, body.AccountID, "")
		}
		if bindErr != nil {
			pricingError(c, bindErr)
			return
		}
		relay, err := pricing.pricing.Store.Relay(c.Request.Context(), id)
		if err != nil {
			pricingError(c, err)
			return
		}
		if relay.Provider == upstreampricing.ProviderAIComing {
			response.Success(c, gin.H{"saved": true})
			return
		}
		enabled := true
		if _, err := h.adminService.UpdateAccount(c.Request.Context(), body.AccountID, &service.UpdateAccountInput{ProbeEnabled: &enabled, RateSyncEnabled: &enabled}); err != nil {
			response.Error(c, 409, "中转站已关联，启用 Key 倍率同步失败；请在账号设置中开启倍率自动同步")
			return
		}
		if err := pricing.pricing.Store.ScheduleRelayKeyRate(c.Request.Context(), id, body.AccountID); err != nil {
			response.Error(c, 409, "中转站已关联，倍率同步排期失败；请手动同步一次倍率")
			return
		}
		response.Success(c, gin.H{"saved": true})
	}
}
func (h *UpstreamPricingHandler) UnbindRelay(c *gin.Context) {
	id, ok := h.relayID(c)
	if !ok {
		return
	}
	accountID, err := strconv.ParseInt(c.Param("accountId"), 10, 64)
	if err != nil || accountID <= 0 {
		response.BadRequest(c, "账号 ID 无效")
		return
	}
	if err = h.pricing.Store.UnbindRelay(c.Request.Context(), id, accountID); err != nil {
		pricingError(c, err)
		return
	}
	response.Success(c, gin.H{"saved": true})
}
func (h *UpstreamPricingHandler) ArchiveRelay(c *gin.Context) {
	id, ok := h.relayID(c)
	if !ok {
		return
	}
	var body struct {
		Revision int64 `json:"revision"`
	}
	if c.ShouldBindJSON(&body) != nil {
		response.BadRequest(c, "请求格式无效")
		return
	}
	if err := h.pricing.Store.ArchiveRelay(c.Request.Context(), id, body.Revision); err != nil {
		pricingError(c, err)
		return
	}
	response.Success(c, gin.H{"saved": true})
}

// The normal account service owns account creation and scheduler notification.
// Full upstream secrets stay on the server throughout this import operation.
func (h *AccountHandler) ImportRelayKey(pricing *UpstreamPricingHandler) gin.HandlerFunc {
	return func(c *gin.Context) {
		id, ok := pricing.relayID(c)
		if !ok {
			return
		}
		var body struct {
			Name            string   `json:"name"`
			Platform        string   `json:"platform"`
			BaseURL         string   `json:"base_url"`
			GroupIDs        []int64  `json:"group_ids"`
			ProxyID         *int64   `json:"proxy_id"`
			Concurrency     int      `json:"concurrency"`
			RateMultiplier  *float64 `json:"rate_multiplier"`
			RateSyncEnabled *bool    `json:"rate_sync_enabled"`
			APIKey          string   `json:"api_key"`
		}
		if c.ShouldBindJSON(&body) != nil || strings.TrimSpace(body.Name) == "" || len([]rune(body.Name)) > 120 {
			response.BadRequest(c, "请填写有效的本地账号名称")
			return
		}
		// Use the same canonical platform name as normal account/group management.
		if body.Platform == "claude" {
			body.Platform = service.PlatformAnthropic
		}
		if body.Platform != "openai" && body.Platform != service.PlatformAnthropic && body.Platform != "gemini" {
			response.BadRequest(c, "请选择 OpenAI、Claude 或 Gemini 平台")
			return
		}
		if body.RateMultiplier != nil && (*body.RateMultiplier < 0 || math.IsNaN(*body.RateMultiplier) || math.IsInf(*body.RateMultiplier, 0)) {
			response.BadRequest(c, "账号统计倍率必须是非负有限数值")
			return
		}
		connection := upstreampricing.Config{Provider: "sub2api", BaseURL: body.BaseURL}
		if err := upstreampricing.ValidateConfig(&connection); err != nil {
			pricingError(c, err)
			return
		}
		if body.Concurrency > math.MaxInt32 {
			response.BadRequest(c, "并发数超出范围")
			return
		}
		keyID := c.Param("keyId")
		// Serialize imports of the same remote key/platform across instances.
		tx, err := pricing.pricing.Store.DB.BeginTx(c.Request.Context(), nil)
		if err != nil {
			pricingError(c, err)
			return
		}
		defer tx.Rollback()
		_, err = tx.ExecContext(c.Request.Context(), `SELECT pg_advisory_xact_lock(hashtextextended($1,0))`, "relay-import:"+strconv.FormatInt(id, 10)+":"+keyID+":"+body.Platform)
		if err != nil {
			pricingError(c, err)
			return
		}
		var existing int64
		err = tx.QueryRowContext(c.Request.Context(), `SELECT b.account_id FROM fork_relay_bindings b JOIN accounts a ON a.id=b.account_id AND a.deleted_at IS NULL
 WHERE b.relay_id=$1 AND b.remote_key_id=$2 AND a.platform=$3 LIMIT 1`, id, keyID, body.Platform).Scan(&existing)
		if err == nil {
			response.Success(c, gin.H{"account_id": existing, "existing": true})
			return
		}
		if !errors.Is(err, sql.ErrNoRows) {
			pricingError(c, err)
			return
		}
		groupIDs := body.GroupIDs
		if len(groupIDs) == 0 {
			groups, err := h.adminService.GetAllGroupsByPlatform(c.Request.Context(), body.Platform)
			if err != nil {
				response.ErrorFrom(c, err)
				return
			}
			groupID := defaultRelayImportGroup(groups)
			if groupID == 0 {
				response.BadRequest(c, "当前平台没有可加入的本地分组，请先启用一个允许 API Key 账号的分组")
				return
			}
			groupIDs = []int64{groupID}
		}
		key, err := pricing.pricing.ResolveRelayKey(c.Request.Context(), id, keyID, body.APIKey)
		if err != nil {
			pricingError(c, err)
			return
		}
		rateSync := body.RateSyncEnabled == nil || *body.RateSyncEnabled
		concurrency := pricing.pricing.RelayImportConcurrency(c.Request.Context(), id)
		if body.Concurrency > 0 {
			concurrency = min(concurrency, body.Concurrency)
		}
		account, err := h.adminService.CreateAccount(c.Request.Context(), &service.CreateAccountInput{
			Name: strings.TrimSpace(body.Name), Platform: body.Platform, Type: "apikey",
			Credentials: map[string]any{"api_key": key, "base_url": connection.BaseURL}, Concurrency: concurrency,
			ProxyID:  body.ProxyID,
			Priority: 50, RateMultiplier: body.RateMultiplier, GroupIDs: groupIDs,
			ProbeEnabled: &rateSync, RateSyncEnabled: &rateSync,
		})
		if err != nil {
			response.ErrorFrom(c, err)
			return
		}
		if err = pricing.pricing.BindRelayKey(c.Request.Context(), id, account.ID, keyID, key); err != nil {
			response.Error(c, 409, "本地账号已创建（ID "+strconv.FormatInt(account.ID, 10)+"），绑定失败；请在已有账号中绑定，避免重复创建")
			return
		}
		if err = tx.Commit(); err != nil {
			pricingError(c, err)
			return
		}
		response.Success(c, gin.H{"account_id": account.ID, "existing": false})
		h.scheduleImportedRelayModelSync(account)
	}
}

// Match the manual account form: use the newest active group that accepts API keys.
func defaultRelayImportGroup(groups []service.Group) int64 {
	var latest service.Group
	for _, group := range groups {
		if group.RequireOAuthOnly {
			continue
		}
		if latest.ID == 0 || group.CreatedAt.After(latest.CreatedAt) ||
			(group.CreatedAt.Equal(latest.CreatedAt) && group.ID > latest.ID) {
			latest = group
		}
	}
	return latest.ID
}

func (h *AccountHandler) scheduleImportedRelayModelSync(account *service.Account) {
	if h.accountTestService == nil {
		return
	}
	go func() {
		defer func() {
			if recover() != nil {
				slog.Error("relay_import_model_sync_panic", "account_id", account.ID)
			}
		}()
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		if err := h.accountTestService.SyncImportedRelayModels(ctx, account); err != nil {
			var syncErr *service.UpstreamModelSyncError
			if errors.As(err, &syncErr) {
				slog.Warn("relay_import_model_sync_failed", "account_id", account.ID, "kind", syncErr.Kind)
				return
			}
			slog.Warn("relay_import_model_sync_failed", "account_id", account.ID)
		}
	}()
}
