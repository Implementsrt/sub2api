package admin

import (
	"github.com/Wei-Shaw/sub2api/internal/pkg/response"
	"github.com/gin-gonic/gin"
)

func (h *UpstreamPricingHandler) DeleteRelay(c *gin.Context) {
	id, ok := h.relayID(c)
	if !ok {
		return
	}
	var body struct {
		Revision int64 `json:"revision"`
	}
	if c.ShouldBindJSON(&body) != nil || body.Revision <= 0 {
		response.BadRequest(c, "请刷新中转站账号后重试")
		return
	}
	if err := h.pricing.Store.DeleteRelay(c.Request.Context(), id, body.Revision); err != nil {
		pricingError(c, err)
		return
	}
	response.Success(c, gin.H{"deleted": true})
}
