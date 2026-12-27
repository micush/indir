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
// The names in DNS are shared out among the nodes, each name to one of them (ifdns.go).  A device's descriptions are written by the
// node that polls it (ifdesc.go).  What was registered and what was written is remembered, and every node gets a copy after a run, so
// that whichever node goes on knows it.

const (
	ifAutoTick     = time.Minute
	ifAutoWarmup   = 5 * time.Minute // after a start: the devices are polled and the other nodes are heard from first
	ifAutoAsk      = 30 * time.Second
	ifAutoRowsKept = 3000
)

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
	dns      ifDNSMem
	desc     ifDescState
	dnsRun   int64         // the run in progress (0: none)
	dnsNext  *ifDNSPlan    // the run after it: this node was still at the one before when it was told
	dnsRep   bool          // a run is to be repeated soon
	dnsStart bool          // this node is starting one
	dnsView  *ifDNSRunDone // this node's part of the last preview
	dnsAgain time.Time     // when a run was last repeated because a node could not do its part
	descBusy bool
	descView *IfDescReport

	cfgFn func() (*core.IfDNSConfig, *core.IfDescConfig)                                                                               // tests
	runFn func(*core.IfDNSConfig, []core.IfDNSDev, []core.IfDNSRec, bool, bool, *core.IfDNSShare) (core.IfDNSReport, core.IfDNSResult) // tests
	prbFn func(cfg *core.IfDNSConfig, more []string, wait time.Duration) ([]string, bool)                                              // tests
	wait  time.Duration                                                                                                                // tests: how long until a run is repeated
	ptrFn func(ctx context.Context, ip string) string                                                                                  // tests
}

// ifAutoMsg is the part of a query between the nodes that is about these two.
type ifAutoMsg struct {
	Dry    bool         `json:"dry,omitempty"`
	Remove bool         `json:"remove,omitempty"`
	Node   string       `json:"node,omitempty"`
	MACs   []string     `json:"macs,omitempty"`
	DNS    *ifDNSOld    `json:"dns,omitempty"` // from a node of v419 to v423
	Desc   []*ifDescMem `json:"desc,omitempty"`
	Plan   *ifDNSPlan   `json:"plan,omitempty"`
	Digest string       `json:"digest,omitempty"`
	Names  []ifDNSName  `json:"names,omitempty"`
}

type ifAutoReply struct {
	Node     string              `json:"node"`
	Busy     bool                `json:"busy,omitempty"`
	DNS      *ifDNSOld           `json:"dns,omitempty"` // for a node of v419 to v423
	Probe    *core.IfDNSNode     `json:"probe,omitempty"`
	Devs     []ifDNSAddrs        `json:"devs,omitempty"`
	Names    []ifDNSName         `json:"names,omitempty"`
	Last     *ifDNSRunDone       `json:"last,omitempty"`
	View     *ifDNSRunDone       `json:"dns_view,omitempty"`
	Count    int                 `json:"count,omitempty"`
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
	read("ifdnsnames.json", &s.ifa.dns)
	if s.ifa.dns.Names == nil {
		s.ifa.dns.Names = map[string]*ifDNSName{}
		var old ifDNSOld // what one node kept until v423
		read("ifdns.json", &old)
		s.ifDNSOldLocked(&old)
	}
	read("ifdesc.json", &s.ifa.desc)
	if s.ifa.desc.Mem == nil {
		s.ifa.desc.Mem = map[string]*ifDescMem{}
	}
}

func (s *Service) ifAutoSaveLocked(dns bool) {
	name, v := "ifdesc.json", any(s.ifa.desc)
	if dns {
		name, v = "ifdnsnames.json", any(s.ifa.dns)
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
	// any node may start a run for all of them; each waits a little longer than the one before it in the list, so that one does
	if dns != nil && dns.Enabled && len(dns.Domains) > 0 && now-dnsAt >= int64(dns.Every())*60+int64(s.ifDNSRank())*ifDNSTurn {
		s.aside(func(ctx context.Context) {
			if err := s.beginIfDNS(ctx, ifDNSPlan{Spread: true}); err != nil {
				core.Debugf("nms: registering the interfaces in DNS: %v", err)
			}
		})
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
	case "ifdns", "ifdnsrun", "ifdnskeep", "ifdnsprobe", "ifdnsgo", "ifdnsdevs", "ifdnsmem", "ifdnsadd", "ifdnsview":
		s.answerIfDNS(m, q, a, &r)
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
