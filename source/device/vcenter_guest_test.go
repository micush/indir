package device

import (
	"context"
	"strings"
	"testing"
)

// A vCenter with option vm is one virtual machine; without it the vCenter lists its hosts and machines.
func TestVCenterGuestDevice(t *testing.T) {
	st := &vcState{}
	d := vcStub(t, st)
	ctx := context.Background()
	drv, err := Open(d, vcCred)
	if err != nil {
		t.Fatal(err)
	}
	inv, err := drv.(Inventorier).Inventory(ctx)
	if err != nil || len(inv) != 6 || inv[0].Class != "Host" || inv[1].Status != "disconnected" {
		t.Fatalf("inventory %+v %v", inv, err)
	}
	var web Component
	for _, c := range inv {
		if c.Name == "web01" {
			web = c
		}
	}
	if web.Index != "vm/vm-10" || web.Class != "VM" || web.Status != "running" || web.CPUs != 2 || web.Mem != 4096<<20 {
		t.Errorf("web01 %+v", web)
	}
	if _, err := drv.(Resourcer).Resources(ctx); err != ErrUnsupported {
		t.Errorf("vCenter resources: %v", err)
	}
	d.Options = map[string]string{"vm": "vm-10"}
	g, err := Open(d, vcCred)
	if err != nil {
		t.Fatal(err)
	}
	f, err := g.Facts(ctx)
	if err != nil || f.Hostname != "web01.example.com" || f.Serial != "vm-10" || f.OSVersion != "Ubuntu Linux (64-bit)" || f.Model != "VM, 2 CPU, 4.0 GB" {
		t.Fatalf("facts %+v %v", f, err)
	}
	if a, err := g.(AlertReporter).ActiveAlerts(ctx); err != nil || len(a) != 0 {
		t.Errorf("alerts %v %v", a, err)
	}
	r, err := g.(Resourcer).Resources(ctx)
	if err != nil || len(r.Sensors) != 1 || r.Sensors[0].State != "ok" {
		t.Errorf("resources %+v %v", r, err)
	}
	ifs, err := g.Interfaces(ctx)
	if err != nil || len(ifs) != 1 || ifs[0].Name != "Network adapter 1" || ifs[0].MAC != "00:50:56:aa:bb:cc" || ifs[0].Description != "VM Network vmxnet3" ||
		len(ifs[0].Addresses) != 1 || ifs[0].Addresses[0] != "10.1.1.10/24" || !*ifs[0].OperUp {
		t.Errorf("interfaces %+v %v", ifs, err)
	}
	if _, e := g.(Inventorier).Inventory(ctx); e != ErrUnsupported {
		t.Errorf("a machine has no list: %v", e)
	}
	d.Options = map[string]string{"vm": "vm-11"}
	g, _ = Open(d, vcCred)
	if a, _ := g.(AlertReporter).ActiveAlerts(ctx); len(a) != 1 || !strings.Contains(a[0], "stopped") {
		t.Errorf("stopped alerts %v", a)
	}
	if r, _ := g.(Resourcer).Resources(ctx); len(r.Sensors) != 1 || r.Sensors[0].State != "bad" {
		t.Errorf("stopped resources %+v", r)
	}
	d.Options = map[string]string{"vm": "../x"}
	if _, err := Open(d, vcCred); err == nil {
		t.Errorf("a bad vm was taken")
	}
}
