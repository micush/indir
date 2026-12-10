package mcp

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"indir/internal/core"
)

func nmsFake(t *testing.T, answers map[string]string) func() {
	old := nmsGet
	nmsGet = func(c *mcpCtx, path string) (json.RawMessage, error) {
		for pre, a := range answers {
			if strings.HasPrefix(path, pre) {
				return json.RawMessage(a), nil
			}
		}
		t.Fatalf("unexpected path %s", path)
		return nil, nil
	}
	return func() { nmsGet = old }
}

func TestNMSDevicesTool(t *testing.T) {
	defer nmsFake(t, map[string]string{"/api/nms/devices": `{"nodes":{"n1":"gw-a","n2":"gw-b"},"poll_s":60,"devices":[
		{"name":"core1","platform":"ios","address":"10.0.0.1","tags":["dc1"],"poller":"n1","copy":"n2","snap":{"status":"ok","at":5,"peers_up":3,"peers_down":1,
		 "resources":{"cpu":{"now_percent":12},"memory":[{"used_percent":40},{"used_percent":71}]}}},
		{"name":"edge2","platform":"eos","address":"10.0.0.2","poller":"n2"},
		{"name":"old","platform":"ios","address":"10.0.0.3","disabled":true}]}`})()
	all, err := nmsDevicesRun(&mcpCtx{args: map[string]any{}})
	if err != nil {
		t.Fatal(err)
	}
	m := all.(map[string]any)
	devs := m["devices"].([]map[string]any)
	if len(devs) != 3 || devs[0]["poller"] != "gw-a" || devs[0]["copy"] != "gw-b" || devs[0]["cpu_pct"] != 12.0 || devs[0]["mem_pct"] != 71.0 {
		t.Fatalf("rows %+v", devs[0])
	}
	if devs[1]["status"] != "none" || devs[2]["status"] != "off" {
		t.Fatalf("states %v %v", devs[1]["status"], devs[2]["status"])
	}
	p, _ := nmsDevicesRun(&mcpCtx{args: map[string]any{"status": "problems"}})
	if d := p.(map[string]any)["devices"].([]map[string]any); len(d) != 1 || d[0]["name"] != "core1" {
		t.Fatalf("problems %+v", d)
	}
	f, _ := nmsDevicesRun(&mcpCtx{args: map[string]any{"filter": "DC1 ios"}})
	if f.(map[string]any)["count"] != 1 {
		t.Fatalf("filter %+v", f)
	}
}

func TestNMSDeviceTool(t *testing.T) {
	defer nmsFake(t, map[string]string{"/api/nms/device": `{"poller":"n1","copy":"","nodes":{"n1":"gw-a"},"rates":{"Ethernet1":{"in_bps":1000}},
		"snap":{"status":"ok","at":9,"facts":{"hostname":"core1"},"ports":[{"name":"Ethernet1","oper_up":true,"counters":{}},{"name":"Management0"}],
		"peers":{"peers":[{"protocol":"bgp","address":"10.1.1.1","state":"established","up":true}]},"routes":[{"prefix":"0.0.0.0/0"},{"prefix":"10.0.0.0/8"}],"route_count":2}}`})()
	r, err := nmsDeviceRun(&mcpCtx{args: map[string]any{"device": "core1", "interface": "eth"}})
	if err != nil {
		t.Fatal(err)
	}
	m := r.(map[string]any)
	ifs := m["interfaces"].([]map[string]any)
	if len(ifs) != 1 || ifs[0]["now"] == nil || ifs[0]["counters"] != nil || m["poller"] != "gw-a" {
		t.Fatalf("interfaces %+v poller %v", ifs, m["poller"])
	}
	if m["peers"] == nil || m["routes"] != nil {
		t.Fatalf("default parts: %+v", m)
	}
	r, _ = nmsDeviceRun(&mcpCtx{args: map[string]any{"device": "core1", "parts": "routes", "max_routes": 1.0}})
	m = r.(map[string]any)
	if len(m["routes"].([]any)) != 1 || m["route_count"] != 2.0 || m["interfaces"] != nil {
		t.Fatalf("routes %+v", m)
	}
	if _, err := nmsDeviceRun(&mcpCtx{args: map[string]any{"device": "core1", "parts": "bogus"}}); err == nil {
		t.Fatal("bad part accepted")
	}
}

