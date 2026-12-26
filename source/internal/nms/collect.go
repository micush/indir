package nms

import (
	"context"
	"crypto/tls"
	"fmt"
	"net"
	"net/http"
	"net/netip"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"indir/device"
	"indir/internal/core"
)

// A device's flows and logs (Devices ▸ a device ▸ Flows and Logs) come from the FlowDirector and LogDirector clusters of the
// inventory: a device of platform flowdir or logdir, with an MCP key as its credential's token.  Neither has to be polled for this;
// each is asked when a page wants it, by the node the page is on.
//
// Which of their exporters and senders is this device: the ones whose address is one of the device's (its management address, and
// every address its interfaces have), and for logs also a sender whose name (the name on Configure ▸ Senders there, its reverse DNS
// name or the host name its messages give) is the device's name or its host name.  A collector key at the standard privacy level
// hides public addresses ("x.x.x.x"): such an exporter or sender cannot be matched by address, and the answer says so.

// CollectorPart is what one collector said.
type CollectorPart struct {
	Collector string   `json:"collector"`         // its name in the inventory
	Address   string   `json:"address,omitempty"` // where it is reached (its GUI, for a link)
	GUI       string   `json:"gui,omitempty"`     // the address of its web interface, https://HOST[:PORT]: the Flows and Logs tiles open its pages
	Matched   []string `json:"matched"`           // the exporters or senders that are this device (their addresses)
	Hidden    int      `json:"hidden,omitempty"`  // exporters or senders whose address the key's privacy level hides
	Data      any      `json:"data,omitempty"`
	Error     string   `json:"error,omitempty"`
	Note      string   `json:"note,omitempty"` // why there is nothing to show, when there is nothing and it is no error
}

// CollectReply is the answer to a device's Flows or Logs.
type CollectReply struct {
	Device    string          `json:"device"`
	Addresses []string        `json:"addresses"` // what the device was looked for by
	Names     []string        `json:"names,omitempty"`
	Parts     []CollectorPart `json:"parts"`
	None      string          `json:"none,omitempty"`  // why there is nothing to ask (no collector of that kind in the inventory)
	Scope     string          `json:"scope,omitempty"` // "gateway": the collectors on the device's own gateway; "other": those were down, the rest were asked too; "all": none is on its gateway, every one was asked
}

const (
	collectorListLife = time.Minute // the exporter and sender lists are asked again after this
	collectorTimeout  = 25 * time.Second
	maxSenders        = 4 // logdir's source takes one sender: a device that sends from more is searched once for each
)

type listEntry struct {
	at   time.Time
	list []map[string]any
}

var (
	listMu    sync.Mutex
	listCache = map[string]listEntry{} // collector name + tool
)

