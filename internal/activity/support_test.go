package activity

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestRemoveLegacyJSONHooks(t *testing.T) {
	path := filepath.Join(t.TempDir(), "settings.json")
	in := `{"model":"x","hooks":{
	  "Stop":[{"hooks":[{"type":"command","command":"'/a/Streonor/bin/streonor-hook-claude'","async":true}]}],
	  "PreToolUse":[{"matcher":"Bash","hooks":[{"type":"command","command":"mine.sh"},{"type":"command","command":"/x/streonor-hook-claude"}]}]}}`
	if err := os.WriteFile(path, []byte(in), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := removeLegacyJSONHooks(path); err != nil {
		t.Fatal(err)
	}
	out, _ := os.ReadFile(path)
	if strings.Contains(string(out), legacyHookPrefix) {
		t.Fatalf("legacy hook left: %s", out)
	}
	var root struct {
		Model string                      `json:"model"`
		Hooks map[string][]map[string]any `json:"hooks"`
	}
	if err := json.Unmarshal(out, &root); err != nil {
		t.Fatal(err)
	}
	if root.Model != "x" {
		t.Fatal("unrelated setting lost")
	}
	if _, ok := root.Hooks["Stop"]; ok {
		t.Fatal("empty Stop event should be removed")
	}
	pre := root.Hooks["PreToolUse"]
	if len(pre) != 1 || pre[0]["matcher"] != "Bash" || len(pre[0]["hooks"].([]any)) != 1 {
		t.Fatalf("user hook or matcher lost: %v", pre)
	}
}

func TestRemoveLegacyGrokHooks(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.toml")
	in := "model = \"grok\"\n\n# Streonor lifecycle hooks\n\n[[hooks.Stop]]\n  [[hooks.Stop.hooks]]\n  type = \"command\"\n  command = \"'/a/Streonor/bin/streonor-hook-grok'\"\n  timeout = 5\n\n[[hooks.SessionStart]]\n  [[hooks.SessionStart.hooks]]\n  type = \"command\"\n  command = \"'/a/Streonor/bin/streonor-hook-grok'\"\n  timeout = 5\n"
	if err := os.WriteFile(path, []byte(in), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := removeLegacyGrokHooks(path); err != nil {
		t.Fatal(err)
	}
	out, _ := os.ReadFile(path)
	if strings.Contains(string(out), "streonor") || strings.Contains(string(out), "Streonor") || strings.Contains(string(out), "[[hooks") {
		t.Fatalf("legacy block left:\n%s", out)
	}
	if !strings.HasPrefix(string(out), "model = \"grok\"\n") {
		t.Fatalf("user config changed:\n%s", out)
	}
}
