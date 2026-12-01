package activity

import (
	"bufio"
	"bytes"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"
)

const (
	MaxTasks     = 5
	MaxSessions  = 50
	RecentWindow = 15 * time.Minute
	ActiveWindow = 90 * time.Second
	// HookActiveWindow bounds how long a hook-tracked session stays running
	// without a Stop event. It covers long tool calls and thinking; a session
	// that crashed without sending Stop drops out after this long.
	HookActiveWindow = 15 * time.Minute
)

var codexSessionID = regexp.MustCompile(`([0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12})\.jsonl$`)

type Provider struct {
	ID, Name, Short string
	Root, AuthFile  string
	Tasks           []Task
	TasksLast24h    int
	Authenticated   bool
	Available       bool
	Err             string
}

type Task struct {
	ProviderID string
	SessionID  string
	Title      string
	State      string
	UpdatedAt  time.Time
}

// Snapshot checks local session stores for Codex, Claude Code and Grok CLI.
// The freshness window avoids presenting old history as work that is running.
func Snapshot(now time.Time) []Provider {
	home, _ := os.UserHomeDir()
	codexHome := envOr("CODEX_HOME", filepath.Join(home, ".codex"))
	claudeHome := envOr("CLAUDE_CONFIG_DIR", filepath.Join(home, ".claude"))
	grokHome := envOr("GROK_HOME", filepath.Join(home, ".grok"))
	providers := []Provider{
		{ID: "grok", Name: "Grok / X", Short: "X / GROK", Root: filepath.Join(grokHome, "sessions"), AuthFile: filepath.Join(grokHome, "auth.json")},
		{ID: "claude", Name: "Claude", Short: "CLAUDE", Root: filepath.Join(claudeHome, "projects"), AuthFile: filepath.Join(claudeHome, ".credentials.json")},
		{ID: "openai", Name: "OpenAI / Codex", Short: "OPENAI", Root: filepath.Join(codexHome, "sessions"), AuthFile: filepath.Join(codexHome, "auth.json")},
	}
	for i := range providers {
		p := &providers[i]
		if _, err := os.Stat(p.AuthFile); err == nil {
			p.Authenticated = true
		}
		if st, err := os.Stat(p.Root); err == nil && st.IsDir() {
			p.Available = true
		} else {
			p.Err = "Local session folder not found"
			continue
		}
		switch p.ID {
		case "grok":
			p.Tasks, p.Err = grokTasks(p.Root, now)
		case "claude":
			p.Tasks, p.Err = claudeTasks(p.Root, now)
		case "openai":
			p.Tasks, p.Err = codexTasks(codexHome, p.Root, now)
		}
		p.TasksLast24h = recentSessionCount(p.Root, p.ID, now)
	}
	if hooked, counts, err := readHookActivity(now); err == nil {
		for i := range providers {
			p := &providers[i]
			if counts[p.ID] > p.TasksLast24h {
				p.TasksLast24h = counts[p.ID]
			}
			if events := hooked[p.ID]; len(events) > 0 {
				byID := make(map[string]Task, len(events))
				for _, task := range events {
					byID[task.SessionID] = task
				}
				for j := range p.Tasks {
					if task, ok := byID[p.Tasks[j].SessionID]; ok {
						p.Tasks[j] = task
						delete(byID, task.SessionID)
					}
				}
				for _, task := range byID {
					p.Tasks = append(p.Tasks, task)
				}
				p.Tasks = newest(p.Tasks)
			}
		}
	}
	return providers
}

