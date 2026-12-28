package nms

import (
	"context"
	"errors"
	"fmt"
	"net/netip"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"

	"indir/device"
	"indir/internal/core"
)

// The descriptions of the interfaces, written from what is connected: the neighbor LLDP names, else the one CDP names, else the one
// host whose address ARP has at the port, by its reverse name.  Only an empty description is filled, and one that this wrote is kept
// up to date; one written by hand is never changed.  A port that was offline for the days that are set loses its description,
// whoever wrote it.  The count of the days starts when this first sees the port offline with that text, and starts again when the port
// was up, when the text changed, or when the device was not looked at for a day: a description goes only after all of the days
// were seen.

const (
	ifDescWorkers  = 4
	ifDescDevice   = 10 * time.Minute // for all the changes of one device
	ifDescRetry    = 24 * time.Hour   // a port that refused a text is not given the same one again before that
	ifDescGap      = 24 * time.Hour
	ifDescHosts    = 3 // a port with more addresses than this behind it leads to more than a host
	ifDescIPs      = 4 // a MAC address that answers for more than this is a router's
	ifDescLookups  = 3 * time.Second
	ifDescPortsAge = 30 * time.Minute
	ifDescL2Age    = 24 * time.Hour
)

// noHostIf are interfaces that many hosts are behind, or none.
var noHostIf = regexp.MustCompile(`(?i)^(vlan|vl\d|bdi|bvi|irb|svi|loopback|lo\d*$|lo\.|tunnel|tu\d|vxlan|nve|null|mgmt-vrf|docker|br-|virbr|veth|cni|flannel|cali|self )`)

// descMax is the longest description this writes for a platform.
func descMax(platform string) int {
	if platform == "aoscx" {
		return 64
	}
	return 120
}

type descWant struct {
	text, from string
}

// neighborText is the description of a port from its LLDP or CDP neighbors.  several has their names when there is more than one, and
// no one of them to name the port by.
func neighborText(rule *core.IfDescRule, nb []device.Neighbor, dev, ifname string, max int) (w descWant, several []string) {
	for _, proto := range []string{"lldp", "cdp"} {
		one, several := pickNeighbor(nb, proto)
		if several != nil {
			return descWant{from: proto}, several
		}
		if one == nil || strings.TrimSpace(rule.Neighbor) == "" {
			continue
		}
		full, short := hostWords(one.RemoteName)
		t := core.IfDescText(rule.Neighbor, map[string]string{"neighbor": short, "neighbor_fqdn": full, "neighbor_port": remotePort(one), "neighbor_ip": one.RemoteAddr,
			"protocol": strings.ToUpper(proto), "host": shortName(dev), "interface": ifname}, max)
		if t != "" {
			return descWant{t, proto}, nil
		}
	}
	return descWant{}, nil
}

// remotePort is the neighbor's port, "" when it has no name.
func remotePort(n *device.Neighbor) string {
	port := strings.TrimSpace(n.RemotePort)
	if macKey(port) != "" { // a host that names its port by its address: how it describes the port says more
		if port = portDescr(n.Detail); macKey(port) != "" {
			return ""
		}
	}
	return port
}

// pickNeighbor is the neighbor a protocol has at a port: the only one with a name, or the only switch or router when all the others
// are known to be phones, access points or hosts.  Otherwise it is none, and several has the names.
func pickNeighbor(nb []device.Neighbor, proto string) (one *device.Neighbor, several []string) {
	var l []*device.Neighbor
next:
	for i, n := range nb {
		name := strings.TrimSpace(n.RemoteName)
		if !strings.EqualFold(n.Protocol, proto) || name == "" || macKey(name) != "" {
			continue
		}
		for _, x := range l { // the same one twice
			if strings.EqualFold(strings.TrimSpace(x.RemoteName), name) && device.CanonPort(x.RemotePort) == device.CanonPort(n.RemotePort) {
				continue next
			}
		}
		l = append(l, &nb[i])
	}
	if len(l) == 0 {
		return nil, nil
	}
	if len(l) == 1 {
		return l[0], nil
	}
	sure := true
	for _, n := range l {
		switch neighborKind(n) {
		case kindSwitch:
			if one != nil {
				sure = false
			}
			one = n
		case kindUnknown:
			sure = false
		}
	}
	if sure && one != nil {
		return one, nil
	}
	for _, n := range l {
		_, short := hostWords(n.RemoteName)
		several = append(several, strings.TrimSpace(short+" "+remotePort(n)))
	}
	sort.Strings(several)
	return nil, several
}

