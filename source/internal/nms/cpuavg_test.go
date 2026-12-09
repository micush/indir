package nms

import (
	"testing"

	"indir/device"
)

func TestSmoothCPU(t *testing.T) {
	c := &device.CPU{Now: 100}
	smoothCPU(c, 0, 0, 1000) // first reading
	if c.Avg != 100 {
		t.Fatalf("first %v", c.Avg)
	}
	avg, at := 15.0, int64(1000)
	for _, now := range []float64{100, 5, 8, 6, 100, 7} { // a minute apart: the spikes do not carry
		at += 60
		c = &device.CPU{Now: now}
		smoothCPU(c, avg, at-60, at)
		avg = c.Avg
		if c.Level() > 60 {
			t.Fatalf("level %v after a reading of %v", c.Level(), now)
		}
	}
	c = &device.CPU{Now: 90, OneMin: 20}
	smoothCPU(c, 5, 1, 61)
	if c.Avg != 0 || c.Level() != 20 {
		t.Fatalf("a device average is replaced: %+v", c)
	}
	c = &device.CPU{Now: 80}
	smoothCPU(c, 5, 1, 5000) // long gap: start again
	if c.Avg != 80 {
		t.Fatalf("gap %v", c.Avg)
	}
}
