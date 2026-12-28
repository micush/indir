package nms

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"sort"
	"strings"
	"time"

	"indir/internal/core"
)

// The interfaces of the devices in DNS, by all the nodes together; no node of them matters more than another.
//
// Any node can start a run.  It asks every node whether it reaches the DNS servers, and tells them all who takes part.  Each node then
// works out all the names from the same facts and does those that belong to it (core.IfDNSShare): a name belongs to one node of the
// run, so an address that several devices have, or a device nobody polls any more, is still one node's to look after.  What a node
// changed it tells the others, name by name, and the newest word on a name counts.  A node that could not do its part in a zone says so,
// and the run is repeated without it there.

const (
	ifDNSTurn     = 90               // seconds a node waits longer than the one before it to start a run that is due
	ifDNSSpread   = 3 * time.Second  // between the starts of the nodes in a run on schedule
	ifDNSProbe    = 12 * time.Second // for a node to try the servers
	ifDNSRepeat   = 20 * time.Second // until a run is repeated without the node that could not
	ifDNSCalm     = 30 * time.Minute // a node asks for that no more often than this
	ifDNSRefusedT = 24 * time.Hour   // a zone that refused this node is left to the others this long
	ifDNSForget   = 30               // days a name that is gone is remembered as gone
	ifDNSBatch    = 2000             // names in one message
)

// ifDNSName is what is registered at one name (nothing: it was taken out), and when that was last changed, in milliseconds.
type ifDNSName struct {
	Key  string          `json:"key"`
	At   int64           `json:"at"`
	Recs []core.IfDNSRec `json:"recs,omitempty"`
}

// ifDNSMark is a zone this node could do nothing in.
type ifDNSMark struct {
	core.IfDNSTrouble
	T   int64  `json:"t"`
	Cfg string `json:"cfg,omitempty"` // the domains and keys it was refused with
}

// ifDNSMem is what a node remembers.  Names is the same on every node.
type ifDNSMem struct {
	At    int64                 `json:"at"` // the last run it heard of
	Names map[string]*ifDNSName `json:"names"`
	Marks []ifDNSMark           `json:"marks,omitempty"`
	Last  *ifDNSRunDone         `json:"last,omitempty"`
}

// ifDNSPlan is a run: who takes part.
type ifDNSPlan struct {
	Run    int64            `json:"run"` // its number: when it began, in milliseconds
	Dry    bool             `json:"dry,omitempty"`
	Remove bool             `json:"remove,omitempty"`
	Who    string           `json:"who,omitempty"`
	Spread bool             `json:"spread,omitempty"`
	Nodes  []core.IfDNSNode `json:"nodes"`
}

// ifDNSRunDone is one node's part of a run.
type ifDNSRunDone struct {
	Plan    ifDNSPlan           `json:"plan"`
	Node    string              `json:"node"`
	Report  *core.IfDNSReport   `json:"report"`
	Trouble []core.IfDNSTrouble `json:"trouble,omitempty"`
}

// ifDNSAddrs are the interfaces of one device, from the node that has it.
type ifDNSAddrs struct {
	Device string         `json:"device"`
	Host   string         `json:"host,omitempty"`
	At     int64          `json:"at"`
	Ifs    []core.IfDNSIf `json:"ifs,omitempty"`
}

// ifDNSOld is the state of v419 to v423, when one node registered everything.
type ifDNSOld struct {
	At     int64             `json:"at"`
	Node   string            `json:"node,omitempty"`
	Recs   []core.IfDNSRec   `json:"recs,omitempty"`
	Report *core.IfDNSReport `json:"report,omitempty"`
	Action string            `json:"action,omitempty"`
}

func sameRecs(a, b []core.IfDNSRec) bool {
	if len(a) != len(b) {
		return false
	}
	return len(a) == 0 || slices.Equal(sortRecs(a), sortRecs(b))
}

