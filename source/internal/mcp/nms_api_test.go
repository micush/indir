package mcp

import (
	"encoding/json"
	"strings"
	"testing"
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
