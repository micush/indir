package web

import (
	"context"
	"net/http"
	"strconv"
	"strings"
	"time"

	"indir/device"
	"indir/internal/core"
	"indir/internal/nms"
)

// The NMS pages' API (internal/nms).  Every answer is the whole cluster's: the node asked asks the others and merges, so any node
// answers for every device.  Read-only accounts may use all of it (nothing here changes anything).
//
//	GET /api/nms/devices                                  the inventory with each device's poller and latest state
//	GET /api/nms/device?name=D                            one device's latest snapshot, in full
//	GET /api/nms/series?device=D&kind=K[&key=X]&range=R   a chart: kind if (key: interface), health, sensors, probe (key: probe ID), service (key: service name), poll
//	GET /api/nms/events?[device=D]&range=R[&max=N]        the changes polls found, newest first
//	GET /api/nms/map?gateway=N&layer=2|3                  the Layer 2 or Layer 3 drawing of a gateway's devices
//	GET /api/nms/ifdns, /api/nms/ifdesc                   what the interface names in DNS and the descriptions did last (nms_ifauto.go)
//	GET /api/nms/billing?[bill=ID][&ago=N]                the bills (or one, with its chart) for the period N periods back (0: the current one)

func (w *WebServer) nmsGate(rw http.ResponseWriter) bool {
	if nms.Svc == nil {
		core.JsonError(rw, http.StatusServiceUnavailable, "the poller is not running on this node")
		return false
	}
	return true
}

// nmsRange reads range= (15m, 1h, 6h, 1d, 7d, 30d, 90d, 180d, 365d; 1h when absent), or from= and to= (unix seconds, up to
// 3660 days apart), as from..to.
func nmsRange(r *http.Request) (from, to int64, ok bool) {
	spans := map[string]time.Duration{"15m": 15 * time.Minute, "1h": time.Hour, "6h": 6 * time.Hour, "1d": 24 * time.Hour, "7d": 7 * 24 * time.Hour,
		"30d": 30 * 24 * time.Hour, "90d": 90 * 24 * time.Hour,
		"180d": 180 * 24 * time.Hour, "365d": 365 * 24 * time.Hour}
	if q := r.URL.Query(); q.Get("from") != "" || q.Get("to") != "" {
		from, e1 := strconv.ParseInt(q.Get("from"), 10, 64)
		to, e2 := strconv.ParseInt(q.Get("to"), 10, 64)
		return from, to, e1 == nil && e2 == nil && from > 0 && to > from && to-from <= 3660*86400
	}
	rg := r.URL.Query().Get("range")
	if rg == "" {
		rg = "1h"
	}
	d, ok := spans[rg]
	if !ok {
		return 0, 0, false
	}
	now := time.Now()
	return now.Add(-d).Unix(), now.Unix(), true
}

