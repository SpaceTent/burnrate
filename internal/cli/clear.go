package cli

import (
	"fmt"

	"github.com/ack3rs/burnrate/internal/protocol"
	"github.com/spf13/cobra"
)

var clearKeyID int

var clearCmd = &cobra.Command{
	Use:   "clear",
	Short: "Clear one key or all keys on the device",
	RunE: func(cmd *cobra.Command, args []string) error {
		dev, err := openFirst()
		if err != nil {
			return err
		}
		defer dev.Close()

		proto := protocol.New(dev)
		if err := proto.WakeScreen(); err != nil {
			return err
		}
		if clearKeyID == 0 {
			if err := proto.ClearAll(); err != nil {
				return err
			}
			_ = proto.Refresh()
			fmt.Println("cleared all keys")
			return nil
		}
		if clearKeyID < 1 || clearKeyID > 15 {
			return fmt.Errorf("id must be 1–15, got %d", clearKeyID)
		}
		if err := proto.ClearKey(clearKeyID); err != nil {
			return err
		}
		_ = proto.Refresh()
		fmt.Printf("cleared key %d\n", clearKeyID)
		return nil
	},
}

func init() {
	clearCmd.Flags().IntVar(&clearKeyID, "id", 0, "key id (1–15); omit to clear all")
}
