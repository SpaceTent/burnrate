package cli

import (
	"fmt"

	"github.com/ack3rs/burnrate/internal/image"
	"github.com/ack3rs/burnrate/internal/layout"
	"github.com/ack3rs/burnrate/internal/protocol"
	"github.com/spf13/cobra"
)

var (
	setStripID    int
	setStripImage string
	setSideImage  string
)

var setStripCmd = &cobra.Command{
	Use:   "set-strip",
	Short: "Set one zone of the right mini display (id 1–3, top→bottom)",
	RunE: func(cmd *cobra.Command, args []string) error {
		if setStripID < 1 || setStripID > layout.StripCount {
			return fmt.Errorf("id must be 1–%d (top→bottom), got %d", layout.StripCount, setStripID)
		}
		if setStripImage == "" {
			return fmt.Errorf("--image is required")
		}

		jpeg, err := image.PrepareFile(setStripImage, image.DefaultStripOptions(image.DefaultStripSize))
		if err != nil {
			return err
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
		if err := proto.SetStripImage(setStripID, jpeg); err != nil {
			return err
		}
		if err := proto.Refresh(); err != nil {
			return err
		}
		fmt.Printf("set strip zone %d from %s\n", setStripID, setStripImage)
		return nil
	},
}

var setSideCmd = &cobra.Command{
	Use:   "set-side",
	Short: "Set the full right mini display from one image (split into 3 zones)",
	RunE: func(cmd *cobra.Command, args []string) error {
		if setSideImage == "" {
			return fmt.Errorf("--image is required")
		}

		parts, err := image.PrepareSidePanel(setSideImage, image.DefaultStripSize)
		if err != nil {
			return err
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
		for i, jpeg := range parts {
			if err := proto.SetStripImage(i+1, jpeg); err != nil {
				return err
			}
		}
		if err := proto.Refresh(); err != nil {
			return err
		}
		fmt.Printf("set side panel (3 zones) from %s\n", setSideImage)
		return nil
	},
}

func init() {
	setStripCmd.Flags().IntVar(&setStripID, "id", 0, "strip zone 1–3 (1=top, 3=bottom)")
	setStripCmd.Flags().StringVar(&setStripImage, "image", "", "path to PNG/JPEG")
	_ = setStripCmd.MarkFlagRequired("id")
	_ = setStripCmd.MarkFlagRequired("image")

	setSideCmd.Flags().StringVar(&setSideImage, "image", "", "path to PNG/JPEG (tall image preferred)")
	_ = setSideCmd.MarkFlagRequired("image")
}
