package cli

import (
	"fmt"

	"github.com/ack3rs/burnrate/internal/config"
	"github.com/spf13/cobra"
)

var validateCmd = &cobra.Command{
	Use:   "validate",
	Short: "Validate a TOML deck config without touching the device",
	RunE: func(cmd *cobra.Command, args []string) error {
		cfg, err := config.Load(configPath)
		if err != nil {
			return err
		}
		warns := config.Validate(cfg, config.ValidateOptions{CheckImages: false})
		for _, w := range warns {
			fmt.Printf("warning: %s\n", w)
		}
		side := ""
		if cfg.Side.Image != "" || len(cfg.Strip) > 0 {
			side = ", side/strip configured"
		}
		fmt.Printf("ok: %s (%d buttons bound, %d defs%s)\n",
			configPath, len(cfg.Keys), len(cfg.Defs), side)
		return nil
	},
}