func sortRecs(l []core.IfDNSRec) []core.IfDNSRec {
	l = slices.Clone(l)
	slices.SortFunc(l, func(a, b core.IfDNSRec) int {
		return strings.Compare(a.Name+" "+a.Type+" "+a.Value+" "+a.Device+" "+a.Domain, b.Name+" "+b.Type+" "+b.Value+" "+b.Device+" "+b.Domain)
	})
	return l
}

// ifDNSOldLocked takes in what a node of before kept; s.ifa.mu is held.  A name it says nothing of is not touched.
func (s *Service) ifDNSOldLocked(o *ifDNSOld) (changed bool) {
	by := map[string][]core.IfDNSRec{}
	for _, r := range o.Recs {
		by[r.Key()] = append(by[r.Key()], r)
	}
	for k, l := range by {
		if h := s.ifa.dns.Names[k]; h == nil || h.At < o.At*1000 && !sameRecs(h.Recs, l) {
			s.ifa.dns.Names[k] = &ifDNSName{Key: k, At: o.At * 1000, Recs: sortRecs(l)}
			changed = true
		}
	}
	if o.At > s.ifa.dns.At {
		s.ifa.dns.At, changed = o.At, true
		if o.Report != nil {
			s.ifa.dns.Last = &ifDNSRunDone{Node: o.Node, Report: o.Report, Plan: ifDNSPlan{Run: o.At * 1000, Remove: o.Action == "remove", Nodes: []core.IfDNSNode{{Node: o.Node}}}}
		}
	}
	return changed
}

// ifDNSAddLocked takes in what others changed: the newest word on a name counts.
func (s *Service) ifDNSAddLocked(l []ifDNSName) (changed bool) {
	for _, n := range l {
		h := s.ifa.dns.Names[n.Key]
		if n.Key == "" || h != nil && h.At >= n.At || h == nil && s.ifDNSGone(n) {
			continue
		}
		s.ifa.dns.Names[n.Key] = &n
		changed = true
	}
	return changed
}

// ifDNSGone says whether a name was taken out so long ago that it is forgotten.
func (s *Service) ifDNSGone(n ifDNSName) bool {
	return len(n.Recs) == 0 && s.now().Unix()/86400-n.At/86400000 > ifDNSForget
}

// ifDNSDigestLocked stands for all the names and when each last changed: two nodes with the same digest know the same.
func (s *Service) ifDNSDigestLocked() string {
	l := make([]string, 0, len(s.ifa.dns.Names))
	for k, n := range s.ifa.dns.Names {
		if s.ifDNSGone(*n) {
			delete(s.ifa.dns.Names, k)
			continue
		}
		l = append(l, fmt.Sprint(k, " ", n.At))
	}
	sort.Strings(l)
	h := sha256.Sum256([]byte(strings.Join(l, "\n")))
	return hex.EncodeToString(h[:12])
}

func (s *Service) ifDNSNamesLocked() []ifDNSName {
	l := make([]ifDNSName, 0, len(s.ifa.dns.Names))
	for _, n := range s.ifa.dns.Names {
		l = append(l, *n)
	}
	return l
}

func (s *Service) ifDNSRecsLocked() []core.IfDNSRec {
	var l []core.IfDNSRec
	for _, n := range s.ifa.dns.Names {
		l = append(l, n.Recs...)
	}
	return sortRecs(l)
}

// ifDNSRank is this node's place among those that are up.
func (s *Service) ifDNSRank() int {
	self, n := s.selfNode(), 0
	for _, m := range s.members() {
		if m.Up && !m.Self && m.NodeID < self {
			n++
		}
	}
	return n
}

func ifDNSCfgSum(cfg *core.IfDNSConfig) string {
	b, _ := json.Marshal(cfg.Domains)
	h := sha256.Sum256(append([]byte("v426"), b...)) // before that, zones of others were asked and marked too
	return hex.EncodeToString(h[:8])
}

