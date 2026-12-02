package device

import (
	"context"
	"net/http"
	"testing"
)

// The IOS-XE inventory comes from the hardware model over RESTCONF.
func TestIOSXEInventory(t *testing.T) {
	d, _ := stub(t, func(r *http.Request) bool { return true }, map[string]string{
		"/restconf/data/Cisco-IOS-XE-device-hardware-oper:device-hardware-data/device-hardware/device-inventory": `{"Cisco-IOS-XE-device-hardware-oper:device-inventory":[
			{"hw-type":"hw-type-chassis","hw-dev-index":1,"version":"V01","part-number":"C9300L-48UXG-4X","serial-number":"FOC2434L2D4","hw-description":"Cisco Catalyst 9300L Switch","dev-name":"Switch 1"},
			{"hw-type":"hw-type-power-supply","hw-dev-index":2,"part-number":"PWR-C1-715WAC-P","serial-number":"DCC2432A1B2","hw-description":"Switch 1 - Power Supply A"},
			{"hw-type":"hw-type-transceiver","hw-dev-index":3,"part-number":"SFP-10G-SR","serial-number":"FNS1234","hw-description":"10GBase-SR"}]}`,
	})
	d.Platform = "iosxe"
	drv := open(t, d, Credential{Username: "admin", Password: "s3cret"})
	inv, ok := drv.(Inventorier)
	if !ok {
		t.Fatal("the IOS-XE driver has no Inventory")
	}
	cs, err := inv.Inventory(context.Background())
	if err != nil || len(cs) != 3 {
		t.Fatalf("inventory: %v %+v", err, cs)
	}
	if c := cs[0]; c.Class != "chassis" || c.Model != "C9300L-48UXG-4X" || c.Serial != "FOC2434L2D4" || c.Name != "Switch 1" || c.Hardware != "V01" || c.Vendor != "Cisco" {
		t.Errorf("chassis: %+v", c)
	}
	if cs[1].Class != "psu" || cs[1].Name != "Switch 1 - Power Supply A" || cs[2].Class != "port" {
		t.Errorf("rest: %+v", cs[1:])
	}
}
