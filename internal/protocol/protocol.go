package protocol

import (
	"fmt"
	"sync"
	"time"

	"github.com/ack3rs/burnrate/internal/device"
	"github.com/ack3rs/burnrate/internal/layout"
)

// Transport is the minimal I/O surface the protocol needs.
type Transport interface {
	Write(data []byte) error
	Read(buf []byte) (int, error)
}

// KeyEvent is a press or release from the device.
type KeyEvent struct {
	KeyID     int  // logical physical id 1–15 after layout remap
	DeviceKey int  // firmware key byte from the HID report
	State     int  // raw state byte from the report
	Down      bool // true = pressed (State != 0)
}

// CRT command prefix: "CRT\0\0"
var crtPrefix = []byte{0x43, 0x52, 0x54, 0x00, 0x00}

// Input report prefix on Mirabox-family firmwares: "ACK"
var ackPrefix = []byte{0x41, 0x43, 0x4B}

// Protocol encodes host→device Mirabox CRT commands for the S15.
// Confirmed family for STREONOR S15 (0x1500:0x3005) via HID descriptor
// and public reverse engineering of Hotspot/Soomfon/Mirabox Stream Docks.
type Protocol struct {
	t          Transport
	mu         sync.Mutex
	PacketSize int // HID output report payload size (1024 on S15)
	InputSize  int // HID input report size (512 on S15)
}

// New wraps a device transport with S15 defaults.
func New(t Transport) *Protocol {
	return &Protocol{
		t:          t,
		PacketSize: device.DefaultOutputReportSize,
		InputSize:  device.DefaultInputReportSize,
	}
}

// WakeScreen turns the panel on / resumes display (CRT DIS).
func (p *Protocol) WakeScreen() error {
	return p.sendCmd([]byte{0x44, 0x49, 0x53, 0x00, 0x00})
}

// ClearAll blanks every key (CRT CLE 0xFF).
func (p *Protocol) ClearAll() error {
	return p.sendCmd([]byte{0x43, 0x4C, 0x45, 0x00, 0x00, 0x00, 0xFF})
}

// ClearKey blanks a single logical key id (1–15).
func (p *Protocol) ClearKey(id int) error {
	devID, err := layout.PhysicalToDevice(id)
	if err != nil {
		return err
	}
	return p.sendCmd([]byte{0x43, 0x4C, 0x45, 0x00, 0x00, 0x00, byte(devID)})
}

// SetBrightness sets brightness 0–100 (CRT LIG).
func (p *Protocol) SetBrightness(percent int) error {
	if percent < 0 || percent > 100 {
		return fmt.Errorf("brightness %d out of range 0–100", percent)
	}
	return p.sendCmd([]byte{0x4C, 0x49, 0x47, 0x00, 0x00, byte(percent)})
}

// SetKeyImage uploads a prepared JPEG for logical key id (1–15).
// Caller should call Refresh after a batch of uploads.
func (p *Protocol) SetKeyImage(id int, jpeg []byte) error {
	devID, err := layout.PhysicalToDevice(id)
	if err != nil {
		return err
	}
	if err := p.SetDeviceImage(devID, jpeg); err != nil {
		return fmt.Errorf("key %d: %w", id, err)
	}
	return nil
}

// SetStripImage uploads a prepared JPEG for a side-panel strip zone (1–3, top→bottom).
// These are not keys; device BAT ids are 16–18 on HSV-293S-class firmware.
// Caller should call Refresh after a batch of uploads.
func (p *Protocol) SetStripImage(zone int, jpeg []byte) error {
	devID, err := layout.StripToDevice(zone)
	if err != nil {
		return err
	}
	if err := p.SetDeviceImage(devID, jpeg); err != nil {
		return fmt.Errorf("strip %d: %w", zone, err)
	}
	return nil
}

// ClearStrip blanks a single side-panel strip zone (1–3).
func (p *Protocol) ClearStrip(zone int) error {
	devID, err := layout.StripToDevice(zone)
	if err != nil {
		return err
	}
	return p.sendCmd([]byte{0x43, 0x4C, 0x45, 0x00, 0x00, 0x00, byte(devID)})
}

// SetDeviceImage uploads a prepared JPEG using a raw firmware device key id
// (1–15 for keys after remap, 16–18 for side strip zones). Prefer SetKeyImage
// or SetStripImage unless you know the wire id.
func (p *Protocol) SetDeviceImage(deviceKey int, jpeg []byte) error {
	if deviceKey < 1 || deviceKey > 0xFF {
		return fmt.Errorf("device key %d out of range", deviceKey)
	}
	if len(jpeg) == 0 {
		return fmt.Errorf("empty image for device key %d", deviceKey)
	}
	if len(jpeg) > 0xFFFF {
		return fmt.Errorf("image for device key %d too large (%d bytes)", deviceKey, len(jpeg))
	}

	// BAT header: "BAT" + 00 00 + BE16(size) + device key id
	hdr := []byte{
		0x42, 0x41, 0x54,
		0x00, 0x00,
		byte(len(jpeg) >> 8), byte(len(jpeg)),
		byte(deviceKey),
	}
	if err := p.sendCmd(hdr); err != nil {
		return fmt.Errorf("BAT header device key %d: %w", deviceKey, err)
	}
	if err := p.sendImageChunks(jpeg); err != nil {
		return fmt.Errorf("image data device key %d: %w", deviceKey, err)
	}
	return nil
}