// answerIfDNS is this node's part of a query about the names.
func (s *Service) answerIfDNS(m queryMsg, q *ifAutoMsg, a *ifAutoReply, r *queryReply) {
	switch m.Op {
	case "ifdnsprobe":
		s.ifa.mu.Lock()
		a.Busy = s.ifa.dnsRun != 0
		s.ifa.mu.Unlock()
		a.Probe = s.ifDNSProbeHere()
	case "ifdnsgo":
		if q.Plan != nil {
			r.Done = s.startIfDNS(*q.Plan)
			a.Busy = !r.Done
		}
	case "ifdnsdevs":
		a.Devs = s.ifDNSDevsHere()
	case "ifdnsmem":
		s.ifa.mu.Lock()
		if s.ifDNSDigestLocked() != q.Digest {
			a.Names = s.ifDNSNamesLocked()
		}
		s.ifa.mu.Unlock()
	case "ifdnsadd":
		s.ifa.mu.Lock()
		if s.ifDNSAddLocked(q.Names) {
			s.ifAutoSaveLocked(true)
		}
		s.ifa.mu.Unlock()
	case "ifdnsview":
		s.ifa.mu.Lock()
		a.Busy, a.Last, a.View = s.ifa.dnsRun != 0 || s.ifa.dnsStart || s.ifa.dnsRep, s.ifa.dns.Last, s.ifa.dnsView
		for _, n := range s.ifa.dns.Names {
			a.Count += len(n.Recs)
		}
		s.ifa.mu.Unlock()

	// the words of v419 to v423, while a cluster is being updated: a node of before does all the names, and asks for them and passes them on in one piece
	case "ifdns":
		s.ifa.mu.Lock()
		o := &ifDNSOld{At: s.ifa.dns.At, Node: a.Node, Recs: s.ifDNSRecsLocked()}
		if l := s.ifa.dns.Last; l != nil {
			o.Report = l.Report
		}
		a.DNS, a.Busy = o, s.ifa.dnsRun != 0
		s.ifa.mu.Unlock()
	case "ifdnsrun":
		if q.Node == a.Node {
			r.Done = true
			s.aside(func(ctx context.Context) { s.beginIfDNS(ctx, ifDNSPlan{Dry: q.Dry, Remove: q.Remove, Who: m.User}) })
		}
	case "ifdnskeep":
		if q.DNS != nil {
			s.ifa.mu.Lock()
			if s.ifDNSOldLocked(q.DNS) {
				s.ifAutoSaveLocked(true)
			}
			s.ifa.mu.Unlock()
		}
	}
}

// ifDNSProbeHere says where this node can work.
func (s *Service) ifDNSProbeHere() *core.IfDNSNode {
	n := &core.IfDNSNode{Node: s.selfNode()}
	cfg, _ := s.ifAutoConfig()
	if cfg == nil || len(cfg.Domains) == 0 {
		return n
	}
	cfg = cfg.Clone()
	now, sum := s.now().Unix(), ifDNSCfgSum(cfg)
	s.ifa.mu.Lock()
	var again []string
	var keep []ifDNSMark
	for _, k := range s.ifa.dns.Marks {
		if !k.Refused {
			again = append(again, k.At)
		} else if k.Cfg == sum && now-k.T < int64(ifDNSRefusedT/time.Second) {
			keep = append(keep, k)
			n.Cant = append(n.Cant, k.At)
		}
	}
	s.ifa.mu.Unlock()
	probe := core.IfDNSProbe
	if s.ifa.prbFn != nil {
		probe = s.ifa.prbFn
	}
	cant, none := probe(cfg, again, ifDNSProbe)
	n.None = none
	for _, c := range cant {
		if !core.ContainsStr(n.Cant, c) {
			n.Cant = append(n.Cant, c)
		}
	}
	s.ifa.mu.Lock()
	for _, k := range s.ifa.dns.Marks {
		if !k.Refused && core.ContainsStr(cant, k.At) {
			keep = append(keep, k)
		}
	}
	s.ifa.dns.Marks = keep
	s.ifa.mu.Unlock()
	sort.Strings(n.Cant)
	return n
}

