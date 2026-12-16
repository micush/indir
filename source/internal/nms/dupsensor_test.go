package nms

import (
	"testing"

	"indir/device"
)

// Two sensors of one name, one bad and one fine, said "critical → ok" at every poll: the new ones were all compared with the
// last old one of that name.
func TestSensorsOfOneNameMakeNoEventWhileNothingChanges(t *testing.T) {
	snap := func(at int64, states ...string) *Snapshot {
		r := &device.Resources{}
		for _, s := range states {
			r.Sensors = append(r.Sensors, device.Sensor{Name: "subslot 0/0 Tx power", Kind: "optic", State: s})
		}
		return &Snapshot{Device: "r1", Status: "ok", At: at, ResAt: at, Resources: r}
	}
	for _, c := range [][2][]string{
		{{"ok", "critical"}, {"ok", "critical"}},
		{{"critical", "ok"}, {"critical", "ok"}},
		{{"ok", "critical"}, {"critical", "ok"}},
	} {
		if evs := Changes(snap(1, c[0]...), snap(2, c[1]...)); len(evs) != 0 {
			t.Errorf("%v: %+v", c, evs)
		}
	}
	for _, c := range []struct {
		was, now []string
		sev      string
	}{
		{[]string{"ok", "ok"}, []string{"ok", "critical"}, "bad"},
		{[]string{"warning", "ok"}, []string{"ok", "ok"}, "ok"},
		{[]string{"warning", "ok"}, []string{"warning", "critical"}, "bad"},
	} {
		if evs := Changes(snap(1, c.was...), snap(2, c.now...)); len(evs) != 1 || evs[0].Severity != c.sev {
			t.Errorf("%v → %v: %+v", c.was, c.now, evs)
		}
	}
}
