package main

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"indir/internal/core"
)

// mcpEnv is a web server whose MCP access list is acl; post sends one JSON-RPC message and returns the HTTP status and body.
func mcpEnv(t *testing.T, acl ...string) (*webEnv, func(msg string, hdr ...string) (int, map[string]any)) {
	t.Helper()
	e := newWebEnv(t)
	e.mg.webH = e.ws.Handler()
	sup := e.ws.Status.Sup()
	sup.Mu.Lock()
	sup.Dc.Settings.MCPACL = acl
	sup.Mu.Unlock()
	return e, func(msg string, hdr ...string) (int, map[string]any) {
		req, _ := http.NewRequest("POST", e.ts.URL+"/mcp", strings.NewReader(msg))
		req.Header.Set("Content-Type", "application/json")
		for i := 0; i+1 < len(hdr); i += 2 {
			req.Header.Set(hdr[i], hdr[i+1])
		}
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		b, _ := io.ReadAll(res.Body)
		var m map[string]any
		_ = json.Unmarshal(b, &m)
		return res.StatusCode, m
	}
}

func mcpCall(name, args string) string {
	return `{"jsonrpc":"2.0","id":7,"method":"tools/call","params":{"name":"` + name + `","arguments":` + args + `}}`
}

// toolResult is the text of a tools/call answer and whether it is an error.
func toolResult(t *testing.T, m map[string]any) (string, bool) {
	t.Helper()
	r, ok := m["result"].(map[string]any)
	if !ok {
		t.Fatalf("no result: %v", m)
	}
	c := r["content"].([]any)[0].(map[string]any)
	return c["text"].(string), r["isError"] == true
}

func toolNames(t *testing.T, m map[string]any) []string {
	var out []string
	for _, x := range m["result"].(map[string]any)["tools"].([]any) {
		out = append(out, x.(map[string]any)["name"].(string))
	}
	return out
}

func TestMCPNobodyUntilListed(t *testing.T) {
	_, post := mcpEnv(t)
	if code, _ := post(`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{}}`); code != 403 {
		t.Fatalf("empty list: %d", code)
	}
	_, post = mcpEnv(t, "192.0.2.1 rw", "10.0.0.0/8")
	if code, _ := post(`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{}}`); code != 403 {
		t.Fatalf("not listed: %d", code)
	}
}

func TestMCPReadOnly(t *testing.T) {
	_, post := mcpEnv(t, "127.0.0.0/8")
	code, m := post(`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-03-26","capabilities":{},"clientInfo":{"name":"t","version":"1"}}}`)
	if code != 200 || m["result"].(map[string]any)["protocolVersion"] != "2025-03-26" {
		t.Fatalf("%d %v", code, m)
	}
	if code, _ := post(`{"jsonrpc":"2.0","method":"notifications/initialized"}`); code != 202 {
		t.Fatalf("notification: %d", code)
	}
	_, m = post(`{"jsonrpc":"2.0","id":2,"method":"tools/list"}`)
	names := strings.Join(toolNames(t, m), " ")
	if !strings.Contains(names, "nms_devices") || strings.Contains(names, "set_node_paused") || strings.Contains(names, "schedule_set") || strings.Contains(names, "api_request") || strings.Contains(names, "edit_config") {
		t.Fatalf("read-only tools: %s", names)
	}
	if txt, isErr := toolResult(t, func() map[string]any { _, m := post(mcpCall("list_nodes", `{}`)); return m }()); isErr || !strings.Contains(txt, `"this_node":true`) {
		t.Fatalf("list_nodes: %s", txt)
	}
	requireGateTools(t, post)
	// the device tools reach the device API through the endpoint; this test node runs no poller, which they say plainly
	for _, call := range []string{mcpCall("nms_devices", `{}`), mcpCall("nms_events", `{"range":"1h"}`)} {
		if txt, isErr := toolResult(t, func() map[string]any { _, m := post(call); return m }()); !strings.Contains(txt, "poller is not running") && (isErr || !strings.Contains(txt, `"count"`)) {
			t.Fatalf("%s: %s", call, txt)
		}
	}
	// a write is refused, whatever the client sends
	_, m = post(mcpCall("set_node_paused", `{"node":"this","paused":true}`))
	if m["error"] == nil {
		t.Fatalf("a tool that changes indir is gone, yet it answered: %v", m)
	}
	_, m = post(mcpCall("no_such_tool", `{}`))
	if m["error"] == nil {
		t.Fatalf("unknown tool: %v", m)
	}
}

