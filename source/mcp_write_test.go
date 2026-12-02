package main

import (
	"encoding/json"
	"strings"
	"testing"

	"indir/device"
	"indir/internal/core"
)

// the device write tools, end to end: an rw caller adds, changes, moves and removes a device through the endpoint, and each change
// is saved in the configuration; an ro caller sees no write tool and is refused; a value as the privacy level hides it is refused.
func TestMCPDeviceWrites(t *testing.T) {
	e, post := mcpEnv(t, "127.0.0.0/8 rw")
	cur, _, err := e.mg.LiveConfig()
	if err != nil {
		t.Fatal(err)
	}
	b, _ := json.Marshal(cur)
	dc := core.NewDaemonConfig()
	_ = json.Unmarshal(b, dc)
	for _, id := range []int{1, 2} {
		var gc core.GroupConfig
		_ = json.Unmarshal([]byte(`{"group_id":`+map[int]string{1: "1", 2: "2"}[id]+`,"interface":"lo","vip4":"127.0.0.`+map[int]string{1: "50", 2: "51"}[id]+`/8","key":"e2e-test-key-long-enough-1234"}`), &gc)
		gc.Name = map[int]string{1: "dc1", 2: "dc2"}[id]
		dc.Groups = append(dc.Groups, gc)
	}
	dc.Settings.DeviceCredentials = []device.Credential{{Name: "pub", Token: "public"}}
	if err := dc.Validate(); err != nil {
		t.Fatal(err)
	}
	if err := e.mg.PutConfigBase(dc, "test", "", ""); err != nil {
		t.Fatal(err)
	}
	call := func(name, args string) (string, bool) {
		_, m := post(mcpCall(name, args))
		return toolResult(t, m)
	}
	saved := func() *core.DaemonConfig {
		c, _, err := e.mg.LiveConfig()
		if err != nil {
			t.Fatal(err)
		}
		return c
	}
	gwOf := func(name string) []int {
		var ids []int
		for _, g := range saved().Groups {
			if core.ContainsStr(g.Devices, name) {
				ids = append(ids, g.GroupID)
			}
		}
		return ids
	}

	if txt, isErr := call("nms_inventory", `{}`); isErr || !strings.Contains(txt, `"pub"`) || strings.Contains(txt, "public") || !strings.Contains(txt, `"dc2"`) {
		t.Fatalf("inventory: %s", txt)
	}
	// dry run: nothing saved
	if txt, isErr := call("nms_device_add", `{"name":"sw1","platform":"ios","address":"192.0.2.10","credential":"pub","gateways":["dc1"],"dry_run":true}`); isErr || !strings.Contains(txt, "added sw1") {
		t.Fatalf("dry run: %s", txt)
	}
	if len(saved().Settings.Devices) != 0 {
		t.Fatal("a dry run saved")
	}
	if txt, isErr := call("nms_device_add", `{"name":"sw1","platform":"ios","address":"192.0.2.10","credential":"pub","gateways":["dc1"],"tags":["role=core"],"options":{"snmp_version":"2c"}}`); isErr {
		t.Fatalf("add: %s", txt)
	}
	if d := saved().Settings.Devices; len(d) != 1 || d[0].Address != "192.0.2.10" || d[0].Options["snmp_version"] != "2c" || len(gwOf("sw1")) != 1 {
		t.Fatalf("after add: %+v on %v", d, gwOf("sw1"))
	}
	if txt, isErr := call("nms_device_add", `{"name":"sw1","platform":"ios","address":"192.0.2.11","credential":"pub"}`); !isErr || !strings.Contains(txt, "already") {
		t.Fatalf("duplicate: %s", txt)
	}
	if txt, isErr := call("nms_device_add", `{"name":"sw2","platform":"ios","address":"192.0.2.12","credential":"nosuch","gateways":["1"]}`); !isErr {
		t.Fatalf("unknown login accepted: %s", txt)
	}
	if txt, isErr := call("nms_device_change", `{"device":"sw1","address":"192.0.2.20","add_tags":["site=dc1"],"options":{"snmp_version":null}}`); isErr {
		t.Fatalf("change: %s", txt)
	}
	if d := saved().Settings.Devices[0]; d.Address != "192.0.2.20" || len(d.Tags) != 2 || d.Options != nil {
		t.Fatalf("after change: %+v", d)
	}
	// a hidden value read back is refused, and nothing changes
	if txt, isErr := call("nms_device_change", `{"device":"sw1","address":"192.0.x.20"}`); !isErr || !strings.Contains(txt, "privacy") {
		t.Fatalf("masked address: %s", txt)
	}
	if txt, isErr := call("nms_device_move", `{"device":"sw1","gateways":["dc1",2],"poll_node":"vm"}`); isErr {
		t.Fatalf("move: %s", txt)
	}
	if g := gwOf("sw1"); len(g) != 2 || saved().Settings.Devices[0].PollNode != "vm" {
		t.Fatalf("after move: %v %+v", g, saved().Settings.Devices[0])
	}
	if txt, isErr := call("nms_device_move", `{"device":"sw1","gateways":["dc9"]}`); !isErr || !strings.Contains(txt, "no gateway") {
		t.Fatalf("unknown gateway: %s", txt)
	}
	if txt, isErr := call("nms_device_change", `{"device":"sw1","new_name":"core1"}`); isErr {
		t.Fatalf("rename: %s", txt)
	}
	if g := gwOf("core1"); len(g) != 2 || len(gwOf("sw1")) != 0 {
		t.Fatalf("rename did not follow the gateways: %v", g)
	}
	if txt, isErr := call("nms_device_remove", `{"device":"core1"}`); isErr {
		t.Fatalf("remove: %s", txt)
	}
	if len(saved().Settings.Devices) != 0 || len(gwOf("core1")) != 0 {
		t.Fatal("remove left the device")
	}

	// a read-only caller: no write tools, and a call is refused
	_, ro := mcpEnv(t, "127.0.0.0/8")
	_, m := ro(`{"jsonrpc":"2.0","id":2,"method":"tools/list"}`)
	names := strings.Join(toolNames(t, m), " ")
	if strings.Contains(names, "nms_device_add") || !strings.Contains(names, "nms_inventory") {
		t.Fatalf("ro tools: %s", names)
	}
	_, m = ro(mcpCall("nms_device_add", `{"name":"x","platform":"ios","address":"192.0.2.1","credential":"pub"}`))
	if txt, isErr := toolResult(t, m); !isErr || !strings.Contains(txt, "read-only") {
		t.Fatalf("ro add: %s", txt)
	}
}
