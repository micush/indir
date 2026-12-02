package core

import (
	"encoding/json"
	"strings"
	"testing"
)

// A configuration written by v1 (testdata/v1_config.json: devices, credentials (some missing), a device on a gateway, keys and sources limited to
// devices, secret words, flow settings (removed in v7: dropped) and the per-node flow caps) must load: a daemon that refuses its own config does not start.
func TestV1ConfigStillLoads(t *testing.T) {
	dc, err := LoadConfig("../../testdata/v1_config.json")
	if err != nil {
		t.Fatal(err)
	}
	if err := dc.Validate(); err != nil {
		t.Fatal(err)
	}
	// indir keeps the device inventory (flowdir dropped it and listed the devices as exporters); a device whose login is
	// missing from the file is switched off rather than refused
	byName := map[string]bool{}
	for _, d := range dc.Settings.Devices {
		byName[d.Name] = d.Disabled
	}
	if len(dc.Settings.Devices) < 20 || byName["cat9300"] || !byName["vcenter"] {
		t.Errorf("devices: %d, cat9300 off %v, vcenter off %v", len(dc.Settings.Devices), byName["cat9300"], byName["vcenter"])
	}
	if len(dc.Groups) != 1 || len(dc.Groups[0].Devices) != 1 || dc.Groups[0].Devices[0] != "cat9300" {
		t.Errorf("gateway devices: %+v", dc.Groups)
	}
	if len(dc.Settings.MCPACL) != 2 || !strings.Contains(dc.Settings.MCPACL[1], "10.0.0.20") || strings.Contains(strings.Join(dc.Settings.MCPACL, " "), "devices=") {
		t.Errorf("acl: %v", dc.Settings.MCPACL)
	}
	if len(dc.Settings.MCPKeys) != 1 || dc.Settings.MCPKeys[0].Name != "laptop" {
		t.Errorf("keys: %+v", dc.Settings.MCPKeys)
	}
	// saved again: nothing of the flow collector is written back, the devices are, and it loads again
	b, err := json.MarshalIndent(dc, "", "  ")
	if err != nil || strings.Contains(string(b), `"flow`) || !strings.Contains(string(b), "device_credentials") {
		t.Fatalf("saved: %v %.400s", err, b)
	}
	var again DaemonConfig
	if err := json.Unmarshal(b, &again); err != nil {
		t.Fatal(err)
	}
	if err := again.Validate(); err != nil {
		t.Fatal(err)
	}
}
