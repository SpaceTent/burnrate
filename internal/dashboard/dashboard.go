package dashboard

import (
	"context"
	"embed"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	goimage "image"
	"image/color"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/app"
	"fyne.io/fyne/v2/canvas"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/dialog"
	"fyne.io/fyne/v2/driver/desktop"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"

	"github.com/ack3rs/burnrate/internal/activity"
	"github.com/ack3rs/burnrate/internal/device"
	"github.com/ack3rs/burnrate/internal/image"
	"github.com/ack3rs/burnrate/internal/protocol"
	"github.com/ack3rs/burnrate/internal/version"
)

//go:embed assets/robot.svg
var appIcon []byte

// trayIcon is a monochrome rendering of the app icon (gauge + flame), drawn
// white so Fyne's themed resource can recolour it for light/dark menu bars.
//
//go:embed assets/burnrate.svg
var trayIcon []byte

//go:embed assets/providers/*.svg assets/providers/*.png
var providerLogos embed.FS

var providerColors = map[string][3]string{
	"grok":   {"#17202B", "#E8F1FF", "#62C4FF"},
	"claude": {"#2C211D", "#FFF0E5", "#E79B67"},
	"openai": {"#172722", "#E9FFF4", "#73D3A5"},
}

// windowTitle includes the build version so a stale app is easy to spot.
var windowTitle = "BurnRate " + version.Version + " · Live AI Board"

const boardColumns = activity.MaxTasks
const boardBottomPaddingRows = 4

type tileChoice string

const (
	logoGrok     tileChoice = "logo_grok"
	logoClaude   tileChoice = "logo_claude"
	logoOpenAI   tileChoice = "logo_openai"
	usagePercent tileChoice = "usage_left"
	usage5H      tileChoice = "usage_5h"
	usageWeek    tileChoice = "usage_week"
	blank        tileChoice = "blank"
	tokenSparks  tileChoice = "token_sparklines"
	running      tileChoice = "running"
	last24h      tileChoice = "last_24h"
)

var displayChoices = []string{
	"Grok logo", "Claude logo", "OpenAI logo", "% usage", "5-hour % usage", "Weekly % usage", "Tasks running", "Tasks in last 24 hours", "Token sparklines", "Blank",
}

type boardConfig struct {
	Tiles [3][boardColumns]tileChoice `json:"tiles"`
}

type tileSpec struct {
	header, title, state, colorProvider, logoProvider string
	sparks                                            []image.SparklineBand
	alert                                             int  // attention pulse level, 0 = none
	overBurn                                          bool // usage is ahead of even pace for its window
}

// refreshOptions are the choices offered for how often the board and S15
// keys are redrawn. The selection is saved in the app preferences.
var refreshOptions = []struct {
	label    string
	interval time.Duration
}{
	{"5 seconds", 5 * time.Second},
	{"10 seconds", 10 * time.Second},
	{"30 seconds", 30 * time.Second},
	{"1 minute", time.Minute},
	{"5 minutes", 5 * time.Minute},
}

const (
	defaultRefreshInterval = 10 * time.Second
	refreshPrefKey         = "refreshIntervalSeconds"
)

// liveData is one refresh's worth of provider readings.
type liveData struct {
	providers []activity.Provider
	usage     map[string]activity.QuotaUsage
	tokens    map[string]activity.TokenSeries
	herdr     activity.HerdrStats
}

func readLiveData() liveData {
	now := time.Now()
	return liveData{
		providers: activity.Snapshot(now),
		usage:     activity.ReadQuotaUsage(context.Background()),
		tokens:    activity.ReadTokenSeries(now),
		herdr:     activity.ReadHerdrStats(context.Background()),
	}
}

// cacheKey identifies a tile's rendered content so unchanged keys are not
// re-uploaded to the S15.
func (t tileSpec) cacheKey() string {
	key := fmt.Sprintf("%s|%s|%s|%s|%s|%d|%t", t.colorProvider, t.logoProvider, t.header, t.title, t.state, t.alert, t.overBurn)
	for _, band := range t.sparks {
		key += fmt.Sprintf("|%v", band.Values)
	}
	return key
}

