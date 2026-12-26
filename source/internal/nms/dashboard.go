package nms

import (
	"context"
	"math"
	"regexp"
	"sort"
	"sync"
	"time"

	"indir/device"
)

// The Dashboard page (GET /api/nms/dashboard): the whole cluster in one answer.  Each node works out its part from what it keeps
// (op "dash": the ports, the traffic now and over the last hours, the probes and sensors of every device it holds a snapshot of),
// and the node that was asked merges the parts with the device list and the events.  A device kept by two nodes (its copy) is
// counted once, from the node with the newer snapshot.

// DashIf is one interface's traffic between the last two polls.
type DashIf struct {
	Device    string   `json:"device"`
	Name      string   `json:"name"`
	Desc      string   `json:"desc,omitempty"`
	InBps     float64  `json:"in_bps"`
	OutBps    float64  `json:"out_bps"`
	InUtil    *float64 `json:"in_util,omitempty"`
	OutUtil   *float64 `json:"out_util,omitempty"`
	SpeedMbps int64    `json:"speed_mbps,omitempty"`
}

// dashPart is one device as a node sees it (the op "dash").
type dashPart struct {
	Device     string    `json:"device"`
	At         int64     `json:"at"`
	PortsUp    int       `json:"pu"`
	PortsDown  int       `json:"pd"`
	PortsAdmin int       `json:"pa"`
	InBps      float64   `json:"in"`
	OutBps     float64   `json:"out"`
	Top        []DashIf  `json:"top,omitempty"`
	HistT      []int64   `json:"ht,omitempty"` // bucket start times
	HistIn     []float64 `json:"hi,omitempty"` // the device's average bits a second in that bucket
	HistOut    []float64 `json:"ho,omitempty"`
	Probes     int       `json:"pr"`
	ProbesBad  int       `json:"prb"`
	RTTSum     float64   `json:"rtt"`
	RTTn       int       `json:"rttn"`
	Sensors    int       `json:"se"`
	SensorsBad int       `json:"seb"`
	TempMax    *float64  `json:"tmax,omitempty"`
	First      int64     `json:"first,omitempty"` // the oldest sample kept of the device
}

// The interfaces that carry what other interfaces already counted (VLAN interfaces, port channels, loopbacks, tunnels) are left
// out of a device's total, so a frame is not counted twice on its way through.
var dashVirtual = regexp.MustCompile(`(?i)^(vlan|vl\d|port-channel|po\d|ae\d|bond|team|lo\d*$|loopback|null|tunnel|tu\d|bvi|irb|svi|nve|vxlan|br-|docker|veth|virbr)`)

const (
	dashTopPer  = 5 // the busiest interfaces each device hands over
	dashTop     = 10
	dashHours   = 6
	dashStep    = 300              // seconds a bucket of the throughput chart covers
	dashCacheTT = 60 * time.Second // a poll a minute: working it out more often finds nothing new
)

var dashCache struct {
	sync.Mutex
	svc  *Service
	at   time.Time
	val  []dashPart
	busy bool // being worked out in the background
}

// dashCached is the part as last worked out, at once; when it is old (or there is none) it is worked out again in the background.
func (s *Service) dashCached() []dashPart {
	dashCache.Lock()
	defer dashCache.Unlock()
	now := s.now()
	var have []dashPart
	if dashCache.svc == s {
		have = dashCache.val
	}
	fresh := have != nil && now.Sub(dashCache.at) < dashCacheTT && !now.Before(dashCache.at)
	if !fresh && !dashCache.busy {
		dashCache.busy = true
		s.wg.Add(1)
		go func() {
			defer s.wg.Done()
			s.dashParts()
			dashCache.Lock()
			dashCache.busy = false
			dashCache.Unlock()
		}()
	}
	return have
}

