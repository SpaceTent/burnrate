package layout

import "fmt"

func errRange(row, col int) error {
	return fmt.Errorf("row/col (%d,%d) out of range for %dx%d grid", row, col, Rows, Columns)
}

func errID(id int) error {
	return fmt.Errorf("physical key id %d out of range 1–%d", id, KeyCount)
}

func errDeviceID(id int) error {
	return fmt.Errorf("unknown device key id %d", id)
}

func errStripZone(zone int) error {
	return fmt.Errorf("strip zone %d out of range 1–%d", zone, StripCount)
}