type previewTile struct {
	widget.BaseWidget
	image   *canvas.Image
	onTap   func()
	minSize fyne.Size
}

func newPreviewTile(onTap func()) *previewTile {
	t := &previewTile{image: canvas.NewImageFromResource(fyne.NewStaticResource("tile.jpg", nil)), onTap: onTap}
	t.image.FillMode = canvas.ImageFillStretch
	t.ExtendBaseWidget(t)
	return t
}

func (t *previewTile) CreateRenderer() fyne.WidgetRenderer {
	return widget.NewSimpleRenderer(t.image)
}

func (t *previewTile) MinSize() fyne.Size {
	if t.minSize != (fyne.Size{}) {
		return t.minSize
	}
	return fyne.NewSize(120, 120)
}

func (t *previewTile) Tapped(*fyne.PointEvent) {
	if t.onTap != nil {
		t.onTap()
	}
}

func (t *previewTile) setBitmap(data []byte) {
	t.image.Resource = fyne.NewStaticResource("tile.jpg", data)
	t.image.Refresh()
}

// Run starts the Fyne live board and its menu-bar control.
func Run() error {
	a := app.NewWithID("io.github.ack3rs.burnrate")
	robotIcon := fyne.NewStaticResource("robot.svg", appIcon)
	a.SetIcon(robotIcon)
	w := a.NewWindow(windowTitle)
	w.Resize(fyne.NewSize(960, 720))
	w.SetMaster()
	w.SetCloseIntercept(w.Hide)
	show := fyne.NewMenuItem("Show live board", func() { w.Show(); w.RequestFocus() })
	var refreshAction func()
	refresh := fyne.NewMenuItem("Refresh now", func() {
		if refreshAction != nil {
			refreshAction()
		}
	})
	quit := fyne.NewMenuItem("Quit BurnRate", func() { a.Quit() })
	// Mark as the quit item, otherwise Fyne appends its own "Quit" to the tray menu.
	quit.IsQuit = true
	if desk, ok := a.(desktop.App); ok {
		about := fyne.NewMenuItem("BurnRate "+version.Version, nil)
		about.Disabled = true
		desk.SetSystemTrayMenu(fyne.NewMenu("BurnRate", about, fyne.NewMenuItemSeparator(), show, refresh, fyne.NewMenuItemSeparator(), quit))
		desk.SetSystemTrayIcon(theme.NewThemedResource(fyne.NewStaticResource("burnrate.svg", trayIcon)))
	}
	// Keep this a menu-bar agent even when launched outside the packaged app.
	fyne.Do(hideDockIcon)

	dev, devErr := openDevice()
	var proto *protocol.Protocol
	var writeMu sync.Mutex
	if dev != nil {
		proto = protocol.New(dev)
	}
	defer func() {
		if dev != nil {
			_ = dev.Close()
		}
	}()

	deviceStatus, deviceDetail := deviceStatusText(devErr)
	config, configErr := loadBoardConfig()
	var configMu sync.RWMutex
	if configErr != nil {
		slog.Warn("load S15 board configuration", "err", configErr)
	}
	tiles := make([]*previewTile, 15)
	tileObjects := make([]fyne.CanvasObject, 15)
	for i := range tiles {
		idx := i
		tiles[i] = newPreviewTile(func() {
			row, col := idx/boardColumns, idx%boardColumns
			providers := activity.Snapshot(time.Now())
			providerName := providers[row].Name
			configMu.RLock()
			current := config.Tiles[row][col]
			configMu.RUnlock()
			name := choiceLabel(current)
			selection := widget.NewSelect(displayChoices, nil)
			selection.SetSelected(name)
			dialog.NewForm("Configure tile", "Save", "Cancel", []*widget.FormItem{widget.NewFormItem(fmt.Sprintf("%s · column %d", providerName, col+1), selection)}, func(save bool) {
				if !save || selection.Selected == "" {
					return
				}
				configMu.Lock()
				config.Tiles[row][col] = choiceFromLabel(selection.Selected)
				next := config
				configMu.Unlock()
				if err := saveBoardConfig(next); err != nil {
					dialog.ShowError(err, w)
					return
				}
				if refreshAction != nil {
					refreshAction()
				}
			}, w).Show()
		})
		tileObjects[i] = tiles[i]
	}
	grid := container.NewGridWithColumns(boardColumns, tileObjects...)
	// The S15's right-hand strip: three stacked zones showing Herdr stats.
	stripPreview := newPreviewTile(nil)
	stripPreview.image.FillMode = canvas.ImageFillContain
	stripPreview.minSize = fyne.NewSize(120, 360)
	gridScroll := container.NewVScroll(container.NewBorder(nil, nil, nil, container.NewVBox(stripPreview), grid))
	gridScroll.SetMinSize(fyne.NewSize(800, 510))

	// Lifecycle hooks are always on: install or refresh them at every launch.
	// The install is idempotent and leaves unchanged files untouched.
	go func() {
		if err := activity.InstallHooks(); err != nil {
			slog.Warn("install provider lifecycle hooks", "err", err)
		}
	}()
	interval := time.Duration(a.Preferences().IntWithFallback(refreshPrefKey, int(defaultRefreshInterval/time.Second))) * time.Second
	intervalChanged := make(chan time.Duration, 1)
	refreshLabels := make([]string, len(refreshOptions))
	selectedLabel := ""
	for i, o := range refreshOptions {
		refreshLabels[i] = o.label
		if o.interval == interval {
			selectedLabel = o.label
		}
	}
	if selectedLabel == "" {
		interval = defaultRefreshInterval
		selectedLabel = "10 seconds"
	}
	refreshSelect := widget.NewSelect(refreshLabels, nil)
	refreshSelect.SetSelected(selectedLabel)
	refreshSelect.OnChanged = func(label string) {
		for _, o := range refreshOptions {
			if o.label == label {
				a.Preferences().SetInt(refreshPrefKey, int(o.interval/time.Second))
				select {
				case <-intervalChanged:
				default:
				}
				intervalChanged <- o.interval
				return
			}
		}
	}
	refreshRow := container.NewHBox(widget.NewLabel("Refresh every"), refreshSelect)
	status := container.NewBorder(nil, nil, nil, refreshRow)
	content := container.NewBorder(container.NewVBox(status, widget.NewSeparator()), nil, nil, nil, gridScroll)
	w.SetContent(content)
	boardCache := make(map[int]string)

	var latestMu sync.Mutex
	var latest liveData
	pulsePhase := 0
	render := func(data liveData, phase int) {
		configMu.RLock()
		current := config
		configMu.RUnlock()
		fyne.Do(func() {
			updatePreview(tiles, data, current, phase)
			if bitmap, err := image.Encode(herdrPanel(data.herdr), image.Options{Width: image.DefaultStripSize, Height: image.DefaultStripSize * 3, Quality: 95}); err == nil {
				stripPreview.setBitmap(bitmap)
			}
		})
		refreshBoard(proto, data, current, phase, &writeMu, boardCache)
	}
	update := func() {
		data := readLiveData()
		latestMu.Lock()
		latest = data
		phase := pulsePhase
		latestMu.Unlock()
		render(data, phase)
	}
	// While a Herdr agent is blocked, pulse the affected provider's logo tile
	// with a red frame. The board cache limits uploads to the logo tiles.
	go func() {
		ticker := time.NewTicker(pulseStep)
		defer ticker.Stop()
		pulsing := false
		for range ticker.C {
			latestMu.Lock()
			data := latest
			attention := len(data.herdr.Attention) > 0
			if attention {
				pulsePhase++
			}
			phase := pulsePhase
			latestMu.Unlock()
			if attention || pulsing {
				render(data, phase)
			}
			pulsing = attention
		}
	}()
	refreshAction = func() { go update() }
	refresh.Action = refreshAction
	refreshAction()

	go func() {
		ticker := time.NewTicker(interval)
		defer ticker.Stop()
		for {
			select {
			case <-ticker.C:
				update()
			case next := <-intervalChanged:
				ticker.Reset(next)
				update()
			}
		}
	}()
	w.Show()
	// The native window exists once shown; put the S15 status in its title bar.
	fyne.Do(func() { setWindowStatus(w, deviceStatus, deviceDetail) })
	a.Run()
	return nil
}

