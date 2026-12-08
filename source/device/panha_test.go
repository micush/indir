package device

import "testing"

func TestPanHA(t *testing.T) {
	pair := func(state string) any {
		return map[string]any{"enabled": "yes", "group": map[string]any{"mode": "Active-Passive", "local-info": map[string]any{"state": state}, "peer-info": map[string]any{"state": "active"}}}
	}
	for v, want := range map[string]string{"passive": "passive", "active": "active", "active-secondary": "active-secondary"} {
		if got := panHA(pair(v)); got != want {
			t.Errorf("%s: %q", v, got)
		}
	}
	if got := panHA(map[string]any{"enabled": "no"}); got != "" {
		t.Errorf("no pair: %q", got)
	}
	if got := panHA(nil); got != "" {
		t.Errorf("nothing: %q", got)
	}
}
