package nms

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"indir/internal/core"
)

// The two jobs of Configure ▸ Devices ▸ DNS and ▸ Descriptions: when they run, on which node, and what they remember.
//
// The addresses of the interfaces are put into DNS by one node (the one with the lowest ID that is up), since a name can hold the
// addresses of several devices.  A device's descriptions are written by the node that polls it.  What was registered and what was
// written is remembered, and every node gets a copy after a run, so that whichever node goes on knows it.

const (
	ifAutoTick     = time.Minute
	ifAutoWarmup   = 5 * time.Minute // after a start: the devices are polled and the other nodes are heard from first
	ifAutoAsk      = 30 * time.Second
	ifAutoRowsKept = 3000
)

// IfDNSState is what the registration remembers, the same on every node.
type IfDNSState struct {
	At     int64             `json:"at"` // the last run
	Node   string            `json:"node,omitempty"`
	Recs   []core.IfDNSRec   `json:"recs,omitempty"`
	Report *core.IfDNSReport `json:"report,omitempty"`
	Action string            `json:"action,omitempty"` // register or remove
}

// ifDescMem is what is remembered of one device's ports.
type ifDescMem struct {
	Device string                `json:"device"`
	At     int64                 `json:"at"`              // when its ports were last looked at
	Wrote  map[string]string     `json:"wrote,omitempty"` // port: the description this wrote
	Down   map[string]ifDescDown `json:"down,omitempty"`  // ports offline that have a description
	Failed map[string]ifDescFail `json:"failed,omitempty"`
}

type ifDescDown struct {
	Since int64  `json:"since"`
	Text  string `json:"text"`
}

type ifDescFail struct {
	At   int64  `json:"at"`
	Text string `json:"text"`
	Err  string `json:"err"`
}

// IfDescRow is what a run did, or would do, with one port.
type IfDescRow struct {
	Device string `json:"device"`
	Port   string `json:"port"`
	Was    string `json:"was,omitempty"`
	Text   string `json:"text,omitempty"`
	From   string `json:"from,omitempty"` // lldp, cdp, arp, offline
	Result string `json:"result"`         // set, removed, failed, several (Error has the neighbors)
	Error  string `json:"error,omitempty"`
}

// IfDescReport is the outcome of a run on one node.
type IfDescReport struct {
	Node    string         `json:"node"`
	At      int64          `json:"at"`
	Counts  map[string]int `json:"counts"` // set, removed, failed, ok (as it should be), kept (written by hand), nothing (nothing known of what is connected)
	Devices int            `json:"devices"`
	Skipped []string       `json:"skipped,omitempty"` // devices that were passed over, with the reason
	Rows    []IfDescRow    `json:"rows"`
	More    int            `json:"more,omitempty"`
}

type ifDescState struct {
	At     int64                 `json:"at"`
	Report *IfDescReport         `json:"report,omitempty"`
	Mem    map[string]*ifDescMem `json:"mem,omitempty"`
}

// ifAuto is this node's part of both.
type ifAuto struct {
	mu       sync.Mutex
	loaded   bool
	dns      IfDNSState
	desc     ifDescState
	dnsBusy  bool
	descBusy bool
	dnsView  *core.IfDNSReport // the last preview
	dnsViewT int64
	descView *IfDescReport

	cfgFn func() (*core.IfDNSConfig, *core.IfDescConfig)                                                            // tests
	runFn func(*core.IfDNSConfig, []core.IfDNSDev, []core.IfDNSRec, bool, bool) (core.IfDNSReport, []core.IfDNSRec) // tests
	ptrFn func(ctx context.Context, ip string) string                                                               // tests
}

// ifAutoMsg is the part of a query between the nodes that is about these two.
type ifAutoMsg struct {
	Dry    bool         `json:"dry,omitempty"`
	Remove bool         `json:"remove,omitempty"`
	Node   string       `json:"node,omitempty"`
	MACs   []string     `json:"macs,omitempty"`
	DNS    *IfDNSState  `json:"dns,omitempty"`
	Desc   []*ifDescMem `json:"desc,omitempty"`
}

