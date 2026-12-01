package activity

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

// HerdrStats summarises the agents a running Herdr server is tracking.
// Only counts are kept; pane titles, paths and terminal output are not read.
type HerdrStats struct {
	Available  bool // a Herdr server answered the snapshot request
	Workspaces int
	Panes      int
	Agents     int
	Working    int
	Blocked    int
	Idle       int
	Done       int
	// Attention marks the board providers (grok, claude, openai) that have
	// at least one blocked Herdr agent waiting on the user.
	Attention map[string]bool
}

// herdrProviders maps Herdr's agent names onto the board's provider rows.
var herdrProviders = map[string]string{"claude": "claude", "codex": "openai", "grok": "grok"}

const herdrTimeout = 2 * time.Second

// ReadHerdrStats asks the local Herdr server for its live snapshot. A missing
// binary or a stopped server yields Available=false rather than an error.
func ReadHerdrStats(ctx context.Context) HerdrStats {
	bin := herdrBinary()
	if bin == "" {
		return HerdrStats{}
	}
	ctx, cancel := context.WithTimeout(ctx, herdrTimeout)
	defer cancel()
	out, err := exec.CommandContext(ctx, bin, "api", "snapshot").Output()
	if err != nil {
		return HerdrStats{}
	}
	stats, err := parseHerdrSnapshot(out)
	if err != nil {
		return HerdrStats{}
	}
	return stats
}

func parseHerdrSnapshot(data []byte) (HerdrStats, error) {
	var resp struct {
		Result struct {
			Snapshot *struct {
				Workspaces []json.RawMessage `json:"workspaces"`
				Panes      []json.RawMessage `json:"panes"`
				Agents     []struct {
					Status string `json:"agent_status"`
					Agent  string `json:"agent"`
				} `json:"agents"`
			} `json:"snapshot"`
		} `json:"result"`
	}
	if err := json.Unmarshal(data, &resp); err != nil {
		return HerdrStats{}, err
	}
	snap := resp.Result.Snapshot
	if snap == nil {
		return HerdrStats{}, fmt.Errorf("herdr response has no snapshot")
	}
	stats := HerdrStats{Available: true, Workspaces: len(snap.Workspaces), Panes: len(snap.Panes), Agents: len(snap.Agents)}
	for _, a := range snap.Agents {
		switch a.Status {
		case "working":
			stats.Working++
		case "blocked":
			stats.Blocked++
			if provider, ok := herdrProviders[strings.ToLower(a.Agent)]; ok {
				if stats.Attention == nil {
					stats.Attention = make(map[string]bool)
				}
				stats.Attention[provider] = true
			}
		case "idle":
			stats.Idle++
		case "done":
			stats.Done++
		}
	}
	return stats, nil
}

// herdrBinary finds the herdr CLI. The packaged app is launched by Finder
// with a minimal PATH, so the usual install locations are checked too.
func herdrBinary() string {
	if path, err := exec.LookPath("herdr"); err == nil {
		return path
	}
	candidates := []string{"/opt/homebrew/bin/herdr", "/usr/local/bin/herdr"}
	if home, err := os.UserHomeDir(); err == nil {
		candidates = append(candidates, filepath.Join(home, ".local", "bin", "herdr"), filepath.Join(home, ".cargo", "bin", "herdr"))
	}
	for _, path := range candidates {
		if st, err := os.Stat(path); err == nil && !st.IsDir() && st.Mode()&0o111 != 0 {
			return path
		}
	}
	return ""
}