// Refresh flushes pending image updates to the panel (CRT STP).
func (p *Protocol) Refresh() error {
	return p.sendCmd([]byte{0x53, 0x54, 0x50, 0x00, 0x00})
}

// KeepAlive sends CRT CONNECT so the device does not sleep mid-session.
func (p *Protocol) KeepAlive() error {
	return p.sendCmd([]byte{0x43, 0x4F, 0x4E, 0x4E, 0x45, 0x43, 0x54})
}

// Sleep puts the device to sleep (CRT HAN).
func (p *Protocol) Sleep() error {
	return p.sendCmd([]byte{0x48, 0x41, 0x4E})
}

// ReadEvent blocks until a key event is received (or transport errors).
// Ignores non-ACK noise packets (common on this firmware family).
func (p *Protocol) ReadEvent() (KeyEvent, error) {
	for {
		data, err := p.ReadReport()
		if err != nil {
			return KeyEvent{}, err
		}
		ev, ok := parseKeyEvent(data)
		if !ok {
			continue
		}
		return ev, nil
	}
}

// ReadReport blocks until a non-empty HID input report arrives.
// The returned slice is a copy of the report bytes (length may be ≤ InputSize).
func (p *Protocol) ReadReport() ([]byte, error) {
	buf := make([]byte, p.inputSize())
	for {
		n, err := p.t.Read(buf)
		if err != nil {
			return nil, err
		}
		if n == 0 {
			time.Sleep(5 * time.Millisecond)
			continue
		}
		out := make([]byte, n)
		copy(out, buf[:n])
		return out, nil
	}
}

// SendRaw writes a pre-built packet including report ID (for RE spikes / tests).
func (p *Protocol) SendRaw(data []byte) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.t.Write(data)
}

// BuildCmd builds a padded CRT command packet without the HID report ID.
// Exported for golden tests.
func BuildCmd(packetSize int, cmd []byte) []byte {
	if packetSize <= 0 {
		packetSize = device.DefaultOutputReportSize
	}
	out := make([]byte, packetSize)
	copy(out, crtPrefix)
	copy(out[len(crtPrefix):], cmd)
	return out
}

// BuildWriteReport prepends HID report ID 0x00 to a payload of packetSize.
func BuildWriteReport(payload []byte) []byte {
	out := make([]byte, 1+len(payload))
	out[0] = 0x00
	copy(out[1:], payload)
	return out
}

// BuildBATHeader builds the CRT BAT command body (after CRT prefix).
func BuildBATHeader(size int, deviceKeyID int) []byte {
	return []byte{
		0x42, 0x41, 0x54,
		0x00, 0x00,
		byte(size >> 8), byte(size),
		byte(deviceKeyID),
	}
}

func (p *Protocol) sendCmd(cmd []byte) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	payload := BuildCmd(p.packetSize(), cmd)
	return p.t.Write(BuildWriteReport(payload))
}

func (p *Protocol) sendImageChunks(jpeg []byte) error {
	p.mu.Lock()
	defer p.mu.Unlock()

	chunk := p.packetSize()
	for offset := 0; offset < len(jpeg); {
		end := offset + chunk
		if end > len(jpeg) {
			end = len(jpeg)
		}
		payload := make([]byte, chunk)
		copy(payload, jpeg[offset:end])
		if err := p.t.Write(BuildWriteReport(payload)); err != nil {
			return err
		}
		offset = end
	}
	return nil
}

func (p *Protocol) packetSize() int {
	if p.PacketSize <= 0 {
		return device.DefaultOutputReportSize
	}
	return p.PacketSize
}

func (p *Protocol) inputSize() int {
	if p.InputSize <= 0 {
		return device.DefaultInputReportSize
	}
	return p.InputSize
}

// ParseKeyEvent extracts a logical key event from an input report.
// Report layout (Mirabox family): "ACK" ... key@9 state@10
// Some stacks prepend a report ID byte of 0x00.
func ParseKeyEvent(data []byte) (KeyEvent, bool) {
	return parseKeyEvent(data)
}

// parseKeyEvent extracts a logical key event from an input report.
func parseKeyEvent(data []byte) (KeyEvent, bool) {
	if len(data) < 11 {
		return KeyEvent{}, false
	}
	off := 0
	if data[0] == 0x00 && len(data) >= 12 && data[1] == ackPrefix[0] {
		off = 1
	}
	if len(data) < off+11 {
		return KeyEvent{}, false
	}
	if data[off] != ackPrefix[0] || data[off+1] != ackPrefix[1] || data[off+2] != ackPrefix[2] {
		// Protocol v0 firmwares may omit ACK; still try offsets 9/10 if non-zero key.
		// Prefer strict ACK for v1+ which this S15 matches (unique serial).
		return KeyEvent{}, false
	}
	devKey := int(data[off+9])
	state := int(data[off+10])
	if devKey == 0 {
		return KeyEvent{}, false
	}
	phys, err := layout.DeviceToPhysical(devKey)
	if err != nil {
		// Unknown device key — surface raw id as best effort.
		phys = devKey
	}
	return KeyEvent{
		KeyID:     phys,
		DeviceKey: devKey,
		State:     state,
		Down:      state != 0,
	}, true
}
