package mcp

import (
	"encoding/json"
	"testing"
)

func TestNmsL2Filters(t *testing.T) {
	var l2 any
	_ = json.Unmarshal([]byte(`{"macs":[{"mac":"aa:bb:cc:00:00:01","vlan":10,"port":"Gi1/0/1"},{"mac":"11:22:33:44:55:66","vlan":20,"port":"Gi1/0/2"}],
		"arp":[{"ip":"10.1.10.50","mac":"aa:bb:cc:00:00:01"}],"mac_count":2,"vlans":[{"id":10}]}`), &l2)
	got := nmsL2(l2, "VLAN-less", 5).(map[string]any)
	if len(got["macs"].([]any)) != 0 || len(got["arp"].([]any)) != 0 {
		t.Errorf("a word nothing holds: %v", got)
	}
	got = nmsL2(l2, "aa:bb:cc:00:00:01", 5).(map[string]any)
	if len(got["macs"].([]any)) != 1 || len(got["arp"].([]any)) != 1 || got["mac_count"] != float64(2) || len(got["vlans"].([]any)) != 1 {
		t.Errorf("by MAC address (the counts and the VLANs stay): %v", got)
	}
	got = nmsL2(l2, "", 1).(map[string]any)
	if len(got["macs"].([]any)) != 1 {
		t.Errorf("max: %v", got["macs"])
	}
	if nmsL2(nil, "", 5) != nil {
		t.Error("a device without tables has none")
	}
}
