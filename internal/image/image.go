package image

import (
	"bytes"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"image/jpeg"
	_ "image/png"
	"os"
	"strings"
	"unicode"

	"github.com/ack3rs/burnrate/internal/config"
)

// DefaultKeySize is the native key resolution for S15 / Mirabox 293-class (100×100).
const DefaultKeySize = 100

// DefaultStripSize is the per-zone resolution for the right mini display
// (HSV-293S / Companion strip LCD: 80×80).
const DefaultStripSize = 80

// Options control encoding for the device.
type Options struct {
	Size            int  // square size when Width/Height are 0
	Width           int  // optional non-square width
	Height          int  // optional non-square height
	Quality         int  // JPEG quality 1–100
	Rotate90CCW     bool // counter-rotate an individual tile for the S15 panel's clockwise transform
	Rotate180       bool // Stream Dock panels commonly need 180°
	BottomBlackRows int  // reserve black rows along the viewed bottom edge of a tile
	BorderWidth     int  // optional frame drawn inside the visible area (0 = none)
	BorderColor     color.RGBA
}

// DefaultOptions returns encoding defaults for S15 key tiles.
func DefaultOptions(size int) Options {
	if size <= 0 {
		size = DefaultKeySize
	}
	return Options{
		Size:      size,
		Quality:   95,
		Rotate180: true,
	}
}

// DefaultStripOptions returns encoding defaults for one side-panel strip zone.
func DefaultStripOptions(size int) Options {
	if size <= 0 {
		size = DefaultStripSize
	}
	return Options{
		Size:      size,
		Quality:   95,
		Rotate180: true,
	}
}

func (o Options) dims() (w, h int) {
	w, h = o.Width, o.Height
	if w <= 0 || h <= 0 {
		s := o.Size
		if s <= 0 {
			s = DefaultKeySize
		}
		return s, s
	}
	return w, h
}

// PrepareKey builds a device JPEG for a config key (file or text icon).
// Uses the first frame when frames are set; otherwise image, then text.
// Alert keys without a static visual get a dark placeholder (runtime paints RGB).
// Returns nil, nil when the key has no visual to push.
// (Multi-frame animation is host-driven later; apply/sync show frame 0.)
func PrepareKey(k config.Key, size int) ([]byte, error) {
	opts := DefaultOptions(size)
	path := k.Image
	if path == "" && len(k.Frames) > 0 {
		path = k.Frames[0]
	}
	if path != "" {
		return PrepareFile(path, opts)
	}
	if k.Text != "" {
		return RenderText(k.Text, k.BG, k.FG, opts)
	}
	if k.IsAlert {
		// Placeholder until the first successful poll.
		return SolidRGB(40, 40, 48, opts)
	}
	return nil, nil
}

// SolidRGB fills the key with a solid color (alert monitoring display).
func SolidRGB(r, g, b uint8, opts Options) ([]byte, error) {
	w, h := opts.dims()
	if opts.Quality <= 0 {
		opts.Quality = 95
	}
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	draw.Draw(img, img.Bounds(), &image.Uniform{C: color.RGBA{R: r, G: g, B: b, A: 255}}, image.Point{}, draw.Src)
	if opts.Rotate180 {
		img = rotate180(img)
	}
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, img, &jpeg.Options{Quality: opts.Quality}); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// AlertError renders a dark key with a white "E" (poll failed / bad RGB).
func AlertError(opts Options) ([]byte, error) {
	return RenderText("E", "#1a0000", "#ff6666", opts)
}

