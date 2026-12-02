package device

import (
	"context"
	"net/http"
	"testing"
)

// FortiOS lists itself, its HA peer, its transceivers and the FortiSwitches and FortiAPs it manages; a model without some of them
// (no transceiver table here) still lists the rest.
func TestFortiOSInventory(t *testing.T) {
	d, _ := stub(t, func(r *http.Request) bool { return r.Header.Get("Authorization") == "Bearer tok123" }, map[string]string{
		"/api/v2/monitor/system/status?vdom=root":                           `{"status":"success","serial":"FG100ETK1800XXXX","version":"v7.2.10","build":1706,"results":{"hostname":"fw-home","model_name":"FortiGate","model_number":"100E","model":"FG100E"}}`,
		"/api/v2/monitor/system/ha-peer?vdom=root":                          `{"status":"success","results":[{"serial_no":"FG100ETK1800XXXX","hostname":"fw-home"},{"serial_no":"FG100ETK1800YYYY","hostname":"fw-home2","version":"v7.2.10"}]}`,
		"/api/v2/monitor/switch-controller/managed-switch/status?vdom=root": `{"status":"success","results":[{"name":"sw-lab","serial":"S124EPTF1800ZZZZ","os_version":"S124EP-v7.2.5","status":"Connected"}]}`,
		"/api/v2/monitor/system/interface/transceivers?vdom=root":           `{"status":"success","results":[{"interface":"port9","vendor":"FINISAR CORP.","part_number":"FTLX8574D3BCL-FT","serial_number":"UVB1234","revision":"A"},{"interface":"port10"}]}`,
		"/api/v2/monitor/wifi/managed_ap?vdom=root":                         `{"status":"success","results":[{"name":"ap1","serial":"FP231FTF1800AAAA","os_version":"FP231F-v7.2.5","status":"online","board_type":"FAP231F"}]}`,
	})
	d.Platform, d.Options = "fortios", map[string]string{"vdom": "root"}
	drv := open(t, d, Credential{Token: "tok123"})
	i, ok := drv.(Inventorier)
	if !ok {
		t.Fatal("the FortiOS driver has no Inventory")
	}
	cs, err := i.Inventory(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if c := findComp(cs, "chassis", "FG100ETK1800XXXX"); c == nil || c.Model != "FG100E" || c.Software != "7.2.10 build 1706" || c.Name != "fw-home" {
		t.Errorf("fortigate: %+v", cs)
	}
	ha := findComp(cs, "chassis", "FG100ETK1800YYYY")
	if ha == nil || ha.Parent != "1" || ha.Descr != "HA member" {
		t.Errorf("ha peer: %+v", cs)
	}
	if len(cs) != 5 { // the HA list's own entry is not listed twice
		t.Errorf("%d components: %+v", len(cs), cs)
	}
	if x := findComp(cs, "port", "UVB1234"); x == nil || x.Name != "port9" || x.Model != "FTLX8574D3BCL-FT" || x.Vendor != "FINISAR CORP." {
		t.Errorf("transceiver: %+v", cs)
	}
	if findComp(cs, "module", "S124EPTF1800ZZZZ") == nil || findComp(cs, "module", "FP231FTF1800AAAA") == nil {
		t.Errorf("switch or ap: %+v", cs)
	}
}

// A token whose profile has no access to the wireless controller: the live list answers 403.  The configured access points are
// listed instead (cmdb), and the refusal is a row, so a missing list is told from an empty one.
func TestFortiOSInventoryRefused(t *testing.T) {
	d, _ := stub(t, func(r *http.Request) bool { return r.Header.Get("Authorization") == "Bearer tok123" }, map[string]string{
		"/api/v2/monitor/system/status?vdom=root":                 `{"status":"success","serial":"FG200ETK18917840","version":"v7.6.3","build":3510,"results":{"hostname":"fw1","model":"FG200E"}}`,
		"/api/v2/monitor/wifi/managed_ap?vdom=root":               "HTTP 403 forbidden",
		"/api/v2/cmdb/wireless-controller/wtp?vdom=root":          `{"status":"success","results":[{"wtp-id":"FP231FTF1800AAA1","name":"ap1","wtp-profile":"FAP231F"},{"wtp-id":"FP231FTF1800AAA2","name":"ap2"}]}`,
		"/api/v2/monitor/system/interface/transceivers?vdom=root": "HTTP 404 not found",
	})
	d.Platform, d.Options = "fortios", map[string]string{"vdom": "root"}
	drv := open(t, d, Credential{Token: "tok123"})
	cs, err := drv.(Inventorier).Inventory(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if findComp(cs, "module", "FP231FTF1800AAA1") == nil || findComp(cs, "module", "FP231FTF1800AAA2") == nil {
		t.Errorf("configured access points: %+v", cs)
	}
	var note *Component
	for i := range cs {
		if cs[i].Class == "other" {
			if note != nil {
				t.Errorf("a second note (the 404 is left out): %+v", cs)
			}
			note = &cs[i]
		}
	}
	if note == nil || note.Name != "not read: monitor/wifi/managed_ap" || note.Descr == "" {
		t.Errorf("note: %+v", cs)
	}
}

// With no "vdom" option every VDOM the token can list is read: the access points of a controller enabled in dmz, not root, are
// listed under the FortiGate, and each VDOM's routes carry its name as their VRF.
func TestFortiOSEveryVDOM(t *testing.T) {
	d, _ := stub(t, func(r *http.Request) bool { return r.Header.Get("Authorization") == "Bearer tok123" }, map[string]string{
		"/api/v2/cmdb/system/vdom?format=name":           `{"status":"success","results":[{"name":"root"},{"name":"dmz"}]}`,
		"/api/v2/monitor/system/status?vdom=root":        `{"status":"success","serial":"FG200ETK18917840","version":"v7.6.3","build":3510,"results":{"hostname":"fw1","model":"FG200E"}}`,
		"/api/v2/monitor/system/status?vdom=dmz":         `{"status":"success","serial":"FG200ETK18917840","version":"v7.6.3","build":3510,"results":{"hostname":"fw1","model":"FG200E"}}`,
		"/api/v2/monitor/wifi/managed_ap?vdom=dmz":       `{"status":"success","results":[{"name":"ap1","serial":"FP231FTF1800AAA1"},{"name":"ap2","serial":"FP231FTF1800AAA2"},{"name":"ap3","serial":"FP231FTF1800AAA3"},{"name":"ap4","serial":"FP231FTF1800AAA4"}]}`,
		"/api/v2/monitor/router/ipv4?vdom=root":          `{"status":"success","results":[{"ip_mask":"10.0.0.0/24","gateway":"0.0.0.0","interface":"port1","type":"connected"}]}`,
		"/api/v2/monitor/router/ipv4?vdom=dmz":           `{"status":"success","results":[{"ip_mask":"172.16.0.0/24","gateway":"0.0.0.0","interface":"dmz1","type":"connected"}]}`,
		"/api/v2/monitor/router/ipv6?vdom=root":          "HTTP 404 not found",
		"/api/v2/monitor/router/ipv6?vdom=dmz":           "HTTP 404 not found",
		"/api/v2/monitor/router/bgp/neighbors?vdom=dmz":  `{"status":"success","results":[{"neighbor_ip":"172.16.0.2","remote_as":65010,"state":"Established"}]}`,
		"/api/v2/monitor/router/bgp/neighbors?vdom=root": `{"status":"success","results":[]}`,
	})
	d.Platform = "fortios"
	drv := open(t, d, Credential{Token: "tok123"})
	ctx := context.Background()
	cs, err := drv.(Inventorier).Inventory(ctx)
	if err != nil {
		t.Fatal(err)
	}
	n := 0
	for _, c := range cs {
		if c.Class == "module" && c.Parent == "1" {
			n++
		}
		if c.Class == "chassis" && c.Serial == "FG200ETK18917840" && c.Index != "1" {
			t.Errorf("the FortiGate listed again: %+v", c)
		}
	}
	if n != 4 || len(cs) != 5 {
		t.Errorf("%d access points of %d components: %+v", n, len(cs), cs)
	}
	rs, err := drv.(Router).Routes(ctx)
	if err != nil || len(rs) != 2 {
		t.Fatalf("routes: %v %+v", err, rs)
	}
	vrf := map[string]string{}
	for _, r := range rs {
		vrf[r.Prefix] = r.VRF
	}
	if vrf["10.0.0.0/24"] != "root" || vrf["172.16.0.0/24"] != "dmz" {
		t.Errorf("vrfs: %v", vrf)
	}
	rg, err := drv.(Router).Routing(ctx)
	if err != nil {
		t.Fatal(err)
	}
	rows := rg.Protocols["bgp_neighbors"].([]any)
	if len(rows) != 1 || rows[0].(map[string]any)["vdom"] != "dmz" {
		t.Errorf("bgp neighbors: %+v", rg.Protocols["bgp_neighbors"])
	}
	pr := drv.(PeerDeriver).PeersFrom(rg)
	if len(pr.Peers) != 1 || pr.Peers[0].VRF != "dmz" {
		t.Errorf("peers: %+v", pr.Peers)
	}
}
