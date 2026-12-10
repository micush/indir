package device

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Cisco Meraki, through the Dashboard API (https://developer.cisco.com/meraki/api-v1/): REST at https://api.meraki.com/api/v1 with
// an API key (the credential's Token, sent as a Bearer token; a key made by a read-only dashboard administrator reads only).
// Meraki is a cloud: the "device" here is either
//
//   - an organization (no option "serial"; option "org" is its ID, and may be left out when the key sees only one): its facts,
//     its MX uplinks as interfaces, and through Show and APIGet everything the dashboard holds (networks, devices, statuses,
//     clients, SSIDs, VLANs, firewall rules, the change log); or
//   - one Meraki device (option "serial", e.g. Q2XX-XXXX-XXXX): its facts, a switch's ports, its LLDP/CDP neighbors, and typed
//     port changes (description = the port's name, shut down = enabled false).
//
// The API answers 308 to a regional shard (nNNN.meraki.com): it is followed only to a meraki host over https, with the key
// (Go's client would drop it).  A 429 waits for Retry-After and tries again twice.  Lists are asked with perPage=1000 and the
// following pages are not fetched.

func init() { Register("meraki", newMeraki) }

type meraki struct {
	d      Device
	api    *apiClient
	org    string
	serial string
	ckey   string // names this device and its login in the lookup cache
	lkey   string // names the login alone (what every device of it shares: a network's client list)
}

var (
	merakiOrgRE      = regexp.MustCompile(`^[0-9]{1,20}$`)
	merakiSerialRE   = regexp.MustCompile(`^(?i)[A-Z0-9]{4}-[A-Z0-9]{4}-[A-Z0-9]{4}$`)
	merakiClientIDRE = regexp.MustCompile(`^[A-Za-z0-9_-]{1,64}$`)
	merakiNetRE      = regexp.MustCompile(`^[LNEHT]_?[0-9]{1,24}$`)
	merakiHostRE     = regexp.MustCompile(`^(?i)([a-z0-9-]+\.)*meraki\.(com|cn|ca|in)$`)
)

func newMeraki(d Device, c Credential) (Driver, error) {
	key := firstOf(c.Token, c.Password)
	if key == "" {
		return nil, fmt.Errorf("device %s: Meraki needs the dashboard API key as the credential's token", d.Name)
	}
	m := &meraki{d: d, org: strings.TrimSpace(d.Options["org"]), serial: strings.ToUpper(strings.TrimSpace(d.Options["serial"]))}
	if m.org != "" && !merakiOrgRE.MatchString(m.org) {
		return nil, fmt.Errorf("device %s: option org is the organization's ID, digits only", d.Name)
	}
	if m.serial != "" && !merakiSerialRE.MatchString(m.serial) {
		return nil, fmt.Errorf("device %s: option serial is a Meraki serial such as Q2XX-XXXX-XXXX", d.Name)
	}
	if d.Address == "" {
		d.Address = "api.meraki.com"
		m.d = d
	}
	m.ckey = idKey("meraki", d.Address, strconv.Itoa(d.Port), m.org, c.Name, d.Name) // names the login, not its key: a secret is never hashed (the cache is flushed when the configuration changes)
	m.lkey = idKey("meraki", d.Address, strconv.Itoa(d.Port), c.Name)
	api, err := newAPIClient(d, 443)
	if err != nil {
		return nil, err
	}
	api.hdr.Set("Authorization", "Bearer "+key)
	api.hdr.Set("User-Agent", "indir")
	api.hc.CheckRedirect = merakiRedirect
	m.api = api
	return m, nil
}

// merakiRedirect follows a redirect to another Meraki host over https and sends the key there; any other redirect is not followed.
func merakiRedirect(req *http.Request, via []*http.Request) error {
	if len(via) >= 3 || req.URL.Scheme != "https" || !merakiHostRE.MatchString(req.URL.Hostname()) {
		return http.ErrUseLastResponse
	}
	for _, k := range []string{"Authorization", "User-Agent", "Accept", "Content-Type"} {
		if v := via[0].Header.Get(k); v != "" {
			req.Header.Set(k, v)
		}
	}
	return nil
}

const merakiBase = "/api/v1"

// do sends one request below /api/v1, waiting out a 429 twice.
func (m *meraki) do(ctx context.Context, method, path string, body any) ([]byte, error) {
	for try := 0; ; try++ {
		b, err := m.api.do(ctx, method, merakiBase+path, body, nil)
		var se *statusError
		if err == nil || !errors.As(err, &se) || se.Code != http.StatusTooManyRequests || try >= 2 {
			return b, err
		}
		if err := sleepCtx(ctx, merakiWait); err != nil {
			return nil, err
		}
	}
}

// merakiWait is how long a 429 is waited out (the API's Retry-After is a second or so); a variable so tests are quick.
var merakiWait = 2 * time.Second

func (m *meraki) get(ctx context.Context, path string) (any, error) {
	b, err := m.do(ctx, http.MethodGet, path, nil)
	if err != nil {
		return nil, err
	}
	var v any
	if len(strings.TrimSpace(string(b))) == 0 {
		return nil, nil
	}
	if err := json.Unmarshal(b, &v); err != nil {
		return nil, fmt.Errorf("GET %s: the answer is not JSON: %v", path, err)
	}
	return v, nil
}

// orgID is the organization: the option, else the one the key sees.
func (m *meraki) orgID(ctx context.Context) (string, error) {
	if m.org != "" {
		return m.org, nil
	}
	v, err := m.get(ctx, "/organizations")
	if err != nil {
		return "", err
	}
	os := rows(v)
	switch len(os) {
	case 0:
		return "", errors.New("the key sees no organization")
	case 1:
		m.org = str(os[0]["id"])
		return m.org, nil
	}
	var l []string
	for _, o := range os {
		l = append(l, str(o["id"])+" "+str(o["name"]))
	}
	sort.Strings(l)
	if len(l) > 10 {
		l = append(l[:10], "…")
	}
	return "", fmt.Errorf("the key sees several organizations; set the device's option org to one of: %s", strings.Join(l, "; "))
}

func (m *meraki) Facts(ctx context.Context) (Facts, error) {
	f := Facts{Vendor: "Cisco Meraki"}
	if m.serial != "" {
		v, err := m.get(ctx, "/devices/"+m.serial)
		if err != nil {
			return f, err
		}
		o, _ := v.(map[string]any)
		f.Hostname, f.Model, f.Serial, f.OSVersion = firstOf(str(o["name"]), m.serial), str(o["model"]), firstOf(str(o["serial"]), m.serial), str(o["firmware"])
		return f, nil
	}
	org, err := m.orgID(ctx)
	if err != nil {
		return f, err
	}
	v, err := m.get(ctx, "/organizations/"+org)
	if err != nil {
		return f, err
	}
	o, _ := v.(map[string]any)
	f.Hostname = firstOf(str(o["name"]), org)
	f.Model = "Meraki organization " + org
	if st, err := m.get(ctx, "/organizations/"+org+"/devices/statuses?perPage=1000"); err == nil {
		on := 0
		l := rows(st)
		for _, d := range l {
			if str(d["status"]) == "online" {
				on++
			}
		}
		f.Model = fmt.Sprintf("Meraki organization %s, %d devices (%d online)", org, len(l), on)
	}
	return f, nil
}

func (m *meraki) Interfaces(ctx context.Context) ([]Interface, error) {
	if m.serial != "" {
		ports, err := m.switchPorts(ctx)
		if err == nil {
			out := make([]Interface, len(ports))
			for i, p := range ports {
				out[i] = p.Interface
			}
			return out, nil
		}
		var se *statusError
		if !errors.As(err, &se) || (se.Code != 400 && se.Code != 404) { // not a switch
			return nil, err
		}
		ps, err := m.otherPorts(ctx)
		if err != nil {
			return nil, err
		}
		out := make([]Interface, len(ps))
		for i, p := range ps {
			out[i] = p.Interface
		}
		return out, nil
	}
	org, err := m.orgID(ctx)
	if err != nil {
		return nil, err
	}
	v, err := m.get(ctx, "/organizations/"+org+"/appliance/uplink/statuses?perPage=1000")
	if err != nil {
		return nil, err
	}
	var out []Interface
	for _, a := range rows(v) {
		for _, u := range rows(a["uplinks"]) {
			st := str(u["status"])
			up := st == "active" || st == "ready" || st == "connecting"
			i := Interface{Name: str(a["serial"]) + " " + str(u["interface"]), Description: str(a["networkId"]), OperUp: &up}
			if ip := str(u["ip"]); ip != "" {
				i.Addresses = []string{ip}
			}
			out = append(out, i)
		}
	}
	return out, nil
}

// A switch port has no byte counters either, only the average speed over a window (the last half hour here).  The driver adds that
// speed times the time since the last look to a running total per port, so that the poll sees counters that grow: the traffic charted
// is the half-hour average, not the instant, and the total starts at 0 with the first poll after a start or a change of node.
var merakiPortTotals = struct {
	sync.Mutex
	m map[string]*portTotal
}{m: map[string]*portTotal{}}

type portTotal struct {
	at      time.Time
	in, out int64
}

func kbps(v any) float64 {
	switch x := v.(type) {
	case float64:
		return x
	case int64:
		return float64(x)
	}
	return 0
}

func (m *meraki) estimateCounters(port string, inKbps, outKbps float64) (in, out int64) {
	key := m.ckey + "|" + m.serial + "|port|" + port
	now := time.Now()
	merakiPortTotals.Lock()
	defer merakiPortTotals.Unlock()
	t := merakiPortTotals.m[key]
	if t == nil {
		t = &portTotal{at: now}
		merakiPortTotals.m[key] = t
		return 0, 0
	}
	dt := now.Sub(t.at).Seconds()
	if dt > 3600 {
		dt = 3600
	}
	if dt > 0 {
		t.in += int64(inKbps * 125 * dt) // kilobits a second to bytes
		t.out += int64(outKbps * 125 * dt)
		t.at = now
	}
	return t.in, t.out
}

// otherPorts are the interfaces of a Meraki device that is not a switch (a security appliance, an access point, a camera, a gateway):
// its management address, and for an appliance its uplinks (wan1, wan2, cellular) with their state and addresses.
func (m *meraki) otherPorts(ctx context.Context) ([]Port, error) {
	v, err := m.get(ctx, "/devices/"+m.serial)
	if err != nil {
		return nil, err
	}
	o, _ := v.(map[string]any)
	netID := str(o["networkId"])
	var out []Port
	if ip, mac := str(o["lanIp"]), str(o["mac"]); ip != "" || mac != "" {
		i := Interface{Name: "management", MAC: mac}
		if ip != "" {
			i.Addresses = []string{ip}
		}
		out = append(out, Port{Interface: i})
	}
	if org, err := m.orgID(ctx); err == nil {
		if uv, err := m.get(ctx, "/organizations/"+org+"/appliance/uplink/statuses?perPage=1000&serials%5B%5D="+url.QueryEscape(m.serial)); err == nil {
			for _, a := range rows(uv) {
				if !strings.EqualFold(str(a["serial"]), m.serial) {
					continue
				}
				for _, u := range rows(a["uplinks"]) {
					st := str(u["status"])
					up := st == "active" || st == "ready" || st == "connecting"
					i := Interface{Name: str(u["interface"]), OperUp: &up}
					if ip := str(u["ip"]); ip != "" {
						i.Addresses = []string{ip}
					}
					p := Port{Interface: i, Properties: map[string]any{}}
					for _, k := range []string{"status", "publicIp", "gateway", "primaryDns", "secondaryDns", "ipAssignedBy", "provider", "signalType"} {
						if x, ok := u[k]; ok && x != "" {
							p.Properties[k] = x
						}
					}
					out = append(out, p)
				}
			}
		}
	}
	m.addUsage(ctx, netID, out)
	return out, nil
}

// An appliance has no byte counters, only the usage the dashboard keeps per minute for each uplink of the network (sent and received
// bytes).  The driver adds the minutes it has not seen to a running total per uplink, so that the poll sees counters that grow, and the
// rates and charts work as for any port.  The total starts at 0 with the first poll of the process and node; a restart or a change of node
// starts it again (a counter that falls is a reset).  The last minute or so is left out: the dashboard still adds to it.
var merakiUsage = struct {
	sync.Mutex
	m map[string]*usageAcc
}{m: map[string]*usageAcc{}}

type usageAcc struct {
	last    time.Time
	in, out int64
}

func (m *meraki) addUsage(ctx context.Context, netID string, ports []Port) {
	if netID == "" {
		return
	}
	v, err := m.get(ctx, "/networks/"+url.PathEscape(netID)+"/appliance/uplinks/usageHistory?timespan=1200&resolution=60")
	if err != nil {
		return
	}
	type bucket struct {
		end        time.Time
		iface      string
		sent, recv int64
	}
	var bs []bucket
	cut := time.Now().Add(-merakiUsageLag)
	for _, b := range rows(v) {
		end, err := time.Parse(time.RFC3339, str(b["endTime"]))
		if err != nil || end.After(cut) {
			continue
		}
		for _, u := range rows(b["byInterface"]) {
			bs = append(bs, bucket{end, str(u["interface"]), num(u["sent"]), num(u["received"])})
		}
	}
	sort.SliceStable(bs, func(i, j int) bool { return bs[i].end.Before(bs[j].end) })
	merakiUsage.Lock()
	defer merakiUsage.Unlock()
	for _, b := range bs {
		key := m.ckey + "|" + m.serial + "|" + b.iface
		acc := merakiUsage.m[key]
		if acc == nil {
			acc = &usageAcc{last: b.end}
			merakiUsage.m[key] = acc
			// the first look: the total starts here, with what is already counted not added
			for _, o := range bs {
				if o.iface == b.iface && o.end.After(acc.last) {
					acc.last = o.end
				}
			}
			continue
		}
		if b.end.After(acc.last) {
			acc.in += b.recv
			acc.out += b.sent
			acc.last = b.end
		}
	}
	for i := range ports {
		if acc := merakiUsage.m[m.ckey+"|"+m.serial+"|"+ports[i].Name]; acc != nil {
			ports[i].Counters.InOctets, ports[i].Counters.OutOctets = acc.in, acc.out
		}
	}
}

var merakiUsageLag = 90 * time.Second

// Resources of one Meraki device: what the dashboard says of it, as two sensors (a security appliance or an access point has no
// CPU or memory in the API).  The status is the dashboard's word, so that a device that is offline shows so in Health, the sensors
// and the fleet counts.
func (m *meraki) Resources(ctx context.Context) (Resources, error) {
	var r Resources
	if m.serial == "" {
		return r, ErrUnsupported
	}
	org, err := m.orgID(ctx)
	if err != nil {
		return r, err
	}
	v, err := m.get(ctx, "/organizations/"+org+"/devices/statuses?perPage=1000&serials%5B%5D="+url.QueryEscape(m.serial))
	if err != nil {
		return r, err
	}
	for _, d := range rows(v) {
		if !strings.EqualFold(str(d["serial"]), m.serial) {
			continue
		}
		st := strings.ToLower(str(d["status"]))
		state := map[string]string{"online": "ok", "alerting": "warn", "dormant": "warn", "offline": "bad"}[st]
		if state == "" {
			state = "warn"
		}
		r.Sensors = append(r.Sensors, Sensor{Name: "Meraki status", Kind: "status", State: state, Raw: redactMap(d)})
		if t, err := time.Parse(time.RFC3339, str(d["lastReportedAt"])); err == nil {
			age := float64(time.Since(t) / time.Second)
			if age < 0 {
				age = 0
			}
			r.Sensors = append(r.Sensors, Sensor{Name: "Last reported to the dashboard", Kind: "age", State: "ok", Reading: &age, Units: "s"})
		}
	}
	// a security appliance: its utilization, and the loss and latency of each uplink to a destination (option loss_ip, 8.8.8.8)
	if dv, err := m.get(ctx, "/devices/"+m.serial); err == nil {
		model := strings.ToUpper(str(dv.(map[string]any)["model"]))
		if strings.HasPrefix(model, "MX") || strings.HasPrefix(model, "Z") || strings.HasPrefix(model, "VMX") {
			r.Sensors = append(r.Sensors, m.applianceSensors(ctx, org)...)
		}
		if strings.HasPrefix(model, "MR") || strings.HasPrefix(model, "CW") {
			r.Sensors = append(r.Sensors, m.wirelessSensors(ctx, org)...)
		}
	}
	return r, nil
}

// wirelessSensors of an access point: for each band its channel and its transmit power (the first SSID that is broadcasting on it), and
// the channel utilization (total, Wi-Fi and other) of the last ten minutes.  A read that fails is left out.
func (m *meraki) wirelessSensors(ctx context.Context, org string) []Sensor {
	var out []Sensor
	if v, err := m.get(ctx, "/devices/"+m.serial+"/wireless/status"); err == nil {
		if o, ok := v.(map[string]any); ok {
			seen := map[string]bool{}
			for _, b := range rows(o["basicServiceSets"]) {
				band := str(b["band"])
				if band == "" || seen[band] || b["broadcasting"] == false || b["enabled"] == false {
					continue
				}
				seen[band] = true
				if ch := num(b["channel"]); ch > 0 {
					c := float64(ch)
					out = append(out, Sensor{Name: band + " channel", Kind: "channel", State: "ok", Reading: &c, Raw: map[string]any{"width": str(b["channelWidth"])}})
				}
				if f := strings.Fields(str(b["power"])); len(f) > 0 {
					if w, err := strconv.ParseFloat(f[0], 64); err == nil {
						out = append(out, Sensor{Name: band + " transmit power", Kind: "power", State: "ok", Reading: &w, Units: "dBm"})
					}
				}
			}
		}
	}
	if v, err := m.get(ctx, "/organizations/"+org+"/wireless/devices/channelUtilization/byDevice?serials%5B%5D="+url.QueryEscape(m.serial)+"&timespan=600&interval=600"); err == nil {
		for _, d := range rows(v) {
			if !strings.EqualFold(str(d["serial"]), m.serial) {
				continue
			}
			for _, b := range rows(d["byBand"]) {
				band := str(b["band"])
				tot, ok := b["total"].(map[string]any)
				if !ok || band == "" {
					continue
				}
				p, ok := tot["percentage"].(float64)
				if !ok {
					continue
				}
				state := "ok"
				if p > 90 {
					state = "bad"
				} else if p > 70 {
					state = "warn"
				}
				raw := map[string]any{}
				for _, k := range []string{"wifi", "nonWifi"} {
					if x, ok := b[k].(map[string]any); ok {
						raw[k] = x["percentage"]
					}
				}
				if !strings.Contains(band, "GHz") {
					band += " GHz"
				}
				out = append(out, Sensor{Name: band + " channel utilization", Kind: "utilization", State: state, Reading: &p, Units: "%", Raw: raw})
			}
		}
	}
	return out
}

// applianceSensors: "Appliance utilization" (the dashboard's perfScore, a number as the dashboard gives it; only a primary appliance has
// one) and, for each uplink that is not down, its latency (ms) and loss (%) over the last few minutes.  A read that fails is left out.
func (m *meraki) applianceSensors(ctx context.Context, org string) []Sensor {
	var out []Sensor
	if v, err := m.get(ctx, "/devices/"+m.serial+"/appliance/performance"); err == nil {
		if o, ok := v.(map[string]any); ok {
			if _, has := o["perfScore"]; has {
				x := float64(num(o["perfScore"]))
				if f, ok := o["perfScore"].(float64); ok {
					x = f
				}
				out = append(out, Sensor{Name: "Appliance utilization", Kind: "load", State: "ok", Reading: &x, Raw: o})
			}
		}
	}
	ip := firstOf(strings.TrimSpace(m.d.Options["loss_ip"]), "8.8.8.8")
	if net.ParseIP(ip) == nil {
		ip = "8.8.8.8"
	}
	uv, err := m.get(ctx, "/organizations/"+org+"/appliance/uplink/statuses?perPage=1000&serials%5B%5D="+url.QueryEscape(m.serial))
	if err != nil {
		return out
	}
	for _, a := range rows(uv) {
		if !strings.EqualFold(str(a["serial"]), m.serial) {
			continue
		}
		for _, u := range rows(a["uplinks"]) {
			name, st := str(u["interface"]), str(u["status"])
			if name == "" || st == "failed" || st == "not connected" {
				continue
			}
			h, err := m.get(ctx, "/devices/"+m.serial+"/lossAndLatencyHistory?ip="+url.QueryEscape(ip)+"&uplink="+url.QueryEscape(name)+"&timespan=600&resolution=60")
			if err != nil {
				continue
			}
			l := rows(h)
			for i := len(l) - 1; i >= 0; i-- { // the newest sample that has a figure
				p := l[i]
				lat, hasLat := p["latencyMs"].(float64)
				loss, hasLoss := p["lossPercent"].(float64)
				if !hasLat && !hasLoss {
					continue
				}
				if hasLat {
					out = append(out, Sensor{Name: name + " latency to " + ip, Kind: "latency", State: "ok", Reading: &lat, Units: "ms"})
				}
				if hasLoss {
					state := "ok"
					if loss > 5 {
						state = "bad"
					} else if loss > 1 {
						state = "warn"
					}
					out = append(out, Sensor{Name: name + " loss to " + ip, Kind: "loss", State: state, Reading: &loss, Units: "%"})
				}
				break
			}
		}
	}
	return out
}

// switchPorts reads a switch's ports: their configuration and their live status.
func (m *meraki) switchPorts(ctx context.Context) ([]Port, error) {
	cfg, err := m.get(ctx, "/devices/"+m.serial+"/switch/ports")
	if err != nil {
		return nil, err
	}
	st := map[string]map[string]any{}
	// the status of each port with its traffic as the average of the last half hour (without a window the dashboard answers a day)
	v, err := m.get(ctx, "/devices/"+m.serial+"/switch/ports/statuses?timespan=1800")
	if err != nil {
		v, err = m.get(ctx, "/devices/"+m.serial+"/switch/ports/statuses")
	}
	if err == nil {
		for _, s := range rows(v) {
			st[str(s["portId"])] = s
		}
	}
	var out []Port
	for _, c := range rows(cfg) {
		id := str(c["portId"])
		s := st[id]
		i := Interface{Name: id, Description: strings.TrimSpace(str(c["name"]))}
		if en, ok := c["enabled"].(bool); ok {
			i.AdminUp = boolp(en)
		}
		if s != nil {
			i.OperUp = boolp(str(s["status"]) == "Connected")
			i.SpeedMbps = merakiSpeed(str(s["speed"]))
		}
		p := Port{Interface: i, Type: str(c["type"]), Properties: map[string]any{}}
		if s != nil {
			if t, ok := s["trafficInKbps"].(map[string]any); ok {
				p.Counters.InOctets, p.Counters.OutOctets = m.estimateCounters(id, kbps(t["recv"]), kbps(t["sent"]))
			}
			p.Duplex = strings.ToLower(str(s["duplex"]))
			for _, k := range []string{"isUplink", "errors", "warnings", "poe", "vlan", "clientCount", "trafficInKbps", "usageInKb", "powerUsageInWh"} {
				if x, ok := s[k]; ok {
					p.Properties[k] = x
				}
			}
		}
		out = append(out, p)
	}
	sort.Slice(out, func(i, j int) bool { return portLess(out[i].Name, out[j].Name) })
	// the switch's routed (layer 3) interfaces carry its addresses; a switch that routes nothing answers none or 400
	if v, err := m.get(ctx, "/devices/"+m.serial+"/switch/routing/interfaces"); err == nil {
		out = append(out, merakiRoutedPorts(v)...)
	}
	return out, nil
}

// merakiRoutedPorts are a Meraki switch's layer 3 interfaces as address-only ports: "Vlan10 users" with 10.0.10.1/24 and its
// IPv6 address.
func merakiRoutedPorts(v any) []Port {
	var out []Port
	for _, r := range rows(v) {
		vlan := ""
		if n := num(r["vlanId"]); n > 0 {
			vlan = strconv.FormatInt(n, 10)
		}
		i := Interface{Name: strings.TrimSpace("Vlan" + vlan + " " + str(r["name"]))}
		if ip := str(r["interfaceIp"]); ip != "" {
			if _, n, err := net.ParseCIDR(str(r["subnet"])); err == nil {
				ones, _ := n.Mask.Size()
				ip += "/" + strconv.Itoa(ones)
			}
			i.Addresses = append(i.Addresses, ip)
		}
		if v6, ok := r["ipv6"].(map[string]any); ok {
			if a := str(v6["address"]); a != "" {
				if pfx := str(v6["prefix"]); strings.Contains(pfx, "/") {
					a += pfx[strings.LastIndexByte(pfx, '/'):]
				}
				i.Addresses = append(i.Addresses, a)
			}
		}
		out = append(out, AddressOnlyPort(i, "routed interface"))
	}
	return out
}

func portLess(a, b string) bool {
	x, ea := strconv.Atoi(a)
	y, eb := strconv.Atoi(b)
	if ea == nil && eb == nil {
		return x < y
	}
	return a < b
}

// merakiSpeed reads "1 Gbps", "100 Mbps", "10 Gbps".
func merakiSpeed(s string) int64 {
	f := strings.Fields(s)
	if len(f) < 2 {
		return 0
	}
	n, err := strconv.ParseFloat(f[0], 64)
	if err != nil {
		return 0
	}
	switch strings.ToLower(f[1]) {
	case "gbps":
		return int64(n * 1000)
	case "mbps":
		return int64(n)
	}
	return 0
}

func (m *meraki) Ports(ctx context.Context) ([]Port, error) {
	if m.serial == "" {
		return nil, ErrUnsupported // name a device with the option serial
	}
	ps, err := m.switchPorts(ctx)
	var se *statusError
	if err != nil && errors.As(err, &se) && (se.Code == 400 || se.Code == 404) { // not a switch: an appliance, an access point...
		return m.otherPorts(ctx)
	}
	return ps, err
}

func (m *meraki) Neighbors(ctx context.Context) ([]Neighbor, error) {
	if m.serial == "" {
		return nil, ErrUnsupported
	}
	v, err := m.get(ctx, "/devices/"+m.serial+"/lldpCdp")
	if err != nil {
		return nil, err
	}
	o, _ := v.(map[string]any)
	ports, _ := o["ports"].(map[string]any)
	var out []Neighbor
	for id, p := range ports {
		pm, _ := p.(map[string]any)
		if l, ok := pm["lldp"].(map[string]any); ok {
			out = append(out, Neighbor{LocalPort: id, RemoteName: str(l["systemName"]), RemotePort: str(l["portId"]), RemoteAddr: str(l["managementAddress"]),
				RemoteDesc: str(l["systemDescription"]), Protocol: "lldp", Detail: redactMap(l)})
		}
		if c, ok := pm["cdp"].(map[string]any); ok {
			out = append(out, Neighbor{LocalPort: id, RemoteName: str(c["deviceId"]), RemotePort: str(c["portId"]), RemoteAddr: str(c["address"]), Protocol: "cdp", Detail: redactMap(c)})
		}
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].LocalPort != out[j].LocalPort {
			return portLess(out[i].LocalPort, out[j].LocalPort)
		}
		return out[i].Protocol < out[j].Protocol
	})
	return out, nil
}

