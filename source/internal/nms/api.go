package nms

import (
	"context"
	"fmt"
	"math"
	"regexp"
	"sort"
	"strings"
	"time"

	"indir/device"
	"indir/internal/core"
)

// The queries the web GUI, the CLI and MCP ask.  Each asks every node (fan) and merges: a device polled by one node and then
// another (a node went away, or came back) reads as one history.

const queryTimeout = 20 * time.Second

// liveTimeout is the longest a node is waited for by the pages that show the present (the lists and the dashboard): what a node
// has to say of its own devices comes in milliseconds, so one that has not answered by then is not coming.
const liveTimeout = 4 * time.Second

// DeviceRow is a device of the inventory as the Devices page lists it.
type DeviceRow struct {
	Name     string   `json:"name"`
	Platform string   `json:"platform"`
	Address  string   `json:"address"`
	Tags     []string `json:"tags,omitempty"`
	Gateways []int    `json:"gateways,omitempty"`
	Disabled bool     `json:"disabled,omitempty"`
	// Poller is the node that polls it now (its node ID; "" when nobody can: its site has no node that answers, or it is off).
	Poller string `json:"poller,omitempty"`
	// Pending: no node has been given it yet (it was just added, or the poller is starting); not polled yet, not "no poller".
	Pending bool      `json:"pending,omitempty"`
	Here    bool      `json:"here,omitempty"` // this node polls it
	Copy    string    `json:"copy,omitempty"` // the node that keeps a copy of what it answers
	Pin     string    `json:"pin,omitempty"`  // the node it is pinned to (settings), whether or not that node polls it now
	Snap    *Snapshot `json:"snap,omitempty"` // the newest snapshot any node kept, without the long parts
}

// DevicesReply is the Devices page.
type DevicesReply struct {
	Devices []DeviceRow `json:"devices"`
	Errors  []NodeError `json:"errors,omitempty"`
	Self    string      `json:"self"`
}

// Devices lists the inventory with what was last polled of each device.
func (s *Service) Devices(ctx context.Context) DevicesReply {
	reps, errs := s.overview(ctx)
	return s.devicesFrom(reps, errs)
}

func (s *Service) devicesFrom(reps []queryReply, errs []NodeError) DevicesReply {
	devs, _, groups := s.inventory()
	newest, site, here := map[string]*Snapshot{}, map[string]bool{}, s.siteFn()
	for _, r := range reps {
		for _, sn := range r.Snaps {
			ok := here(sn.Device, r.node)
			if o := newest[sn.Device]; o == nil || ok && !site[sn.Device] || ok == site[sn.Device] && sn.At > o.At {
				newest[sn.Device], site[sn.Device] = sn, ok
			}
		}
	}
	s.mu.Lock()
	owner, self, copyOf, placed := s.owner, s.selfID, s.copyOf, s.placed
	s.mu.Unlock()
	out := DevicesReply{Errors: errs, Self: self, Devices: make([]DeviceRow, 0, len(devs))}
	for _, d := range devs {
		row := DeviceRow{Name: d.Name, Platform: d.Platform, Address: d.Address, Tags: d.Tags, Disabled: d.Disabled, Poller: owner[d.Name], Snap: newest[d.Name], Copy: copyOf[d.Name], Pin: d.PollNode}
		row.Here = row.Poller != "" && row.Poller == self
		row.Pending = row.Poller == "" && !d.Disabled && !placed[d.Name]
		for _, g := range groups {
			for _, n := range g.Devices {
				if n == d.Name {
					row.Gateways = append(row.Gateways, g.GroupID)
				}
			}
		}
		out.Devices = append(out.Devices, row)
	}
	return out
}

// NodeView is what one polling node last found: a device on several gateways is polled by a node of each.
type NodeView struct {
	Node   string   `json:"node"`
	Status string   `json:"status,omitempty"` // "" when that node has not answered with a poll of it
	Detail string   `json:"detail,omitempty"`
	At     int64    `json:"at,omitempty"`
	RTTms  *float64 `json:"rtt_ms,omitempty"` // a ping device's or a DNS check's round trip
}

// Pollers are the nodes that poll a device: the one chosen for it, and one for each of its other gateways.
func (s *Service) Pollers(name string) []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.owner[name] == "" {
		return nil
	}
	return append([]string{s.owner[name]}, s.extra[name]...)
}

// views is the newest poll of each polling node among the snapshots the nodes answered with (a copy counts for the node that
// made the poll).
func views(pollers []string, name string, reps []queryReply) []NodeView {
	newest := map[string]*Snapshot{}
	for _, r := range reps {
		if sn := r.Snap; sn != nil && sn.Device == name && (newest[sn.Node] == nil || sn.At > newest[sn.Node].At) {
			newest[sn.Node] = sn
		}
	}
	out := make([]NodeView, 0, len(pollers))
	for _, p := range pollers {
		v := NodeView{Node: p}
		if sn := newest[p]; sn != nil {
			v.Status, v.Detail, v.At = sn.Status, sn.Detail, sn.At
			for _, x := range sn.Probes {
				if x.ID == OwnProbe && (sn.Status != "bad" || sn.ProbesAt == sn.At) { // not the round trip of the last answer
					v.RTTms = x.RTTms
				}
			}
		}
		out = append(out, v)
	}
	return out
}