// deviceStatusText returns a short title-bar status for the S15 and, on
// error, the full message for its tooltip.
func deviceStatusText(err error) (string, string) {
	switch {
	case err == nil:
		return "S15: connected", ""
	case errors.Is(err, device.ErrNotFound):
		return "S15: not found", err.Error()
	case strings.Contains(err.Error(), "exclusive access"):
		return "S15: in use by another app", err.Error()
	default:
		return "S15: unavailable", err.Error()
	}
}

func openDevice() (*device.Device, error) {
	devices, err := device.Find(0, 0)
	if err != nil {
		return nil, err
	}
	if len(devices) == 0 {
		return nil, device.ErrNotFound
	}
	if err := devices[0].Open(); err != nil {
		return nil, err
	}
	return devices[0], nil
}

// CalibrateKeyPositions writes each desktop-grid position number to its
// corresponding logical key so the hardware's physical mapping can be read
// from a photo of the panel.
func CalibrateKeyPositions() error {
	dev, err := openDevice()
	if err != nil {
		return err
	}
	defer dev.Close()
	proto := protocol.New(dev)
	for id := 1; id <= activity.MaxTasks*3; id++ {
		row, col := (id-1)/boardColumns+1, (id-1)%boardColumns+1
		opts := image.DefaultOptions(image.DefaultKeySize)
		opts.Rotate180 = false
		opts.Rotate90CCW = true
		jpeg, err := image.RenderActivityTile("APP POSITION", fmt.Sprintf("%02d", id), fmt.Sprintf("ROW %d COL %d", row, col), "#17202B", "#62C4FF", opts)
		if err != nil {
			return err
		}
		if err := proto.SetKeyImage(id, jpeg); err != nil {
			return err
		}
	}
	return proto.Refresh()
}

