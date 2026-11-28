package config

import (
	"fmt"
	"os"
	"strings"

	"github.com/ack3rs/burnrate/internal/layout"
)

// knownActionTypes are accepted values for press / flat action type.
// "alert" is a button mode (monitoring), not a press action type.
var knownActionTypes = map[string]bool{
	"":            true, // treat as none
	"none":        true,
	"hotkey":      true,
	"open":        true,
	"url":         true,
	"shell":       true,
	"applescript": true,
	"alert":       true, // button-level only; press must use [name.press]
}

// ValidateOptions controls how strict validation is.
type ValidateOptions struct {
	// CheckImages verifies image paths exist on disk.
	CheckImages bool
}

// Validate returns soft issues as warning strings.
// Load already fails hard on missing bindings / unknown sections.
func Validate(cfg *Config, opts ValidateOptions) []string {
	var warns []string
	if cfg == nil {
		return []string{"nil config"}
	}

	if len(cfg.Buttons) == 0 && len(cfg.Keys) == 0 {
		warns = append(warns, "no [buttons] bindings defined")
	}

	// Unreferenced definitions (helpful, not fatal).
	used := make(map[string]bool)
	for _, k := range cfg.Keys {
		used[k.Name] = true
	}
	for name := range cfg.Defs {
		if !used[name] {
			warns = append(warns, fmt.Sprintf("section [%s] is not bound in [buttons]", name))
		}
	}

	seen := make(map[int]bool)
	for _, k := range cfg.Keys {
		if k.ID < 1 || k.ID > 15 {
			warns = append(warns, fmt.Sprintf("key %q: id %d out of range 1–15", k.Name, k.ID))
			continue
		}
		if seen[k.ID] {
			warns = append(warns, fmt.Sprintf("duplicate key id %d", k.ID))
		}
		seen[k.ID] = true

		label := k.Name
		if k.Label != "" {
			label = fmt.Sprintf("%s (%s)", k.Name, k.Label)
		}

		if k.IsAlert {
			if k.PollCommand == "" {
				warns = append(warns, fmt.Sprintf("%s: alert missing command/poll (must print R,G,B)", label))
			}
			if k.IntervalSec < 0 {
				warns = append(warns, fmt.Sprintf("%s: interval must be >= 0", label))
			}
			// Press action is optional; validate if present.
			pt := strings.ToLower(strings.TrimSpace(k.Action.Type))
			if pt == "" || pt == "none" {
				// ok
			} else if pt == "alert" {
				warns = append(warns, fmt.Sprintf("%s: press action cannot be type=alert (use [name.press])", label))
			} else if !knownActionTypes[pt] {
				warns = append(warns, fmt.Sprintf("%s: unknown press type %q", label, k.Action.Type))
			} else {
				warns = append(warns, validatePressFields(label+" press", k.Action)...)
			}
			// Alerts paint from poll; frames/image optional as initial placeholder only.
			continue
		}

		t := strings.ToLower(strings.TrimSpace(k.Action.Type))
		if t == "" {
			t = "none"
		}
		if !knownActionTypes[t] {
			warns = append(warns, fmt.Sprintf("%s: unknown action type %q", label, k.Action.Type))
		}
		if t == "alert" {
			// Should have been resolved as IsAlert; treat as config bug.
			warns = append(warns, fmt.Sprintf("%s: type=alert not resolved as alert key", label))
		}
		warns = append(warns, validatePressFields(label, k.Action)...)

		if len(k.Frames) == 0 && k.Image == "" && k.Text == "" && t != "none" {
			warns = append(warns, fmt.Sprintf("%s: no frames, image, or text", label))
		}

		if opts.CheckImages {
			for i, path := range k.Frames {
				if path == "" {
					continue
				}
				if _, err := os.Stat(path); err != nil {
					warns = append(warns, fmt.Sprintf("%s: frames[%d] %q: %v", label, i, path, err))
				}
			}
			if k.Image != "" && len(k.Frames) == 0 {
				if _, err := os.Stat(k.Image); err != nil {
					warns = append(warns, fmt.Sprintf("%s: image %q: %v", label, k.Image, err))
				}
			}
		}
	}

	if cfg.Global.Brightness < 0 || cfg.Global.Brightness > 100 {
		warns = append(warns, fmt.Sprintf("global.brightness %d out of range 0–100", cfg.Global.Brightness))
	}
	if cfg.Global.FrameMS < 0 {
		warns = append(warns, fmt.Sprintf("global.frame_ms %d must be >= 0", cfg.Global.FrameMS))
	}
	if cfg.Global.AlertInterval < 0 {
		warns = append(warns, fmt.Sprintf("global.alert_interval %d must be >= 0", cfg.Global.AlertInterval))
	}

	seenStrip := make(map[int]bool)
	for i, s := range cfg.Strip {
		if s.ID < 1 || s.ID > layout.StripCount {
			warns = append(warns, fmt.Sprintf("strip[%d]: id %d out of range 1–%d", i, s.ID, layout.StripCount))
			continue
		}
		if seenStrip[s.ID] {
			warns = append(warns, fmt.Sprintf("duplicate strip id %d", s.ID))
		}
		seenStrip[s.ID] = true
		if opts.CheckImages && s.Image != "" {
			if _, err := os.Stat(s.Image); err != nil {
				warns = append(warns, fmt.Sprintf("strip %d: image %q: %v", s.ID, s.Image, err))
			}
		}
		if s.Image == "" && s.Text == "" {
			warns = append(warns, fmt.Sprintf("strip %d: no image or text", s.ID))
		}
	}

	if opts.CheckImages && cfg.Side.Image != "" {
		if _, err := os.Stat(cfg.Side.Image); err != nil {
			warns = append(warns, fmt.Sprintf("side.image %q: %v", cfg.Side.Image, err))
		}
	}

	return warns
}

func validatePressFields(label string, a Action) []string {
	var warns []string
	t := strings.ToLower(strings.TrimSpace(a.Type))
	if t == "" {
		t = "none"
	}
	switch t {
	case "hotkey":
		if len(a.Keys) == 0 {
			warns = append(warns, fmt.Sprintf("%s: hotkey action missing keys", label))
		}
	case "open":
		if a.Path == "" {
			warns = append(warns, fmt.Sprintf("%s: open action missing path", label))
		}
	case "url":
		if a.URL == "" {
			warns = append(warns, fmt.Sprintf("%s: url action missing url", label))
		}
	case "shell":
		if a.Command == "" {
			warns = append(warns, fmt.Sprintf("%s: shell action missing command", label))
		}
	case "applescript":
		if a.Script == "" && a.Command == "" {
			warns = append(warns, fmt.Sprintf("%s: applescript action missing script", label))
		}
	}
	return warns
}
