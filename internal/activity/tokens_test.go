package activity

import (
	"testing"
	"time"
)

func TestParseClaudeTokens(t *testing.T) {
	line := []byte(`{"type":"assistant","timestamp":"2026-11-28T19:12:38.123Z","requestId":"req_1","message":{"id":"msg_1","usage":{"input_tokens":2,"cache_creation_input_tokens":100,"cache_read_input_tokens":1000,"output_tokens":50}}}`)
	at, n, id, ok := parseClaudeTokens(line)
	if !ok || n != 1152 || id != "msg_1|req_1" || at.IsZero() {
		t.Fatalf("got at=%v n=%d id=%q ok=%v", at, n, id, ok)
	}
	if _, _, _, ok := parseClaudeTokens([]byte(`{"type":"user","message":{"content":"hi"}}`)); ok {
		t.Fatal("line without usage should be ignored")
	}
}

func TestParseCodexTokens(t *testing.T) {
	line := []byte(`{"timestamp":"2026-11-28T18:28:13.195Z","type":"event_msg","payload":{"type":"token_count","info":{"total_token_usage":{"total_tokens":46519},"last_token_usage":{"total_tokens":24367}}}}`)
	_, n, total, ok := parseCodexTokens(line)
	if !ok || n != 24367 || total != 46519 {
		t.Fatalf("got n=%d total=%d ok=%v", n, total, ok)
	}
	if _, _, _, ok := parseCodexTokens([]byte(`{"payload":{"type":"token_count","info":null}}`)); ok {
		t.Fatal("token_count without info should be ignored")
	}
}

func TestParseGrokTokens(t *testing.T) {
	line := []byte(`{"ts":"2026-10-02T16:53:41.200Z","msg":"shell.turn.inference_done","ctx":{"prompt_tokens":72219,"cached_prompt_tokens":68992,"completion_tokens":116}}`)
	_, n, ok := parseGrokTokens(line)
	if !ok || n != 72335 {
		t.Fatalf("got n=%d ok=%v", n, ok)
	}
}

func TestBucketTokens(t *testing.T) {
	now := time.Date(2026, 11, 28, 12, 0, 0, 0, time.UTC)
	s := bucketTokens([]tokenEvent{
		{at: now.Add(-30 * time.Second), tokens: 10},               // newest hour bucket
		{at: now.Add(-59*time.Minute - 30*time.Second), tokens: 5}, // oldest hour bucket
		{at: now.Add(-3 * time.Hour), tokens: 7},                   // outside the hour
		{at: now.Add(-8 * 24 * time.Hour), tokens: 99},
	}, now)
	if len(s.Hour) != 60 || len(s.Day) != 96 || len(s.Week) != 84 {
		t.Fatalf("bucket counts %d/%d/%d", len(s.Hour), len(s.Day), len(s.Week))
	}
	if s.Hour[59] != 10 || s.Hour[0] != 5 {
		t.Fatalf("hour buckets newest=%d oldest=%d", s.Hour[59], s.Hour[0])
	}
	if sum(s.Hour) != 15 || sum(s.Day) != 22 || sum(s.Week) != 22 {
		t.Fatalf("totals %d/%d/%d", sum(s.Hour), sum(s.Day), sum(s.Week))
	}
}

func TestParseUsageWindows(t *testing.T) {
	_, window, windows, _, ok := parseClaudeUsage([]byte(`{"five_hour":{"utilization":5},"seven_day":{"utilization":12}}`))
	if !ok || window != WindowWeek || windows[Window5H] != 5 || windows[WindowWeek] != 12 {
		t.Fatalf("claude window=%q windows=%v ok=%v", window, windows, ok)
	}
	_, window, windows, _, _, ok = parseCodexUsage([]byte(`{"rate_limit":{"primary_window":{"used_percent":73,"limit_window_seconds":18000},"secondary_window":{"used_percent":15,"limit_window_seconds":604800}}}`), time.Now())
	if !ok || window != Window5H || windows[Window5H] != 73 || windows[WindowWeek] != 15 {
		t.Fatalf("codex window=%q windows=%v ok=%v", window, windows, ok)
	}
}

func sum(v []int64) (total int64) {
	for _, x := range v {
		total += x
	}
	return total
}