// dashParts is this node's part, worked out at most every dashCacheTT.
func (s *Service) dashParts() []dashPart {
	now := s.now()
	dashCache.Lock()
	if dashCache.svc == s && dashCache.val != nil && now.Sub(dashCache.at) < dashCacheTT && !now.Before(dashCache.at) {
		defer dashCache.Unlock()
		return dashCache.val
	}
	dashCache.Unlock() // not held while working it out: dashCached must never wait for this
	parts := []*dashPart{}
	from := now.Unix() - dashHours*3600
	// the samples of each device (six hours of files) are read a few devices at a time: one after the other, a node with many devices
	// showed no interface or traffic figures for minutes after it started
	var wg sync.WaitGroup
	sem := make(chan struct{}, 4)
	s.Store.EachSnapshotView(func(sn *Snapshot) {
		p := &dashPart{Device: sn.Device, At: sn.At, First: s.Store.First(sn.Device)}
		desc := map[string]string{}
		speed := map[string]int64{}
		lrates := s.LinkRatesOf(sn.Device)
		for _, pt := range sn.Ports {
			desc[pt.Name], speed[pt.Name] = pt.Description, pt.SpeedMbps
			switch {
			case dashVirtual.MatchString(pt.Name): // VLANs, loopbacks and the like: not ports
			case pt.AdminUp != nil && !*pt.AdminUp:
				p.PortsAdmin++
			case pt.OperUp != nil && *pt.OperUp:
				p.PortsUp++
			case pt.OperUp != nil:
				p.PortsDown++
			}
		}
		for _, pr := range sn.Probes {
			p.Probes++
			if pr.State != "" && pr.State != "ok" {
				p.ProbesBad++
			}
			if pr.RTTms != nil {
				p.RTTSum += *pr.RTTms
				p.RTTn++
			}
		}
		if r := sn.Resources; r != nil {
			for _, x := range r.Sensors {
				if x.Kind == "temperature" && x.Reading != nil && (p.TempMax == nil || *x.Reading > *p.TempMax) {
					v := *x.Reading
					p.TempMax = &v
				}
				if x.State == "" {
					continue
				}
				p.Sensors++
				if !partOK(x.State) {
					p.SensorsBad++
				}
			}
		}
		parts = append(parts, p)
		dev := sn.Device
		sem <- struct{}{}
		wg.Add(1)
		go func() {
			defer func() { <-sem; wg.Done() }()
			smp := s.Store.Samples(dev, from, now.Unix()+1)
			sort.SliceStable(smp, func(i, j int) bool { return smp[i].T < smp[j].T })
			smp = mergeSamples(DataOnly(smp))
			p.dashTraffic(smp, desc, speed, lrates)
		}()
	})
	wg.Wait()
	out := make([]dashPart, len(parts))
	for i, p := range parts {
		out[i] = *p
	}
	dashCache.Lock()
	dashCache.svc, dashCache.at, dashCache.val = s, now, out
	dashCache.Unlock()
	return out
}

