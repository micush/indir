package mcp

import (
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"sort"
	"strings"
	"sync"
	"time"

	"indir/internal/core"
)

// The tools that put one question to the whole fleet, and the rest of what the GUI's Monitor pages show: the global search, the
// Dashboard, the alerts, and a device's configurations, logs and flows.  They read the same API as the pages do (so every node answers
// for the whole cluster, and a read-only caller sees what a read-only account sees).

var nmsFleetWhat = []string{"interfaces", "neighbors", "peers", "inventory", "macs", "arp", "vlans", "routes", "probes", "health", "sensors", "services", "tcp", "wireless", "errors", "subnets"}

func nmsFleetTools() []mcpTool {
	return []mcpTool{
		{name: "nms_search", title: "Search everything the cluster knows", noNode: true,
			desc: "The GUI's global search, over every device of the cluster at once: type an IP address, a prefix, an AS number (AS65001), a MAC address, a serial number, a name, a VLAN or any word. " +
				"It finds devices, interfaces (names, descriptions, addresses), routing sessions, LLDP/CDP neighbors, routes (an address finds the routes that hold it), MAC and ARP entries, VLANs, inventory (serials, models), SLA probes, settings, nodes and recent events. " +
				"Each hit has a kind, the device, the tab of its page, a title, the line it was found in and a score; the best come first (at most 200). To list everything of one kind with a filter instead, use nms_fleet.",
			props: []core.McpProp{{Name: "q", Typ: "string", Desc: "What to look for.", Required: true}},
			run:   nmsSearchRun},
		{name: "nms_fleet", title: "One question to every device", noNode: true,
			desc: "List one kind of thing across the whole fleet, with filters: the rows of that kind from every device, each with its device. what: " + strings.Join(nmsFleetWhat, ", ") + ". " +
				"interfaces (state, speed, description, addresses, error and discard counters; state=down is up on the device's side and down on the wire, admin_down is switched off), neighbors (LLDP/CDP: local port, remote name, port, address), " +
				"peers (BGP/OSPF/OSPFv3/BFD sessions; state=down is not up and not switched off), inventory (components, models, serial numbers, software), macs and arp (where a MAC or IP is: pass it as filter), vlans, " +
				"routes (filter an address for the routes that hold it, a prefix for those that overlap it), probes (SLA: state=failing), health (CPU, memory and storage per device; min_percent keeps the devices at or above it), " +
				"sensors (power supplies, fans, temperatures; state=bad), services (Linux and Windows services; state=stopped), tcp (the TCP port checks; state=failing), wireless (access points and clients), " +
				"errors (the reads that failed at the last poll of each device, and why), subnets (each addressed interface with its subnet: prefix, address, interface, state; loopback and link-local left out). `filter`: words that must all be in the row (case ignored). `devices`: words that must all be in the device's name, vendor, model or address. " +
				"The answer has rows, count (before the cut), truncated, the number of devices looked at, and partial (devices whose copy here lacks its long tables).",
			props: []core.McpProp{{Name: "what", Typ: "string", Desc: "The kind of row.", Enum: nmsFleetWhat, Required: true},
				{Name: "filter", Typ: "string", Desc: "Words that must all appear in the row (e.g. a MAC, an IP, a description, a VLAN)."},
				{Name: "devices", Typ: "string", Desc: "Only devices whose name, vendor, model or address holds all of these words."},
				{Name: "state", Typ: "string", Desc: "Only rows in this state (interfaces: up, down, admin_down; peers: up, down, admin_down; probes and tcp: ok, failing; services: running, stopped; sensors: ok, bad; else the row's own state word)."},
				{Name: "min_percent", Typ: "number", Desc: "health: only devices whose CPU, memory or storage use is at or above this percent."},
				{Name: "max", Typ: "integer", Desc: "Rows at most (default 500, up to 5000)."}},
			run: nmsFleetRun},
		{name: "nms_dashboard", title: "The cluster at a glance", noNode: true,
			desc: "The Dashboard page: how many devices are in each state, how many interfaces are up, down and switched off, the throughput now, routing sessions up and down, SLA probes and sensors failing, devices by vendor and platform, " +
				"the busiest interfaces, the events of the last hours, and the latest events. with_devices adds one row per device (state, CPU, memory, traffic now, interfaces up and down, uptime, hottest sensor, the node that polls it).",
			props: []core.McpProp{{Name: "with_devices", Typ: "boolean", Desc: "Add the row of every device."}},
			run:   nmsDashboardRun},
		{name: "nms_alerts", title: "Alerts of the whole cluster", noNode: true,
			desc: "The Alerts page. Every node keeps the alerts about itself and the devices it polls, so this asks every node and joins the answers, as the page does (a node that does not answer is named in nodes_down, and its alerts are missing). " +
				"summary: the open alerts by severity (critical, warning, info) as need_attention (open, not acknowledged, not silenced), acknowledged and silenced, and by node. alerts: each with id, rule, title, subject (the device or thing), node, severity, message, opened, count, acked, silenced_until, and when closed, closed and the resolution; open ones first, critical first. " +
				"By default only the open alerts; closed=true adds the ones that have closed. Narrow with severity, rule, node and filter (words in the alert). Alerts are acknowledged, silenced and resolved in the GUI.",
			props: []core.McpProp{{Name: "severity", Typ: "string", Desc: "Only this severity.", Enum: []string{"critical", "warning", "info"}},
				{Name: "rule", Typ: "string", Desc: "Only this rule (as in the alerts' rule field)."}, {Name: "node", Typ: "string", Desc: "Only the alerts a node raised (its host name)."},
				{Name: "filter", Typ: "string", Desc: "Words that must all be in the alert (a device name, a word of the message)."},
				{Name: "closed", Typ: "boolean", Desc: "Include the alerts that have closed (default: only open ones)."},
				{Name: "max", Typ: "integer", Desc: "Alerts at most (default 300, up to 2000)."}},
			run: nmsAlertsRun},
		{name: "nms_configs", title: "A device's configuration backups", noNode: true,
			desc: "The configurations the ConfigDirector clusters of the inventory keep of a device (not for a read-only caller). action list: the versions of the device (backup, collector, when, size). " +
				"action diff: what changed between two versions (collector, backup, from, to as list gave them; context lines, default 3). action text: one version's text, a part at a time (collector, backup, version; offset is next_offset of the part before).",
			props: []core.McpProp{{Name: "device", Typ: "string", Desc: "The device (action list)."},
				{Name: "action", Typ: "string", Desc: "What to do.", Enum: []string{"list", "diff", "text"}, Required: true},
				{Name: "collector", Typ: "string", Desc: "diff and text: the collector, as list gave it."}, {Name: "backup", Typ: "string", Desc: "diff and text: the backup, as list gave it."},
				{Name: "from", Typ: "string", Desc: "diff: the older version."}, {Name: "to", Typ: "string", Desc: "diff: the newer version."}, {Name: "version", Typ: "string", Desc: "text: the version."},
				{Name: "context", Typ: "integer", Desc: "diff: lines of context (default 3)."}, {Name: "offset", Typ: "integer", Desc: "text: where to go on from."}},
			run: nmsConfigsRun},
		{name: "nms_logs", title: "Logs of a device or of every device", noNode: true,
			desc: "What the LogDirector clusters of the inventory received (syslog): time, severity, device, host, program, message. With device: that device's. Without: every device's, merged, each message naming its device where the sender is one (one call for the fleet). Narrow with q (words), severity, host and program; a wide range needs severity or q to be useful (at most 1000 messages).",
			props: []core.McpProp{{Name: "device", Typ: "string", Desc: "The device (none: every device)."}, {Name: "range", Typ: "string", Desc: "Default 1h.", Enum: nmsRanges},
				{Name: "q", Typ: "string", Desc: "Words."}, {Name: "severity", Typ: "string", Desc: "Severity name or number."}, {Name: "host", Typ: "string", Desc: "Host name."},
				{Name: "program", Typ: "string", Desc: "Program or tag."}, {Name: "limit", Typ: "integer", Desc: "Lines at most."}},
			run: nmsLogsRun},
		{name: "nms_flows", title: "A device's traffic flows", noNode: true,
			desc:  "The FlowDirector report of a device over a range, as the device's Flows tab shows it: the top talkers, applications and conversations of the flows the clusters of the inventory received from it.",
			props: []core.McpProp{{Name: "device", Typ: "string", Desc: "The device.", Required: true}, {Name: "range", Typ: "string", Desc: "Default 1h.", Enum: nmsRanges}},
			run:   nmsFlowsRun},
	}
}

