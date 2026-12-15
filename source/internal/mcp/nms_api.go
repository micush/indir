package mcp

import (
	"encoding/json"
	"fmt"
	"net/url"
	"sort"
	"strings"

	"indir/internal/core"
)

// The network management tools: the devices the cluster polls, one device's state, its history as charts, and the changes found.
// They read the same API as Devices and Monitor ▸ Events (internal/web/nms.go), so every node answers for the whole
// cluster; like every answer of the endpoint they pass through the privacy masking.

var nmsRanges = []string{"15m", "1h", "6h", "1d", "7d", "30d", "90d", "180d", "365d"}

// nmsMaxSnapshotRows: an inventory longer than this loses its backup snapshots in an answer.
const nmsMaxSnapshotRows = 1000

var nmsParts = []string{"interfaces", "health", "neighbors", "peers", "sla", "inventory", "routes", "routing", "l2", "services", "tcp", "wireless", "members", "polling"}

func nmsMCPTools() []mcpTool {
	return []mcpTool{
		{name: "nms_devices", title: "Managed devices", noNode: true,
			desc: "The switches, routers and firewalls the cluster polls: name, platform, address, tags, gateways (sites), status (ok, warn: some reads failed, bad: not answering, none: not polled yet, off, orphan: no node of its site answers), " +
				"detail (why), the node that polls it (poller) and the one that keeps a copy (copy), when it was last polled, CPU and highest memory use in percent, " +
				"and routing sessions up and down (BGP, OSPF, OSPFv3, BFD; down counts only sessions not switched off on the device). Narrow with filter (words that must all appear in the name, platform, address, tags or status) or status.",
			props: []core.McpProp{{Name: "filter", Typ: "string", Desc: "Words, all of which must match (e.g. site=dc1 core)."},
				{Name: "status", Typ: "string", Desc: "Only devices in this state.", Enum: []string{"ok", "warn", "bad", "none", "off", "orphan", "problems"}}},
			run: nmsDevicesRun},
		{name: "nms_device", title: "One device's state", noNode: true,
			desc: "What a device answered at its last poll. Facts (host name, vendor, model, serial, software, uptime) and status always; then the parts asked for (all but routes and routing by default): " +
				"interfaces (state, speed, description, addresses and the traffic now: bits and packets a second, use %, errors and discards a second), health (CPU, memory pools, storage, power supplies, fans, temperatures and other sensors with their state), " +
				"neighbors (LLDP and CDP), peers (BGP, OSPF, OSPFv3 and BFD sessions: state, AS, uptime, accepted prefixes, interface, VRF), sla (the device's own IP SLA / RPM probes: RTT, jitter, loss, MOS), " +
				"inventory (components with serial numbers; a Proxmox Backup Server: its datastores, namespaces, backup groups and snapshots, the snapshots left out past 1000 rows), routes (the routing table, the first `max_routes`), routing (the routing protocols as the device answered them, API platforms only), " +
				"l2 (the MAC table: address, VLAN, port; the ARP and IPv6 neighbor table: IP, MAC, interface; and the VLANs; narrow with `l2_filter`, at most `max_l2` rows of each; SNMP platforms), " +
				"services (the watched services of a Linux or Windows host and whether they run), tcp (the TCP ports the device is tested on: state and connect time), wireless (a controller's access points, clients and switches), members (a cloud organization's devices), " +
				"polling (how the polls go: the reads that failed and why, what each read took, reads the platform has no driver for, how late the poll started). Each part has the time it was read (…_at).",
			props: []core.McpProp{{Name: "device", Typ: "string", Desc: "The device's name (nms_devices lists them).", Required: true},
				{Name: "parts", Typ: "string", Desc: "Comma-separated: " + strings.Join(nmsParts, ", ") + ". Default: interfaces, health, neighbors, peers, sla, inventory."},
				{Name: "interface", Typ: "string", Desc: "Only interfaces whose name contains this (case does not matter)."},
				{Name: "max_routes", Typ: "integer", Desc: "Routes at most (default 200, up to 5000)."},
				{Name: "l2_filter", Typ: "string", Desc: "Part l2: only MAC and ARP rows holding all of these words (a MAC address, an IP address, a port, a VLAN number), case ignored."},
				{Name: "max_l2", Typ: "integer", Desc: "Part l2: MAC rows and ARP rows at most (default 200, up to 5000)."}},
			run: nmsDeviceRun},
		{name: "nms_history", title: "A device's history", noNode: true,
			desc: "A device's figures over a range, from the samples every node kept: kind if (one interface: in/out bits per second, packets per second, errors and discards per second, use %), " +
				"health (cpu and mem percent), sensors (every sensor reading, by name), memory (each memory's use), storage (each file system's use), uptime, probe (one SLA probe: rtt, jitter in ms, loss %, mos), service (one watched service: 1 running, 0 not), port (one TCP port check: connect ms, -1 refused), poll (how each poll went: its time and whether it worked). Points are averaged down to `points` (default 120); null is a gap (not polled, or a counter that went back).",
			props: []core.McpProp{{Name: "device", Typ: "string", Desc: "The device's name.", Required: true},
				{Name: "kind", Typ: "string", Desc: "What to chart.", Enum: []string{"if", "health", "sensors", "memory", "storage", "uptime", "probe", "service", "port", "poll"}, Required: true},
				{Name: "key", Typ: "string", Desc: "The interface's name (kind if), the probe's id (kind probe, e.g. ipsla:10, from nms_device sla), the service's name (kind service) or the port number (kind port)."},
				{Name: "range", Typ: "string", Desc: "Default 1h.", Enum: nmsRanges},
				{Name: "points", Typ: "integer", Desc: "Points at most (50 to 1000, default 120)."}},
			run: nmsHistoryRun},
		{name: "nms_billing", title: "Bills: 95th percentile and data moved", noNode: true,
			desc: "The bills of Configure ▸ Billing for one period: interfaces whose traffic is added up and charged by the 95th percentile of their five-minute averages (or by the data moved). " +
				"Per bill: the period (from, to, open while it runs), how much of it is known (coverage %), the 95th percentile in and out and the billable rate (bits a second), the peak and average, the data moved (bytes), " +
				"the commit or quota, what is over it, the charge (fee plus overage) and each interface's own figures. `ago` 0 is the current period, 1 the one before. Name a bill to get one.",
			props: []core.McpProp{{Name: "bill", Typ: "string", Desc: "A bill's ID (as the first call lists them); empty: every bill."},
				{Name: "ago", Typ: "integer", Desc: "Periods back: 0 (default) is the current one."}},
			run: nmsBillingRun},
		{name: "nms_events", title: "What changed on the devices", noNode: true,
			desc: "The changes the polls found, newest first: devices that stopped or started answering, interfaces up and down, LLDP/CDP neighbors that came or went, BGP/OSPF/BFD sessions down, back or flapping, accepted prefixes that fell, " +
				"power supplies, fans and sensors changing state, SLA probes failing, parts swapped (serial numbers), restarts and software changes. Each has severity (ok, info, warn, bad), the device, the subject and text.",
			props: []core.McpProp{{Name: "device", Typ: "string", Desc: "Only this device."},
				{Name: "range", Typ: "string", Desc: "Default 1d.", Enum: nmsRanges},
				{Name: "problems_only", Typ: "boolean", Desc: "Only warn and bad."},
				{Name: "max", Typ: "integer", Desc: "Events at most (default 200, up to 2000)."}},
			run: nmsEventsRun},
	}
}