// ifDNSDevsHere are the interfaces of the devices this node knows, without the addresses that change on their own.
func (s *Service) ifDNSDevsHere() []ifDNSAddrs {
	var out []ifDNSAddrs
	for _, sn := range s.Store.SnapshotsForSearch() {
		s.mu.Lock()
		if st := s.devs[sn.Device]; st != nil && st.last != nil && st.last.At >= sn.At {
			sn = st.last
		}
		s.mu.Unlock()
		d := mapDataOf(sn)
		if d.Light || len(d.Ifs) == 0 { // nothing known of its interfaces
			continue
		}
		x := ifDNSAddrs{Device: d.Device, Host: d.Hostname, At: d.At}
		for _, i := range d.Ifs {
			var l []string
			for _, a := range i.Addresses {
				if !core.ContainsStr(i.Temporary, a) { // another one tomorrow
					l = append(l, a)
				}
			}
			if len(l) > 0 {
				x.Ifs = append(x.Ifs, core.IfDNSIf{Name: i.Name, Addrs: l})
			}
		}
		out = append(out, x)
	}
	return out
}

// ifDNSDevs are the devices the registration is for, with the interfaces the nodes know.
func (s *Service) ifDNSDevs(ctx context.Context, cfg *core.IfDNSConfig) []core.IfDNSDev {
	reps, _ := s.fan(ctx, queryMsg{Op: "ifdnsdevs"}, ifAutoAsk)
	best := map[string]ifDNSAddrs{}
	for _, r := range reps {
		if r.Auto == nil {
			continue
		}
		for _, d := range r.Auto.Devs {
			if b, ok := best[d.Device]; !ok || d.At > b.At {
				best[d.Device] = d
			}
		}
	}
	devs, _, _ := s.inventory()
	var out []core.IfDNSDev
	for _, d := range devs {
		if !core.DeviceWanted(cfg.Devices, d.Name) {
			continue
		}
		x := core.IfDNSDev{Name: d.Name, Host: shortName(d.Name)}
		if b, ok := best[d.Name]; ok {
			x.Known, x.Ifs = true, b.Ifs
			if _, _, isIP := parseAddr(d.Name); isIP && b.Host != "" { // named by its address: its own name says more
				x.Host = shortName(b.Host)
			}
		}
		out = append(out, x)
	}
	return out
}

var errIfDNSBusy = errors.New("it is running already")

// beginIfDNS starts a run on all the nodes: who takes part is settled here, once, so that all share the names out alike.
func (s *Service) beginIfDNS(ctx context.Context, p ifDNSPlan) error {
	s.ifa.mu.Lock()
	if s.ifa.dnsStart || s.ifa.dnsRun != 0 {
		s.ifa.mu.Unlock()
		return errIfDNSBusy
	}
	s.ifa.dnsStart = true
	s.ifa.mu.Unlock()
	defer func() { s.ifa.mu.Lock(); s.ifa.dnsStart = false; s.ifa.mu.Unlock() }()
	reps, _ := s.fan(ctx, queryMsg{Op: "ifdnsprobe"}, ifAutoAsk)
	for _, r := range reps {
		if r.Auto == nil || r.Auto.Probe == nil { // a node of before
			continue
		}
		if r.Auto.Busy {
			return errIfDNSBusy
		}
		p.Nodes = append(p.Nodes, *r.Auto.Probe)
	}
	sort.Slice(p.Nodes, func(i, j int) bool { return p.Nodes[i].Node < p.Nodes[j].Node })
	s.ifa.mu.Lock()
	p.Run = s.now().UnixMilli()
	if l := s.ifa.dns.Last; l != nil {
		p.Run = max(p.Run, l.Plan.Run+1)
	}
	if v := s.ifa.dnsView; v != nil {
		p.Run = max(p.Run, v.Plan.Run+1)
	}
	s.ifa.mu.Unlock()
	reps, _ = s.fan(ctx, queryMsg{Op: "ifdnsgo", Auto: &ifAutoMsg{Plan: &p}}, ifAutoAsk)
	for _, r := range reps {
		if r.Done {
			return nil
		}
	}
	return errIfDNSBusy
}

