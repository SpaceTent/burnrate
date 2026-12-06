package cli

import (
	"fmt"
	"os"

	"github.com/ack3rs/burnrate/internal/activity"
	"github.com/ack3rs/burnrate/internal/dashboard"
	"github.com/ack3rs/burnrate/internal/version"
	"github.com/spf13/cobra"
)

// Process exit codes.
const (
	ExitOK       = 0
	ExitUsage    = 1
	ExitNoDevice = 2
	ExitIO       = 3
)

// Version is the release version, stamped at build time into the version
// package so the live board's title shows it too.
var Version = version.Version

var (
	configPath string
	verbose    bool
)

var rootCmd = &cobra.Command{
	Use:   "burnrate",
	Short: "Configure STREONOR Stream Controller S15 from the command line",
	Long: `burnrate talks to a STREONOR S15 (S15_2428) over USB HID
(VID 0x1500 / PID 0x3005, Mirabox CRT protocol family).

Use a TOML config to set key images and host-side actions.
Quit the official STREONOR app before using this tool (exclusive device access).`,
	Version:       Version,
	SilenceUsage:  true,
	SilenceErrors: true,
	RunE:          func(cmd *cobra.Command, args []string) error { return dashboard.Run() },
}

// Execute runs the root command.
func Execute() error {
	if err := rootCmd.Execute(); err != nil {
		fmt.Fprintln(os.Stderr, "error:", err)
		return err
	}
	return nil
}

// ExitCode maps an error to a process exit status (see Exit* constants).
func ExitCode(err error) int {
	return exitCode(err)
}

func init() {
	rootCmd.PersistentFlags().StringVarP(&configPath, "config", "c", "deck.toml", "path to TOML deck config")
	rootCmd.PersistentFlags().BoolVarP(&verbose, "verbose", "v", false, "verbose logging")

	rootCmd.AddCommand(listCmd)
	rootCmd.AddCommand(infoCmd)
	rootCmd.AddCommand(validateCmd)
	rootCmd.AddCommand(applyCmd)
	rootCmd.AddCommand(setKeyCmd)
	rootCmd.AddCommand(setStripCmd)
	rootCmd.AddCommand(setSideCmd)
	rootCmd.AddCommand(clearCmd)
	rootCmd.AddCommand(brightnessCmd)
	rootCmd.AddCommand(listenCmd)
	rootCmd.AddCommand(runCmd)
	rootCmd.AddCommand(&cobra.Command{Use: "board", Short: "Open the live AI task board", RunE: func(cmd *cobra.Command, args []string) error { return dashboard.Run() }})
	rootCmd.AddCommand(&cobra.Command{Use: "calibrate", Short: "Show desktop tile positions 1–15 on the S15", Args: cobra.NoArgs, RunE: func(cmd *cobra.Command, args []string) error { return dashboard.CalibrateKeyPositions() }})
	rootCmd.AddCommand(hookCmd)
	rootCmd.AddCommand(&cobra.Command{Use: "connect", Short: "Install local lifecycle hooks for Grok, Claude and Codex", RunE: func(cmd *cobra.Command, args []string) error { return activity.InstallHooks() }})
}
