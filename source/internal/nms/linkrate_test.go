package nms

import (
	"testing"

	"indir/device"
)

func TestIfSeriesRatesUsesProviderRate(t *testing.T) {
	// 1 Gb/s port; in 44.89 Mb/s, out 62.07 Mb/s over 10 s
	mk := func(t int64, in, out int64) Sample {
		return Sample{T: t, If: map[string][10]int64{"wan1": {in, out, 0, 0, 0, 0, 0, 0, 1, 1000}}}
	}
	smp := []Sample{mk(100, 0, 0), mk(110, int64(44.89e6/8*10), int64(62.07e6/8*10))}
	pct := func(lr device.LinkRate) (float64, float64) {
		s := IfSeriesRates(smp, "wan1", 0, lr)
		return *s.Values["in_util"][0], *s.Values["out_util"][0]
	}
	i, o := pct(device.LinkRate{})
	if i < 4.4 || i > 4.6 || o < 6.1 || o > 6.3 {
		t.Fatalf("port speed: %.2f %.2f", i, o)
	}
	i, o = pct(device.LinkRate{InMbps: 300, OutMbps: 100})
	if i < 14.8 || i > 15.1 || o < 61.9 || o > 62.2 {
		t.Fatalf("provider rate: %.2f %.2f", i, o)
	}
	i, o = pct(device.LinkRate{OutMbps: 100})
	if i < 4.4 || i > 4.6 || o < 61.9 || o > 62.2 {
		t.Fatalf("up only: %.2f %.2f", i, o)
	}
}
