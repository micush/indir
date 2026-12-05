package device

import (
	"context"
	"testing"
)

func TestIOSXEL2(t *testing.T) {
	d, _ := stub(t, nil, map[string]string{
		"/restconf/data/Cisco-IOS-XE-vlan-oper:vlans/vlan":     `{"Cisco-IOS-XE-vlan-oper:vlan":[{"id":10,"name":"users","status":"active"}]}`,
		"/restconf/data/Cisco-IOS-XE-matm-oper:matm-oper-data": `{"Cisco-IOS-XE-matm-oper:matm-oper-data":{"matm-table":[{"vlan-id-name":"10","matm-mac-entry":[{"mac":"0011.2233.4455","mat-addr-type":"mat-dynamic","port":"Gi1/0/5"},{"mac":"00-11-22-33-44-66","mat-addr-type":"mat-static","port":"Gi1/0/6"}]}]}}`,
		"/restconf/data/Cisco-IOS-XE-arp-oper:arp-data":        `{"Cisco-IOS-XE-arp-oper:arp-data":{"arp-vrf":[{"vrf":"default","arp-oper":[{"address":"10.0.0.9","hardware":"0011.2233.4455","interface":"Vlan10","mode":"arp-dynamic"}]}]}}`,
	})
	d.Platform = "iosxe"
	drv := open(t, d, Credential{Username: "u", Password: "p"})
	l2, err := drv.(L2er).L2(context.Background())
	if err != nil || len(l2.VLANs) != 1 || len(l2.MACs) != 2 || len(l2.ARP) != 1 || l2.Unavailable != nil {
		t.Fatalf("%v %+v", err, l2)
	}
	if m := l2.MACs[0]; m.MAC != "00:11:22:33:44:55" || m.VLAN != 10 || m.Port != "Gi1/0/5" || m.Status != "learned" {
		t.Errorf("%+v", m)
	}
	if m := l2.MACs[1]; m.Status != "static" || m.MAC != "00:11:22:33:44:66" {
		t.Errorf("%+v", m)
	}
	if a := l2.ARP[0]; a.IP != "10.0.0.9" || a.MAC != "00:11:22:33:44:55" || a.Interface != "Vlan10" || a.Type != "dynamic" {
		t.Errorf("%+v", a)
	}
}