func TestNMSHistoryAndEventsTools(t *testing.T) {
	defer nmsFake(t, map[string]string{
		"/api/nms/series": `{"from":1,"to":3,"series":{"t":[1,2],"step":60,"values":{"cpu":[5,null],"mem":[10,11]}}}`,
		"/api/nms/events": `{"events":[{"severity":"bad","text":"a"},{"severity":"ok","text":"b"},{"severity":"warn","text":"c"}]}`})()
	h, err := nmsHistoryRun(&mcpCtx{args: map[string]any{"device": "core1", "kind": "health"}})
	if err != nil {
		t.Fatal(err)
	}
	pts := h.(map[string]any)["points"].([]map[string]any)
	if len(pts) != 2 || pts[0]["cpu"] != 5.0 || pts[1]["cpu"] != nil || pts[1]["mem"] != 11.0 {
		t.Fatalf("points %+v", pts)
	}
	e, _ := nmsEventsRun(&mcpCtx{args: map[string]any{"problems_only": true, "max": 1.0}})
	if ev := e.(map[string]any)["events"].([]any); len(ev) != 1 || ev[0].(map[string]any)["text"] != "a" {
		t.Fatalf("events %+v", ev)
	}
}

func TestNMSFleetTools(t *testing.T) {
	var asked []string
	old := nmsGet
	nmsGet = func(c *mcpCtx, path string) (json.RawMessage, error) {
		asked = append(asked, path)
		switch {
		case strings.HasPrefix(path, "/api/nms/dashboard"):
			return json.RawMessage(`{"total":3,"series":{"t":[1]},"devices":[{"name":"a"}],"states":{"ok":3}}`), nil
		}
		return json.RawMessage(`{"rows":[],"count":0}`), nil
	}
	defer func() { nmsGet = old }()
	if _, err := nmsFleetRun(&mcpCtx{args: map[string]any{"what": "interfaces", "state": "down", "devices": "aruba 8360", "filter": "uplink", "max": 50.0}}); err != nil {
		t.Fatal(err)
	}
	for _, w := range []string{"what=interfaces", "state=down", "device=aruba+8360", "q=uplink", "max=50"} {
		if !strings.Contains(asked[0], w) || !strings.HasPrefix(asked[0], "/api/nms/fleet?") {
			t.Errorf("%s: %s", w, asked[0])
		}
	}
	if _, err := nmsFleetRun(&mcpCtx{args: map[string]any{"what": "bogus"}}); err == nil {
		t.Error("a kind that is not one was taken")
	}
	if _, err := nmsSearchRun(&mcpCtx{args: map[string]any{"q": "AS65001"}}); err != nil || asked[len(asked)-1] != "/api/search?q=AS65001" {
		t.Errorf("search: %v %v", err, asked)
	}
	d, _ := nmsDashboardRun(&mcpCtx{args: map[string]any{}})
	if m := d.(map[string]any); m["series"] != nil || m["devices"] != nil || m["total"] != 3.0 {
		t.Errorf("dashboard %v", m)
	}
	d, _ = nmsDashboardRun(&mcpCtx{args: map[string]any{"with_devices": true}})
	if m := d.(map[string]any); m["devices"] == nil {
		t.Errorf("dashboard with devices %v", m)
	}
	if _, err := nmsConfigsRun(&mcpCtx{args: map[string]any{"action": "list"}}); err == nil {
		t.Error("list without a device")
	}
	if _, err := nmsConfigsRun(&mcpCtx{args: map[string]any{"action": "text", "collector": "c1", "backup": "b", "version": "v1"}}); err != nil || !strings.HasPrefix(asked[len(asked)-1], "/api/nms/configs/text?") {
		t.Errorf("text: %v", asked[len(asked)-1])
	}
	// the tools are all there, once
	seen := map[string]bool{}
	for _, tl := range mcpTools {
		if seen[tl.name] {
			t.Errorf("%s twice", tl.name)
		}
		seen[tl.name] = true
	}
	for _, n := range []string{"nms_search", "nms_fleet", "nms_dashboard", "nms_alerts", "nms_configs", "nms_logs", "nms_flows"} {
		if !seen[n] {
			t.Errorf("%s is not a tool", n)
		}
	}
}

