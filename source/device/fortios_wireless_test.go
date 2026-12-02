package device

import (
	"context"
	"net/http"
	"testing"
)

// The access points and stations of a FortiGate whose controller lives in the wifi VDOM (shapes from FortiOS 7.6.3), and the
// VDOMs without any, which add nothing.
func TestFortiOSWireless(t *testing.T) {
	d, _ := stub(t, func(r *http.Request) bool { return r.Header.Get("Authorization") == "Bearer tok123" }, map[string]string{
		"/api/v2/cmdb/system/vdom?format=name":      `{"status":"success","results":[{"name":"net"},{"name":"root"},{"name":"wifi"}]}`,
		"/api/v2/monitor/system/status?vdom=net":    `{"status":"success","serial":"FG200ETK18917840","version":"v7.6.3","build":3510,"results":{"hostname":"fw1"}}`,
		"/api/v2/monitor/wifi/managed_ap?vdom=net":  `{"status":"success","results":[]}`,
		"/api/v2/monitor/wifi/managed_ap?vdom=root": `{"status":"success","results":[]}`,
		"/api/v2/monitor/wifi/managed_ap?vdom=wifi": `{"status":"success","results":[{"name":"PU421ETF19005650","state":"authorized","connection_state":"Connected","clients":2,"location":"kitchen","radio":[{"radio_id":1,"oper_chan":1,"channel_utilization_percent":40}],"lldp":[{"system_name":"switch1.cush.local","port_id":"Gi1/0/13"}]}]}`,
		"/api/v2/monitor/wifi/client?vdom=wifi":     `{"status":"success","results":[{"mac":"aa:bb:cc:00:00:01","ssid":"c.tv","signal":-61,"snr":29,"wtp_name":"PU421ETF19005650"}]}`,
	})
	d.Platform = "fortios"
	drv := open(t, d, Credential{Token: "tok123"})
	w, ok := drv.(Wirelesser)
	if !ok {
		t.Fatal("the FortiOS driver does not read wireless")
	}
	r, err := w.Wireless(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	aps, _ := r.Protocols["aps"].([]any)
	cl, _ := r.Protocols["clients"].([]any)
	if len(aps) != 1 || len(cl) != 1 {
		t.Fatalf("aps %d clients %d: %+v", len(aps), len(cl), r.Protocols)
	}
	ap := aps[0].(map[string]any)
	if ap["vdom"] != "wifi" || ap["name"] != "PU421ETF19005650" {
		t.Errorf("the access point does not say which VDOM it is in: %+v", ap)
	}
	if r.Unavailable["switches"] == "" && r.Protocols["switches"] == nil {
		t.Errorf("a controller without switches says nothing about them: %+v", r)
	}
}
