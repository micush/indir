package nms

import (
	"context"
	"strings"
	"testing"

	"indir/device"
	"indir/internal/core"
)

type writeDrv struct {
	device.Driver
	ifs   []device.Interface
	chg   []device.Change
	raws  []device.Raw
	fails error
}

func (w *writeDrv) Interfaces(context.Context) ([]device.Interface, error) { return w.ifs, nil }
func (w *writeDrv) Close(context.Context)                                  {}
func (w *writeDrv) Change(_ context.Context, c device.Change, dry bool) (device.ChangeResult, error) {
	w.chg = append(w.chg, c)
	var pcs []device.PortChange
	for _, p := range c.Ports {
		pcs = append(pcs, device.PortChange{Port: p, Field: "admin", Before: "up", After: "down"})
	}
	return device.ChangeResult{Applied: true, Changes: pcs}, w.fails
}
func (w *writeDrv) RawChange(_ context.Context, r device.Raw, dry bool) (device.RawResult, error) {
	w.raws = append(w.raws, r)
	return device.RawResult{Applied: true, Note: "restarting"}, nil
}

func writeSvc(t *testing.T, platform string, drv *writeDrv) *Service {
	t.Helper()
	s, err := NewService(nil, nil, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	devs := []device.Device{{Name: "sw1", Platform: platform, Address: "10.0.0.1", Credential: "c"}}
	s.invFn = func() ([]device.Device, map[string]device.Credential, []core.GroupConfig) {
		return devs, map[string]device.Credential{"c": {Name: "c", Token: "t"}}, nil
	}
	s.open = func(device.Device, device.Credential) (device.Driver, error) { return drv, nil }
	return s
}

func TestChangePortsShutsDownAndKeepsAnEvent(t *testing.T) {
	d := &writeDrv{}
	s := writeSvc(t, "aoscx", d)
	rep, err := s.changePorts("sw1", device.ActShutdown, []string{"1/1/3"}, "", "alice")
	if err != nil || !rep.Applied || len(rep.Changes) != 1 {
		t.Fatalf("%+v %v", rep, err)
	}
	if len(d.chg) != 1 || d.chg[0].Action != device.ActShutdown || d.chg[0].Ports[0] != "1/1/3" {
		t.Fatalf("change: %+v", d.chg)
	}
	evs := s.Store.Events("sw1", 0, 1<<40, 10)
	if len(evs) != 1 || !strings.Contains(evs[0].Text, "port 1/1/3 shut down by alice") {
		t.Fatalf("events: %+v", evs)
	}
	if _, err := s.changePorts("sw1", device.ActNoShutdown, []string{"1/1/3"}, "", "alice"); err != nil {
		t.Fatal(err)
	}
}

func TestChangePortsRefusesWhatItCannotDo(t *testing.T) {
	d := &writeDrv{}
	s := writeSvc(t, "panos", d)
	if _, err := s.changePorts("sw1", device.ActShutdown, []string{"e1"}, "", ""); err == nil || len(d.chg) != 0 {
		t.Fatalf("panos: %v", err)
	}
	s = writeSvc(t, "aoscx", d)
	for _, a := range []string{"clear_counters", "reboot", ""} {
		if _, err := s.changePorts("sw1", a, []string{"e1"}, "", ""); err == nil {
			t.Errorf("action %q went through", a)
		}
	}
	if _, err := s.changePorts("nope", device.ActShutdown, []string{"e1"}, "", ""); err == nil {
		t.Error("an unknown device")
	}
	if len(d.chg) != 0 {
		t.Fatalf("changes sent: %+v", d.chg)
	}
}

func TestRebootSendsTheRestartAndKeepsAnEvent(t *testing.T) {
	d := &writeDrv{}
	s := writeSvc(t, "fortios", d)
	rep, err := s.rebootDevice("sw1", "bob")
	if err != nil || !rep.Applied {
		t.Fatalf("%+v %v", rep, err)
	}
	if len(d.raws) != 1 || d.raws[0].Path != "/api/v2/monitor/system/os/reboot" || d.raws[0].Save {
		t.Fatalf("raws: %+v", d.raws)
	}
	evs := s.Store.Events("sw1", 0, 1<<40, 10)
	if len(evs) != 1 || !strings.Contains(evs[0].Text, "restart asked by bob") {
		t.Fatalf("events: %+v", evs)
	}
	s = writeSvc(t, "junos", d)
	if _, err := s.rebootDevice("sw1", "bob"); err == nil || len(d.raws) != 1 {
		t.Fatalf("junos: %v", err)
	}
}

func TestChangePortsDescription(t *testing.T) {
	d := &writeDrv{}
	s := writeSvc(t, "eos", d)
	if _, err := s.changePorts("sw1", device.ActDescription, []string{"Ethernet1"}, "uplink to core", "alice"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.changePorts("sw1", device.ActClearDescription, []string{"Ethernet1"}, "", "alice"); err != nil {
		t.Fatal(err)
	}
	if len(d.chg) != 2 || d.chg[0].Value != "uplink to core" || d.chg[1].Action != device.ActClearDescription {
		t.Fatalf("%+v", d.chg)
	}
	evs := s.Store.Events("sw1", 0, 1<<40, 10)
	if len(evs) != 2 || !strings.Contains(evs[0].Text+evs[1].Text, "described by alice") {
		t.Fatalf("%+v", evs)
	}
	// an empty description is not one to set (Validate), and Windows and PAN-OS have none to set
	if _, err := s.changePorts("sw1", device.ActDescription, []string{"Ethernet1"}, "  ", "alice"); err == nil {
		t.Error("an empty description went through")
	}
	for _, p := range []string{"windows", "panos"} {
		if _, err := writeSvc(t, p, d).changePorts("sw1", device.ActDescription, []string{"e1"}, "x", ""); err == nil {
			t.Errorf("%s", p)
		}
	}
}

// The port that holds the address the daemon reaches the device on is never shut down; bringing it up is fine.
func TestChangePortsRefusesTheManagementPort(t *testing.T) {
	d := &writeDrv{ifs: []device.Interface{{Name: "1/1/3"}, {Name: "vlan1", Addresses: []string{"10.0.0.1/24"}}}}
	s := writeSvc(t, "aoscx", d)
	_, err := s.changePorts("sw1", device.ActShutdown, []string{"1/1/3", "VLAN1"}, "", "alice")
	if err == nil || !strings.Contains(err.Error(), "vlan1") || len(d.chg) != 0 {
		t.Fatalf("%v %+v", err, d.chg)
	}
	if _, err := s.changePorts("sw1", device.ActNoShutdown, []string{"vlan1"}, "", "alice"); err != nil {
		t.Fatalf("no shutdown: %v", err)
	}
	if _, err := s.changePorts("sw1", device.ActDescription, []string{"vlan1"}, "mgmt", "alice"); err != nil {
		t.Fatalf("description: %v", err)
	}
}

func TestCarriesAddress(t *testing.T) {
	ifs := []device.Interface{{Name: "Eth1", Addresses: []string{"10.0.0.1/24", "fe80::1/64"}}, {Name: "Eth2", Addresses: []string{"10.0.1.1"}}}
	if got := carriesAddress(ifs, []string{"eth1"}, []string{"10.0.0.1"}); got != "Eth1" {
		t.Errorf("%q", got)
	}
	if got := carriesAddress(ifs, []string{"Eth2"}, []string{"10.0.0.1"}); got != "" {
		t.Errorf("%q", got)
	}
	if got := carriesAddress(ifs, []string{"Eth2"}, []string{"10.0.1.1"}); got != "Eth2" {
		t.Errorf("%q", got)
	}
	if got := carriesAddress(ifs, []string{"Eth1"}, nil); got != "" {
		t.Errorf("%q", got)
	}
}