// Alerts are kept by each node: the tool asks every node and joins the answers, as the Alerts page does.
func TestNMSAlertsAllNodes(t *testing.T) {
	oldP, oldA := alertPeers, alertsOf
	defer func() { alertPeers, alertsOf = oldP, oldA }()
	alertPeers = func(*mcpCtx) []core.PeerView {
		return []core.PeerView{{Hostname: "n1", Self: true}, {Hostname: "n2", Addr: "10.0.0.2"}, {Hostname: "n3", Addr: "10.0.0.3"}}
	}
	alertsOf = func(c *mcpCtx, node string) (json.RawMessage, error) {
		switch node {
		case "":
			return json.RawMessage(`{"now":1000,"alerts":[{"id":"a","rule":"bgp","subject":"sw1","node":"n1","severity":"critical","opened":10},{"id":"b","rule":"cpu","subject":"sw2","node":"n1","severity":"warning","opened":20,"acked":true},
				{"id":"old","rule":"cpu","subject":"sw9","node":"n1","severity":"warning","opened":5,"closed":8}],"silences":[]}`), nil
		case "10.0.0.2":
			return json.RawMessage(`{"now":1001,"alerts":[{"id":"c","rule":"bgp","subject":"sw3","node":"n2","severity":"critical","opened":30},{"id":"d","rule":"bgp","subject":"sw4","node":"n2","severity":"warning","opened":40,"silenced_until":5000}],"silences":[{"id":"s1"}]}`), nil
		}
		return nil, fmt.Errorf("no answer")
	}
	r, err := nmsAlertsRun(&mcpCtx{ctx: context.Background(), args: map[string]any{}})
	if err != nil {
		t.Fatal(err)
	}
	m := r.(map[string]any)
	if m["count"] != 4 {
		t.Fatalf("open alerts of every node: %v", m["count"])
	}
	sum := m["summary"].(map[string]any)["by_severity"].(map[string]map[string]int)
	if sum["critical"]["need_attention"] != 2 || sum["warning"]["acknowledged"] != 1 || sum["warning"]["silenced"] != 1 {
		t.Errorf("summary %v", sum)
	}
	if d := m["nodes_down"].([]map[string]any); len(d) != 1 || d[0]["node"] != "n3" {
		t.Errorf("the node that did not answer is named: %v", m["nodes_down"])
	}
	if first := m["alerts"].([]map[string]any)[0]; first["id"] != "c" { // critical, newest first
		t.Errorf("order: %v", first)
	}
	r, _ = nmsAlertsRun(&mcpCtx{ctx: context.Background(), args: map[string]any{"closed": true, "node": "n1"}})
	if r.(map[string]any)["count"] != 3 {
		t.Errorf("closed and node: %v", r.(map[string]any)["count"])
	}
}

func TestNMSFleetLogsShape(t *testing.T) {
	d := map[string]any{"parts": []any{map[string]any{"collector": "log1", "error": "log2: down", "data": map[string]any{
		"stats":    map[string]any{"total": 3.0, "by_severity": map[string]any{"err": 3.0}},
		"messages": map[string]any{"messages": []any{map[string]any{"t": 1.0, "message": "old"}, map[string]any{"t": 2.0, "message": "new", "device": "sw1"}}}}}}}
	r := nmsFleetLogs(d)
	ms := r["messages"].([]any)
	if r["total"] != 3.0 || r["returned"] != 2 || ms[0].(map[string]any)["message"] != "new" || r["errors"] != "log2: down" {
		t.Errorf("%v", r)
	}
	if r := nmsFleetLogs(map[string]any{"none": "No LogDirector"}); r["none"] == nil {
		t.Errorf("%v", r)
	}
}
