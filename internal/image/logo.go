package image

import (
	"bytes"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"regexp"
	"strings"

	"github.com/srwiley/oksvg"
	"github.com/srwiley/rasterx"
	xdraw "golang.org/x/image/draw"
)

var svgFill = regexp.MustCompile(`fill="#[0-9A-Fa-f]{6}"`)

// RenderProviderLogoTile draws a large provider mark with a small bottom-right
// name label. SVG data is embedded by the dashboard so tiles work offline.
func RenderProviderLogoTile(svg []byte, name, bg, logoColor, labelColor string, opts Options) ([]byte, error) {
	w, h := opts.dims()
	if w < 40 || h < 40 {
		return nil, fmt.Errorf("provider logo tile needs at least 40px, got %dx%d", w, h)
	}
	base := parseHexColor(bg, color.RGBA{R: 0x18, G: 0x1b, B: 0x24, A: 0xff})
	labelInk := parseHexColor(labelColor, color.RGBA{R: 0xf0, G: 0xf2, B: 0xf7, A: 0xff})
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	draw.Draw(img, img.Bounds(), &image.Uniform{C: base}, image.Point{}, draw.Src)

	coloredSVG := svgFill.ReplaceAll(svg, []byte(`fill="`+logoColor+`"`))
	if !bytes.Contains(coloredSVG, []byte(`fill="`)) {
		coloredSVG = bytes.ReplaceAll(coloredSVG, []byte("<path "), []byte(`<path fill="`+logoColor+`" `))
	}
	icon, err := oksvg.ReadIconStream(bytes.NewReader(coloredSVG))
	if err != nil {
		return nil, fmt.Errorf("parse %s logo SVG: %w", name, err)
	}
	logoSize := min(w-10, h-22)
	if logoSize < 24 {
		return nil, fmt.Errorf("tile is too small for provider logo")
	}
	logoX := (w - logoSize) / 2
	icon.SetTarget(float64(logoX), 3, float64(logoSize), float64(logoSize))
	logoCanvas := image.NewRGBA(img.Bounds())
	scanner := rasterx.NewScannerGV(w, h, logoCanvas, logoCanvas.Bounds())
	icon.Draw(rasterx.NewDasher(w, h, scanner), 1)
	draw.Draw(img, img.Bounds(), logoCanvas, image.Point{}, draw.Over)

	drawLogoLabel(img, name, base, labelInk)
	return Encode(img, opts)
}

// RenderProviderRasterLogoTile fits a supplied logo image onto a square tile.
func RenderProviderRasterLogoTile(data []byte, name, bg, labelColor string, opts Options) ([]byte, error) {
	w, h := opts.dims()
	if w < 40 || h < 40 {
		return nil, fmt.Errorf("provider logo tile needs at least 40px, got %dx%d", w, h)
	}
	markImage, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return nil, fmt.Errorf("decode %s logo image: %w", name, err)
	}
	base := parseHexColor(bg, color.RGBA{R: 0x18, G: 0x1b, B: 0x24, A: 0xff})
	labelInk := parseHexColor(labelColor, color.RGBA{R: 0xf0, G: 0xf2, B: 0xf7, A: 0xff})
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	draw.Draw(img, img.Bounds(), &image.Uniform{C: base}, image.Point{}, draw.Src)
	logoSize := min(w-10, h-22)
	if logoSize < 24 {
		return nil, fmt.Errorf("tile is too small for provider logo")
	}
	logo := image.NewRGBA(image.Rect(0, 0, logoSize, logoSize))
	xdraw.ApproxBiLinear.Scale(logo, logo.Bounds(), markImage, markImage.Bounds(), xdraw.Over, nil)
	logoX := (w - logoSize) / 2
	draw.Draw(img, image.Rect(logoX, 3, logoX+logoSize, 3+logoSize), logo, image.Point{}, draw.Over)
	drawLogoLabel(img, name, base, labelInk)
	return Encode(img, opts)
}

func drawLogoLabel(img *image.RGBA, name string, bg, ink color.RGBA) {
	b := img.Bounds()
	label := strings.ToUpper(strings.Join(strings.Fields(name), " "))
	labelWidth := len([]rune(label))*6 - 1
	labelX := max(2, b.Dx()-labelWidth-4)
	// Keep the provider name clear of the reserved black rows applied by
	// Encode; the reserve should leave space below the text, never clip it.
	draw.Draw(img, image.Rect(labelX-2, b.Dy()-15, b.Dx()-2, b.Dy()-5), &image.Uniform{C: bg}, image.Point{}, draw.Src)
	drawLabel(img, labelX, b.Dy()-12, label, ink, 1, b.Dx()-2)
}
