package nms

import (
	"context"
	"fmt"
	"net/netip"
	"sort"
	"strings"
	"sync"
	"time"

	"indir/device"
)

// An interface's flows (Devices ▸ a device ▸ Interfaces ▸ an interface): the traffic the FlowDirector saw on it, in and out.
// The device does not say its ifIndex, so the interface is found the way FlowDirector knows it: by the name its exporter gives the
// ifIndex (from the exporter's option templates).  An exporter that sends no names, or names it differently, shows nothing.
//
// A server seldom exports its own flows: for one, the flows the network's exporters saw to and from the interface's addresses are shown
// (FlowDirector counts a flow that several of them saw once).

const ifMapLife = 5 * time.Minute

type ifEntry struct {
	exporter string
	index    string
}
type ifMap struct {
	at time.Time
	by map[string]ifEntry // lower-case interface name -> exporter and ifIndex
}

const ifReplyLife = 30 * time.Second

type ifReply struct {
	at  time.Time
	rep CollectReply
}

var (
	ifMu      sync.Mutex
	ifCache   = map[string]ifMap{} // collector + exporters
	ifReplies = map[string]ifReply{}
	ifIndexes = map[ifIndexKey]ifIndexEntry{}
)

const (
	ifIndexLife = 10 * time.Minute
	ifIndexNone = time.Minute
)

type ifIndexKey struct {
	s   *Service
	dev string
}

type ifIndexEntry struct {
	at time.Time
	by map[string]string // interface name -> ifIndex
}

// ifNames reads flow_top by interface for the exporters (the biggest 1000 of the last day) and keeps the names it knows.
func ifNames(ctx context.Context, rd device.CollectorReader, collector string, exporters []string, now int64) (map[string]ifEntry, error) {
	key := collector + "\x00" + strings.Join(exporters, ",")
	ifMu.Lock()
	e, ok := ifCache[key]
	ifMu.Unlock()
	if ok && time.Since(e.at) < ifMapLife {
		return e.by, nil
	}
	v, err := rd.Read(ctx, "flow_top", map[string]any{"by": "interface", "limit": 1000, "exporter": strings.Join(exporters, ","),
		"from": fmt.Sprint(now - 86400), "to": fmt.Sprint(now)})
	if err != nil {
		return nil, err
	}
	by := map[string]ifEntry{}
	if m, ok := v.(map[string]any); ok {
		rows, _ := m["rows"].([]any)
		for _, x := range rows {
			r, _ := x.(map[string]any)
			g, _ := r["group"].(map[string]any)
			n, _ := r["names"].(map[string]any)
			name := ifKey(str(n, "interface"))
			if name == "" || str(g, "ifindex") == "" {
				continue
			}
			if _, dup := by[name]; !dup { // the biggest first: the same name on two exporters keeps the busier
				by[name] = ifEntry{exporter: str(g, "exporter"), index: str(g, "ifindex")}
			}
		}
	}
	ifMu.Lock()
	ifCache[key] = ifMap{at: time.Now(), by: by}
	ifMu.Unlock()
	return by, nil
}

// InterfaceFlows is the traffic over time, in and out, that the FlowDirector clusters saw on one interface of a device from..to.
// A part with no Data has nothing: no exporter of the device, no name that is this interface, or no flows in the range.
func (s *Service) InterfaceFlows(ctx context.Context, name, ifname string, from, to int64) (CollectReply, error) {
	// the page asks again at every refresh: an answer under half a minute old, for the same width of range up to now, is given again;
	// of a stretch in the past (the charts were dragged), only for that stretch
	key := fmt.Sprint(name, "\x00", ifname, "\x00", to-from)
	if to < time.Now().Unix()-60 {
		key = fmt.Sprint(key, "\x00", to)
	}
	ifMu.Lock()
	if e, ok := ifReplies[key]; ok && time.Since(e.at) < ifReplyLife {
		ifMu.Unlock()
		return e.rep, nil
	}
	ifMu.Unlock()
	rep, err := s.interfaceFlows(ctx, name, ifname, from, to)
	if err == nil && ctx.Err() == nil {
		ifMu.Lock()
		if len(ifReplies) > 500 {
			ifReplies = map[string]ifReply{}
		}
		ifReplies[key] = ifReply{at: time.Now(), rep: rep}
		ifMu.Unlock()
	}
	return rep, err
}

