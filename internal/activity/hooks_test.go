package activity

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func writeEvents(t *testing.T, events []HookEvent) {
	t.Helper()
	t.Setenv("HOME", t.TempDir())
	t.Setenv("XDG_CONFIG_HOME", "")
	path, err := EventLogPath()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	for _, e := range events {
		e.Provider = "claude"
		line, _ := json.Marshal(e)
		if _, err := f.Write(append(line, '\n')); err != nil {
			t.Fatal(err)
		}
	}
}

func stateOf(t *testing.T, now time.Time, session string) string {
	t.Helper()
	tasks, _, err := readHookActivity(now)
	if err != nil {
		t.Fatal(err)
	}
	for _, task := range tasks["claude"] {
		if task.SessionID == session {
			return task.State
		}
	}
	return ""
}

func TestHookStateAccuracy(t *testing.T) {
	now := time.Now().UTC()
	ago := func(d time.Duration) time.Time { return now.Add(-d) }
	writeEvents(t, []HookEvent{
		// Long-running tool: PreToolUse five minutes ago, no PostToolUse yet.
		{Event: "UserPromptSubmit", SessionID: "long-tool", At: ago(6 * time.Minute)},
		{Event: "PreToolUse", SessionID: "long-tool", Tool: "Bash", At: ago(5 * time.Minute)},
		// Finished turn followed by Claude's idle reminder.
		{Event: "Stop", SessionID: "idle", At: ago(70 * time.Second)},
		{Event: "Notification", SessionID: "idle", Notification: "idle_prompt", At: ago(10 * time.Second)},
		// Informational notification mid-turn must not hide the active turn.
		{Event: "PreToolUse", SessionID: "auth", Tool: "Read", At: ago(20 * time.Second)},
		{Event: "Notification", SessionID: "auth", Notification: "auth_success", At: ago(5 * time.Second)},
		// Crashed session that never sent Stop.
		{Event: "PreToolUse", SessionID: "crashed", Tool: "Bash", At: ago(HookActiveWindow + time.Minute)},
		{Event: "Notification", SessionID: "perm", Notification: "permission_prompt", At: ago(3 * time.Minute)},
	})
	for session, want := range map[string]string{
		"long-tool": "ACTIVE",
		"idle":      "DONE",
		"auth":      "ACTIVE",
		"crashed":   "RECENT",
		"perm":      "APPROVAL",
	} {
		if got := stateOf(t, now, session); got != want {
			t.Errorf("%s: state %q, want %q", session, got, want)
		}
	}
}