// startIfDNS starts this node's part of a run in the background; false when it is busy with another.
func (s *Service) startIfDNS(p ifDNSPlan) bool {
	s.ifa.mu.Lock()
	defer s.ifa.mu.Unlock()
	s.ifAutoLoadLocked()
	if s.ifa.dnsRun == p.Run || p.Run == 0 { // told twice
		return p.Run != 0
	}
	if s.ifa.dnsRun != 0 {
		if p.Run < s.ifa.dnsRun {
			return false
		}
		s.ifa.dnsNext = &p // its names are given to no other node, so they are not to be dropped
		return true
	}
	if !p.Dry {
		s.ifa.dns.At = max(s.ifa.dns.At, p.Run/1000) // nobody else is to start one now
	}
	self, in := s.selfNode(), -1
	for i, n := range p.Nodes {
		if n.Node == self {
			in = i
		}
	}
	if in < 0 {
		return true
	}
	s.ifa.dnsRun = p.Run
	s.aside(func(ctx context.Context) {
		defer func() {
			s.ifa.mu.Lock()
			next := s.ifa.dnsNext
			s.ifa.dnsRun, s.ifa.dnsNext = 0, nil
			s.ifa.mu.Unlock()
			if next != nil {
				s.startIfDNS(*next)
			}
		}()
		if p.Spread && in > 0 { // the DNS server is not to have all of them at once
			select {
			case <-ctx.Done():
				return
			case <-time.After(time.Duration(in) * ifDNSSpread):
			}
		}
		s.runIfDNS(ctx, p)
	})
	return true
}

// ifDNSSync makes sure this node knows of the names what the others do.
func (s *Service) ifDNSSync(ctx context.Context) {
	s.ifa.mu.Lock()
	dig := s.ifDNSDigestLocked()
	s.ifa.mu.Unlock()
	reps, _ := s.fan(ctx, queryMsg{Op: "ifdnsmem", Auto: &ifAutoMsg{Digest: dig}}, ifAutoAsk)
	s.ifa.mu.Lock()
	defer s.ifa.mu.Unlock()
	ch := false
	for _, r := range reps {
		if r.Auto != nil {
			ch = s.ifDNSAddLocked(r.Auto.Names) || ch
		}
	}
	if ch {
		s.ifAutoSaveLocked(true)
	}
}

// ifDNSAsked says what kind of run it is, for the log.
func ifDNSAsked(p ifDNSPlan) string {
	t := ""
	switch {
	case p.Dry:
		t = ", preview, nothing is changed"
	case p.Remove:
		t = ", removal"
	}
	if p.Who != "" {
		t += " (asked by " + p.Who + ")"
	}
	return t
}

// logIfDNS puts what this node's part came to in its log: the page shows the names alone.
func (s *Service) logIfDNS(p ifDNSPlan, cfg *core.IfDNSConfig, rep *core.IfDNSReport, trouble []core.IfDNSTrouble) {
	const what = "nms: interfaces in DNS"
	n := rep.Counts
	line := core.Infof
	if rep.Error != "" || n[core.IfDNSFailed] > 0 {
		line = core.Warnf
	}
	to := [3]string{"added", "changed", "removed"}
	if p.Dry {
		to = [3]string{"to add", "to change", "to remove"}
	}
	line("%s%s: %d names of this node (of %d nodes): %d %s, %d %s, %d %s, %d right, %d not ours, %d without a reverse zone, %d failed", what, ifDNSAsked(p), rep.Names, len(p.Nodes),
		n[core.IfDNSAdded], to[0], n[core.IfDNSChanged], to[1], n[core.IfDNSRemoved], to[2], n[core.IfDNSOK], n[core.IfDNSConflict], n[core.IfDNSNoZone], n[core.IfDNSFailed])
	if rep.Error != "" {
		core.Warnf("%s: %s", what, rep.Error)
	}
	if rep.More > 0 {
		core.Infof("%s: %d names are not listed on the page", what, rep.More)
	}
	for _, z := range rep.Zones {
		switch {
		case z.Error != "":
			core.Warnf("%s: %s: %s", what, z.Domain, z.Error)
		case z.Signed:
			core.Infof("%s: %s: zone %s on %s, signed", what, z.Domain, z.Zone, z.Server)
		default:
			core.Infof("%s: %s: zone %s on %s, not signed", what, z.Domain, z.Zone, z.Server)
		}
	}
	others := ""
	if len(p.Nodes) > 1 {
		others = "; the other nodes do those names if they can"
	}
	for _, x := range p.Nodes {
		if x.Node == s.selfNode() && len(x.Cant) > 0 {
			core.Infof("%s: this node is refused, or does not reach the server, for %s%s", what, strings.Join(x.Cant, ", "), others)
		}
	}
	for _, t := range trouble {
		core.Warnf("%s: %s%s", what, t, others)
	}
	if !p.Dry && cfg.Enabled {
		core.Infof("%s: next run about %s", what, time.UnixMilli(p.Run).Add(time.Duration(cfg.Every())*time.Minute).Format("15:04:05"))
	}
}

