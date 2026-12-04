package web

import (
	"encoding/json"
	"strings"
	"testing"

	"indir/device"
	"indir/internal/core"
)

// A device added or changed from the monitor's pages can bring a new login: made with it, and named by the device.
func TestInvChangeNewLogin(t *testing.T) {
	dc := core.NewDaemonConfig()
	dc.Groups = []core.GroupConfig{{GroupID: 1}}
	d := &device.Device{Name: "sw1", Platform: "ios", Address: "10.0.0.2", Credential: "cx"}
	if _, _, err := ApplyInvChange(dc, InvChange{Op: "add", Device: d, Gateways: []any{float64(1)}, Login: &device.Credential{Name: "cx", Username: "u", Password: "p"}}); err != nil {
		t.Fatal(err)
	}
	if len(dc.Settings.DeviceCredentials) != 1 || dc.Settings.DeviceCredentials[0].Name != "cx" || dc.Settings.DeviceCredentials[0].Password != "p" {
		t.Fatalf("login not made: %+v", dc.Settings.DeviceCredentials)
	}
	// the same name again, no secret, a bad name: refused, and nothing is added
	for name, l := range map[string]device.Credential{"dup": {Name: "CX", Password: "p"}, "nosecret": {Name: "c2", Username: "u"}, "badname": {Name: "a b", Password: "p"}} {
		_, _, err := ApplyInvChange(dc, InvChange{Op: "change", Name: "sw1", Set: json.RawMessage(`{"credential":"c2"}`), Login: &l})
		if err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
	if _, msg, err := ApplyInvChange(dc, InvChange{Op: "change", Name: "sw1", Set: json.RawMessage(`{"credential":"c3"}`), Login: &device.Credential{Name: "c3", Token: "tok"}}); err != nil || !strings.Contains(msg, "c3") {
		t.Fatalf("change with a new login: %v %q", err, msg)
	}
	if dc.Settings.Devices[0].Credential != "c3" || len(dc.Settings.DeviceCredentials) != 2 {
		t.Errorf("device %q, logins %+v", dc.Settings.Devices[0].Credential, dc.Settings.DeviceCredentials)
	}
}
