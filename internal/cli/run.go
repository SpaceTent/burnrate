package cli

import (
	"fmt"
	"os"
	"os/signal"
	"syscall"

	"github.com/ack3rs/burnrate/internal/config"
	"github.com/ack3rs/burnrate/internal/device"
	"github.com/ack3rs/burnrate/internal/runtime"
	"github.com/spf13/cobra"
)

var (
	syncOnStart bool
	allowShell  bool
	dryRun      bool
)

var runCmd = &cobra.Command{
	Use:   "run",
	Short: "Daemon: listen for key presses and run actions from TOML",
	RunE: func(cmd *cobra.Command, args []string) error {
		cfg, err := config.Load(configPath)
		if err != nil {
			return err
		}
		if warns := config.Validate(cfg, config.ValidateOptions{CheckImages: syncOnStart}); len(warns) > 0 {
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

		rt, err := runtime.New(dev, cfg, runtime.Options{
			SyncOnStart: syncOnStart,
			AllowShell:  allowShell,
			DryRun:      dryRun,
			Verbose:     verbose,
		})
		if err != nil {
			return err
		}

		ctx, stop := signal.NotifyContext(cmd.Context(), os.Interrupt, syscall.SIGTERM)
		defer stop()

		fmt.Printf("listening on %s (Ctrl+C to stop)\n", dev.String())
		return rt.Run(ctx)
	},
}

func init() {
	runCmd.Flags().BoolVar(&syncOnStart, "sync-on-start", false, "apply key images before listening")
	runCmd.Flags().BoolVar(&allowShell, "allow-shell", false, "permit shell actions and alert poll commands")
	runCmd.Flags().BoolVar(&dryRun, "dry-run", false, "log actions without executing them")
}
