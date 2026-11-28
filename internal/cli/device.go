package cli

import (
	"errors"
	"fmt"
	"strings"

	"github.com/ack3rs/burnrate/internal/device"
)

// pickDevice selects a device from Find results, optionally by serial.
func pickDevice(devs []*device.Device, serial string) (*device.Device, error) {
	if len(devs) == 0 {
		return nil, fmt.Errorf("no device found: %w", device.ErrNotFound)
	}
	if serial == "" {
		return devs[0], nil
	}
	for _, d := range devs {
		if d.Serial == serial {
			return d, nil
		}
	}
	return nil, fmt.Errorf("no device with serial %q: %w", serial, device.ErrNotFound)
}

// openFirst opens the first matching default device (for commands without config).
func openFirst() (*device.Device, error) {
	devs, err := device.Find(0, 0)
	if err != nil {
		return nil, err
	}
	dev, err := pickDevice(devs, "")
	if err != nil {
		return nil, err
	}
	if err := dev.Open(); err != nil {
		return nil, err
	}
	return dev, nil
}

// exitCode maps errors to process exit codes from the plan.
func exitCode(err error) int {
	if err == nil {
		return ExitOK
	}
	if errors.Is(err, device.ErrNotFound) {
		return ExitNoDevice
	}
	if errors.Is(err, device.ErrBusy) || errors.Is(err, device.ErrNotOpen) || errors.Is(err, device.ErrNotImplemented) {
		return ExitIO
	}
	// Protocol / HID I/O often wraps device errors; treat HID failures as I/O.
	msg := err.Error()
	if strings.Contains(msg, "hid ") || strings.Contains(msg, "protocol.") ||
		strings.Contains(msg, "write:") || strings.Contains(msg, "read:") {
		return ExitIO
	}
	return ExitUsage
}