type ifAutoReply struct {
	Node     string              `json:"node"`
	Busy     bool                `json:"busy,omitempty"`
	DNS      *IfDNSState         `json:"dns,omitempty"`
	View     *core.IfDNSReport   `json:"view,omitempty"`
	ViewAt   int64               `json:"view_at,omitempty"`
	Desc     []*ifDescMem        `json:"desc,omitempty"`
	Report   *IfDescReport       `json:"report,omitempty"`
	DescView *IfDescReport       `json:"desc_view,omitempty"`
	ARP      map[string][]string `json:"arp,omitempty"`
}

func (s *Service) ifAutoConfig() (*core.IfDNSConfig, *core.IfDescConfig) {
	if s.ifa.cfgFn != nil {
		return s.ifa.cfgFn()
	}
	if s.sup == nil {
		return nil, nil
	}
	dc := s.sup.Config()
	if dc == nil {
		return nil, nil
	}
	return dc.Settings.IfDNS, dc.Settings.IfDesc
}

func (s *Service) ifAutoPath(name string) string { return filepath.Join(s.Store.dir, name) }

// loadLocked reads what was remembered, once; s.ifa.mu is held.
func (s *Service) ifAutoLoadLocked() {
	if s.ifa.loaded {
		return
	}
	s.ifa.loaded = true
	read := func(name string, v any) {
		b, err := os.ReadFile(s.ifAutoPath(name))
		if err == nil {
			err = json.Unmarshal(b, v)
		}
		if err != nil && !errors.Is(err, os.ErrNotExist) {
			core.Warnf("nms: %s cannot be read: %v", name, err)
		}
	}
	read("ifdns.json", &s.ifa.dns)
	read("ifdesc.json", &s.ifa.desc)
	if s.ifa.desc.Mem == nil {
		s.ifa.desc.Mem = map[string]*ifDescMem{}
	}
}

func (s *Service) ifAutoSaveLocked(dns bool) {
	name, v := "ifdesc.json", any(s.ifa.desc)
	if dns {
		name, v = "ifdns.json", any(s.ifa.dns)
	}
	b, err := json.Marshal(v)
	if err == nil {
		tmp := s.ifAutoPath(name) + ".tmp"
		if err = os.WriteFile(tmp, b, 0o640); err == nil {
			err = os.Rename(tmp, s.ifAutoPath(name))
		}
	}
	if err != nil {
		core.Warnf("nms: keeping %s: %v", name, err)
	}
}

// ifDNSLeader says whether this node is the one that registers: the lowest node ID of those that are up.
func (s *Service) ifDNSLeader() bool {
	low, self := "", ""
	for _, m := range s.members() {
		if m.Self {
			self = m.NodeID
		}
		if (m.Up || m.Self) && (low == "" || m.NodeID < low) {
			low = m.NodeID
		}
	}
	return self == low
}

// ifAutoLoop starts the jobs when they are due.
func (s *Service) ifAutoLoop(ctx context.Context) {
	t := time.NewTicker(ifAutoTick)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
		if s.now().Sub(s.started) >= ifAutoWarmup {
			s.ifAutoDue()
		}
	}
}

func (s *Service) ifAutoDue() {
	dns, desc := s.ifAutoConfig()
	now := s.now().Unix()
	s.ifa.mu.Lock()
	s.ifAutoLoadLocked()
	dnsAt, descAt := s.ifa.dns.At, s.ifa.desc.At
	s.ifa.mu.Unlock()
	if dns != nil && dns.Enabled && len(dns.Domains) > 0 && now-dnsAt >= int64(dns.Every())*60 && s.ifDNSLeader() {
		if s.startIfDNS(false, false, "") {
			core.Debugf("nms: registering the interfaces in DNS")
		}
	}
	if desc != nil && desc.Enabled && now-descAt >= int64(desc.Every())*60 {
		if s.startIfDesc(false, "") {
			core.Debugf("nms: checking the interface descriptions")
		}
	}
}

// aside runs fn in the background, unless the service is stopping.
func (s *Service) aside(fn func(ctx context.Context)) {
	ctx := s.baseCtx()
	if ctx.Err() != nil {
		return
	}
	s.wg.Add(1)
	go func() { defer s.wg.Done(); fn(ctx) }()
}

