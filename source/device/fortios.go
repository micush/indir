package device

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"sort"
	"strings"
	"sync"
	"time"
)

// Fortinet FortiGate (FortiOS 6.4 and later) over its REST API, /api/v2/monitor/... and /api/v2/cmdb/..., with an API
// token (System ▸ Administrators ▸ Create New ▸ REST API Admin) sent as "Authorization: Bearer TOKEN".  A read-only
// admin profile is enough for everything here.  The option "vdom" picks the VDOM (default: the token's own).
//
// FortiOS's REST API runs no CLI commands, so Show answers ErrUnsupported.

func init() { Register("fortios", newFortiOS) }

type fortios struct {
	d    Device
	api  *apiClient
	vdom string // the option: one VDOM, or "" / "all" for every VDOM the token can read

	mu    sync.Mutex
	vdoms []string
	vdAt  time.Time
}

func newFortiOS(d Device, c Credential) (Driver, error) {
	if c.Token == "" {
		return nil, fmt.Errorf("device %s: FortiOS needs an API token (a REST API admin)", d.Name)
	}
	api, err := newAPIClient(d, 443)
	if err != nil {
		return nil, err
	}
	api.hdr.Set("Authorization", "Bearer "+c.Token)
	return &fortios{d: d, api: api, vdom: d.Options["vdom"]}, nil
}

// path adds the VDOM, when one is set, to a request.
func (f *fortios) path(p string) string {
	if f.vdom == "" {
		return p
	}
	sep := "?"
	if strings.Contains(p, "?") {
		sep = "&"
	}
	return p + sep + "vdom=" + url.QueryEscape(f.vdom)
}

// answer is FortiOS's envelope around every answer.
type fortiAnswer struct {
	Status  string `json:"status"`
	Serial  string `json:"serial"`
	Version string `json:"version"`
	Build   int64  `json:"build"`
	Results any    `json:"results"`
}

func (f *fortios) get(ctx context.Context, p string) (fortiAnswer, error) {
	var a fortiAnswer
	if err := f.api.getJSON(ctx, f.path(p), &a); err != nil {
		return a, err
	}
	if a.Status != "" && a.Status != "success" {
		return a, fmt.Errorf("GET %s: FortiOS answered status %q", p, a.Status)
	}
	return a, nil
}

func (f *fortios) Facts(ctx context.Context) (Facts, error) {
	a, err := f.get(ctx, "/api/v2/monitor/system/status")
	if err != nil {
		return Facts{}, err
	}
	r, _ := a.Results.(map[string]any)
	out := Facts{Vendor: "Fortinet", Hostname: str(r["hostname"]), Serial: a.Serial, OSVersion: strings.TrimPrefix(a.Version, "v")}
	out.Model = firstOf(str(r["model"]), strings.TrimSpace(str(r["model_name"])+" "+str(r["model_number"])))
	if a.Build > 0 && out.OSVersion != "" {
		out.OSVersion += fmt.Sprintf(" build %d", a.Build)
	}
	// uptime: the time of the last reboot, in ms, as the web UI reads it; left out if this release does not answer it
	if s, err := f.get(ctx, "/api/v2/monitor/web-ui/state"); err == nil {
		if m, ok := s.Results.(map[string]any); ok {
			if rb := num(m["utc_last_reboot"]); rb > 0 {
				out.UptimeS = nowUnix() - rb/1000
			}
		}
	}
	return out, nil
}

func (f *fortios) interfacesIn(ctx context.Context) ([]Interface, error) {
	mon, err := f.get(ctx, "/api/v2/monitor/system/interface?include_vlan=true&include_aggregate=true")
	if err != nil {
		return nil, err
	}
	// the description and the admin status are configuration, not state: from cmdb
	conf := map[string]map[string]any{}
	if c, err := f.get(ctx, "/api/v2/cmdb/system/interface?format=name|description|status|alias"); err == nil {
		for _, r := range rows(c.Results) {
			conf[str(r["name"])] = r
		}
	}
	return fortiInterfaces(mon.Results, conf), nil
}

