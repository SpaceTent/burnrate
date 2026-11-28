package cli

import (
	"fmt"

	"github.com/ack3rs/burnrate/internal/device"
	"github.com/spf13/cobra"
)

var listCmd = &cobra.Command{
	Use:   "list",
	Short: "List connected STREONOR devices",
	RunE: func(cmd *cobra.Command, args []string) error {
		devs, err := device.Find(0, 0)
		if err != nil {
			return err
		}
		if len(devs) == 0 {
			fmt.Println("no STREONOR devices found")
			fmt.Printf("(looking for vid=0x%04x pid=0x%04x; quit official app; check USB cable)\n",
				device.DefaultVID, device.DefaultPID)
			return nil
		}
		for i, d := range devs {
			fmt.Printf("%d: %s usage_page=0x%04x usage=0x%04x\n",
				i+1, d.String(), d.UsagePage, d.Usage)
		}
		return nil
	},
}
