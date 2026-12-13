package device

import (
	"context"
	"net/http"
	"strings"
	"testing"
)

const testAPs = `{"results":[{"name":"PU431FTH20015085","wtp_id":"PU431FTH20015085","serial":"PU431FTH20015085","board_mac":"d4:76:a0:00:00:01",
"connection_state":"Connected","state":"authorized","status":"connected","local_ipv4_addr":"10.0.0.31","location":"kitchen",
"os_version":"PU431F-v7.0.6-build0159","ap_profile":"u431f","cpu_usage":4,"mem_free":60000,"mem_total":200000,"sensors_temperatures":[63],
"lldp":[{"local_port":"eth1","system_name":"switch1.example.net","port_id":"Te1/0/38","chassis_id":"aa:bb:cc:00:00:01"}],
"radio":[{"radio_id":1,"mode":"AP","radio_type":"802.11ax-5G","oper_chan":36,"bytes_rx":100,"bytes_tx":200,"ssid":{"home":{}}},{"radio_id":2,"mode":"Not Exist"}]},
{"name":"attic","wtp_id":"FP221E0000000002","serial":"FP221E0000000002","connection_state":"Disconnected","status":"disconnected"}]}`

func TestFortiAP(t *testing.T) {
	d, srv := stub(t, func(r *http.Request) bool { return r.Header.Get("Authorization") == "Bearer tok" }, map[string]string{
		"/api/v2/cmdb/system/vdom?format=name":                            `{"results":[{"name":"root"},{"name":"wifi"}]}`,
		"/api/v2/monitor/wifi/managed_ap?vdom=root":                       `{"results":[]}`,
		"/api/v2/monitor/wifi/managed_ap?vdom=wifi":                       testAPs,
		"/api/v2/monitor/wifi/client?vdom=wifi":                           `{"results":[{"mac":"a","wtp_id":"PU431FTH20015085"},{"mac":"b","wtp_name":"attic","wtp_id":"FP221E0000000002"}]}`,
		"/api/v2/cmdb/wireless-controller/wtp/PU431FTH20015085?vdom=wifi": `{"results":[{"wtp-id":"PU431FTH20015085","login-passwd":"hunter2"}]}`,
		"/api/v2/cmdb/wireless-controller/wtp-profile/u431f?vdom=wifi":    `{"results":[{"name":"u431f"}]}`,
	})
	defer srv.Close()
	d.Platform, d.Options = "fortiap", map[string]string{"serial": "pu431fth20015085"}
	drv := open(t, d, Credential{Name: "fgt", Token: "tok"})
	ctx := context.Background()

	f, err := drv.Facts(ctx)
	if err != nil || f.Model != "PU431F" || f.OSVersion != "7.0.6 build 0159" || f.Serial != "PU431FTH20015085" || f.Vendor != "Fortinet" {
		t.Fatalf("facts %+v %v", f, err)
	}
	ports, err := drv.(Porter).Ports(ctx)
	if err != nil || len(ports) != 2 || ports[0].Name != "eth1" || ports[0].MAC != "d4:76:a0:00:00:01" || ports[0].Addresses[0] != "10.0.0.31" || ports[1].Name != "radio1" || ports[1].Counters.OutOctets != 200 || ports[1].Description != "802.11ax-5G · home" {
		t.Fatalf("ports %+v %v", ports, err)
	}
	n, err := drv.Neighbors(ctx)
	if err != nil || len(n) != 1 || n[0].LocalPort != "eth1" || n[0].RemoteName != "switch1.example.net" || n[0].RemotePort != "Te1/0/38" {
		t.Fatalf("neighbors %+v %v", n, err)
	}
	r, err := drv.(Resourcer).Resources(ctx)
	if err != nil || r.CPU == nil || r.CPU.Now != 4 || len(r.Memory) != 1 || r.Memory[0].UsedPercent != 70 || len(r.Sensors) != 1 || *r.Sensors[0].Reading != 63 {
		t.Fatalf("resources %+v %v", r, err)
	}
	w, err := drv.(Wirelesser).Wireless(ctx)
	if err != nil || len(w.Protocols["aps"].([]any)) != 1 || len(w.Protocols["clients"].([]any)) != 1 || w.Protocols["self"] != true {
		t.Fatalf("wireless %+v %v", w, err)
	}
	cfg, err := drv.Config(ctx)
	if err != nil || !strings.Contains(cfg, "u431f") || strings.Contains(cfg, "hunter2") {
		t.Fatalf("config %q %v", cfg, err)
	}

	// a change reaches this access point's entry and nothing else of the FortiGate, with the guards off too
	own := "/api/v2/cmdb/wireless-controller/wtp/PU431FTH20015085"
	defer func(on bool) { guardsOn = on }(guardsOn)
	guardsOn = false
	for _, bad := range []Raw{{Method: "PUT", Path: "/api/v2/cmdb/firewall/policy/1", Body: `{}`}, {Method: "PUT", Path: "/api/v2/cmdb/wireless-controller/wtp/FP221E0000000002", Body: `{}`},
		{Method: "PUT", Path: own + "?vdom=root", Body: `{}`}, {Method: "PUT", Path: own + "/../../../system/admin", Body: `{}`}, {Method: "DELETE", Path: own}} {
		if _, err := drv.(RawChanger).RawChange(ctx, bad, true); err == nil {
			t.Errorf("%s %s was allowed", bad.Method, bad.Path)
		}
	}
	res, err := drv.(RawChanger).RawChange(ctx, Raw{Method: "PUT", Path: own, Body: `{"location":"hall"}`}, true)
	if err != nil || res.Applied || !strings.Contains(res.Before, "PU431FTH20015085") || strings.Contains(res.Before, "hunter2") {
		t.Fatalf("dry run %+v %v", res, err)
	}

	// one the FortiGate has lost is down, and one it never had says so
	for id, want := range map[string]string{"attic": "disconnected", "nothing": "manages no access point"} {
		d.Options = map[string]string{"serial": id}
		if _, err := open(t, d, Credential{Name: "fgt", Token: "tok"}).Facts(ctx); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: %v", id, err)
		}
	}
	d.Options = nil
	if _, err := Open(d, Credential{Name: "fgt", Token: "tok"}); err == nil {
		t.Error("an access point needs the option serial")
	}
}
