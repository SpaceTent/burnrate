package layout

// S15 is a 5×3 LCD key grid (15 keys) plus a right-side mini display.
//
// On HSV-293S / Stream Dock family hardware (STREONOR S15 included), the side
// panel is three stacked LCD zones — not pressable keys — addressed with the
// same BAT image upload as keys, using device report ids 16–18.
const (
	Columns  = 5
	Rows     = 3
	KeyCount = Columns * Rows // 15

	// Strip zones on the right mini display (top → bottom).
	StripCount     = 3
	StripDeviceMin = 16 // 0x10
	StripDeviceMax = 18 // 0x12
)

// PhysicalID returns 1-based id for row/col (0-based), left-to-right, top-to-bottom.
func PhysicalID(row, col int) (int, error) {
	if row < 0 || row >= Rows || col < 0 || col >= Columns {
		return 0, errRange(row, col)
	}
	return row*Columns + col + 1, nil
}

// RowCol returns 0-based row/col for physical id 1–15.
func RowCol(id int) (row, col int, err error) {
	if id < 1 || id > KeyCount {
		return 0, 0, errID(id)
	}
	i := id - 1
	return i / Columns, i % Columns, nil
}

// deviceKeyMap maps physical id (1–15) → firmware key byte used in HID reports.
// The connected S15 reports image slots column-by-column, starting at the
// rightmost column and moving left; each column runs top-to-bottom. This map
// was calibrated against the numbered tile positions shown on the user's S15.
//
// Physical grid (id)          Device report key
//
//	1  2  3  4  5               13 10  7  4  1
//	6  7  8  9 10               14 11  8  5  2
//
// 11 12 13 14 15               15 12  9  6  3
var deviceKeyMap = [KeyCount + 1]int{
	0, // unused
	13, 10, 7, 4, 1,
	14, 11, 8, 5, 2,
	15, 12, 9, 6, 3,
}

// PhysicalToDevice converts logical/physical key id (1–15) to device report key id.
func PhysicalToDevice(physicalID int) (int, error) {
	if physicalID < 1 || physicalID > KeyCount {
		return 0, errID(physicalID)
	}
	return deviceKeyMap[physicalID], nil
}

// DeviceToPhysical converts a firmware key id back to physical id (1–15).
// Linear scan is fine for 15 keys.
func DeviceToPhysical(deviceID int) (int, error) {
	for phys := 1; phys <= KeyCount; phys++ {
		if deviceKeyMap[phys] == deviceID {
			return phys, nil
		}
	}
	return 0, errDeviceID(deviceID)
}

// SetDeviceKeyMap replaces the physical→device map (from RE).
// m[0] is ignored; m[1]..m[15] must be set.
func SetDeviceKeyMap(m [KeyCount + 1]int) {
	deviceKeyMap = m
}

// DeviceKeyMap returns a copy of the current physical→device map.
func DeviceKeyMap() [KeyCount + 1]int {
	return deviceKeyMap
}

// stripDeviceMap maps strip zone id (1–3, top→bottom) → firmware BAT key.
// Companion HSV-293S: strip LCDs at 0x10, 0x11, 0x12.
var stripDeviceMap = [StripCount + 1]int{
	0, // unused
	16, 17, 18,
}

// StripToDevice converts strip zone id (1–3, top→bottom) to device BAT key.
func StripToDevice(zone int) (int, error) {
	if zone < 1 || zone > StripCount {
		return 0, errStripZone(zone)
	}
	return stripDeviceMap[zone], nil
}

// DeviceToStrip converts a firmware key id to strip zone (1–3), or 0 if not a strip.
func DeviceToStrip(deviceID int) (int, bool) {
	for z := 1; z <= StripCount; z++ {
		if stripDeviceMap[z] == deviceID {
			return z, true
		}
	}
	return 0, false
}

// IsStripDevice reports whether deviceID is a side-panel strip zone.
func IsStripDevice(deviceID int) bool {
	return deviceID >= StripDeviceMin && deviceID <= StripDeviceMax
}

// SetStripDeviceMap replaces the strip zone→device map (from RE).
// m[0] is ignored; m[1]..m[3] must be set.
func SetStripDeviceMap(m [StripCount + 1]int) {
	stripDeviceMap = m
}