// dashTraffic fills the traffic: the total of the device's physical interfaces between each two polls, averaged into buckets,
// and the busiest interfaces between the last two polls.
func (p *dashPart) dashTraffic(smp []Sample, desc map[string]string, speed map[string]int64, lrates map[string]device.LinkRate) {
	type acc struct {
		in, out float64
		n       int
	}
	buckets := map[int64]*acc{}
	var last map[string][2]float64
	for i := 1; i < len(smp); i++ {
		a, b := smp[i-1], smp[i]
		dt := b.T - a.T
		if dt <= 0 || dt > 3*dashStep {
			continue
		}
		var tin, tout float64
		cur := map[string][2]float64{}
		for name, c := range b.If {
			o, ok := a.If[name]
			if !ok {
				continue
			}
			d := func(k int) float64 {
				if c[k] < 0 || o[k] < 0 || c[k] < o[k] {
					return 0
				}
				return float64(c[k]-o[k]) * 8 / float64(dt)
			}
			in, out := d(0), d(1)
			cur[name] = [2]float64{in, out}
			if !dashVirtual.MatchString(name) {
				tin += in
				tout += out
			}
		}
		k := b.T / dashStep * dashStep
		x := buckets[k]
		if x == nil {
			x = &acc{}
			buckets[k] = x
		}
		x.in += tin
		x.out += tout
		x.n++
		if i == len(smp)-1 {
			last = cur
			p.InBps, p.OutBps = tin, tout
		}
	}
	keys := make([]int64, 0, len(buckets))
	for k := range buckets {
		keys = append(keys, k)
	}
	sort.Slice(keys, func(i, j int) bool { return keys[i] < keys[j] })
	for _, k := range keys {
		x := buckets[k]
		p.HistT = append(p.HistT, k)
		p.HistIn = append(p.HistIn, x.in/float64(x.n))
		p.HistOut = append(p.HistOut, x.out/float64(x.n))
	}
	for name, v := range last {
		if (v[0] == 0 && v[1] == 0) || dashVirtual.MatchString(name) {
			continue
		}
		f := DashIf{Device: p.Device, Name: name, Desc: desc[name], InBps: v[0], OutBps: v[1], SpeedMbps: speed[name]}
		lr := lrates[name]
		if sp := speed[name]; sp > 0 || lr.InMbps > 0 || lr.OutMbps > 0 {
			spIn, spOut := sp, sp
			if lr.InMbps > 0 {
				spIn = lr.InMbps
			}
			if lr.OutMbps > 0 {
				spOut = lr.OutMbps
			}
			iu, ou := math.Min(100, v[0]/(float64(spIn)*1e6)*100), math.Min(100, v[1]/(float64(spOut)*1e6)*100)
			f.InUtil, f.OutUtil = &iu, &ou
		}
		p.Top = append(p.Top, f)
	}
	sortIfs(p.Top)
	if len(p.Top) > dashTopPer {
		p.Top = p.Top[:dashTopPer]
	}
}

func sortIfs(l []DashIf) {
	sort.SliceStable(l, func(i, j int) bool {
		a, b := math.Max(l[i].InBps, l[i].OutBps), math.Max(l[j].InBps, l[j].OutBps)
		if a != b {
			return a > b
		}
		return l[i].Device+" "+l[i].Name < l[j].Device+" "+l[j].Name
	})
}

// DashDevice is one device on the Dashboard.
type DashDevice struct {
	Name      string   `json:"name"`
	Platform  string   `json:"platform"`
	Address   string   `json:"address"`
	Vendor    string   `json:"vendor,omitempty"`
	Model     string   `json:"model,omitempty"`
	State     string   `json:"state"` // ok, warn, bad, none (not polled yet), off (paused), orphan (no node of its site answers)
	Detail    string   `json:"detail,omitempty"`
	CPU       *float64 `json:"cpu,omitempty"`
	Mem       *float64 `json:"mem,omitempty"`
	InBps     float64  `json:"in_bps"`
	OutBps    float64  `json:"out_bps"`
	PortsUp   int      `json:"ports_up"`
	PortsDown int      `json:"ports_down"`
	UptimeS   int64    `json:"uptime_s,omitempty"`
	Poller    string   `json:"poller,omitempty"`
	Gateways  []int    `json:"gateways,omitempty"`
	TempMax   *float64 `json:"temp_max,omitempty"`
}

// DashHour is the events of one hour by severity.
type DashHour struct {
	T    int64 `json:"t"`
	OK   int   `json:"ok"`
	Info int   `json:"info"`
	Warn int   `json:"warn"`
	Bad  int   `json:"bad"`
}

// DashSeries is the throughput chart: by bucket, the total of every device (nil: nothing polled).
type DashSeries struct {
	T   []int64    `json:"t"`
	In  []*float64 `json:"in"`
	Out []*float64 `json:"out"`
}

// dashSum adds up devices' histories into the buckets of a stretch of time.
type dashSum struct {
	start   int64
	in, out []float64
	seen    []bool
}

