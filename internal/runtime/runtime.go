package runtime

import (
	"context"
	"fmt"
	"log/slog"
	"sync"
	"time"

	"github.com/ack3rs/burnrate/internal/actions"
	"github.com/ack3rs/burnrate/internal/config"
	"github.com/ack3rs/burnrate/internal/device"
	"github.com/ack3rs/burnrate/internal/image"
	"github.com/ack3rs/burnrate/internal/protocol"
)

// Options configure the key-event daemon.
type Options struct {
	SyncOnStart bool
	AllowShell  bool
	DryRun      bool
	Verbose     bool
	Logger      *slog.Logger
}

// Runtime listens for key events and dispatches actions.
type Runtime struct {
	dev     *device.Device
	cfg     *config.Config
	proto   *protocol.Protocol
	exec    *actions.Executor
	opts    Options
	logger  *slog.Logger
	writeMu sync.Mutex // serialize HID image writes (keys + alerts + strip)
}

// New builds a Runtime. Device should already be Open.
func New(dev *device.Device, cfg *config.Config, opts Options) (*Runtime, error) {
	if dev == nil || cfg == nil {
		return nil, fmt.Errorf("device and config required")
	}
	logger := opts.Logger
	if logger == nil {
		logger = slog.Default()
	}
	return &Runtime{
		dev:   dev,
		cfg:   cfg,
		proto: protocol.New(dev),
		exec: actions.NewExecutor(actions.Options{
			AllowShell: opts.AllowShell,
			DryRun:     opts.DryRun,
			Logger:     logger,
		}),
		opts:   opts,
		logger: logger,
	}, nil
}

// Run blocks until ctx is cancelled or a fatal device error occurs.
func (r *Runtime) Run(ctx context.Context) error {
	if r.opts.SyncOnStart {
		if err := r.syncImages(); err != nil {
			return fmt.Errorf("sync-on-start: %w", err)
		}
	}

	// Start alert pollers (monitoring tiles).
	alerts := r.cfg.AlertKeys()
	if len(alerts) > 0 && !r.opts.AllowShell && !r.opts.DryRun {
		r.logger.Warn("alert buttons need --allow-shell to poll; showing error tiles",
			"count", len(alerts))
	}
	for _, k := range alerts {
		k := k
		go r.alertLoop(ctx, k)
	}

	// Unblock Read when ctx is cancelled by closing the device.
	go func() {
		<-ctx.Done()
		_ = r.dev.Close()
	}()

	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		default:
		}

		ev, err := r.proto.ReadEvent()
		if err != nil {
			select {
			case <-ctx.Done():
				return ctx.Err()
			default:
				return fmt.Errorf("read event: %w", err)
			}
		}
		if !ev.Down {
			continue // ignore release for v1
		}

		key := r.cfg.KeyByID(ev.KeyID)
		if key == nil {
			if r.opts.Verbose {
				r.logger.Info("unbound key", "id", ev.KeyID)
			}
			continue
		}

		go func(k config.Key) {
			defer func() {
				if rec := recover(); rec != nil {
					r.logger.Error("action panic", "key", k.ID, "panic", rec)
				}
			}()
			if err := r.exec.Run(ctx, k); err != nil {
				r.logger.Error("action failed", "key", k.ID, "err", err)
			} else if r.opts.Verbose {
				r.logger.Info("action ok", "key", k.ID, "label", k.Label, "alert", k.IsAlert)
			}
		}(*key)
	}
}

// alertLoop polls a type=alert key on its interval and paints the LCD.
func (r *Runtime) alertLoop(ctx context.Context, k config.Key) {
	interval := time.Duration(r.cfg.EffectiveAlertInterval(k)) * time.Second
	if interval < time.Second {
		interval = time.Second
	}

	// Run immediately, then on ticker.
	r.pollAndPaint(ctx, k)

	t := time.NewTicker(interval)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			r.pollAndPaint(ctx, k)
		}
	}
}

func (r *Runtime) pollAndPaint(ctx context.Context, k config.Key) {
	opts := image.DefaultOptions(image.DefaultKeySize)
	var jpeg []byte
	var err error

	rgb, pollErr := r.exec.PollRGB(ctx, k.PollCommand, k.PollCwd)
	if pollErr != nil {
		if r.opts.Verbose {
			r.logger.Warn("alert poll failed", "key", k.ID, "name", k.Name, "err", pollErr)
		}
		jpeg, err = image.AlertError(opts)
	} else {
		if r.opts.Verbose {
			r.logger.Info("alert poll ok", "key", k.ID, "name", k.Name,
				"r", rgb.R, "g", rgb.G, "b", rgb.B)
		}
		jpeg, err = image.SolidRGB(rgb.R, rgb.G, rgb.B, opts)
	}
	if err != nil {
		r.logger.Error("alert image encode", "key", k.ID, "err", err)
		return
	}

	r.writeMu.Lock()
	defer r.writeMu.Unlock()
	if err := r.proto.SetKeyImage(k.ID, jpeg); err != nil {
		r.logger.Error("alert set image", "key", k.ID, "err", err)
		return
	}
	if err := r.proto.Refresh(); err != nil {
		r.logger.Error("alert refresh", "key", k.ID, "err", err)
	}
}

func (r *Runtime) syncImages() error {
	r.writeMu.Lock()
	defer r.writeMu.Unlock()

	if err := r.proto.WakeScreen(); err != nil {
		// non-fatal on some firmwares
		r.logger.Debug("wake", "err", err)
	}
	if r.cfg.Global.Brightness > 0 {
		if err := r.proto.SetBrightness(r.cfg.Global.Brightness); err != nil {
			return err
		}
	}
	if r.cfg.Global.ClearUnconfigured {
		if err := r.proto.ClearAll(); err != nil {
			return err
		}
	}
	for _, k := range r.cfg.Keys {
		jpeg, err := image.PrepareKey(k, image.DefaultKeySize)
		if err != nil {
			return fmt.Errorf("key %d: %w", k.ID, err)
		}
		if jpeg == nil {
			continue
		}
		if err := r.proto.SetKeyImage(k.ID, jpeg); err != nil {
			return fmt.Errorf("key %d: %w", k.ID, err)
		}
	}

	// Side panel: full image split, then per-zone [[strip]] overrides.
	zones := [3][]byte{}
	if r.cfg.Side.Image != "" {
		parts, err := image.PrepareSidePanel(r.cfg.Side.Image, image.DefaultStripSize)
		if err != nil {
			return fmt.Errorf("side image: %w", err)
		}
		zones = parts
	}
	for _, s := range r.cfg.Strip {
		jpeg, err := image.PrepareStrip(s, image.DefaultStripSize)
		if err != nil {
			return fmt.Errorf("strip %d: %w", s.ID, err)
		}
		if jpeg == nil {
			continue
		}
		if s.ID < 1 || s.ID > 3 {
			return fmt.Errorf("strip id %d out of range 1–3", s.ID)
		}
		zones[s.ID-1] = jpeg
	}
	for i, jpeg := range zones {
		if jpeg == nil {
			continue
		}
		if err := r.proto.SetStripImage(i+1, jpeg); err != nil {
			return fmt.Errorf("strip %d: %w", i+1, err)
		}
	}

	return r.proto.Refresh()
}
