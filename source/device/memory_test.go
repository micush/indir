package device

import (
	"context"
	"math"
	"testing"
)

// IOS-XE: the memory is the switch's own (what its web page and "show platform software status control-processor" show),
// not IOSd's heap pools, of which lsmpi_io is always nearly full.  The figures are those of a Catalyst's page: total
// 7933508 kB, used 3792864 kB, 48%.
func TestIOSXEMemoryIsTheSwitchs(t *testing.T) {
	d, _ := countingStub(t, "iosxe", map[string]any{
		"/restconf/data/Cisco-IOS-XE-platform-software-oper:cisco-platform-software/control-processes/control-process": map[string]any{
			"Cisco-IOS-XE-platform-software-oper:control-process": []any{map[string]any{"chassis": 1, "slot": "R0", "memory-stats": map[string]any{
				"memory-status": "Healthy", "total": "7933508", "used-number": "3792864", "used-percent": 48, "free-number": "4140644", "committed-number": "5138000"}}}},
		"/restconf/data/Cisco-IOS-XE-memory-oper:memory-statistics/memory-statistic": map[string]any{
			"Cisco-IOS-XE-memory-oper:memory-statistic": []any{
				map[string]any{"name": "Processor", "total-memory": "1073741824", "used-memory": "386547056", "free-memory": "687194768"},
				map[string]any{"name": "reserve Processor", "total-memory": "102404", "used-memory": "88", "free-memory": "102316"},
				map[string]any{"name": "lsmpi_io", "total-memory": "6295128", "used-memory": "6294304", "free-memory": "824"}}},
	})
	drv, err := Open(d, Credential{Username: "u", Password: "p"})
	if err != nil {
		t.Fatal(err)
	}
	r, _ := drv.(interface {
		Resources(context.Context) (Resources, error)
	}).Resources(context.Background())
	if len(r.Memory) != 4 || r.Memory[0].Name != "System memory" || r.Memory[0].Pool || r.Memory[0].Total != 7933508*1024 {
		t.Fatalf("memory %+v", r.Memory)
	}
	for _, m := range r.Memory[1:] {
		if !m.Pool {
			t.Errorf("%s is IOSd's pool, not marked so", m.Name)
		}
	}
	if v, ok := MemoryPercent(r.Memory); !ok || math.Round(v) != 48 {
		t.Errorf("device memory %.1f%%, want 48%% (the switch's), not lsmpi_io's 100%%", v)
	}
}

func TestMemoryPercent(t *testing.T) {
	pools := []Memory{{Name: "Processor", UsedPercent: 36, Pool: true}, {Name: "reserve Processor", UsedPercent: .1, Pool: true}, {Name: "lsmpi_io", UsedPercent: 100, Pool: true}}
	if v, _ := MemoryPercent(pools); v != 36 {
		t.Errorf("pools only: %v, want the Processor pool's 36", v)
	}
	if v, _ := MemoryPercent(append(pools, Memory{Name: "System memory", UsedPercent: 48})); v != 48 {
		t.Errorf("with system memory: %v, want 48", v)
	}
	if v, _ := MemoryPercent([]Memory{{Name: "I/O", UsedPercent: 70, Pool: true}, {Name: "lsmpi_io", UsedPercent: 99, Pool: true}}); v != 70 {
		t.Errorf("no Processor pool: %v, want 70", v)
	}
	if v, _ := MemoryPercent([]Memory{{Name: "RAM", UsedPercent: 20}, {Name: "swap", UsedPercent: 60}}); v != 60 {
		t.Errorf("hosts keep the fullest: %v", v)
	}
	if _, ok := MemoryPercent(nil); ok {
		t.Error("nothing gave a figure")
	}
}

// A device's own poll interval is 30 to 3600 seconds, or 0 for the cluster's.
func TestDevicePollSec(t *testing.T) {
	cr := []Credential{{Name: "c", Token: "t"}}
	for n, ok := range map[int]bool{0: true, 30: true, 300: true, 3600: true, 29: false, 3601: false, -5: false} {
		err := Validate([]Device{{Name: "sw", Platform: "ios", Address: "10.0.0.1", Credential: "c", PollSec: n}}, cr)
		if (err == nil) != ok {
			t.Errorf("poll_s %d: %v", n, err)
		}
	}
}
