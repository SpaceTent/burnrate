package cli

import (
	"fmt"

	"github.com/ack3rs/burnrate/internal/image"
	"github.com/ack3rs/burnrate/internal/protocol"
	"github.com/spf13/cobra"
)

var (
	setKeyID    int
	setKeyImage string
)

var setKeyCmd = &cobra.Command{
	Use:   "set-key",
	Short: "Set a single key image on the device",
	RunE: func(cmd *cobra.Command, args []string) error {
		if setKeyID < 1 || setKeyID > 15 {
			return fmt.Errorf("id must be 1–15, got %d", setKeyID)
		}
		if setKeyImage == "" {
			return fmt.Errorf("--image is required")
		}

		jpeg, err := image.PrepareFile(setKeyImage, image.DefaultOptions(image.DefaultKeySize))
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
		if err := proto.SetKeyImage(setKeyID, jpeg); err != nil {
			return err
		}
		if err := proto.Refresh(); err != nil {
			return err
		}
		fmt.Printf("set key %d from %s\n", setKeyID, setKeyImage)
		return nil
	},
}

func init() {
	setKeyCmd.Flags().IntVar(&setKeyID, "id", 0, "key id (1–15)")
	setKeyCmd.Flags().StringVar(&setKeyImage, "image", "", "path to PNG/JPEG")
	_ = setKeyCmd.MarkFlagRequired("id")
	_ = setKeyCmd.MarkFlagRequired("image")
}