const (
	kindUnknown = iota
	kindSwitch  // or a router
	kindEnd     // a phone, an access point, a host
)

var capWordRE = regexp.MustCompile(`[^a-z]+`)

// neighborKind is what a neighbor says it is, by the capabilities it announces.  A phone or an access point also calls itself a bridge.
func neighborKind(n *device.Neighbor) int {
	enabled, all := map[string]bool{}, map[string]bool{}
	capWords(n.Detail, "", enabled, all)
	words := enabled // what it does; else what it could do
	if len(words) == 0 {
		words = all
	}
	cdp := strings.EqualFold(n.Protocol, "cdp")
	kind := kindUnknown
	for w := range words {
		switch w {
		case "telephone", "phone", "t", "wlan", "wlanaccesspoint", "accesspoint", "w", "transbridge", "station", "stationonly", "host", "p", "h", "docsis", "docsiscabledevice":
			return kindEnd
		case "s":
			if !cdp { // a station in LLDP, a switch in CDP
				return kindEnd
			}
			kind = kindSwitch
		case "bridge", "macbridge", "b", "router", "r", "switch":
			kind = kindSwitch
		}
	}
	return kind
}

// capWords collects the capabilities in what a device reported of a neighbor.  Each platform has its own shape: a text ("Bridge, Router",
// "B, R"), a list, an object with a key for each, or lldpctl's list of {type, enabled}.
func capWords(v any, key string, enabled, all map[string]bool) {
	in := key != ""
	put := func(w string) {
		w = capWordRE.ReplaceAllString(strings.ToLower(w), "")
		if w == "" {
			return
		}
		all[w] = true
		if strings.Contains(key, "enabled") {
			enabled[w] = true
		}
	}
	switch t := v.(type) {
	case map[string]any:
		if typ, ok := t["type"].(string); ok && in { // lldpctl
			on, has := t["enabled"].(bool)
			put(typ)
			if has && on {
				enabled[capWordRE.ReplaceAllString(strings.ToLower(typ), "")] = true
			}
			return
		}
		for k, x := range t {
			lk := strings.ToLower(k)
			switch {
			case strings.Contains(lk, "capab"):
				capWords(x, lk, enabled, all)
			case !in:
				capWords(x, "", enabled, all)
			case lk == "data" || lk == "value" || strings.Contains(lk, "enabled") || strings.Contains(lk, "supported") || strings.Contains(lk, "available"): // {"data": "Bridge Router"}, {"enabled": …}
				capWords(x, key+lk, enabled, all)
			default: // {"bridge": true, "router": false}, {"mac-bridge": [null]}
				if b, isBool := x.(bool); !isBool || b {
					put(k)
				}
			}
		}
	case []any:
		for _, x := range t {
			capWords(x, key, enabled, all)
		}
	case string:
		if in {
			for _, w := range strings.FieldsFunc(t, func(r rune) bool { return r == ',' || r == ' ' || r == ';' || r == '(' || r == ')' }) {
				put(w)
			}
		}
	}
}

