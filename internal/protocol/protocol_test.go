package protocol

import (
	"bytes"
	"testing"

	"github.com/ack3rs/burnrate/internal/layout"
)

func TestBuildCmdCRTPrefixAndPad(t *testing.T) {
	payload := BuildCmd(512, []byte{0x44, 0x49, 0x53, 0x00, 0x00}) // DIS
	if len(payload) != 512 {
		t.Fatalf("len=%d want 512", len(payload))
	}
	wantHead := []byte{0x43, 0x52, 0x54, 0x00, 0x00, 0x44, 0x49, 0x53, 0x00, 0x00}
	if !bytes.Equal(payload[:len(wantHead)], wantHead) {
		t.Fatalf("head=%x want %x", payload[:len(wantHead)], wantHead)
	}
	// remainder zero-padded
	for i := len(wantHead); i < len(payload); i++ {
		if payload[i] != 0 {
			t.Fatalf("non-zero pad at %d", i)
		}
	}
}

func TestBuildWriteReport(t *testing.T) {
	r := BuildWriteReport([]byte{1, 2, 3})
	if r[0] != 0x00 || !bytes.Equal(r[1:], []byte{1, 2, 3}) {
		t.Fatalf("report=%x", r)
	}
}

func TestBuildBATHeader(t *testing.T) {
	// Capture-style: BAT 00 00 08 7C 0D  → size 0x087C, key 13
	h := BuildBATHeader(0x087C, 0x0D)
	want := []byte{0x42, 0x41, 0x54, 0x00, 0x00, 0x08, 0x7C, 0x0D}
	if !bytes.Equal(h, want) {
		t.Fatalf("BAT=%x want %x", h, want)
	}
}

func TestBuildBrightnessLIG(t *testing.T) {
	payload := BuildCmd(1024, []byte{0x4C, 0x49, 0x47, 0x00, 0x00, 50})
	want := []byte{0x43, 0x52, 0x54, 0x00, 0x00, 0x4C, 0x49, 0x47, 0x00, 0x00, 50}
	if !bytes.Equal(payload[:len(want)], want) {
		t.Fatalf("LIG=%x want %x", payload[:len(want)], want)
	}
	if len(payload) != 1024 {
		t.Fatalf("len=%d", len(payload))
	}
}

func TestParseKeyEventACK(t *testing.T) {
	// Device key 13 → physical 1 with the calibrated S15 map (see layout).
	buf := make([]byte, 512)
	copy(buf, []byte{0x41, 0x43, 0x4B}) // ACK
	buf[9] = 13
	buf[10] = 1 // down

	ev, ok := parseKeyEvent(buf)
	if !ok {
		t.Fatal("expected event")
	}
	if ev.KeyID != 1 {
		t.Fatalf("KeyID=%d want 1 (device 13 → physical 1)", ev.KeyID)
	}
	if ev.DeviceKey != 13 {
		t.Fatalf("DeviceKey=%d want 13", ev.DeviceKey)
	}
	if !ev.Down {
		t.Fatal("expected Down")
	}
}

func TestParseKeyEventWithReportID(t *testing.T) {
	buf := make([]byte, 512)
	buf[0] = 0x00
	copy(buf[1:], []byte{0x41, 0x43, 0x4B})
	buf[1+9] = 3  // device 3 → physical 15
	buf[1+10] = 0 // up

	ev, ok := parseKeyEvent(buf)
	if !ok {
		t.Fatal("expected event")
	}
	if ev.KeyID != 15 {
		t.Fatalf("KeyID=%d want 15", ev.KeyID)
	}
	if ev.Down {
		t.Fatal("expected release")
	}
}

func TestParseKeyEventRejectsNoise(t *testing.T) {
	buf := make([]byte, 512)
	buf[9] = 5
	buf[10] = 1
	if _, ok := parseKeyEvent(buf); ok {
		t.Fatal("noise without ACK should be rejected")
	}
}

func TestSetKeyImageUsesLayoutRemap(t *testing.T) {
	// Physical key 1 (top-left) is device key 13 on the calibrated S15.
	dev, err := layout.PhysicalToDevice(1)
	if err != nil {
		t.Fatal(err)
	}
	if dev != 13 {
		t.Fatalf("PhysicalToDevice(1)=%d want 13", dev)
	}
	h := BuildBATHeader(100, dev)
	if h[7] != 13 {
		t.Fatalf("BAT key byte=%d", h[7])
	}
}

// mockTransport records writes for end-to-end protocol command checks.
type mockTransport struct {
	writes [][]byte
	reads  [][]byte
	ri     int
}

