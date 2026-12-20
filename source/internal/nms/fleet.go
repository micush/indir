package nms

import (
	"context"
	"encoding/json"
	"net/netip"
	"sort"
	"strconv"
	"strings"
)

// Fleet is a question put to every device the cluster polls at once: "which interfaces are down", "which BGP sessions are not
// established", "where is this MAC", "every serial number", "which devices could not be read, and why".  Each node answers for the
// newest snapshot it keeps of each device; the rows are the same as the device's own pages show.

// FleetWhat are the kinds of row a fleet question can ask for.
var FleetWhat = []string{"devices", "interfaces", "neighbors", "peers", "inventory", "macs", "arp", "vlans", "routes", "probes", "health", "sensors", "services", "tcp", "wireless", "errors", "subnets"}

// FleetReq is the question.  Words must all be in a row (any field, case ignored); Devices narrows to the devices whose name, platform,
// address or tags hold all of its words; State narrows by what a kind calls its state (see fleetState); Min is a percent for health.
type FleetReq struct {
	What    string   `json:"what"`
	Words   []string `json:"words,omitempty"`
	Devices []string `json:"devices,omitempty"`
	State   string   `json:"state,omitempty"`
	Min     float64  `json:"min,omitempty"`
	Max     int      `json:"max,omitempty"` // rows at most (a node's share; the merge cuts again)
}

// FleetDev is what one node found in one device.
type FleetDev struct {
	Device   string           `json:"device"`
	At       int64            `json:"at"`
	Light    bool             `json:"light,omitempty"` // the copy has no long tables: the rows of them are missing
	Platform string           `json:"platform,omitempty"`
	Rows     []map[string]any `json:"rows"`
}

// FleetReply is the merged answer.
type FleetReply struct {
	What      string           `json:"what"`
	Rows      []map[string]any `json:"rows"`
	Count     int              `json:"count"`             // rows found, before the cut
	Truncated bool             `json:"truncated"`         // there are more than Max
	Devices   int              `json:"devices"`           // devices looked at
	Partial   []string         `json:"partial,omitempty"` // devices whose copy here has no long tables (what asks for them is missing)
	Errors    []NodeError      `json:"node_errors,omitempty"`
}

const fleetMaxDefault, fleetMaxTop = 500, 5000

func asMap(v any) map[string]any {
	b, err := json.Marshal(v)
	if err != nil {
		return nil
	}
	var m map[string]any
	if json.Unmarshal(b, &m) != nil {
		return nil
	}
	return m
}

func rowText(m map[string]any) string {
	b, _ := json.Marshal(m)
	return strings.ToLower(string(b))
}

func hasAll(text string, words []string) bool {
	for _, w := range words {
		if !strings.Contains(text, w) {
			return false
		}
	}
	return true
}

func lowerWords(w []string) []string {
	var out []string
	for _, x := range w {
		if x = strings.ToLower(strings.TrimSpace(x)); x != "" {
			out = append(out, x)
		}
	}
	return out
}

func boolOf(m map[string]any, k string) (v, ok bool) {
	v, ok = m[k].(bool)
	return
}

// fleetState says whether a row has the state asked for.  interfaces: up, down (admin up, oper down), admin_down; peers: up, down (not
// switched off), admin_down; probes, tcp: ok, failing; services: running, stopped; sensors: ok, bad; the others: the row's "state" or
// "status" holds the word.
func fleetState(what string, m map[string]any, want string) bool {
	want = strings.ToLower(want)
	if want == "" {
		return true
	}
	switch what {
	case "interfaces":
		oper, operKnown := boolOf(m, "oper_up")
		admin, adminKnown := boolOf(m, "admin_up")
		switch want {
		case "up":
			return oper
		case "down":
			return operKnown && !oper && (!adminKnown || admin)
		case "admin_down":
			return adminKnown && !admin
		}
	case "peers":
		up, _ := boolOf(m, "up")
		off, _ := boolOf(m, "admin_down")
		switch want {
		case "up":
			return up
		case "down":
			return !up && !off
		case "admin_down":
			return off
		}
	case "probes", "tcp":
		st, _ := m["state"].(string)
		st = strings.ToLower(st)
		good := st == "ok" || st == "open" || st == "up" || st == "success" || st == "reachable"
		switch want {
		case "ok":
			return good
		case "failing", "bad", "down":
			return !good && st != ""
		}
	case "services":
		up, _ := boolOf(m, "up")
		switch want {
		case "running", "up", "ok":
			return up
		case "stopped", "down", "bad":
			return !up
		}
	case "sensors":
		st, _ := m["state"].(string)
		st = strings.ToLower(st)
		good := st == "" || st == "ok" || st == "normal" || st == "up" || st == "present"
		switch want {
		case "ok":
			return good
		case "bad", "problem", "problems":
			return !good
		}
	}
	for _, k := range []string{"state", "status"} {
		if s, ok := m[k].(string); ok && strings.EqualFold(s, want) {
			return true
		}
	}
	return false
}

