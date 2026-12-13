package device

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"
)

// A FortiAP that a FortiGate manages, read through that FortiGate's REST API: the access point itself needs no login, and none
// is made to it.  The device's address, port, certificate check and login (an API token) are the FortiGate's; the option
// "serial" names the access point (its serial number, or its name on the FortiGate), and "vdom" the VDOM its controller is in
// (empty: every VDOM the token can list is looked in).
//
// What the FortiGate knows: the facts, the wired ports and the radios (with their traffic), the switch port it hangs from (by the
// access point's own LLDP), CPU, memory and temperature, the stations on it and its configuration on the controller.  An access
// point the FortiGate has lost answers an error, so the device shows as down.

func init() { Register("fortiap", newFortiAP) }

type fortiap struct {
	d  Device
	fg *fortios
	id string // serial or name, as given

	mu   sync.Mutex
	row  map[string]any // the access point's row of managed_ap, and where it was found
	vdom string
	at   time.Time
}

// fortiapRowFor is how long one reading of the access point serves the reads that make up a poll.
const fortiapRowFor = 10 * time.Second

var fortiapIDRE = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._ -]{0,63}$`)

func newFortiAP(d Device, c Credential) (Driver, error) {
	id := strings.TrimSpace(d.Options["serial"])
	if !fortiapIDRE.MatchString(id) {
		return nil, fmt.Errorf("device %s: option serial is needed: the access point's serial number (or its name on the FortiGate)", d.Name)
	}
	drv, err := newFortiOS(d, c)
	if err != nil {
		return nil, err
	}
	return &fortiap{d: d, fg: drv.(*fortios), id: id}, nil
}

func (a *fortiap) reuse() {
	a.mu.Lock()
	a.row = nil
	a.mu.Unlock()
}

// find is the access point's row, whether it is connected or not.
func (a *fortiap) find(ctx context.Context) (map[string]any, string, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.row != nil && time.Since(a.at) < fortiapRowFor {
		return a.row, a.vdom, nil
	}
	var first error
	read := 0
	for _, vd := range a.fg.vdomNames(ctx) {
		v, err := a.fg.in(vd).results(ctx, "/api/v2/monitor/wifi/managed_ap")
		if err != nil {
			if first == nil {
				first = err
			}
			continue
		}
		read++
		for _, r := range rows(v) {
			for _, k := range []string{"serial", "wtp_id", "name"} {
				if strings.EqualFold(str(r[k]), a.id) {
					a.row, a.vdom, a.at = r, vd, time.Now()
					return r, vd, nil
				}
			}
		}
	}
	if read == 0 && first != nil {
		return nil, "", first
	}
	return nil, "", fmt.Errorf("the FortiGate manages no access point %q", a.id)
}

// up is the row of an access point that is connected.
func (a *fortiap) up(ctx context.Context) (map[string]any, string, error) {
	r, vd, err := a.find(ctx)
	if err != nil {
		return nil, "", err
	}
	if s := firstOf(str(r["connection_state"]), str(r["status"])); s != "" && !strings.EqualFold(s, "connected") {
		return nil, "", fmt.Errorf("the FortiGate says the access point is %s", strings.ToLower(s))
	}
	return r, vd, nil
}

// fortiapModel splits "PU431F-v7.0.6-build0159" into the model and the version.
func fortiapModel(osv string) (model, version string) {
	i := strings.Index(osv, "-v")
	if i < 0 {
		return "", osv
	}
	model, version = osv[:i], osv[i+2:]
	return model, strings.Replace(version, "-build", " build ", 1)
}

func (a *fortiap) Facts(ctx context.Context) (Facts, error) {
	r, _, err := a.up(ctx)
	if err != nil {
		return Facts{}, err
	}
	model, version := fortiapModel(str(r["os_version"]))
	f := Facts{Vendor: "Fortinet", Hostname: firstOf(str(r["name"]), str(r["wtp_id"]), a.id), Model: firstOf(model, str(r["ap_profile"])),
		OSVersion: version, Serial: firstOf(str(r["serial"]), str(r["wtp_id"]))}
	if t := num(r["last_reboot_time_raw"]); t > 0 && nowUnix() > t {
		f.UptimeS = nowUnix() - t
	}
	return f, nil
}

// wired are the access point's wired ports: the ones the controller lists (lan1, lan2), else the ones its LLDP speaks of,
// else "eth1".  The first that has a link is the uplink: it carries the access point's MAC and address.
func fortiapWired(r map[string]any) (ports []Port, uplink int) {
	uplink = -1
	for _, w := range rows(r["wan_status"]) {
		p := Port{Interface: Interface{Name: str(w["interface"]), Description: "wired"}, Type: "ethernet"}
		if p.Name == "" {
			continue
		}
		if link, ok := w["is_carrier_link"].(bool); ok {
			p.OperUp = boolp(link)
			if link {
				p.SpeedMbps = num(w["link_speed_mbps"])
				if full, ok := w["is_full_duplex"].(bool); ok {
					p.Duplex = map[bool]string{true: "full", false: "half"}[full]
				}
			}
		}
		ports = append(ports, p)
	}
	sort.Slice(ports, func(i, j int) bool { return ports[i].Name < ports[j].Name })
	if len(ports) == 0 {
		name := "eth1"
		if l := rows(r["lldp"]); len(l) > 0 && str(l[0]["local_port"]) != "" {
			name = str(l[0]["local_port"])
		}
		ports = []Port{{Interface: Interface{Name: name, Description: "wired", OperUp: boolp(true)}, Type: "ethernet"}}
	}
	for i, p := range ports {
		if p.OperUp != nil && *p.OperUp {
			return ports, i
		}
	}
	return ports, 0
}

func (a *fortiap) Ports(ctx context.Context) ([]Port, error) {
	r, _, err := a.up(ctx)
	if err != nil {
		return nil, err
	}
	out, uplink := fortiapWired(r)
	out[uplink].MAC = str(r["board_mac"])
	if ip := str(r["local_ipv4_addr"]); ip != "" && ip != "0.0.0.0" {
		out[uplink].Addresses = []string{ip}
	}
	for _, x := range rows(r["radio"]) {
		if !strings.EqualFold(str(x["mode"]), "AP") {
			continue // a monitoring or absent radio carries no one's traffic
		}
		var ssids []string
		if m, ok := x["ssid"].(map[string]any); ok {
			ssids = sortedKeys(m)
		}
		p := Port{Interface: Interface{Name: fmt.Sprintf("radio%d", num(x["radio_id"])), MAC: str(x["base_bssid"]), OperUp: boolp(num(x["oper_chan"]) > 0),
			Description: strings.Join(nonEmptyStr(str(x["radio_type"]), strings.Join(ssids, ", ")), " · ")}, Type: "radio"}
		p.Counters.InOctets, p.Counters.OutOctets = num(x["bytes_rx"]), num(x["bytes_tx"])
		out = append(out, p)
	}
	return out, nil
}

func nonEmptyStr(s ...string) []string {
	var out []string
	for _, x := range s {
		if x != "" {
			out = append(out, x)
		}
	}
	return out
}

func (a *fortiap) Interfaces(ctx context.Context) ([]Interface, error) {
	ports, err := a.Ports(ctx)
	out := make([]Interface, len(ports))
	for i, p := range ports {
		out[i] = p.Interface
	}
	return out, err
}

// Neighbors are what the access point's own LLDP hears, as it tells the controller.
func (a *fortiap) Neighbors(ctx context.Context) ([]Neighbor, error) {
	r, _, err := a.up(ctx)
	if err != nil {
		return nil, err
	}
	ports, uplink := fortiapWired(r)
	var out []Neighbor
	for _, l := range rows(r["lldp"]) {
		// the LLDP's own name for the port (eth1) is the uplink when the controller lists the ports by other names
		local := str(l["local_port"])
		known := false
		for _, p := range ports {
			known = known || p.Name == local
		}
		if !known {
			local = ports[uplink].Name
		}
		out = append(out, Neighbor{Protocol: "lldp", LocalPort: local, RemoteName: firstOf(str(l["system_name"]), str(l["chassis_id"])),
			RemotePort: firstOf(str(l["port_id"]), str(l["port_description"])), RemoteDesc: str(l["system_description"]), Detail: redactMap(l)})
	}
	return out, nil
}

func (a *fortiap) Resources(ctx context.Context) (Resources, error) {
	r, _, err := a.up(ctx)
	if err != nil {
		return Resources{}, err
	}
	out := Resources{Details: Routing{Protocols: map[string]any{}, Unavailable: map[string]string{}}}
	if v, ok := r["cpu_usage"]; ok {
		out.CPU = &CPU{Now: flt(v)}
	}
	if total, free := num(r["mem_total"]), num(r["mem_free"]); total > 0 && free <= total {
		out.Memory = []Memory{{Name: "memory", Total: total * 1024, Used: (total - free) * 1024, Free: free * 1024, UsedPercent: pct(total-free, total)}}
	}
	if l, ok := r["sensors_temperatures"].([]any); ok {
		for i, v := range l {
			t := flt(v)
			name := "temperature"
			if len(l) > 1 {
				name = fmt.Sprintf("temperature %d", i+1)
			}
			out.Sensors = append(out.Sensors, Sensor{Name: name, Kind: "temperature", Reading: &t, Units: "C"})
		}
	}
	return out, nil
}

// Wireless is this access point as the controller lists it, and the stations on it.  "self" says it is the access point's own
// reading, so that its changes are not told twice (the FortiGate tells them).
func (a *fortiap) Wireless(ctx context.Context) (Wireless, error) {
	r, vd, err := a.up(ctx)
	if err != nil {
		return Wireless{}, err
	}
	ap := redactMap(r)
	if vd != "" {
		ap["vdom"] = vd
	}
	out := Wireless{Protocols: map[string]any{"aps": []any{ap}, "self": true}, Unavailable: map[string]string{}}
	v, err := a.fg.in(vd).results(ctx, "/api/v2/monitor/wifi/client")
	if err != nil {
		out.Unavailable["clients"] = err.Error()
		return out, nil
	}
	clients := []any{}
	for _, c := range rows(v) {
		if w := firstOf(str(c["wtp_id"]), str(c["wtp_name"])); w != "" && (strings.EqualFold(str(c["wtp_id"]), str(r["wtp_id"])) || strings.EqualFold(str(c["wtp_name"]), str(r["name"]))) {
			m := redactMap(c)
			if vd != "" {
				m["vdom"] = vd
			}
			clients = append(clients, m)
		}
	}
	out.Protocols["clients"] = clients
	return out, nil
}

// Config is what the controller holds for the access point: its entry and its profile.
func (a *fortiap) Config(ctx context.Context) (string, error) {
	r, vd, err := a.find(ctx)
	if err != nil {
		return "", err
	}
	g := a.fg.in(vd)
	out := map[string]any{}
	for key, p := range map[string]string{"wtp": "wtp/" + url.PathEscape(str(r["wtp_id"])), "wtp-profile": "wtp-profile/" + url.PathEscape(str(r["ap_profile"]))} {
		v, err := g.results(ctx, "/api/v2/cmdb/wireless-controller/"+p)
		if err != nil {
			return "", err
		}
		out[key] = Redact(v)
	}
	if len(out) == 0 {
		return "", errors.New("the controller holds nothing for this access point")
	}
	b, err := json.MarshalIndent(out, "", "  ")
	return string(b) + "\n", err
}

// RawChange writes the access point's own entry on the controller and nothing else: the address and token are the FortiGate's,
// and being allowed to change an access point is not being allowed to change the firewall.  The path is checked here, apart
// from the guards that can be switched off.  Its profile is shared with other access points, so it is changed on the FortiGate.
func (a *fortiap) RawChange(ctx context.Context, r Raw, dry bool) (RawResult, error) {
	row, vd, err := a.find(ctx)
	if err != nil {
		return RawResult{DryRun: dry}, err
	}
	own := "/api/v2/cmdb/wireless-controller/wtp/" + url.PathEscape(str(row["wtp_id"]))
	if m := strings.ToUpper(strings.TrimSpace(r.Method)); r.Path != own || str(row["wtp_id"]) == "" || m != "PUT" {
		return RawResult{DryRun: dry}, fmt.Errorf("a FortiAP is changed with PUT %s (anything else is changed on the FortiGate)", own)
	}
	res, err := a.fg.in(vd).RawChange(ctx, r, dry)
	if res.Applied {
		a.reuse()
	}
	return res, err
}

func (a *fortiap) Show(context.Context, string) (string, error) { return "", ErrUnsupported }

func (a *fortiap) Close(ctx context.Context) { a.fg.Close(ctx) }
