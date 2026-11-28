package layout

import "testing"

func TestPhysicalIDRoundTrip(t *testing.T) {
	for id := 1; id <= KeyCount; id++ {
		row, col, err := RowCol(id)
		if err != nil {
			t.Fatal(err)
		}
		got, err := PhysicalID(row, col)
		if err != nil {
			t.Fatal(err)
		}
		if got != id {
			t.Fatalf("id %d -> (%d,%d) -> %d", id, row, col, got)
		}
	}
}

func TestDeviceMapRoundTrip(t *testing.T) {
	for id := 1; id <= KeyCount; id++ {
		dev, err := PhysicalToDevice(id)
		if err != nil {
			t.Fatal(err)
		}
		back, err := DeviceToPhysical(dev)
		if err != nil {
			t.Fatal(err)
		}
		if back != id {
			t.Fatalf("physical %d -> device %d -> physical %d", id, dev, back)
		}
	}
}

func TestDeviceMapS15ColumnMajor(t *testing.T) {
	// Calibration on the connected S15 showed a right-to-left, top-to-bottom
	// device sequence, mapped here back to normal row-major physical positions.
	cases := map[int]int{
		1:  13,
		2:  10,
		5:  1,
		6:  14,
		10: 2,
		11: 15,
		15: 3,
	}
	for phys, wantDev := range cases {
		got, err := PhysicalToDevice(phys)
		if err != nil {
			t.Fatal(err)
		}
		if got != wantDev {
			t.Fatalf("physical %d: device=%d want %d", phys, got, wantDev)
		}
	}
}

func TestStripToDevice(t *testing.T) {
	cases := map[int]int{1: 16, 2: 17, 3: 18}
	for zone, want := range cases {
		got, err := StripToDevice(zone)
		if err != nil {
			t.Fatal(err)
		}
		if got != want {
			t.Fatalf("zone %d: device=%d want %d", zone, got, want)
		}
		back, ok := DeviceToStrip(want)
		if !ok || back != zone {
			t.Fatalf("device %d: zone=%d ok=%v want %d", want, back, ok, zone)
		}
	}
	if _, err := StripToDevice(0); err == nil {
		t.Fatal("expected error for zone 0")
	}
	if _, err := StripToDevice(4); err == nil {
		t.Fatal("expected error for zone 4")
	}
	if IsStripDevice(15) || !IsStripDevice(16) {
		t.Fatal("IsStripDevice mismatch")
	}
}
