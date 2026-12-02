package core

import "testing"

func TestParseUptime(t *testing.T) {
	for in, want := range map[string]int64{"350735.47 234388.90\n": 350735, "12.9 3": 12, "": 0, "x y": 0, "-5 1": 0} {
		if got := ParseUptime(in); got != want {
			t.Errorf("ParseUptime(%q) = %d, want %d", in, got, want)
		}
	}
}