// fortiInterfaces makes the interfaces of the monitor's answer and the cmdb rows by name, so Ports, which reads both anyway,
// does not read them a second time through Interfaces.
func fortiInterfaces(mon any, conf map[string]map[string]any) []Interface {
	var list []map[string]any
	switch t := mon.(type) {
	case map[string]any: // keyed by name
		for k, v := range t {
			if m, ok := v.(map[string]any); ok {
				if str(m["name"]) == "" {
					m["name"] = k
				}
				list = append(list, m)
			}
		}
	default:
		list = rows(t)
	}
	out := make([]Interface, 0, len(list))
	for _, r := range list {
		i := Interface{Name: str(r["name"]), MAC: str(r["mac"])}
		if l, ok := r["link"].(bool); ok {
			i.OperUp = boolp(l)
		}
		if sp := num(r["speed"]); sp > 0 { // Mbit/s
			i.SpeedMbps = sp
		}
		if ip := str(r["ip"]); ip != "" && ip != "0.0.0.0" {
			if m := num(r["mask"]); m > 0 {
				ip += fmt.Sprintf("/%d", m)
			}
			i.Addresses = []string{ip}
		}
		if c := conf[i.Name]; c != nil {
			i.Addresses = fortiMoreAddrs(i.Addresses, c)
			i.Description = firstOf(str(c["description"]), str(c["alias"]))
			if s := str(c["status"]); s != "" {
				i.AdminUp = boolp(s == "up")
			}
		} else {
			i.Description = str(r["alias"])
		}
		out = append(out, i)
	}
	sort.Slice(out, func(a, b int) bool { return out[a].Name < out[b].Name })
	return out
}

// monitorRows reads a monitor or cmdb endpoint's results as a list, whatever shape it answers (a list, or a map by name).
func (f *fortios) results(ctx context.Context, p string) (any, error) {
	a, err := f.get(ctx, p)
	if err != nil {
		return nil, err
	}
	return a.Results, nil
}

// Ports are the monitor row of each interface (rx/tx bytes, packets, errors, link, speed, duplex, ...) with the interface's
// whole configuration from cmdb as its properties.
func (f *fortios) portsIn(ctx context.Context) ([]Port, error) {
	mon, err := f.results(ctx, "/api/v2/monitor/system/interface?include_vlan=true&include_aggregate=true")
	if err != nil {
		return nil, err
	}
	var list []map[string]any
	if m, ok := mon.(map[string]any); ok {
		for k, v := range m {
			if r, ok := v.(map[string]any); ok {
				if str(r["name"]) == "" {
					r["name"] = k
				}
				list = append(list, r)
			}
		}
	} else {
		list = rows(mon)
	}
	monBy := map[string]map[string]any{}
	for _, r := range list {
		monBy[str(r["name"])] = r
	}
	conf := map[string]map[string]any{}
	if c, err := f.results(ctx, "/api/v2/cmdb/system/interface"); err == nil {
		for _, r := range rows(c) {
			conf[str(r["name"])] = r
		}
	}
	ifs := fortiInterfaces(mon, conf) // the same two answers: no second read of either
	out := make([]Port, 0, len(ifs))
	for _, i := range ifs {
		p := Port{Interface: i}
		props := map[string]any{}
		if c := conf[i.Name]; c != nil {
			for k, v := range redactMap(c) {
				props[k] = v
			}
			p.Type, p.MTU = str(c["type"]), num(c["mtu"])
		}
		if m := monBy[i.Name]; m != nil {
			p.Counters = countersOf(redactMap(m))
			p.Duplex = str(m["duplex"])
			props["monitor"] = redactMap(m)
		}
		p.Properties = props
		out = append(out, p)
	}
	return out, nil
}

// Routes is the IPv4 and IPv6 routing table (the monitor lists the connected, static and learned routes with their type).
func (f *fortios) routesIn(ctx context.Context) ([]Route, error) {
	var out []Route
	for _, p := range []string{"/api/v2/monitor/router/ipv4", "/api/v2/monitor/router/ipv6"} {
		v, err := f.results(ctx, p)
		if err != nil {
			if _, ok := err.(*statusError); ok && len(out) > 0 {
				continue // IPv6 routing not offered: the IPv4 table stands
			}
			return nil, err
		}
		for _, r := range rows(v) {
			ip := firstOf(str(r["ip_mask"]), str(r["subnet"]), str(r["prefix"]))
			out = append(out, Route{Protocol: str(r["type"]), Prefix: ip, NextHop: str(r["gateway"]), Interface: str(r["interface"]),
				Metric: num(r["metric"]), Distance: num(r["distance"]), VRF: str(r["vrf"]), Raw: redactMap(r)})
		}
	}
	return out, nil
}