// betterSnap says whether c is to be shown instead of best: one from a node of this site over one from another, then the newer poll;
// but one that has its long tables comes before a copy that went without them (within a quarter of an hour) (the copy that a node keeps for the second node goes without them when
// the snapshot is too big for one message, and was as likely to be picked as the poll itself: the interfaces came and went).
func betterSnap(c, best *Snapshot, cHere, bestHere bool) bool {
	if best == nil {
		return true
	}
	if c.Light != best.Light { // the one with its tables, unless it is much older
		full, other := c, best
		if c.Light {
			full, other = best, c
		}
		if other.At-full.At < 900 {
			return !c.Light
		}
	}
	switch {
	case cHere != bestHere:
		return cHere
	case c.At != best.At:
		return c.At > best.At
	}
	return false
}

// Device is the newest snapshot of one device, whichever node kept it, and what each of its polling nodes last found.
func (s *Service) Device(ctx context.Context, name string) (*Snapshot, string, []NodeView, []NodeError) {
	return s.DeviceFor(ctx, name, false)
}

// DeviceFor is Device, lean (see lean) for a page.
func (s *Service) DeviceFor(ctx context.Context, name string, lean bool) (*Snapshot, string, []NodeView, []NodeError) {
	// the node that polls the device has its newest snapshot, and so has the one that keeps a copy; once one answered with one, the
	// others have a couple of seconds to add theirs (the other polling nodes of a device on several gateways too), and the page does not
	// wait twenty seconds on a node that is slow
	// A copy that went without its tables (Light) is not enough to show the page: the node that polls the device has them, and a
	// snapshot of megabytes is slower to come than the copy of the node next to this one; with only the copy the page showed no interfaces.
	reps, errs := s.fanSome(ctx, queryMsg{Op: "snap", Device: name, Lean: lean}, queryTimeout, 2*time.Second, func(r []queryReply) bool {
		for _, x := range r {
			if x.Snap != nil && x.Snap.Device == name && x.Snap.At > 0 && !x.Snap.Light {
				return true
			}
		}
		return false
	})
	var best *Snapshot
	bestSite, here := false, s.siteFn()
	for _, r := range reps {
		if r.Snap == nil || r.Snap.Device != name {
			continue
		}
		if ok := here(name, r.node); betterSnap(r.Snap, best, ok, bestSite) {
			best, bestSite = r.Snap, ok
		}
	}
	if best != nil { // how far back the charts go: what any of the nodes that answered keeps
		cp := *best
		cp.First = 0
		for _, r := range reps {
			if r.First > 0 && (cp.First == 0 || r.First < cp.First) {
				cp.First = r.First
			}
		}
		best = &cp
	}
	owner, _ := s.Owner(name)
	return best, owner, views(s.Pollers(name), name, reps), errs
}

// Events are the events of one device ("" for all) in the range, newest first, from every node.
func (s *Service) Events(ctx context.Context, dev string, from, to int64, max int) ([]Event, []NodeError) {
	if max <= 0 || max > 5000 {
		max = 1000
	}
	reps, errs := s.fan(ctx, queryMsg{Op: "events", Device: dev, From: from, To: to, Max: max}, queryTimeout)
	var out []Event
	seen := map[string]bool{} // an event kept by the node that found it and by the device's second node counts once
	if dev != "" {
		reps = siteReps(dev, reps, s.siteFn(), func(r queryReply) bool { return len(r.Events) > 0 })
	}
	for _, r := range reps {
		for _, e := range r.Events {
			k := fmt.Sprint(e.T, "|", e.Device, "|", e.Kind, "|", e.Subject, "|", e.Text)
			if !seen[k] {
				seen[k] = true
				out = append(out, e)
			}
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].T > out[j].T })
	if len(out) > max {
		out = out[:max]
	}
	return out, errs
}

// Series is a chart: the times and, by name, a value for each time (nil where there is none: a gap, a counter that went back).
type Series struct {
	T      []int64               `json:"t"`
	Values map[string][]*float64 `json:"values"`
	Step   int64                 `json:"step"` // seconds between points after thinning (0: as polled)
}

// MergedSamples is a device's samples in the range from every node, oldest first; two samples closer than minGap (two nodes that
// both polled it for a round) count as one.
func (s *Service) MergedSamples(ctx context.Context, dev string, from, to int64) ([]Sample, []NodeError) {
	return s.MergedSamplesGap(ctx, dev, from, to, 0, false)
}

// MergedSamplesGap is MergedSamples with the samples at least minGap seconds apart on each node (0: all of them), and without the
// interface counters when noIf.
func (s *Service) MergedSamplesGap(ctx context.Context, dev string, from, to, minGap int64, noIf bool) ([]Sample, []NodeError) {
	// the node that polls a device (and the one that keeps its copy) has the samples: once one answered with some, the others have a
	// few seconds to add theirs, and the page does not wait on the slowest of eight nodes
	reps, errs := s.fanSome(ctx, queryMsg{Op: "samples", Device: dev, From: from, To: to, MinGap: minGap, NoIf: noIf}, queryTimeout, 3*time.Second, func(r []queryReply) bool {
		for _, x := range r {
			if len(x.Samples) > 0 {
				return true
			}
		}
		return false
	})
	var all []Sample
	for _, r := range siteReps(dev, reps, s.siteFn(), func(r queryReply) bool { return len(r.Samples) > 0 }) {
		all = append(all, r.Samples...)
	}
	all = mergeSamples(all)
	if s.Coarse(from, to) { // one sample an hour, also where two nodes each had one
		all = thinSamples(hourly(all), from, to, minGap, noIf)
	}
	return all, errs
}

