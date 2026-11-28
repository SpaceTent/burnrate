package cli

import (
	"fmt"

	"github.com/ack3rs/burnrate/internal/config"
	"github.com/ack3rs/burnrate/internal/device"
	"github.com/ack3rs/burnrate/internal/image"
	"github.com/ack3rs/burnrate/internal/protocol"
	"github.com/spf13/cobra"
)

var applyCmd = &cobra.Command{
	Use:   "apply",
	Short: "Push key images and global settings from TOML to the device",
	RunE: func(cmd *cobra.Command, args []string) error {
		cfg, err := config.Load(configPath)
		if err != nil {
			return err
		}
		if warns := config.Validate(cfg, config.ValidateOptions{CheckImages: true}); len(warns) > 0 {
			for _, w := range warns {
				fmt.Printf("warning: %s\n", w)
			}
		}

		devs, err := device.Find(cfg.Device.VID, cfg.Device.PID)
		if err != nil {
			return err
		}
		dev, err := pickDevice(devs, cfg.Device.Serial)
		if err != nil {
			return err
		}
		if err := dev.Open(); err != nil {
			return err
		}
		defer dev.Close()

		proto := protocol.New(dev)

		if err := proto.WakeScreen(); err != nil {
			return fmt.Errorf("wake: %w", err)
		}
		if cfg.Global.Brightness > 0 {
			if err := proto.SetBrightness(cfg.Global.Brightness); err != nil {
				return fmt.Errorf("brightness: %w", err)
			}
		}

		if cfg.Global.ClearUnconfigured {
			if err := proto.ClearAll(); err != nil {
				return fmt.Errorf("clear: %w", err)
			}
		}

		keyCount := 0
		for _, k := range cfg.Keys {
			jpeg, err := image.PrepareKey(k, image.DefaultKeySize)
			if err != nil {
				return fmt.Errorf("key %d image: %w", k.ID, err)
			}
			if jpeg == nil {
				continue
			}
			if err := proto.SetKeyImage(k.ID, jpeg); err != nil {
				return fmt.Errorf("key %d set: %w", k.ID, err)
			}
			keyCount++
			if verbose {
				name := k.Name
				if k.Label != "" {
					name = k.Label
				}
				fmt.Printf("set key %d [%s] (%d frame(s))\n", k.ID, name, max(1, len(k.Frames)))
			}
		}

		stripCount, err := applyStripImages(proto, cfg)
		if err != nil {
			return err
		}

		if err := proto.Refresh(); err != nil {
			return fmt.Errorf("refresh: %w", err)
		}

		fmt.Printf("applied %d keys + %d strip zones to %s\n", keyCount, stripCount, dev.String())
		return nil
	},
}

// applyStripImages pushes [side] (full panel split) then [[strip]] overrides.
// Returns how many zones were written.
func applyStripImages(proto *protocol.Protocol, cfg *config.Config) (int, error) {
	// zone index 0..2; nil means unset
	zones := [3][]byte{}

	if cfg.Side.Image != "" {
		parts, err := image.PrepareSidePanel(cfg.Side.Image, image.DefaultStripSize)
		if err != nil {
			return 0, fmt.Errorf("side image: %w", err)
		}
		zones = parts
		if verbose {
			fmt.Printf("set side panel from %s\n", cfg.Side.Image)
		}
	}

	for _, s := range cfg.Strip {
		jpeg, err := image.PrepareStrip(s, image.DefaultStripSize)
		if err != nil {
			return 0, fmt.Errorf("strip %d image: %w", s.ID, err)
		}
		if jpeg == nil {
			continue
		}
		if s.ID < 1 || s.ID > 3 {
			return 0, fmt.Errorf("strip id %d out of range 1–3", s.ID)
		}
		zones[s.ID-1] = jpeg
		if verbose {
			fmt.Printf("set strip %d (%s)\n", s.ID, s.Label)
		}
	}

	n := 0
	for i, jpeg := range zones {
		if jpeg == nil {
			continue
		}
		if err := proto.SetStripImage(i+1, jpeg); err != nil {
			return n, fmt.Errorf("strip %d set: %w", i+1, err)
		}
		n++
	}
	return n, nil
}