// Routing: the live state of OSPF and BGP from the monitor, and the configuration of every routing protocol from cmdb.
func (f *fortios) routingIn(ctx context.Context) (Routing, error) {
	return gather([]part{
		{"statistics", "/api/v2/monitor/router/statistics"},
		{"ospf_neighbors", "/api/v2/monitor/router/ospf/neighbors"},
		{"ospf6_neighbors", "/api/v2/monitor/router/ospf6/neighbors"},
		{"bgp_neighbors", "/api/v2/monitor/router/bgp/neighbors"},
		{"bgp_neighbors_ipv6", "/api/v2/monitor/router/bgp/neighbors6"},
		{"bgp_paths", "/api/v2/monitor/router/bgp/paths"},
		{"bgp_paths_ipv6", "/api/v2/monitor/router/bgp/paths6"},
		{"policy_routes", "/api/v2/monitor/router/policy"},
		{"config_static", "/api/v2/cmdb/router/static"},
		{"config_static6", "/api/v2/cmdb/router/static6"},
		{"config_ospf", "/api/v2/cmdb/router/ospf"},
		{"config_ospf6", "/api/v2/cmdb/router/ospf6"},
		{"config_bgp", "/api/v2/cmdb/router/bgp"},
		{"config_rip", "/api/v2/cmdb/router/rip"},
		{"config_ripng", "/api/v2/cmdb/router/ripng"},
		{"config_isis", "/api/v2/cmdb/router/isis"},
		{"config_bfd", "/api/v2/cmdb/router/bfd"},
		{"config_policy", "/api/v2/cmdb/router/policy"},
		{"config_route_map", "/api/v2/cmdb/router/route-map"},
		{"config_prefix_list", "/api/v2/cmdb/router/prefix-list"},
		{"config_access_list", "/api/v2/cmdb/router/access-list"},
	}, func(p string) (any, error) { return f.results(ctx, p) })
}

// Firewall: the policies with their hit counters, bytes, packets, last use and sessions (monitor), and the rules and objects
// they use (cmdb): policies, addresses and groups, services, virtual IPs, IP pools, NAT, shapers, local-in and DoS policies.
func (f *fortios) firewallIn(ctx context.Context) (Firewall, error) {
	return gather([]part{
		{"policy_stats", "/api/v2/monitor/firewall/policy"},
		{"policy6_stats", "/api/v2/monitor/firewall/policy6"},
		{"proxy_policy_stats", "/api/v2/monitor/firewall/proxy-policy"},
		{"local_in_stats", "/api/v2/monitor/firewall/local-in"},
		{"shaper_stats", "/api/v2/monitor/firewall/shaper"},
		{"session_summary", "/api/v2/monitor/firewall/session/summary"},
		{"policies", "/api/v2/cmdb/firewall/policy"},
		{"policies6", "/api/v2/cmdb/firewall/policy6"},
		{"local_in_policies", "/api/v2/cmdb/firewall/local-in-policy"},
		{"dos_policies", "/api/v2/cmdb/firewall/DoS-policy"},
		{"central_snat", "/api/v2/cmdb/firewall/central-snat-map"},
		{"addresses", "/api/v2/cmdb/firewall/address"},
		{"address_groups", "/api/v2/cmdb/firewall/addrgrp"},
		{"services", "/api/v2/cmdb/firewall.service/custom"},
		{"service_groups", "/api/v2/cmdb/firewall.service/group"},
		{"virtual_ips", "/api/v2/cmdb/firewall/vip"},
		{"ip_pools", "/api/v2/cmdb/firewall/ippool"},
		{"traffic_shapers", "/api/v2/cmdb/firewall.shaper/traffic-shaper"},
		{"shaping_policies", "/api/v2/cmdb/firewall/shaping-policy"},
	}, func(p string) (any, error) { return f.results(ctx, p) })
}