const minGap = 5 // seconds

func mergeSamples(all []Sample) []Sample {
	sort.SliceStable(all, func(i, j int) bool { return all[i].T < all[j].T })
	out := all[:0]
	for _, x := range all {
		if n := len(out); n > 0 && x.T-out[n-1].T < minGap {
			continue
		}
		out = append(out, x)
	}
	return out
}

// IfSeries is an interface's traffic from its counters: bits and packets a second each way, errors and discards a second, and the
// use of the link in percent (when its speed is known).  Gaps longer than gapAfter are left empty, not drawn across.
//
// Each counter is read against the last poll that handed it over, so a poll in which a counter was missing (or which a slow device
// answered late) leaves no hole: the rate over the longer stretch, an average, is given to every point the stretch covers, as long as
// the stretch is no longer than gapAfter.  A counter that went back (a restart, a cleared counter, a 32-bit wrap) still gives none.
func IfSeries(smp []Sample, name string, gapAfter int64) Series {
	return IfSeriesRates(smp, name, gapAfter, device.LinkRate{})
}

// IfSeriesRates is IfSeries with the rates the provider sells on the link (down in, up out; 0 is the port's speed): the use in percent is
// worked out against them.
func IfSeriesRates(smp []Sample, name string, gapAfter int64, lr device.LinkRate) Series {
	keys := []string{"in_bps", "out_bps", "in_pps", "out_pps", "in_err", "out_err", "in_disc", "out_disc", "in_util", "out_util"}
	mul := [8]float64{8, 8, 1, 1, 1, 1, 1, 1}
	out := Series{Values: map[string][]*float64{}}
	var last [8]int64  // each counter at the last poll that had it
	var lastT [8]int64 // and when
	var have [8]bool   // whether there is one
	var pend [8][]int  // the points since then that had no value for it, to be given the average over the stretch
	var speed []int64  // the link speed at each point (Mb/s), for the use in percent
	started := false
	var placeholder []bool // [i+1]: whether the point i+1 stands for a poll without the interface
	var prevT int64
	set := func(k string, i int, v *float64) { out.Values[k][i] = v }
	for _, x := range smp {
		cur, ok := x.If[name]
		if !ok {
			// a poll without the interface (the device did not answer for its ports in time) is a point with no counters: the
			// rate over the stretch to the next poll that has them is given to it, as for a counter left out of one poll
			if !started {
				continue
			}
			cur = [10]int64{-1, -1, -1, -1, -1, -1, -1, -1, -1, 0}
		}
		if started {
			placeholder = append(placeholder, !ok)
			dt := x.T - prevT
			n := len(out.T)
			out.T = append(out.T, x.T)
			speed = append(speed, cur[9])
			for _, k := range keys {
				out.Values[k] = append(out.Values[k], nil)
			}
			if dt <= 0 || (gapAfter > 0 && dt > gapAfter) {
				have, pend = [8]bool{}, [8][]int{} // a stretch too long to draw across: start again
			} else {
				for i := 0; i < 8; i++ {
					if cur[i] < 0 { // not handed over in this poll: it takes the average of the stretch to the next poll that has it
						if have[i] {
							pend[i] = append(pend[i], n)
						}
						continue
					}
					if have[i] {
						if span := x.T - lastT[i]; span > 0 && (gapAfter <= 0 || span <= gapAfter) && cur[i] >= last[i] {
							v := float64(cur[i]-last[i]) * mul[i] / float64(span)
							set(keys[i], n, &v)
							for _, j := range pend[i] {
								w := v
								set(keys[i], j, &w)
							}
						}
					}
					pend[i] = nil
				}
			}
		}
		for i := 0; i < 8; i++ {
			if cur[i] >= 0 {
				last[i], lastT[i], have[i] = cur[i], x.T, true
			}
		}
		started, prevT = started || ok, x.T
	}
	// polls without the interface after its last real point say nothing (it may be gone for good): not kept
	for n := len(out.T); n > 0 && placeholder[n-1]; n-- {
		out.T = out.T[:n-1]
		speed = speed[:n-1]
		for _, k := range keys {
			out.Values[k] = out.Values[k][:n-1]
		}
	}
	// the use of the link, from the rates in and out and the speed at each point
	for j := 0; j < 2; j++ {
		for i, v := range out.Values[keys[j]] {
			sp := speed[i]
			if o := []int64{lr.InMbps, lr.OutMbps}[j]; o > 0 {
				sp = o
			}
			if v != nil && sp > 0 {
				u := math.Min(100, *v/(float64(sp)*1e6)*100)
				out.Values[keys[8+j]][i] = &u
			}
		}
	}
	return out
}