// portDescr is the port description in what a device reported of an LLDP neighbor, whatever the platform calls it.
func portDescr(v any) string {
	text := func(v any) string {
		for i := 0; i < 4; i++ { // Junos has it in [{"data": …}]
			switch t := v.(type) {
			case string:
				return strings.TrimSpace(t)
			case []any:
				if len(t) == 0 {
					return ""
				}
				v = t[0]
			case map[string]any:
				if v = t["data"]; v == nil {
					v = t["value"]
				}
			default:
				return ""
			}
		}
		return ""
	}
	switch t := v.(type) {
	case map[string]any:
		keys := make([]string, 0, len(t))
		for k := range t {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		for _, k := range keys {
			n := strings.NewReplacer("-", "", "_", "").Replace(strings.ToLower(k))
			if strings.HasSuffix(n, "portdescription") || strings.HasSuffix(n, "portdescr") || strings.HasSuffix(n, "portdesc") || n == "interfacedescription" {
				if s := text(t[k]); s != "" {
					return s
				}
			}
			if p, ok := t[k].(map[string]any); ok && n == "port" { // lldpctl
				if s := text(p["descr"]); s != "" {
					return s
				}
			}
		}
		for _, k := range keys {
			if s := portDescr(t[k]); s != "" {
				return s
			}
		}
	case []any:
		for _, x := range t {
			if s := portDescr(x); s != "" {
				return s
			}
		}
	}
	return ""
}

// hostWords are a name as it is and its first label, both without a serial number in brackets behind it.
func hostWords(s string) (full, short string) {
	full = strings.TrimSuffix(strings.TrimSpace(serialSuffix.ReplaceAllString(strings.TrimSpace(s), "")), ".")
	if _, err := netip.ParseAddr(full); err == nil {
		return full, full
	}
	short, _, _ = strings.Cut(full, ".")
	return full, short
}

// portHosts are the MAC addresses of the hosts at each port, by the port's canonical name: from the MAC table, and for a routed port
// from the device's own ARP table.
func portHosts(sn *Snapshot) map[string][]string {
	out := map[string][]string{}
	l2 := sn.L2
	if l2 == nil || l2.MACCount > len(l2.MACs) || sn.At-sn.L2At > int64(ifDescL2Age/time.Second) { // a table cut short does not say how many are at a port
		return out
	}
	own := map[string]bool{}
	for _, p := range sn.Ports {
		own[macKey(p.MAC)] = true
	}
	add := func(port, mac string) {
		k, m := device.CanonPort(port), macKey(mac)
		if port == "" || m == "" || own[m] || noHostIf.MatchString(port) || core.ContainsStr(out[k], m) {
			return
		}
		out[k] = append(out[k], m)
	}
	for _, m := range l2.MACs {
		if m.Status != "self" && m.Status != "other" {
			add(m.Port, m.MAC)
		}
	}
	for _, a := range l2.ARP {
		if a.Type != "local" {
			add(a.Interface, a.MAC)
		}
	}
	return out
}

// arpHere are the addresses this node's devices have for the MAC addresses asked about.
func (s *Service) arpHere(macs []string) map[string][]string {
	want := map[string]bool{}
	for _, m := range macs {
		want[m] = true
	}
	out := map[string][]string{}
	if len(want) == 0 {
		return out
	}
	now := s.now().Unix()
	for _, sn := range s.Store.SnapshotsForSearch() {
		if sn.L2 == nil || now-sn.L2At > int64(ifDescL2Age/time.Second) {
			continue
		}
		for _, a := range sn.L2.ARP {
			m := macKey(a.MAC)
			ip, _, ok := parseAddr(a.IP)
			if !want[m] || !ok || !usable(ip) || core.ContainsStr(out[m], ip.String()) || len(out[m]) > ifDescIPs {
				continue
			}
			out[m] = append(out[m], ip.String())
		}
	}
	return out
}

func (s *Service) ptrName(ctx context.Context, ip string) string {
	if s.ifa.ptrFn != nil {
		return s.ifa.ptrFn(ctx, ip)
	}
	c, cancel := context.WithTimeout(ctx, ifDescLookups)
	defer cancel()
	l, err := core.ReverseNames(c, ip)
	if err != nil || len(l) == 0 {
		return ""
	}
	sort.Strings(l)
	return strings.TrimSuffix(l[0], ".")
}

// descDev is one device of a run.
type descDev struct {
	d    device.Device
	sn   *Snapshot
	mem  *ifDescMem
	want map[string]descWant // by port
	rule map[string]*core.IfDescRule
	many map[string][]string // by port: the names of the neighbors, when there are several
	host map[string][]string // by port: the MAC addresses there, for the ports LLDP and CDP say nothing of
}

type descPlan struct {
	port, was, text, from string
}

// descPlanOf works out what to write on a device, and brings its memory up to date with what was seen.
func descPlanOf(x *descDev, offline int, every, now int64, lastUp func(port string, from int64) int64) (plan []descPlan, stuck []IfDescRow, counts map[string]int) {
	counts = map[string]int{}
	mem := x.mem
	fresh := mem.At > 0 && now-mem.At <= max(int64(ifDescGap/time.Second), every*5/2)
	down := map[string]ifDescDown{}
	wrote := map[string]string{}
	for _, p := range x.sn.Ports {
		rule := x.rule[p.Name]
		if rule == nil {
			continue
		}
		cur := strings.TrimSpace(p.Description)
		if t, ok := mem.Wrote[p.Name]; ok && t == cur && cur != "" {
			wrote[p.Name] = t
		}
		if f, ok := mem.Failed[p.Name]; ok && now-f.At >= int64(ifDescRetry/time.Second) {
			delete(mem.Failed, p.Name)
		}
		add := func(text, from string) {
			if f, ok := mem.Failed[p.Name]; ok && f.Text == text {
				stuck = append(stuck, IfDescRow{Device: x.d.Name, Port: p.Name, Was: cur, Text: text, From: from, Result: "failed", Error: f.Err})
				return
			}
			plan = append(plan, descPlan{p.Name, cur, text, from})
		}
		if offline > 0 && cur != "" && p.OperUp != nil && !*p.OperUp {
			d, ok := mem.Down[p.Name]
			if !ok || !fresh || d.Text != cur {
				d = ifDescDown{Since: now, Text: cur}
			} else if t := lastUp(p.Name, d.Since); t > d.Since {
				d.Since = t
			}
			down[p.Name] = d
			if now-d.Since >= int64(offline)*86400 {
				add("", "offline")
				continue
			}
		}
		if p.OperUp != nil && !*p.OperUp { // offline: what is still in the tables is from before
			counts["nothing"]++
			continue
		}
		w := x.want[p.Name]
		switch {
		case w.text == "" && x.many[p.Name] != nil && (cur == "" || wrote[p.Name] != ""):
			stuck = append(stuck, IfDescRow{Device: x.d.Name, Port: p.Name, Was: cur, From: w.from, Result: "several", Error: strings.Join(x.many[p.Name], ", ")})
		case w.text == "" && x.many[p.Name] != nil:
			counts["kept"]++
		case w.text == "":
			counts["nothing"]++
		case sameDesc(w.text, cur): // as it should be, whoever wrote it
			counts["ok"]++
		case cur != "" && wrote[p.Name] == "":
			counts["kept"]++
		default:
			add(w.text, w.from)
		}
	}
	mem.Down, mem.Wrote, mem.At = down, wrote, now
	return plan, stuck, counts
}

// sameDesc says whether two descriptions say the same: "Core1 Gi1/0/1" and "core1 GigabitEthernet1/0/1" do.
func sameDesc(a, b string) bool {
	x, y := strings.Fields(a), strings.Fields(b)
	if len(x) != len(y) {
		return false
	}
	for i := range x {
		if device.CanonPort(x[i]) != device.CanonPort(y[i]) {
			return false
		}
	}
	return true
}

// lastUpOf says when a port was last seen going up or down after a time: an event of it since then means it was up in between.
func (s *Service) lastUpOf(dev string, now int64) func(string, int64) int64 {
	var evs []Event
	read := false
	return func(port string, from int64) int64 {
		if !read {
			read = true
			for _, e := range s.Store.Events(dev, now-int64(400*86400), now, 0) {
				if e.Kind == "interface" && (e.From == "up" || e.To == "up") {
					evs = append(evs, e)
				}
			}
		}
		for _, e := range evs { // newest first
			if e.T <= from {
				break
			}
			if e.Subject == port {
				return e.T
			}
		}
		return 0
	}
}

// logIfDesc puts what this node's part came to in its log: the page shows the interfaces alone.
func logIfDesc(rep *IfDescReport, cfg *core.IfDescConfig, dry bool, who string) {
	const what = "nms: interface descriptions"
	n, kind, set, removed := rep.Counts, "", "written", "removed"
	if dry {
		kind, set, removed = ", preview, nothing is changed", "to write", "to remove"
	}
	if who != "" {
		kind += " (asked by " + who + ")"
	}
	line := core.Infof
	if n["failed"] > 0 {
		line = core.Warnf
	}
	line("%s%s: %d devices of this node: %d %s, %d %s, %d right, %d written by hand and left alone, %d with several neighbors, %d offline or nothing known to be connected, %d failed", what, kind,
		rep.Devices, n["set"], set, n["removed"], removed, n["ok"], n["kept"], n["several"], n["nothing"], n["failed"])
	if rep.More > 0 {
		core.Infof("%s: %d interfaces are not listed on the page", what, rep.More)
	}
	for _, x := range rep.Skipped {
		core.Infof("%s: passed over: %s", what, x)
	}
	if !dry && cfg.Enabled {
		core.Infof("%s: next run about %s", what, time.Unix(rep.At, 0).Add(time.Duration(cfg.Every())*time.Minute).Format("15:04:05"))
	}
}

func (s *Service) runIfDesc(ctx context.Context, dry bool, who string) {
	_, cfg := s.ifAutoConfig()
	if cfg == nil {
		cfg = &core.IfDescConfig{}
	}
	cfg = cfg.Clone()
	now := s.now().Unix()
	rep := &IfDescReport{Node: s.selfNode(), At: now, Counts: map[string]int{}, Rows: []IfDescRow{}}
	rules := cfg.TextRules()

	// the devices this node polls, with what it knows of them
	devs, creds, _ := s.inventory()
	var l []*descDev
	var names []string
	for _, d := range devs {
		if d.Disabled || !core.DeviceWanted(cfg.Devices, d.Name) || !device.CanDescribePorts(d.Platform) {
			continue
		}
		if _, here := s.Owner(d.Name); !here {
			continue
		}
		s.mu.Lock()
		var sn *Snapshot
		if st := s.devs[d.Name]; st != nil {
			sn = st.last
		}
		s.mu.Unlock()
		switch {
		case sn == nil || len(sn.Ports) == 0:
			rep.Skipped = append(rep.Skipped, d.Name+": its interfaces have not been read yet")
			continue
		case sn.Status == "bad" || now-sn.PortsAt > int64(ifDescPortsAge/time.Second):
			rep.Skipped = append(rep.Skipped, d.Name+": it does not answer")
			continue
		}
		l = append(l, &descDev{d: d, sn: sn, want: map[string]descWant{}, rule: map[string]*core.IfDescRule{}, host: map[string][]string{}, many: map[string][]string{}})
		names = append(names, d.Name)
	}
	rep.Devices = len(l)
	if len(names) > 0 { // what the cluster remembers of them: another node may have polled them before
		reps, _ := s.fan(ctx, queryMsg{Op: "ifdescmem", Devs: names}, ifAutoAsk)
		for _, r := range reps {
			if r.Auto != nil {
				s.ifDescKeep(r.Auto.Desc)
			}
		}
	}
	s.ifa.mu.Lock()
	s.ifAutoLoadLocked()
	for _, x := range l {
		x.mem = copyDescMem(s.ifa.desc.Mem[x.d.Name], x.d.Name)
	}
	s.ifa.mu.Unlock()

	s.descWants(ctx, l, rules)

	var mu sync.Mutex
	var wg sync.WaitGroup
	sem := make(chan struct{}, ifDescWorkers)
	for _, x := range l {
		plan, stuck, counts := descPlanOf(x, cfg.Offline(), int64(cfg.Every())*60, now, s.lastUpOf(x.d.Name, now))
		mu.Lock()
		for k, n := range counts {
			rep.Counts[k] += n
		}
		if len(stuck) > 0 {
			for _, r := range stuck {
				rep.Counts[r.Result]++
			}
			rep.Rows = append(rep.Rows, stuck...)
		}
		mu.Unlock()
		if len(plan) == 0 {
			continue
		}
		wg.Add(1)
		go func() {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()
			rows := s.writeDescs(ctx, x, creds[x.d.Credential], plan, dry, cfg.Save, who, now)
			mu.Lock()
			defer mu.Unlock()
			for _, r := range rows {
				rep.Counts[r.Result]++
			}
			rep.Rows = append(rep.Rows, rows...)
		}()
	}
	wg.Wait()
	sortDescRows(rep.Rows)
	if len(rep.Rows) > ifAutoRowsKept {
		rep.More = len(rep.Rows) - ifAutoRowsKept
		rep.Rows = rep.Rows[:ifAutoRowsKept]
	}
	s.ifa.mu.Lock()
	if dry {
		s.ifa.descView = rep
		s.ifa.mu.Unlock()
		logIfDesc(rep, cfg, dry, who)
		return
	}
	s.ifa.desc.At, s.ifa.desc.Report, s.ifa.descView = now, rep, nil
	mems := make([]*ifDescMem, 0, len(l))
	for _, x := range l {
		s.ifa.desc.Mem[x.d.Name] = x.mem
		mems = append(mems, x.mem)
	}
	in := map[string]bool{}
	for _, d := range devs {
		in[d.Name] = true
	}
	for n := range s.ifa.desc.Mem {
		if !in[n] && len(devs) > 0 {
			delete(s.ifa.desc.Mem, n)
		}
	}
	s.ifAutoSaveLocked(false)
	s.ifa.mu.Unlock()
	logIfDesc(rep, cfg, dry, who)
	for len(mems) > 0 && ctx.Err() == nil { // to the other nodes, some at a time
		n := min(len(mems), 50)
		s.fan(ctx, queryMsg{Op: "ifdesckeep", Auto: &ifAutoMsg{Desc: mems[:n]}}, ifAutoAsk)
		mems = mems[n:]
	}
}

func copyDescMem(m *ifDescMem, dev string) *ifDescMem {
	out := &ifDescMem{Device: dev, Wrote: map[string]string{}, Down: map[string]ifDescDown{}, Failed: map[string]ifDescFail{}}
	if m == nil {
		return out
	}
	out.At = m.At
	for k, v := range m.Wrote {
		out.Wrote[k] = v
	}
	for k, v := range m.Down {
		out.Down[k] = v
	}
	for k, v := range m.Failed {
		out.Failed[k] = v
	}
	return out
}

// descWants works out the text of every port of the devices.
func (s *Service) descWants(ctx context.Context, l []*descDev, rules []core.IfDescRule) {
	macs := map[string]bool{}
	for _, x := range l {
		byPort := map[string][]device.Neighbor{}
		for _, n := range x.sn.Neighbors {
			k := device.CanonPort(n.LocalPort)
			byPort[k] = append(byPort[k], n)
		}
		hosts := portHosts(x.sn)
		for _, p := range x.sn.Ports {
			if x.d.Platform == "bigip" && strings.HasPrefix(p.Name, "self ") { // a self IP, listed with the interfaces
				continue
			}
			rule := core.IfDescRuleFor(rules, p.Name)
			if rule == nil {
				continue
			}
			x.rule[p.Name] = rule
			k := device.CanonPort(p.Name)
			if len(byPort[k]) > 0 {
				w, several := neighborText(rule, byPort[k], x.d.Name, p.Name, descMax(x.d.Platform))
				if several != nil { // no one name for it: not from ARP either, which may know the name of one of them
					x.want[p.Name], x.many[p.Name] = w, several
					continue
				}
				if w.text != "" {
					x.want[p.Name] = w
					continue
				}
			}
			if h := hosts[k]; len(h) > 0 && len(h) <= ifDescHosts && strings.TrimSpace(rule.Host) != "" {
				x.host[p.Name] = h
				for _, m := range h {
					macs[m] = true
				}
			}
		}
	}
	if len(macs) == 0 {
		return
	}
	ask := make([]string, 0, len(macs))
	for m := range macs {
		ask = append(ask, m)
	}
	sort.Strings(ask)
	ips := map[string][]string{}
	reps, _ := s.fan(ctx, queryMsg{Op: "ifarp", Auto: &ifAutoMsg{MACs: ask}}, ifAutoAsk)
	for _, r := range reps {
		if r.Auto == nil {
			continue
		}
		for m, a := range r.Auto.ARP {
			for _, ip := range a {
				if !core.ContainsStr(ips[m], ip) {
					ips[m] = append(ips[m], ip)
				}
			}
		}
	}
	names := s.namesOf(ctx, ips)
	for _, x := range l {
		for port, h := range x.host {
			full, addr, many := "", "", false
			for _, m := range h {
				if len(ips[m]) > ifDescIPs {
					many = true
					break
				}
				for _, ip := range ips[m] {
					n := names[ip]
					if n == "" {
						continue
					}
					_, a := hostWords(n)
					_, b := hostWords(full)
					if full != "" && !strings.EqualFold(a, b) {
						many = true
					}
					if full == "" || ip < addr {
						full, addr = n, ip
					}
				}
			}
			if many || full == "" {
				continue
			}
			f, short := hostWords(full)
			t := core.IfDescText(x.rule[port].Host, map[string]string{"neighbor": short, "neighbor_fqdn": f, "neighbor_ip": addr, "protocol": "ARP",
				"host": shortName(x.d.Name), "interface": port}, descMax(x.d.Platform))
			if t != "" {
				x.want[port] = descWant{t, "arp"}
			}
		}
	}
}

// namesOf looks the addresses up backwards, several at a time.
func (s *Service) namesOf(ctx context.Context, ips map[string][]string) map[string]string {
	out := map[string]string{}
	all := map[string]bool{}
	for _, l := range ips {
		if len(l) <= ifDescIPs {
			for _, ip := range l {
				all[ip] = true
			}
		}
	}
	var mu sync.Mutex
	var wg sync.WaitGroup
	sem := make(chan struct{}, 16)
	for ip := range all {
		if ctx.Err() != nil {
			break
		}
		sem <- struct{}{}
		wg.Add(1)
		go func() {
			defer func() { <-sem; wg.Done() }()
			if n := s.ptrName(ctx, ip); n != "" {
				mu.Lock()
				out[ip] = n
				mu.Unlock()
			}
		}()
	}
	wg.Wait()
	return out
}

// writeDescs puts a plan on the device (dry: only says what it would do).  The device is asked for its interfaces first, so that what was typed or
// came up since the last poll is respected.
func (s *Service) writeDescs(ctx context.Context, x *descDev, cred device.Credential, plan []descPlan, dry, save bool, who string, now int64) []IfDescRow {
	var rows []IfDescRow
	row := func(p descPlan, err error) {
		r := IfDescRow{Device: x.d.Name, Port: p.port, Was: p.was, Text: p.text, From: p.from, Result: "set"}
		if p.text == "" {
			r.Result = "removed"
		}
		if err != nil {
			r.Result, r.Error = "failed", err.Error()
		}
		rows = append(rows, r)
	}
	if dry {
		for _, p := range plan {
			row(p, nil)
		}
		return rows
	}
	all := func(err error) []IfDescRow { // the device could not be asked: the next run tries again
		for _, p := range plan {
			row(p, err)
		}
		return rows
	}
	drv, err := s.open(x.d, cred)
	if err != nil {
		return all(err)
	}
	defer drv.Close(context.Background())
	ch, ok := drv.(device.Changer)
	if !ok {
		return all(errors.New("its driver changes no port"))
	}
	ctx, cancel := context.WithTimeout(ctx, ifDescDevice)
	defer cancel()
	ifs, err := drv.Interfaces(ctx)
	if err != nil {
		return all(fmt.Errorf("reading the interfaces: %w", err))
	}
	live := map[string]device.Interface{}
	for _, i := range ifs {
		live[i.Name] = i
	}
	byText := map[string][]descPlan{}
	var texts []string
	for _, p := range plan {
		i, ok := live[p.port]
		if !ok || strings.TrimSpace(i.Description) != p.was || p.text == "" && i.OperUp != nil && *i.OperUp { // not as it was polled any more
			continue
		}
		if byText[p.text] == nil {
			texts = append(texts, p.text)
		}
		byText[p.text] = append(byText[p.text], p)
	}
	sort.Strings(texts)
	did := map[string]int{}
	change := func(text string, l []descPlan) error {
		c := device.Change{Action: device.ActDescription, Value: text}
		if text == "" {
			c.Action = device.ActClearDescription
		}
		for _, p := range l {
			c.Ports = append(c.Ports, p.port)
		}
		_, err := ch.Change(ctx, c, false)
		if err != nil {
			return err
		}
		for _, p := range l {
			row(p, nil)
			delete(x.mem.Failed, p.port)
			delete(x.mem.Down, p.port)
			if text == "" {
				delete(x.mem.Wrote, p.port)
				did["removed"]++
			} else {
				x.mem.Wrote[p.port] = text
				did["set"]++
			}
		}
		return nil
	}
	failed := func(p descPlan, err error) {
		row(p, err)
		if ctx.Err() == nil {
			x.mem.Failed[p.port] = ifDescFail{At: now, Text: p.text, Err: err.Error()}
		}
	}
	for _, t := range texts {
		l := byText[t]
		for len(l) > 0 {
			n := min(len(l), 256)
			if err := change(t, l[:n]); err != nil {
				if n == 1 || ctx.Err() != nil {
					for _, p := range l[:n] {
						failed(p, err)
					}
				} else { // one port the device refuses must not hold up the others
					for _, p := range l[:n] {
						if err := change(t, []descPlan{p}); err != nil {
							failed(p, err)
						}
					}
				}
			}
			l = l[n:]
		}
	}
	if did["set"]+did["removed"] == 0 {
		return rows
	}
	text := fmt.Sprintf("interface descriptions: %d written, %d removed", did["set"], did["removed"])
	if save {
		if sv, ok := drv.(device.ConfigSaver); ok {
			if err := sv.SaveConfig(ctx); err != nil {
				text += "; saving the configuration failed: " + err.Error()
			} else {
				text += ", configuration saved"
			}
		}
	}
	if who == "" {
		who = "indir"
	}
	s.deviceEvent(x.d.Name, "change", "", text, who)
	s.answer(queryMsg{Op: "recheck", Device: x.d.Name}) // the pages show the new texts at the next poll
	return rows
}
