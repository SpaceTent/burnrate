package actions

import (
	"context"
	"fmt"
	"log/slog"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"time"

	"github.com/ack3rs/burnrate/internal/config"
)

// Options control action safety and dry-run.
type Options struct {
	AllowShell bool
	DryRun     bool
	Logger     *slog.Logger
	Timeout    time.Duration
}

// Executor runs key actions on the host.
type Executor struct {
	opts Options
}

// NewExecutor builds an Executor with defaults.
func NewExecutor(opts Options) *Executor {
	if opts.Logger == nil {
		opts.Logger = slog.Default()
	}
	if opts.Timeout <= 0 {
		opts.Timeout = 30 * time.Second
	}
	return &Executor{opts: opts}
}

// Run executes the press action for a key.
// For type=alert buttons, Action is the optional [name.press] handler; the
// poll command is not run here (see PollRGB).
func (e *Executor) Run(ctx context.Context, key config.Key) error {
	t := strings.ToLower(strings.TrimSpace(key.Action.Type))
	if t == "" || t == "alert" {
		t = "none"
	}

	if e.opts.DryRun {
		e.opts.Logger.Info("dry-run action", "key", key.ID, "type", t, "label", key.Label, "alert", key.IsAlert)
		return nil
	}

	switch t {
	case "none":
		return nil
	case "hotkey":
		return e.hotkey(ctx, key.Action.Keys)
	case "open":
		return e.open(ctx, key.Action.Path)
	case "url":
		return e.open(ctx, key.Action.URL)
	case "shell":
		if !e.opts.AllowShell {
			return fmt.Errorf("shell actions disabled (pass --allow-shell)")
		}
		return e.shell(ctx, key.Action.Command, key.Action.Cwd)
	case "applescript":
		script := key.Action.Script
		if script == "" {
			script = key.Action.Command
		}
		return e.applescript(ctx, script)
	default:
		return fmt.Errorf("unknown action type %q", key.Action.Type)
	}
}

// RGB is a 0–255 color triple from an alert poll command.
type RGB struct {
	R, G, B uint8
}

// PollRGB runs a shell command and parses stdout as "R,G,B" (0–255 each).
// Also accepts "#RRGGBB". Non-zero exit or unparseable output is an error.
// Requires AllowShell (same gate as shell press actions).
func (e *Executor) PollRGB(ctx context.Context, command, cwd string) (RGB, error) {
	if command == "" {
		return RGB{}, fmt.Errorf("alert: empty poll command")
	}
	if e.opts.DryRun {
		e.opts.Logger.Info("dry-run alert poll", "command", command)
		return RGB{R: 0, G: 200, B: 0}, nil
	}
	if !e.opts.AllowShell {
		return RGB{}, fmt.Errorf("alert poll requires --allow-shell")
	}

	ctx, cancel := context.WithTimeout(ctx, e.opts.Timeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, "/bin/zsh", "-c", command)
	if cwd != "" {
		cmd.Dir = expandHome(cwd)
	}
	out, err := cmd.Output()
	if err != nil {
		// Prefer stderr from ExitError if present.
		msg := bytesTrim(out)
		if ee, ok := err.(*exec.ExitError); ok && len(ee.Stderr) > 0 {
			msg = bytesTrim(ee.Stderr)
		}
		return RGB{}, fmt.Errorf("alert poll: %w (%s)", err, msg)
	}
	rgb, err := ParseRGB(string(out))
	if err != nil {
		return RGB{}, err
	}
	return rgb, nil
}