// GaugeSeries is a reading as it was polled: the CPU, the memory, a sensor or a probe's figures.
func GaugeSeries(smp []Sample, pick func(Sample) map[string]*float64, gapAfter int64) Series {
	out := Series{Values: map[string][]*float64{}}
	names := map[string]bool{}
	for _, x := range smp {
		for k := range pick(x) {
			names[k] = true
		}
	}
	for _, x := range smp {
		vals := pick(x)
		out.T = append(out.T, x.T)
		for k := range names {
			out.Values[k] = append(out.Values[k], vals[k])
		}
	}
	// a poll that did not get the reading (the device answered its other reads, or this one too late) leaves no hole: the line
	// runs straight from the reading before to the one after, as long as they are no more than gapAfter apart
	for _, vs := range out.Values {
		for i := 0; i < len(vs); i++ {
			if vs[i] != nil {
				continue
			}
			j := i
			for j < len(vs) && vs[j] == nil {
				j++
			}
			if i > 0 && j < len(vs) && vs[i-1] != nil && (gapAfter <= 0 || out.T[j]-out.T[i-1] <= gapAfter) {
				a, b, ta, tb := *vs[i-1], *vs[j], float64(out.T[i-1]), float64(out.T[j])
				for m := i; m < j; m++ {
					v := a + (b-a)*(float64(out.T[m])-ta)/(tb-ta)
					vs[m] = &v
				}
			}
			i = j
		}
	}
	return out
}

// TrimLead drops the points before the first one that has a value: a figure kept only from some version on (services, uptime)
// does not stretch the chart back over the hours before it was kept.
func TrimLead(s Series) Series {
	first := -1
	for i := range s.T {
		for _, v := range s.Values {
			if v[i] != nil {
				first = i
				break
			}
		}
		if first >= 0 {
			break
		}
	}
	if first <= 0 {
		return s
	}
	out := Series{T: s.T[first:], Values: make(map[string][]*float64, len(s.Values)), Step: s.Step}
	for k, v := range s.Values {
		out.Values[k] = v[first:]
	}
	return out
}

// EndGap makes an outage that is still going show: when the last point is older than gap before the end of the range, an empty
// point at the end is added, so the chart runs to the end and the stretch between is a gap.
func EndGap(s Series, to, gap int64) Series {
	if len(s.T) == 0 || gap <= 0 || to-s.T[len(s.T)-1] <= gap {
		return s
	}
	out := Series{T: append(append([]int64{}, s.T...), to), Values: make(map[string][]*float64, len(s.Values)), Step: s.Step}
	for k, v := range s.Values {
		out.Values[k] = append(append([]*float64{}, v...), nil)
	}
	return out
}

// Thin cuts a series to at most max points by averaging the points of equal stretches of time (a stretch with no value stays
// empty).
func Thin(s Series, max int) Series {
	if max <= 0 || len(s.T) <= max {
		return s
	}
	from, to := s.T[0], s.T[len(s.T)-1]
	step := (to-from)/int64(max) + 1 // max stretches cover from..to, the last one included
	out := Series{Values: map[string][]*float64{}, Step: step}
	type acc struct {
		sum float64
		n   int
	}
	i := 0
	for b := from; b <= to && i < len(s.T); b += step {
		sums := map[string]*acc{}
		any := false
		for ; i < len(s.T) && s.T[i] < b+step; i++ {
			any = true
			for k, vs := range s.Values {
				if vs[i] != nil {
					a := sums[k]
					if a == nil {
						a = &acc{}
						sums[k] = a
					}
					a.sum += *vs[i]
					a.n++
				}
			}
		}
		if !any {
			continue
		}
		out.T = append(out.T, b+step/2)
		for k := range s.Values {
			if a := sums[k]; a != nil {
				v := a.sum / float64(a.n)
				out.Values[k] = append(out.Values[k], &v)
			} else {
				out.Values[k] = append(out.Values[k], nil)
			}
		}
	}
	return out
}

// HealthPick, SensorPick and ProbePick choose what a gauge series shows.
func HealthPick(x Sample) map[string]*float64 {
	return map[string]*float64{"cpu": x.CPU, "mem": x.Mem}
}

func SensorPick(x Sample) map[string]*float64 {
	out := make(map[string]*float64, len(x.Sens))
	for k, v := range x.Sens {
		v := v
		out[k] = &v
	}
	return out
}

// MemoryPick is each memory's use (%), StoragePick each file system's.
func MemoryPick(x Sample) map[string]*float64  { return pickMap(x.MemP) }
func StoragePick(x Sample) map[string]*float64 { return pickMap(x.Disk) }

func pickMap(m map[string]float64) map[string]*float64 {
	out := make(map[string]*float64, len(m))
	for k, v := range m {
		v := v
		out[k] = &v
	}
	return out
}

// UptimePick is the device's uptime in seconds.
func UptimePick(x Sample) map[string]*float64 { return map[string]*float64{"uptime": x.Up} }

// PortPick is a tested port (its number): the connect time, and 1 while it accepts the connection, 0 when it does not.
func PortPick(key string) func(Sample) map[string]*float64 {
	return func(x Sample) map[string]*float64 {
		v, ok := x.Port[key]
		if !ok {
			return map[string]*float64{}
		}
		up := 1.0
		out := map[string]*float64{"up": &up}
		if v < 0 {
			up = 0
		} else {
			out["rtt"] = &v
		}
		return out
	}
}