func TestMCPRefusesBrowsersAndGET(t *testing.T) {
	e, post := mcpEnv(t, "127.0.0.1 rw")
	if code, _ := post(`{"jsonrpc":"2.0","id":1,"method":"ping"}`, "Origin", "https://evil.example"); code != 403 {
		t.Fatalf("foreign origin: %d", code)
	}
	res, err := http.Get(e.ts.URL + "/mcp")
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if res.StatusCode != 405 {
		t.Fatalf("GET: %d", res.StatusCode)
	}
	// a batch
	res, err = http.Post(e.ts.URL+"/mcp", "application/json", bytes.NewBufferString(`[{"jsonrpc":"2.0","id":1,"method":"ping"},{"jsonrpc":"2.0","method":"notifications/initialized"}]`))
	if err != nil {
		t.Fatal(err)
	}
	b, _ := io.ReadAll(res.Body)
	res.Body.Close()
	if res.StatusCode != 200 || !strings.HasPrefix(string(b), "[") || strings.Count(string(b), `"id"`) != 1 {
		t.Fatalf("batch: %d %s", res.StatusCode, b)
	}
}

func TestMCPResultLimitSetting(t *testing.T) {
	e, _ := mcpEnv(t, "127.0.0.1")
	sup := e.ws.Status.Sup()
	if sup.McpResultLimit() != 1<<20 {
		t.Fatalf("default %d", sup.McpResultLimit())
	}
	sup.Mu.Lock()
	sup.Dc.Settings.MCPMaxResultMB = 4
	sup.Mu.Unlock()
	if sup.McpResultLimit() != 4<<20 {
		t.Fatalf("4 MB: %d", sup.McpResultLimit())
	}
	for _, n := range []int{-1, 9} {
		dc := core.NewDaemonConfig()
		dc.Settings.MCPMaxResultMB = n
		if err := dc.Validate(); err == nil {
			t.Errorf("accepted %d MB", n)
		}
	}
	dc := core.NewDaemonConfig()
	dc.Settings.MCPMaxResultMB = 1
	if err := dc.Validate(); err != nil || dc.Settings.MCPMaxResultMB != 0 {
		t.Errorf("1 MB is the default and is not written: %v %d", err, dc.Settings.MCPMaxResultMB)
	}
}

// mcpClusterGone are the tools an MCP caller no longer has: anything about indir's own cluster configuration, alerts, schedules
// or updates, the raw route of the GUI's API, and the flow tools (the collector was removed in v7).  What is left is the device tools, the cluster status (list_nodes, get_topology)
// and the nodes' host statistics (get_host_stats, back in v65).
var mcpClusterGone = []string{"get_gateways", "get_alerts", "get_lldp", "get_schedule", "get_updates", "get_node_status", "get_config", "list_api", "api_get", "get_log", "flow_top", "flow_timeseries", "flow_exporters", "flow_status"}

// requireGateTools checks that the tool list has the device and status tools and none of mcpClusterGone, that each of those
// answers "unknown tool", and that a node cannot be picked.
func requireGateTools(t *testing.T, post func(string, ...string) (int, map[string]any), hdr ...string) {
	t.Helper()
	_, m := post(`{"jsonrpc":"2.0","id":1,"method":"tools/list"}`, hdr...)
	have := toolNames(t, m)
	for _, want := range []string{"list_nodes", "get_topology", "get_host_stats", "nms_devices", "nms_device", "nms_history", "nms_events", "tshoot"} {
		if !core.ContainsStr(have, want) {
			t.Errorf("%s is not offered: %v", want, have)
		}
	}
	for _, gone := range mcpClusterGone {
		if core.ContainsStr(have, gone) {
			t.Errorf("%s is offered", gone)
		}
		if _, m := post(mcpCall(gone, `{}`), hdr...); m["error"] == nil {
			t.Errorf("%s answered: %v", gone, m)
		}
	}
	for _, name := range have {
		if strings.HasPrefix(name, "nms_") || name == "list_nodes" || name == "get_topology" || name == "get_host_stats" || name == "tshoot" {
			continue
		}
		t.Errorf("unexpected tool %s", name)
	}
	for _, name := range []string{"list_nodes", "get_topology", "get_host_stats"} {
		_, m := post(mcpCall(name, `{"node":"other","target":"all"}`), hdr...)
		if txt, isErr := toolResult(t, m); !isErr || !strings.Contains(txt, "no node argument") {
			t.Errorf("%s with a node: %v %s", name, isErr, txt)
		}
	}
}

