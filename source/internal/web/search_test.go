package web

import (
	"encoding/json"
	"strings"
	"testing"

	"indir/internal/core"
	"indir/internal/nms"
)

func TestSearchConfig(t *testing.T) {
	var dc core.DaemonConfig
	raw := `{"groups":[{"group_id":161,"name":"cush","interface":"eth0","vip4":"192.168.5.29/24","devices":["fw1"]}],
	  "settings":{"devices":[{"name":"fw1","platform":"fortios","address":"fw1.cush.local","credential":"fwlogin","tags":["site=hq"]}],
	    "device_credentials":[{"name":"fwlogin","username":"monitor","password":"Hunter2-pass","token":"tok-SECRET-123"}],
	    "mcp_keys":[{"name":"claude-desktop","key":"mcpkey-SECRET-456","access":"ro"}]},
	  "web":{"ldap_servers":["ldap.cush.local"],"ldap_bind_password":"ldap-SECRET-789"}}`
	if err := json.Unmarshal([]byte(raw), &dc); err != nil {
		t.Fatal(err)
	}
	find := func(q string) []nms.Hit { return searchConfig(&dc, nms.ParseQuery(q)) }
	// a device as configured opens its page; a gateway by its address opens Topology on it
	if hs := find("fw1.cush"); len(hs) == 0 || hs[0].Kind != "device" || hs[0].Device != "fw1" {
		t.Errorf("device: %+v", hs)
	}
	if hs := find("192.168.5.29"); len(hs) == 0 || hs[0].Kind != "gateway" || hs[0].Gateway != 161 || hs[0].Page != "topology" || hs[0].Title != "cush" {
		t.Errorf("gateway: %+v", hs)
	}
	// a login's name and user name, on Configure ▸ Devices; an LDAP server on Configure ▸ Web GUI
	if hs := find("monitor"); len(hs) != 1 || hs[0].Page != "cfg_devices" {
		t.Errorf("login: %+v", hs)
	}
	if hs := find("ldap.cush"); len(hs) != 1 || hs[0].Page != "cfg_web" {
		t.Errorf("ldap: %+v", hs)
	}
	if hs := find("claude-desktop"); len(hs) != 1 || hs[0].Page != "cfg_mcp" {
		t.Errorf("mcp key name: %+v", hs)
	}
	// secrets are never searched, nor shown
	for _, q := range []string{"Hunter2", "tok-SECRET", "mcpkey-SECRET", "ldap-SECRET", "SECRET"} {
		if hs := find(q); len(hs) != 0 {
			t.Errorf("%s found: %+v", q, hs)
		}
	}
	for _, h := range find("cush") {
		if strings.Contains(h.Text, "SECRET") || strings.Contains(h.Text, "Hunter2") {
			t.Errorf("a secret shown: %+v", h)
		}
	}
}