func recentSessionCount(root, provider string, now time.Time) int {
	if root == "" {
		return 0
	}
	seen := map[string]struct{}{}
	_ = filepath.WalkDir(root, func(path string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return nil
		}
		valid := false
		switch provider {
		case "grok":
			valid = d.Name() == "summary.json"
		case "claude":
			valid = strings.HasSuffix(d.Name(), ".jsonl")
		case "openai":
			valid = strings.HasPrefix(d.Name(), "rollout-") && strings.HasSuffix(d.Name(), ".jsonl")
		}
		if !valid {
			return nil
		}
		st, err := d.Info()
		if err != nil || now.Sub(st.ModTime()) > 24*time.Hour || st.ModTime().After(now.Add(time.Minute)) {
			return nil
		}
		id := d.Name()
		if provider == "grok" {
			id = filepath.Base(filepath.Dir(path))
		}
		seen[id] = struct{}{}
		return nil
	})
	return len(seen)
}

func codexTasks(home, root string, now time.Time) ([]Task, string) {
	titles := map[string]string{}
	index := filepath.Join(home, "session_index.jsonl")
	if f, err := os.Open(index); err == nil {
		s := bufio.NewScanner(f)
		s.Buffer(make([]byte, 4096), 2*1024*1024)
		for s.Scan() {
			var row struct {
				ID    string `json:"id"`
				Title string `json:"thread_name"`
			}
			if json.Unmarshal(s.Bytes(), &row) == nil && row.ID != "" {
				titles[row.ID] = cleanTitle(row.Title)
			}
		}
		_ = f.Close()
	}
	var tasks []Task
	err := filepath.WalkDir(root, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if d.IsDir() || !strings.HasPrefix(d.Name(), "rollout-") || !strings.HasSuffix(d.Name(), ".jsonl") {
			return nil
		}
		st, err := d.Info()
		if err != nil {
			return nil
		}
		updated := st.ModTime()
		if now.Sub(updated) > RecentWindow || updated.After(now.Add(time.Minute)) {
			return nil
		}
		id := sessionIDFromName(d.Name())
		title := titles[id]
		if title == "" {
			title = codexWorkspace(path)
		}
		tasks = append(tasks, Task{ProviderID: "openai", SessionID: id, Title: title, State: stateAt(updated, now), UpdatedAt: updated})
		return nil
	})
	return newest(tasks), errorText(err)
}

func claudeTasks(root string, now time.Time) ([]Task, string) {
	var tasks []Task
	err := filepath.WalkDir(root, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if d.IsDir() || !strings.HasSuffix(d.Name(), ".jsonl") {
			return nil
		}
		st, err := d.Info()
		if err != nil {
			return nil
		}
		updated := st.ModTime()
		if now.Sub(updated) > RecentWindow || updated.After(now.Add(time.Minute)) {
			return nil
		}
		title := latestClaudeTitle(path, st.Size())
		if title == "" {
			title = directoryTitle(path)
		}
		// Claude transcript files can be touched by background session activity
		// after a turn has finished. Their modification time is not proof that
		// Claude is currently running; lifecycle hooks below provide that signal.
		tasks = append(tasks, Task{ProviderID: "claude", SessionID: strings.TrimSuffix(d.Name(), ".jsonl"), Title: title, State: "RECENT", UpdatedAt: updated})
		return nil
	})
	return newest(tasks), errorText(err)
}

func grokTasks(root string, now time.Time) ([]Task, string) {
	var tasks []Task
	err := filepath.WalkDir(root, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if d.IsDir() || d.Name() != "summary.json" {
			return nil
		}
		st, err := d.Info()
		if err != nil {
			return nil
		}
		updated := st.ModTime()
		var row struct {
			UpdatedAt       any    `json:"updated_at"`
			GeneratedTitle  string `json:"generated_title"`
			SessionSummary  string `json:"session_summary"`
			LastTurnSummary string `json:"last_turn_summary"`
		}
		data, err := os.ReadFile(path)
		if err != nil || json.Unmarshal(data, &row) != nil {
			return nil
		}
		if t := parseTime(row.UpdatedAt); !t.IsZero() {
			updated = t
		}
		if now.Sub(updated) > RecentWindow || updated.After(now.Add(time.Minute)) {
			return nil
		}
		title := cleanTitle(row.GeneratedTitle)
		if title == "" {
			title = cleanTitle(row.LastTurnSummary)
		}
		if title == "" {
			title = cleanTitle(row.SessionSummary)
		}
		if title == "" {
			title = directoryTitle(path)
		}
		tasks = append(tasks, Task{ProviderID: "grok", SessionID: filepath.Base(filepath.Dir(path)), Title: title, State: stateAt(updated, now), UpdatedAt: updated})
		return nil
	})
	return newest(tasks), errorText(err)
}

