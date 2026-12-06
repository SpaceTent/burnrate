package activity

import (
	"math"
	"testing"
	"time"
)

func TestQuotaResetTimes(t *testing.T) {
	now := time.Date(2026, 12, 6, 15, 0, 0, 0, time.UTC)

	_, _, _, claude, ok := parseClaudeUsage([]byte(`{
		"five_hour":{"utilization":12,"resets_at":"2026-12-06T15:40:00.850733+00:00"},
		"seven_day":{"utilization":30,"resets_at":"2026-12-10T07:00:00.850775+00:00"}}`))
	if !ok || !claude[Window5H].Equal(time.Date(2026, 12, 6, 15, 40, 0, 850733000, time.UTC)) || claude[WindowWeek].Day() != 10 {
		t.Fatalf("claude resets: %v %v", ok, claude)
	}

	_, _, _, codex, lengths, ok := parseCodexUsage([]byte(`{"rate_limit":{
		"primary_window":{"used_percent":20,"limit_window_seconds":18000,"reset_at":1796572820},
		"secondary_window":{"used_percent":19,"limit_window_seconds":604800,"reset_after_seconds":3600}}}`), now)
	if !ok || codex[Window5H].Unix() != 1796572820 || !codex[WindowWeek].Equal(now.Add(time.Hour)) || lengths[Window5H] != 5*time.Hour {
		t.Fatalf("codex resets: %v %v %v", ok, codex, lengths)
	}

	_, window, start, end, ok := parseGrokUsage([]byte(`{"config":{"creditUsagePercent":40,
		"currentPeriod":{"type":"USAGE_PERIOD_TYPE_WEEKLY","start":"2026-12-01T22:35:30.880+00:00","end":"2026-12-08T22:35:30.880+00:00"}}}`))
	if !ok || window != "WEEKLY" || end.Sub(start) != 7*24*time.Hour {
		t.Fatalf("grok period: %v %q %v %v", ok, window, start, end)
	}
}

func TestBurnRate(t *testing.T) {
	now := time.Date(2026, 12, 6, 12, 0, 0, 0, time.UTC)
	week := func(left time.Duration) QuotaUsage {
		return QuotaUsage{Available: true, Resets: map[string]time.Time{WindowWeek: now.Add(left)}}
	}
	// 3.5 of 7 days left: half the week gone, so 50% is exactly on pace.
	half := week(84 * time.Hour)
	if got, _ := half.ExpectedPercent(WindowWeek, now); math.Abs(got-50) > 1e-9 {
		t.Fatalf("expected 50%%, got %v", got)
	}
	if half.OverBurnRate(WindowWeek, 50, now) || !half.OverBurnRate(WindowWeek, 51, now) {
		t.Fatal("50% should be on pace and 51% over at the half-way point")
	}
	// 77% used with 2 days 7 hours left: ~67% of the week gone, so over.
	if !week(55*time.Hour).OverBurnRate(WindowWeek, 77, now) {
		t.Fatal("77% with 2D 7H left should be over the burn rate")
	}
	// Provider-reported length wins over the default.
	custom := QuotaUsage{Available: true, Resets: map[string]time.Time{"MONTHLY": now.Add(15 * 24 * time.Hour)}, Lengths: map[string]time.Duration{"MONTHLY": 30 * 24 * time.Hour}}
	if got, ok := custom.ExpectedPercent("MONTHLY", now); !ok || math.Abs(got-50) > 1e-9 {
		t.Fatalf("monthly expected 50%%, got %v %v", got, ok)
	}
	// No reset reported: no judgement.
	if (QuotaUsage{Available: true}).OverBurnRate(WindowWeek, 99, now) {
		t.Fatal("no reset time should never be over")
	}
}
