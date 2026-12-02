package device

import "testing"

func TestCPUBusyPercent(t *testing.T) {
	// 1000 ticks later: 100 user and 100 system ticks busy, 100 of iowait counted as idle: 20% busy
	for _, c := range []struct {
		in   string
		want float64
		ok   bool
	}{
		{"cpu  100 0 100 700 100 0 0 0 0 0\ncpu  200 0 200 1400 200 0 0 0 0 0\n", 20, true},
		{"cpu  0 0 0 100 0 0 0 0\ncpu  0 0 0 200 0 0 0 0\n", 0, true},
		{"cpu  100 0 0 0 0 0 0 0\ncpu  200 0 0 0 0 0 0 0\n", 100, true},
		{"cpu  1 2 3 4 5\n", 0, false},
		{"", 0, false},
		{"cpu  1 1 1 1 1\ncpu  1 1 1 1 1\n", 0, false},
	} {
		got, ok := cpuBusyPercent(c.in)
		if ok != c.ok || (ok && (got < c.want-0.001 || got > c.want+0.001)) {
			t.Errorf("cpuBusyPercent(%q) = %v, %v; want %v, %v", c.in, got, ok, c.want, c.ok)
		}
	}
}
