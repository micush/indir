package device

import (
	"encoding/json"
	"testing"
)

func jj(t *testing.T, s string) any {
	t.Helper()
	var v any
	if err := json.Unmarshal([]byte(s), &v); err != nil {
		t.Fatal(err)
	}
	return v
}

func TestRESTL2Parsers(t *testing.T) {
	nxm := nxL2MACs(jj(t, `{"TABLE_mac_address":{"ROW_mac_address":[{"disp_mac_addr":"0011.2233.4455","disp_vlan":"10","disp_port":"Eth1/5","disp_is_static":"disabled"},{"disp_mac_addr":"0011.2233.4466","disp_vlan":"10","disp_port":"Eth1/6","disp_is_static":"enabled"}]}}`))
	if len(nxm) != 2 || nxm[0].MAC != "00:11:22:33:44:55" || nxm[0].VLAN != 10 || nxm[1].Status != "static" {
		t.Errorf("nx mac %+v", nxm)
	}
	nxa := nxL2ARP(jj(t, `{"TABLE_vrf":{"ROW_vrf":{"vrf-name-out":"default","TABLE_adj":{"ROW_adj":[{"ip-addr-out":"10.0.0.9","time-stamp":"00:01:00","mac":"0011.2233.4455","intf-out":"Vlan10"}]}}}}`))
	if len(nxa) != 1 || nxa[0].IP != "10.0.0.9" || nxa[0].MAC != "00:11:22:33:44:55" {
		t.Errorf("nx arp %+v", nxa)
	}
	em := eosL2MACs(jj(t, `{"unicastTable":{"tableEntries":[{"vlanId":10,"macAddress":"00:11:22:33:44:55","interface":"Ethernet5","entryType":"dynamic"},{"vlanId":10,"macAddress":"00:11:22:33:44:66","interface":"Cpu","entryType":"static"}]}}`))
	if len(em) != 2 || em[0].VLAN != 10 || em[0].Port != "Ethernet5" || em[0].Status != "learned" || em[1].Status != "static" {
		t.Errorf("eos mac %+v", em)
	}
	ea := eosL2ARP(jj(t, `{"vrfs":{"default":{"ipV4Neighbors":[{"address":"10.0.0.9","hwAddress":"0011.2233.4455","interface":"Vlan10, Ethernet5"}]}}}`))
	if len(ea) != 1 || ea[0].Interface != "Vlan10, Ethernet5" {
		t.Errorf("eos arp %+v", ea)
	}
	jm := junL2MACs(jj(t, `{"l2ng-l2ald-rtb-macdb":[{"l2ng-l2ald-mac-entry-vlan":[{"mac-entry":[{"mac-address":[{"data":"00:11:22:33:44:55"}],"mac-vlan":[{"data":"v100"}],"mac-type":[{"data":"Learn"}],"mac-interface":[{"data":"ge-0/0/1.0"}]}]}]}]}`))
	if len(jm) != 1 || jm[0].VLAN != 100 || jm[0].Port != "ge-0/0/1.0" || jm[0].Status != "learned" {
		t.Errorf("junos mac %+v", jm)
	}
	ja := junL2ARP(jj(t, `{"arp-table-information":[{"arp-table-entry":[{"mac-address":[{"data":"00:11:22:33:44:55"}],"ip-address":[{"data":"10.0.0.9"}],"interface-name":[{"data":"irb.10"}]}]}]}`))
	if len(ja) != 1 || ja[0].IP != "10.0.0.9" || ja[0].Interface != "irb.10" {
		t.Errorf("junos arp %+v", ja)
	}
	fa := fortiL2ARP(jj(t, `[{"ip":"10.0.0.9","mac":"00:11:22:33:44:55","interface":"lan","age":5}]`))
	if len(fa) != 1 || fa[0].Interface != "lan" {
		t.Errorf("forti arp %+v", fa)
	}
	pa := panL2ARP(jj(t, `{"entries":{"entry":[{"ip":"10.0.0.9","mac":"00:11:22:33:44:55","interface":"ethernet1/1","status":"c","ttl":"1800"}]}}`))
	if len(pa) != 1 || pa[0].Type != "dynamic" {
		t.Errorf("pan arp %+v", pa)
	}
	ba := bigipL2ARP([]map[string]any{{"name": "10.0.0.9", "ipAddress": "10.0.0.9", "macAddress": "00:11:22:33:44:55", "vlan": "/Common/internal"}})
	if len(ba) != 1 || ba[0].Interface != "internal" {
		t.Errorf("bigip arp %+v", ba)
	}
	bm := bigipL2MACs([]map[string]any{{"name": "internal", "recordsReference": map[string]any{"items": []any{map[string]any{"macAddress": "00:11:22:33:44:55", "interfaceName": "1.1", "type": "dynamic"}}}}}, map[string]int{"internal": 100})
	if len(bm) != 1 || bm[0].VLAN != 100 || bm[0].Port != "1.1" {
		t.Errorf("bigip mac %+v", bm)
	}
}