// ParseRGB parses "R,G,B" or "#RRGGBB" from command output (first non-empty line).
func ParseRGB(s string) (RGB, error) {
	s = strings.TrimSpace(s)
	if s == "" {
		return RGB{}, fmt.Errorf("alert: empty output (want R,G,B)")
	}
	// Use first line only.
	if i := strings.IndexAny(s, "\r\n"); i >= 0 {
		s = strings.TrimSpace(s[:i])
	}

	if strings.HasPrefix(s, "#") {
		hex := strings.TrimPrefix(s, "#")
		if len(hex) != 6 {
			return RGB{}, fmt.Errorf("alert: bad hex color %q (want #RRGGBB)", s)
		}
		var n uint64
		n, err := strconv.ParseUint(hex, 16, 32)
		if err != nil {
			return RGB{}, fmt.Errorf("alert: bad hex color %q: %w", s, err)
		}
		return RGB{
			R: uint8((n >> 16) & 0xff),
			G: uint8((n >> 8) & 0xff),
			B: uint8(n & 0xff),
		}, nil
	}

	// "255,0,0" or "255, 0, 0"
	parts := strings.Split(s, ",")
	if len(parts) != 3 {
		return RGB{}, fmt.Errorf("alert: bad RGB %q (want R,G,B)", s)
	}
	var vals [3]int
	for i, p := range parts {
		p = strings.TrimSpace(p)
		n, err := strconv.Atoi(p)
		if err != nil {
			return RGB{}, fmt.Errorf("alert: bad RGB component %q in %q", p, s)
		}
		if n < 0 || n > 255 {
			return RGB{}, fmt.Errorf("alert: RGB component %d out of range 0–255", n)
		}
		vals[i] = n
	}
	return RGB{R: uint8(vals[0]), G: uint8(vals[1]), B: uint8(vals[2])}, nil
}

func (e *Executor) open(ctx context.Context, target string) error {
	if target == "" {
		return fmt.Errorf("open: empty path/url")
	}
	ctx, cancel := context.WithTimeout(ctx, e.opts.Timeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, "open", target)
	out, err := cmd.CombinedOutput()
	if err != nil {
		return fmt.Errorf("open %q: %w (%s)", target, err, bytesTrim(out))
	}
	return nil
}

func (e *Executor) shell(ctx context.Context, command, cwd string) error {
	if command == "" {
		return fmt.Errorf("shell: empty command")
	}
	ctx, cancel := context.WithTimeout(ctx, e.opts.Timeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, "/bin/zsh", "-c", command)
	if cwd != "" {
		cmd.Dir = expandHome(cwd)
	}
	out, err := cmd.CombinedOutput()
	if err != nil {
		return fmt.Errorf("shell: %w (%s)", err, bytesTrim(out))
	}
	if len(out) > 0 {
		e.opts.Logger.Debug("shell output", "out", string(out))
	}
	return nil
}

func (e *Executor) applescript(ctx context.Context, script string) error {
	if script == "" {
		return fmt.Errorf("applescript: empty script")
	}
	ctx, cancel := context.WithTimeout(ctx, e.opts.Timeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, "osascript", "-e", script)
	out, err := cmd.CombinedOutput()
	if err != nil {
		return fmt.Errorf("applescript: %w (%s)", err, bytesTrim(out))
	}
	return nil
}

func (e *Executor) hotkey(ctx context.Context, keys []string) error {
	if len(keys) == 0 {
		return fmt.Errorf("hotkey: no keys")
	}
	// Stub: use osascript keystroke as a portable-enough first step.
	// Replace with CGEvent cgo for reliability (modifier timing, non-ASCII).
	stroke, mods, err := keysToAppleScript(keys)
	if err != nil {
		return err
	}
	script := fmt.Sprintf(`tell application "System Events" to keystroke %s%s`, stroke, mods)
	return e.applescript(ctx, script)
}

func keysToAppleScript(keys []string) (stroke string, usingClause string, err error) {
	var mods []string
	var main string
	for _, k := range keys {
		switch strings.ToLower(k) {
		case "cmd", "command", "meta":
			mods = append(mods, "command down")
		case "shift":
			mods = append(mods, "shift down")
		case "alt", "option":
			mods = append(mods, "option down")
		case "ctrl", "control":
			mods = append(mods, "control down")
		default:
			if main != "" {
				return "", "", fmt.Errorf("hotkey: multiple non-modifier keys not supported yet")
			}
			main = k
		}
	}
	if main == "" {
		return "", "", fmt.Errorf("hotkey: missing main key")
	}
	// Single character or named key — quote for AppleScript string.
	if len(main) == 1 {
		stroke = fmt.Sprintf("%q", main)
	} else {
		// Named keys (return, escape, …) need key code mapping later.
		stroke = fmt.Sprintf("%q", main)
	}
	if len(mods) > 0 {
		usingClause = " using {" + strings.Join(mods, ", ") + "}"
	}
	return stroke, usingClause, nil
}

func expandHome(p string) string {
	if strings.HasPrefix(p, "~/") {
		home, err := os.UserHomeDir()
		if err == nil {
			return home + p[1:]
		}
	}
	return p
}

func bytesTrim(b []byte) string {
	s := strings.TrimSpace(string(b))
	if len(s) > 200 {
		return s[:200] + "…"
	}
	return s
}
