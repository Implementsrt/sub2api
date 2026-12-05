package service

import (
	"github.com/Wei-Shaw/sub2api/internal/pkg/upstreampricing"
	"github.com/stretchr/testify/require"
	"testing"
)

func TestUpstreamReferencePriceCards(t *testing.T) {
	service := &PricingService{pricingData: map[string]*LiteLLMModelPricing{
		"known":         {Mode: "chat", InputCostPerToken: 2e-6, OutputCostPerToken: 8e-6, CacheReadInputTokenCost: 0.2e-6, CacheCreationInputTokenCost: 2.5e-6, CacheCreationInputTokenCostAbove1hr: 4e-6, LongContextInputTokenThreshold: 200000, LongContextInputCostMultiplier: 2},
		"explicit-zero": {Mode: "chat", InputCostPerToken: 1e-6, CacheCreationInputTokenCostExplicit: true},
		"image-only":    {Mode: "image_generation", TokenPricingAbsent: true},
		"missing":       {Mode: "chat", TokenPricingAbsent: true},
	}}
	prices := service.upstreamReferencePrices()
	require.Len(t, prices, 2)
	byName := map[string]upstreampricing.Price{}
	for _, p := range prices {
		byName[p.Model] = p
	}
	require.Equal(t, "2", *byName["known"].Input)
	require.Equal(t, "8", *byName["known"].Output)
	require.Equal(t, "0.2", *byName["known"].CacheRead)
	require.Equal(t, "4", *byName["known"].CacheWrite1h)
	require.Equal(t, 200000, byName["known"].InputTokenLimit)
	require.Equal(t, "0", *byName["explicit-zero"].CacheWrite)
	require.Nil(t, byName["explicit-zero"].CacheRead)
	*prices[0].Input = "999"
	require.Equal(t, 2e-6, service.pricingData["known"].InputCostPerToken)
}
