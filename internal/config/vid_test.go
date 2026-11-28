package config

import (
	"os"
	"path/filepath"
	"testing"
)

func TestHexVIDPID(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "t.toml")
	if err := os.WriteFile(path, []byte(`[device]
vid = 0x1500
pid = 0x3005
`), 0o644); err != nil {
		t.Fatal(err)
	}
	cfg, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Device.VID != 0x1500 || cfg.Device.PID != 0x3005 {
		t.Fatalf("vid=0x%x pid=0x%x", cfg.Device.VID, cfg.Device.PID)
	}
}