func defaultBoardConfig() boardConfig {
	var c boardConfig
	for row, logo := range []tileChoice{logoGrok, logoClaude, logoOpenAI} {
		c.Tiles[row] = [boardColumns]tileChoice{logo, usagePercent, running, last24h, running}
	}
	// Grok reports a single weekly window.
	c.Tiles[0] = [boardColumns]tileChoice{logoGrok, blank, usageWeek, running, tokenSparks}
	// Claude and Codex report separate 5-hour and weekly windows.
	for _, row := range []int{1, 2} {
		c.Tiles[row] = [boardColumns]tileChoice{c.Tiles[row][0], usage5H, usageWeek, running, tokenSparks}
	}
	return c
}

func updatePreview(tiles []*previewTile, data liveData, config boardConfig, phase int) {
	for row, p := range data.providers {
		for col := 0; col < boardColumns; col++ {
			spec := makeTile(p, data, config.Tiles[row][col], phase)
			bitmap, err := tileBitmap(spec, false)
			if err == nil {
				tiles[row*boardColumns+col].setBitmap(bitmap)
			}
		}
	}
}

// makeTile builds a tile's content; logo tiles carry the attention pulse for
// their provider when one of its Herdr agents is blocked.
func makeTile(p activity.Provider, data liveData, choice tileChoice, phase int) tileSpec {
	spec := makeTileContent(p, data, choice)
	if spec.logoProvider != "" && data.herdr.Attention[spec.logoProvider] {
		spec.alert = pulseLevel(phase)
	}
	return spec
}