// Resources: the resource usage (CPU, memory, disk and session percentages, with their history) and the hardware sensors.
func (f *fortios) Resources(ctx context.Context) (Resources, error) {
	d, err := gather([]part{
		{"resource_usage", "/api/v2/monitor/system/resource/usage"},
		{"performance", "/api/v2/monitor/system/performance/status"},
		{"sensors", "/api/v2/monitor/system/sensor-info"},
	}, func(p string) (any, error) { return f.results(ctx, p) })
	out := Resources{Details: d}
	if err != nil {
		return out, err
	}
	// each resource is a list of {current, historical}, or a bare number on some releases
	cur := func(v any) (float64, bool) {
		if l, ok := v.([]any); ok && len(l) > 0 {
			v = l[0]
		}
		if m, ok := v.(map[string]any); ok {
			c, has := m["current"]
			return flt(c), has
		}
		if v == nil {
			return 0, false
		}
		return flt(v), true
	}
	if u, ok := d.Protocols["resource_usage"].(map[string]any); ok {
		if c, ok := cur(u["cpu"]); ok {
			out.CPU = &CPU{Now: c}
		}
		if c, ok := cur(u["mem"]); ok {
			out.Memory = []Memory{{Name: "memory", UsedPercent: c}}
		}
		if c, ok := cur(u["disk"]); ok {
			out.Storage = []Storage{{Name: "disk", UsedPercent: c}}
		}
	}
	// monitor/system/resource/usage gives a CPU figure that runs far below what the GUI and SNMP show (56% against 96% on a FG100F
	// with every core 3-5% idle), so the load is 100 minus the idle of monitor/system/performance/status, the counters `get system
	// performance status` and the GUI read.  resource/usage stays the answer where a release has no performance/status.
	if c, ok := fortiBusy(d.Protocols["performance"]); ok {
		if out.CPU == nil {
			out.CPU = &CPU{}
		}
		out.CPU.Now = c
	}
	for _, r := range rows(d.Protocols["sensors"]) {
		name := str(r["name"])
		s := Sensor{Name: name, State: firstOf(str(r["status"]), str(r["alarm"]), str(r["state"])), Units: firstOf(str(r["unit"]), str(r["units"])), Raw: r}
		s.Kind = sensorKind(name+" "+str(r["type"]), s.Units)
		if v, ok := r["value"]; ok {
			s.Reading = new(float64)
			*s.Reading = flt(v)
		}
		out.Sensors = append(out.Sensors, s)
	}
	return out, nil
}

// VLANs are the VLAN interfaces (their ID, name, parent interface and status).
func (f *fortios) vlansIn(ctx context.Context) ([]VLAN, error) {
	v, err := f.results(ctx, "/api/v2/cmdb/system/interface")
	if err != nil {
		return nil, err
	}
	var out []VLAN
	for _, r := range rows(v) {
		if id := num(r["vlanid"]); id > 0 || str(r["type"]) == "vlan" {
			l := VLAN{ID: num(r["vlanid"]), Name: str(r["name"]), Status: str(r["status"]), Raw: redactMap(r)}
			if p := str(r["interface"]); p != "" {
				l.Ports = []string{p}
			}
			out = append(out, l)
		}
	}
	sort.Slice(out, func(a, b int) bool { return out[a].ID < out[b].ID })
	return out, nil
}

// APIGet reads any monitor, cmdb or log resource.  Downloads (backups, certificates, packet captures) are refused.
func (f *fortios) APIGet(ctx context.Context, path string) (any, bool, error) {
	ok := false
	for _, pre := range []string{"/api/v2/monitor/", "/api/v2/cmdb/", "/api/v2/log/"} {
		ok = ok || strings.HasPrefix(path, pre)
	}
	if !ok {
		return nil, false, fmt.Errorf("path: FortiOS reads /api/v2/monitor/..., /api/v2/cmdb/... and /api/v2/log/...")
	}
	lp := strings.ToLower(path)
	for _, w := range []string{"backup", "download", "/export", "/packet-capture", "/certificate/", "restore"} {
		if strings.Contains(lp, w) {
			return nil, false, fmt.Errorf("path: %q downloads or changes something and is not read here", w)
		}
	}
	return apiGet(ctx, f.api, f.path(path), nil)
}

// APICatalog: FortiOS has no index of its API.  The cmdb tables and the monitor endpoints are in Fortinet's API
// documentation; this says how to look a table up.
func (f *fortios) APICatalog(ctx context.Context) (any, error) {
	return map[string]any{
		"how": "GET /api/v2/cmdb/<path>/<table> is configuration, /api/v2/monitor/<path> is live state, /api/v2/log/<device>/<type> is logs. " +
			"Add ?action=schema to a cmdb path to list that table's fields; ?format=name|status picks fields; ?with_meta=1 adds the entry counts. " +
			"Fortinet's FortiOS REST API reference lists every endpoint; FortiOS has no index to ask.",
		"examples": []string{"/api/v2/monitor/system/status", "/api/v2/monitor/system/resource/usage", "/api/v2/cmdb/firewall/policy", "/api/v2/cmdb/system/interface?action=schema"},
	}, nil
}

