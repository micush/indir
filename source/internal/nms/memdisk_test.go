package nms

import (
	"testing"

	"indir/device"
)

// Each memory's and each file system's use is kept with every poll, and charted from there.
func TestMemoryAndStorageAreKeptOverTime(t *testing.T) {
	at := int64(1000)
	sn := &Snapshot{At: at, ResAt: at, Resources: &device.Resources{
		Memory:  []device.Memory{{Name: "System memory", Total: 8 << 30, UsedPercent: 48}, {Name: "lsmpi_io", Total: 6 << 20, UsedPercent: 100, Pool: true}},
		Storage: []device.Storage{{Name: "flash:", Size: 11 << 30, UsedPercent: 23.5}, {Name: "", UsedPercent: 0}},
	}}
	smp := SampleOf(sn)
	if smp.MemP["System memory"] != 48 || smp.MemP["lsmpi_io"] != 100 {
		t.Fatalf("memory: %v", smp.MemP)
	}
	if len(smp.Disk) != 1 || smp.Disk["flash:"] != 23.5 {
		t.Fatalf("storage (a nameless one with no size is not kept): %v", smp.Disk)
	}
	sn2 := *sn
	sn2.At, sn2.ResAt = at+60, at+60
	sn2.Resources = &device.Resources{Memory: []device.Memory{{Name: "System memory", Total: 8 << 30, UsedPercent: 50}}}
	ser := GaugeSeries([]Sample{smp, SampleOf(&sn2)}, MemoryPick, 180)
	if v := ser.Values["System memory"]; len(v) != 2 || *v[0] != 48 || *v[1] != 50 {
		t.Fatalf("series: %+v", ser.Values)
	}
	if v := ser.Values["lsmpi_io"]; v[1] != nil {
		t.Fatal("a memory missing from a poll is a gap, not a value")
	}
}
