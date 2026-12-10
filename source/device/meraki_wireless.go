package device

import (
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Wireless of Meraki (the Wireless tab).  An access point (option serial, a model MR or CW): itself as one entry with its radios
// (the channel and power of the SSIDs it broadcasts, the channel utilization of the last ten minutes) and the wireless clients that
// are on it now.  The organization: every access point it has, with the dashboard's status and the utilization of its radios; its
// clients are read on each access point's own device.  The entries have the shape the controller drivers use (protocols aps and
// clients), so the one tab draws them all.

// merakiClientsCache keeps a network's client list for a little under a poll: every access point of a network asks for the same list.
var merakiClientsCache = struct {
	sync.Mutex
	m map[string]merakiClientsEntry
}{m: map[string]merakiClientsEntry{}}

type merakiClientsEntry struct {
	at   time.Time
	rows []map[string]any
}

const merakiClientsLife = 45 * time.Second

// networkClients are the wireless clients of a network seen in the last 15 minutes (the dashboard gives at most 1000).
func (m *meraki) networkClients(ctx context.Context, net string) ([]map[string]any, error) {
	key := m.lkey + "|" + net
	merakiClientsCache.Lock()
	e, ok := merakiClientsCache.m[key]
	merakiClientsCache.Unlock()
	if ok && time.Since(e.at) < merakiClientsLife {
		return e.rows, nil
	}
	v, err := m.get(ctx, "/networks/"+url.PathEscape(net)+"/clients?timespan=900&perPage=1000&recentDeviceConnections%5B%5D=Wireless")
	if err != nil {
		return nil, err
	}
	l := rows(v)
	merakiClientsCache.Lock()
	for k, x := range merakiClientsCache.m { // what nobody asked for lately goes
		if time.Since(x.at) > 10*time.Minute {
			delete(merakiClientsCache.m, k)
		}
	}
	merakiClientsCache.m[key] = merakiClientsEntry{at: time.Now(), rows: l}
	merakiClientsCache.Unlock()
	return l, nil
}

// radioType is "2G", "5G" or "6G" for a band as the dashboard words it ("2.4 GHz", "5", "6 GHz").
func radioType(band string) string {
	b := strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(strings.ToLower(band)), "ghz"))
	switch {
	case strings.HasPrefix(b, "2"):
		return "2G"
	case strings.HasPrefix(b, "5"):
		return "5G"
	case strings.HasPrefix(b, "6"):
		return "6G"
	}
	return ""
}

// utilization of the radios of access points over the last ten minutes: serial → radio type → percent.
func (m *meraki) utilization(ctx context.Context, org string, serial string) map[string]map[string]float64 {
	path := "/organizations/" + org + "/wireless/devices/channelUtilization/byDevice?perPage=1000&timespan=600&interval=600"
	if serial != "" {
		path += "&serials%5B%5D=" + url.QueryEscape(serial)
	}
	out := map[string]map[string]float64{}
	v, err := m.get(ctx, path)
	if err != nil {
		return out
	}
	for _, d := range rows(v) {
		sn := strings.ToUpper(str(d["serial"]))
		for _, b := range rows(d["byBand"]) {
			tot, _ := b["total"].(map[string]any)
			p, ok := tot["percentage"].(float64)
			rt := radioType(str(b["band"]))
			if !ok || rt == "" {
				continue
			}
			if out[sn] == nil {
				out[sn] = map[string]float64{}
			}
			out[sn][rt] = p
		}
	}
	return out
}

// Wireless is read in the shape the other controllers give (what a JSON answer decodes to: lists of objects, numbers as float64), which
// the change events compare.
func (m *meraki) Wireless(ctx context.Context) (Wireless, error) {
	w, err := m.wireless(ctx)
	if err != nil {
		return w, err
	}
	b, err := json.Marshal(w)
	if err != nil {
		return Wireless{}, err
	}
	var out Wireless
	if err := json.Unmarshal(b, &out); err != nil {
		return Wireless{}, err
	}
	return out, nil
}