func (m *mockTransport) Write(data []byte) error {
	cp := make([]byte, len(data))
	copy(cp, data)
	m.writes = append(m.writes, cp)
	return nil
}

func (m *mockTransport) Read(buf []byte) (int, error) {
	if m.ri >= len(m.reads) {
		// Return a valid press on physical key 1 (device 11) then block forever would hang;
		// tests that need Read should pre-seed reads.
		return 0, nil
	}
	n := copy(buf, m.reads[m.ri])
	m.ri++
	return n, nil
}

func TestProtocolSetBrightnessWrite(t *testing.T) {
	m := &mockTransport{}
	p := New(m)
	p.PacketSize = 512
	if err := p.SetBrightness(80); err != nil {
		t.Fatal(err)
	}
	if len(m.writes) != 1 {
		t.Fatalf("writes=%d", len(m.writes))
	}
	w := m.writes[0]
	if w[0] != 0x00 {
		t.Fatalf("missing report id: %x", w[:8])
	}
	// CRT LIG 80
	want := []byte{0x00, 0x43, 0x52, 0x54, 0x00, 0x00, 0x4C, 0x49, 0x47, 0x00, 0x00, 80}
	if !bytes.Equal(w[:len(want)], want) {
		t.Fatalf("got %x want %x", w[:len(want)], want)
	}
	if len(w) != 1+512 {
		t.Fatalf("report len=%d want %d", len(w), 1+512)
	}
}

func TestProtocolClearAll(t *testing.T) {
	m := &mockTransport{}
	p := New(m)
	p.PacketSize = 512
	if err := p.ClearAll(); err != nil {
		t.Fatal(err)
	}
	w := m.writes[0]
	// CLE 0xFF
	want := []byte{0x00, 0x43, 0x52, 0x54, 0x00, 0x00, 0x43, 0x4C, 0x45, 0x00, 0x00, 0x00, 0xFF}
	if !bytes.Equal(w[:len(want)], want) {
		t.Fatalf("got %x want %x", w[:len(want)], want)
	}
}

func TestProtocolSetKeyImageChunks(t *testing.T) {
	m := &mockTransport{}
	p := New(m)
	p.PacketSize = 64 // small for test
	jpeg := bytes.Repeat([]byte{0xAB}, 100)
	if err := p.SetKeyImage(1, jpeg); err != nil {
		t.Fatal(err)
	}
	// 1 BAT header + ceil(100/64)=2 data chunks
	if len(m.writes) != 3 {
		t.Fatalf("writes=%d want 3", len(m.writes))
	}
	// Header BAT size 100, device key 13 (physical key 1)
	hdr := m.writes[0]
	wantHdr := []byte{0x00, 0x43, 0x52, 0x54, 0x00, 0x00, 0x42, 0x41, 0x54, 0x00, 0x00, 0x00, 100, 13}
	if !bytes.Equal(hdr[:len(wantHdr)], wantHdr) {
		t.Fatalf("hdr %x want %x", hdr[:len(wantHdr)], wantHdr)
	}
	// First data chunk starts with report id + 0xAB
	if m.writes[1][0] != 0x00 || m.writes[1][1] != 0xAB {
		t.Fatalf("chunk1 %x", m.writes[1][:4])
	}
}

func TestProtocolSetStripImageUsesDeviceKeys16to18(t *testing.T) {
	m := &mockTransport{}
	p := New(m)
	p.PacketSize = 64
	jpeg := bytes.Repeat([]byte{0xCD}, 10)
	if err := p.SetStripImage(1, jpeg); err != nil {
		t.Fatal(err)
	}
	// BAT size 10, device key 16
	hdr := m.writes[0]
	wantHdr := []byte{0x00, 0x43, 0x52, 0x54, 0x00, 0x00, 0x42, 0x41, 0x54, 0x00, 0x00, 0x00, 10, 16}
	if !bytes.Equal(hdr[:len(wantHdr)], wantHdr) {
		t.Fatalf("hdr %x want %x", hdr[:len(wantHdr)], wantHdr)
	}
	if err := p.SetStripImage(3, jpeg); err != nil {
		t.Fatal(err)
	}
	// second upload ends with device key 18
	hdr2 := m.writes[len(m.writes)-2] // BAT of second image (before data chunk)
	if hdr2[13] != 18 {
		// find last BAT write
		for i := len(m.writes) - 1; i >= 0; i-- {
			w := m.writes[i]
			if len(w) > 13 && w[6] == 0x42 && w[7] == 0x41 && w[8] == 0x54 {
				if w[13] != 18 {
					t.Fatalf("strip 3 device key=%d want 18", w[13])
				}
				return
			}
		}
		t.Fatal("BAT header for strip 3 not found")
	}
}
