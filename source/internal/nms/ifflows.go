package nms

import (
	"context"
	"fmt"
	"net/netip"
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

var (
	ifMu    sync.Mutex
	ifCache = map[string]ifMap{} // collector + exporters
)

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
			name := strings.ToLower(str(n, "interface"))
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
	want := strings.ToLower(strings.TrimSpace(ifname))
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
			return part
		}
		names, err := ifNames(ctx, rd, d.Name, part.Matched, to)
		if err != nil {
			part.Error = err.Error()
			return part
		}
		e, ok := names[want]
		if !ok {
			return part
		}
		v, err := rd.Read(ctx, "flow_timeseries", map[string]any{"by": "interface", "exporter": e.exporter, "interface": e.index,
			"from": fmt.Sprint(from), "to": fmt.Sprint(to)})
		if err != nil {
			part.Error = err.Error()
			return part
		}
		part.Data = map[string]any{"exporter": e.exporter, "ifindex": e.index, "series": v}
		return part
	})
}
