package activity

import (
	"bufio"
	"bytes"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
)

// TokenSeries holds bucketed token counts for one provider, oldest bucket
// first. Each window is scaled independently when drawn.
type TokenSeries struct {
	Hour []int64 // 60 one-minute buckets
	Day  []int64 // 96 fifteen-minute buckets
	Week []int64 // 84 two-hour buckets
}

// Token sparkline bucket layouts.
var tokenWindows = [3]struct {
	buckets int
	width   time.Duration
}{
	{60, time.Minute},
	{96, 15 * time.Minute},
	{84, 2 * time.Hour},
}

const tokenRetention = 7 * 24 * time.Hour

type tokenEvent struct {
	at     time.Time
	tokens int64
}

type tokenFileState struct {
	offset    int64
	lastTotal int64 // Codex: running session total, to skip repeated reports
}

var tokenTracker struct {
	sync.Mutex
	files  map[string]*tokenFileState
	events map[string][]tokenEvent
	seen   map[string]time.Time // Claude message ids already counted
}

// ReadTokenSeries returns per-provider token usage for the last hour, day and
// week. Session logs are read incrementally: each call parses only lines
// appended since the previous call. Only token counts and timestamps are kept.
func ReadTokenSeries(now time.Time) map[string]TokenSeries {
	tokenTracker.Lock()
	defer tokenTracker.Unlock()
	if tokenTracker.files == nil {
		tokenTracker.files = map[string]*tokenFileState{}
		tokenTracker.events = map[string][]tokenEvent{}
		tokenTracker.seen = map[string]time.Time{}
	}
	home, _ := os.UserHomeDir()
	claudeHome := envOr("CLAUDE_CONFIG_DIR", filepath.Join(home, ".claude"))
	codexHome := envOr("CODEX_HOME", filepath.Join(home, ".codex"))
	grokHome := envOr("GROK_HOME", filepath.Join(home, ".grok"))
	cutoff := now.Add(-tokenRetention)

	for _, path := range recentJSONL(filepath.Join(claudeHome, "projects"), cutoff) {
		scanTokenFile(path, func(line []byte, _ *tokenFileState) {
			if at, n, id, ok := parseClaudeTokens(line); ok && !at.Before(cutoff) {
				if _, dup := tokenTracker.seen[id]; dup {
					return
				}
				tokenTracker.seen[id] = at
				addTokens("claude", at, n)
			}
		})
	}
	for _, path := range recentJSONL(filepath.Join(codexHome, "sessions"), cutoff) {
		scanTokenFile(path, func(line []byte, st *tokenFileState) {
			if at, n, total, ok := parseCodexTokens(line); ok {
				if total == st.lastTotal {
					return
				}
				st.lastTotal = total
				if !at.Before(cutoff) {
					addTokens("openai", at, n)
				}
			}
		})
	}
	grokLog := filepath.Join(grokHome, "logs", "unified.jsonl")
	if info, err := os.Stat(grokLog); err == nil && info.ModTime().After(cutoff) {
		scanTokenFile(grokLog, func(line []byte, _ *tokenFileState) {
			if at, n, ok := parseGrokTokens(line); ok && !at.Before(cutoff) {
				addTokens("grok", at, n)
			}
		})
	}

	for id, events := range tokenTracker.events {
		kept := events[:0]
		for _, e := range events {
			if !e.at.Before(cutoff) {
				kept = append(kept, e)
			}
		}
		tokenTracker.events[id] = kept
	}
	for id, at := range tokenTracker.seen {
		if at.Before(cutoff) {
			delete(tokenTracker.seen, id)
		}
	}

	out := make(map[string]TokenSeries, 3)
	for _, id := range []string{"grok", "claude", "openai"} {
		out[id] = bucketTokens(tokenTracker.events[id], now)
	}
	return out
}

func addTokens(provider string, at time.Time, n int64) {
	if n > 0 {
		tokenTracker.events[provider] = append(tokenTracker.events[provider], tokenEvent{at: at, tokens: n})
	}
}

func bucketTokens(events []tokenEvent, now time.Time) TokenSeries {
	var series [3][]int64
	for i, w := range tokenWindows {
		buckets := make([]int64, w.buckets)
		// The last bucket ends at now; bucket 0 is the oldest.
		start := now.Add(-time.Duration(w.buckets) * w.width)
		for _, e := range events {
			if e.at.Before(start) || e.at.After(now) {
				continue
			}
			idx := int(e.at.Sub(start) / w.width)
			if idx >= w.buckets {
				idx = w.buckets - 1
			}
			buckets[idx] += e.tokens
		}
		series[i] = buckets
	}
	return TokenSeries{Hour: series[0], Day: series[1], Week: series[2]}
}