// ServicePick is a watched service: 1 while it runs, 0 when it does not.
func ServicePick(name string) func(Sample) map[string]*float64 {
	return func(x Sample) map[string]*float64 {
		v, ok := x.Svc[name]
		if !ok {
			return map[string]*float64{}
		}
		return map[string]*float64{"up": &v}
	}
}

// OwnProbe is the ID of the probe a ping, DNS or HTTP device is itself (Latency tab).
const OwnProbe = "ping"

func ProbePick(id string) func(Sample) map[string]*float64 {
	return func(x Sample) map[string]*float64 {
		p, ok := x.Probe[id]
		if id == OwnProbe && x.Poll != nil {
			// a poll without an answer keeps no reading, only that it failed: that is all of the round lost.  (An hour's summary has
			// the readings of the polls that were answered, and how many were not.)
			n, failed := 1.0, 0.0
			if x.Poll.N > 0 {
				n, failed = float64(x.Poll.N), float64(x.Poll.Failed)
			} else if x.Poll.OK == 0 {
				failed = 1
			}
			if failed > 0 {
				loss := 0.0
				if p.Loss != nil {
					loss = *p.Loss
				}
				loss = (loss*(n-failed) + 100*failed) / n
				p.Loss, ok = &loss, true
			}
		}
		if !ok {
			return map[string]*float64{}
		}
		return map[string]*float64{"rtt": p.RTT, "loss": p.Loss, "jitter": p.Jit, "mos": p.MOS}
	}
}

// LinkRatesOf are the rates the provider sells on a device's interfaces (Edit ▸ Link rate), by interface name.
func (s *Service) LinkRatesOf(name string) map[string]device.LinkRate {
	devs, _, _ := s.inventory()
	for _, d := range devs {
		if d.Name == name {
			return d.LinkRates
		}
	}
	return nil
}

// IfTagsOf are the tags on a device's interfaces, by interface name.
func (s *Service) IfTagsOf(name string) map[string][]string {
	devs, _, _ := s.inventory()
	for _, d := range devs {
		if d.Name == name {
			return d.IfTags
		}
	}
	return nil
}

// NotesOf is the free text kept on a device (Notes tab).
func (s *Service) NotesOf(name string) string {
	devs, _, _ := s.inventory()
	for _, d := range devs {
		if d.Name == name {
			return d.Notes
		}
	}
	return ""
}

// PortChecksOf are the ports a device is tested on (TCP tab).
func (s *Service) PortChecksOf(name string) []device.PortCheck {
	devs, _, _ := s.inventory()
	for _, d := range devs {
		if d.Name == name {
			return d.PortChecks
		}
	}
	return nil
}

// PollEvery is the polling interval in force.
func (s *Service) PollEvery() time.Duration {
	p, _, _ := s.settings()
	return p
}

// PollEveryOf is how often one device is polled: its own interval, else the cluster's.
func (s *Service) PollEveryOf(name string) time.Duration {
	p, _, _ := s.settings()
	if s.sup != nil {
		if dc := s.sup.Config(); dc != nil {
			for _, d := range dc.Settings.Devices {
				if d.Name == name {
					return deviceEvery(d, p)
				}
			}
		}
	}
	return p
}

// IfRate is an interface's traffic over the last two samples.
type IfRate struct {
	InBps   float64  `json:"in_bps"`
	OutBps  float64  `json:"out_bps"`
	InPps   float64  `json:"in_pps"`
	OutPps  float64  `json:"out_pps"`
	InErr   float64  `json:"in_err"`
	OutErr  float64  `json:"out_err"`
	InDisc  float64  `json:"in_disc"`
	OutDisc float64  `json:"out_disc"`
	InUtil  *float64 `json:"in_util,omitempty"`
	OutUtil *float64 `json:"out_util,omitempty"`
}

// LastRates is each interface's traffic between the last two samples of a device (from every node), by name.
func (s *Service) LastRates(ctx context.Context, dev string) map[string]IfRate {
	rates := s.LinkRatesOf(dev)
	now := s.now().Unix()
	back := int64(s.PollEvery()/time.Second) * 3
	smp, _ := s.MergedSamples(ctx, dev, now-back, now)
	smp = DataOnly(smp)
	if len(smp) < 2 {
		return nil
	}
	return ratesBetween(smp[len(smp)-2], smp[len(smp)-1], rates)
}

// ratesBetween is what each interface moved between two samples: the rates the Interfaces tab draws, for the latest stretch.
func ratesBetween(a, b Sample, lr map[string]device.LinkRate) map[string]IfRate {
	out := map[string]IfRate{}
	for name := range b.If {
		if _, ok := a.If[name]; !ok {
			continue
		}
		ser := IfSeriesRates([]Sample{a, b}, name, 0, lr[name])
		if len(ser.T) != 1 {
			continue
		}
		v := func(k string) float64 {
			if p := ser.Values[k][0]; p != nil {
				return *p
			}
			return 0
		}
		out[name] = IfRate{InBps: v("in_bps"), OutBps: v("out_bps"), InPps: v("in_pps"), OutPps: v("out_pps"), InErr: v("in_err"), OutErr: v("out_err"), InDisc: v("in_disc"), OutDisc: v("out_disc"),
			InUtil: ser.Values["in_util"][0], OutUtil: ser.Values["out_util"][0]}
	}
	return out
}