// fleetRoutes: a route is wanted when it is the address's (or prefix's) own, or holds it, or is inside it; else when the words are in it.
func fleetRoute(m map[string]any, q string) bool {
	if q == "" {
		return true
	}
	p, _ := m["prefix"].(string)
	pp, err := netip.ParsePrefix(p)
	if err != nil {
		return strings.Contains(rowText(m), q)
	}
	if a, err := netip.ParseAddr(q); err == nil {
		return pp.Contains(a.Unmap())
	}
	if w, err := netip.ParsePrefix(q); err == nil {
		return pp.Overlaps(w)
	}
	return strings.Contains(rowText(m), q)
}

// fleetRows are the rows a snapshot has of a kind, before narrowing.
func fleetRows(sn *Snapshot, what string) []any {
	var out []any
	add := func(v any) { out = append(out, v) }
	switch what {
	case "interfaces":
		for _, p := range sn.Ports {
			m := asMap(p.Interface)
			if m == nil {
				continue
			}
			if p.Type != "" {
				m["type"] = p.Type
			}
			if p.MTU > 0 {
				m["mtu"] = p.MTU
			}
			c := p.Counters
			for k, v := range map[string]int64{"in_errors": c.InErrors, "out_errors": c.OutErrors, "in_discards": c.InDiscards, "out_discards": c.OutDiscards, "flaps": c.Flaps} {
				if v > 0 {
					m[k] = v
				}
			}
			add(m)
		}
	case "subnets":
		for _, p := range sn.Ports {
			for _, a := range p.Addresses {
				pf, err := netip.ParsePrefix(strings.TrimSpace(a))
				ad := pf.Addr().Unmap()
				if err != nil || !usable(ad) {
					continue
				}
				if ad.Is4() && pf.Bits() > 32 {
					continue
				}
				bits := pf.Bits()
				if pf.Addr().Is4In6() {
					bits -= 96
				}
				net := netip.PrefixFrom(ad, bits).Masked()
				st := "up"
				switch {
				case p.AdminUp != nil && !*p.AdminUp:
					st = "admin_down"
				case p.OperUp != nil && !*p.OperUp:
					st = "down"
				}
				fam := "IPv6"
				if ad.Is4() {
					fam = "IPv4"
				}
				add(map[string]any{"prefix": net.String(), "address": ad.String(), "bits": bits, "family": fam, "interface": p.Name, "state": st})
			}
		}
	case "neighbors":
		for _, n := range sn.Neighbors {
			n.Detail = nil
			add(n)
		}
	case "peers":
		if sn.Peers != nil {
			for _, p := range sn.Peers.Peers {
				add(p)
			}
		}
	case "inventory":
		for _, c := range sn.Inventory {
			add(c)
		}
	case "macs":
		if sn.L2 != nil {
			for _, e := range sn.L2.MACs {
				add(e)
			}
		}
	case "arp":
		if sn.L2 != nil {
			for _, e := range sn.L2.ARP {
				add(e)
			}
		}
	case "vlans":
		if sn.L2 != nil {
			for _, v := range sn.L2.VLANs {
				v.Raw = nil
				add(v)
			}
		}
	case "routes":
		for _, r := range sn.Routes {
			r.Raw = nil
			add(r)
		}
	case "probes":
		for _, p := range sn.Probes {
			add(p)
		}
	case "health":
		if r := sn.Resources; r != nil {
			m := map[string]any{}
			if r.CPU != nil {
				m["cpu_percent"] = r.CPU.Level()
			}
			var mem []map[string]any
			for _, x := range r.Memory {
				mem = append(mem, asMap(x))
			}
			if len(mem) > 0 {
				m["memory"] = mem
			}
			var st []map[string]any
			for _, x := range r.Storage {
				st = append(st, asMap(x))
			}
			if len(st) > 0 {
				m["storage"] = st
			}
			if r.HA != "" {
				m["ha"] = r.HA
			}
			add(m)
		}
	case "sensors":
		if sn.Resources != nil {
			for _, s := range sn.Resources.Sensors {
				s.Raw = nil
				add(s)
			}
		}
	case "services":
		for _, s := range sn.Services {
			add(s)
		}
	case "tcp":
		for _, p := range sn.PortChecks {
			add(p)
		}
	case "wireless":
		if sn.Wireless != nil && sn.Wireless.Protocols["self"] == nil { // an access point's own reading repeats its controller's
			if m := asMap(sn.Wireless); m != nil {
				for k, v := range m {
					if l, ok := v.([]any); ok {
						for _, e := range l {
							if em, ok := e.(map[string]any); ok {
								em["list"] = k
								add(em)
							}
						}
					}
				}
			}
		}
	case "errors":
		for k, v := range sn.Errors {
			add(map[string]any{"read": k, "error": v})
		}
		if sn.RoutesErr != "" {
			add(map[string]any{"read": "routes", "error": sn.RoutesErr})
		}
		if sn.L2Err != "" {
			add(map[string]any{"read": "l2", "error": sn.L2Err})
		}
	}
	return out
}