// RenderActivityTile creates a compact 100px task tile for the live board.
// Text is deliberately reduced to a task title and state; prompts and
// responses are never needed by the board renderer.
func RenderActivityTile(provider, title, state, bg, accent string, opts Options) ([]byte, error) {
	w, h := opts.dims()
	if w < 40 || h < 40 {
		return nil, fmt.Errorf("activity tile needs at least 40px, got %dx%d", w, h)
	}
	base := parseHexColor(bg, color.RGBA{R: 0x18, G: 0x1b, B: 0x24, A: 0xff})
	accentColor := parseHexColor(accent, color.RGBA{R: 0x72, G: 0xc7, B: 0x91, A: 0xff})
	fg := color.RGBA{R: 0xf0, G: 0xf2, B: 0xf7, A: 0xff}
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	draw.Draw(img, img.Bounds(), &image.Uniform{C: base}, image.Point{}, draw.Src)
	draw.Draw(img, image.Rect(0, 0, w, max(3, h/18)), &image.Uniform{C: accentColor}, image.Point{}, draw.Src)
	drawLabel(img, 6, h/8, strings.ToUpper(provider), fg, 2, w-12)
	lines := wrapLabel(strings.ToUpper(cleanTileText(title)), max(1, (w-12)/6), 2)
	if len(lines) == 0 {
		lines = []string{"NO ACTIVE", "TASK"}
	}
	for i, line := range lines {
		drawLabel(img, 6, h/2-10+i*11, line, fg, 1, w-12)
	}
	drawLabel(img, 6, h-h/5, strings.ToUpper(state), accentColor, 1, w-12)
	return Encode(img, opts)
}

// RenderBlankTile returns a solid black tile.
func RenderBlankTile(opts Options) ([]byte, error) {
	w, h := opts.dims()
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	draw.Draw(img, img.Bounds(), &image.Uniform{C: color.RGBA{A: 0xff}}, image.Point{}, draw.Src)
	return Encode(img, opts)
}

// RenderUsageTile shows the consumed percentage prominently and keeps its
// unit label at the bottom right, above any reserved black bottom padding.
func RenderUsageTile(label, value, bg string, opts Options) ([]byte, error) {
	w, h := opts.dims()
	if w < 40 || h < 40 {
		return nil, fmt.Errorf("usage tile needs at least 40px, got %dx%d", w, h)
	}
	base := parseHexColor(bg, color.RGBA{R: 0x18, G: 0x1b, B: 0x24, A: 0xff})
	fg := color.RGBA{R: 0xf0, G: 0xf2, B: 0xf7, A: 0xff}
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	draw.Draw(img, img.Bounds(), &image.Uniform{C: base}, image.Point{}, draw.Src)

	value = strings.ToUpper(cleanTileText(value))
	if value == "NO DATA" {
		labelWidth := len([]rune(value))*6*2 - 2
		drawLabel(img, (w-labelWidth)/2, h/2-9, value, fg, 2, w-4)
	} else {
		scale := 3
		for scale > 1 && len([]rune(value))*6*scale-scale > w-8 {
			scale--
		}
		labelWidth := len([]rune(value))*6*scale - scale
		drawLabel(img, (w-labelWidth)/2, (h-7*scale)/2, value, fg, scale, w-4)
	}
	// Keep the label clear of an optional frame drawn by Encode.
	inset := max(opts.BorderWidth, 0)
	label = strings.ToUpper(strings.TrimSpace(label))
	labelWidth := len([]rune(label))*6 - 1
	drawLabel(img, w-labelWidth-4-inset, h-12-inset, label, fg, 1, w-2-inset)
	return Encode(img, opts)
}

func cleanTileText(s string) string {
	s = strings.Map(func(r rune) rune {
		if unicode.IsControl(r) || r == '\\' || r == '/' {
			return ' '
		}
		return r
	}, s)
	return strings.Join(strings.Fields(s), " ")
}

func wrapLabel(s string, width, maxLines int) []string {
	words := strings.Fields(s)
	var lines []string
	line := ""
	for _, word := range words {
		for len([]rune(word)) > width {
			word = string([]rune(word)[:width])
		}
		if line != "" && len([]rune(line))+1+len([]rune(word)) > width {
			lines = append(lines, line)
			line = ""
			if len(lines) == maxLines {
				return lines
			}
		}
		if line != "" {
			line += " "
		}
		line += word
	}
	if line != "" && len(lines) < maxLines {
		lines = append(lines, line)
	}
	return lines
}

func drawLabel(dst *image.RGBA, x, y int, s string, c color.RGBA, scale, maxWidth int) {
	for _, r := range s {
		glyph := glyphFor(r)
		if x+5*scale > maxWidth {
			return
		}
		for row, bits := range glyph {
			for col := 0; col < 5; col++ {
				if bits&(1<<uint(4-col)) == 0 {
					continue
				}
				for dy := 0; dy < scale; dy++ {
					for dx := 0; dx < scale; dx++ {
						dst.Set(x+col*scale+dx, y+row*scale+dy, c)
					}
				}
			}
		}
		x += 6 * scale
	}
}