func (s *Service) runIfDNS(ctx context.Context, p ifDNSPlan) {
	cfg, _ := s.ifAutoConfig()
	if cfg == nil {
		cfg = &core.IfDNSConfig{}
	}
	cfg = cfg.Clone()
	self := s.selfNode()
	s.ifDNSSync(ctx)
	if i := slices.IndexFunc(p.Nodes, func(n core.IfDNSNode) bool { return n.Node == self }); i >= 0 && p.Nodes[i].None &&
		slices.ContainsFunc(p.Nodes, func(n core.IfDNSNode) bool { return !n.None }) { // nothing is this node's to do
		s.ifa.mu.Lock()
		defer s.ifa.mu.Unlock()
		d := &ifDNSRunDone{Plan: p, Node: self, Report: &core.IfDNSReport{Zones: []core.IfDNSZone{}, Counts: map[string]int{}, Rows: []core.IfDNSRow{}}}
		core.Warnf("nms: interfaces in DNS%s: this node reaches none of the DNS servers; the other nodes do all the names", ifDNSAsked(p))
		if p.Dry {
			s.ifa.dnsView = d
			return
		}
		s.ifa.dns.Last, s.ifa.dnsView = d, nil
		s.ifAutoSaveLocked(true)
		return
	}
	s.ifa.mu.Lock()
	have := s.ifDNSRecsLocked()
	s.ifa.mu.Unlock()
	var devs []core.IfDNSDev
	if !p.Remove {
		devs = s.ifDNSDevs(ctx, cfg)
	}
	run := core.IfDNSRunShare
	if s.ifa.runFn != nil {
		run = s.ifa.runFn
	}
	rep, res := run(cfg, devs, have, p.Dry, p.Remove, &core.IfDNSShare{Self: self, Nodes: p.Nodes})
	if ctx.Err() != nil && p.Dry {
		return
	}
	for i := range rep.Rows {
		if rep.Rows[i].Result == core.IfDNSFailed {
			rep.Rows[i].Node = self
		}
	}
	s.logIfDNS(p, cfg, &rep, res.Trouble)
	done := &ifDNSRunDone{Plan: p, Node: self, Report: &rep, Trouble: res.Trouble}
	s.ifa.mu.Lock()
	if p.Dry {
		s.ifa.dnsView = done
		s.ifa.mu.Unlock()
		return
	}
	var changed []ifDNSName
	for k, l := range res.Done {
		h := s.ifa.dns.Names[k]
		if h == nil && len(l) == 0 || h != nil && sameRecs(h.Recs, l) {
			continue
		}
		n := ifDNSName{Key: k, At: s.now().UnixMilli(), Recs: sortRecs(l)}
		if h != nil {
			n.At = max(n.At, h.At+1)
		}
		s.ifa.dns.Names[k] = &n
		changed = append(changed, n)
	}
	s.ifa.dns.Last, s.ifa.dnsView = done, nil
	repeat := s.ifDNSMarkLocked(cfg, res.Trouble, len(p.Nodes))
	s.ifAutoSaveLocked(true)
	s.ifa.mu.Unlock()

	for l := changed; len(l) > 0; { // to the others, before anything else can happen to this node
		n := min(len(l), ifDNSBatch)
		s.fan(ctx, queryMsg{Op: "ifdnsadd", Auto: &ifAutoMsg{Names: l[:n]}}, ifAutoAsk)
		l = l[n:]
	}
	if repeat {
		s.repeatIfDNS(p)
	}
}

