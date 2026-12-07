package routes

import (
	"github.com/Wei-Shaw/sub2api/internal/handler"
	"github.com/Wei-Shaw/sub2api/internal/server/middleware"
	"github.com/gin-gonic/gin"
)

// Called inside the existing admin authentication, audit and rate-limit group.
func registerUpstreamPricingRoutes(admin *gin.RouterGroup, h *handler.Handlers) {
	if h.Admin.UpstreamPricing == nil {
		return
	}
	p := admin.Group("/upstream-pricing/accounts/:id")
	v := h.Admin.UpstreamPricing
	relays := admin.Group("/relay-accounts")
	relays.GET("", v.Relays)
	relays.POST("", v.SaveRelay)
	relays.POST("/reorder", v.ReorderRelays)
	relays.PUT("/:relayId", v.SaveRelay)
	relays.DELETE("/:relayId", v.DeleteRelay)
	relays.POST("/:relayId/archive", v.ArchiveRelay)
	relays.POST("/:relayId/refresh-wallet", v.RefreshRelayWallet)
	relays.GET("/:relayId/keys", v.RelayKeys)
	relays.POST("/:relayId/keys/:keyId/reveal", v.RevealRelayKey)
	relays.POST("/:relayId/keys/:keyId/import", h.Admin.Account.ImportRelayKey(v))
	relays.POST("/:relayId/bindings", h.Admin.Account.BindRelayAccount(v))
	relays.DELETE("/:relayId/bindings/:accountId", v.UnbindRelay)
	admin.GET("/upstream-pricing/comparison", v.Comparison)
	p.GET("", v.Get)
	p.GET("/activity", v.Activity)
	p.POST("/browser-imports", v.StartBrowserImport)
	p.POST("/local-browser-import", v.LocalBrowserImport)
	p.GET("/browser-imports/:importId", v.BrowserImportStatus)
	p.POST("/groups", v.Groups)
	p.POST("/model-price-groups", v.ModelPriceGroups)
	p.POST("/preview", v.Preview)
	p.POST("/apply", v.Apply)
	p.POST("/sync", v.Sync)
	p.PUT("/schedule", v.Schedule)
	p.POST("/rollback-preview", v.RollbackPreview)
}

func RegisterUpstreamBrowserRoutes(v1 *gin.RouterGroup, h *handler.Handlers, limiter *middleware.PanelRateLimiter) {
	if h.Admin.UpstreamPricing != nil {
		v1.GET("/upstream-pricing/browser-connector.user.js", limiter.PublicIP(), h.Admin.UpstreamPricing.BrowserConnector)
		v1.POST("/upstream-pricing/browser-import/:action", limiter.PublicIP(), h.Admin.UpstreamPricing.BrowserImportReceive)
	}
}