func nmsSearchRun(c *mcpCtx) (any, error) {
	q := c.str("q")
	if q == "" {
		return nil, fmt.Errorf("q is what to look for")
	}
	b, err := nmsGet(c, "/api/search?q="+url.QueryEscape(q))
	if err != nil {
		return nil, err
	}
	return nmsData(b), nil
}

func nmsFleetRun(c *mcpCtx) (any, error) {
	what := strings.ToLower(c.str("what"))
	if !core.ContainsStr(nmsFleetWhat, what) {
		return nil, fmt.Errorf("what is one of %s", strings.Join(nmsFleetWhat, ", "))
	}
	v := url.Values{"what": {what}}
	for k, a := range map[string]string{"q": "filter", "device": "devices", "state": "state", "min": "min_percent", "max": "max"} {
		if s := c.str(a); s != "" {
			v.Set(k, s)
		}
	}
	b, err := nmsGet(c, "/api/nms/fleet?"+v.Encode())
	if err != nil {
		return nil, err
	}
	return nmsData(b), nil
}

func nmsDashboardRun(c *mcpCtx) (any, error) {
	b, err := nmsGet(c, "/api/nms/dashboard")
	if err != nil {
		return nil, err
	}
	d := nmsData(b)
	delete(d, "series") // the chart is for the page
	if c.str("with_devices") != "true" {
		delete(d, "devices")
	}
	return d, nil
}