// Neighbors needs LLDP reception on the interfaces (config system interface ▸ set lldp-reception enable).
func (f *fortios) Neighbors(ctx context.Context) ([]Neighbor, error) {
	a, err := f.get(ctx, "/api/v2/monitor/network/lldp/neighbors")
	if err != nil {
		return nil, err
	}
	var out []Neighbor
	for _, r := range rows(a.Results) {
		n := Neighbor{LocalPort: firstOf(str(r["port_name"]), str(r["port"]), str(r["interface"])),
			RemoteName: firstOf(str(r["system_name"]), str(r["chassis_id"])), RemotePort: firstOf(str(r["port_id"]), str(r["port_description"])),
			RemoteDesc: str(r["system_description"]), Protocol: "lldp", Detail: redactMap(r)}
		for _, ad := range rows(r["addresses"]) {
			if n.RemoteAddr = str(ad["address"]); n.RemoteAddr != "" {
				break
			}
		}
		out = append(out, n)
	}
	sort.Slice(out, func(x, y int) bool { return out[x].LocalPort < out[y].LocalPort })
	return out, nil
}

// Config is the full configuration file, as System ▸ Configuration ▸ Backup saves it.  Older releases answer a GET;
// 7.4 and later want a POST.
func (f *fortios) Config(ctx context.Context) (string, error) {
	scope := "global"
	if f.vdom != "" {
		scope = "vdom"
	}
	b, err := f.api.do(ctx, http.MethodGet, f.path("/api/v2/monitor/system/config/backup?scope="+scope), nil, http.Header{"Accept": {"*/*"}})
	if se, ok := err.(*statusError); ok && (se.Code == http.StatusMethodNotAllowed || se.Code == http.StatusNotFound) {
		b, err = f.api.do(ctx, http.MethodPost, f.path("/api/v2/monitor/system/config/backup"),
			map[string]string{"destination": "file", "scope": scope}, http.Header{"Accept": {"*/*"}})
	}
	if err != nil {
		return "", err
	}
	return string(b), nil
}

func (f *fortios) Show(context.Context, string) (string, error) { return "", ErrUnsupported }

func (f *fortios) Close(context.Context) { f.api.close() }

// fortiMoreAddrs adds what the monitor row leaves out of an interface's addresses, from its configuration: the secondary IPv4
// addresses (secondaryip: [{ip: "10.0.0.1 255.255.255.0"}]) and the IPv6 ones (ipv6.ip6-address and ipv6.ip6-extra-addr).
func fortiMoreAddrs(have []string, c map[string]any) []string {
	seen := map[string]bool{}
	for _, a := range have {
		seen[a] = true
	}
	add := func(s string) {
		if a := addrWithMask(s); a != "" && a != "::/0" && !seen[a] {
			seen[a] = true
			have = append(have, a)
		}
	}
	if len(have) == 0 { // the monitor answered no address: the configured one
		add(str(c["ip"]))
	}
	for _, r := range rows(c["secondaryip"]) {
		add(str(r["ip"]))
	}
	if v6, ok := c["ipv6"].(map[string]any); ok {
		add(str(v6["ip6-address"]))
		for _, r := range rows(v6["ip6-extra-addr"]) {
			add(str(r["prefix"]))
		}
	}
	return have
}