// ifDNSMarkLocked remembers the zones this node could do nothing in, and says whether the run is to be repeated for them: there are others
// to do them, this is news, and it was not asked for just now.
func (s *Service) ifDNSMarkLocked(cfg *core.IfDNSConfig, l []core.IfDNSTrouble, nodes int) bool {
	now, news := s.now(), false
	for _, t := range l {
		i := slices.IndexFunc(s.ifa.dns.Marks, func(k ifDNSMark) bool { return k.At == t.At })
		m := ifDNSMark{IfDNSTrouble: t, T: now.Unix(), Cfg: ifDNSCfgSum(cfg)}
		if i < 0 {
			s.ifa.dns.Marks = append(s.ifa.dns.Marks, m)
			news = true
		} else {
			s.ifa.dns.Marks[i] = m
		}
	}
	if !news || nodes < 2 || now.Sub(s.ifa.dnsAgain) < ifDNSCalm {
		return false
	}
	s.ifa.dnsAgain = now
	return true
}

// repeatIfDNS starts another run when the others are done, unless somebody else did.
func (s *Service) repeatIfDNS(p ifDNSPlan) {
	wait := ifDNSRepeat
	if s.ifa.wait > 0 {
		wait = s.ifa.wait
	}
	s.ifa.mu.Lock()
	s.ifa.dnsRep = true
	s.ifa.mu.Unlock()
	s.aside(func(ctx context.Context) {
		defer func() { s.ifa.mu.Lock(); s.ifa.dnsRep = false; s.ifa.mu.Unlock() }()
		for range 15 {
			select {
			case <-ctx.Done():
				return
			case <-time.After(wait):
			}
			s.ifa.mu.Lock()
			newer := s.ifa.dns.Last != nil && s.ifa.dns.Last.Plan.Run > p.Run || s.ifa.dnsRun > p.Run
			s.ifa.mu.Unlock()
			if newer || s.beginIfDNS(ctx, ifDNSPlan{Remove: p.Remove, Who: p.Who}) == nil {
				return
			}
		}
	})
}

// IfDNSNodeView is a node's part of a run, for the page.
type IfDNSNodeView struct {
	Node  string   `json:"node"`
	Names int      `json:"names"`
	State string   `json:"state"`           // done, working, or silent (it did not answer)
	Notes []string `json:"notes,omitempty"` // what it could not do
}

// IfDNSPart is a run as a whole.
type IfDNSPart struct {
	At     int64             `json:"at"`
	Action string            `json:"action,omitempty"`
	Report *core.IfDNSReport `json:"report"`
	Nodes  []IfDNSNodeView   `json:"nodes"`
}

// IfDNSView is what the DNS page shows.
type IfDNSView struct {
	Enabled bool        `json:"enabled"`
	Running bool        `json:"running"`
	Next    int64       `json:"next,omitempty"`
	Records int         `json:"records"` // registered now
	Last    *IfDNSPart  `json:"last,omitempty"`
	Preview *IfDNSPart  `json:"preview,omitempty"`
	Missing []NodeError `json:"node_errors,omitempty"`
}