// A node that is not in a cluster is the primary of a cluster of one: list_nodes must say so, show its pause as
// get_topology does, and give no empty cluster address.
func TestMCPListNodesStandalone(t *testing.T) {
	e, post := mcpEnv(t, "127.0.0.0/8")
	nodes := func() []map[string]any {
		_, m := post(mcpCall("list_nodes", `{}`))
		txt, isErr := toolResult(t, m)
		var out []map[string]any
		if isErr || json.Unmarshal([]byte(txt), &out) != nil || len(out) != 1 {
			t.Fatalf("list_nodes: %v %s", isErr, txt)
		}
		return out
	}
	n := nodes()[0]
	if n["primary"] != true || n["role"] != "primary" || n["this_node"] != true || n["paused"] != false || n["version"] != core.Version() {
		t.Fatalf("standalone node: %v", n)
	}
	if _, has := n["addr"]; has {
		t.Fatalf("a node with no cluster has no cluster address: %v", n)
	}
	sup := e.ws.Status.Sup()
	sup.Mu.Lock()
	sup.Dc.NodePaused = true
	sup.Mu.Unlock()
	if n = nodes()[0]; n["paused"] != true || n["primary"] != true {
		t.Fatalf("paused standalone node: %v", n)
	}
	_, m := post(mcpCall("get_topology", `{}`))
	if txt, _ := toolResult(t, m); !strings.Contains(txt, `"node_paused":true`) || !strings.Contains(txt, `"role":"primary"`) {
		t.Fatalf("get_topology disagrees: %s", txt)
	}
}

// get_host_stats on a node that is not in a cluster: one entry, the node's own reading at the top in the shape netdir's
// director driver reads (now.cpu_pct, load, mem_*, fs), averages and peaks over the range, a bad range refused, and nothing
// before the first sample.
func TestMCPHostStats(t *testing.T) {
	_, post := mcpEnv(t, "127.0.0.0/8")
	call := func(args string) (string, bool) {
		_, m := post(mcpCall("get_host_stats", args))
		return toolResult(t, m)
	}
	if core.Hoststats.LastNow().At == 0 {
		if txt, isErr := call(`{}`); !isErr || !strings.Contains(txt, "no host reading yet") {
			t.Fatalf("before the first sample: %v %s", isErr, txt)
		}
	}
	core.Hoststats.Sample()
	time.Sleep(50 * time.Millisecond)
	core.Hoststats.Sample() // the second sample has a CPU figure
	txt, isErr := call(`{"range":"15m"}`)
	if isErr {
		t.Fatalf("get_host_stats: %s", txt)
	}
	var out struct {
		Range string         `json:"range"`
		Node  string         `json:"node"`
		Now   map[string]any `json:"now"`
		Nodes []struct {
			Name      string         `json:"name"`
			Role      string         `json:"role"`
			ThisNode  bool           `json:"this_node"`
			Reachable bool           `json:"reachable"`
			Now       map[string]any `json:"now"`
			CPUAvg    *float64       `json:"cpu_avg_pct"`
			MemAvg    *float64       `json:"mem_avg_pct"`
			MemPeak   *float64       `json:"mem_peak_pct"`
		} `json:"nodes"`
	}
	if err := json.Unmarshal([]byte(txt), &out); err != nil {
		t.Fatalf("%v: %s", err, txt)
	}
	if out.Range != "15m" || out.Node == "" || len(out.Nodes) != 1 {
		t.Fatalf("answer: %s", txt)
	}
	for _, k := range []string{"cpu_pct", "cores", "load", "mem_total", "mem_used", "mem_pct", "swap_total", "fs", "ifaces"} {
		if _, has := out.Now[k]; !has {
			t.Errorf("now has no %s: %v", k, out.Now)
		}
	}
	if c, _ := out.Now["cpu_pct"].(float64); c < 0 || c > 100 {
		t.Errorf("cpu_pct %v after two samples", out.Now["cpu_pct"])
	}
	if mt, _ := out.Now["mem_total"].(float64); mt <= 0 {
		t.Errorf("mem_total %v", out.Now["mem_total"])
	}
	if _, isList := out.Now["fs"].([]any); !isList {
		t.Errorf("fs is not a list: %v", out.Now["fs"])
	}
	n := out.Nodes[0]
	if !n.ThisNode || !n.Reachable || n.Role != "primary" || n.Name != out.Node || n.Now == nil {
		t.Errorf("node entry: %+v", n)
	}
	if n.MemAvg == nil || n.MemPeak == nil || *n.MemPeak < *n.MemAvg {
		t.Errorf("memory average/peak: %v %v", n.MemAvg, n.MemPeak)
	}
	if txt, isErr := call(`{"range":"2y"}`); !isErr || !strings.Contains(txt, "one of 15m") {
		t.Errorf("a bad range: %v %s", isErr, txt)
	}
	if txt, isErr := call(`{}`); isErr || !strings.Contains(txt, `"range":"1h"`) {
		t.Errorf("the default range: %v %s", isErr, txt)
	}
}
