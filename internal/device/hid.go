//go:build cgo

package device

import (
	"fmt"
	"strings"

	hid "github.com/sstallion/go-hid"
)

func init() {
	// Best-effort init; enumeration still works if this fails on some platforms.
	_ = hid.Init()
}

type hidBackend struct {
	dev *hid.Device
}

func findHID(vid, pid int) ([]*Device, error) {
	var matched []*Device
	var anyMatch []*Device

	err := hid.Enumerate(uint16(vid), uint16(pid), func(info *hid.DeviceInfo) error {
		d := &Device{
			Info: Info{
				VID:          int(info.VendorID),
				PID:          int(info.ProductID),
				Serial:       info.SerialNbr,
				Product:      info.ProductStr,
				Path:         info.Path,
				Manufacturer: info.MfrStr,
				UsagePage:    int(info.UsagePage),
				Usage:        int(info.Usage),
			},
		}
		// Prefer human-readable product when OEM string is generic.
		if d.Product == "" || strings.Contains(strings.ToUpper(d.Product), "HOTSPOT") {
			d.Product = "STREONOR S15"
		}
		anyMatch = append(anyMatch, d)
		if int(info.UsagePage) == UsagePage && int(info.Usage) == Usage {
			matched = append(matched, d)
		}
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("enumerate HID: %w", err)
	}
	if len(matched) > 0 {
		return matched, nil
	}
	// Fall back to any VID/PID match (some stacks omit usage on enumerate).
	return anyMatch, nil
}

func (d *Device) openHID() error {
	var (
		dev *hid.Device
		err error
	)
	if d.Path != "" {
		dev, err = hid.OpenPath(d.Path)
	} else {
		serial := d.Serial
		dev, err = hid.Open(uint16(d.VID), uint16(d.PID), serial)
	}
	if err != nil {
		// Common when the official app already claimed the interface.
		return fmt.Errorf("%w: %v", ErrBusy, err)
	}
	_ = dev.SetNonblock(false)
	d.backend = &hidBackend{dev: dev}
	return nil
}

func (d *Device) closeHID() error {
	b, ok := d.backend.(*hidBackend)
	if !ok || b == nil || b.dev == nil {
		return nil
	}
	err := b.dev.Close()
	b.dev = nil
	return err
}

func (d *Device) writeHIDBackend(backend any, data []byte) error {
	b, ok := backend.(*hidBackend)
	if !ok || b == nil || b.dev == nil {
		return ErrNotOpen
	}
	n, err := b.dev.Write(data)
	if err != nil {
		return fmt.Errorf("hid write: %w", err)
	}
	if n != len(data) {
		return fmt.Errorf("hid write: short write %d/%d", n, len(data))
	}
	return nil
}

func (d *Device) readHIDBackend(backend any, buf []byte) (int, error) {
	b, ok := backend.(*hidBackend)
	if !ok || b == nil || b.dev == nil {
		return 0, ErrNotOpen
	}
	n, err := b.dev.Read(buf)
	if err != nil {
		return n, fmt.Errorf("hid read: %w", err)
	}
	return n, nil
}

func (d *Device) setReadTimeoutBackend(backend any, ms int) error {
	b, ok := backend.(*hidBackend)
	if !ok || b == nil || b.dev == nil {
		return ErrNotOpen
	}
	if ms == 0 {
		return b.dev.SetNonblock(true)
	}
	return b.dev.SetNonblock(false)
}

func (d *Device) firmwareBackend(backend any) (string, error) {
	b, ok := backend.(*hidBackend)
	if !ok || b == nil || b.dev == nil {
		return "", ErrNotOpen
	}
	// Feature report 0x01 is used on some Mirabox firmwares; S15 may not expose it.
	buf := make([]byte, 32)
	buf[0] = 0x01
	n, err := b.dev.GetFeatureReport(buf)
	if err != nil {
		return "", err
	}
	if n <= 1 {
		return "", fmt.Errorf("empty firmware report")
	}
	s := strings.TrimRight(string(buf[1:n]), "\x00")
	s = strings.TrimSpace(s)
	if s == "" {
		return "", fmt.Errorf("empty firmware string")
	}
	return s, nil
}