// nmsGet reads the NMS API (a test replaces it).
var nmsGet = func(c *mcpCtx, path string) (json.RawMessage, error) { return c.get(path) }

func nmsData(b json.RawMessage) map[string]any {
	var m map[string]any
	_ = json.Unmarshal(b, &m)
	return m
}

func nmsDevicesRun(c *mcpCtx) (any, error) {
	b, err := nmsGet(c, "/api/nms/devices")
	if err != nil {
		return nil, err
	}
	d := nmsData(b)
	nodes, _ := d["nodes"].(map[string]any)
	name := func(id any) string {
		s, _ := id.(string)
		if n, ok := nodes[s].(string); ok && n != "" {
			return n
		}
		return s
	}
	words := strings.Fields(strings.ToLower(c.str("filter")))
	want := c.str("status")
	var out []map[string]any
	rows, _ := d["devices"].([]any)
	for _, x := range rows {
		r, _ := x.(map[string]any)
		sn, _ := r["snap"].(map[string]any)
		st := "none"
		switch {
		case r["disabled"] == true:
			st = "off"
		case (r["poller"] == nil || r["poller"] == "") && r["pending"] != true:
			st = "orphan"
		case sn != nil:
			st, _ = sn["status"].(string)
		}
		row := map[string]any{"name": r["name"], "platform": r["platform"], "address": r["address"], "status": st, "poller": name(r["poller"])}
		for _, k := range []string{"tags", "gateways", "pin"} {
			if v, ok := r[k]; ok {
				row[k] = v
			}
		}
		if v, ok := r["copy"]; ok {
			row["copy"] = name(v)
		}
		if sn != nil {
			row["last_poll"] = sn["at"]
			for _, k := range []string{"detail", "peers_up", "peers_down"} {
				if v, ok := sn[k]; ok {
					row[k] = v
				}
			}
			if res, ok := sn["resources"].(map[string]any); ok {
				if cpu, ok := res["cpu"].(map[string]any); ok {
					row["cpu_pct"] = cpu["now_percent"]
				}
				hi := -1.0
				if mem, ok := res["memory"].([]any); ok {
					for _, m := range mem {
						if mm, ok := m.(map[string]any); ok {
							if v, ok := mm["used_percent"].(float64); ok && v > hi {
								hi = v
							}
						}
					}
				}
				if hi >= 0 {
					row["mem_pct"] = hi
				}
			}
		}
		if want != "" && !(want == st || want == "problems" && (st == "warn" || st == "bad" || st == "orphan" || row["peers_down"] != nil)) {
			continue
		}
		hay := strings.ToLower(fmt.Sprint(row["name"], " ", row["platform"], " ", row["address"], " ", row["tags"], " ", st))
		ok := true
		for _, w := range words {
			if !strings.Contains(hay, w) {
				ok = false
			}
		}
		if ok {
			out = append(out, row)
		}
	}
	return map[string]any{"devices": out, "count": len(out), "poll_s": d["poll_s"], "node_errors": d["node_errors"]}, nil
}