func nmsConfigsRun(c *mcpCtx) (any, error) {
	v := url.Values{}
	var path string
	switch c.str("action") {
	case "list":
		if c.str("device") == "" {
			return nil, fmt.Errorf("device is the device's name")
		}
		v.Set("device", c.str("device"))
		path = "/api/nms/configs"
	case "diff":
		for _, k := range []string{"collector", "backup", "from", "to", "context"} {
			if s := c.str(k); s != "" {
				v.Set(k, s)
			}
		}
		path = "/api/nms/configs/diff"
	case "text":
		for _, k := range []string{"collector", "backup", "version", "offset"} {
			if s := c.str(k); s != "" {
				v.Set(k, s)
			}
		}
		path = "/api/nms/configs/text"
	default:
		return nil, fmt.Errorf("action is list, diff or text")
	}
	b, err := nmsGet(c, path+"?"+v.Encode())
	if err != nil {
		return nil, err
	}
	return nmsData(b), nil
}

func nmsRange(c *mcpCtx) string {
	if r := c.str("range"); r != "" {
		return r
	}
	return "1h"
}

func nmsLogsRun(c *mcpCtx) (any, error) {
	v := url.Values{"device": {c.str("device")}, "range": {nmsRange(c)}}
	for _, k := range []string{"q", "severity", "host", "program", "limit"} {
		if s := c.str(k); s != "" {
			v.Set(k, s)
		}
	}
	if c.str("device") == "" {
		v.Del("device")
	}
	b, err := nmsGet(c, "/api/nms/logs?"+v.Encode())
	if err != nil {
		return nil, err
	}
	if c.str("device") != "" {
		return nmsData(b), nil
	}
	return nmsFleetLogs(nmsData(b)), nil
}

// nmsFleetLogs is every device's logs in the shape a model reads: the counts, then the messages newest first.
func nmsFleetLogs(d map[string]any) map[string]any {
	out := map[string]any{}
	if n, _ := d["none"].(string); n != "" {
		out["none"] = n
		return out
	}
	for _, x := range asList(d["parts"]) {
		p, _ := x.(map[string]any)
		if p == nil {
			continue
		}
		if e, _ := p["error"].(string); e != "" {
			out["errors"] = e
		}
		data, _ := p["data"].(map[string]any)
		if data == nil {
			continue
		}
		out["from_collectors"] = p["collector"]
		if st, _ := data["stats"].(map[string]any); st != nil {
			out["total"], out["by_severity"], out["top_programs"] = st["total"], st["by_severity"], st["top_programs"]
		}
		if m, _ := data["messages"].(map[string]any); m != nil {
			msgs := asList(m["messages"])
			for i, j := 0, len(msgs)-1; i < j; i, j = i+1, j-1 { // newest first
				msgs[i], msgs[j] = msgs[j], msgs[i]
			}
			out["messages"], out["returned"], out["truncated"] = msgs, len(msgs), m["truncated"]
		}
	}
	return out
}

func nmsFlowsRun(c *mcpCtx) (any, error) {
	b, err := nmsGet(c, "/api/nms/flows?"+url.Values{"device": {c.str("device")}, "range": {nmsRange(c)}}.Encode())
	if err != nil {
		return nil, err
	}
	return nmsData(b), nil
}

// alertPeers are the nodes to ask; a test replaces it.
var alertPeers = func(c *mcpCtx) []core.PeerView { return c.peers() }

