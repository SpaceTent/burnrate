package image

import (
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"testing"

	"github.com/ack3rs/burnrate/internal/config"
)

func writeTempSolidPNG(t *testing.T, w, h int) (string, error) {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			// Vertical gradient so zones differ slightly
			c := uint8(y * 255 / h)
			img.Set(x, y, color.RGBA{R: c, G: 40, B: 80, A: 255})
		}
	}
	dir := t.TempDir()
	path := filepath.Join(dir, "side.png")
	f, err := os.Create(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	if err := png.Encode(f, img); err != nil {
		return "", err
	}
	return path, nil
}

func TestRenderTextJPEGSize(t *testing.T) {
	b, err := RenderText("A", "#112233", "#ffffff", DefaultOptions(100))
	if err != nil {
		t.Fatal(err)
	}
	if len(b) < 100 {
		t.Fatalf("jpeg too small: %d", len(b))
	}
	// JPEG SOI
	if b[0] != 0xFF || b[1] != 0xD8 {
		t.Fatalf("not jpeg: %x", b[:4])
	}
}

func TestPrepareKeyNone(t *testing.T) {
	b, err := PrepareKey(config.Key{ID: 1}, 100)
	if err != nil || b != nil {
		t.Fatalf("got %v %v", len(b), err)
	}
}

func TestPrepareStripText(t *testing.T) {
	b, err := PrepareStrip(config.Strip{ID: 1, Text: "OK", BG: "#000000", FG: "#ffffff"}, DefaultStripSize)
	if err != nil {
		t.Fatal(err)
	}
	if len(b) < 50 || b[0] != 0xFF || b[1] != 0xD8 {
		t.Fatalf("bad jpeg: len=%d head=%x", len(b), b[:min(4, len(b))])
	}
}

func TestPrepareSidePanelSplitsThreeZones(t *testing.T) {
	path, err := writeTempSolidPNG(t, 40, 120)
	if err != nil {
		t.Fatal(err)
	}
	parts, err := PrepareSidePanel(path, 20)
	if err != nil {
		t.Fatal(err)
	}
	for i, p := range parts {
		if len(p) < 20 || p[0] != 0xFF || p[1] != 0xD8 {
			t.Fatalf("zone %d bad jpeg len=%d", i+1, len(p))
		}
	}
}

func TestSolidRGBAndAlertError(t *testing.T) {
	opts := DefaultOptions(50)
	b, err := SolidRGB(255, 0, 0, opts)
	if err != nil || b[0] != 0xFF || b[1] != 0xD8 {
		t.Fatalf("solid: %v len=%d", err, len(b))
	}
	e, err := AlertError(opts)
	if err != nil || e[0] != 0xFF {
		t.Fatalf("error tile: %v", err)
	}
	// Alert key without frames gets placeholder via PrepareKey
	ph, err := PrepareKey(config.Key{ID: 1, IsAlert: true}, 50)
	if err != nil || ph == nil {
		t.Fatalf("placeholder: %v %v", ph, err)
	}
}

func TestFormatTokens(t *testing.T) {
	for n, want := range map[int64]string{0: "0", 950: "950", 3400: "3.4K", 122_000: "122K", 3_700_000: "3.7M", 198_000_000: "198M", 1_200_000_000: "1.2B"} {
		if got := FormatTokens(n); got != want {
			t.Errorf("FormatTokens(%d)=%q want %q", n, got, want)
		}
	}
}

func TestRenderSparklineTile(t *testing.T) {
	opts := DefaultOptions(DefaultKeySize)
	opts.BottomBlackRows = 4
	bands := []SparklineBand{{Label: "1H", Values: []int64{0, 5, 10}}, {Label: "1D"}, {Label: "1W", Values: []int64{1}}}
	if b, err := RenderSparklineTile(bands, "#2C211D", "#E79B67", opts); err != nil || len(b) == 0 {
		t.Fatalf("render: %v", err)
	}
}