// PrepareKeyFrame builds a device JPEG for frames[index] (wraps if needed).
func PrepareKeyFrame(k config.Key, index, size int) ([]byte, error) {
	if len(k.Frames) == 0 {
		return PrepareKey(k, size)
	}
	if index < 0 {
		index = 0
	}
	path := k.Frames[index%len(k.Frames)]
	return PrepareFile(path, DefaultOptions(size))
}

// PrepareStrip builds a device JPEG for a side-panel strip zone (file or text).
// Returns nil, nil when there is no visual to push.
func PrepareStrip(s config.Strip, size int) ([]byte, error) {
	opts := DefaultStripOptions(size)
	if s.Image != "" {
		return PrepareFile(s.Image, opts)
	}
	if s.Text != "" {
		return RenderText(s.Text, s.BG, s.FG, opts)
	}
	return nil, nil
}

// PrepareFile loads an image path and encodes a device JPEG with the given options.
func PrepareFile(path string, opts Options) ([]byte, error) {
	if opts.Quality <= 0 && opts.Size <= 0 && opts.Width <= 0 {
		opts = DefaultOptions(0)
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()

	img, _, err := image.Decode(f)
	if err != nil {
		return nil, fmt.Errorf("decode %s: %w", path, err)
	}
	return Encode(img, opts)
}

// PrepareSidePanel loads a single image and splits it into three strip-zone
// JPEGs (top → bottom) for the right mini display.
// Each zone is size×size (default DefaultStripSize).
func PrepareSidePanel(path string, size int) ([3][]byte, error) {
	var out [3][]byte
	if size <= 0 {
		size = DefaultStripSize
	}
	f, err := os.Open(path)
	if err != nil {
		return out, err
	}
	defer f.Close()

	src, _, err := image.Decode(f)
	if err != nil {
		return out, fmt.Errorf("decode %s: %w", path, err)
	}

	// Resize to full strip height (3 zones stacked), then crop each zone.
	return SplitSidePanel(resizeNearest(src, size, size*3), DefaultStripOptions(size))
}

// Encode resizes (nearest), optionally rotates, and JPEG-encodes.
func Encode(src image.Image, opts Options) ([]byte, error) {
	w, h := opts.dims()
	if opts.Quality <= 0 {
		opts.Quality = 95
	}

	dst := resizeNearest(src, w, h)
	if rows := min(max(opts.BottomBlackRows, 0), h); rows > 0 {
		draw.Draw(dst, image.Rect(0, h-rows, w, h), &image.Uniform{C: color.RGBA{A: 0xff}}, image.Point{}, draw.Src)
	}
	if bw := opts.BorderWidth; bw > 0 {
		visible := h - min(max(opts.BottomBlackRows, 0), h)
		frame := &image.Uniform{C: opts.BorderColor}
		for _, r := range []image.Rectangle{
			image.Rect(0, 0, w, bw), image.Rect(0, visible-bw, w, visible),
			image.Rect(0, 0, bw, visible), image.Rect(w-bw, 0, w, visible),
		} {
			draw.Draw(dst, r, frame, image.Point{}, draw.Src)
		}
	}
	if opts.Rotate90CCW {
		dst = rotate90CCW(dst)
	}
	if opts.Rotate180 {
		dst = rotate180(dst)
	}

	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, dst, &jpeg.Options{Quality: opts.Quality}); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

func rotate90CCW(src image.Image) *image.RGBA {
	b := src.Bounds()
	w, h := b.Dx(), b.Dy()
	dst := image.NewRGBA(image.Rect(0, 0, h, w))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			dst.Set(y, w-1-x, src.At(b.Min.X+x, b.Min.Y+y))
		}
	}
	return dst
}