func (s *Service) interfaceFlows(ctx context.Context, name, ifname string, from, to int64) (CollectReply, error) {
	want := ifKey(ifname)
	idx := portIfIndex(s, ctx, name, ifname) // the port's own ifIndex, when the device gave it: no name is needed then
	hosts := s.hostAddrs(ctx, name, ifname)
	return s.collect(ctx, name, "flow", func(ctx context.Context, rd device.CollectorReader, d device.Device, addrs []netip.Addr, _ []string) CollectorPart {
		part := exporterFlows(ctx, rd, d, addrs, name, ifname, want, idx, from, to)
		if part.Data == nil && len(hosts) > 0 {
			data, err := hostFlows(ctx, rd, hosts, from, to)
			switch {
			case err != nil && part.Error == "":
				part.Error = err.Error()
			case data != nil:
				part.Data, part.Error, part.Note = data, "", ""
			}
		}
		return part
	})
}

// hostPlatforms are the servers: what goes in and out of their interfaces is their own traffic.  (A router's is mostly that of others: the
// flows to and from its own address would say little of the interface.)
var hostPlatforms = map[string]bool{"linux": true, "windows": true, "winrm": true}

// hostAddrs are the addresses of a server's interface, for hostFlows; none for any other device, for the loopback interface (an anycast
// address stands on it, on many nodes) and for an interface with only link-local addresses.
func (s *Service) hostAddrs(ctx context.Context, name, ifname string) []string {
	devs, _, _ := s.inventory()
	host := false
	for _, d := range devs {
		host = host || d.Name == name && hostPlatforms[strings.ToLower(d.Platform)]
	}
	if !host || ifname == "lo" {
		return nil
	}
	sn, _, _, _ := s.Device(ctx, name)
	if sn == nil {
		return nil
	}
	var out []string
	for _, p := range sn.Ports {
		if p.Name != ifname {
			continue
		}
		for _, x := range p.Addresses {
			x, _, _ = strings.Cut(x, "/")
			a, err := netip.ParseAddr(x)
			if a = a.Unmap().WithZone(""); err == nil && !a.IsLoopback() && !a.IsLinkLocalUnicast() && !a.IsUnspecified() {
				out = append(out, a.String())
			}
		}
	}
	return out
}

// hostFlows is the traffic to (in) and from (out) the addresses, in the form of a report by interface; nil when there was none.
func hostFlows(ctx context.Context, rd device.CollectorReader, hosts []string, from, to int64) (map[string]any, error) {
	list := strings.Join(hosts, ",")
	var series []any
	var step any
	for _, x := range [][2]string{{"dst", "in"}, {"src", "out"}} {
		v, err := rd.Read(ctx, "flow_timeseries", flowSeriesArgs(map[string]any{x[0]: list}, from, to))
		if err != nil {
			return nil, err
		}
		m, _ := flowSeriesCut(v, from, to).(map[string]any)
		l := asList(m["series"])
		if len(l) == 0 {
			continue
		}
		all, _ := l[0].(map[string]any) // the first is everything that matched
		if pts := asList(all["points"]); len(pts) > 0 {
			series = append(series, map[string]any{"group": map[string]any{"direction": x[1]}, "points": pts})
			step = m["step_sec"]
		}
	}
	if len(series) == 0 {
		return nil, nil
	}
	return map[string]any{"hosts": hosts, "series": map[string]any{"step_sec": step, "series": series}}, nil
}

// hasDirection says that a report by interface has a series of the interface, beside the one of everything that matched.
func hasDirection(l []any) bool {
	for _, x := range l {
		m, _ := x.(map[string]any)
		if g, _ := m["group"].(map[string]any); str(g, "direction") != "" {
			return true
		}
	}
	return false
}