// fleetHere is this node's part of a fleet question.
func (s *Service) fleetHere(r FleetReq) []FleetDev {
	words, devw := lowerWords(r.Words), lowerWords(r.Devices)
	max := r.Max
	if max < 1 || max > fleetMaxTop {
		max = fleetMaxDefault
	}
	var out []FleetDev
	found := 0
	snaps := s.Store.SnapshotsForSearch()
	sort.Slice(snaps, func(i, j int) bool { return snaps[i].Device < snaps[j].Device })
	current := s.inventoryNames()
	for _, sn := range snaps {
		if current != nil && !current[sn.Device] {
			continue // the store keeps a deleted or renamed device's last poll: it is not a device any more
		}
		s.mu.Lock()
		if st := s.devs[sn.Device]; st != nil && st.last != nil && st.last.At >= sn.At {
			sn = st.last
		}
		s.mu.Unlock()
		if len(devw) > 0 {
			hay := strings.ToLower(sn.Device)
			if sn.Facts != nil {
				b, _ := json.Marshal(sn.Facts)
				hay += " " + strings.ToLower(string(b))
			}
			hay += " " + strings.ToLower(sn.IP)
			if !hasAll(hay, devw) {
				continue
			}
		}
		fd := FleetDev{Device: sn.Device, At: sn.At, Light: sn.Light}
		if r.What == "devices" {
			continue
		}
		routeQ := ""
		if r.What == "routes" && len(words) == 1 {
			routeQ = words[0]
		}
		for _, row := range fleetRows(sn, r.What) {
			m, _ := row.(map[string]any)
			if m == nil {
				m = asMap(row)
			}
			if m == nil || !fleetState(r.What, m, r.State) {
				continue
			}
			if r.What == "routes" {
				if routeQ != "" && !fleetRoute(m, routeQ) {
					continue
				}
				if routeQ == "" && !hasAll(rowText(m), words) {
					continue
				}
			} else if len(words) > 0 && !hasAll(strings.ToLower(sn.Device)+" "+rowText(m), words) {
				continue
			}
			if r.What == "health" && r.Min > 0 {
				hi, _ := m["cpu_percent"].(float64)
				for _, k := range []string{"memory", "storage"} {
					if l, ok := m[k].([]map[string]any); ok {
						for _, x := range l {
							if p, _ := x["used_percent"].(float64); p > hi {
								hi = p
							}
						}
					}
				}
				if hi < r.Min {
					continue
				}
			}
			m["device"] = sn.Device
			fd.Rows = append(fd.Rows, m)
			if found++; found >= max {
				break
			}
		}
		if len(fd.Rows) > 0 || fd.Light {
			out = append(out, fd)
		}
		if found >= max {
			break
		}
	}
	return out
}

// Fleet asks every node and merges: of each device the newest, whole copy wins.
func (s *Service) Fleet(ctx context.Context, r FleetReq) (FleetReply, error) {
	rep := FleetReply{What: r.What, Rows: []map[string]any{}}
	max := r.Max
	if max < 1 || max > fleetMaxTop {
		max = fleetMaxDefault
	}
	if r.What == "devices" {
		return rep, nil
	}
	r.Max = fleetMaxTop
	reps, errs := s.fan(ctx, queryMsg{Op: "fleet", Fleet: &r}, queryTimeout)
	rep.Errors = errs
	best := map[string]FleetDev{}
	for _, x := range reps {
		for _, fd := range x.Fleet {
			o, ok := best[fd.Device]
			if !ok || (o.Light && !fd.Light) || (o.Light == fd.Light && fd.At > o.At) {
				best[fd.Device] = fd
			}
		}
	}
	names := make([]string, 0, len(best))
	for n := range best {
		names = append(names, n)
	}
	sort.Strings(names)
	var gwOf map[string][]string
	if r.What == "subnets" {
		gwOf = s.gatewaysOf()
	}
	for _, n := range names {
		fd := best[n]
		if fd.Light {
			rep.Partial = append(rep.Partial, n)
		}
		for _, m := range fd.Rows {
			if gw := gwOf[n]; len(gw) > 0 {
				m["gateways"] = gw
			}
			rep.Count++
			if len(rep.Rows) < max {
				rep.Rows = append(rep.Rows, m)
			} else {
				rep.Truncated = true
			}
		}
	}
	rep.Devices = len(best)
	return rep, nil
}

// gatewaysOf names the gateways of each device, as the GUI does: the label, else the first address, else "gateway N".
func (s *Service) gatewaysOf() map[string][]string {
	_, _, groups := s.inventory()
	out := map[string][]string{}
	for _, g := range groups {
		name := g.Name
		if name == "" {
			name, _, _ = strings.Cut(g.VIP4, "/")
		}
		if name == "" {
			name, _, _ = strings.Cut(g.VIP6, "/")
		}
		if name == "" {
			name = "gateway " + strconv.Itoa(g.GroupID)
		}
		for _, d := range g.Devices {
			out[d] = append(out[d], name)
		}
	}
	return out
}

// inventoryNames are the devices of the inventory, nil when there is no inventory to ask (nothing is left out then).
func (s *Service) inventoryNames() map[string]bool {
	devs, _, _ := s.inventory()
	if len(devs) == 0 {
		return nil
	}
	out := make(map[string]bool, len(devs))
	for _, d := range devs {
		out[d.Name] = true
	}
	return out
}