func newDashSum(from, to int64) *dashSum {
	start := from / dashStep * dashStep
	n := int((to-start)/dashStep) + 1
	return &dashSum{start: start, in: make([]float64, n), out: make([]float64, n), seen: make([]bool, n)}
}

func (d *dashSum) add(p dashPart) {
	for i, t := range p.HistT {
		if k := int((t - d.start) / dashStep); t >= d.start && k < len(d.in) {
			d.in[k] += p.HistIn[i]
			d.out[k] += p.HistOut[i]
			d.seen[k] = true
		}
	}
}

func (d *dashSum) series() DashSeries {
	var s DashSeries
	for k := range d.in {
		s.T = append(s.T, d.start+int64(k)*dashStep)
		if d.seen[k] {
			s.In, s.Out = append(s.In, &d.in[k]), append(s.Out, &d.out[k])
		} else {
			s.In, s.Out = append(s.In, nil), append(s.Out, nil)
		}
	}
	return s
}

// dashBest is each device's newest part among the nodes' answers, with the history the others kept of it.  Of a device that a node of
// this site has figures of, only the parts of this site's nodes are used.
func (s *Service) dashBest(reps []queryReply) map[string]dashPart {
	best := map[string]dashPart{}
	var all []dashPart
	here := s.siteFn()
	hasSite := map[string]bool{}
	for _, r := range reps {
		for _, p := range r.Dash {
			if here(p.Device, r.node) {
				hasSite[p.Device] = true
			}
		}
	}
	for _, r := range reps {
		for _, p := range r.Dash {
			if hasSite[p.Device] && !here(p.Device, r.node) {
				continue
			}
			all = append(all, p)
			if o, ok := best[p.Device]; !ok || p.At > o.At {
				best[p.Device] = p
			}
		}
	}
	for dev, p := range best {
		best[dev] = withHistory(p, all)
	}
	return best
}

// ThroughputReply is the throughput chart of an earlier stretch of time, as long as the Dashboard's own.
type ThroughputReply struct {
	Series DashSeries  `json:"series"`
	Step   int64       `json:"step"`
	Errors []NodeError `json:"errors,omitempty"`
}

// Throughput is the Dashboard's throughput chart ending at to (unix seconds), for when it is dragged back in time.
func (s *Service) Throughput(ctx context.Context, to int64) ThroughputReply {
	from := to - dashHours*3600
	reps, errs := s.fan(ctx, queryMsg{Op: "dashpast", From: from, To: to}, queryTimeout)
	for _, r := range reps {
		if !r.Done { // it knows no such question: what it polled is missing from the sum, and that is said
			errs = append(errs, NodeError{Node: r.node, Error: "runs an older version"})
		}
	}
	sum := newDashSum(from, to)
	best := s.dashBest(reps)
	devs, _, _ := s.inventory()
	for _, d := range devs {
		if p, ok := best[d.Name]; ok {
			sum.add(p)
		}
	}
	return ThroughputReply{Series: sum.series(), Step: dashStep, Errors: errs}
}

// dashPast is this node's part of it: the traffic of each device it kept samples of in that time.  Two samples of each five minutes are
// read, not all of them.
func (s *Service) dashPast(from, to int64) []dashPart {
	var out []dashPart
	if to <= from || to-from > 86400 {
		return out
	}
	var mu sync.Mutex
	var wg sync.WaitGroup
	sem := make(chan struct{}, 4)
	s.Store.EachSnapshotView(func(sn *Snapshot) {
		dev := sn.Device
		sem <- struct{}{}
		wg.Add(1)
		go func() {
			defer func() { <-sem; wg.Done() }()
			smp := mergeSamples(DataOnly(s.Store.SamplesGap(dev, from-dashStep, to+dashStep-1, dashStep*2/5, false)))
			if len(smp) < 2 {
				return
			}
			p := dashPart{Device: dev, At: smp[len(smp)-1].T}
			p.dashTraffic(smp, nil, nil, nil)
			p.Top = nil
			if len(p.HistT) > 0 {
				mu.Lock()
				out = append(out, p)
				mu.Unlock()
			}
		}()
	})
	wg.Wait()
	return out
}

