package device

import (
	"errors"
	"fmt"
	"sync"
)

// STREONOR S15 (S15_2428) USB identity, discovered on macOS via ioreg.
// Enumerates as "HOTSPOTEKUSB HID DEMO" (Hotspot/Soomfon OEM family).
const (
	DefaultVID = 0x1500
	DefaultPID = 0x3005

	// Vendor HID interface (not the keyboard composite interface).
	UsagePage = 0xFFA0
	Usage     = 0x0001

	// From HID report descriptor: input 512, output 1024.
	DefaultInputReportSize  = 512
	DefaultOutputReportSize = 1024
)

var (
	// ErrNotFound is returned when no matching device is connected.
	ErrNotFound = errors.New("device not found")
	// ErrNotOpen is returned when an I/O method is called before Open.
	ErrNotOpen = errors.New("device not open")
	// ErrNotImplemented is returned by stubs when HID is unavailable (no cgo).
	ErrNotImplemented = errors.New("HID backend not implemented (build with CGO_ENABLED=1)")
	// ErrBusy is returned when the device cannot be opened (often official app holds it).
	ErrBusy = errors.New("device busy — quit the official STREONOR app and retry")
)

// Info is a discovered USB HID device (not necessarily open).
type Info struct {
	VID          int
	PID          int
	Serial       string
	Product      string
	Path         string
	Manufacturer string
	UsagePage    int
	Usage        int
}

func (i Info) String() string {
	name := i.Product
	if name == "" {
		name = "STREONOR S15"
	}
	ser := i.Serial
	if ser == "" {
		ser = "-"
	}
	return fmt.Sprintf("%s vid=0x%04x pid=0x%04x serial=%s path=%s",
		name, i.VID, i.PID, ser, i.Path)
}

// Device is an open (or openable) handle to the stream controller.
type Device struct {
	Info
	mu      sync.Mutex
	open    bool
	backend any
}

func (d *Device) String() string {
	return d.Info.String()
}

// Find enumerates matching devices.
// If vid and/or pid are 0, DefaultVID/DefaultPID are used.
// Prefer the vendor HID interface (UsagePage/Usage); falls back to any match.
func Find(vid, pid int) ([]*Device, error) {
	if vid == 0 {
		vid = DefaultVID
	}
	if pid == 0 {
		pid = DefaultPID
	}
	return findHID(vid, pid)
}

// Open claims the device for exclusive I/O.
func (d *Device) Open() error {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.open {
		return nil
	}
	if err := d.openHID(); err != nil {
		return err
	}
	d.open = true
	return nil
}

// Close releases the device.
func (d *Device) Close() error {
	d.mu.Lock()
	defer d.mu.Unlock()
	if !d.open {
		return nil
	}
	err := d.closeHID()
	d.open = false
	d.backend = nil
	return err
}

// Write sends a raw HID output report to the device.
// data should include the leading report ID byte (0x00 when unused).
// Does not hold the device mutex across the OS write so a blocked Read
// cannot stall concurrent writers (protocol serializes its own writes).
func (d *Device) Write(data []byte) error {
	b, err := d.backendOrErr()
	if err != nil {
		return err
	}
	return d.writeHIDBackend(b, data)
}

// Read receives a raw HID input report from the device.
// Blocks until a report arrives or the device errors/closes.
func (d *Device) Read(buf []byte) (int, error) {
	b, err := d.backendOrErr()
	if err != nil {
		return 0, err
	}
	return d.readHIDBackend(b, buf)
}

// SetReadTimeout sets the HID read timeout in milliseconds.
// 0 = non-blocking; -1 = blocking (default).
func (d *Device) SetReadTimeout(ms int) error {
	b, err := d.backendOrErr()
	if err != nil {
		return err
	}
	return d.setReadTimeoutBackend(b, ms)
}

// FirmwareVersion attempts to read a firmware string (protocol-dependent).
func (d *Device) FirmwareVersion() (string, error) {
	b, err := d.backendOrErr()
	if err != nil {
		return "", err
	}
	return d.firmwareBackend(b)
}

func (d *Device) backendOrErr() (any, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if !d.open || d.backend == nil {
		return nil, ErrNotOpen
	}
	return d.backend, nil
}
