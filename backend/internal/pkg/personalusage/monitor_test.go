package personalusage

import (
	"testing"
	"time"
)

func TestDetect(t *testing.T) {
	duration := 1000
	start := time.Date(2026, 11, 11, 0, 0, 0, 0, time.UTC)
	base := Observation{ID: 1, UserID: 1, SessionID: "session", AccountID: 7, Model: "gpt", CreatedAt: start, DurationMs: &duration, InputTokens: 10, CacheReadTokens: 90}
	current := base
	current.ID, current.CreatedAt, current.InputTokens, current.CacheReadTokens = 2, start.Add(time.Minute), 30, 70
	tests := []struct {
		name   string
		change func(*Observation, *Observation)
		want   bool
	}{
		{"exact 20 point drop", func(_, _ *Observation) {}, true},
		{"different user", func(_, b *Observation) { b.UserID++ }, false},
		{"different session", func(_, b *Observation) { b.SessionID = "other" }, false},
		{"missing session", func(a, b *Observation) { a.SessionID = ""; b.SessionID = "" }, false},
		{"different account", func(_, b *Observation) { b.AccountID++ }, false},
		{"unknown account", func(a, b *Observation) { a.AccountID = 0; b.AccountID = 0 }, false},
		{"different model", func(_, b *Observation) { b.Model = "claude" }, false},
		{"compaction", func(_, b *Observation) { b.Compaction = true }, false},
		{"after compaction", func(a, _ *Observation) { a.Compaction = true }, false},
		{"exact five minutes", func(_, b *Observation) { b.CreatedAt = start.Add(MaxGap) }, true},
		{"expired", func(_, b *Observation) { b.CreatedAt = start.Add(MaxGap + time.Millisecond) }, false},
		{"unknown duration", func(a, _ *Observation) { a.DurationMs = nil }, false},
		{"unknown current duration", func(_, b *Observation) { b.DurationMs = nil }, false},
		{"overlap", func(_, b *Observation) { v := 60001; b.DurationMs = &v }, false},
		{"ends at start", func(_, b *Observation) { v := 60000; b.DurationMs = &v }, true},
		{"long previous completed request", func(a, _ *Observation) { v := 600000; a.DurationMs = &v }, true},
		{"below threshold", func(_, b *Observation) { b.InputTokens = 29; b.CacheReadTokens = 71 }, false},
		{"same cache reads", func(_, b *Observation) { b.InputTokens = 110; b.CacheReadTokens = 90 }, false},
		{"invalid usage", func(_, b *Observation) { b.InputTokens = -1 }, false},
		{"empty usage", func(_, b *Observation) { b.InputTokens = 0; b.CacheReadTokens = 0 }, false},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			a, b := base, current
			test.change(&a, &b)
			// Sorting the input must not affect detection (the UI can sort freely).
			alert := Detect([]Observation{b, a})[b.ID].CacheDrop
			if (alert != nil) != test.want {
				t.Fatalf("alert=%v, want=%v", alert, test.want)
			}
			if alert != nil && (alert.PreviousRequestID != a.ID || alert.DropPoints != 20) {
				t.Fatalf("incorrect evidence: %+v", alert)
			}
		})
	}
	for _, tiedAt := range []time.Time{start, current.CreatedAt} {
		tied := base
		tied.ID, tied.CreatedAt = 3, tiedAt
		if _, ok := Detect([]Observation{base, current, tied})[current.ID]; ok {
			t.Fatal("equal-time batch must not be compared")
		}
	}
	intervening := base
	intervening.ID, intervening.CreatedAt, intervening.Model = 3, start.Add(30*time.Second), "other"
	if _, ok := Detect([]Observation{base, current, intervening})[current.ID]; ok {
		t.Fatal("must not skip an intervening request")
	}
}

func TestDetectCacheShortfall(t *testing.T) {
	duration := 1000
	previous := Observation{ID: 1, UserID: 1, SessionID: "session", AccountID: 7, Model: "gpt", CreatedAt: time.Now(), DurationMs: &duration, InputTokens: 4000, CacheReadTokens: 95000, CacheCreationTokens: 1000}
	current := previous
	current.ID, current.CreatedAt, current.CacheCreationTokens = 2, previous.CreatedAt.Add(time.Minute), 0
	for _, tc := range []struct {
		name      string
		cacheRead int
		shortfall int64
		cacheDrop bool
	}{
		{"cache grows but falls short", 97700, 2300, false},
		{"cache stays flat", 95000, 5000, false},
		{"one token outside tolerance", 98999, 1001, false},
		{"within tolerance", 99000, 0, false},
		{"cache drop takes precedence", 70000, 0, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			row := current
			row.CacheReadTokens, row.InputTokens = tc.cacheRead, 101000-tc.cacheRead
			alert := Detect([]Observation{previous, row})[row.ID]
			if alert.CacheShortfallTokens != tc.shortfall || (alert.CacheDrop != nil) != tc.cacheDrop {
				t.Fatalf("alert=%+v, want shortfall=%d and cache drop=%t", alert, tc.shortfall, tc.cacheDrop)
			}
		})
	}
}