// AlertState is one thing an alert rule looks at, for the alerts of this node (the main package's alert engine): only the
// devices this node polls are reported, so a device's alert is raised once in the cluster, by the node that polls it.
type AlertState struct {
	Detail                 []string // lines about what the alert is about (a gateway down: the devices behind it)
	Rule, Subject, Message string
	Bad                    bool
	Value                  float64
	At                     int64 // when the poll it was read from ran; 0 for what is not read from a poll.  A rule counts a poll once, however many checks see it
}

// partGood are the states that mean a power supply, fan or sensor is fine, or that its slot is empty, written as partOK
// compares them: lower case, without spaces, hyphens or underscores.  IOS-XE says "Norm" for fine and "NotExist" for an
// empty slot; NIOS "working" and, for a service that is switched off, "inactive"; ENVMON "ok" and "not present"; other systems "normal", "good", "absent", "not installed".
var partGood = map[string]bool{"": true, "ok": true, "normal": true, "norm": true, "good": true, "green": true, "running": true,
	"up": true, "on": true, "online": true, "poweron": true, "completed": true, "working": true, "inactive": true,
	"notpresent": true, "notexist": true, "notexists": true, "absent": true, "notinstalled": true, "empty": true}

// partOK says whether a part's state is fine (or its slot empty), however the device spells it.
func partOK(state string) bool {
	k := strings.Map(func(r rune) rune {
		if r == ' ' || r == '-' || r == '_' {
			return -1
		}
		return r
	}, strings.ToLower(strings.TrimSpace(state)))
	return partGood[k]
}

var ifLong = []struct{ long, short string }{{"tengigabitethernet", "te"}, {"tengige", "te"}, {"twentyfivegige", "twe"}, {"fortygigabitethernet", "fo"}, {"fortygige", "fo"},
	{"hundredgigabitethernet", "hu"}, {"hundredgige", "hu"}, {"twogigabitethernet", "tw"}, {"gigabitethernet", "gi"}, {"fastethernet", "fa"}, {"ethernet", "eth"}}

// ifKey is an interface's name in one spelling, so that "TenGigabitEthernet1/1/1" and "Te1/1/1" are the same port.
func ifKey(n string) string {
	n = strings.ToLower(strings.TrimSpace(n))
	for _, p := range ifLong {
		if strings.HasPrefix(n, p.long) {
			return p.short + n[len(p.long):]
		}
	}
	return n
}

// opticPortName is the port a transceiver sensor is about: "Ethernet1 Rx power" and "1/1/2 lane 3 temperature" are about "Ethernet1" and "1/1/2".
func opticPortName(sensor string) string {
	for _, suf := range []string{" Rx power", " Tx power", " temperature", " Tx bias", " voltage"} {
		sensor = strings.TrimSuffix(sensor, suf)
	}
	if i := strings.LastIndex(sensor, " lane "); i > 0 {
		sensor = sensor[:i]
	}
	return sensor
}

var opticSlotRE = regexp.MustCompile(`^subslot (\d+/\d+) transceiver (\d+)$`)

// opticPort is the interface a transceiver sits in.  An IOS-XE router names a transceiver by its place, "subslot 0/0
// transceiver 4", and the interface there is the one numbered 0/0/4 whatever its speed calls it (TenGigabitEthernet0/0/4).
func opticPort(byName map[string]*device.Port, name string) *device.Port {
	if p := byName[ifKey(name)]; p != nil {
		return p
	}
	m := opticSlotRE.FindStringSubmatch(name)
	if m == nil {
		return nil
	}
	place := m[1] + "/" + m[2]
	var found *device.Port
	for k, p := range byName {
		if kind, ok := strings.CutSuffix(k, place); ok && kind != "" && strings.Trim(kind, "abcdefghijklmnopqrstuvwxyz-") == "" {
			if found != nil {
				return nil // two interfaces of that number: which one is not known
			}
			found = p
		}
	}
	return found
}

// readAt is when the part of the snapshot a rule reads was last read: a part that a poll does not read again (the sessions, the
// resources and so on are read less often than the device is polled) keeps the time of its own reading, so that a rule counts
// that reading once, not once for every poll that carries it along.
func (sn *Snapshot) readAt(rule string) int64 {
	at := sn.At
	switch rule {
	case "device_probe_failing":
		at = sn.ProbesAt
	case "device_port_closed":
		at = sn.PortChecksAt
	case "device_interface_down":
		at = sn.PortsAt
	case "device_session_down", "device_bfd_down":
		at = sn.PeersAt
	case "device_part_failed", "device_optic", "device_temp_high", "device_disk_high", "device_cpu_high", "device_memory_high":
		at = sn.ResAt
	case "device_service_down":
		at = sn.ServicesAt
	case "device_member_down", "device_member_alerting":
		at = sn.MembersAt
	}
	if at == 0 {
		return sn.At
	}
	return at
}