func makeTileContent(p activity.Provider, data liveData, choice tileChoice) tileSpec {
	usage := data.usage[p.ID]
	switch choice {
	case logoGrok:
		return tileSpec{header: "GROK", title: "GROK", state: "LOGO", colorProvider: "grok", logoProvider: "grok"}
	case logoClaude:
		return tileSpec{header: "CLAUDE", title: "CLAUDE", state: "LOGO", colorProvider: "claude", logoProvider: "claude"}
	case logoOpenAI:
		return tileSpec{header: "OPENAI", title: "OPENAI", state: "LOGO", colorProvider: "openai", logoProvider: "openai"}
	case usagePercent:
		label := strings.ToUpper(p.ID) + " % USAGE"
		if !usage.Available {
			return tileSpec{header: label, title: "NO DATA", state: "% USAGE", colorProvider: p.ID}
		}
		return tileSpec{header: label, title: fmt.Sprintf("%.1f%%", usage.UsedPercent), state: "% USAGE", colorProvider: p.ID, overBurn: usage.OverBurnRate(usage.Window, usage.UsedPercent, time.Now())}
	case blank:
		return tileSpec{state: "BLANK"}
	case tokenSparks:
		series := data.tokens[p.ID]
		return tileSpec{state: "TOKENS", colorProvider: p.ID, sparks: []image.SparklineBand{
			{Label: "1H", Values: series.Hour},
			{Label: "1D", Values: series.Day},
			{Label: "1W", Values: series.Week},
		}}
	case usage5H, usageWeek:
		window, suffix := activity.Window5H, " 5H %"
		if choice == usageWeek {
			window, suffix = activity.WindowWeek, " WEEK %"
		}
		label := strings.ToUpper(p.ID) + suffix
		percent, ok := usage.WindowPercent(window)
		if !ok {
			return tileSpec{header: label, title: "NO DATA", state: "% USAGE", colorProvider: p.ID}
		}
		return tileSpec{header: label, title: fmt.Sprintf("%.1f%%", percent), state: "% USAGE", colorProvider: p.ID, overBurn: usage.OverBurnRate(window, percent, time.Now())}
	case last24h:
		return tileSpec{header: "TASKS · 24H", title: fmt.Sprintf("%d", p.TasksLast24h), state: "LAST 24 HOURS", colorProvider: p.ID}
	default:
		return tileSpec{header: strings.ToUpper(p.ID) + " RUNNING", title: fmt.Sprintf("%d", runningCount(p)), state: "RUNNING NOW", colorProvider: p.ID}
	}
}

func refreshBoard(proto *protocol.Protocol, data liveData, config boardConfig, phase int, mu *sync.Mutex, cache map[int]string) {
	if proto == nil {
		return
	}
	mu.Lock()
	defer mu.Unlock()
	changed := false
	for row, p := range data.providers {
		for col := 0; col < boardColumns; col++ {
			// SetKeyImage applies the S15 physical-to-firmware map. Keep this
			// logical id in the same top-to-bottom, left-to-right order as preview.
			keyID := row*boardColumns + col + 1
			tile := makeTile(p, data, config.Tiles[row][col], phase)
			cacheKey := tile.cacheKey()
			if cache[keyID] == cacheKey {
				continue
			}
			jpeg, err := tileBitmap(tile, true)
			if err != nil {
				continue
			}
			if err := proto.SetKeyImage(keyID, jpeg); err != nil {
				slog.Warn("update S15 tile", "key", keyID, "err", err)
				continue
			}
			cache[keyID] = cacheKey
			changed = true
		}
	}
	panel := herdrPanel(data.herdr)
	if key := fmt.Sprintf("herdr|%+v", data.herdr); cache[stripCacheKey] != key {
		if zones, err := image.SplitSidePanel(panel, stripPanelOptions()); err == nil {
			ok := true
			for i, jpeg := range zones {
				if err := proto.SetStripImage(i+1, jpeg); err != nil {
					slog.Warn("update S15 strip", "zone", i+1, "err", err)
					ok = false
				}
			}
			if ok {
				cache[stripCacheKey] = key
			}
			changed = true
		}
	}
	if changed {
		if err := proto.Refresh(); err != nil {
			slog.Warn("refresh S15", "err", err)
		}
	}
}

