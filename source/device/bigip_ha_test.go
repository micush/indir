package device

import "testing"

// Only a failover state is one.  Any other "status" in the answer ("ok") was taken as the unit's HA state, and which of them
// came first was chance: the walk visits a map in no fixed order.
func TestF5HATakesOnlyFailoverStates(t *testing.T) {
	type J = map[string]any
	stats := func(status string) J {
		return J{"nestedStats": J{"entries": J{"status": J{"description": status}}}}
	}
	both := J{"entries": J{"https://localhost/a": stats("ok"), "https://localhost/b": stats("ACTIVE")}}
	for i := 0; i < 200; i++ {
		if got := f5HA(both); got != "active" {
			t.Fatalf("reading %d: %q, want active", i, got)
		}
	}
	for in, want := range map[string]string{"ok": "", "ACTIVE": "active", "STANDBY": "passive", "OFFLINE": "offline", "FORCED OFFLINE": "forced offline"} {
		if got := f5HA(J{"entries": J{"https://localhost/a": stats(in)}}); got != want {
			t.Errorf("%q: %q, want %q", in, got, want)
		}
	}
}