func nmsDeviceRun(c *mcpCtx) (any, error) {
	dev := c.str("device")
	if dev == "" {
		return nil, fmt.Errorf("device is the device's name (nms_devices lists them)")
	}
	parts := map[string]bool{}
	for _, p := range strings.Split(c.str("parts"), ",") {
		if p = strings.TrimSpace(strings.ToLower(p)); p != "" {
			if !core.ContainsStr(nmsParts, p) {
				return nil, fmt.Errorf("parts: %q is not one of %s", p, strings.Join(nmsParts, ", "))
			}
			parts[p] = true
		}
	}
	if len(parts) == 0 {
		for _, p := range nmsParts[:6] {
			parts[p] = true
		}
	}
	b, err := nmsGet(c, "/api/nms/device?name="+url.QueryEscape(dev))
	if err != nil {
		return nil, err
	}
	d := nmsData(b)
	sn, _ := d["snap"].(map[string]any)
	if sn == nil {
		return nil, fmt.Errorf("%s has not been polled (or is not in the inventory): see nms_devices", dev)
	}
	out := map[string]any{"device": dev, "status": sn["status"], "detail": sn["detail"], "polled_at": sn["at"], "poll_ms": sn["duration_ms"], "facts": sn["facts"],
		"poller": d["poller"], "copy": d["copy"], "unsupported": sn["unsupported"], "errors": sn["errors"]}
	if nodes, ok := d["nodes"].(map[string]any); ok {
		for _, k := range []string{"poller", "copy"} {
			if s, _ := out[k].(string); s != "" {
				if n, ok := nodes[s].(string); ok && n != "" {
					out[k] = n
				}
			}
		}
	}
	if parts["interfaces"] {
		rates, _ := d["rates"].(map[string]any)
		filt := strings.ToLower(c.str("interface"))
		var ifs []map[string]any
		ports, _ := sn["ports"].([]any)
		for _, x := range ports {
			p, _ := x.(map[string]any)
			nm, _ := p["name"].(string)
			if filt != "" && !strings.Contains(strings.ToLower(nm), filt) {
				continue
			}
			e := map[string]any{}
			for _, k := range []string{"name", "description", "admin_up", "oper_up", "speed_mbps", "type", "mtu", "mac", "addresses"} {
				if v, ok := p[k]; ok {
					e[k] = v
				}
			}
			if r, ok := rates[nm]; ok {
				e["now"] = r
			}
			ifs = append(ifs, e)
		}
		out["interfaces"], out["interfaces_at"] = ifs, sn["ports_at"]
	}
	pick := func(part, key, at string) {
		if parts[part] {
			out[part], out[part+"_at"] = sn[key], sn[at]
		}
	}
	pick("health", "resources", "resources_at")
	pick("neighbors", "neighbors", "neighbors_at")
	pick("peers", "peers", "peers_at")
	pick("sla", "probes", "probes_at")
	pick("inventory", "inventory", "inventory_at")
	if inv, _ := out["inventory"].([]any); len(inv) > nmsMaxSnapshotRows { // a backup server's list: the tree without its leaves
		kept := make([]any, 0, len(inv))
		for _, x := range inv {
			if m, _ := x.(map[string]any); m["class"] != "Snapshot" {
				kept = append(kept, x)
			}
		}
		if n := len(inv) - len(kept); n > 0 {
			out["inventory"], out["inventory_snapshots_omitted"] = kept, n
		}
	}
	pick("routing", "routing", "routing_at")
	pick("services", "services", "services_at")
	pick("tcp", "port_checks", "port_checks_at")
	pick("wireless", "wireless", "wireless_at")
	pick("members", "members", "members_at")
	if parts["polling"] {
		pl := map[string]any{}
		for _, k := range []string{"errors", "reads", "unsupported", "late_s", "late_own", "routes_err", "l2_err", "ip", "ip_old", "took_over", "duration_ms"} {
			if v, ok := sn[k]; ok {
				pl[k] = v
			}
		}
		out["polling"] = pl
	}
	if parts["routes"] {
		max := c.num("max_routes", 200)
		if max < 1 || max > 5000 {
			max = 200
		}
		rs, _ := sn["routes"].([]any)
		if len(rs) > max {
			rs = rs[:max]
		}
		out["routes"], out["route_count"], out["routes_at"] = rs, sn["route_count"], sn["routes_at"]
	}
	if parts["l2"] {
		out["l2"], out["l2_at"] = nmsL2(sn["l2"], c.str("l2_filter"), c.num("max_l2", 200)), sn["l2_at"]
		if e, ok := sn["l2_err"]; ok {
			out["l2_err"] = e
		}
	}
	return out, nil
}