// joinIfDNS puts the nodes' parts of the newest run together.
func joinIfDNS(l []*ifDNSRunDone, busy map[string]bool) *IfDNSPart {
	var p *ifDNSPlan
	for _, d := range l {
		if p == nil || d.Plan.Run > p.Run {
			p = &d.Plan
		}
	}
	if p == nil {
		return nil
	}
	out := &IfDNSPart{At: p.Run / 1000, Action: "register", Nodes: []IfDNSNodeView{}, Report: &core.IfDNSReport{Zones: []core.IfDNSZone{}, Counts: map[string]int{}, Rows: []core.IfDNSRow{}}}
	if p.Remove {
		out.Action = "remove"
	}
	rep, zone := out.Report, map[string]int{}
	seen, usable := map[string]bool{}, false
	for _, n := range p.Nodes {
		v := IfDNSNodeView{Node: n.Node, State: "silent"}
		if busy[n.Node] {
			v.State = "working"
		}
		for _, d := range l {
			if d.Node != n.Node || d.Plan.Run != p.Run || seen[n.Node] {
				continue
			}
			seen[n.Node] = true
			v.State, v.Names = "done", d.Report.Names
			for _, t := range d.Trouble {
				v.Notes = append(v.Notes, t.String())
			}
			if d.Report.Error != "" {
				if rep.Error == "" {
					rep.Error = d.Report.Error
				}
			} else {
				usable = true
			}
			for k, c := range d.Report.Counts {
				rep.Counts[k] += c
			}
			rep.Names += d.Report.Names
			rep.More += d.Report.More
			rep.Rows = append(rep.Rows, d.Report.Rows...)
			for _, z := range d.Report.Zones {
				if i, ok := zone[z.Domain]; !ok {
					zone[z.Domain] = len(rep.Zones)
					rep.Zones = append(rep.Zones, z)
				} else if rep.Zones[i].Error != "" && z.Error == "" {
					rep.Zones[i] = z
				}
			}
		}
		switch {
		case n.None:
			v.Notes = append(v.Notes, "it reaches none of the DNS servers, so the others do its names")
		case len(n.Cant) > 0:
			v.Notes = append(v.Notes, "it is refused, or does not reach the server, for "+strings.Join(n.Cant, ", ")+", so the others do those names")
		}
		out.Nodes = append(out.Nodes, v)
	}
	if usable { // a node that could not is among the notes
		rep.Error = ""
	}
	core.SortIfDNSRows(rep)
	return out
}

// IfDNSStatus is the state of the registration, all the nodes together.
func (s *Service) IfDNSStatus(ctx context.Context) IfDNSView {
	cfg, _ := s.ifAutoConfig()
	var v IfDNSView
	reps, errs := s.fan(ctx, queryMsg{Op: "ifdnsview"}, ifAutoAsk)
	v.Missing = errs
	var last, view []*ifDNSRunDone
	busy := map[string]bool{}
	for _, r := range reps {
		a := r.Auto
		if a == nil {
			continue
		}
		v.Running = v.Running || a.Busy
		busy[a.Node] = a.Busy
		v.Records = max(v.Records, a.Count)
		if a.Last != nil && a.Last.Report != nil {
			last = append(last, a.Last)
		}
		if a.View != nil {
			view = append(view, a.View)
		}
	}
	v.Last, v.Preview = joinIfDNS(last, busy), joinIfDNS(view, busy)
	at := int64(0)
	if v.Last != nil {
		at = v.Last.At
		if v.Preview != nil && v.Preview.At < at {
			v.Preview = nil
		}
	}
	if v.Enabled = cfg != nil && cfg.Enabled; v.Enabled {
		v.Next = max(at+int64(cfg.Every())*60, s.now().Unix())
	}
	return v
}

// RunIfDNS starts a run (dry: a preview; remove: everything registered is taken out) on all the nodes.
func (s *Service) RunIfDNS(ctx context.Context, dry, remove bool, who string) error {
	cfg, _ := s.ifAutoConfig()
	if cfg == nil || len(cfg.Domains) == 0 {
		return errors.New("no domain to register in: add one first")
	}
	return s.beginIfDNS(ctx, ifDNSPlan{Dry: dry, Remove: remove, Who: who})
}
