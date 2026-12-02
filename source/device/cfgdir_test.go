package device

import (
	"context"
	"strings"
	"testing"
)

func cfgdirTools() map[string]any {
	return map[string]any{
		"list_nodes":      []any{J{"addr": "cfg1:11112", "name": "cfg1", "reachable": true, "primary": true, "this_node": true, "version": "1"}},
		"backup_devices":  J{"devices": []any{J{"name": "sw1", "address": "10.0.0.1"}}},
		"backup_versions": J{"device": "sw1", "versions": []any{J{"id": "1700000000-aaaaaaaaaaaa", "at": 1700000000}}},
		"backup_get":      J{"device": "sw1", "text": "interface Gi1/0/1\n ip address 203.0.113.9 255.255.255.0\nsnmp-server community <hidden>\n", "more": false},
		"backup_diff":     J{"diff": J{"added": 1, "removed": 0}},
	}
}

func TestCfgdirDriver(t *testing.T) {
	d, st := dirStub(t, cfgdirTools())
	d.Platform = "cfgdir"
	ctx := context.Background()
	if _, err := Open(d, Credential{}); err == nil {
		t.Error("opened without a key")
	}
	drv := open(t, d, Credential{Token: "ROKEY"})
	f, err := drv.Facts(ctx)
	if err != nil || f.Vendor != "ConfigDirector" || f.Hostname != "cfg1" {
		t.Fatalf("facts: %v %+v", err, f)
	}
	rd, ok := drv.(CollectorReader)
	if !ok || rd.Kind() != "cfg" {
		t.Fatal("not a collector reader of kind cfg")
	}
	// a configuration comes back as it was sent: its own addresses are not rewritten here
	v, err := rd.Read(ctx, "backup_get", map[string]any{"device": "sw1"})
	if err != nil || !strings.Contains(toText(v), "203.0.113.9") {
		t.Fatalf("read: %v %v", err, v)
	}
	if _, err := rd.Read(ctx, "files_write", map[string]any{}); err == nil {
		t.Error("a tool that is not a read of this product was run")
	}
	if _, err := rd.Read(ctx, "backup_run", map[string]any{}); err == nil {
		t.Error("backup_run is a change and must not be reachable")
	}
	out, err := drv.Show(ctx, "show diff device=sw1 from=previous to=latest context=5 hide_noise=true")
	if err != nil || !strings.Contains(out, "added") {
		t.Fatalf("show diff: %v %s", err, out)
	}
	last := st.calls[len(st.calls)-1]
	for _, want := range []string{`"device":"sw1"`, `"from":"previous"`, `"context":5`} {
		if !strings.Contains(last, want) {
			t.Errorf("%s lacks %s", last, want)
		}
	}
	for _, bad := range []string{"show versions", "show diff", "show get device=sw1 offset=-1", "show diff device=sw1 context=0", "show run"} {
		if _, err := drv.Show(ctx, bad); err == nil {
			t.Errorf("%q was accepted", bad)
		}
	}
}

func toText(v any) string {
	m, _ := v.(map[string]any)
	s, _ := m["text"].(string)
	return s
}
