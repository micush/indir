package web

import (
	"testing"

	"indir/device"
	"indir/internal/core"
)

func TestApplyImport(t *testing.T) {
	dc := core.NewDaemonConfig()
	dc.Groups = []core.GroupConfig{{GroupID: 1, Name: "phx"}, {GroupID: 2, Name: "ptx"}}
	dc.Settings.DeviceCredentials = []device.Credential{{Name: "snmp", Token: "x"}}
	dc.Settings.Devices = []device.Device{{Name: "have", Platform: "ping", Address: "10.0.0.1"}}
	found := []device.Device{{Name: "sw", Platform: "ios", Address: "10.0.0.2", Disabled: true, Tags: []string{"source=observium", "os=ios"}}, {Name: "web", Platform: "linux", Address: "10.0.0.3", Disabled: true}, {Name: "have", Platform: "ios", Address: "10.0.0.4", Disabled: true}}
	added, err := applyImport(dc, invImport{Login: "snmp", Gateways: []any{"ptx"}}, found)
	if err != nil || len(added) != 2 {
		t.Fatalf("%v %+v", err, added)
	}
	if added[0].Disabled || added[0].Credential != "snmp" || !added[1].Disabled || added[1].Credential != "" {
		t.Errorf("%+v", added)
	}
	if len(added[0].Tags) != 0 || len(dc.Settings.Devices[1].Tags) != 0 {
		t.Errorf("an import was tagged: %+v", dc.Settings.Devices[1])
	}
	if len(dc.Groups[0].Devices) != 0 || len(dc.Groups[1].Devices) != 2 {
		t.Errorf("%+v", dc.Groups)
	}
	if err := device.Validate(dc.Settings.Devices, dc.Settings.DeviceCredentials); err != nil {
		t.Error(err)
	}
	// only the named ones; an empty list is none
	more := []device.Device{{Name: "a", Platform: "ios", Address: "10.0.1.1", Disabled: true}, {Name: "b", Platform: "ios", Address: "10.0.1.2", Disabled: true}}
	if added, err = applyImport(dc, invImport{Only: []string{}}, more); err != nil || len(added) != 0 {
		t.Errorf("%v %+v", err, added)
	}
	if added, err = applyImport(dc, invImport{Only: []string{"b"}}, more); err != nil || len(added) != 1 || added[0].Name != "b" {
		t.Errorf("%v %+v", err, added)
	}
	if _, err := applyImport(dc, invImport{Login: "nope"}, found); err == nil {
		t.Error("an unknown login was taken")
	}
}