// Inventory lists the hardware the FortiGate knows of: itself (model, serial number, release), the other members of its HA
// cluster, its transceivers, and the FortiSwitches and FortiAPs it manages, each under the FortiGate.  Only the FortiGate's
// own status is required; a release or a model without the others (no transceiver table, no switch controller) leaves them out.
func (f *fortios) inventoryIn(ctx context.Context, first bool) ([]Component, error) {
	a, err := f.get(ctx, "/api/v2/monitor/system/status")
	if err != nil {
		return nil, err
	}
	r, _ := a.Results.(map[string]any)
	model := firstOf(str(r["model"]), strings.TrimSpace(str(r["model_name"])+" "+str(r["model_number"])))
	out := []Component{{Index: "1", Class: "chassis", Name: firstOf(str(r["hostname"]), "FortiGate"), Descr: strings.TrimSpace(str(r["model_name"]) + " " + str(r["model_number"])),
		Model: model, Serial: a.Serial, Vendor: "Fortinet", Software: strings.TrimPrefix(a.Version, "v")}}
	if a.Build > 0 {
		out[0].Software += fmt.Sprintf(" build %d", a.Build)
	}
	// what an optional read could not get is shown as a row (class "other"), so an empty list is told from a refusal: a token whose
	// profile has no access to wireless or switch controller answers 403, a model without the feature answers 404 (left out)
	notes := map[string]string{}
	list := func(p string) []map[string]any {
		if ctx.Err() != nil {
			return nil
		}
		v, err := f.results(ctx, p)
		if err != nil {
			var se *statusError
			if !errors.As(err, &se) || se.Code != http.StatusNotFound {
				m := err.Error()
				if len(m) > 160 {
					m = m[:160]
				}
				notes[p] = m
			}
			return nil
		}
		if m, ok := v.(map[string]any); ok { // an object of objects, keyed by name, as the interfaces are
			var all []map[string]any
			ok := true
			for _, k := range sortedKeys(m) {
				if e, is := m[k].(map[string]any); is {
					all = append(all, e)
				} else {
					ok = false
				}
			}
			if ok && len(all) > 0 {
				return all
			}
		}
		return rows(v)
	}
	add := func(c Component) {
		if len(out) < 2000 {
			c.Index = fmt.Sprint(len(out) + 1)
			c.Parent = "1"
			out = append(out, c)
		}
	}
	for _, m := range list("/api/v2/monitor/system/ha-peer") {
		if !first {
			break // the cluster and the transceivers belong to the box, not to a VDOM
		}
		if s := str(m["serial_no"]); s != "" && s != a.Serial {
			add(Component{Class: "chassis", Name: firstOf(str(m["hostname"]), s), Descr: "HA member", Serial: s, Vendor: "Fortinet", Software: strings.TrimPrefix(str(m["version"]), "v")})
		}
	}
	for _, m := range list("/api/v2/monitor/system/interface/transceivers") {
		if !first {
			break
		}
		s := firstOf(str(m["serial_number"]), str(m["serial"]))
		model := firstOf(str(m["part_number"]), str(m["vendor_part_number"]))
		if s == "" && model == "" {
			continue
		}
		add(Component{Class: "port", Name: firstOf(str(m["interface"]), str(m["name"])), Descr: str(m["description"]), Model: model, Serial: s,
			Vendor: str(m["vendor"]), Hardware: firstOf(str(m["revision"]), str(m["vendor_revision"]))})
	}
	sw := list("/api/v2/monitor/switch-controller/managed-switch/status")
	if len(sw) == 0 { // the configured switches, when the live list is empty or not allowed
		sw = list("/api/v2/cmdb/switch-controller/managed-switch")
	}
	for _, m := range sw {
		add(Component{Class: "module", Name: firstOf(str(m["name"]), str(m["switch-id"]), str(m["serial"])), Descr: strings.TrimSpace("FortiSwitch " + str(m["status"])),
			Model: str(m["model"]), Serial: firstOf(str(m["serial"]), str(m["sn"]), str(m["switch-id"])), Vendor: "Fortinet", Software: str(m["os_version"])})
	}
	ap := list("/api/v2/monitor/wifi/managed_ap")
	if len(ap) == 0 {
		ap = list("/api/v2/cmdb/wireless-controller/wtp")
	}
	for _, m := range ap {
		add(Component{Class: "module", Name: firstOf(str(m["name"]), str(m["wtp_id"]), str(m["wtp-id"]), str(m["serial"])), Descr: strings.Join(nonEmptyStr(strings.TrimSpace("FortiAP "+str(m["status"])), str(m["location"])), " · "),
			Model: firstOf(str(m["model"]), str(m["board_type"]), str(m["wtp-profile"]), str(m["ap_profile"])), Serial: firstOf(str(m["serial"]), str(m["wtp_id"]), str(m["wtp-id"])), Vendor: "Fortinet", Software: str(m["os_version"])})
	}
	for _, p := range sortedNoteKeys(notes) {
		add(Component{Class: "other", Name: "not read: " + strings.TrimPrefix(p, "/api/v2/"), Descr: notes[p]})
	}
	return out, nil
}

func sortedNoteKeys(m map[string]string) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

// ---- every VDOM ----

