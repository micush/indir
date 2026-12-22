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
	// the page asks again at every refresh: an answer under half a minute old, for the same width of range, is given again
	key := fmt.Sprint(name, "\x00", ifname, "\x00", to-from)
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
		v, err := rd.Read(ctx, "flow_timeseries", map[string]any{"by": "interface", "exporter": e.exporter, "interface": e.index,
			"from": fmt.Sprint(from), "to": fmt.Sprint(to)})
		if err != nil {
			part.Error = err.Error()
			return part
		}
		if m, _ := v.(map[string]any); m == nil || len(asList(m["series"])) == 0 { // no flows on it in this range
			part.Note = "no flows on ifIndex " + e.index + " in this range"
			return part
		}
		part.Data = map[string]any{"exporter": e.exporter, "ifindex": e.index, "series": v}
		return part
	})
}

func asList(v any) []any { l, _ := v.([]any); return l }

// portIfIndex is the ifIndex a device gives for a port: the SNMP drivers' if_index, or the ifindex of an AOS-CX interface's status or
// configuration (ifindex), or a FortiGate interface's snmp-index.  "" when it gave none.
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
		for _, k := range []string{"if_index", "ifindex", "ifIndex", "snmp-index", "snmp_index"} {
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