func (m *meraki) wireless(ctx context.Context) (Wireless, error) {
	org, err := m.orgID(ctx)
	if err != nil {
		return Wireless{}, err
	}
	if m.serial == "" {
		return m.orgWireless(ctx, org)
	}
	dv, err := m.get(ctx, "/devices/"+m.serial)
	if err != nil {
		return Wireless{}, err
	}
	d, _ := dv.(map[string]any)
	model := strings.ToUpper(str(d["model"]))
	if !strings.HasPrefix(model, "MR") && !strings.HasPrefix(model, "CW") {
		return Wireless{}, ErrUnsupported
	}
	name := str(d["name"])
	if name == "" {
		name = m.serial
	}
	ap := map[string]any{"name": name, "wtp_id": m.serial, "model": str(d["model"]), "location": str(d["address"]), "os_version": str(d["firmware"]), "ip": str(d["lanIp"]), "mac": str(d["mac"])}
	un := map[string]string{}
	if v, err := m.get(ctx, "/organizations/"+org+"/devices/statuses?perPage=1000&serials%5B%5D="+url.QueryEscape(m.serial)); err == nil {
		for _, s := range rows(v) {
			if strings.EqualFold(str(s["serial"]), m.serial) {
				ap["connection_state"] = str(s["status"])
			}
		}
	}
	// the radios: the first SSID broadcasting on a band gives its channel and power; every SSID's band and channel is kept to place the clients
	type bss struct{ rt, ch string }
	bySSID := map[string]bss{}
	var radios []map[string]any
	seen := map[string]bool{}
	if v, err := m.get(ctx, "/devices/"+m.serial+"/wireless/status"); err != nil {
		un["radios"] = err.Error()
	} else if o, ok := v.(map[string]any); ok {
		for _, b := range rows(o["basicServiceSets"]) {
			rt := radioType(str(b["band"]))
			if rt == "" || b["broadcasting"] == false || b["enabled"] == false {
				continue
			}
			ch := num(b["channel"])
			if _, dup := bySSID[str(b["ssidName"])]; !dup {
				bySSID[str(b["ssidName"])] = bss{rt, strconv.FormatInt(ch, 10)}
			}
			if seen[rt] {
				continue
			}
			seen[rt] = true
			r := map[string]any{"radio_id": len(radios), "radio_type": rt, "mode": "AP", "oper_chan": ch}
			if f := strings.Fields(str(b["power"])); len(f) > 0 {
				if w, err := strconv.ParseFloat(f[0], 64); err == nil {
					r["oper_txpower"] = w
				}
			}
			if cw := str(b["channelWidth"]); cw != "" {
				r["channel_width"] = cw
			}
			radios = append(radios, r)
		}
	}
	util := m.utilization(ctx, org, m.serial)[strings.ToUpper(m.serial)]
	for _, r := range radios {
		if p, ok := util[str(r["radio_type"])]; ok {
			r["channel_utilization_percent"] = p
		}
	}
	// the clients on this access point now
	var clients []map[string]any
	if net := str(d["networkId"]); net != "" {
		cl, err := m.networkClients(ctx, net)
		if err != nil {
			un["clients"] = err.Error()
		}
		perBand := map[string]int{}
		for _, c := range cl {
			if !strings.EqualFold(str(c["recentDeviceSerial"]), m.serial) && !strings.EqualFold(str(c["recentDeviceMac"]), str(d["mac"])) {
				continue
			}
			if c["status"] != nil && !strings.EqualFold(str(c["status"]), "Online") {
				continue
			}
			ssid := str(c["ssid"])
			if ssid == "" {
				continue
			}
			host := str(c["description"])
			for _, k := range []string{"dhcpHostName", "mdnsName"} {
				if host == "" {
					host = str(c[k])
				}
			}
			cm := map[string]any{"hostname": host, "ip": str(c["ip"]), "mac": str(c["mac"]), "wtp_name": name, "wtp_id": m.serial, "ssid": ssid, "manufacturer": str(c["manufacturer"]), "os": str(c["os"]), "user": str(c["user"]), "vlan": str(c["vlan"])}
			if b, ok := bySSID[ssid]; ok {
				cm["radio_type"], cm["channel"] = b.rt, b.ch
				perBand[b.rt]++
			}
			if u, ok := c["usage"].(map[string]any); ok { // kilobytes over the last 15 minutes
				if f, ok := u["recv"].(float64); ok {
					cm["bytes_rx"] = f * 1024
				}
				if f, ok := u["sent"].(float64); ok {
					cm["bytes_tx"] = f * 1024
				}
			}
			clients = append(clients, cm)
		}
		for _, r := range radios {
			r["client_count"] = perBand[str(r["radio_type"])]
		}
	}
	ap["clients"] = len(clients)
	ap["radio"] = radios
	sort.SliceStable(clients, func(i, j int) bool {
		return str(clients[i]["ssid"])+str(clients[i]["hostname"]) < str(clients[j]["ssid"])+str(clients[j]["hostname"])
	})
	return Wireless{Protocols: map[string]any{"aps": []map[string]any{ap}, "clients": clients}, Unavailable: orNil(un)}, nil
}

// orgWireless: every access point of the organization with the dashboard's status and the utilization of its radios.
func (m *meraki) orgWireless(ctx context.Context, org string) (Wireless, error) {
	v, err := m.get(ctx, "/organizations/"+org+"/devices/statuses?perPage=1000&productTypes%5B%5D=wireless")
	if err != nil {
		return Wireless{}, err
	}
	list := rows(v)
	if len(list) == 0 {
		return Wireless{}, ErrUnsupported // no access point: no Wireless tab
	}
	util := m.utilization(ctx, org, "")
	var aps []map[string]any
	for _, s := range list {
		ap := map[string]any{"name": firstOf(str(s["name"]), str(s["serial"])), "wtp_id": str(s["serial"]), "model": str(s["model"]), "ip": str(s["lanIp"]), "mac": str(s["mac"]), "connection_state": str(s["status"])}
		var radios []map[string]any
		var types []string
		for rt := range util[strings.ToUpper(str(s["serial"]))] {
			types = append(types, rt)
		}
		sort.Strings(types)
		for i, rt := range types {
			radios = append(radios, map[string]any{"radio_id": i, "radio_type": rt, "mode": "AP", "channel_utilization_percent": util[strings.ToUpper(str(s["serial"]))][rt]})
		}
		ap["radio"] = radios
		aps = append(aps, ap)
	}
	sort.Slice(aps, func(i, j int) bool {
		return strings.ToLower(str(aps[i]["name"])) < strings.ToLower(str(aps[j]["name"]))
	})
	return Wireless{Protocols: map[string]any{"aps": aps}, Unavailable: map[string]string{"clients": fmt.Sprintf("read on an access point's own device (create it from Inventory with Create device): %d access points here", len(aps))}}, nil
}

func orNil(m map[string]string) map[string]string {
	if len(m) == 0 {
		return nil
	}
	return m
}