func tileBitmap(tile tileSpec, rotateForPanel bool) ([]byte, error) {
	palette := providerColors[tile.colorProvider]
	if tile.logoProvider != "" {
		opts := image.DefaultOptions(image.DefaultKeySize)
		opts.Rotate180 = false
		opts.Rotate90CCW = rotateForPanel
		opts.BottomBlackRows = boardBottomPaddingRows
		if tile.alert > 0 {
			opts.BorderWidth, opts.BorderColor = 6, pulseColor(tile.alert)
		}
		labelColors := map[string]string{"grok": "#FFFFFF", "claude": "#FFF0E5", "openai": "#FFFFFF"}
		// A PNG mark (white on black) takes precedence over the SVG.
		if logo, err := providerLogos.ReadFile("assets/providers/" + tile.logoProvider + ".png"); err == nil {
			return image.RenderProviderRasterLogoTile(logo, tile.title, "#000000", labelColors[tile.logoProvider], opts)
		}
		svg, err := providerLogos.ReadFile("assets/providers/" + tile.logoProvider + ".svg")
		if err != nil {
			return nil, err
		}
		logoBackgrounds := map[string]string{"claude": "#2C211D", "openai": "#000000"}
		logoColors := map[string]string{"claude": "#D97757", "openai": "#FFFFFF"}
		return image.RenderProviderLogoTile(svg, tile.title, logoBackgrounds[tile.logoProvider], logoColors[tile.logoProvider], labelColors[tile.logoProvider], opts)
	}
	if tile.state == "BLANK" {
		opts := image.DefaultOptions(image.DefaultKeySize)
		opts.Rotate180 = false
		opts.Rotate90CCW = rotateForPanel
		return image.RenderBlankTile(opts)
	}
	accent := palette[2]
	if tile.state == "LAST 24 HOURS" || tile.state == "LOGO" {
		accent = "#9AA3B2"
	}
	opts := image.DefaultOptions(image.DefaultKeySize)
	opts.Rotate180 = false
	opts.Rotate90CCW = rotateForPanel
	opts.BottomBlackRows = boardBottomPaddingRows
	if tile.state == "TOKENS" {
		return image.RenderSparklineTile(tile.sparks, palette[0], palette[2], opts)
	}
	if tile.state == "% USAGE" || tile.state == "RUNNING NOW" {
		if tile.overBurn {
			opts.BorderWidth, opts.BorderColor = overBurnBorder, overBurnColor
		}
		return image.RenderUsageTile(tile.header, tile.title, palette[0], opts)
	}
	return image.RenderActivityTile(tile.header, tile.title, tile.state, palette[0], accent, opts)
}

func choiceLabel(choice tileChoice) string {
	switch choice {
	case logoGrok:
		return "Grok logo"
	case logoClaude:
		return "Claude logo"
	case logoOpenAI:
		return "OpenAI logo"
	case usagePercent:
		return "% usage"
	case usage5H:
		return "5-hour % usage"
	case usageWeek:
		return "Weekly % usage"
	case blank:
		return "Blank"
	case tokenSparks:
		return "Token sparklines"
	case last24h:
		return "Tasks in last 24 hours"
	default:
		return "Tasks running"
	}
}

func choiceFromLabel(label string) tileChoice {
	for _, choice := range []tileChoice{logoGrok, logoClaude, logoOpenAI, usagePercent, usage5H, usageWeek, running, last24h, tokenSparks, blank} {
		if choiceLabel(choice) == label {
			return choice
		}
	}
	return running
}

func loadBoardConfig() (boardConfig, error) {
	path, err := boardConfigPath()
	if err != nil {
		return defaultBoardConfig(), err
	}
	b, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return defaultBoardConfig(), nil
		}
		return defaultBoardConfig(), err
	}
	var config boardConfig
	if err := json.Unmarshal(b, &config); err != nil {
		return defaultBoardConfig(), err
	}
	defaults := defaultBoardConfig()
	for row := range config.Tiles {
		for col, choice := range config.Tiles[row] {
			if choiceLabel(choice) == "Tasks running" && choice != running {
				config.Tiles[row][col] = defaults.Tiles[row][col]
			}
		}
	}
	return config, nil
}