// answerIfAuto is this node's part of a query about them.
func (s *Service) answerIfAuto(m queryMsg) queryReply {
	var r queryReply
	q := m.Auto
	if q == nil {
		q = &ifAutoMsg{}
	}
	a := &ifAutoReply{Node: s.selfNode()}
	r.Auto = a
	s.ifa.mu.Lock()
	s.ifAutoLoadLocked()
	s.ifa.mu.Unlock()
	switch m.Op {
	case "ifdns": // the state and the last preview
		s.ifa.mu.Lock()
		d := s.ifa.dns
		a.DNS, a.Busy, a.View, a.ViewAt = &d, s.ifa.dnsBusy, s.ifa.dnsView, s.ifa.dnsViewT
		s.ifa.mu.Unlock()
	case "ifdnsrun":
		if q.Node == a.Node { // the node that was picked by the one that asks
			r.Done = s.startIfDNS(q.Dry, q.Remove, m.User)
			a.Busy = !r.Done
		}
	case "ifdnskeep":
		if q.DNS != nil {
			s.ifa.mu.Lock()
			if q.DNS.At > s.ifa.dns.At {
				s.ifa.dns = *q.DNS
				s.ifAutoSaveLocked(true)
			}
			s.ifa.mu.Unlock()
		}
	case "ifdesc":
		s.ifa.mu.Lock()
		a.Report, a.DescView, a.Busy = s.ifa.desc.Report, s.ifa.descView, s.ifa.descBusy
		s.ifa.mu.Unlock()
	case "ifdescrun":
		r.Done = s.startIfDesc(q.Dry, m.User)
		a.Busy = !r.Done
	case "ifdescmem":
		s.ifa.mu.Lock()
		for _, d := range m.Devs {
			if x := s.ifa.desc.Mem[d]; x != nil {
				a.Desc = append(a.Desc, x)
			}
		}
		s.ifa.mu.Unlock()
	case "ifdesckeep":
		s.ifDescKeep(q.Desc)
	case "ifarp":
		a.ARP = s.arpHere(q.MACs)
	}
	return r
}

func (s *Service) selfNode() string {
	for _, m := range s.members() {
		if m.Self {
			return m.NodeID
		}
	}
	return "self"
}

// ── DNS ──

