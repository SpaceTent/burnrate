package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestLoadExample(t *testing.T) {
	path := filepath.Join("..", "..", "configs", "example.toml")
	if _, err := os.Stat(path); err != nil {
		t.Skip("example.toml not found (run from module root)")
	}
	cfg, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if len(cfg.Keys) == 0 {
		t.Fatal("expected resolved keys from [buttons]")
	}
	if len(cfg.Keys) != 15 {
		t.Fatalf("keys=%d want 15", len(cfg.Keys))
	}
	mute := cfg.KeyByID(1)
	if mute == nil || mute.Name != "mute" {
		t.Fatalf("button-1: %+v", mute)
	}
	if mute.Action.Type != "hotkey" || len(mute.Action.Keys) == 0 {
		t.Fatalf("mute action: %+v", mute.Action)
	}
	if len(mute.Frames) != 1 || mute.Image == "" {
		t.Fatalf("mute frames/image: frames=%v image=%q", mute.Frames, mute.Image)
	}

	warns := Validate(cfg, ValidateOptions{CheckImages: false})
	for _, w := range warns {
		// missing icon files are expected in the example when CheckImages is off;
		// "no frames" on empty is ok as a warning
		t.Log("warning:", w)
	}
}

func TestParseButtonsAndDefs(t *testing.T) {
	toml := `
[buttons]
button-1 = "mute"
button-2 = "obs"

[mute]
label = "Mute"
frames = ["a.png", "b.png"]
frame_ms = 100
type = "hotkey"
keys = ["cmd", "m"]

[obs]
label = "OBS"
image = "obs.png"
type = "open"
path = "/Applications/OBS.app"
`
	cfg, err := Parse([]byte(toml))
	if err != nil {
		t.Fatal(err)
	}
	if len(cfg.Keys) != 2 {
		t.Fatalf("keys=%d", len(cfg.Keys))
	}
	k1 := cfg.KeyByID(1)
	if k1 == nil || k1.Name != "mute" || len(k1.Frames) != 2 || k1.FrameMS != 100 {
		t.Fatalf("key1=%+v", k1)
	}
	if k1.Action.Type != "hotkey" || k1.Action.Keys[0] != "cmd" {
		t.Fatalf("action=%+v", k1.Action)
	}
	k2 := cfg.KeyByID(2)
	if k2 == nil || k2.Image != "obs.png" || k2.Action.Path == "" {
		t.Fatalf("key2=%+v", k2)
	}
}

func TestParseUnknownBinding(t *testing.T) {
	_, err := Parse([]byte(`
[buttons]
button-1 = "missing"
`))
	if err == nil || !strings.Contains(err.Error(), "unknown section") {
		t.Fatalf("err=%v", err)
	}
}

func TestParseDuplicateSlot(t *testing.T) {
	_, err := Parse([]byte(`
[buttons]
button-1 = "a"
"1" = "b"

[a]
type = "none"
[b]
type = "none"
`))
	if err == nil || !strings.Contains(err.Error(), "twice") {
		t.Fatalf("err=%v", err)
	}
}

func TestParseButtonSlotAliases(t *testing.T) {
	cfg, err := Parse([]byte(`
[buttons]
button_3 = "x"
key-5 = "y"

[x]
type = "none"
text = "X"
[y]
type = "none"
text = "Y"
`))
	if err != nil {
		t.Fatal(err)
	}
	if cfg.KeyByID(3) == nil || cfg.KeyByID(5) == nil {
		t.Fatalf("keys=%+v", cfg.Keys)
	}
}

func TestNestedActionStillWorks(t *testing.T) {
	cfg, err := Parse([]byte(`
[buttons]
button-1 = "nested"

[nested]
label = "N"
frames = ["n.png"]
[nested.action]
type = "url"
url = "https://example.com"
`))
	if err != nil {
		t.Fatal(err)
	}
	k := cfg.KeyByID(1)
	if k.Action.Type != "url" || k.Action.URL != "https://example.com" {
		t.Fatalf("action=%+v", k.Action)
	}
}

func TestValidateStripIDs(t *testing.T) {
	cfg := &Config{
		Strip: []Strip{
			{ID: 1, Text: "A"},
			{ID: 9, Text: "bad"},
			{ID: 1, Text: "dup"},
		},
	}
	warns := Validate(cfg, ValidateOptions{})
	if len(warns) < 2 {
		t.Fatalf("expected strip range + duplicate warnings, got %v", warns)
	}
}

func TestParseButtonSlot(t *testing.T) {
	cases := map[string]int{
		"button-1":  1,
		"button_15": 15,
		"1":         1,
		"key-7":     7,
	}
	for in, want := range cases {
		got, err := parseButtonSlot(in)
		if err != nil || got != want {
			t.Fatalf("%q → %d %v want %d", in, got, err, want)
		}
	}
	if _, err := parseButtonSlot("button-99"); err == nil {
		t.Fatal("expected range error")
	}
}

func TestParseAlertWithPress(t *testing.T) {
	cfg, err := Parse([]byte(`
[global]
alert_interval = 30

[buttons]
button-1 = "api"

[api]
label = "API"
type = "alert"
command = "echo 255,0,0"
interval = 45
[api.press]
type = "url"
url = "https://status.example.com"
`))
	if err != nil {
		t.Fatal(err)
	}
	k := cfg.KeyByID(1)
	if k == nil || !k.IsAlert {
		t.Fatalf("key=%+v", k)
	}
	if k.PollCommand != "echo 255,0,0" {
		t.Fatalf("poll=%q", k.PollCommand)
	}
	if k.IntervalSec != 45 {
		t.Fatalf("interval=%d", k.IntervalSec)
	}
	if k.Action.Type != "url" || k.Action.URL == "" {
		t.Fatalf("press action=%+v", k.Action)
	}
	if cfg.EffectiveAlertInterval(*k) != 45 {
		t.Fatalf("effective=%d", cfg.EffectiveAlertInterval(*k))
	}
	if warns := Validate(cfg, ValidateOptions{}); len(warns) != 0 {
		t.Fatalf("warns=%v", warns)
	}
}

func TestParseAlertUsesPollAlias(t *testing.T) {
	cfg, err := Parse([]byte(`
[buttons]
button-2 = "x"
[x]
type = "alert"
poll = "echo 0,255,0"
`))
	if err != nil {
		t.Fatal(err)
	}
	k := cfg.KeyByID(2)
	if !k.IsAlert || k.PollCommand != "echo 0,255,0" {
		t.Fatalf("%+v", k)
	}
	if cfg.EffectiveAlertInterval(*k) != DefaultAlertIntervalSec {
		t.Fatalf("default interval=%d", cfg.EffectiveAlertInterval(*k))
	}
}