func (w *WebServer) handleNMSDevices(rw http.ResponseWriter, r *http.Request, s *Session) {
	if !w.nmsGate(rw) {
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
	defer cancel()
	rep := nms.Svc.Devices(ctx)
	out := map[string]any{"node_errors": rep.Errors, "self": rep.Self, "nodes": w.nmsNodeNames(), "poll_s": int(nms.Svc.PollEvery() / time.Second)}
	if q := r.URL.Query(); q.Has("have") { // a page: it says which list it has ("": none yet) and is sent what changed (devdelta.go)
		if err := w.devToks.devicesAnswer(out, rep.Devices, q.Get("have")); err != nil {
			core.JsonError(rw, http.StatusInternalServerError, err.Error())
			return
		}
	} else {
		out["devices"] = rep.Devices
	}
	core.WriteJSON(rw, http.StatusOK, map[string]any{"ok": true, "data": out})
}

// GET /api/nms/dashboard: the Dashboard page (the whole cluster), with the node names for its poller column.
func (w *WebServer) handleNMSDashboard(rw http.ResponseWriter, r *http.Request, s *Session) {
	if !w.nmsGate(rw) {
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
	defer cancel()
	core.WriteJSON(rw, http.StatusOK, map[string]any{"ok": true, "data": nms.Svc.Dashboard(ctx), "nodes": w.nmsNodeNames()})
}

// GET /api/nms/throughput?to=UNIX: the Dashboard's throughput chart as it was at that time.
func (w *WebServer) handleNMSThroughput(rw http.ResponseWriter, r *http.Request, s *Session) {
	if !w.nmsGate(rw) {
		return
	}
	to, err := strconv.ParseInt(r.URL.Query().Get("to"), 10, 64)
	if err != nil || to <= 86400 || to > time.Now().Unix()+60 {
		core.JsonError(rw, http.StatusBadRequest, "to= is a time in the past, in unix seconds")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
	defer cancel()
	core.WriteJSON(rw, http.StatusOK, map[string]any{"ok": true, "data": nms.Svc.Throughput(ctx, to)})
}

// GET /api/nms/fleet?what=interfaces&q=words&device=words&state=down&min=80&max=500: one question to every device (nms/fleet.go).
func (w *WebServer) handleNMSFleet(rw http.ResponseWriter, r *http.Request, s *Session) {
	if !w.nmsGate(rw) {
		return
	}
	q := r.URL.Query()
	what := strings.ToLower(strings.TrimSpace(q.Get("what")))
	if !core.ContainsStr(nms.FleetWhat, what) || what == "devices" {
		core.JsonError(rw, http.StatusBadRequest, "what= is one of "+strings.Join(nms.FleetWhat[1:], ", "))
		return
	}
	req := nms.FleetReq{What: what, Words: strings.Fields(q.Get("q")), Devices: strings.Fields(q.Get("device")), State: q.Get("state")}
	req.Min, _ = strconv.ParseFloat(q.Get("min"), 64)
	req.Max, _ = strconv.Atoi(q.Get("max"))
	ctx, cancel := context.WithTimeout(r.Context(), 40*time.Second)
	defer cancel()
	rep, err := nms.Svc.Fleet(ctx, req)
	if err != nil {
		core.JsonError(rw, http.StatusBadRequest, err.Error())
		return
	}
	core.WriteJSON(rw, http.StatusOK, map[string]any{"ok": true, "data": rep, "nodes": w.nmsNodeNames()})
}

// GET /api/nms/map?gateway=N&layer=2|3: the Layer 2 and Layer 3 drawings of the Topology page (nms/netmap.go).
func (w *WebServer) handleNMSMap(rw http.ResponseWriter, r *http.Request, s *Session) {
	if !w.nmsGate(rw) {
		return
	}
	gateway, err := strconv.Atoi(r.URL.Query().Get("gateway"))
	layer := r.URL.Query().Get("layer")
	if err != nil || layer != "2" && layer != "3" {
		core.JsonError(rw, http.StatusBadRequest, "gateway= is a gateway's number, layer= is 2 or 3")
		return
	}
	n, _ := strconv.Atoi(layer)
	ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
	defer cancel()
	core.WriteJSON(rw, http.StatusOK, map[string]any{"ok": true, "data": nms.Svc.Map(ctx, gateway, n)})
}

// GET /api/places?q=ADDRESS: the towns an address may be in, with their coordinates, from the program's own list (core/places.go).
func (w *WebServer) handlePlaces(rw http.ResponseWriter, r *http.Request, s *Session) {
	q := r.URL.Query().Get("q")
	if len(q) > 300 {
		core.JsonError(rw, http.StatusBadRequest, "q= is an address of at most 300 characters")
		return
	}
	out := []map[string]any{}
	for _, p := range core.FindPlaces(q, 5) {
		out = append(out, map[string]any{"label": p.Label(), "latitude": p.Lat, "longitude": p.Lon})
	}
	core.WriteJSON(rw, http.StatusOK, map[string]any{"ok": true, "data": out})
}

// GET /api/nms/sitemap: the lines between the gateways on Topology ▸ Map (nms/sitemap.go).
func (w *WebServer) handleNMSSiteMap(rw http.ResponseWriter, r *http.Request, s *Session) {
	if !w.nmsGate(rw) {
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
	defer cancel()
	core.WriteJSON(rw, http.StatusOK, map[string]any{"ok": true, "data": nms.Svc.SiteMap(ctx)})
}

// GET /api/nms/billing: every bill for a period, or one bill (bill=ID) with the chart of its five-minute slots.
func (w *WebServer) handleNMSBilling(rw http.ResponseWriter, r *http.Request, s *Session) {
	if !w.nmsGate(rw) {
		return
	}
	q := r.URL.Query()
	ago := 0
	if v := q.Get("ago"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 0 || n > 60 {
			core.JsonError(rw, http.StatusBadRequest, "ago is how many periods back, 0 to 60")
			return
		}
		ago = n
	}
	ctx, cancel := context.WithTimeout(r.Context(), 60*time.Second)
	defer cancel()
	core.WriteJSON(rw, http.StatusOK, map[string]any{"ok": true, "data": nms.Svc.Billing(ctx, q.Get("bill"), ago)})
}

// nmsNodeNames is the host name of every node by its node ID, for the Poller column.
func (w *WebServer) nmsNodeNames() map[string]string {
	out := map[string]string{}
	if w.Mg == nil || w.Mg.Cluster() == nil || !w.Mg.Cluster().Enabled() {
		return out
	}
	for _, p := range w.Mg.Cluster().View().Peers {
		name := core.FirstNonEmpty(p.Hostname, p.Addr)
		if p.NodeID != "" {
			out[p.NodeID] = name
		}
	}
	return out
}

func (w *WebServer) handleNMSDevice(rw http.ResponseWriter, r *http.Request, s *Session) {
	if !w.nmsGate(rw) {
		return
	}
	name := r.URL.Query().Get("name")
	if name == "" {
		core.JsonError(rw, http.StatusBadRequest, "name= is the device")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
	defer cancel()
	// the newest rates are asked of the nodes at the same time as the snapshot, not after it
	tr := core.TraceFrom(r.Context())
	ratesCh := make(chan map[string]nms.IfRate, 1)
	t0 := time.Now()
	go func() { ratesCh <- nms.Svc.LastRates(ctx, name); tr.Step(t0, "rates (samples from the nodes)") }()
	t1 := time.Now()
	sn, owner, views, errs := nms.Svc.DeviceFor(ctx, name, true)
	tr.Step(t1, "snapshot from the nodes")
	// the rates are a nicety: a node that is slow to hand over its samples (or a device with none in the last minutes, which makes
	// the call wait for every node) does not hold the page up, which has the snapshot already
	var rates map[string]nms.IfRate
	select {
	case rates = <-ratesCh:
	case <-time.After(2 * time.Second):
		tr.Step(t1, "rates not waited for")
	}
	t2 := time.Now()
	platform, disabled := "", false
	var watch []string // the services chosen to watch (the device's option services): what is configured, whether or not a poll has read them yet
	if dc, _, err := w.Mg.LiveConfig(); err == nil {
		for _, d := range dc.EffectiveDevices() {
			if d.Name == name {
				platform, watch, disabled = d.Platform, device.WatchedServices(d), d.Disabled
			}
		}
	}
	tr.Step(t2, "configuration and node names")
	core.WriteJSON(rw, http.StatusOK, map[string]any{"ok": true, "data": map[string]any{"platform": platform, "disabled": disabled, "watch": watch, "snap": sn, "poller": owner, "views": views, "copy": nms.Svc.CopyOn(name), "rates": rates, "link_rates": nms.Svc.LinkRatesOf(name), "if_tags": nms.Svc.IfTagsOf(name), "port_checks": nms.Svc.PortChecksOf(name), "notes": nms.Svc.NotesOf(name), "node_errors": errs,
		"nodes": w.nmsNodeNames(), "poll_s": int(nms.Svc.PollEveryOf(name) / time.Second), "cluster_poll_s": int(nms.Svc.PollEvery() / time.Second), "collectors": nms.Svc.CollectorKinds()}})
}

func (w *WebServer) handleNMSSeries(rw http.ResponseWriter, r *http.Request, s *Session) {
	if !w.nmsGate(rw) {
		return
	}
	q := r.URL.Query()
	dev, kind, key := q.Get("device"), q.Get("kind"), q.Get("key")
	from, to, ok := nmsRange(r)
	if dev == "" || !ok {
		core.JsonError(rw, http.StatusBadRequest, "device= and range= (15m to 365d, or from= and to=)")
		return
	}
	max := 600
	if n, err := strconv.Atoi(q.Get("points")); err == nil && n >= 50 && n <= 5000 {
		max = n
	}
	ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
	defer cancel()
	// a span that holds many times what the chart can draw (max points, each the average of a stretch) is read with the samples a
	// quarter of a stretch apart: ninety days of one-minute samples are read as one in 54 (a week as one in 4).  The poll chart
	// counts every poll, so it reads them all.
	var minGap int64
	if kind == "if" { // (the others have no use for the counters, and are read without them, every sample)
		if g := (to - from) / int64(max*4); g > int64(nms.Svc.PollEvery()/time.Second)*2 {
			minGap = g
		}
	}
	smp, errs := nms.Svc.MergedSamplesGap(ctx, dev, from, to, minGap, kind != "if" && kind != "poll")
	if kind == "poll" {
		every := int64(nms.Svc.PollEvery() / time.Second)
		coarse := nms.Svc.Coarse(from, to)
		gap := every * 3
		if coarse {
			gap = 2*3600 + 600
		}
		ser := nms.EndGap(nms.Thin(nms.PollSeries(smp), max), to, gap)
		if coarse && ser.Step < 3600 {
			ser.Step = 3600
		}
		core.WriteJSON(rw, http.StatusOK, map[string]any{"ok": true, "data": map[string]any{"series": ser, "stats": nms.StatsOfPolls(smp), "from": from, "to": to, "node_errors": errs}})
		return
	}
	if kind != "probe" || key != nms.OwnProbe { // of a ping, a poll that failed is a reading: nothing came back
		smp = nms.DataOnly(smp)
	}
	gap := int64(nms.Svc.PollEvery()/time.Second) * 3
	coarse := nms.Svc.Coarse(from, to) // read a sample an hour: a gap is more than two hours then
	if coarse {
		if gap < 2*3600+600 {
			gap = 2*3600 + 600
		}
	}
	if minGap > 0 { // the samples are a stretch apart: a gap is more than two of them
		apart := minGap
		if coarse && apart < 3600 {
			apart = 3600
		}
		if g := apart*2 + int64(nms.Svc.PollEvery()/time.Second); g > gap {
			gap = g
		}
	}
	var ser nms.Series
	switch kind {
	case "if":
		if key == "" {
			core.JsonError(rw, http.StatusBadRequest, "key= is the interface")
			return
		}
		ser = nms.IfSeriesRates(smp, key, gap, nms.Svc.LinkRatesOf(dev)[key])
	case "health":
		ser = nms.GaugeSeries(smp, nms.HealthPick, gap)
	case "sensors":
		ser = nms.GaugeSeries(smp, nms.SensorPick, gap)
	case "memory":
		ser = nms.GaugeSeries(smp, nms.MemoryPick, gap)
	case "storage":
		ser = nms.GaugeSeries(smp, nms.StoragePick, gap)
	case "probe":
		if !strings.Contains(key, ":") && key != "ping" { // IP SLA and ping-MIB IDs hold a colon; a ping device's own probe is "ping"
			core.JsonError(rw, http.StatusBadRequest, "key= is the probe's ID")
			return
		}
		ser = nms.GaugeSeries(smp, nms.ProbePick(key), gap)
	case "uptime":
		ser = nms.TrimLead(nms.GaugeSeries(smp, nms.UptimePick, gap))
	case "service":
		if key == "" {
			core.JsonError(rw, http.StatusBadRequest, "key= is the service")
			return
		}
		ser = nms.TrimLead(nms.GaugeSeries(smp, nms.ServicePick(key), gap))
	case "port":
		if _, err := strconv.Atoi(key); err != nil {
			core.JsonError(rw, http.StatusBadRequest, "key= is the port number")
			return
		}
		ser = nms.TrimLead(nms.GaugeSeries(smp, nms.PortPick(key), gap))
	default:
		core.JsonError(rw, http.StatusBadRequest, "kind= is if, health, sensors, memory, storage, uptime, probe, service, port or poll")
		return
	}
	ser = nms.Thin(ser, max)
	ser = nms.EndGap(ser, to, gap)
	if coarse && ser.Step < 3600 {
		ser.Step = 3600 // or the chart lays the hours out in slots of one poll, mostly empty
	}
	core.WriteJSON(rw, http.StatusOK, map[string]any{"ok": true, "data": map[string]any{"series": ser, "from": from, "to": to, "node_errors": errs}})
}

func (w *WebServer) handleNMSEvents(rw http.ResponseWriter, r *http.Request, s *Session) {
	if !w.nmsGate(rw) {
		return
	}
	from, to, ok := nmsRange(r)
	if !ok {
		core.JsonError(rw, http.StatusBadRequest, "range= is 15m to 365d, or from= and to=")
		return
	}
	max, _ := strconv.Atoi(r.URL.Query().Get("max"))
	ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
	defer cancel()
	evs, errs := nms.Svc.Events(ctx, r.URL.Query().Get("device"), from, to, max)
	if evs == nil {
		evs = []nms.Event{}
	}
	core.WriteJSON(rw, http.StatusOK, map[string]any{"ok": true, "data": map[string]any{"events": evs, "node_errors": errs}})
}

// handleNMSFlows is a device's Flows: what the FlowDirector clusters of the inventory saw it export (nms/collect.go).
func (w *WebServer) handleNMSFlows(rw http.ResponseWriter, r *http.Request, s *Session) {
	if !w.nmsGate(rw) {
		return
	}
	dev := r.URL.Query().Get("device")
	from, to, ok := nmsRange(r)
	if dev == "" || !ok {
		core.JsonError(rw, http.StatusBadRequest, "device= and range= (15m to 365d, or from= and to=)")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 40*time.Second)
	defer cancel()
	rep, err := nms.Svc.Flows(ctx, dev, from, to)
	if err != nil {
		core.JsonError(rw, http.StatusBadRequest, err.Error())
		return
	}
	core.WriteJSON(rw, http.StatusOK, map[string]any{"ok": true, "data": rep})
}

// handleNMSInterfaceFlows is one interface's flows (device=, interface=, range=): the traffic the FlowDirector saw on it, in and out.
func (w *WebServer) handleNMSInterfaceFlows(rw http.ResponseWriter, r *http.Request, s *Session) {
	if !w.nmsGate(rw) {
		return
	}
	dev, ifn := r.URL.Query().Get("device"), r.URL.Query().Get("interface")
	from, to, ok := nmsRange(r)
	if dev == "" || ifn == "" || !ok {
		core.JsonError(rw, http.StatusBadRequest, "device=, interface= and range= (15m to 365d, or from= and to=)")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 40*time.Second)
	defer cancel()
	rep, err := nms.Svc.InterfaceFlows(ctx, dev, ifn, from, to)
	if err != nil {
		core.JsonError(rw, http.StatusBadRequest, err.Error())
		return
	}
	core.WriteJSON(rw, http.StatusOK, map[string]any{"ok": true, "data": rep})
}

// handleNMSLogs is a device's Logs (without device=, every device's): what the LogDirector clusters of the inventory received from it (nms/collect.go).
func (w *WebServer) handleNMSLogs(rw http.ResponseWriter, r *http.Request, s *Session) {
	if !w.nmsGate(rw) {
		return
	}
	q := r.URL.Query()
	dev := q.Get("device")
	from, to, ok := nmsRange(r)
	if !ok {
		core.JsonError(rw, http.StatusBadRequest, "range= (15m to 365d, or from= and to=), and device= for one device (none: every device)")
		return
	}
	limit, _ := strconv.Atoi(q.Get("limit"))
	ctx, cancel := context.WithTimeout(r.Context(), 40*time.Second)
	defer cancel()
	if dev == "" { // every device's logs
		rep, err := nms.Svc.LogsAll(ctx, from, to, strings.TrimSpace(q.Get("q")), q.Get("severity"), q.Get("host"), q.Get("program"), limit)
		if err != nil {
			core.JsonError(rw, http.StatusBadRequest, err.Error())
			return
		}
		core.WriteJSON(rw, http.StatusOK, map[string]any{"ok": true, "data": rep})
		return
	}
	rep, err := nms.Svc.Logs(ctx, dev, from, to, strings.TrimSpace(q.Get("q")), q.Get("severity"), q.Get("host"), q.Get("program"), limit)
	if err != nil {
		core.JsonError(rw, http.StatusBadRequest, err.Error())
		return
	}
	core.WriteJSON(rw, http.StatusOK, map[string]any{"ok": true, "data": rep})
}

// handleNMSConfigs is a device's Configs: the versions of its configuration that the ConfigDirector clusters of the inventory hold (nms/configs.go).
func (w *WebServer) handleNMSConfigs(rw http.ResponseWriter, r *http.Request, s *Session) {
	if w.ro(s) { // configurations hold what the network keeps secret: a read-only account does not see them (the tab is not offered either)
		core.JsonError(rw, http.StatusForbidden, "configurations are not available to a read-only account")
		return
	}
	if !w.nmsGate(rw) {
		return
	}
	dev := r.URL.Query().Get("device")
	if dev == "" {
		core.JsonError(rw, http.StatusBadRequest, "device=")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 40*time.Second)
	defer cancel()
	rep, err := nms.Svc.Configs(ctx, dev)
	if err != nil {
		core.JsonError(rw, http.StatusBadRequest, err.Error())
		return
	}
	core.WriteJSON(rw, http.StatusOK, map[string]any{"ok": true, "data": rep})
}

// handleNMSConfigDiff is what changed between two versions (collector=, backup= as Configs gave them, from=, to=, noise=0 to show time stamps).
func (w *WebServer) handleNMSConfigDiff(rw http.ResponseWriter, r *http.Request, s *Session) {
	if w.ro(s) { // configurations hold what the network keeps secret: a read-only account does not see them (the tab is not offered either)
		core.JsonError(rw, http.StatusForbidden, "configurations are not available to a read-only account")
		return
	}
	if !w.nmsGate(rw) {
		return
	}
	q := r.URL.Query()
	ctx, cancel := context.WithTimeout(r.Context(), 40*time.Second)
	defer cancel()
	n, _ := strconv.Atoi(q.Get("context"))
	if q.Get("context") == "" {
		n = 3
	}
	v, err := nms.Svc.ConfigDiff(ctx, q.Get("collector"), q.Get("backup"), q.Get("from"), q.Get("to"), q.Get("noise") != "0", n)
	if err != nil {
		core.JsonError(rw, http.StatusBadRequest, err.Error())
		return
	}
	core.WriteJSON(rw, http.StatusOK, map[string]any{"ok": true, "data": v})
}

// handleNMSConfigText is one configuration, a part at a time (offset= is next_offset of the part before).
func (w *WebServer) handleNMSConfigText(rw http.ResponseWriter, r *http.Request, s *Session) {
	if w.ro(s) { // configurations hold what the network keeps secret: a read-only account does not see them (the tab is not offered either)
		core.JsonError(rw, http.StatusForbidden, "configurations are not available to a read-only account")
		return
	}
	if !w.nmsGate(rw) {
		return
	}
	q := r.URL.Query()
	ctx, cancel := context.WithTimeout(r.Context(), 40*time.Second)
	defer cancel()
	off, _ := strconv.Atoi(q.Get("offset"))
	v, err := nms.Svc.ConfigText(ctx, q.Get("collector"), q.Get("backup"), q.Get("version"), off)
	if err != nil {
		core.JsonError(rw, http.StatusBadRequest, err.Error())
		return
	}
	core.WriteJSON(rw, http.StatusOK, map[string]any{"ok": true, "data": v})
}

// handleNMSRecheck polls a device again now: the node that polls it is told to, and does it at its next round.
func (w *WebServer) handleNMSRecheck(rw http.ResponseWriter, r *http.Request, s *Session) {
	if !w.nmsGate(rw) {
		return
	}
	name := r.URL.Query().Get("name")
	if name == "" {
		core.JsonError(rw, http.StatusBadRequest, "name= is the device")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
	defer cancel()
	if !nms.Svc.Recheck(ctx, name) {
		core.JsonError(rw, http.StatusConflict, "No node polls "+name+" now (it is paused, or not in the inventory).")
		return
	}
	core.WriteJSON(rw, http.StatusOK, map[string]any{"ok": true, "data": map[string]any{"queued": name}})
}

// handleNMSBackup backs a device up now, in the ConfigDirector that holds it (name=).
func (w *WebServer) handleNMSBackup(rw http.ResponseWriter, r *http.Request, s *Session) {
	if w.ro(s) {
		core.JsonError(rw, http.StatusForbidden, "a read-only account cannot start a backup")
		return
	}
	if !w.nmsGate(rw) {
		return
	}
	name := r.URL.Query().Get("name")
	if name == "" {
		core.JsonError(rw, http.StatusBadRequest, "name= is the device")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 3*time.Minute)
	defer cancel()
	msg, err := nms.Svc.BackupNow(ctx, name)
	if err != nil {
		core.JsonError(rw, http.StatusBadGateway, err.Error())
		return
	}
	core.WriteJSON(rw, http.StatusOK, map[string]any{"ok": true, "data": map[string]any{"message": msg}})
}

// handleNMSSNMPWalk reads a subtree of an SNMP device (name=, oid=) with the device's login, on the node that polls it (the Devices menu's SNMP walk).
func (w *WebServer) handleNMSSNMPWalk(rw http.ResponseWriter, r *http.Request, s *Session) {
	if !w.nmsGate(rw) {
		return
	}
	name, oid := r.URL.Query().Get("name"), strings.TrimSpace(r.URL.Query().Get("oid"))
	if name == "" {
		core.JsonError(rw, http.StatusBadRequest, "name= is the device")
		return
	}
	if oid == "" {
		oid = "1.3.6.1.2.1.1"
	}
	ctx, cancel := context.WithTimeout(r.Context(), 55*time.Second)
	defer cancel()
	text, err := nms.Svc.SNMPWalk(ctx, name, oid)
	if err != nil {
		core.JsonError(rw, http.StatusBadGateway, err.Error())
		return
	}
	n := 0
	for _, l := range strings.Split(text, "\n") {
		if strings.TrimSpace(l) != "" {
			n++
		}
	}
	core.WriteJSON(rw, http.StatusOK, map[string]any{"ok": true, "data": map[string]any{"oid": oid, "text": text, "count": n, "truncated": n >= nms.SNMPWalkMax}})
}

// handleNMSServices lists every service of a Linux or Windows device, for choosing the ones to watch (the option services).
func (w *WebServer) handleNMSServices(rw http.ResponseWriter, r *http.Request, s *Session) {
	if !w.nmsGate(rw) {
		return
	}
	name := r.URL.Query().Get("name")
	if name == "" {
		core.JsonError(rw, http.StatusBadRequest, "name= is the device")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 40*time.Second)
	defer cancel()
	l, err := nms.Svc.ServicesOf(ctx, name)
	if err != nil {
		core.JsonError(rw, http.StatusBadGateway, err.Error())
		return
	}
	core.WriteJSON(rw, http.StatusOK, map[string]any{"ok": true, "data": map[string]any{"services": l}})
}

// handleOUI answers GET /api/oui?mac=aa:bb:cc:dd:ee:ff: who made the interface (the list is built into the program).
func (w *WebServer) handleOUI(rw http.ResponseWriter, r *http.Request, s *Session) {
	info, ok := nms.LookupOUI(r.URL.Query().Get("mac"))
	if !ok {
		core.JsonError(rw, http.StatusBadRequest, "mac is a MAC address, such as aa:bb:cc:dd:ee:ff, aabb.ccdd.eeff or aa-bb-cc-dd-ee-ff")
		return
	}
	core.WriteJSON(rw, http.StatusOK, map[string]any{"ok": true, "data": info})
}