// DashReply is the Dashboard.
type DashReply struct {
	At        int64          `json:"at"`
	PollS     int            `json:"poll_s"`
	Total     int            `json:"total"`
	States    map[string]int `json:"states"`
	Devices   []DashDevice   `json:"devices"`
	Ports     map[string]int `json:"ports"` // up, down, admin_down
	InBps     float64        `json:"in_bps"`
	OutBps    float64        `json:"out_bps"`
	Series    DashSeries     `json:"series"`
	First     int64          `json:"first,omitempty"` // how far back the throughput chart can be dragged (Throughput)
	Step      int64          `json:"step"`
	TopIfs    []DashIf       `json:"top_ifs"`
	PeersUp   int            `json:"peers_up"`
	PeersDown int            `json:"peers_down"`
	Probes    int            `json:"probes"`
	ProbesBad int            `json:"probes_bad"`
	RTTAvg    *float64       `json:"rtt_avg,omitempty"`
	Sensors   int            `json:"sensors"`
	SensorsBd int            `json:"sensors_bad"`
	Vendors   map[string]int `json:"vendors"`
	Platforms map[string]int `json:"platforms"`
	Hours     []DashHour     `json:"hours"`
	Recent    []Event        `json:"recent"`
	Errors    []NodeError    `json:"errors,omitempty"`
	Warming   int            `json:"warming,omitempty"` // devices polled (or paused) whose interface and traffic figures are not worked out yet: a node has just started
}

