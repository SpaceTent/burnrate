//go:build !cgo

package device

// Stub HID backend when CGO is disabled (e.g. pure-Go cross-compile without hidapi).

func findHID(vid, pid int) ([]*Device, error) {
	_ = vid
	_ = pid
	return nil, ErrNotImplemented
}

func (d *Device) openHID() error {
	return ErrNotImplemented
}

func (d *Device) closeHID() error {
	return nil
}

func (d *Device) writeHIDBackend(backend any, data []byte) error {
	_ = backend
	_ = data
	return ErrNotImplemented
}

func (d *Device) readHIDBackend(backend any, buf []byte) (int, error) {
	_ = backend
	_ = buf
	return 0, ErrNotImplemented
}

func (d *Device) setReadTimeoutBackend(backend any, ms int) error {
	_ = backend
	_ = ms
	return ErrNotImplemented
}

func (d *Device) firmwareBackend(backend any) (string, error) {
	_ = backend
	return "", ErrNotImplemented
}