// collectors are the enabled flowdir (kind "flow") or logdir ("log") devices of the inventory, with their credentials.
func (s *Service) collectors(kind string) ([]device.Device, map[string]device.Credential) {
	devs, creds, _ := s.inventory()
	var out []device.Device
	for _, d := range devs {
		if !d.Disabled && strings.EqualFold(d.Platform, kind+"dir") {
			out = append(out, d)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out, creds
}

// logGlobRE is what a host or program filter may hold (LogDirector takes * wildcards in them).
var logGlobRE = regexp.MustCompile(`^[A-Za-z0-9._:%@/+*\[\]-]{1,200}$`)

// CollectorKinds says which collectors the inventory has: flow, log and cfg are true when a FlowDirector, LogDirector or
// ConfigDirector (an enabled device of platform flowdir, logdir, cfgdir) is configured.  The device page shows the Flows, Logs
// and Configs tabs only for those that are.
func (s *Service) CollectorKinds() map[string]bool {
	out := map[string]bool{}
	for _, k := range []string{"flow", "log", "cfg"} {
		l, _ := s.collectors(k)
		out[k] = len(l) > 0
	}
	return out
}

// deviceIdentity is what the device is known by: its addresses (management address, resolved when it is a name, and every
// interface address, without the prefix length, link-local and loopback left out) and its names.
func (s *Service) deviceIdentity(ctx context.Context, name string) (addrs []netip.Addr, names []string, ok bool) {
	devs, _, _ := s.inventory()
	var d *device.Device
	for i := range devs {
		if devs[i].Name == name {
			d = &devs[i]
		}
	}
	if d == nil {
		return nil, nil, false
	}
	seen := map[netip.Addr]bool{}
	add := func(a netip.Addr) {
		a = a.Unmap().WithZone("")
		if !a.IsValid() || a.IsLoopback() || a.IsLinkLocalUnicast() || a.IsUnspecified() || a.IsMulticast() || seen[a] {
			return
		}
		seen[a] = true
		addrs = append(addrs, a)
	}
	host := strings.TrimSpace(d.Address)
	if d.Platform == "fortiap" {
		host = "" // that is its FortiGate's: the access point's own addresses are on its ports
	}
	if a, err := netip.ParseAddr(strings.Trim(host, "[]")); err == nil {
		add(a)
	} else if host != "" {
		rctx, cancel := context.WithTimeout(ctx, 2*time.Second)
		ips, _ := device.LookupName(rctx, host)
		cancel()
		for _, a := range ips {
			add(a)
		}
		names = append(names, strings.ToLower(host))
	}
	names = append(names, strings.ToLower(d.Name))
	if sn, _, _, _ := s.Device(ctx, name); sn != nil {
		for _, p := range sn.Ports {
			for _, x := range p.Addresses {
				x, _, _ = strings.Cut(x, "/")
				if a, err := netip.ParseAddr(x); err == nil {
					add(a)
				}
			}
		}
		if sn.Facts != nil && sn.Facts.Hostname != "" {
			names = append(names, strings.ToLower(sn.Facts.Hostname))
		}
	}
	return addrs, dedupe(names), true
}

func dedupe(l []string) []string {
	seen := map[string]bool{}
	var out []string
	for _, x := range l {
		if x != "" && !seen[x] {
			seen[x] = true
			out = append(out, x)
		}
	}
	return out
}

// list is the collector's exporter or sender list (field: "exporters" or "senders"), kept for a minute.
func list(ctx context.Context, rd device.CollectorReader, collector, tool, field string) ([]map[string]any, error) {
	key := collector + "\x00" + tool
	listMu.Lock()
	e, ok := listCache[key]
	listMu.Unlock()
	if ok && time.Since(e.at) < collectorListLife {
		return e.list, nil
	}
	v, err := rd.Read(ctx, tool, map[string]any{})
	if err != nil {
		return nil, err
	}
	var out []map[string]any
	if m, ok := v.(map[string]any); ok {
		if l, ok := m[field].([]any); ok {
			for _, x := range l {
				if r, ok := x.(map[string]any); ok {
					out = append(out, r)
				}
			}
		}
	}
	listMu.Lock()
	listCache[key] = listEntry{at: time.Now(), list: out}
	listMu.Unlock()
	return out, nil
}

func str(m map[string]any, k string) string { s, _ := m[k].(string); return s }

// hiddenAddr says whether a collector wrote an address with its public parts hidden (x.x.x.x, 2001:db8:x:…).
func hiddenAddr(s string) bool {
	_, err := netip.ParseAddr(s)
	return err != nil && strings.Contains(s, "x")
}

// matchList picks the entries that are this device: by address, and (names not nil) by name.
func matchList(l []map[string]any, addrs []netip.Addr, names []string) (matched []map[string]any, hidden int) {
	mine := map[netip.Addr]bool{}
	for _, a := range addrs {
		mine[a] = true
	}
	isName := func(n string) bool {
		n = strings.ToLower(strings.TrimSuffix(n, "."))
		if n == "" {
			return false
		}
		short, _, _ := strings.Cut(n, ".")
		for _, x := range names {
			xs, _, _ := strings.Cut(x, ".")
			if n == x || short == x || n == xs {
				return true
			}
		}
		return false
	}
	for _, r := range l {
		ad := str(r, "addr")
		if a, err := netip.ParseAddr(ad); err == nil && mine[a.Unmap()] {
			matched = append(matched, r)
			continue
		}
		if names != nil && (isName(str(r, "host")) || isName(str(r, "name")) || isName(str(r, "rdns")) || isName(str(r, "rev"))) {
			matched = append(matched, r)
			continue
		}
		if hiddenAddr(ad) {
			hidden++
		}
	}
	return matched, hidden
}

// openCollector makes the reader of a collector device.
func (s *Service) openCollector(d device.Device, c device.Credential) (device.CollectorReader, func(), error) {
	drv, err := s.open(d, c)
	if err != nil {
		return nil, nil, err
	}
	rd, ok := drv.(device.CollectorReader)
	if !ok {
		drv.Close(context.Background())
		return nil, nil, fmt.Errorf("%s: its driver cannot read flows or logs", d.Name)
	}
	return rd, func() { drv.Close(context.Background()) }, nil
}

// onSameGateway picks the collectors that are on a gateway the device is on (a gateway lists its devices, a flowdir or logdir
// among them).  A device with no collector on its gateways is asked of all of them: better a collector of another site than none.
func onSameGateway(name string, cols []device.Device, groups []core.GroupConfig) (out []device.Device, same bool) {
	mine := map[int]bool{}
	for _, g := range groups {
		for _, n := range g.Devices {
			if n == name {
				mine[g.GroupID] = true
			}
		}
	}
	for _, c := range cols {
		if gatewayHas(groups, mine, c.Name) {
			out = append(out, c)
		}
	}
	if len(out) == 0 {
		return cols, false
	}
	return out, true
}

// gatewayHas says that one of the gateways in mine lists the device.
func gatewayHas(groups []core.GroupConfig, mine map[int]bool, name string) bool {
	for _, g := range groups {
		if !mine[g.GroupID] {
			continue
		}
		for _, n := range g.Devices {
			if n == name {
				return true
			}
		}
	}
	return false
}

// collect asks the collectors of the kind on the device's own gateway (every one when none is), at the same time, with ask.
func (s *Service) collect(ctx context.Context, name, kind string, ask func(ctx context.Context, rd device.CollectorReader, d device.Device, addrs []netip.Addr, names []string) CollectorPart) (CollectReply, error) {
	rep := CollectReply{Device: name, Addresses: []string{}, Parts: []CollectorPart{}}
	cols, creds := s.collectors(kind)
	_, _, groups := s.inventory()
	product := map[string]string{"flow": "FlowDirector (flowdir)", "log": "LogDirector (logdir)"}[kind]
	if len(cols) == 0 {
		rep.None = "No " + product + " is in the inventory: add it under Configure ▸ Devices (platform " + kind + "dir), with an MCP key made there as its login's token."
		return rep, nil
	}
	addrs, names, ok := s.deviceIdentity(ctx, name)
	if !ok {
		return rep, fmt.Errorf("no device %q in the inventory", name)
	}
	order, ownSet, same := askOrder(name, cols, groups)
	// One at a time, the next only when the one before gave nothing: it is down (no answer, a refused key), or it is not on the
	// device's gateway and does not know the device.  What was asked is shown, the ones that gave nothing with their error.
	for _, d := range order {
		if ctx.Err() != nil {
			break
		}
		part := s.collectOne(ctx, d, creds[d.Credential], addrs, names, ask)
		rep.Parts = append(rep.Parts, part)
		if part.Error != "" && part.Data == nil {
			continue
		}
		if ownSet[d.Name] || len(part.Matched) > 0 || part.Data != nil {
			break
		}
	}
	switch {
	case !same:
		rep.Scope = "all"
	case len(rep.Parts) > 0 && ownSet[rep.Parts[len(rep.Parts)-1].Collector]:
		rep.Scope = "gateway"
	default:
		rep.Scope = "other"
	}
	return rep, nil
}

// askOrder is the order in which a device's collectors are asked: the ones on a gateway the device is on, then the others in name order;
// ownSet names the first group, same says there is one (with none, every collector is "the others").
func askOrder(name string, cols []device.Device, groups []core.GroupConfig) (order []device.Device, ownSet map[string]bool, same bool) {
	own, same := onSameGateway(name, cols, groups)
	ownSet = map[string]bool{}
	order = cols
	if same {
		for _, d := range own {
			ownSet[d.Name] = true
		}
		order = append(append([]device.Device(nil), own...), without(cols, own)...)
	}
	return order, ownSet, same
}

// collectOne asks one collector.
func (s *Service) collectOne(ctx context.Context, d device.Device, c device.Credential, addrs []netip.Addr, names []string,
	ask func(ctx context.Context, rd device.CollectorReader, d device.Device, addrs []netip.Addr, names []string) CollectorPart) CollectorPart {
	cctx, cancel := context.WithTimeout(ctx, collectorTimeout)
	defer cancel()
	part := CollectorPart{Collector: d.Name, Address: d.Address, Matched: []string{}}
	rd, done, err := s.openCollector(d, c)
	if err != nil {
		part.Error = err.Error()
		part.GUI, _ = guiPick(cctx, []string{d.Address}, guiPorts[d.Platform]) // its pages may answer though its API did not
		return part
	}
	p := ask(cctx, rd, d, addrs, names)
	part.GUI = collectorGUINode(cctx, rd, d)
	done()
	p.Collector, p.Address, p.GUI = part.Collector, part.Address, part.GUI
	if p.Matched == nil {
		p.Matched = []string{}
	}
	return p
}

// allFailed says that no part gave anything: each is an error with no data (a collector that answered in part is up).
func allFailed(parts []CollectorPart) bool {
	for _, p := range parts {
		if p.Error == "" || p.Data != nil {
			return false
		}
	}
	return true
}

// without is cols but for the ones in drop.
func without(cols, drop []device.Device) []device.Device {
	gone := map[string]bool{}
	for _, d := range drop {
		gone[d.Name] = true
	}
	var out []device.Device
	for _, c := range cols {
		if !gone[c.Name] {
			out = append(out, c)
		}
	}
	return out
}

// Flows is what the FlowDirector clusters saw this device export from..to: the traffic over time, and the biggest conversations,
// services and interfaces.
func (s *Service) Flows(ctx context.Context, name string, from, to int64) (CollectReply, error) {
	return s.collect(ctx, name, "flow", func(ctx context.Context, rd device.CollectorReader, d device.Device, addrs []netip.Addr, _ []string) CollectorPart {
		var part CollectorPart
		l, err := list(ctx, rd, d.Name, "flow_exporters", "exporters")
		if err != nil {
			part.Error = err.Error()
			return part
		}
		m, hidden := matchList(l, addrs, nil)
		part.Hidden = hidden
		for _, e := range m {
			part.Matched = append(part.Matched, str(e, "addr"))
		}
		if len(m) == 0 {
			return part
		}
		topFrom, topTo := flowTopSpan(time.Now().Unix(), from, to) // (past hours are whole, flowpast.go)
		base := map[string]any{"exporter": strings.Join(part.Matched, ","), "from": fmt.Sprint(topFrom), "to": fmt.Sprint(topTo)}
		with := func(kv ...any) map[string]any {
			a := map[string]any{}
			for k, v := range base {
				a[k] = v
			}
			for i := 0; i+1 < len(kv); i += 2 {
				a[kv[i].(string)] = kv[i+1]
			}
			return a
		}
		asks := []struct {
			key, tool string
			args      map[string]any
		}{
			{"series", "flow_timeseries", flowSeriesArgs(with(), from, to)},
			{"conversations", "flow_top", with("by", "conversation", "limit", 15)},
			{"services", "flow_top", with("by", "service", "limit", 10)},
			{"interfaces", "flow_top", with("by", "interface", "limit", 20)},
		}
		data := map[string]any{"exporters": m}
		var mu sync.Mutex
		var wg sync.WaitGroup
		var errs []string
		for _, a := range asks {
			wg.Add(1)
			go func(key, tool string, args map[string]any) {
				defer wg.Done()
				v, err := rd.Read(ctx, tool, args)
				mu.Lock()
				defer mu.Unlock()
				if err != nil {
					errs = append(errs, key+": "+err.Error())
					return
				}
				if key == "series" {
					v = flowSeriesCut(v, from, to)
				}
				data[key] = v
			}(a.key, a.tool, a.args)
		}
		wg.Wait()
		sort.Strings(errs)
		part.Error = strings.Join(errs, "; ")
		part.Data = data
		return part
	})
}

// logStep is the width of a point of the message counts for a range: about 60 points.
func logStep(secs int64) string {
	for _, s := range []struct {
		max  int64
		step string
	}{{3600, "1m"}, {6 * 3600, "5m"}, {86400, "30m"}, {7 * 86400, "3h"}, {30 * 86400, "12h"}} {
		if secs <= s.max {
			return s.step
		}
	}
	return "1d"
}

var logSevs = map[string]bool{"emerg": true, "alert": true, "crit": true, "err": true, "warning": true, "notice": true, "info": true, "debug": true}

// logArgs checks the filters of a log search and gives the limit it will use.
func logArgs(q, severity, host, program string, limit int) (int, error) {
	for _, g := range []struct{ k, v string }{{"host", host}, {"program", program}} {
		if g.v != "" && !logGlobRE.MatchString(g.v) {
			return 0, fmt.Errorf("%s: letters, digits and . _ : %% @ / + - with * wildcards, at most 200 characters", g.k)
		}
	}
	if severity != "" && !logSevs[severity] {
		return 0, fmt.Errorf("severity: one of emerg, alert, crit, err, warning, notice, info, debug")
	}
	if len(q) > 500 {
		return 0, fmt.Errorf("q: at most 500 characters")
	}
	if limit <= 0 || limit > 1000 {
		limit = 200
	}
	return limit, nil
}

// Logs is what the LogDirector clusters received from this device from..to: the counts over time by severity and the newest
// messages (limit, at most 1000), narrowed by q (logdir's search words) and severity (this severe or worse).
func (s *Service) Logs(ctx context.Context, name string, from, to int64, q, severity, host, program string, limit int) (CollectReply, error) {
	limit, err := logArgs(q, severity, host, program, limit)
	if err != nil {
		return CollectReply{}, err
	}
	return s.collect(ctx, name, "log", func(ctx context.Context, rd device.CollectorReader, d device.Device, addrs []netip.Addr, names []string) CollectorPart {
		var part CollectorPart
		l, err := list(ctx, rd, d.Name, "logs_senders", "senders")
		if err != nil {
			part.Error = err.Error()
			return part
		}
		m, hidden := matchList(l, addrs, names)
		part.Hidden = hidden
		sort.SliceStable(m, func(i, j int) bool { return num(m[i]["messages"]) > num(m[j]["messages"]) })
		var srcs []string
		for _, e := range m {
			a := str(e, "addr")
			part.Matched = append(part.Matched, a)
			if len(srcs) < maxSenders && !hiddenAddr(a) {
				srcs = append(srcs, a)
			}
		}
		if len(srcs) == 0 {
			return part
		}
		type res struct {
			stats, search map[string]any
			err           string
		}
		out := make([]res, len(srcs))
		var wg sync.WaitGroup
		for i, src := range srcs {
			wg.Add(1)
			go func(i int, src string) {
				defer wg.Done()
				args := map[string]any{"source": src, "from": fmt.Sprint(from), "to": fmt.Sprint(to)}
				if q != "" {
					args["q"] = q
				}
				if severity != "" {
					args["severity"] = severity
				}
				if host != "" {
					args["host"] = host
				}
				if program != "" {
					args["program"] = program
				}
				st := map[string]any{"step": logStep(to - from), "top": 10}
				for k, v := range args {
					st[k] = v
				}
				se := map[string]any{"limit": limit}
				for k, v := range args {
					se[k] = v
				}
				var e []string
				if v, err := rd.Read(ctx, "logs_stats", st); err != nil {
					e = append(e, "counts from "+src+": "+err.Error())
				} else {
					out[i].stats, _ = v.(map[string]any)
				}
				if v, err := rd.Read(ctx, "logs_search", se); err != nil {
					e = append(e, "messages from "+src+": "+err.Error())
				} else {
					out[i].search, _ = v.(map[string]any)
				}
				out[i].err = strings.Join(e, "; ")
			}(i, src)
		}
		wg.Wait()
		var errs []string
		var stats, searches []map[string]any
		for _, r := range out {
			if r.err != "" {
				errs = append(errs, r.err)
			}
			if r.stats != nil {
				stats = append(stats, r.stats)
			}
			if r.search != nil {
				searches = append(searches, r.search)
			}
		}
		part.Error = strings.Join(errs, "; ")
		part.Data = map[string]any{"senders": m, "searched": srcs, "stats": mergeLogStats(stats), "messages": mergeLogMessages(searches, limit)}
		return part
	})
}

func num(v any) float64 { f, _ := v.(float64); return f }

// mergeLogStats adds up the counts of several senders: total, by_severity, top_programs, and the series and severity_series,
// which have the same buckets (the same range and step).
func mergeLogStats(l []map[string]any) map[string]any {
	if len(l) == 0 {
		return nil
	}
	if len(l) == 1 {
		return l[0]
	}
	out := map[string]any{}
	total := 0.0
	sev := map[string]float64{}
	progs := map[string]float64{}
	type pt struct{ t, c float64 }
	series := map[float64]float64{}
	sevSer := map[string][]float64{}
	truncated := false
	for _, s := range l {
		total += num(s["total"])
		if m, ok := s["by_severity"].(map[string]any); ok {
			for k, v := range m {
				sev[k] += num(v)
			}
		}
		if t, ok := s["top_programs"].([]any); ok {
			for _, x := range t {
				if r, ok := x.(map[string]any); ok {
					progs[str(r, "name")] += num(r["count"])
				}
			}
		}
		if p, ok := s["series"].([]any); ok {
			for _, x := range p {
				if r, ok := x.(map[string]any); ok {
					series[num(r["t"])] += num(r["count"])
				}
			}
		}
		if m, ok := s["severity_series"].(map[string]any); ok {
			for k, v := range m {
				vals, _ := v.([]any)
				cur := sevSer[k]
				for i, x := range vals {
					if i >= len(cur) {
						cur = append(cur, 0)
					}
					cur[i] += num(x)
				}
				sevSer[k] = cur
			}
		}
		if s["partial"] == true {
			truncated = true
		}
		for _, k := range []string{"from", "to", "step_s"} {
			if _, ok := out[k]; !ok && s[k] != nil {
				out[k] = s[k]
			}
		}
	}
	out["total"] = total
	sv := map[string]any{}
	for k, v := range sev {
		sv[k] = v
	}
	out["by_severity"] = sv
	var pl []map[string]any
	for k, v := range progs {
		pl = append(pl, map[string]any{"name": k, "count": v})
	}
	sort.Slice(pl, func(i, j int) bool { return num(pl[i]["count"]) > num(pl[j]["count"]) })
	if len(pl) > 10 {
		pl = pl[:10]
	}
	out["top_programs"] = pl
	var pts []pt
	for t, c := range series {
		pts = append(pts, pt{t, c})
	}
	sort.Slice(pts, func(i, j int) bool { return pts[i].t < pts[j].t })
	sl := make([]map[string]any, len(pts))
	for i, p := range pts {
		sl[i] = map[string]any{"t": p.t, "count": p.c}
	}
	out["series"] = sl
	ss := map[string]any{}
	for k, v := range sevSer {
		ss[k] = v
	}
	out["severity_series"] = ss
	if truncated {
		out["partial"] = true
	}
	return out
}

// mergeLogMessages puts the messages of several senders in one list by time, newest last, and keeps the newest limit.
func mergeLogMessages(l []map[string]any, limit int) map[string]any {
	if len(l) == 0 {
		return nil
	}
	if len(l) == 1 {
		return l[0]
	}
	var msgs []any
	truncated := false
	for _, s := range l {
		if m, ok := s["messages"].([]any); ok {
			msgs = append(msgs, m...)
		}
		truncated = truncated || s["truncated"] == true
	}
	t := func(x any) float64 { m, _ := x.(map[string]any); return num(m["t"]) }
	sort.SliceStable(msgs, func(i, j int) bool { return t(msgs[i]) < t(msgs[j]) })
	if len(msgs) > limit {
		msgs, truncated = msgs[len(msgs)-limit:], true
	}
	return map[string]any{"messages": msgs, "returned": len(msgs), "truncated": truncated}
}

// LogsAll is the logs of every device: what every LogDirector of the inventory has from..to, narrowed by q, severity, host and
// program, merged into one answer (one part, the collectors that did not answer in its error).  Each message names the device of
// the inventory it came from when its sender is one (by address, or by the host name it gives).  Two entries that are nodes of one
// cluster give the same messages: a message that came twice is kept once.
func (s *Service) LogsAll(ctx context.Context, from, to int64, q, severity, host, program string, limit int) (CollectReply, error) {
	limit, err := logArgs(q, severity, host, program, limit)
	if err != nil {
		return CollectReply{}, err
	}
	rep := CollectReply{Addresses: []string{}, Parts: []CollectorPart{}, Scope: "all"}
	cols, creds := s.collectors("log")
	if len(cols) == 0 {
		rep.None = "No LogDirector (logdir) is in the inventory: add it under Configure ▸ Devices (platform logdir), with an MCP key made there as its login's token."
		return rep, nil
	}
	args := map[string]any{"from": fmt.Sprint(from), "to": fmt.Sprint(to)}
	for k, v := range map[string]string{"q": q, "severity": severity, "host": host, "program": program} {
		if v != "" {
			args[k] = v
		}
	}
	with := func(kv ...any) map[string]any {
		a := map[string]any{}
		for k, v := range args {
			a[k] = v
		}
		for i := 0; i+1 < len(kv); i += 2 {
			a[kv[i].(string)] = kv[i+1]
		}
		return a
	}
	type res struct {
		stats, search map[string]any
		err           []string
		name          string
	}
	out := make([]res, len(cols))
	var wg sync.WaitGroup
	for i, d := range cols {
		wg.Add(1)
		go func(i int, d device.Device) {
			defer wg.Done()
			out[i].name = d.Name
			p := s.collectOne(ctx, d, creds[d.Credential], nil, nil, func(ctx context.Context, rd device.CollectorReader, d device.Device, _ []netip.Addr, _ []string) CollectorPart {
				var part CollectorPart
				var mu sync.Mutex
				var in sync.WaitGroup
				add := func(e string) { mu.Lock(); out[i].err = append(out[i].err, e); mu.Unlock() }
				in.Add(2)
				go func() {
					defer in.Done()
					if v, err := rd.Read(ctx, "logs_stats", with("step", logStep(to-from), "top", 10)); err != nil {
						add("counts: " + err.Error())
					} else {
						out[i].stats, _ = v.(map[string]any)
					}
				}()
				go func() {
					defer in.Done()
					if v, err := rd.Read(ctx, "logs_search", with("limit", limit)); err != nil {
						add("messages: " + err.Error())
					} else {
						out[i].search, _ = v.(map[string]any)
					}
				}()
				in.Wait()
				return part
			})
			if p.Error != "" { // the collector could not be opened
				out[i].err = append(out[i].err, p.Error)
			}
		}(i, d)
	}
	wg.Wait()
	var stats, searches []map[string]any
	var errs, names []string
	for _, r := range out {
		if len(r.err) > 0 {
			errs = append(errs, r.name+": "+strings.Join(r.err, "; "))
		}
		if r.stats != nil || r.search != nil {
			names = append(names, r.name)
		}
		if r.stats != nil {
			stats = append(stats, r.stats)
		}
		if r.search != nil {
			searches = append(searches, r.search)
		}
	}
	part := CollectorPart{Collector: strings.Join(names, ", "), Matched: []string{}, Error: strings.Join(errs, "; ")}
	if len(names) > 0 {
		msgs := mergeLogMessages(dedupeLogs(searches), limit)
		s.nameLogDevices(msgs)
		part.Data = map[string]any{"stats": mergeLogStats(stats), "messages": msgs}
	}
	rep.Parts = append(rep.Parts, part)
	return rep, nil
}

// dedupeLogs drops from the searches the messages that an earlier search already has (the same time, sender and text).
func dedupeLogs(l []map[string]any) []map[string]any {
	if len(l) < 2 {
		return l
	}
	seen := map[string]bool{}
	out := make([]map[string]any, len(l))
	for i, s := range l {
		cp := map[string]any{}
		for k, v := range s {
			cp[k] = v
		}
		var keep []any
		ms, _ := s["messages"].([]any)
		for _, x := range ms {
			m, _ := x.(map[string]any)
			k := fmt.Sprint(m["t"], "\x00", m["source"], "\x00", m["host"], "\x00", m["program"], "\x00", m["message"])
			if seen[k] {
				continue
			}
			seen[k] = true
			keep = append(keep, x)
		}
		cp["messages"] = keep
		out[i] = cp
	}
	return out
}

// nameLogDevices adds "device" to the messages whose sender (its address) or host name is a device of the inventory.
func (s *Service) nameLogDevices(msgs map[string]any) {
	ms, _ := msgs["messages"].([]any)
	if len(ms) == 0 {
		return
	}
	devs, _, _ := s.inventory()
	byAddr := map[string]string{}
	byName := map[string]string{}
	for _, d := range devs {
		if a, err := netip.ParseAddr(strings.Trim(strings.TrimSpace(d.Address), "[]")); err == nil && d.Platform != "fortiap" { // a FortiAP's address is its FortiGate's
			byAddr[a.Unmap().String()] = d.Name
		}
		n := strings.ToLower(d.Name)
		byName[n] = d.Name
		if short, _, ok := strings.Cut(n, "."); ok {
			if _, dup := byName[short]; !dup {
				byName[short] = d.Name
			}
		}
	}
	for _, x := range ms {
		m, _ := x.(map[string]any)
		if m == nil {
			continue
		}
		if a, err := netip.ParseAddr(str(m, "source")); err == nil {
			if n, ok := byAddr[a.Unmap().String()]; ok {
				m["device"] = n
				continue
			}
		}
		h := strings.ToLower(strings.TrimSuffix(str(m, "host"), "."))
		if n, ok := byName[h]; ok {
			m["device"] = n
		} else if short, _, ok := strings.Cut(h, "."); ok {
			if n, ok := byName[short]; ok {
				m["device"] = n
			}
		}
	}
}

// collectorGUI is https://host[:port] for a collector's web interface, "" when the address is not a bare name or IP address.
func collectorGUI(d device.Device) string {
	a := strings.TrimSpace(d.Address)
	if a == "" || strings.ContainsAny(a, "/?# \t\r\n\\@") {
		return ""
	}
	host := a
	if ip, err := netip.ParseAddr(a); err == nil && ip.Is6() {
		host = "[" + a + "]"
	} else if strings.Contains(a, ":") {
		return "" // not a bare name or address
	}
	if d.Port > 0 && d.Port != 443 {
		return "https://" + host + ":" + strconv.Itoa(d.Port)
	}
	return "https://" + host
}

// The collector's web interface is not on the port its API (the MCP endpoint, 443) is reached at: it is one port below the cluster
// port list_nodes gives (FlowDirector 19996, LogDirector 11154, ConfigDirector 11111).  The link is made to an IP address, not to a
// name: a node calls itself by its host name, which need not resolve.  The address the collector has here comes first, then the
// nodes' (the primary's before the others', then their addresses on the gateways); the first one that answers on that port is used.  (An address of one of its gateways
// serves the web interface only when the collector has "Also on the gateways' addresses" on, so asking is the only way to know.)
// That address is tried first, on the port of the API, before any of this: see collectorGUINode.  The answer is kept for ten minutes, or one when nothing
// answered.
var (
	guiMu    sync.Mutex
	guiCache = map[string]guiEntry{}
)

type guiEntry struct {
	url string
	at  time.Time
}

const guiTTL = 10 * time.Minute

var guiPorts = map[string]int{"flow": 19996, "log": 11154, "cfg": 11111, "flowdir": 19996, "logdir": 11154, "cfgdir": 11111} // by kind and by platform

// guiLookup and guiAnswers are the network the choice depends on (tests replace them).
var (
	guiLookup = func(ctx context.Context, host string) ([]netip.Addr, error) {
		return net.DefaultResolver.LookupNetIP(ctx, "ip", host)
	}
	// guiAnswers: a TLS handshake completes there.  Nothing is sent, so the certificate is not checked.
	guiAnswers = func(ctx context.Context, hostport string) bool {
		ctx, cancel := context.WithTimeout(ctx, 2*time.Second)
		defer cancel()
		c, err := (&tls.Dialer{Config: &tls.Config{InsecureSkipVerify: true}}).DialContext(ctx, "tcp", hostport)
		if err != nil {
			return false
		}
		c.Close()
		return true
	}
)

func collectorGUINode(ctx context.Context, rd device.CollectorReader, d device.Device) string {
	key := d.Name + "|" + d.Address
	guiMu.Lock()
	if e, ok := guiCache[key]; ok && time.Since(e.at) < guiTTL {
		guiMu.Unlock()
		return e.url
	}
	guiMu.Unlock()
	// The address the collector is configured at is, on a cluster with gateways, an address of the gateway: the node that answers
	// there is the one of the gateway the person is on (the network decides, as it does for the collector's API).  A collector that
	// serves its web interface there (its "Also on the gateways' addresses" setting) is linked to by that address, on the port of
	// its API; only when it does not is a node picked from the node list below.
	if base := collectorGUI(d); base != "" && guiServes(ctx, base) {
		guiMu.Lock()
		guiCache[key] = guiEntry{base, time.Now()}
		guiMu.Unlock()
		return base
	}
	var nodes []string
	port := 0
	if v, err := rd.Read(ctx, "list_nodes", nil); err == nil {
		nodes, port = guiNodes(v, d.Address)
	}
	if port == 0 {
		port = guiPorts[rd.Kind()]
	}
	url, answered := guiPick(ctx, append([]string{d.Address}, nodes...), port)
	if !answered { // the nodes' names do not resolve, or lead nowhere: their own addresses on the gateways they serve
		if v, err := rd.Read(ctx, "get_topology", nil); err == nil {
			if u, ok := guiPick(ctx, guiMembers(v), port); ok {
				url, answered = u, true
			} else if url == "" {
				url = u
			}
		}
	}
	at := time.Now()
	if !answered {
		at = at.Add(time.Minute - guiTTL)
	}
	guiMu.Lock()
	guiCache[key] = guiEntry{url, at}
	guiMu.Unlock()
	return url
}

// guiMembers reads get_topology ([{members [{ip}]}] or {gateways: [...]}): the nodes' own addresses (not the gateways').
func guiMembers(v any) (ips []string) {
	if m, ok := v.(map[string]any); ok {
		v = m["gateways"]
	}
	list, _ := v.([]any)
	for _, x := range list {
		g, _ := x.(map[string]any)
		members, _ := g["members"].([]any)
		for _, m := range members {
			n, _ := m.(map[string]any)
			s, _ := n["ip"].(string)
			if ip, err := netip.ParseAddr(s); err == nil && !ip.IsLinkLocalUnicast() {
				ips = append(ips, s)
			}
		}
	}
	return ips
}

// guiServes: the collector's web interface answers at base (https://host[:port], the address it is configured at): GET / is a page, not
// the 404 of an API-only listener.  The certificate is not checked.  (Tests replace it.)
var guiServes = func(ctx context.Context, base string) bool {
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, base+"/", nil)
	if err != nil {
		return false
	}
	hc := &http.Client{
		Transport:     &http.Transport{TLSClientConfig: &tls.Config{InsecureSkipVerify: true}, DisableKeepAlives: true},
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
	res, err := hc.Do(req)
	if err != nil {
		return false
	}
	defer res.Body.Close()
	return res.StatusCode == http.StatusOK && strings.HasPrefix(res.Header.Get("Content-Type"), "text/html")
}

// guiPick gives https://IP:port for the first of hosts that answers there, else for the first that has an IP address.
func guiPick(ctx context.Context, hosts []string, port int) (url string, answered bool) {
	if port == 0 {
		return "", false
	}
	tried := map[netip.Addr]bool{}
	for _, h := range hosts {
		ip, ok := guiIP(ctx, strings.TrimSpace(h))
		if !ok || tried[ip] {
			continue
		}
		tried[ip] = true
		u := collectorGUI(device.Device{Address: ip.String(), Port: port})
		if guiAnswers(ctx, netip.AddrPortFrom(ip, uint16(port)).String()) {
			return u, true
		}
		if url == "" {
			url = u
		}
	}
	return url, false
}

// guiIP is host as an IP address (IPv4 before IPv6 when a name has both).
func guiIP(ctx context.Context, host string) (netip.Addr, bool) {
	if ip, err := netip.ParseAddr(host); err == nil {
		return ip.Unmap(), ip.Zone() == ""
	}
	if host == "" || strings.ContainsAny(host, "/?#:@\\ \t\r\n") {
		return netip.Addr{}, false
	}
	ips, err := guiLookup(ctx, host)
	if err != nil || len(ips) == 0 {
		return netip.Addr{}, false
	}
	for _, ip := range ips {
		if ip.Unmap().Is4() {
			return ip.Unmap(), true
		}
	}
	return ips[0], true
}

// guiNodes reads list_nodes ([{addr "host:clusterport", primary, reachable}] or {nodes: [...]}): the hosts of the nodes that can be
// reached, the primary first, and the port of their web interface.  A short host name is also tried with the domain of the device's
// own address.
func guiNodes(v any, devAddr string) (hosts []string, port int) {
	if m, ok := v.(map[string]any); ok {
		v = m["nodes"]
	}
	list, _ := v.([]any)
	domain := ""
	if j := strings.Index(devAddr, "."); j > 0 {
		if _, err := netip.ParseAddr(devAddr); err != nil {
			domain = devAddr[j:]
		}
	}
	for _, x := range list {
		n, _ := x.(map[string]any)
		addr, _ := n["addr"].(string)
		if r, has := n["reachable"].(bool); has && !r {
			continue
		}
		host, p, err := net.SplitHostPort(addr)
		if err != nil || host == "" {
			continue
		}
		c, err := strconv.Atoi(p)
		if err != nil || c < 2 || c > 65535 {
			continue
		}
		add := []string{host}
		if domain != "" && !strings.ContainsAny(host, ".:") {
			add = []string{host + domain, host}
		}
		if pr, _ := n["primary"].(bool); pr {
			hosts, port = append(add, hosts...), c-1
			continue
		}
		hosts = append(hosts, add...)
		if port == 0 {
			port = c - 1
		}
	}
	return hosts, port
}
