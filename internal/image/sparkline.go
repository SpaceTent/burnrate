package image

import (
	"fmt"
	"image"
	"image/color"
	"image/draw"
)

// SparklineBand is one stacked sparkline: a short label, and bucketed values
// with the oldest bucket first.
type SparklineBand struct {
	Label  string
	Values []int64
}

// RenderSparklineTile stacks up to three sparklines, each filling a third of
// the tile above opts.BottomBlackRows. Every band is scaled to its own peak
// and shows its label at top left and its total at top right.
func RenderSparklineTile(bands []SparklineBand, bg, accent string, opts Options) ([]byte, error) {
	w, h := opts.dims()
	if w < 40 || h < 40 {
		return nil, fmt.Errorf("sparkline tile needs at least 40px, got %dx%d", w, h)
	}
	base := parseHexColor(bg, color.RGBA{R: 0x18, G: 0x1b, B: 0x24, A: 0xff})
	fill := parseHexColor(accent, color.RGBA{R: 0x62, G: 0xc4, B: 0xff, A: 0xff})
	fg := color.RGBA{R: 0xf0, G: 0xf2, B: 0xf7, A: 0xff}
	faint := color.RGBA{R: base.R/2 + 0x30, G: base.G/2 + 0x30, B: base.B/2 + 0x30, A: 0xff}
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	draw.Draw(img, img.Bounds(), &image.Uniform{C: base}, image.Point{}, draw.Src)

	if len(bands) > 3 {
		bands = bands[:3]
	}
	usable := h - max(opts.BottomBlackRows, 0)
	bandH := usable / 3
	const margin, labelH = 4, 9
	graphW := w - 2*margin
	for i, band := range bands {
		top := i * bandH
		drawLabel(img, margin, top+2, band.Label, fg, 1, w-margin)
		var total, peak int64
		for _, v := range band.Values {
			total += v
			peak = max(peak, v)
		}
		value := FormatTokens(total)
		drawLabel(img, w-margin-(len(value)*6-1), top+2, value, fg, 1, w)

		graphTop, graphBottom := top+labelH+1, top+bandH-2
		graphH := graphBottom - graphTop
		draw.Draw(img, image.Rect(margin, graphBottom, w-margin, graphBottom+1), &image.Uniform{C: faint}, image.Point{}, draw.Src)
		if peak == 0 || len(band.Values) == 0 || graphH <= 0 {
			continue
		}
		for x := 0; x < graphW; x++ {
			v := band.Values[x*len(band.Values)/graphW]
			if v <= 0 {
				continue
			}
			barH := max(int(v*int64(graphH)/peak), 1)
			draw.Draw(img, image.Rect(margin+x, graphBottom-barH, margin+x+1, graphBottom), &image.Uniform{C: fill}, image.Point{}, draw.Src)
		}
	}
	return Encode(img, opts)
}

// FormatTokens abbreviates a token count to at most five characters, e.g.
// 950, 12K, 3.4M or 1.2B.
func FormatTokens(n int64) string {
	switch {
	case n < 1000:
		return fmt.Sprintf("%d", n)
	case n < 10_000:
		return fmt.Sprintf("%.1fK", float64(n)/1e3)
	case n < 1_000_000:
		return fmt.Sprintf("%dK", n/1000)
	case n < 10_000_000:
		return fmt.Sprintf("%.1fM", float64(n)/1e6)
	case n < 1_000_000_000:
		return fmt.Sprintf("%dM", n/1_000_000)
	default:
		return fmt.Sprintf("%.1fB", float64(n)/1e9)
	}
}