// RenderText draws a solid-background label using a built-in 5×7 bitmap font.
func RenderText(text, bg, fg string, opts Options) ([]byte, error) {
	bgc := parseHexColor(bg, color.RGBA{R: 0x1a, G: 0x1a, B: 0x2e, A: 0xff})
	fgc := parseHexColor(fg, color.RGBA{R: 0xea, G: 0xea, B: 0xea, A: 0xff})

	img := image.NewRGBA(image.Rect(0, 0, opts.Size, opts.Size))
	draw.Draw(img, img.Bounds(), &image.Uniform{C: bgc}, image.Point{}, draw.Src)

	// Scale glyph so up to 3 characters fit comfortably.
	text = strings.TrimSpace(text)
	if text == "" {
		return Encode(img, opts)
	}
	runes := []rune(text)
	if len(runes) > 4 {
		runes = runes[:4]
	}
	const (
		gw = 5
		gh = 7
	)
	// pixel scale: leave ~10% margin
	maxW := opts.Size * 8 / 10
	maxH := opts.Size * 6 / 10
	scale := maxH / gh
	if sw := maxW / (len(runes)*gw + (len(runes)-1)*1); sw < scale {
		scale = sw
	}
	if scale < 1 {
		scale = 1
	}
	totalW := len(runes)*gw*scale + (len(runes)-1)*scale
	totalH := gh * scale
	ox := (opts.Size - totalW) / 2
	oy := (opts.Size - totalH) / 2

	x := ox
	for _, r := range runes {
		glyph := glyphFor(r)
		for row := 0; row < gh; row++ {
			bits := glyph[row]
			for col := 0; col < gw; col++ {
				if bits&(1<<uint(4-col)) == 0 {
					continue
				}
				for dy := 0; dy < scale; dy++ {
					for dx := 0; dx < scale; dx++ {
						img.Set(x+col*scale+dx, oy+row*scale+dy, fgc)
					}
				}
			}
		}
		x += (gw + 1) * scale
	}
	return Encode(img, opts)
}

func parseHexColor(s string, fallback color.RGBA) color.RGBA {
	s = strings.TrimPrefix(strings.TrimSpace(s), "#")
	if len(s) != 6 {
		return fallback
	}
	var r, g, b uint8
	if _, err := fmt.Sscanf(s, "%02x%02x%02x", &r, &g, &b); err != nil {
		return fallback
	}
	return color.RGBA{R: r, G: g, B: b, A: 0xff}
}

func resizeNearest(src image.Image, w, h int) *image.RGBA {
	dst := image.NewRGBA(image.Rect(0, 0, w, h))
	sb := src.Bounds()
	sw, sh := sb.Dx(), sb.Dy()
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			sx := sb.Min.X + x*sw/w
			sy := sb.Min.Y + y*sh/h
			dst.Set(x, y, src.At(sx, sy))
		}
	}
	return dst
}

func rotate180(src *image.RGBA) *image.RGBA {
	b := src.Bounds()
	w, h := b.Dx(), b.Dy()
	dst := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			dst.Set(w-1-x, h-1-y, src.At(b.Min.X+x, b.Min.Y+y))
		}
	}
	return dst
}

// cropRGBA returns a copy of the src sub-rectangle (x,y,w,h) in src coords.
func cropRGBA(src *image.RGBA, x, y, w, h int) *image.RGBA {
	dst := image.NewRGBA(image.Rect(0, 0, w, h))
	b := src.Bounds()
	for dy := 0; dy < h; dy++ {
		for dx := 0; dx < w; dx++ {
			sx := b.Min.X + x + dx
			sy := b.Min.Y + y + dy
			dst.Set(dx, dy, src.At(sx, sy))
		}
	}
	return dst
}

// 5×7 glyphs, MSB = left pixel. Rows top→bottom.
func glyphFor(r rune) [7]byte {
	r = unicode.ToUpper(r)
	if g, ok := font5x7[r]; ok {
		return g
	}
	// Unknown: solid block outline
	return [7]byte{0x1F, 0x11, 0x11, 0x11, 0x11, 0x11, 0x1F}
}

