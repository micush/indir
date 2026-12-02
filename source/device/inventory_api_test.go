package device

import (
	"context"
	"testing"
)

func findComp(cs []Component, class, serial string) *Component {
	for i := range cs {
		if cs[i].Class == class && cs[i].Serial == serial {
			return &cs[i]
		}
	}
	return nil
}

// The API drivers list the hardware too: NX-OS, EOS, Junos and AOS-CX.
func TestAPIInventory(t *testing.T) {
	ctx := context.Background()
	inv := func(t *testing.T, drv Driver) []Component {
		t.Helper()
		i, ok := drv.(Inventorier)
		if !ok {
			t.Fatal("the driver has no Inventory")
		}
		cs, err := i.Inventory(ctx)
		if err != nil {
			t.Fatal(err)
		}
		return cs
	}
	t.Run("nxos", func(t *testing.T) {
		d, _ := nxStub(t, nxCLI(), nil)
		cs := inv(t, open(t, d, nxCred))
		if c := findComp(cs, "chassis", "FDO21470ABC"); c == nil || c.Model != "N9K-C93180YC-EX" || c.Name != "Chassis" || c.Vendor != "Cisco" {
			t.Errorf("chassis: %+v", cs)
		}
		if findComp(cs, "module", "FDO2147XYZ") == nil {
			t.Errorf("slot: %+v", cs)
		}
	})
	t.Run("eos", func(t *testing.T) {
		js, text := eosAnswers()
		d, _ := eosStub(t, js, text)
		cs := inv(t, open(t, d, eosCred))
		if c := findComp(cs, "chassis", "JPE12345678"); c == nil || c.Hardware != "01.00" || c.Vendor != "Arista" {
			t.Errorf("chassis: %+v", cs)
		}
		if findComp(cs, "psu", "PS1") == nil || findComp(cs, "psu", "PS10") == nil || findComp(cs, "port", "XC1") == nil {
			t.Errorf("slots: %+v", cs)
		}
		n := 0
		for _, c := range cs {
			if c.Class == "psu" {
				n++
			}
		}
		if n != 2 { // the empty slot is left out
			t.Errorf("%d power supplies: %+v", n, cs)
		}
	})
	t.Run("junos", func(t *testing.T) {
		cs := inv(t, junOpen(t, &junState{}))
		re := findComp(cs, "module", "RE123")
		if re == nil || re.Model != "740-000" || re.Hardware != "REV 01" || re.Parent == "" {
			t.Fatalf("routing engine: %+v", cs)
		}
		if x := findComp(cs, "module", "X9"); x == nil && findComp(cs, "port", "X9") == nil {
			t.Errorf("transceiver: %+v", cs)
		}
		if findComp(cs, "psu", "PS1") == nil {
			t.Errorf("power supply: %+v", cs)
		}
	})
	t.Run("aoscx", func(t *testing.T) {
		d, _ := cxStub(t, cxAnswers())
		drv, err := Open(d, cxCred)
		if err != nil {
			t.Fatal(err)
		}
		cs := inv(t, drv)
		if c := findComp(cs, "chassis", "SG12345678"); c == nil || c.Descr != "Aruba 8325-48Y8C" {
			t.Errorf("chassis: %+v", cs)
		}
		n := map[string]int{}
		for _, c := range cs {
			n[c.Class]++
		}
		if n["fan"] != 1 || n["psu"] != 1 {
			t.Errorf("children: %+v", cs)
		}
	})
}
