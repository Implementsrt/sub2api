package service

import (
	"cmp"
	"math"

	"github.com/Wei-Shaw/sub2api/internal/pkg/personalusage"
)

func personalUsageCacheExtraCost(current, previous *UsageLog, alert personalusage.CacheAlert) *float64 {
	if current == nil || !personalUsageTokenBilling(current) || current.TotalCost <= 0 || current.ActualCost < 0 {
		return nil
	}
	inputTokens := max(0, current.InputTokens-current.ImageInputTokens)
	available := int64(inputTokens) + int64(current.CacheCreationTokens)
	missed := alert.CacheShortfallTokens
	if alert.CacheDrop != nil {
		expected := math.Round(alert.CacheDrop.PreviousHitRate * float64(alert.CacheDrop.CurrentInputTotal))
		missed = int64(expected) - int64(current.CacheReadTokens)
	}
	missed = min(missed, available)
	if missed <= 0 || current.ActualCost == 0 {
		zero := 0.0
		return &zero
	}

	readPrice, ok := personalUsageCacheReadPrice(current, previous)
	if !ok || current.InputCost < 0 || current.CacheCreationCost < 0 {
		return nil
	}
	// Usage does not identify which misses became plain input or cache writes.
	// Spread the estimated reclassification over the recorded mix of both.
	missPrice := (current.InputCost + current.CacheCreationCost) / float64(available)
	amount := float64(missed) * (missPrice - readPrice) * (current.ActualCost / current.TotalCost)
	if math.IsNaN(amount) || math.IsInf(amount, 0) {
		return nil
	}
	amount = math.Min(current.ActualCost, math.Max(0, amount))
	return &amount
}

func personalUsageTokenBilling(row *UsageLog) bool {
	mode := optionalStringValue(row.BillingMode)
	return mode == "" || mode == string(BillingModeToken)
}

func personalUsageCacheReadPrice(current, previous *UsageLog) (float64, bool) {
	if current.CacheReadTokens > 0 {
		return current.CacheReadCost / float64(current.CacheReadTokens), current.CacheReadCost >= 0
	}
	// With zero hits the current bill has no cache-read unit price. Use the
	// paired request only if its recorded billing settings and unit rates agree.
	if previous == nil || previous.CacheReadTokens <= 0 || previous.CacheReadCost < 0 || !personalUsageTokenBilling(previous) ||
		current.Model != previous.Model || cmp.Or(current.RequestedModel, current.Model) != cmp.Or(previous.RequestedModel, previous.Model) ||
		valueOrZero(current.GroupID) != valueOrZero(previous.GroupID) || valueOrZero(current.ChannelID) != valueOrZero(previous.ChannelID) ||
		optionalStringValue(current.BillingTier) != optionalStringValue(previous.BillingTier) ||
		optionalStringValue(current.ServiceTier) != optionalStringValue(previous.ServiceTier) ||
		current.LongContextBillingApplied != previous.LongContextBillingApplied {
		return 0, false
	}
	sameRate := func(currentCost float64, currentTokens int, previousCost float64, previousTokens int) bool {
		currentRate := currentCost / float64(currentTokens)
		previousRate := previousCost / float64(previousTokens)
		return math.Abs(currentRate-previousRate) <= 1e-6*math.Max(currentRate, previousRate)
	}
	currentInput, previousInput := current.InputTokens-current.ImageInputTokens, previous.InputTokens-previous.ImageInputTokens
	currentOutput, previousOutput := current.OutputTokens-current.ImageOutputTokens, previous.OutputTokens-previous.ImageOutputTokens
	hasInput := currentInput > 0 && previousInput > 0
	hasOutput := currentOutput > 0 && previousOutput > 0
	if (!hasInput && !hasOutput) ||
		(hasInput && !sameRate(current.InputCost, currentInput, previous.InputCost, previousInput)) ||
		(hasOutput && !sameRate(current.OutputCost, currentOutput, previous.OutputCost, previousOutput)) {
		return 0, false
	}
	return previous.CacheReadCost / float64(previous.CacheReadTokens), true
}
