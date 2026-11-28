package activity

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

var claudeEvents = []string{"SessionStart", "UserPromptSubmit", "PreToolUse", "PostToolUse", "PostToolUseFailure", "PermissionRequest", "Notification", "Stop", "StopFailure", "SessionEnd"}
var codexEvents = []string{"SessionStart", "UserPromptSubmit", "PreToolUse", "PostToolUse", "PermissionRequest", "Stop", "SessionEnd"}
var grokEvents = []string{"SessionStart", "UserPromptSubmit", "PreToolUse", "PostToolUse", "PermissionRequest", "Stop", "SessionEnd"}

type hookCommand struct {
	Type    string `json:"type"`
	Command string `json:"command"`
	Timeout int    `json:"timeout,omitempty"`
	Async   bool   `json:"async,omitempty"`
}
type hookGroup struct {
	Hooks []hookCommand `json:"hooks"`
}

// InstallHooks installs opt-in, local lifecycle hooks. Existing provider
// settings are merged; only the JSON hooks entry or a marked Grok TOML block
// is added. No authentication files are read or changed.
func InstallHooks() error {
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	support, err := SupportDir()
	if err != nil {
		return err
	}
	hookDir := filepath.Join(support, "bin")
	if err := os.MkdirAll(hookDir, 0o700); err != nil {
		return err
	}
	if err := os.Chmod(filepath.Dir(hookDir), 0o700); err != nil {
		return err
	}

	paths := make(map[string]string)
	for _, id := range []string{"grok", "claude", "openai"} {
		target := filepath.Join(hookDir, "burnrate-hook-"+id)
		if err := copyExecutable(exe, target); err != nil {
			return err
		}
		paths[id] = target
	}
	home, _ := os.UserHomeDir()
	codexHome := envOr("CODEX_HOME", filepath.Join(home, ".codex"))
	claudeHome := envOr("CLAUDE_CONFIG_DIR", filepath.Join(home, ".claude"))
	grokHome := envOr("GROK_HOME", filepath.Join(home, ".grok"))
	// Drop entries left by the project's former name before adding current ones.
	if err := removeLegacyJSONHooks(filepath.Join(claudeHome, "settings.json")); err != nil {
		return fmt.Errorf("Claude Code legacy hook cleanup: %w", err)
	}
	if err := removeLegacyJSONHooks(filepath.Join(codexHome, "hooks.json")); err != nil {
		return fmt.Errorf("Codex legacy hook cleanup: %w", err)
	}
	if err := removeLegacyGrokHooks(filepath.Join(grokHome, "config.toml")); err != nil {
		return fmt.Errorf("Grok legacy hook cleanup: %w", err)
	}
	if err := installJSONHooks(filepath.Join(claudeHome, "settings.json"), paths["claude"], claudeEvents, true); err != nil {
		return fmt.Errorf("Claude Code hook setup: %w", err)
	}
	if err := installJSONHooks(filepath.Join(codexHome, "hooks.json"), paths["openai"], codexEvents, false); err != nil {
		return fmt.Errorf("Codex hook setup: %w", err)
	}
	if err := installGrokHooks(filepath.Join(grokHome, "config.toml"), paths["grok"]); err != nil {
		return fmt.Errorf("Grok hook setup: %w", err)
	}
	return nil
}

func copyExecutable(src, dst string) error {
	// Skip the copy when the hook binary already matches the running build.
	if si, err := os.Stat(src); err == nil {
		if di, err := os.Stat(dst); err == nil && di.Size() == si.Size() && !di.ModTime().Before(si.ModTime()) {
			return nil
		}
	}
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	tmp := dst + ".tmp"
	out, err := os.OpenFile(tmp, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o700)
	if err != nil {
		return err
	}
	if _, err = out.ReadFrom(in); err != nil {
		_ = out.Close()
		_ = os.Remove(tmp)
		return err
	}
	if err = out.Close(); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	return os.Rename(tmp, dst)
}

func installJSONHooks(path, command string, events []string, async bool) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	data, err := os.ReadFile(path)
	if err != nil && !os.IsNotExist(err) {
		return err
	}
	root := map[string]json.RawMessage{}
	if len(data) != 0 {
		if err := json.Unmarshal(data, &root); err != nil {
			return fmt.Errorf("parse %s: %w", path, err)
		}
	}
	legacyCommand := command
	command = shellQuote(command)
	hooks := map[string][]json.RawMessage{}
	if raw := root["hooks"]; len(raw) > 0 {
		if err := json.Unmarshal(raw, &hooks); err != nil {
			return fmt.Errorf("parse hooks in %s: %w", path, err)
		}
	}
	for _, event := range events {
		present := false
		for index, raw := range hooks[event] {
			var group hookGroup
			if json.Unmarshal(raw, &group) == nil {
				updated := false
				for hookIndex := range group.Hooks {
					h := &group.Hooks[hookIndex]
					if h.Command == command {
						present = true
					}
					if h.Command == legacyCommand {
						h.Command = command
						present = true
						updated = true
					}
				}
				if updated {
					encoded, err := json.Marshal(group)
					if err != nil {
						return err
					}
					hooks[event][index] = encoded
				}
			}
		}
		if present {
			continue
		}
		h := hookCommand{Type: "command", Command: command, Timeout: 5, Async: async}
		raw, err := json.Marshal(hookGroup{Hooks: []hookCommand{h}})
		if err != nil {
			return err
		}
		hooks[event] = append(hooks[event], raw)
	}
	encodedHooks, err := json.Marshal(hooks)
	if err != nil {
		return err
	}
	root["hooks"] = encodedHooks
	result, err := json.MarshalIndent(root, "", "  ")
	if err != nil {
		return err
	}
	result = append(result, '\n')
	if string(result) == string(data) {
		return nil
	}
	mode := os.FileMode(0o600)
	if st, e := os.Stat(path); e == nil {
		mode = st.Mode().Perm()
	}
	return atomicWrite(path, result, mode)
}

func shellQuote(value string) string {
	return "'" + strings.ReplaceAll(value, "'", "'\\''") + "'"
}

func installGrokHooks(path, command string) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	data, err := os.ReadFile(path)
	if err != nil && !os.IsNotExist(err) {
		return err
	}
	marker := "# BurnRate lifecycle hooks"
	shellCommand := shellQuote(command)
	if strings.Contains(string(data), marker) {
		oldLine := fmt.Sprintf("  command = %q", command)
		newLine := fmt.Sprintf("  command = %q", shellCommand)
		updated := strings.ReplaceAll(string(data), oldLine, newLine)
		if updated == string(data) {
			return nil
		}
		return atomicWrite(path, []byte(updated), 0o600)
	}
	var b strings.Builder
	b.Write(data)
	if len(data) > 0 && data[len(data)-1] != '\n' {
		b.WriteByte('\n')
	}
	b.WriteString("\n" + marker + "\n")
	for _, event := range grokEvents {
		fmt.Fprintf(&b, "\n[[hooks.%s]]\n  [[hooks.%s.hooks]]\n  type = \"command\"\n  command = %q\n  timeout = 5\n", event, event, shellCommand)
	}
	return atomicWrite(path, []byte(b.String()), 0o600)
}

func atomicWrite(path string, data []byte, mode os.FileMode) error {
	tmp, err := os.CreateTemp(filepath.Dir(path), ".burnrate-*.tmp")
	if err != nil {
		return err
	}
	name := tmp.Name()
	defer os.Remove(name)
	if err := tmp.Chmod(mode); err != nil {
		_ = tmp.Close()
		return err
	}
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(name, path)
}
