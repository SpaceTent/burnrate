package cli

import (
	"bufio"
	"fmt"
	"io"
	"os"

	"github.com/ack3rs/burnrate/internal/activity"
	"github.com/spf13/cobra"
)

var hookProvider string

var hookCmd = &cobra.Command{
	Use:   "hook",
	Short: "Record a local AI agent lifecycle event",
	RunE: func(cmd *cobra.Command, args []string) error {
		if hookProvider == "" {
			return fmt.Errorf("--provider is required")
		}
		return activity.ConsumeHook(hookProvider, bufio.NewReader(io.LimitReader(os.Stdin, 4*1024*1024)))
	},
}

func init() { hookCmd.Flags().StringVar(&hookProvider, "provider", "", "grok, claude or openai") }

// HookMain is the low-latency entry point used by installed provider hooks.
// It never fails the provider process or logs any payload content.
func HookMain(provider string) {
	_ = activity.ConsumeHook(provider, bufio.NewReader(io.LimitReader(os.Stdin, 4*1024*1024)))
}
