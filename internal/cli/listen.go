package cli

import (
	"encoding/hex"
	"fmt"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/ack3rs/burnrate/internal/layout"
	"github.com/ack3rs/burnrate/internal/protocol"
	"github.com/spf13/cobra"
)

var listenRaw bool

var listenCmd = &cobra.Command{
	Use:   "listen",
	Short: "Print key presses/releases without running actions",
	Long: `Open the S15 and print every key event to the terminal.

No config is loaded and no host actions run — useful for checking the
physical key map and firmware report bytes.

  burnrate listen
  burnrate listen --raw   # also dump non-key HID reports as hex

Press Ctrl+C to stop.`,
	RunE: func(cmd *cobra.Command, args []string) error {
		dev, err := openFirst()
		if err != nil {
			return err
		}
		defer dev.Close()

		proto := protocol.New(dev)
		if err := proto.WakeScreen(); err != nil {
			return fmt.Errorf("wake: %w", err)
		}

		ctx, stop := signal.NotifyContext(cmd.Context(), os.Interrupt, syscall.SIGTERM)
		defer stop()

		// Unblock Read when cancelled.
		go func() {
			<-ctx.Done()
			_ = dev.Close()
		}()

		fmt.Printf("listening on %s (Ctrl+C to stop)\n", dev.String())
		fmt.Println("press keys — events only, no actions")
		if listenRaw {
			fmt.Println("raw mode: non-key reports will be dumped as hex")
		}
		fmt.Println()

		n := 0
		for {
			select {
			case <-ctx.Done():
				fmt.Printf("\nstopped after %d event(s)\n", n)
				return nil
			default:
			}

			report, err := proto.ReadReport()
			if err != nil {
				select {
				case <-ctx.Done():
					fmt.Printf("\nstopped after %d event(s)\n", n)
					return nil
				default:
					return fmt.Errorf("read: %w", err)
				}
			}

			ev, ok := protocol.ParseKeyEvent(report)
			if !ok {
				if listenRaw {
					dump := trimTrailingZeros(report)
					fmt.Printf("%s  raw  len=%d  %s\n",
						time.Now().Format("15:04:05.000"),
						len(report),
						hex.EncodeToString(dump),
					)
				}
				continue
			}

			n++
			state := "release"
			if ev.Down {
				state = "press  "
			}
			rowCol := "?"
			if row, col, err := layout.RowCol(ev.KeyID); err == nil {
				rowCol = fmt.Sprintf("r%d c%d", row, col)
			}
			line := fmt.Sprintf("%s  %s  physical=%-2d  device=%-2d  %s  state=0x%02x",
				time.Now().Format("15:04:05.000"),
				state,
				ev.KeyID,
				ev.DeviceKey,
				rowCol,
				ev.State,
			)
			if verbose || listenRaw {
				dump := trimTrailingZeros(report)
				if len(dump) > 32 {
					dump = dump[:32]
				}
				line += "  " + hex.EncodeToString(dump)
			}
			fmt.Println(line)
		}
	},
}

func init() {
	listenCmd.Flags().BoolVar(&listenRaw, "raw", false, "dump non-key HID reports as hex (and key report heads)")
}

// trimTrailingZeros shortens hex dumps by dropping trailing zero padding.
func trimTrailingZeros(b []byte) []byte {
	i := len(b)
	for i > 0 && b[i-1] == 0 {
		i--
	}
	if i == 0 {
		return b[:min(16, len(b))]
	}
	// Keep a little context after the last non-zero.
	end := i + 4
	if end > len(b) {
		end = len(b)
	}
	return b[:end]
}

func min(a, b int) int {
	if a < b {
		return a
	}
	return b
}
