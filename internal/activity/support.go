package activity

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
)

// AppName names the per-user support folder.
const AppName = "BurnRate"

// legacyAppName and legacyHookPrefix are the project's former names. Data and
// hook entries left under them are migrated or removed automatically.
const (
	legacyAppName    = "Streonor"
	legacyHookPrefix = "streonor-hook-"
)

var migrateOnce sync.Once

// SupportDir returns ~/Library/Application Support/BurnRate. On first use it
// copies the board layout and hook event log from the former support folder
// when the new folder doesn't have them yet.
func SupportDir() (string, error) {
	base, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	dir := filepath.Join(base, AppName)
	migrateOnce.Do(func() {
		legacy := filepath.Join(base, legacyAppName)
		if _, err := os.Stat(legacy); err != nil {
			return
		}
		if err := os.MkdirAll(dir, 0o700); err != nil {
			return
		}
		for _, name := range []string{"board.json", "events.jsonl"} {
			dst := filepath.Join(dir, name)
			if _, err := os.Stat(dst); !errors.Is(err, os.ErrNotExist) {
				continue
			}
			_ = copyFile(filepath.Join(legacy, name), dst)
		}
	})
	return dir, nil
}

// removeLegacyJSONHooks drops hook commands that point at the former hook
// binaries from a Claude Code or Codex hooks file, keeping everything else.
func removeLegacyJSONHooks(path string) error {
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil || !bytes.Contains(data, []byte(legacyHookPrefix)) {
		return err
	}
	root := map[string]json.RawMessage{}
	if err := json.Unmarshal(data, &root); err != nil {
		return err
	}
	hooks := map[string][]map[string]json.RawMessage{}
	if err := json.Unmarshal(root["hooks"], &hooks); err != nil {
		return err
	}
	for event, groups := range hooks {
		var keptGroups []map[string]json.RawMessage
		for _, group := range groups {
			var entries []map[string]json.RawMessage
			if json.Unmarshal(group["hooks"], &entries) == nil && len(entries) > 0 {
				var kept []map[string]json.RawMessage
				for _, entry := range entries {
					var command string
					_ = json.Unmarshal(entry["command"], &command)
					if !strings.Contains(command, legacyHookPrefix) {
						kept = append(kept, entry)
					}
				}
				if len(kept) == 0 {
					continue
				}
				if len(kept) != len(entries) {
					encoded, err := json.Marshal(kept)
					if err != nil {
						return err
					}
					group["hooks"] = encoded
				}
			}
			keptGroups = append(keptGroups, group)
		}
		if len(keptGroups) == 0 {
			delete(hooks, event)
		} else {
			hooks[event] = keptGroups
		}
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
	mode := os.FileMode(0o600)
	if st, err := os.Stat(path); err == nil {
		mode = st.Mode().Perm()
	}
	return atomicWrite(path, append(result, '\n'), mode)
}

var (
	legacyGrokMarker = regexp.MustCompile(`\n?# ` + legacyAppName + ` lifecycle hooks\n`)
	legacyGrokBlock  = regexp.MustCompile(`\n?\[\[hooks\.\w+\]\]\n  \[\[hooks\.\w+\.hooks\]\]\n  type = "command"\n  command = "[^"\n]*` + legacyHookPrefix + `[^\n]*\n  timeout = 5\n`)
)

// removeLegacyGrokHooks deletes the block the former name appended to Grok's
// config.toml.
func removeLegacyGrokHooks(path string) error {
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil || !bytes.Contains(data, []byte(legacyHookPrefix)) {
		return err
	}
	cleaned := legacyGrokBlock.ReplaceAll(data, nil)
	cleaned = legacyGrokMarker.ReplaceAll(cleaned, []byte("\n"))
	return atomicWrite(path, cleaned, 0o600)
}