func latestClaudeTitle(path string, size int64) string {
	f, err := os.Open(path)
	if err != nil {
		return ""
	}
	defer f.Close()
	const tailLimit = 256 * 1024
	if size > tailLimit {
		_, _ = f.Seek(size-tailLimit, 0)
	}
	b, err := io.ReadAll(io.LimitReader(f, tailLimit))
	if err != nil {
		return ""
	}
	if len(b) > tailLimit {
		b = b[len(b)-tailLimit:]
	}
	lines := bytes.Split(b, []byte{'\n'})
	for i := len(lines) - 1; i >= 0; i-- {
		var row struct {
			Type      string `json:"type"`
			Title     string `json:"customTitle"`
			Alternate string `json:"custom_title"`
		}
		if json.Unmarshal(lines[i], &row) != nil || row.Type != "custom-title" {
			continue
		}
		if title := cleanTitle(row.Title); title != "" {
			return title
		}
		if title := cleanTitle(row.Alternate); title != "" {
			return title
		}
	}
	return ""
}

func cleanTitle(s string) string {
	s = strings.Join(strings.Fields(s), " ")
	s = strings.TrimSpace(strings.Trim(s, "\"'`"))
	if len([]rune(s)) > 60 {
		s = string([]rune(s)[:60])
	}
	return s
}

func directoryTitle(path string) string {
	base := filepath.Base(filepath.Dir(path))
	// Claude Code names project folders after the path, with "/" as "-".
	if home, err := os.UserHomeDir(); err == nil {
		base = strings.TrimPrefix(base, strings.ReplaceAll(home, string(filepath.Separator), "-")+"-")
	}
	parts := strings.Split(base, "-")
	if len(parts) > 2 {
		base = strings.Join(parts[len(parts)-2:], " ")
	}
	return strings.ReplaceAll(base, "-", " ")
}

func codexWorkspace(path string) string {
	f, err := os.Open(path)
	if err == nil {
		defer f.Close()
		s := bufio.NewScanner(io.LimitReader(f, 32*1024))
		for s.Scan() {
			var row struct {
				Type    string `json:"type"`
				Payload struct {
					CWD string `json:"cwd"`
				} `json:"payload"`
			}
			if json.Unmarshal(s.Bytes(), &row) == nil && row.Type == "session_meta" && row.Payload.CWD != "" {
				return filepath.Base(row.Payload.CWD)
			}
		}
	}
	return directoryTitle(path)
}

func sessionIDFromName(name string) string {
	match := codexSessionID.FindStringSubmatch(name)
	if len(match) != 2 {
		return ""
	}
	return match[1]
}

func stateAt(updated, now time.Time) string {
	if now.Sub(updated) <= ActiveWindow {
		return "ACTIVE"
	}
	return "RECENT"
}

func newest(tasks []Task) []Task {
	sort.Slice(tasks, func(i, j int) bool { return tasks[i].UpdatedAt.After(tasks[j].UpdatedAt) })
	if len(tasks) > MaxSessions {
		tasks = tasks[:MaxSessions]
	}
	return tasks
}

func parseTime(v any) time.Time {
	switch x := v.(type) {
	case string:
		t, _ := time.Parse(time.RFC3339Nano, x)
		return t
	case float64:
		return time.Unix(int64(x), 0)
	}
	return time.Time{}
}

func envOr(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}
func errorText(err error) string {
	if err != nil {
		return err.Error()
	}
	return ""
}