// Dashboard is the cluster at a glance.
func (s *Service) Dashboard(ctx context.Context) DashReply {
	now := s.now().Unix()
	reps, errs := s.overview(ctx) // one look at the cluster for the devices and the figures both
	devs := s.devicesFrom(reps, errs)
	best := s.dashBest(reps)
	out := DashReply{At: now, PollS: int(s.PollEvery() / time.Second), Step: dashStep, States: map[string]int{}, Ports: map[string]int{},
		Vendors: map[string]int{}, Platforms: map[string]int{}, Devices: []DashDevice{}, TopIfs: []DashIf{}, Recent: []Event{}, Errors: errs}
	sum := newDashSum(now-dashHours*3600, now)
	var rttSum float64
	var rttN int
	for _, row := range devs.Devices {
		st := "none"
		switch {
		case row.Disabled:
			st = "off"
		case row.Poller == "" && !row.Pending:
			st = "orphan"
		case row.Snap != nil:
			st = row.Snap.Status
		}
		out.Total++
		out.States[st]++
		out.Platforms[row.Platform]++
		d := DashDevice{Name: row.Name, Platform: row.Platform, Address: row.Address, State: st, Poller: row.Poller, Gateways: row.Gateways}
		if sn := row.Snap; sn != nil {
			d.Detail = sn.Detail
			if sn.Facts != nil {
				d.Vendor, d.Model, d.UptimeS = sn.Facts.Vendor, sn.Facts.Model, sn.Facts.UptimeS
			}
			if r := sn.Resources; r != nil {
				if r.CPU != nil {
					v := r.CPU.Level()
					d.CPU = &v
				}
				if v, ok := device.MemoryPercent(r.Memory); ok {
					d.Mem = &v
				}
			}
			out.PeersUp += sn.PeersUp
			out.PeersDown += sn.PeersDown
		}
		vendor := d.Vendor
		switch {
		case vendor == "" && d.Platform == "ping": // nothing is read from it but whether it answers
			vendor = "ping only"
		case vendor == "" && d.Platform == "dns":
			vendor = "DNS check"
		case vendor == "" && d.Platform == "http":
			vendor = "HTTP check"
		case vendor == "" && d.Platform == "tcp":
			vendor = "TCP ports"
		case vendor == "":
			vendor = "unknown"
		}
		out.Vendors[vendor]++
		if _, ok := best[row.Name]; !ok && !row.Disabled && row.Snap != nil {
			out.Warming++
		}
		if p, ok := best[row.Name]; ok {
			d.InBps, d.OutBps, d.PortsUp, d.PortsDown, d.TempMax = p.InBps, p.OutBps, p.PortsUp, p.PortsDown, p.TempMax
			out.Ports["up"] += p.PortsUp
			out.Ports["down"] += p.PortsDown
			out.Ports["admin_down"] += p.PortsAdmin
			out.InBps += p.InBps
			out.OutBps += p.OutBps
			out.TopIfs = append(out.TopIfs, p.Top...)
			out.Probes += p.Probes
			out.ProbesBad += p.ProbesBad
			rttSum += p.RTTSum
			rttN += p.RTTn
			out.Sensors += p.Sensors
			out.SensorsBd += p.SensorsBad
			sum.add(p)
			if p.First > 0 && (out.First == 0 || p.First < out.First) {
				out.First = p.First
			}
		}
		out.Devices = append(out.Devices, d)
	}
	if rttN > 0 {
		v := rttSum / float64(rttN)
		out.RTTAvg = &v
	}
	out.Series = sum.series()
	if _, _, keep := s.settings(); out.First > 0 { // past the days kept in full there is a sample an hour: too few for this chart
		out.First = max(out.First, now-int64(keep)*86400)
	}
	sortIfs(out.TopIfs)
	if len(out.TopIfs) > dashTop {
		out.TopIfs = out.TopIfs[:dashTop]
	}
	sort.SliceStable(out.Devices, func(i, j int) bool { return out.Devices[i].Name < out.Devices[j].Name })
	// the events of the last 24 hours, by hour, and the newest of them
	h0 := (now - 23*3600) / 3600 * 3600
	for i := 0; i < 24; i++ {
		out.Hours = append(out.Hours, DashHour{T: h0 + int64(i)*3600})
	}
	evs, eerr := s.Events(ctx, "", h0, now+1, 5000)
	out.Errors = append(out.Errors, eerr...)
	for _, e := range evs {
		k := int((e.T - h0) / 3600)
		if k < 0 || k >= 24 {
			continue
		}
		switch e.Severity {
		case "bad":
			out.Hours[k].Bad++
		case "warn":
			out.Hours[k].Warn++
		case "ok":
			out.Hours[k].OK++
		default:
			out.Hours[k].Info++
		}
	}
	if len(evs) > 12 {
		evs = evs[:12]
	}
	out.Recent = append(out.Recent, evs...)
	return out
}

// withHistory adds to the newest part of a device (the node that polls it now) the traffic history the other nodes kept of it:
// a device that moved from one node to another (a restart, an update, the polls rebalanced) keeps its chart from before the move.
// Where two nodes have the same stretch (the copy a node keeps of another's polls), the newest part's figure is kept, not added.
func withHistory(p dashPart, all []dashPart) dashPart {
	type io struct{ in, out float64 }
	h := map[int64]io{}
	for i, t := range p.HistT {
		h[t] = io{p.HistIn[i], p.HistOut[i]}
	}
	added := false
	for _, o := range all {
		if o.Device != p.Device || o.At == p.At && len(o.HistT) == len(p.HistT) {
			continue
		}
		for i, t := range o.HistT {
			if _, ok := h[t]; !ok {
				h[t] = io{o.HistIn[i], o.HistOut[i]}
				added = true
			}
		}
	}
	if !added {
		return p
	}
	ts := make([]int64, 0, len(h))
	for t := range h {
		ts = append(ts, t)
	}
	sort.Slice(ts, func(i, j int) bool { return ts[i] < ts[j] })
	p.HistT, p.HistIn, p.HistOut = ts, make([]float64, len(ts)), make([]float64, len(ts))
	for i, t := range ts {
		p.HistIn[i], p.HistOut[i] = h[t].in, h[t].out
	}
	return p
}