// recentJSONL lists .jsonl files under root modified after cutoff, sorted so
// repeated scans visit files in a stable order.
func recentJSONL(root string, cutoff time.Time) []string {
	var paths []string
	_ = filepath.WalkDir(root, func(path string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.HasSuffix(d.Name(), ".jsonl") {
			return nil
		}
		if info, err := d.Info(); err == nil && info.ModTime().After(cutoff) {
			paths = append(paths, path)
		}
		return nil
	})
	sort.Strings(paths)
	return paths
}

// scanTokenFile feeds each complete line appended since the last scan to fn.
// A trailing partial line is left for the next scan.
func scanTokenFile(path string, fn func([]byte, *tokenFileState)) {
	st := tokenTracker.files[path]
	if st == nil {
		st = &tokenFileState{}
		tokenTracker.files[path] = st
	}
	f, err := os.Open(path)
	if err != nil {
		return
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return
	}
	if info.Size() < st.offset {
		*st = tokenFileState{} // truncated or replaced
	}
	if info.Size() == st.offset {
		return
	}
	if _, err := f.Seek(st.offset, io.SeekStart); err != nil {
		return
	}
	r := bufio.NewReaderSize(f, 256<<10)
	for {
		line, err := r.ReadBytes('\n')
		if err != nil {
			return // EOF with a partial (or empty) line: retry it next scan
		}
		st.offset += int64(len(line))
		fn(line, st)
	}
}

func parseTokenTime(s string) (time.Time, bool) {
	t, err := time.Parse(time.RFC3339Nano, s)
	return t, err == nil
}

func parseClaudeTokens(line []byte) (time.Time, int64, string, bool) {
	if !bytes.Contains(line, []byte(`"usage"`)) {
		return time.Time{}, 0, "", false
	}
	var row struct {
		Timestamp string `json:"timestamp"`
		RequestID string `json:"requestId"`
		Message   struct {
			ID    string `json:"id"`
			Usage *struct {
				Input         int64 `json:"input_tokens"`
				CacheCreation int64 `json:"cache_creation_input_tokens"`
				CacheRead     int64 `json:"cache_read_input_tokens"`
				Output        int64 `json:"output_tokens"`
			} `json:"usage"`
		} `json:"message"`
	}
	if json.Unmarshal(line, &row) != nil || row.Message.Usage == nil {
		return time.Time{}, 0, "", false
	}
	at, ok := parseTokenTime(row.Timestamp)
	if !ok {
		return time.Time{}, 0, "", false
	}
	// One API response is written as several lines sharing a message id.
	id := row.Message.ID + "|" + row.RequestID
	if id == "|" {
		return time.Time{}, 0, "", false
	}
	u := row.Message.Usage
	return at, u.Input + u.CacheCreation + u.CacheRead + u.Output, id, true
}

func parseCodexTokens(line []byte) (time.Time, int64, int64, bool) {
	if !bytes.Contains(line, []byte(`"token_count"`)) {
		return time.Time{}, 0, 0, false
	}
	var row struct {
		Timestamp string `json:"timestamp"`
		Payload   struct {
			Type string `json:"type"`
			Info *struct {
				Total struct {
					Tokens int64 `json:"total_tokens"`
				} `json:"total_token_usage"`
				Last struct {
					Tokens int64 `json:"total_tokens"`
				} `json:"last_token_usage"`
			} `json:"info"`
		} `json:"payload"`
	}
	if json.Unmarshal(line, &row) != nil || row.Payload.Type != "token_count" || row.Payload.Info == nil {
		return time.Time{}, 0, 0, false
	}
	at, ok := parseTokenTime(row.Timestamp)
	if !ok {
		return time.Time{}, 0, 0, false
	}
	return at, row.Payload.Info.Last.Tokens, row.Payload.Info.Total.Tokens, true
}

func parseGrokTokens(line []byte) (time.Time, int64, bool) {
	if !bytes.Contains(line, []byte(`inference_done`)) {
		return time.Time{}, 0, false
	}
	var row struct {
		TS  string `json:"ts"`
		Msg string `json:"msg"`
		Ctx struct {
			Prompt     int64 `json:"prompt_tokens"`
			Completion int64 `json:"completion_tokens"`
		} `json:"ctx"`
	}
	if json.Unmarshal(line, &row) != nil || !strings.HasSuffix(row.Msg, "inference_done") {
		return time.Time{}, 0, false
	}
	at, ok := parseTokenTime(row.TS)
	if !ok {
		return time.Time{}, 0, false
	}
	return at, row.Ctx.Prompt + row.Ctx.Completion, true
}