func nmsBillingRun(c *mcpCtx) (any, error) {
	q := url.Values{}
	if v := c.str("bill"); v != "" {
		q.Set("bill", v)
	}
	if ago := c.num("ago", 0); ago > 0 {
		q.Set("ago", fmt.Sprint(ago))
	}
	b, err := nmsGet(c, "/api/nms/billing?"+q.Encode())
	if err != nil {
		return nil, err
	}
	d := nmsData(b)
	if bills, ok := d["bills"].([]any); ok {
		for _, x := range bills {
			if m, ok := x.(map[string]any); ok {
				delete(m, "chart") // the chart is for the page
			}
		}
	}
	return d, nil
}

// nmsL2 narrows the MAC and ARP tables of a device to the rows that hold every word of the filter, and to max rows each.
func nmsL2(v any, filter string, max int) any {
	l2, ok := v.(map[string]any)
	if !ok {
		return nil
	}
	if max < 1 || max > 5000 {
		max = 200
	}
	words := strings.Fields(strings.ToLower(filter))
	out := map[string]any{}
	for k, x := range l2 {
		out[k] = x
	}
	for _, k := range []string{"macs", "arp"} {
		rows, _ := l2[k].([]any)
		var keep []any
		for _, r := range rows {
			if len(keep) >= max {
				break
			}
			b, _ := json.Marshal(r)
			low := strings.ToLower(string(b))
			all := true
			for _, w := range words {
				if !strings.Contains(low, w) {
					all = false
					break
				}
			}
			if all {
				keep = append(keep, r)
			}
		}
		if rows != nil {
			out[k] = keep
		}
	}
	return out
}