// ActiveAlerts are the devices the dashboard says are offline or alerting (for the organization: all of them; with the option serial:
// that one).  A dormant device (silent for a long time) is not an alert.
func (m *meraki) ActiveAlerts(ctx context.Context) ([]string, error) {
	org, err := m.orgID(ctx)
	if err != nil {
		return nil, err
	}
	v, err := m.get(ctx, "/organizations/"+org+"/devices/statuses?perPage=1000")
	if err != nil {
		return nil, err
	}
	var out []string
	for _, d := range rows(v) {
		if m.serial != "" && !strings.EqualFold(str(d["serial"]), m.serial) {
			continue
		}
		if st := str(d["status"]); st == "offline" || st == "alerting" {
			out = append(out, firstOf(str(d["name"]), str(d["serial"]))+" "+st)
		}
	}
	return out, nil
}

func (m *meraki) Config(context.Context) (string, error) { return "", ErrUnsupported }

// ---- show NAME [network=ID] [serial=S] ----

var merakiShow = map[string]string{
	"networks":    "/organizations/{org}/networks?perPage=1000",
	"devices":     "/organizations/{org}/devices?perPage=1000",
	"statuses":    "/organizations/{org}/devices/statuses?perPage=1000",
	"uplinks":     "/organizations/{org}/appliance/uplink/statuses?perPage=1000",
	"inventory":   "/organizations/{org}/inventory/devices?perPage=1000",
	"changes":     "/organizations/{org}/configurationChanges?perPage=50",
	"clients":     "/networks/{network}/clients?perPage=100&timespan=3600",
	"ssids":       "/networks/{network}/wireless/ssids",
	"vlans":       "/networks/{network}/appliance/vlans",
	"firewall":    "/networks/{network}/appliance/firewall/l3FirewallRules",
	"device":      "/devices/{serial}",
	"switchports": "/devices/{serial}/switch/ports",
	"portstatus":  "/devices/{serial}/switch/ports/statuses",
	"lldp":        "/devices/{serial}/lldpCdp",
}

