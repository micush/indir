package nms

import (
	"strings"
	"testing"

	"indir/device"
)

func wsnap(at int64, aps ...map[string]any) *Snapshot {
	l := make([]any, len(aps))
	for i, a := range aps {
		l[i] = a
	}
	return &Snapshot{Device: "fw1", At: at, WirelessAt: at, Wireless: &device.Wireless{Protocols: map[string]any{"aps": l}}}
}

func TestWirelessChanges(t *testing.T) {
	ap := func(state string, chn float64, reboot float64, fw string) map[string]any {
		return map[string]any{"vdom": "wifi", "wtp_id": "PU1", "name": "ap-kitchen", "connection_state": state, "os_version": fw, "last_reboot_time_raw": reboot,
			"radio": []any{map[string]any{"radio_id": float64(2), "oper_chan": chn}}}
	}
	old := wsnap(100, ap("Connected", 100, 50, "v1"))
	if ev := wirelessChanges(old, wsnap(200, ap("Connected", 100, 50, "v1"))); len(ev) != 0 {
		t.Fatalf("nothing changed: %+v", ev)
	}
	if ev := wirelessChanges(old, wsnap(200, ap("Connected", 100, 52, "v1"))); len(ev) != 0 { // the boot time wobbling by seconds is not a restart
		t.Fatalf("a boot time that moved by 2 s: %+v", ev)
	}
	ev := wirelessChanges(old, wsnap(200, ap("Disconnected", 116, 150, "v2")))
	var all []string
	for _, e := range ev {
		all = append(all, e.Severity+": "+e.Text)
	}
	got := strings.Join(all, "\n")
	for _, want := range []string{"bad: Access point ap-kitchen is disconnected (was connected)", "warn: Access point ap-kitchen restarted", "info: Access point ap-kitchen firmware v1 → v2",
		"info: Access point ap-kitchen radio 2 moved from channel 100 to 116"} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %q in:\n%s", want, got)
		}
	}
	back := wirelessChanges(wsnap(200, ap("Disconnected", 100, 50, "v1")), wsnap(300, ap("Connected", 100, 50, "v1")))
	if len(back) != 1 || back[0].Severity != "ok" || back[0].Kind != "wireless" {
		t.Errorf("coming back: %+v", back)
	}
	// Changes() calls it only when both polls read the controller
	if ev := Changes(&Snapshot{Device: "fw1", Status: "ok", At: 1}, wsnap(200, ap("Connected", 1, 1, "v"))); len(ev) != 0 {
		t.Errorf("no earlier reading: %+v", ev)
	}
}