// AlertStates are the alert rules' readings of the devices this node polls: whether each answers, its routing sessions, its
// power supplies, fans and sensors, its probes, its CPU and memory, and its interfaces that have a description (a port someone
// named is one that matters; that rule is off unless switched on).
func (s *Service) AlertStates() []AlertState {
	nowT := time.Now()
	if s.now != nil {
		nowT = s.now()
	}
	now := nowT.Unix()
	oldRates := int64(s.PollEvery()/time.Second)*5 + 60 // rates older than a few polls say nothing about now
	s.mu.Lock()
	var snaps []*Snapshot
	rates := map[string]map[string]IfRate{}
	for name, st := range s.devs {
		if s.pollsLocked(name) && st.last != nil {
			snaps = append(snaps, st.last)
			if st.rates != nil && now-st.ratesAt <= oldRates {
				rates[name] = st.rates
			}
		}
	}
	s.mu.Unlock()
	sort.Slice(snaps, func(i, j int) bool { return snaps[i].Device < snaps[j].Device })
	var out []AlertState
	if s.cl != nil && s.cl.Enabled() {
		// a node of the cluster that does not answer: reported by one node (the first that answers), not by every one
		if peers, speaks := s.cl.PeerHealth(); speaks {
			// a gateway that no node can serve is one alert, with its devices listed; the nodes it explains do not alert on their own
			var held map[string]bool
			up := 0
			for _, p := range peers {
				if p.Up {
					up++
				}
			}
			// a node that sees none of its two or more peers is more likely cut off itself than the whole rest of the cluster down:
			// it does not call their gateways down (the nodes still alert one by one)
			if s.sup != nil && s.members != nil && (len(peers) < 2 || up > 0) {
				devs, _, groups := s.inventory()
				var outs []GatewayOutage
				outs, held = gatewayOutages(devs, groups, s.members())
				for _, o := range outs {
					out = append(out, o.state())
				}
			}
			for _, p := range peers {
				if held[p.Addr] || held[p.Name] {
					continue
				}
				out = append(out, AlertState{Rule: "node_down", Subject: p.Name, Bad: !p.Up, Message: p.Name + " (" + p.Addr + ") is not answering the other nodes"})
			}
		}
	}
	if len(snaps) > 0 { // how late the polls here start: the node has more to poll than it keeps up with
		var late int64
		var who string
		for _, sn := range snaps {
			if sn.LateS > late {
				late, who = sn.LateS, sn.Device
			}
		}
		out = append(out, AlertState{Rule: "node_poll_late", Value: float64(late), Message: fmt.Sprintf("polls on this node start late: %s began %d s after it was due", who, late)})
	}
	from := len(out)
	var prev *Snapshot
	stamp := func() { // what a device's poll gave carries the time of that poll
		if prev != nil {
			for i := from; i < len(out); i++ {
				out[i].At = prev.readAt(out[i].Rule)
			}
		}
	}
	for _, sn := range snaps {
		stamp()
		from, prev = len(out), sn
		d := sn.Device
		out = append(out, AlertState{Rule: "device_down", Subject: d, Bad: sn.Status == "bad", Message: d + " is not answering: " + sn.Detail})
		ports := func() {
			for _, p := range sn.PortChecks {
				k := fmt.Sprintf("%s/%d", p.Proto, p.Port)
				out = append(out, AlertState{Rule: "device_port_closed", Subject: d + " " + k, Bad: p.State != "open", Message: d + ": port " + k + " is " + p.State})
			}
		}
		if sn.Status == "bad" {
			if sn.PortsOnly { // bad because its ports are, as of this poll
				ports()
			}
			continue // what it said last time is not news
		}
		// some of its reads fail while others answer (the header says Partly): reported on its own, since device_down is for a device
		// that answers nothing
		out = append(out, AlertState{Rule: "device_partial", Subject: d, Bad: sn.Status == "warn" && len(sn.Errors) > 0, Message: d + " answers only in part: " + sn.Detail})
		if sn.Peers != nil && !sn.peersQuiet() {
			for _, p := range sn.Peers.Peers {
				if p.AdminDown {
					continue
				}
				rule := "device_session_down"
				if strings.EqualFold(p.Protocol, "bfd") {
					rule = "device_bfd_down" // a warning of its own: BFD down is not a lost route
				}
				out = append(out, AlertState{Rule: rule, Subject: d + " " + p.Protocol + " " + p.VRF + " " + p.Address, Bad: !p.Up,
					Message: d + ": " + peerText(p) + " is " + p.State})
			}
		}
		if r := sn.Resources; r != nil {
			// a transceiver's light and temperature against the limits the transceiver itself reports; a port that is down, or switched off,
			// has no light to speak of, so it is not reported
			byName := map[string]*device.Port{}
			for i := range sn.Ports {
				byName[ifKey(sn.Ports[i].Name)] = &sn.Ports[i]
			}
			for _, x := range r.Sensors {
				if x.Kind != "optic" || x.State == "" {
					continue
				}
				if p := opticPort(byName, opticPortName(x.Name)); p != nil && (p.OperUp != nil && !*p.OperUp || p.AdminUp != nil && !*p.AdminUp) {
					continue
				}
				val := ""
				if x.Reading != nil {
					val = fmt.Sprintf(" at %.1f %s", *x.Reading, x.Units)
				}
				out = append(out, AlertState{Rule: "device_optic", Subject: d + " " + x.Name, Bad: x.State == "critical" || x.State == "warning" || x.State == "failed", // "unavailable" is a sensor with nothing to say, not one that is bad
					Message: fmt.Sprintf("%s: %s%s is past a limit of the transceiver (%s)", d, x.Name, val, x.State)})
			}
			for _, x := range r.Sensors {
				if x.Kind == "optic" || x.Kind == "temperature" && x.State == "" {
					continue
				}
				out = append(out, AlertState{Rule: "device_part_failed", Subject: d + " " + x.Name, Bad: !partOK(x.State),
					Message: fmt.Sprintf("%s: %s %s is %s", d, x.Kind, x.Name, x.State)})
			}
			for _, x := range r.Sensors {
				if x.Kind != "temperature" || x.Reading == nil {
					continue
				}
				t := *x.Reading
				if strings.Contains(strings.ToUpper(x.Units), "F") {
					t = (t - 32) * 5 / 9
				}
				if t <= 0 || t > 200 { // a sensor that is not there says 0 or -1 or a very high number
					continue
				}
				out = append(out, AlertState{Rule: "device_temp_high", Subject: d + " " + x.Name, Value: t, Message: fmt.Sprintf("%s: %s is at %.0f°C", d, x.Name, t)})
			}
			for _, st := range r.Storage {
				if st.Name == "" || strings.HasPrefix(st.Name, "/snap/") || strings.HasPrefix(st.Name, "/sys") || strings.HasPrefix(st.Name, "/proc") || strings.HasPrefix(st.Name, "/dev") || strings.HasPrefix(st.Name, "/run") {
					continue // read-only images and kernel file systems are always full
				}
				out = append(out, AlertState{Rule: "device_disk_high", Subject: d + " " + st.Name, Value: st.UsedPercent, Message: fmt.Sprintf("%s: %s is %.0f%% full", d, st.Name, st.UsedPercent)})
			}
			if r.CPU != nil {
				out = append(out, AlertState{Rule: "device_cpu_high", Subject: d, Value: r.CPU.Level(), Message: fmt.Sprintf("%s: CPU at %.0f%%", d, r.CPU.Level())})
			}
			if hi, ok := device.MemoryPercent(r.Memory); ok {
				out = append(out, AlertState{Rule: "device_memory_high", Subject: d, Value: hi, Message: fmt.Sprintf("%s: memory %.0f%% in use", d, hi)})
			}
		}
		ports()
		// the interfaces' errors and use over the last poll; only the ones that show anything are reported, a quiet port is good by
		// not being reported
		for name, r := range rates[d] {
			if e := r.InErr + r.OutErr; e > 0 {
				out = append(out, AlertState{Rule: "device_interface_errors", Subject: d + " " + name, Value: e, Message: fmt.Sprintf("%s: interface %s has %.1f errors a second", d, name, e)})
			}
			var u float64
			if r.InUtil != nil {
				u = *r.InUtil
			}
			if r.OutUtil != nil && *r.OutUtil > u {
				u = *r.OutUtil
			}
			if u >= 50 {
				out = append(out, AlertState{Rule: "device_interface_util", Subject: d + " " + name, Value: u, Message: fmt.Sprintf("%s: interface %s is %.0f%% used", d, name, u)})
			}
		}
		// a restart: the uptime as the facts last said it, plus the time since (the facts are read again when a device comes back from
		// being down, so a restart that took it away shows at once)
		if f := sn.Facts; f != nil && f.UptimeS > 0 && sn.FactsAt > 0 {
			if up := float64(f.UptimeS+now-sn.FactsAt) / 60; up < 120 {
				out = append(out, AlertState{Rule: "device_rebooted", Subject: d, Value: up, Message: fmt.Sprintf("%s restarted %.0f minutes ago", d, up)})
			}
		}
		for _, m := range sn.Members {
			out = append(out, AlertState{Rule: "device_member_down", Subject: d + " " + m.Serial, Bad: m.Status == "offline",
				Message: d + ": " + memberName(sn, m) + " is " + m.Status})
			out = append(out, AlertState{Rule: "device_member_alerting", Subject: d + " " + m.Serial, Bad: m.Status == "alerting",
				Message: d + ": " + memberName(sn, m) + " is " + m.Status})
		}
		for _, v := range sn.Services {
			out = append(out, AlertState{Rule: "device_service_down", Subject: d + " " + v.Name, Bad: !v.Up, Message: d + ": service " + v.Name + " is " + v.State})
		}
		for _, p := range sn.Probes {
			out = append(out, AlertState{Rule: "device_probe_failing", Subject: d + " " + p.ID, Bad: p.State != "" && p.State != "ok",
				Message: fmt.Sprintf("%s: SLA probe %s to %s is %s", d, core.FirstNonEmpty(p.Tag, p.ID), p.Target, p.State)})
		}
		for _, p := range sn.Ports {
			if p.Description == "" || p.AdminUp == nil || !*p.AdminUp || p.OperUp == nil {
				continue
			}
			out = append(out, AlertState{Rule: "device_interface_down", Subject: d + " " + p.Name, Bad: !*p.OperUp,
				Message: fmt.Sprintf("%s: interface %s (%s) is down", d, p.Name, p.Description)})
		}
	}
	stamp()
	return out
}