func nmsHistoryRun(c *mcpCtx) (any, error) {
	q := url.Values{}
	q.Set("device", c.str("device"))
	q.Set("kind", c.str("kind"))
	if k := c.str("key"); k != "" {
		q.Set("key", k)
	}
	rg := c.str("range")
	if rg == "" {
		rg = "1h"
	}
	q.Set("range", rg)
	pts := c.num("points", 120)
	if pts < 50 || pts > 1000 {
		pts = 120
	}
	q.Set("points", fmt.Sprint(pts))
	b, err := nmsGet(c, "/api/nms/series?"+q.Encode())
	if err != nil {
		return nil, err
	}
	d := nmsData(b)
	ser, _ := d["series"].(map[string]any)
	// rows are easier to read than parallel arrays: one object a point
	ts, _ := ser["t"].([]any)
	vals, _ := ser["values"].(map[string]any)
	keys := make([]string, 0, len(vals))
	for k := range vals {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	points := make([]map[string]any, len(ts))
	for i, t := range ts {
		p := map[string]any{"t": t}
		for _, k := range keys {
			if a, ok := vals[k].([]any); ok && i < len(a) {
				p[k] = a[i]
			}
		}
		points[i] = p
	}
	return map[string]any{"device": c.str("device"), "kind": c.str("kind"), "key": c.str("key"), "range": rg, "from": d["from"], "to": d["to"], "step_s": ser["step"],
		"points": points, "node_errors": d["node_errors"]}, nil
}

func nmsEventsRun(c *mcpCtx) (any, error) {
	q := url.Values{}
	rg := c.str("range")
	if rg == "" {
		rg = "1d"
	}
	q.Set("range", rg)
	if d := c.str("device"); d != "" {
		q.Set("device", d)
	}
	max := c.num("max", 200)
	if max < 1 || max > 2000 {
		max = 200
	}
	q.Set("max", fmt.Sprint(max*4)) // problems_only filters afterwards
	b, err := nmsGet(c, "/api/nms/events?"+q.Encode())
	if err != nil {
		return nil, err
	}
	d := nmsData(b)
	evs, _ := d["events"].([]any)
	prob := c.str("problems_only") == "true"
	var out []any
	for _, x := range evs {
		e, _ := x.(map[string]any)
		if prob && e["severity"] != "warn" && e["severity"] != "bad" {
			continue
		}
		if len(out) < max {
			out = append(out, e)
		}
	}
	return map[string]any{"range": rg, "events": out, "count": len(out), "node_errors": d["node_errors"]}, nil
}