// vdomNames are the VDOMs to read: the one named in the device's "vdom" option, or, when it is empty or "all", every VDOM the
// token can list (cmdb system/vdom), asked again every 5 minutes.  A token that cannot list them (a VDOM-restricted admin, an
// old release) reads the VDOM it is bound to, as before.
func (f *fortios) vdomNames(ctx context.Context) []string {
	if v := strings.TrimSpace(f.vdom); v != "" && !strings.EqualFold(v, "all") && v != "*" {
		return []string{v}
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.vdoms != nil && time.Since(f.vdAt) < 5*time.Minute {
		return f.vdoms
	}
	g := f.in("")
	names := []string{""}
	if v, err := g.results(ctx, "/api/v2/cmdb/system/vdom?format=name"); err == nil {
		var list []string
		for _, r := range rows(v) {
			if n := str(r["name"]); n != "" {
				list = append(list, n)
			}
		}
		sort.Strings(list)
		for i, n := range list { // root first: the default, and where the box's own things are read
			if n == "root" {
				list[0], list[i] = list[i], list[0]
			}
		}
		if len(list) > 0 {
			names = list
		}
	}
	if len(names) > 64 {
		names = names[:64]
	}
	f.vdoms, f.vdAt = names, time.Now()
	return names
}

// in is the driver reading one VDOM ("" the token's own).
func (f *fortios) in(vdom string) *fortios {
	return &fortios{d: f.d, api: f.api, vdom: vdom}
}

// eachVDOM runs fn on every VDOM, the first being the one whose failure ends the read: a later VDOM that fails (no access to it)
// is left out, as long as the first answered.
func (f *fortios) eachVDOM(ctx context.Context, fn func(g *fortios, vdom string, first bool) error) error {
	names := f.vdomNames(ctx)
	for i, n := range names {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		err := fn(f.in(n), n, i == 0)
		if err != nil && i == 0 {
			return err
		}
	}
	return nil
}

func (f *fortios) Interfaces(ctx context.Context) ([]Interface, error) {
	var out []Interface
	seen := map[string]bool{}
	err := f.eachVDOM(ctx, func(g *fortios, vd string, first bool) error {
		l, err := g.interfacesIn(ctx)
		for _, i := range l {
			if !seen[i.Name] {
				seen[i.Name] = true
				out = append(out, i)
			}
		}
		return err
	})
	return out, err
}

func (f *fortios) Ports(ctx context.Context) ([]Port, error) {
	var out []Port
	seen := map[string]bool{}
	err := f.eachVDOM(ctx, func(g *fortios, vd string, first bool) error {
		l, err := g.portsIn(ctx)
		for _, p := range l {
			if !seen[p.Name] {
				seen[p.Name] = true
				out = append(out, p)
			}
		}
		return err
	})
	return out, err
}

// Routes: each VDOM's table, a route's VRF being the VDOM when there are several.
func (f *fortios) Routes(ctx context.Context) ([]Route, error) {
	var out []Route
	multi := len(f.vdomNames(ctx)) > 1
	err := f.eachVDOM(ctx, func(g *fortios, vd string, first bool) error {
		l, err := g.routesIn(ctx)
		for _, r := range l {
			if multi && r.VRF == "" {
				r.VRF = vd
			}
			out = append(out, r)
		}
		return err
	})
	return out, err
}

func (f *fortios) VLANs(ctx context.Context) ([]VLAN, error) {
	var out []VLAN
	seen := map[string]bool{}
	err := f.eachVDOM(ctx, func(g *fortios, vd string, first bool) error {
		l, err := g.vlansIn(ctx)
		for _, v := range l {
			if k := fmt.Sprint(v.ID, "/", v.Name); !seen[k] {
				seen[k] = true
				out = append(out, v)
			}
		}
		return err
	})
	sort.SliceStable(out, func(a, b int) bool { return out[a].ID < out[b].ID })
	return out, err
}

// mergeRouting joins the answers of several VDOMs: a list of rows becomes one list, each row marked with its "vdom"; anything
// else (one object, as the BGP configuration is) is kept under "<part> (<vdom>)".  With one VDOM nothing is changed.
func mergeRouting(per []Routing, names []string) Routing {
	if len(per) == 1 {
		return per[0]
	}
	out := Routing{Protocols: map[string]any{}, Unavailable: map[string]string{}}
	rowsOf := map[string][]any{}
	for i, r := range per {
		for k, v := range r.Protocols {
			var list []map[string]any
			switch t := v.(type) {
			case []any:
				list = rows(t)
				if len(list) != len(t) {
					list = nil
				}
			case map[string]any:
				list = nil
			}
			if list == nil && v != nil {
				if _, isList := v.([]any); !isList {
					out.Protocols[k+" ("+names[i]+")"] = v
					continue
				}
			}
			for _, row := range list {
				c := map[string]any{"vdom": names[i]}
				for a, b := range row {
					c[a] = b
				}
				rowsOf[k] = append(rowsOf[k], c)
			}
		}
		for k, v := range r.Unavailable {
			if i == 0 {
				out.Unavailable[k] = v
			} else if _, had := out.Unavailable[k]; !had {
				out.Unavailable[k+" ("+names[i]+")"] = v
			}
		}
	}
	for k, l := range rowsOf {
		out.Protocols[k] = l
	}
	if len(out.Unavailable) == 0 {
		out.Unavailable = nil
	}
	return out
}

func (f *fortios) Routing(ctx context.Context) (Routing, error) {
	var per []Routing
	var names []string
	err := f.eachVDOM(ctx, func(g *fortios, vd string, first bool) error {
		r, err := g.routingIn(ctx)
		if err == nil {
			per, names = append(per, r), append(names, vd)
		}
		return err
	})
	if len(per) == 0 {
		return Routing{}, err
	}
	return mergeRouting(per, names), err
}

func (f *fortios) Firewall(ctx context.Context) (Firewall, error) {
	var per []Routing
	var names []string
	err := f.eachVDOM(ctx, func(g *fortios, vd string, first bool) error {
		r, err := g.firewallIn(ctx)
		if err == nil {
			per, names = append(per, r), append(names, vd)
		}
		return err
	})
	if len(per) == 0 {
		return Firewall{}, err
	}
	return Firewall(mergeRouting(per, names)), err
}

// Inventory: the FortiGate, its HA members and transceivers once, and the FortiSwitches and FortiAPs of every VDOM (a controller
// is enabled in one VDOM, not necessarily root).
func (f *fortios) Inventory(ctx context.Context) ([]Component, error) {
	var out []Component
	seen := map[string]bool{}
	multi := len(f.vdomNames(ctx)) > 1
	err := f.eachVDOM(ctx, func(g *fortios, vd string, first bool) error {
		l, err := g.inventoryIn(ctx, first)
		for _, c := range l {
			if !first && c.Class == "chassis" && c.Parent == "" { // the FortiGate again, as this VDOM reads its status
				continue
			}
			if k := c.Class + "|" + c.Serial + "|" + c.Name; c.Serial != "" {
				if seen[k] {
					continue
				}
				seen[k] = true
			}
			if c.Class == "other" && multi {
				c.Name += " (vdom " + vd + ")"
			}
			if len(out) > 0 && c.Parent != "" {
				c.Parent = "1"
			}
			c.Index = fmt.Sprint(len(out) + 1)
			out = append(out, c)
		}
		return err
	})
	return out, err
}

// Wireless: the FortiAPs the FortiGate manages (monitor wifi/managed_ap: state, uptime, CPU and memory, the radios with channel,
// power, utilisation, retries and rogue counts, and the switch port each hangs from by LLDP), the stations on them (monitor
// wifi/client: SSID, band, signal, SNR, rates, traffic, address and the access point), the FortiSwitches (monitor
// switch-controller/managed-switch/status) and their ports (port-stats).  Every VDOM is read; each row says which.
func (f *fortios) wirelessIn(ctx context.Context) (Wireless, error) {
	return gather([]part{
		{"aps", "/api/v2/monitor/wifi/managed_ap"},
		{"clients", "/api/v2/monitor/wifi/client"},
		{"switches", "/api/v2/monitor/switch-controller/managed-switch/status"},
		{"switch_ports", "/api/v2/monitor/switch-controller/managed-switch/port-stats"},
	}, func(p string) (any, error) { return f.results(ctx, p) })
}

func (f *fortios) Wireless(ctx context.Context) (Wireless, error) {
	var per []Routing
	var names []string
	err := f.eachVDOM(ctx, func(g *fortios, vd string, first bool) error {
		r, err := g.wirelessIn(ctx)
		if err == nil {
			per, names = append(per, r), append(names, vd)
		}
		return err
	})
	if len(per) == 0 {
		return Wireless{}, err
	}
	return Wireless(mergeRouting(per, names)), err
}

// fortiBusy is the CPU load from monitor/system/performance/status: 100 minus the overall idle percentage (the sum of user, system,
// nice and iowait when the answer gives no idle), else the same over the cores' average.
func fortiBusy(v any) (float64, bool) {
	m, _ := v.(map[string]any)
	cpu, _ := m["cpu"].(map[string]any)
	if cpu == nil {
		return 0, false
	}
	busy := func(c map[string]any) (float64, bool) {
		if _, has := c["idle"]; has {
			b := 100 - flt(c["idle"])
			if b < 0 {
				b = 0
			}
			return round1(b), true
		}
		if _, has := c["user"]; has {
			return round1(flt(c["user"]) + flt(c["system"]) + flt(c["nice"]) + flt(c["iowait"])), true
		}
		return 0, false
	}
	if b, ok := busy(cpu); ok {
		return b, true
	}
	var sum float64
	var n int
	for _, c := range rows(cpu["cores"]) {
		if b, ok := busy(c); ok {
			sum += b
			n++
		}
	}
	if n == 0 {
		return 0, false
	}
	return round1(sum / float64(n)), true
}
