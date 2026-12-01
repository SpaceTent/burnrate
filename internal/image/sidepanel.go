package image

import (
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"strings"
)

// PanelZone is one square of the right mini display: a small label at the
// top, a large centred value and an optional detail line underneath.
type PanelZone struct {
	Label, Value, Detail string
	Bg, Accent           string
}

// RenderSidePanel draws three stacked zones (top → bottom) as one
// size×(3·size) image, so the strip reads as a single tall panel.
func RenderSidePanel(zones [3]PanelZone, size int) *image.RGBA {
	if size <= 0 {
		size = DefaultStripSize
	}
	full := image.NewRGBA(image.Rect(0, 0, size, size*3))
	fg := color.RGBA{R: 0xf0, G: 0xf2, B: 0xf7, A: 0xff}
	for i, z := range zones {
		top := i * size
		bg := parseHexColor(z.Bg, color.RGBA{R: 0x18, G: 0x1b, B: 0x24, A: 0xff})
		accent := parseHexColor(z.Accent, color.RGBA{R: 0x9a, G: 0xa3, B: 0xb2, A: 0xff})
		draw.Draw(full, image.Rect(0, top, size, top+size), &image.Uniform{C: bg}, image.Point{}, draw.Src)
		draw.Draw(full, image.Rect(0, top, size, top+max(2, size/40)), &image.Uniform{C: accent}, image.Point{}, draw.Src)

		drawCentred(full, top+size/12, strings.ToUpper(z.Label), accent, 1, size)
		value := strings.ToUpper(cleanTileText(z.Value))
		scale := 4
		for scale > 1 && textWidth(value, scale) > size-6 {
			scale--
		}
		drawCentred(full, top+(size-7*scale)/2+2, value, fg, scale, size)
		if z.Detail != "" {
			drawCentred(full, top+size-size/6, strings.ToUpper(z.Detail), fg, 1, size)
		}
	}
	return full
}

// SplitSidePanel crops a size×(3·size) panel into its three zones and
// encodes each one for the device.
func SplitSidePanel(full *image.RGBA, opts Options) ([3][]byte, error) {
	var out [3][]byte
	size := full.Bounds().Dx()
	if full.Bounds().Dy() != size*3 {
		return out, fmt.Errorf("side panel must be %dx%d, got %dx%d", size, size*3, size, full.Bounds().Dy())
	}
	opts.Size, opts.Width, opts.Height = size, 0, 0
	for i := range out {
		jpegBytes, err := Encode(cropRGBA(full, 0, i*size, size, size), opts)
		if err != nil {
			return out, fmt.Errorf("side zone %d: %w", i+1, err)
		}
		out[i] = jpegBytes
	}
	return out, nil
}

func textWidth(s string, scale int) int {
	n := len([]rune(s))
	if n == 0 {
		return 0
	}
	return n*6*scale - scale
}

func drawCentred(dst *image.RGBA, y int, s string, c color.RGBA, scale, width int) {
	x := max(2, (width-textWidth(s, scale))/2)
	// drawLabel draws in absolute coordinates; the zone sits at x=0.
	drawLabel(dst, x, y, s, c, scale, width-1)
}