func merakiShowNames() string {
	var n []string
	for k := range merakiShow {
		n = append(n, k)
	}
	sort.Strings(n)
	return strings.Join(n, ", ")
}

// Show takes "show NAME [network=ID] [serial=SERIAL]": the dashboard reads above (org is the device's).
func (m *meraki) Show(ctx context.Context, cmd string) (string, error) {
	f := strings.Fields(cmd)
	if len(f) < 2 || !strings.EqualFold(f[0], "show") || strings.Contains(cmd, "|") {
		return "", errors.New("show NAME [network=ID] [serial=SERIAL], e.g. show networks; names: " + merakiShowNames())
	}
	p, ok := merakiShow[strings.ToLower(f[1])]
	if !ok {
		return "", fmt.Errorf("show %s: not a read the Meraki driver has; names: %s", f[1], merakiShowNames())
	}
	net, serial := "", m.serial
	for _, kv := range f[2:] {
		k, v, ok := strings.Cut(kv, "=")
		switch {
		case ok && k == "network" && merakiNetRE.MatchString(v):
			net = v
		case ok && k == "serial" && merakiSerialRE.MatchString(v):
			serial = strings.ToUpper(v)
		default:
			return "", fmt.Errorf("%q: use network=ID (L_… or N_…) or serial=Q2XX-XXXX-XXXX", kv)
		}
	}
	if strings.Contains(p, "{org}") {
		org, err := m.orgID(ctx)
		if err != nil {
			return "", err
		}
		p = strings.ReplaceAll(p, "{org}", org)
	}
	if strings.Contains(p, "{network}") {
		if net == "" {
			return "", fmt.Errorf("show %s needs network=ID (show networks lists them)", f[1])
		}
		p = strings.ReplaceAll(p, "{network}", net)
	}
	if strings.Contains(p, "{serial}") {
		if serial == "" {
			return "", fmt.Errorf("show %s needs serial=SERIAL (show devices lists them)", f[1])
		}
		p = strings.ReplaceAll(p, "{serial}", serial)
	}
	v, err := m.get(ctx, p)
	if err != nil {
		return "", err
	}
	b, _ := json.MarshalIndent(Redact(v), "", "  ")
	return RedactText(string(b)), nil
}

