package cli

import (
	"fmt"
	"strconv"

	"github.com/ack3rs/burnrate/internal/protocol"
	"github.com/spf13/cobra"
)

var brightnessCmd = &cobra.Command{
	Use:   "brightness [0-100]",
	Short: "Set display brightness",
	Args:  cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		n, err := strconv.Atoi(args[0])
		if err != nil || n < 0 || n > 100 {
			return fmt.Errorf("brightness must be an integer 0–100")
		}

		dev, err := openFirst()
		if err != nil {
			return err
		}
		defer dev.Close()

		proto := protocol.New(dev)
		if err := proto.WakeScreen(); err != nil {
			return err
		}
		if err := proto.SetBrightness(n); err != nil {
			return err
		}
		fmt.Printf("brightness set to %d\n", n)
		return nil
	},
}