var font5x7 = map[rune][7]byte{
	' ': {0, 0, 0, 0, 0, 0, 0},
	'0': {0x0E, 0x11, 0x13, 0x15, 0x19, 0x11, 0x0E},
	'1': {0x04, 0x0C, 0x04, 0x04, 0x04, 0x04, 0x0E},
	'2': {0x0E, 0x11, 0x01, 0x02, 0x04, 0x08, 0x1F},
	'3': {0x1F, 0x02, 0x04, 0x02, 0x01, 0x11, 0x0E},
	'4': {0x02, 0x06, 0x0A, 0x12, 0x1F, 0x02, 0x02},
	'5': {0x1F, 0x10, 0x1E, 0x01, 0x01, 0x11, 0x0E},
	'6': {0x06, 0x08, 0x10, 0x1E, 0x11, 0x11, 0x0E},
	'7': {0x1F, 0x01, 0x02, 0x04, 0x08, 0x08, 0x08},
	'8': {0x0E, 0x11, 0x11, 0x0E, 0x11, 0x11, 0x0E},
	'9': {0x0E, 0x11, 0x11, 0x0F, 0x01, 0x02, 0x0C},
	'A': {0x0E, 0x11, 0x11, 0x1F, 0x11, 0x11, 0x11},
	'B': {0x1E, 0x11, 0x11, 0x1E, 0x11, 0x11, 0x1E},
	'C': {0x0E, 0x11, 0x10, 0x10, 0x10, 0x11, 0x0E},
	'D': {0x1E, 0x11, 0x11, 0x11, 0x11, 0x11, 0x1E},
	'E': {0x1F, 0x10, 0x10, 0x1E, 0x10, 0x10, 0x1F},
	'F': {0x1F, 0x10, 0x10, 0x1E, 0x10, 0x10, 0x10},
	'G': {0x0E, 0x11, 0x10, 0x17, 0x11, 0x11, 0x0F},
	'H': {0x11, 0x11, 0x11, 0x1F, 0x11, 0x11, 0x11},
	'I': {0x0E, 0x04, 0x04, 0x04, 0x04, 0x04, 0x0E},
	'J': {0x01, 0x01, 0x01, 0x01, 0x11, 0x11, 0x0E},
	'K': {0x11, 0x12, 0x14, 0x18, 0x14, 0x12, 0x11},
	'L': {0x10, 0x10, 0x10, 0x10, 0x10, 0x10, 0x1F},
	'M': {0x11, 0x1B, 0x15, 0x11, 0x11, 0x11, 0x11},
	'N': {0x11, 0x19, 0x15, 0x13, 0x11, 0x11, 0x11},
	'O': {0x0E, 0x11, 0x11, 0x11, 0x11, 0x11, 0x0E},
	'P': {0x1E, 0x11, 0x11, 0x1E, 0x10, 0x10, 0x10},
	'Q': {0x0E, 0x11, 0x11, 0x11, 0x15, 0x12, 0x0D},
	'R': {0x1E, 0x11, 0x11, 0x1E, 0x14, 0x12, 0x11},
	'S': {0x0F, 0x10, 0x10, 0x0E, 0x01, 0x01, 0x1E},
	'T': {0x1F, 0x04, 0x04, 0x04, 0x04, 0x04, 0x04},
	'U': {0x11, 0x11, 0x11, 0x11, 0x11, 0x11, 0x0E},
	'V': {0x11, 0x11, 0x11, 0x11, 0x11, 0x0A, 0x04},
	'W': {0x11, 0x11, 0x11, 0x15, 0x15, 0x1B, 0x11},
	'X': {0x11, 0x11, 0x0A, 0x04, 0x0A, 0x11, 0x11},
	'Y': {0x11, 0x11, 0x0A, 0x04, 0x04, 0x04, 0x04},
	'Z': {0x1F, 0x01, 0x02, 0x04, 0x08, 0x10, 0x1F},
	'-': {0x00, 0x00, 0x00, 0x1F, 0x00, 0x00, 0x00},
	'_': {0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x1F},
	'.': {0x00, 0x00, 0x00, 0x00, 0x00, 0x0C, 0x0C},
	'!': {0x04, 0x04, 0x04, 0x04, 0x04, 0x00, 0x04},
	'%': {0x19, 0x1A, 0x02, 0x04, 0x08, 0x13, 0x13},
	'?': {0x0E, 0x11, 0x01, 0x02, 0x04, 0x00, 0x04},
	'+': {0x00, 0x04, 0x04, 0x1F, 0x04, 0x04, 0x00},
	'/': {0x01, 0x01, 0x02, 0x04, 0x08, 0x10, 0x10},
	':': {0x00, 0x0C, 0x0C, 0x00, 0x0C, 0x0C, 0x00},
}
