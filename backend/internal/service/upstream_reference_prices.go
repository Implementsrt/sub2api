package service

import (
	"math/big"
	"strconv"
	"strings"

	"github.com/Wei-Shaw/sub2api/internal/pkg/upstreampricing"
)

// Copy the running pricing service's base cards, before local group/channel rates.
func (s *PricingService) upstreamReferencePrices() []upstreampricing.Price {
	if s == nil {
		return nil
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	prices := make([]upstreampricing.Price, 0, len(s.pricingData))
	amount := func(value float64) *string {
		// Scale the decimal representation, avoiding binary float artifacts in USD/MTok.
		r, ok := new(big.Rat).SetString(strconv.FormatFloat(value, 'f', -1, 64))
		if !ok {
			return nil
		}
		r.Mul(r, big.NewRat(1000000, 1))
		v := strings.TrimRight(strings.TrimRight(r.FloatString(18), "0"), ".")
		return &v
	}
	for name, card := range s.pricingData {
		if card == nil || card.TokenPricingAbsent || (card.Mode != "" && card.Mode != "chat" && card.Mode != "completion") {
			continue
		}
		p := upstreampricing.Price{Model: name, Mode: "token", Input: amount(card.InputCostPerToken), Output: amount(card.OutputCostPerToken)}
		if card.CacheReadInputTokenCost > 0 {
			p.CacheRead = amount(card.CacheReadInputTokenCost)
		}
		if card.CacheCreationInputTokenCost > 0 || card.CacheCreationInputTokenCostExplicit {
			p.CacheWrite = amount(card.CacheCreationInputTokenCost)
		}
		if card.CacheCreationInputTokenCostAbove1hr > 0 {
			p.CacheWrite1h = amount(card.CacheCreationInputTokenCostAbove1hr)
		}
		if card.LongContextInputTokenThreshold > 0 && (card.LongContextInputCostMultiplier > 1 || card.LongContextOutputCostMultiplier > 1) {
			p.InputTokenLimit = card.LongContextInputTokenThreshold
		}
		if upstreampricing.ValidatePrice(p) == nil {
			prices = append(prices, p)
		}
	}
	return prices
}
