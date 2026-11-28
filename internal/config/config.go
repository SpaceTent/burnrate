package config

import (
	"fmt"
	"os"
	"strconv"
	"strings"

	"github.com/pelletier/go-toml/v2"
)

// Reserved top-level TOML tables that are not button definitions.
var reservedTables = map[string]bool{
	"device":  true,
	"global":  true,
	"buttons": true,
	"side":    true,
	"strip":   true,
	// legacy / ignored if present
	"keys": true,
}

// Config is the root deck configuration after load + resolve.
type Config struct {
	Device Device `toml:"device"`
	Global Global `toml:"global"`

	// Buttons maps physical slots to definition names.
	// Keys are "button-1" … "button-15" (also accepts "1" or "button_1").
	// Values are names of top-level definition sections (e.g. "mute").
	Buttons map[string]string `toml:"buttons"`

	// Defs is every named button section found in the file (e.g. [mute]).
	Defs map[string]ButtonDef `toml:"-"`

	// Keys is the resolved physical key list (id 1–15) built from Buttons + Defs.
	// Prefer KeyByID for lookups; this is what apply/runtime iterate.
	Keys []Key `toml:"-"`

	// Strip is the right-side mini display (3 zones, not keys).
	Strip []Strip `toml:"strip"`
	Side  Side    `toml:"side"`
}

// Side is an optional full-height image for the right mini display.
type Side struct {
	Image string `toml:"image"`
	Label string `toml:"label"`
}

// Strip describes one zone of the right mini display (1 = top, 3 = bottom).
type Strip struct {
	ID    int    `toml:"id"`
	Label string `toml:"label"`
	Image string `toml:"image"`
	Text  string `toml:"text"`
	BG    string `toml:"bg"`
	FG    string `toml:"fg"`
}

// Device selects which USB device to open.
type Device struct {
	VID    int    `toml:"vid"`
	PID    int    `toml:"pid"`
	Serial string `toml:"serial"`
}

// DefaultAlertIntervalSec is used when type=alert and interval is unset.
const DefaultAlertIntervalSec = 60

// Global settings applied to the whole deck.
type Global struct {
	Brightness        int    `toml:"brightness"`
	ClearUnconfigured bool   `toml:"clear_unconfigured"`
	DefaultPage       string `toml:"default_page"`
	// FrameMS is the default interval between animation frames (milliseconds).
	// Per-button frame_ms overrides this. 0 = use runtime default later.
	FrameMS int `toml:"frame_ms"`
	// AlertInterval is the default poll period in seconds for type=alert buttons.
	AlertInterval int `toml:"alert_interval"`
}

// ButtonDef is one named button section (e.g. [mute]).
// Action fields live flat in the same table for a single self-contained section.
type ButtonDef struct {
	Label string `toml:"label"`

	// Frames is the ordered list of image paths for this key (static = one entry).
	Frames []string `toml:"frames"`
	// FrameMS is optional ms between frames for this button (0 = use global).
	FrameMS int `toml:"frame_ms"`

	// Image is a convenience for a single static icon (same as frames = [image]).
	Image string `toml:"image"`
	Text  string `toml:"text"`
	BG    string `toml:"bg"`
	FG    string `toml:"fg"`

	// Flat action fields (preferred — all in one section).
	// type = "alert" enables monitoring: command/poll returns "R,G,B" periodically.
	Type    string   `toml:"type"` // hotkey | open | url | shell | applescript | none | alert
	Keys    []string `toml:"keys"`
	Path    string   `toml:"path"`
	URL     string   `toml:"url"`
	Command string   `toml:"command"`
	Script  string   `toml:"script"`
	Cwd     string   `toml:"cwd"`

	// Alert / monitoring fields (when type = "alert").
	// Poll is an optional alias for the RGB command; if empty, Command is used.
	Poll string `toml:"poll"`
	// Interval is poll period in seconds (0 = global.alert_interval or 60).
	Interval int `toml:"interval"`

	// Nested [name.action] is also accepted and merged over flat fields if set.
	Action Action `toml:"action"`
	// Nested [name.press] is the press action for type=alert (display is driven by poll).
	Press Action `toml:"press"`
}

// Key is a resolved physical key (binding + definition).
type Key struct {
	ID      int      // physical 1–15
	Name    string   // definition section name (e.g. "mute")
	Label   string   `toml:"label"`
	Frames  []string `toml:"frames"`
	FrameMS int      `toml:"frame_ms"`
	Image   string   `toml:"image"` // first frame / single image convenience
	Text    string   `toml:"text"`
	BG      string   `toml:"bg"`
	FG      string   `toml:"fg"`
	Action  Action   `toml:"action"` // host action on key press

	// Alert monitoring (type=alert at resolve time).
	IsAlert     bool
	PollCommand string // shell command; stdout must be R,G,B
	IntervalSec int    // poll period in seconds
	PollCwd     string
}

