package service

import (
	"github.com/Wei-Shaw/sub2api/internal/pkg/upstreamcharge"
	"github.com/gin-gonic/gin"
)

// ForkUpstreamCharge is display evidence, separate from official user billing.
type ForkUpstreamCharge = upstreamcharge.Charge

func (o *upstreamResponseModelObserver) Charge() *ForkUpstreamCharge {
	if o == nil {
		return nil
	}
	return o.responseCharge.Charge()
}

func observedUpstreamResponseCharge(c *gin.Context) *ForkUpstreamCharge {
	return upstreamResponseModelObserverFromContext(c).Charge()
}