// exporterFlows is what the device itself exported of the interface.
func exporterFlows(ctx context.Context, rd device.CollectorReader, d device.Device, addrs []netip.Addr, name, ifname, want, idx string, from, to int64) CollectorPart {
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
	if len(m) == 0 || want == "" {
		part.Note = "no exporter of " + name + " is known to " + d.Name
		return part
	}
	e := ifEntry{exporter: strings.Join(part.Matched, ","), index: idx}
	if idx == "" {
		names, err := ifNames(ctx, rd, d.Name, part.Matched, to)
		if err != nil {
			part.Error = err.Error()
			return part
		}
		var ok bool
		if e, ok = names[want]; !ok {
			known := make([]string, 0, len(names))
			for n := range names {
				known = append(known, n)
			}
			sort.Strings(known)
			if len(known) > 6 {
				known = known[:6]
			}
			part.Note = "the device gave no ifIndex for " + ifname + ", and its exporter names no interface that way"
			if len(known) > 0 {
				part.Note += " (it names " + strings.Join(known, ", ") + ")"
			} else {
				part.Note += " (it names none: it sends ifIndex numbers only)"
			}
			return part
		}
	}
	v, err := rd.Read(ctx, "flow_timeseries", flowSeriesArgs(map[string]any{"by": "interface", "exporter": e.exporter, "interface": e.index}, from, to))
	if err != nil {
		part.Error = err.Error()
		return part
	}
	if m, _ := v.(map[string]any); m == nil || !hasDirection(asList(m["series"])) { // no flows on it in this range
		part.Note = "no flows on ifIndex " + e.index + " in this range"
		return part
	}
	part.Data = map[string]any{"exporter": e.exporter, "ifindex": e.index, "series": flowSeriesCut(v, from, to)}
	return part
}

func asList(v any) []any { l, _ := v.([]any); return l }

// portIfIndex is the ifIndex a device gives for a port: the SNMP drivers' if_index, or the ifindex of an AOS-CX interface's status or
// configuration (ifindex), a FortiGate interface's snmp-index, or an IOS-XE interface's if-index.  "" when it gave none.
//
// The whole snapshot of a device is asked of every node to find them, so all its ports' are kept for ifIndexLife (a device may number
// them anew when it restarts).  A device with none to give, or not polled yet, is asked again after ifIndexNone.
func portIfIndex(s *Service, ctx context.Context, name, ifname string) string {
	ifMu.Lock()
	e, ok := ifIndexes[ifIndexKey{s, name}]
	ifMu.Unlock()
	life := ifIndexLife
	if len(e.by) == 0 {
		life = ifIndexNone
	}
	if ok && time.Since(e.at) < life {
		return e.by[ifname]
	}
	sn, _, _, _ := s.Device(ctx, name)
	if sn == nil {
		return ""
	}
	e = ifIndexEntry{at: time.Now(), by: map[string]string{}}
	for _, p := range sn.Ports {
		if x := ifIndexOf(p.Properties); x != "" {
			e.by[p.Name] = x
		}
	}
	ifMu.Lock()
	if len(ifIndexes) > 1000 {
		ifIndexes = map[ifIndexKey]ifIndexEntry{}
	}
	ifIndexes[ifIndexKey{s, name}] = e
	ifMu.Unlock()
	return e.by[ifname]
}

// ifIndexOf looks for the ifIndex among a port's properties and its status and configuration.
func ifIndexOf(props map[string]any) string {
	maps := []map[string]any{props}
	for _, k := range []string{"status", "configuration"} {
		if m, ok := props[k].(map[string]any); ok {
			maps = append(maps, m)
		}
	}
	for _, m := range maps {
		for _, k := range []string{"if_index", "ifindex", "ifIndex", "snmp-index", "snmp_index", "if-index"} {
			if v, ok := m[k]; ok && v != nil {
				if f, ok := v.(float64); ok && f > 0 {
					return fmt.Sprint(int64(f))
				}
				if x := strings.TrimSpace(fmt.Sprint(v)); x != "" && x != "0" {
					return x
				}
			}
		}
	}
	return ""
}