func saveBoardConfig(config boardConfig) error {
	path, err := boardConfigPath()
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	b, err := json.MarshalIndent(config, "", "  ")
	if err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

func boardConfigPath() (string, error) {
	dir, err := activity.SupportDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "board.json"), nil
}

func runningCount(p activity.Provider) int {
	count := 0
	for _, t := range p.Tasks {
		switch t.State {
		case "ACTIVE", "APPROVAL", "INPUT":
			count++
		}
	}
	return count
}

// stripCacheKey is the board-cache slot for the side strip; key tiles use 1–15.
const stripCacheKey = 0

// herdrPanel lays out Herdr's agent counts across the three strip zones:
// totals on top, working agents in the middle and blocked agents (those
// waiting on you) at the bottom, which turns red when any are blocked.
func herdrPanel(h activity.HerdrStats) *goimage.RGBA {
	const (
		bg      = "#14181F"
		dim     = "#9AA3B2"
		working = "#73D3A5"
		alertBg = "#5A1414"
		alert   = "#FF7A6B"
	)
	if !h.Available {
		return image.RenderSidePanel([3]image.PanelZone{
			{Label: "HERDR", Value: "OFF", Detail: "NOT RUNNING", Bg: bg, Accent: dim},
			{Label: "WORKING", Value: "-", Bg: bg, Accent: dim},
			{Label: "BLOCKED", Value: "-", Bg: bg, Accent: dim},
		}, image.DefaultStripSize)
	}
	blocked := image.PanelZone{Label: "BLOCKED", Value: fmt.Sprint(h.Blocked), Detail: fmt.Sprintf("DONE %d", h.Done), Bg: bg, Accent: dim}
	if h.Blocked > 0 {
		blocked.Bg, blocked.Accent = alertBg, alert
	}
	return image.RenderSidePanel([3]image.PanelZone{
		{Label: "HERDR AGENTS", Value: fmt.Sprint(h.Agents), Detail: fmt.Sprintf("%dWS %dPANES", h.Workspaces, h.Panes), Bg: bg, Accent: "#62C4FF"},
		{Label: "WORKING", Value: fmt.Sprint(h.Working), Detail: fmt.Sprintf("IDLE %d", h.Idle), Bg: bg, Accent: working},
		blocked,
	}, image.DefaultStripSize)
}

const (
	pulseStep   = 200 * time.Millisecond
	pulseLevels = 5 // brightness steps from dim to full red
)

// pulseLevel turns a running phase into a 1..pulseLevels triangle wave, so
// the frame brightens then dims over one cycle.
func pulseLevel(phase int) int {
	cycle := 2 * (pulseLevels - 1)
	step := phase % cycle
	if step >= pulseLevels {
		step = cycle - step
	}
	return step + 1
}

func pulseColor(level int) color.RGBA {
	t := float64(level-1) / float64(pulseLevels-1)
	lerp := func(a, b uint8) uint8 { return uint8(float64(a) + t*(float64(b)-float64(a))) }
	return color.RGBA{R: lerp(0x50, 0xFF), G: lerp(0x0C, 0x2A), B: lerp(0x0C, 0x2A), A: 0xff}
}

// A usage tile gets a red frame when that window is being used faster than
// an even pace would allow before it resets.
const overBurnBorder = 3

var overBurnColor = color.RGBA{R: 0xE5, G: 0x2E, B: 0x2E, A: 0xff}

// stripPanelOptions encodes the side-strip zones for the S15. The strip LCDs
// turn their images clockwise like the keys do, so each zone is counter-
// rotated 90° the same way the key tiles are (see tileBitmap).
func stripPanelOptions() image.Options {
	opts := image.DefaultStripOptions(image.DefaultStripSize)
	opts.Rotate180 = false
	opts.Rotate90CCW = true
	return opts
}
