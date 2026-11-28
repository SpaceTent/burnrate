package cli

import (
	"fmt"

	"github.com/ack3rs/burnrate/internal/device"
	"github.com/ack3rs/burnrate/internal/layout"
	"github.com/spf13/cobra"
)

var infoCmd = &cobra.Command{
	Use:   "info",
	Short: "Show device info / firmware (when protocol supports it)",
	RunE: func(cmd *cobra.Command, args []string) error {
		devs, err := device.Find(0, 0)
		if err != nil {
			return err
		}
		if len(devs) == 0 {
			return fmt.Errorf("no device found: %w", device.ErrNotFound)
		}
		for i, d := range devs {
			fmt.Printf("%d: %s\n", i+1, d.String())
			fmt.Printf("   usage_page=0x%04x usage=0x%04x manufacturer=%q\n",
				d.UsagePage, d.Usage, d.Manufacturer)
		}

		dev := devs[0]
		if err := dev.Open(); err != nil {
			return err
		}
		defer dev.Close()

		fw, err := dev.FirmwareVersion()
		if err != nil {
			fmt.Printf("firmware: (unavailable) %v\n", err)
		} else {
			fmt.Printf("firmware: %s\n", fw)
		}
		fmt.Printf("layout: %dx%d (%d keys), 293-class row remap\n",
			layout.Columns, layout.Rows, layout.KeyCount)
		fmt.Printf("defaults: vid=0x%04x pid=0x%04x out=%d in=%d\n",
			device.DefaultVID, device.DefaultPID,
			device.DefaultOutputReportSize, device.DefaultInputReportSize)
		return nil
	},
}
