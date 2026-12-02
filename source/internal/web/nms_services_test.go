package web

import (
	"encoding/json"
	"testing"

	"indir/device"
	"indir/internal/core"
)

// watched services are added to and removed from what the device has: a caller that read an empty or old list cannot wipe the rest
func TestInvChangeServicesMerge(t *testing.T) {
	dc := &core.DaemonConfig{}
	dc.Settings.Devices = []device.Device{{Name: "pve11", Platform: "linux", Address: "pve11", Options: map[string]string{"services": "ssh,cron,sshd"}}}
	do := func(set string) string {
		t.Helper()
		if _, _, err := ApplyInvChange(dc, InvChange{Op: "change", Name: "pve11", Set: json.RawMessage(set)}); err != nil {
			t.Fatal(err)
		}
		return dc.Settings.Devices[0].Options["services"]
	}
	if got := do(`{"add_services":["chrony"],"remove_services":[]}`); got != "ssh,cron,sshd,chrony" {
		t.Errorf("add: %q", got)
	}
	if got := do(`{"add_services":["chrony","ssh"],"remove_services":["cron"]}`); got != "ssh,sshd,chrony" {
		t.Errorf("add and remove: %q", got)
	}
	do(`{"remove_services":["ssh","sshd"]}`)
	if got := do(`{"remove_services":["chrony"]}`); got != "" || dc.Settings.Devices[0].Options != nil {
		t.Errorf("last one removed: %q %v", got, dc.Settings.Devices[0].Options)
	}
}