// alertsOf is one node's Alerts answer ("" is this node); a test replaces it.
var alertsOf = func(c *mcpCtx, node string) (json.RawMessage, error) { return c.call("GET", "/api/alerts", nil, node) }

func nmsAlertsRun(c *mcpCtx) (any, error) {
	peers := alertPeers(c)
	type got struct {
		name string
		v    map[string]any
		err  error
	}
	res := make([]got, len(peers))
	var wg sync.WaitGroup
	for i, p := range peers {
		wg.Add(1)
		go func(i int, p core.PeerView) {
			defer wg.Done()
			node := p.Addr
			if p.Self {
				node = ""
			}
			cc := *c
			ctx, cancel := context.WithTimeout(c.ctx, 8*time.Second)
			defer cancel()
			cc.ctx = ctx
			b, err := alertsOf(&cc, node)
			res[i] = got{name: core.FirstNonEmpty(p.Hostname, p.Addr), err: err}
			if err == nil {
				res[i].v = nmsData(b)
			}
		}(i, p)
	}
	wg.Wait()
	words := strings.Fields(strings.ToLower(c.str("filter")))
	sev, rule, node := c.str("severity"), c.str("rule"), strings.ToLower(c.str("node"))
	withClosed := c.str("closed") == "true"
	max := c.num("max", 300)
	if max < 1 || max > 2000 {
		max = 300
	}
	var all []map[string]any
	var silences []any
	var down []map[string]any
	sum := map[string]map[string]int{}
	byNode := map[string]int{}
	var now float64
	for _, g := range res {
		if g.err != nil || g.v == nil {
			msg := "no answer"
			if g.err != nil {
				msg = g.err.Error()
			}
			down = append(down, map[string]any{"node": g.name, "error": msg})
			continue
		}
		if n, ok := g.v["now"].(float64); ok && n > now {
			now = n
		}
		for _, x := range asList(g.v["alerts"]) {
			a, _ := x.(map[string]any)
			if a == nil {
				continue
			}
			if a["node"] == nil || a["node"] == "" {
				a["node"] = g.name
			}
			all = append(all, a)
		}
		silences = append(silences, asList(g.v["silences"])...)
	}
	var out []map[string]any
	for _, a := range all {
		closed, _ := a["closed"].(float64)
		if closed > 0 && !withClosed {
			continue
		}
		if sev != "" && a["severity"] != sev || rule != "" && a["rule"] != rule || node != "" && strings.ToLower(fmt.Sprint(a["node"])) != node {
			continue
		}
		if len(words) > 0 {
			b, _ := json.Marshal(a)
			low := strings.ToLower(string(b))
			ok := true
			for _, w := range words {
				ok = ok && strings.Contains(low, w)
			}
			if !ok {
				continue
			}
		}
		if closed == 0 {
			sv, _ := a["severity"].(string)
			if sum[sv] == nil {
				sum[sv] = map[string]int{}
			}
			silenced, _ := a["silenced_until"].(float64)
			acked, _ := a["acked"].(bool)
			switch {
			case silenced > now:
				sum[sv]["silenced"]++
			case acked:
				sum[sv]["acknowledged"]++
			default:
				sum[sv]["need_attention"]++
			}
			byNode[fmt.Sprint(a["node"])]++
		}
		out = append(out, a)
	}
	rank := map[string]int{"critical": 0, "warning": 1, "info": 2}
	sort.SliceStable(out, func(i, j int) bool {
		ci, _ := out[i]["closed"].(float64)
		cj, _ := out[j]["closed"].(float64)
		if (ci > 0) != (cj > 0) {
			return ci == 0
		}
		ri, ok := rank[fmt.Sprint(out[i]["severity"])]
		if !ok {
			ri = 3
		}
		rj, ok := rank[fmt.Sprint(out[j]["severity"])]
		if !ok {
			rj = 3
		}
		if ri != rj {
			return ri < rj
		}
		oi, _ := out[i]["opened"].(float64)
		oj, _ := out[j]["opened"].(float64)
		return oi > oj
	})
	total := len(out)
	if len(out) > max {
		out = out[:max]
	}
	res2 := map[string]any{"summary": map[string]any{"by_severity": sum, "by_node": byNode}, "alerts": out, "count": total, "truncated": total > len(out), "silences": silences, "nodes_asked": len(peers)}
	if len(down) > 0 {
		res2["nodes_down"] = down
	}
	return res2, nil
}

func asList(v any) []any {
	l, _ := v.([]any)
	return l
}
