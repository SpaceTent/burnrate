package actions

import "testing"

func TestParseRGBComma(t *testing.T) {
	cases := []struct {
		in      string
		r, g, b uint8
	}{
		{"255,0,0", 255, 0, 0},
		{"0, 200, 10", 0, 200, 10},
		{" 1,2,3 \n", 1, 2, 3},
		{"#00ff00", 0, 255, 0},
		{"#AABBCC\nextra", 0xaa, 0xbb, 0xcc},
	}
	for _, c := range cases {
		rgb, err := ParseRGB(c.in)
		if err != nil {
			t.Fatalf("%q: %v", c.in, err)
		}
		if rgb.R != c.r || rgb.G != c.g || rgb.B != c.b {
			t.Fatalf("%q → %+v want %d,%d,%d", c.in, rgb, c.r, c.g, c.b)
		}
	}
}

func TestParseRGBBad(t *testing.T) {
	for _, in := range []string{"", "red", "1,2", "256,0,0", "#gg0000", "#fff"} {
		if _, err := ParseRGB(in); err == nil {
			t.Fatalf("expected error for %q", in)
		}
	}
}