// ifDNSDevs are the devices the registration is for, with the interfaces every node knows.
func (s *Service) ifDNSDevs(ctx context.Context, cfg *core.IfDNSConfig) []core.IfDNSDev {
	reps, _ := s.fan(ctx, queryMsg{Op: "map"}, ifAutoAsk)
	best := map[string]MapData{}
	for _, r := range reps {
		for _, d := range r.Map {
			if d.Light || len(d.Ifs) == 0 {
				continue
			}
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
		if md, ok := best[d.Name]; ok {
			x.Known = true
			if _, _, isIP := parseAddr(d.Name); isIP && md.Hostname != "" { // named by its address: its own name says more
				x.Host = shortName(md.Hostname)
			}
			for _, i := range md.Ifs {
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
		}
		out = append(out, x)
	}
	return out
}

// startIfDNS starts a run in the background; false when one is running already.
func (s *Service) startIfDNS(dry, remove bool, who string) bool {
	s.ifa.mu.Lock()
	if s.ifa.dnsBusy {
		s.ifa.mu.Unlock()
		return false
	}
	s.ifa.dnsBusy = true
	s.ifa.mu.Unlock()
	s.aside(func(ctx context.Context) {
		defer func() { s.ifa.mu.Lock(); s.ifa.dnsBusy = false; s.ifa.mu.Unlock() }()
		s.runIfDNS(ctx, dry, remove, who)
	})
	return true
}

func (s *Service) runIfDNS(ctx context.Context, dry, remove bool, who string) {
	cfg, _ := s.ifAutoConfig()
	if cfg == nil {
		cfg = &core.IfDNSConfig{}
	}
	cfg = cfg.Clone()
	// the newest memory of the cluster: another node may have registered last
	reps, _ := s.fan(ctx, queryMsg{Op: "ifdns"}, ifAutoAsk)
	s.ifa.mu.Lock()
	s.ifAutoLoadLocked()
	for _, r := range reps {
		if r.Auto != nil && r.Auto.DNS != nil && r.Auto.DNS.At > s.ifa.dns.At {
			s.ifa.dns = *r.Auto.DNS
		}
	}
	have := append([]core.IfDNSRec(nil), s.ifa.dns.Recs...)
	s.ifa.mu.Unlock()
	var devs []core.IfDNSDev
	if !remove {
		devs = s.ifDNSDevs(ctx, cfg)
	}
	run := core.IfDNSRun
	if s.ifa.runFn != nil {
		run = s.ifa.runFn
	}
	rep, now := run(cfg, devs, have, dry, remove)
	if ctx.Err() != nil {
		return
	}
	s.ifa.mu.Lock()
	if dry {
		s.ifa.dnsView, s.ifa.dnsViewT = &rep, s.now().Unix()
		s.ifa.mu.Unlock()
		return
	}
	st := IfDNSState{At: max(s.now().Unix(), s.ifa.dns.At+1), Node: s.selfNode(), Recs: now, Report: &rep, Action: "register"}
	if remove {
		st.Action = "remove"
	}
	s.ifa.dns, s.ifa.dnsView = st, nil
	s.ifAutoSaveLocked(true)
	s.ifa.mu.Unlock()
	by := ""
	if who != "" {
		by = " (asked by " + who + ")"
	}
	n := rep.Counts
	line := core.Debugf
	switch {
	case rep.Error != "" || n[core.IfDNSFailed] > 0:
		line = core.Warnf
	case n[core.IfDNSAdded]+n[core.IfDNSChanged]+n[core.IfDNSRemoved] > 0:
		line = core.Infof
	}
	line("nms: interfaces in DNS%s: %d added, %d changed, %d removed, %d right, %d not ours, %d failed %s", by, n[core.IfDNSAdded], n[core.IfDNSChanged], n[core.IfDNSRemoved], n[core.IfDNSOK],
		n[core.IfDNSConflict], n[core.IfDNSFailed], rep.Error)
	s.fan(ctx, queryMsg{Op: "ifdnskeep", Auto: &ifAutoMsg{DNS: &st}}, ifAutoAsk)
}

// IfDNSView is what the DNS page shows.
type IfDNSView struct {
	Enabled  bool              `json:"enabled"`
	Running  bool              `json:"running"`
	At       int64             `json:"at,omitempty"`
	Action   string            `json:"action,omitempty"`
	Node     string            `json:"node,omitempty"`
	Next     int64             `json:"next,omitempty"`
	Records  int               `json:"records"` // registered now
	Report   *core.IfDNSReport `json:"report,omitempty"`
	Preview  *core.IfDNSReport `json:"preview,omitempty"`
	ViewedAt int64             `json:"previewed_at,omitempty"`
}

// IfDNSStatus is the state of the registration, from the node that ran last.
func (s *Service) IfDNSStatus(ctx context.Context) IfDNSView {
	cfg, _ := s.ifAutoConfig()
	var v IfDNSView
	reps, _ := s.fan(ctx, queryMsg{Op: "ifdns"}, ifAutoAsk)
	for _, r := range reps {
		a := r.Auto
		if a == nil {
			continue
		}
		v.Running = v.Running || a.Busy
		if a.DNS != nil && a.DNS.At > v.At {
			v.At, v.Action, v.Node, v.Records, v.Report = a.DNS.At, a.DNS.Action, a.DNS.Node, len(a.DNS.Recs), a.DNS.Report
		}
		if a.View != nil && a.ViewAt > v.ViewedAt {
			v.Preview, v.ViewedAt = a.View, a.ViewAt
		}
	}
	if v.ViewedAt < v.At {
		v.Preview, v.ViewedAt = nil, 0
	}
	if v.Enabled = cfg != nil && cfg.Enabled; v.Enabled {
		v.Next = max(v.At+int64(cfg.Every())*60, s.now().Unix())
	}
	return v
}

// RunIfDNS starts a run (dry: a preview; remove: everything registered is taken out) on the node that registers.
func (s *Service) RunIfDNS(ctx context.Context, dry, remove bool, who string) error {
	cfg, _ := s.ifAutoConfig()
	if cfg == nil || len(cfg.Domains) == 0 {
		return errors.New("no domain to register in: add one first")
	}
	low := ""
	for _, m := range s.members() {
		if (m.Up || m.Self) && (low == "" || m.NodeID < low) {
			low = m.NodeID
		}
	}
	reps, _ := s.fan(ctx, queryMsg{Op: "ifdnsrun", User: who, Auto: &ifAutoMsg{Dry: dry, Remove: remove, Node: low}}, ifAutoAsk)
	busy := false
	for _, r := range reps {
		if r.Done {
			return nil
		}
		busy = busy || r.Auto != nil && r.Auto.Busy
	}
	if busy {
		return errors.New("it is running already")
	}
	return errors.New("the node that registers did not answer")
}

// ── descriptions ──

// ifDescKeep takes in what other nodes remember of devices, when it is newer.
func (s *Service) ifDescKeep(l []*ifDescMem) {
	s.ifa.mu.Lock()
	defer s.ifa.mu.Unlock()
	s.ifAutoLoadLocked()
	ch := false
	for _, x := range l {
		if x == nil || x.Device == "" {
			continue
		}
		if have := s.ifa.desc.Mem[x.Device]; have == nil || x.At > have.At {
			s.ifa.desc.Mem[x.Device] = x
			ch = true
		}
	}
	if ch {
		s.ifAutoSaveLocked(false)
	}
}

func (s *Service) startIfDesc(dry bool, who string) bool {
	s.ifa.mu.Lock()
	if s.ifa.descBusy {
		s.ifa.mu.Unlock()
		return false
	}
	s.ifa.descBusy = true
	s.ifa.mu.Unlock()
	s.aside(func(ctx context.Context) {
		defer func() { s.ifa.mu.Lock(); s.ifa.descBusy = false; s.ifa.mu.Unlock() }()
		s.runIfDesc(ctx, dry, who)
	})
	return true
}

// IfDescView is what the Descriptions page shows: every node's part put together.
type IfDescView struct {
	Enabled bool          `json:"enabled"`
	Running bool          `json:"running"`
	Next    int64         `json:"next,omitempty"`
	Report  *IfDescReport `json:"report,omitempty"`
	Preview *IfDescReport `json:"preview,omitempty"`
	Missing []NodeError   `json:"node_errors,omitempty"`
}

func joinDescReports(l []*IfDescReport) *IfDescReport {
	if len(l) == 0 {
		return nil
	}
	out := &IfDescReport{Counts: map[string]int{}, Rows: []IfDescRow{}}
	for _, r := range l {
		out.At = max(out.At, r.At)
		out.Devices += r.Devices
		out.More += r.More
		out.Skipped = append(out.Skipped, r.Skipped...)
		out.Rows = append(out.Rows, r.Rows...)
		for k, n := range r.Counts {
			out.Counts[k] += n
		}
	}
	sort.Strings(out.Skipped)
	sortDescRows(out.Rows)
	return out
}

func sortDescRows(rows []IfDescRow) {
	order := map[string]int{"failed": 0, "removed": 1, "set": 2, "several": 3}
	sort.SliceStable(rows, func(i, j int) bool {
		a, b := rows[i], rows[j]
		if order[a.Result] != order[b.Result] {
			return order[a.Result] < order[b.Result]
		}
		return strings.ToLower(a.Device) < strings.ToLower(b.Device)
	})
}

// IfDescStatus is the state of the descriptions on every node.
func (s *Service) IfDescStatus(ctx context.Context) IfDescView {
	_, cfg := s.ifAutoConfig()
	var v IfDescView
	reps, errs := s.fan(ctx, queryMsg{Op: "ifdesc"}, ifAutoAsk)
	v.Missing = errs
	var done, seen []*IfDescReport
	oldest := int64(0)
	for _, r := range reps {
		a := r.Auto
		if a == nil {
			continue
		}
		v.Running = v.Running || a.Busy
		if a.Report != nil {
			done = append(done, a.Report)
			if oldest == 0 || a.Report.At < oldest {
				oldest = a.Report.At
			}
		}
		if a.DescView != nil {
			seen = append(seen, a.DescView)
		}
	}
	v.Report, v.Preview = joinDescReports(done), joinDescReports(seen)
	if v.Report != nil && v.Preview != nil && v.Preview.At < v.Report.At {
		v.Preview = nil
	}
	if v.Enabled = cfg != nil && cfg.Enabled; v.Enabled {
		v.Next = max(oldest+int64(cfg.Every())*60, s.now().Unix())
	}
	return v
}

// RunIfDesc starts a run (dry: a preview) on every node, each for the devices it polls.
func (s *Service) RunIfDesc(ctx context.Context, dry bool, who string) error {
	reps, _ := s.fan(ctx, queryMsg{Op: "ifdescrun", User: who, Auto: &ifAutoMsg{Dry: dry}}, ifAutoAsk)
	for _, r := range reps {
		if r.Done {
			return nil
		}
	}
	return errors.New("it is running already")
}