// Action is a host-side behavior for a key press.
type Action struct {
	Type    string   `toml:"type"` // hotkey | open | url | shell | applescript | none
	Keys    []string `toml:"keys"`
	Path    string   `toml:"path"`
	URL     string   `toml:"url"`
	Command string   `toml:"command"`
	Script  string   `toml:"script"`
	Cwd     string   `toml:"cwd"`
}

// Load reads and resolves a TOML deck config.
//
// Expected shape:
//
//	[buttons]
//	button-1 = "mute"
//
//	[mute]
//	label = "Mute"
//	frames = ["icons/mute.png"]
//	type = "hotkey"
//	keys = ["cmd", "shift", "m"]
func Load(path string) (*Config, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("read config: %w", err)
	}
	return Parse(data)
}

// Parse unmarshals TOML bytes into a resolved Config.
func Parse(data []byte) (*Config, error) {
	// First pass: known fixed tables.
	var cfg Config
	if err := toml.Unmarshal(data, &cfg); err != nil {
		return nil, fmt.Errorf("parse config: %w", err)
	}
	if cfg.Buttons == nil {
		cfg.Buttons = map[string]string{}
	}

	// Second pass: full document as map so we can pick up named button sections.
	var root map[string]any
	if err := toml.Unmarshal(data, &root); err != nil {
		return nil, fmt.Errorf("parse config root: %w", err)
	}

	cfg.Defs = make(map[string]ButtonDef)
	for name, val := range root {
		if reservedTables[strings.ToLower(name)] {
			continue
		}
		// Only tables become button defs (skip stray scalars).
		tbl, ok := val.(map[string]any)
		if !ok {
			continue
		}
		def, err := decodeButtonDef(tbl)
		if err != nil {
			return nil, fmt.Errorf("section [%s]: %w", name, err)
		}
		cfg.Defs[name] = def
	}

	if err := cfg.resolveKeys(); err != nil {
		return nil, err
	}
	return &cfg, nil
}

func decodeButtonDef(tbl map[string]any) (ButtonDef, error) {
	// Re-encode the table fragment so we can use typed Unmarshal.
	raw, err := toml.Marshal(tbl)
	if err != nil {
		return ButtonDef{}, err
	}
	var def ButtonDef
	if err := toml.Unmarshal(raw, &def); err != nil {
		return ButtonDef{}, err
	}
	return def, nil
}

// resolveKeys builds cfg.Keys from [buttons] bindings and named sections.
func (c *Config) resolveKeys() error {
	c.Keys = nil
	if len(c.Buttons) == 0 {
		return nil
	}

	seenID := make(map[int]string)
	for slot, defName := range c.Buttons {
		id, err := parseButtonSlot(slot)
		if err != nil {
			return fmt.Errorf("buttons.%s: %w", slot, err)
		}
		if prev, ok := seenID[id]; ok {
			return fmt.Errorf("buttons: physical key %d bound twice (%q and %q)", id, prev, slot)
		}
		seenID[id] = slot

		defName = strings.TrimSpace(defName)
		if defName == "" {
			return fmt.Errorf("buttons.%s: empty definition name", slot)
		}
		def, ok := c.Defs[defName]
		if !ok {
			return fmt.Errorf("buttons.%s: unknown section [%s]", slot, defName)
		}

		key := keyFromDef(id, defName, def)
		c.Keys = append(c.Keys, key)
	}

	// Stable order by physical id for apply/logging.
	sortKeysByID(c.Keys)
	return nil
}

func keyFromDef(id int, name string, def ButtonDef) Key {
	frames := append([]string(nil), def.Frames...)
	if len(frames) == 0 && def.Image != "" {
		frames = []string{def.Image}
	}
	image := def.Image
	if image == "" && len(frames) > 0 {
		image = frames[0]
	}

	defType := strings.ToLower(strings.TrimSpace(def.Type))
	if defType == "alert" {
		poll := strings.TrimSpace(def.Poll)
		if poll == "" {
			poll = strings.TrimSpace(def.Command)
		}
		return Key{
			ID:          id,
			Name:        name,
			Label:       def.Label,
			Frames:      frames,
			FrameMS:     def.FrameMS,
			Image:       image,
			Text:        def.Text,
			BG:          def.BG,
			FG:          def.FG,
			IsAlert:     true,
			PollCommand: poll,
			IntervalSec: def.Interval,
			PollCwd:     def.Cwd,
			Action:      mergePressAction(def),
		}
	}

	return Key{
		ID:      id,
		Name:    name,
		Label:   def.Label,
		Frames:  frames,
		FrameMS: def.FrameMS,
		Image:   image,
		Text:    def.Text,
		BG:      def.BG,
		FG:      def.FG,
		Action:  mergeAction(def),
	}
}