// ---- reading through the API ----

// merakiRead accepts a path of the dashboard API, with or without /api/v1: /organizations/…, /networks/… or /devices/….
func merakiRead(path string) (string, error) {
	p := strings.TrimPrefix(path, merakiBase)
	pp, q, _ := strings.Cut(p, "?")
	if _, err := url.ParseQuery(q); err != nil {
		return "", errors.New("path: the query is not valid")
	}
	if strings.Contains(pp, "..") || strings.ContainsAny(pp, "\r\n\x00 ") {
		return "", errors.New("path: not a path of the Meraki API")
	}
	first := strings.SplitN(strings.TrimPrefix(pp, "/"), "/", 2)[0]
	if !strings.HasPrefix(pp, "/") || first != "organizations" && first != "networks" && first != "devices" {
		return "", errors.New("path: Meraki is read at /organizations/…, /networks/… or /devices/… (see device_api_catalog)")
	}
	return p, nil
}

func (m *meraki) APIGet(ctx context.Context, path string) (any, bool, error) {
	p, err := merakiRead(path)
	if err != nil {
		return nil, false, err
	}
	b, err := m.do(ctx, http.MethodGet, p, nil)
	if err != nil {
		return nil, false, err
	}
	if len(strings.TrimSpace(string(b))) == 0 {
		return nil, false, nil
	}
	var v any
	if json.Unmarshal(b, &v) == nil {
		return Redact(v), false, nil
	}
	return string(b), true, nil
}

func (m *meraki) APICatalog(context.Context) (any, error) {
	return map[string]any{
		"how": "GET /organizations, /organizations/{id}/networks, /organizations/{id}/devices, /organizations/{id}/devices/statuses, /organizations/{id}/appliance/uplink/statuses, " +
			"/organizations/{id}/configurationChanges (what was changed, by whom), /networks/{id}/clients, /networks/{id}/wireless/ssids, /networks/{id}/appliance/vlans, " +
			"/devices/{serial}, /devices/{serial}/switch/ports, /devices/{serial}/lldpCdp. ?perPage=N (up to 1000 for most lists) and ?timespan=SECONDS narrow an answer; further pages are not fetched. " +
			"Only GET is sent. Administrators, SAML, SNMP, VPN and license paths are not read over MCP.",
		"examples": []string{"/organizations", "/organizations/{id}/networks", "/organizations/{id}/devices/statuses?perPage=1000", "/networks/{networkId}/clients?timespan=3600&perPage=100",
			"/devices/{serial}/switch/ports/statuses", "/networks/{networkId}/appliance/firewall/l3FirewallRules"},
	}, nil
}

func (m *meraki) Close(context.Context) { m.api.close() }