// mergePressAction builds the key-press action for type=alert buttons.
// Prefer [name.press]; else [name.action] if it is not itself type=alert.
func mergePressAction(def ButtonDef) Action {
	a := def.Press
	if a.Type == "" && len(a.Keys) == 0 && a.Path == "" && a.URL == "" && a.Command == "" && a.Script == "" {
		// Fall back to nested action only when it looks like a real press action.
		if strings.ToLower(strings.TrimSpace(def.Action.Type)) != "alert" {
			a = def.Action
		}
	}
	if a.Type == "" {
		a.Type = "none"
	}
	return a
}

// mergeAction prefers nested [section.action] fields when set, else flat fields.
func mergeAction(def ButtonDef) Action {
	a := def.Action
	// Fill empty nested fields from flat button fields.
	if a.Type == "" {
		a.Type = def.Type
	}
	if len(a.Keys) == 0 {
		a.Keys = def.Keys
	}
	if a.Path == "" {
		a.Path = def.Path
	}
	if a.URL == "" {
		a.URL = def.URL
	}
	if a.Command == "" {
		a.Command = def.Command
	}
	if a.Script == "" {
		a.Script = def.Script
	}
	if a.Cwd == "" {
		a.Cwd = def.Cwd
	}
	if a.Type == "" {
		a.Type = "none"
	}
	return a
}

// EffectiveAlertInterval returns the poll period for an alert key.
func (c *Config) EffectiveAlertInterval(k Key) int {
	if k.IntervalSec > 0 {
		return k.IntervalSec
	}
	if c != nil && c.Global.AlertInterval > 0 {
		return c.Global.AlertInterval
	}
	return DefaultAlertIntervalSec
}

// AlertKeys returns all keys with type=alert.
func (c *Config) AlertKeys() []Key {
	if c == nil {
		return nil
	}
	var out []Key
	for _, k := range c.Keys {
		if k.IsAlert {
			out = append(out, k)
		}
	}
	return out
}

// parseButtonSlot maps "button-1", "button_1", or "1" → physical id 1–15.
func parseButtonSlot(s string) (int, error) {
	s = strings.ToLower(strings.TrimSpace(s))
	s = strings.ReplaceAll(s, "_", "-")
	switch {
	case strings.HasPrefix(s, "button-"):
		s = strings.TrimPrefix(s, "button-")
	case strings.HasPrefix(s, "key-"):
		s = strings.TrimPrefix(s, "key-")
	}
	n, err := strconv.Atoi(s)
	if err != nil {
		return 0, fmt.Errorf("invalid button slot %q (want button-1 … button-15)", s)
	}
	if n < 1 || n > 15 {
		return 0, fmt.Errorf("button slot %d out of range 1–15", n)
	}
	return n, nil
}

func sortKeysByID(keys []Key) {
	// small N — insertion style
	for i := 1; i < len(keys); i++ {
		j := i
		for j > 0 && keys[j-1].ID > keys[j].ID {
			keys[j-1], keys[j] = keys[j], keys[j-1]
			j--
		}
	}
}

// KeyByID returns the resolved key with the given physical id, or nil.
func (c *Config) KeyByID(id int) *Key {
	for i := range c.Keys {
		if c.Keys[i].ID == id {
			return &c.Keys[i]
		}
	}
	return nil
}

// StripByID returns the strip zone with the given id (1–3), or nil.
func (c *Config) StripByID(id int) *Strip {
	for i := range c.Strip {
		if c.Strip[i].ID == id {
			return &c.Strip[i]
		}
	}
	return nil
}

// Def returns a named button definition, or false if missing.
func (c *Config) Def(name string) (ButtonDef, bool) {
	d, ok := c.Defs[name]
	return d, ok
}

// EffectiveFrameMS returns the animation interval for a key (ms), or 0 if unset.
func (c *Config) EffectiveFrameMS(k Key) int {
	if k.FrameMS > 0 {
		return k.FrameMS
	}
	return c.Global.FrameMS
}
