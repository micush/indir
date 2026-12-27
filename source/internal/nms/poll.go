package nms

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"maps"
	"net"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"indir/device"
	"indir/internal/cluster"
	"indir/internal/core"
)

// What is read, and how often.  The fast reads (interface counters, health, probes) every PollSec (settings.poll_s, 60 s by
// default); neighbors and the routing protocols every medEvery; the facts, the inventory and the routing table every
// DeviceFactsMin (6 h by default) and at once when a device is first polled or answers again.
const (
	defaultPollSec = 60
	defaultKeep    = 30
	defaultHistory = 400 // days of hourly averages: a year and a month, so "1 Year" is whole
	defaultMed     = 5 * time.Minute
	defaultSlow    = 6 * time.Hour
	roundEvery     = 2 * time.Second  // how often the poller looks at what is due
	costEvery      = 2 * time.Minute  // how often the costs the other nodes measured are fetched
	flushEvery     = 30 * time.Second // how often the copies are handed to the second nodes
	startWait      = 30 * time.Second // after a start, how long to wait for the other nodes' first answers before polling
	lateAfter      = 10 * time.Second // a poll that starts this long after it was due says so
	maxParallel    = 64               // devices polled at once by one node (a poll mostly waits on the device)
	tidyEvery      = time.Hour
)

// Service is this node's poller and store.  Svc is the one the daemon runs (nil when it runs none).
type Service struct {
	bk    bkPush // what ConfigDirectors were last told to back up (backups_push.go)
	sup   *core.Supervisor
	cl    *cluster.Cluster
	Store *Store

	mu      sync.Mutex
	devs    map[string]*devState // the devices this node polls, or polled lately
	owner   map[string]string    // the last assignment: device -> node ID
	placed  map[string]bool      // the devices the last assignment looked at (one added since has no poller yet, and is not "no poller")
	selfID  string
	started time.Time
	sem     chan struct{}
	tidying atomic.Bool
	now     func() time.Time
	open    func(device.Device, device.Credential) (device.Driver, error)              // device.Open (tests replace it)
	members func() []Member                                                            // the cluster's view (tests replace it)
	fetch   func(ctx context.Context, dev string) *Snapshot                            // the newest snapshot another node kept (handover)
	invFn   func() ([]device.Device, map[string]device.Credential, []core.GroupConfig) // tests: the inventory without a supervisor

	// the cost of polling each device: what this node measured of the devices it polls (myCost, published in steps so the
	// other nodes see the same figure), and what every node published (costs), which the assignment balances on
	myCost    map[string]float64
	costs     map[string]float64
	costsAt   time.Time
	costFetch func(ctx context.Context) map[string]float64
	// the copies: what this node polled and has still to hand to each device's second node, by node ID
	replica   map[string]string   // device -> the node that keeps the copy, of the devices this node polls
	copyOf    map[string]string   // the same for every device (what the pages show)
	extra     map[string][]string // the nodes that poll a device for a gateway the first poller is not at (ExtraPollers)
	outbox    map[string]*replBatch
	replSend  func(ctx context.Context, node string, b *replBatch) error
	lastFlush time.Time
	flushing  bool
	pvMu      sync.Mutex
	pv        map[string]peerView                                                                 // overview.go: what the other nodes last said of their devices
	pvAsk     map[string]*peerAsk                                                                 // the nodes being asked right now
	viewKick  chan struct{}                                                                       // asks the background to ask them now
	askFn     func(ctx context.Context, p cluster.ClusterPeer) (queryReply, error)                // tests: a node's overview
	viewedAt  time.Time                                                                           // when a page last asked for the overview
	fanFn     func(ctx context.Context, m queryMsg, to time.Duration) ([]queryReply, []NodeError) // tests: the cluster's answers

	histMu   sync.Mutex // who rewrites the history's files of past days: the tidying, or refill.go
	refillMu sync.Mutex
	refill   CopiesStatus
	askDay   func(ctx context.Context, p cluster.ClusterPeer, m queryMsg) (queryReply, error) // tests: another node's answer

	ifa ifAuto // the names in DNS and the descriptions of the interfaces (ifauto.go)

	cancel context.CancelFunc
	base   context.Context // ends with Stop: what a read that has its own time limit hangs from
	wg     sync.WaitGroup
	rollState
}

var Svc *Service

type devState struct {
	busy                        bool
	last                        *Snapshot
	nextFast, nextMed, nextSlow time.Time
	handoverAsked               bool
	ended                       time.Time // when the last poll of it here finished (tells why the next one is late)
	prevIf                      Sample    // the last sample that had interface counters, to work out the rates from
	rates                       map[string]IfRate
	ratesAt                     int64 // when the rates were worked out (unix); the alert rules ignore old ones
}

// NewService makes the poller; Start runs it.
func NewService(sup *core.Supervisor, cl *cluster.Cluster, stateDir string) (*Service, error) {
	st, err := NewStore(filepath.Join(stateDir, "nms"))
	if err != nil {
		return nil, err
	}
	s := &Service{sup: sup, cl: cl, Store: st, devs: map[string]*devState{}, owner: map[string]string{}, sem: make(chan struct{}, maxParallel),
		now: time.Now, open: device.Open, viewKick: make(chan struct{}, 1)}
	s.members = s.clusterMembers
	s.fetch = s.fetchFromPeers
	s.myCost, s.costs, s.replica, s.outbox = map[string]float64{}, map[string]float64{}, map[string]string{}, map[string]*replBatch{}
	s.costFetch = s.fetchCosts
	s.replSend = s.sendReplica
	return s, nil
}

// clusterMembers is the cluster's view of who may poll (this node alone when there is no cluster).
func (s *Service) clusterMembers() []Member {
	if s.cl != nil && s.cl.Enabled() {
		ms := MembersFrom(s.cl.PollMembers())
		names := map[string]string{}
		for _, p := range s.cl.View().Peers {
			names[p.NodeID] = p.Hostname
		}
		for i := range ms {
			ms[i].Name = names[ms[i].NodeID]
		}
		if len(ms) > 0 && ms[0].Name == "" {
			ms[0].Name = core.SelfHost()
		}
		return ms
	}
	return []Member{{NodeID: core.FirstNonEmpty(core.LocalNodeID(), "self"), Self: true, Up: true, Offnet: map[int]bool{}}}
}

// Start runs the poller until Stop.
func (s *Service) Start() {
	ctx, cancel := context.WithCancel(context.Background())
	s.cancel, s.base = cancel, ctx
	s.started = s.now()
	s.wg.Add(1)
	go func() { defer s.wg.Done(); s.viewLoop(ctx) }()
	s.wg.Add(1)
	go func() { defer s.wg.Done(); s.refillLoop(ctx) }()
	s.wg.Add(1)
	go func() { defer s.wg.Done(); s.ifAutoLoop(ctx) }()
	s.dashCached() // the dashboard's interface and traffic figures are worked out now, not when the page first asks (they took minutes after a start)
	s.wg.Add(1)
	go func() {
		defer s.wg.Done()
		t := time.NewTicker(roundEvery)
		defer t.Stop()
		lastTidy := time.Time{}
		for {
			s.Round(ctx)
			go s.pushBackups(ctx)
			s.rollMaybe()
			if s.now().Sub(lastTidy) >= tidyEvery && s.tidying.CompareAndSwap(false, true) {
				lastTidy = s.now()
				s.wg.Add(1) // aside: summarizing a long history the first time must not hold up the polls
				go func() {
					defer s.wg.Done()
					defer s.tidying.Store(false)
					s.tidy()
				}()
			}
			select {
			case <-ctx.Done():
				return
			case <-t.C:
			}
		}
	}()
}

// baseCtx is the context that ends with Stop (Background when the poller was not started, as in tests).
func (s *Service) baseCtx() context.Context {
	if s.base != nil {
		return s.base
	}
	return context.Background()
}

// Stop ends the poller and waits for the polls in flight.
func (s *Service) Stop() {
	if s.cancel != nil {
		s.cancel()
	}
	s.wg.Wait()
}

func (s *Service) copies() int {
	if s.sup != nil {
		if dc := s.sup.Config(); dc != nil && dc.Settings.NMSCopies == 1 {
			return 1
		}
	}
	return 2
}

// deviceEvery is a device's poll interval: its own, else the cluster's.
func deviceEvery(d device.Device, cluster time.Duration) time.Duration {
	if d.PollSec > 0 {
		return time.Duration(d.PollSec) * time.Second
	}
	return cluster
}

// timers are the two settings of the poller that are not the poll interval: how long one poll may take (0: as pollLimit works it
// out) and how often the neighbors and the routing protocols are read.
func (s *Service) timers() (timeout, medEvery time.Duration) {
	medEvery = defaultMed
	if s.sup == nil {
		return
	}
	if dc := s.sup.Config(); dc != nil {
		if n := dc.Settings.PollTimeoutSec; n > 0 {
			timeout = time.Duration(n) * time.Second
		}
		if n := dc.Settings.DeviceNeighborsMin; n > 0 {
			medEvery = time.Duration(n) * time.Minute
		}
	}
	return
}

func (s *Service) historyDays() int {
	if s.sup != nil {
		if dc := s.sup.Config(); dc != nil && dc.Settings.HistoryDays > 0 {
			return dc.Settings.HistoryDays
		}
	}
	return defaultHistory
}

func (s *Service) settings() (pollEvery, slowEvery time.Duration, keep int) {
	pollEvery, slowEvery, keep = defaultPollSec*time.Second, defaultSlow, defaultKeep
	if s.sup == nil {
		return
	}
	dc := s.sup.Config()
	if dc == nil {
		return
	}
	on := dc.Settings.DNSCache == nil || *dc.Settings.DNSCache
	device.SetNameCache(on, time.Duration(dc.Settings.DNSCacheMin)*time.Minute)
	if n := dc.Settings.PollSec; n > 0 {
		pollEvery = time.Duration(n) * time.Second
	}
	if n := dc.Settings.DeviceFactsMin; n > 0 {
		slowEvery = time.Duration(n) * time.Minute
	}
	if n := dc.Settings.KeepDays; n > 0 {
		keep = n
	}
	return
}

func (s *Service) tidy() {
	_, _, keep := s.settings()
	inv := map[string]bool{}
	if s.sup != nil {
		if dc := s.sup.Config(); dc != nil {
			for _, d := range dc.Settings.Devices {
				inv[d.Name] = true
			}
		}
	}
	s.histMu.Lock() // refill.go puts days in place
	defer s.histMu.Unlock()
	// first, so that a day past full detail has its hours before Tidy removes it
	if err := s.Store.Summarize(); err != nil {
		core.Warnf("nms: summarizing the history: %v", err)
	}
	if err := s.Store.Tidy(keep, s.historyDays(), inv); err != nil {
		core.Warnf("nms: tidying the store: %v", err)
	}
}

// inventory is the devices, the logins and the gateways as this node uses them.
func (s *Service) inventory() ([]device.Device, map[string]device.Credential, []core.GroupConfig) {
	if s.invFn != nil {
		return s.invFn()
	}
	if s.sup == nil {
		return nil, nil, nil
	}
	dc := s.sup.Config()
	if dc == nil {
		return nil, nil, nil
	}
	creds := map[string]device.Credential{}
	for _, c := range dc.Settings.DeviceCredentials {
		creds[c.Name] = c
	}
	return dc.EffectiveDevices(), creds, dc.Groups
}

// Round looks at every device once: works out who polls it, and starts the polls of this node's devices that are due.
func (s *Service) Round(ctx context.Context) {
	devs, creds, groups := s.inventory()
	ms := s.members()
	if len(ms) == 0 {
		return
	}
	if s.now().Sub(s.started) < startWait {
		for _, m := range ms[1:] {
			if !m.Up && m.Checking {
				return // a node not heard from yet may be polling its share: wait for its answer rather than poll everything once
			}
		}
	}
	now := s.now()
	if s.costFetch != nil && now.Sub(s.costsAt) >= costEvery {
		s.costsAt = now
		cctx, cancel := context.WithTimeout(ctx, 10*time.Second)
		got := s.costFetch(cctx)
		cancel()
		s.mu.Lock()
		s.costs = got
		s.mu.Unlock()
	}
	s.mu.Lock()
	costs := s.costs
	s.mu.Unlock()
	assign := AssignBalanced(devs, groups, ms, costs)
	pollEvery, slowEvery, _ := s.settings()
	replica, copyOf := map[string]string{}, map[string]string{}
	if s.copies() > 1 {
		for name, owner := range assign {
			if r := ReplicaOf(name, owner, groups, ms); r != "" {
				copyOf[name] = r
				if owner == ms[0].NodeID {
					replica[name] = r
				}
			}
		}
	}
	s.mu.Lock()
	s.selfID = ms[0].NodeID
	s.owner = assign
	s.placed = make(map[string]bool, len(devs))
	for _, d := range devs {
		s.placed[d.Name] = true
	}
	s.replica, s.copyOf = replica, copyOf
	extra := ExtraPollers(devs, groups, ms, assign)
	s.extra = extra
	polls := func(name string) bool { return assign[name] == s.selfID || core.ContainsStr(extra[name], s.selfID) }
	for name := range s.myCost {
		if !polls(name) {
			delete(s.myCost, name) // the cost of a device is published by the node that polls it
		}
	}
	var due []device.Device
	dueAt := map[string]time.Time{}
	for _, d := range devs {
		if !polls(d.Name) {
			if st := s.devs[d.Name]; st != nil && !st.busy {
				delete(s.devs, d.Name) // another node polls it now; what was kept stays on disk for the queries
			}
			continue
		}
		st := s.devs[d.Name]
		if st == nil {
			st = &devState{}
			s.devs[d.Name] = st
		}
		if st.busy || now.Before(st.nextFast) {
			continue
		}
		st.busy = true
		due = append(due, d)
		dueAt[d.Name] = st.nextFast
	}
	for name, st := range s.devs { // gone from the inventory
		if _, ok := assign[name]; !ok && !st.busy {
			delete(s.devs, name)
		}
	}
	s.mu.Unlock()
	if now.Sub(s.lastFlush) >= flushEvery {
		s.lastFlush = now
		s.flushReplicas(ctx)
	}
	// the longest overdue first (never polled, or asked for again, before all): with more due than there are slots, a device that
	// had to wait goes ahead of the ones polled since, whatever its name
	slices.SortFunc(due, func(a, b device.Device) int {
		return cmp.Or(dueAt[a.Name].Compare(dueAt[b.Name]), cmp.Compare(a.Name, b.Name))
	})
	for i, d := range due {
		// no free slot: the rest wait for the next round (2 s) rather than hold up this one, which also works out who polls what
		select {
		case s.sem <- struct{}{}:
		default:
			for _, r := range due[i:] {
				s.release(r.Name)
			}
			return
		}
		s.wg.Add(1)
		go func(d device.Device) {
			defer s.wg.Done()
			defer func() { <-s.sem }()
			s.pollOne(ctx, d, creds[d.Credential], deviceEvery(d, pollEvery), slowEvery)
		}(d)
	}
}

func (s *Service) release(name string) {
	s.mu.Lock()
	if st := s.devs[name]; st != nil {
		st.busy = false
	}
	s.mu.Unlock()
}

// pollOne polls one device: the reads that are due, in one session, then the sample, the events and the snapshot.
func (s *Service) pollOne(ctx context.Context, d device.Device, c device.Credential, pollEvery, slowEvery time.Duration) {
	s.mu.Lock()
	st := s.devs[d.Name]
	if st == nil {
		st = &devState{}
		s.devs[d.Name] = st
	}
	last, self := st.last, s.selfID
	nextMed, nextSlow, dueAt, ended := st.nextMed, st.nextSlow, st.nextFast, st.ended
	askHandover := last == nil && !st.handoverAsked
	st.handoverAsked = true
	s.mu.Unlock()
	if last == nil {
		last = s.Store.LoadSnapshotLean(d.Name) // (the first poll reads everything again)
		// a snapshot another node kept more lately (the device was polled there before it came here): the changes since are
		// found against it, so a handover reports no interface or neighbor as new
		if askHandover && s.fetch != nil {
			fctx, cancel := context.WithTimeout(ctx, 10*time.Second)
			if o := s.fetch(fctx, d.Name); o != nil && (last == nil || o.At > last.At) {
				last = o
			}
			cancel()
		}
	}
	now := s.now()
	nu := &Snapshot{Device: d.Name, Node: self, At: now.Unix()}
	if last != nil { // carry what is not read this round
		cp := *last
		nu = &cp
		nu.Node, nu.At, nu.Errors, nu.Detail = self, now.Unix(), nil, ""
		nu.Unsupported = maps.Clone(nu.Unsupported) // the snapshot before may be on its way to the second node or a page
	}
	slow := last == nil || last.Status == "bad" || nextSlow.IsZero() || !now.Before(nextSlow) || nu.FactsAt == 0
	med := slow || !now.Before(nextMed)
	var lastMS int64
	if last != nil {
		lastMS = last.DurationMS
	}
	timeout, medEvery := s.timers()
	if d.PollTimeoutSec > 0 {
		timeout = time.Duration(d.PollTimeoutSec) * time.Second
	}
	to := pollLimit(pollEvery, slow, lastMS, timeout)
	pctx, cancel := context.WithTimeout(ctx, to)
	t0 := time.Now()
	asked, failed := s.read(pctx, d, c, nu, med, slow)
	cancel()
	if ctx.Err() != nil {
		// the poller is stopping (a restart, an update): what this poll read was cut off by that, not by the device, so it is
		// neither kept nor compared; the next poll after the start reads the device afresh
		s.release(d.Name)
		return
	}
	nu.DurationMS = time.Since(t0).Milliseconds()
	nu.IP, nu.IPOld = device.NameState(d.Address)
	nu.LateS, nu.LateOwn = 0, false
	if !dueAt.IsZero() && now.Sub(dueAt) >= lateAfter {
		nu.LateS = int64(now.Sub(dueAt) / time.Second)
		// its own last poll was still running when this one was due, and this one then started at once; otherwise it waited for a
		// free slot: the node has more to poll than it keeps up with
		nu.LateOwn = ended.After(dueAt) && now.Sub(ended) < lateAfter
	}
	_, portsBad := nu.Errors["ports"]
	_, factsBad := nu.Errors["facts"]
	_, pingBad := nu.Errors["ping"]
	if _, ok := nu.Errors["dns"]; ok {
		pingBad = true
	}
	if _, ok := nu.Errors["http"]; ok {
		pingBad = true
	}
	switch {
	case d.Platform == "tcp": // all its ports answer, some do, or none
		if nu.Status, nu.Detail = device.PortStatus(nu.PortChecks); nu.Status == "ok" {
			nu.Detail = ""
		}
	case pingBad: // a ping device that does not answer, or a DNS or HTTP check that fails, is down
		nu.Status = "bad"
		nu.Detail = firstError(nu.Errors)
	case asked > 0 && failed == asked, portsBad && (factsBad || !slow): // nothing answered, or the interfaces (and on a slow poll the facts) did not: a driver may answer its other reads from nothing
		nu.Status = "bad"
		nu.Detail = firstError(nu.Errors)
	case failed > 0:
		nu.Status = "warn"
		nu.Detail = fmt.Sprintf("%d of %d reads failed: %s", failed, asked, firstError(nu.Errors))
	default:
		nu.Status = "ok"
	}
	if down := servicesDown(nu); down != "" && nu.Status != "bad" { // a watched service that is not running: the device is amber
		nu.Status = "warn"
		if nu.Detail == "" {
			nu.Detail = down
		} else {
			nu.Detail += "; " + down
		}
	}
	if nu.Status == "bad" {
		device.RecheckName(d.Address) // it may have moved
	}
	smp := SampleOf(nu)
	if nu.Status == "bad" { // what a device that does not answer "read" is not kept, only that the poll failed
		smp = Sample{T: nu.At, Node: nu.Node}
		if d.Platform == "tcp" { // except the ports, which are all there is: their history shows the outage
			smp.Port = SampleOf(nu).Port
		}
	}
	smp.Poll = pollOf(nu)
	if err := s.Store.Append(d.Name, smp); err != nil {
		core.Warnf("nms: %s: keeping a sample: %v", d.Name, err)
	}
	for _, m := range readNoteChanges(last, nu) {
		core.Infof("nms: %s: %s", d.Name, m)
	}
	evs := Changes(last, nu)
	if len(evs) > 0 {
		if err := s.Store.AddEvents(evs); err != nil {
			core.Warnf("nms: %s: keeping events: %v", d.Name, err)
		}
		for _, e := range evs {
			if e.Severity == "bad" || e.Severity == "warn" {
				core.Warnf("nms: %s: %s", d.Name, e.Text)
			}
		}
	}
	nu = packed(nu) // the properties of the interfaces and the routes as the device wrote them: gzipped, in memory, in the file and in the copy
	if err := s.Store.SaveSnapshot(nu); err != nil {
		core.Warnf("nms: %s: keeping the snapshot: %v", d.Name, err)
	}
	var rates map[string]IfRate // what the interfaces moved since the poll before, for the alert rules (errors and use)
	if len(smp.If) > 0 {
		if st.prevIf.T > 0 && smp.T > st.prevIf.T {
			rates = ratesBetween(st.prevIf, smp, s.LinkRatesOf(d.Name))
		}
		st.prevIf = smp
	}
	s.mu.Lock()
	if nu.Status == "bad" {
		st.rates, st.ratesAt = nil, 0
	} else if rates != nil {
		st.rates, st.ratesAt = rates, smp.T
	}
	if !slow && !med && nu.Status != "bad" { // the cost of the reads every round, not of the rarer long ones
		s.myCost[d.Name] = nextCost(s.myCost[d.Name], float64(nu.DurationMS)/1000)
	}
	if r := s.replica[d.Name]; r != "" {
		keep := smp
		s.queueReplica(r, d.Name, &keep, evs, nu)
	}
	st.last, st.busy, st.ended = nu, false, s.now()
	st.nextFast = nextDue(dueAt, now, pollEvery)
	if med {
		st.nextMed = now.Add(medEvery)
	}
	if slow && nu.Status != "bad" {
		st.nextSlow = now.Add(slowEvery)
	}
	s.mu.Unlock()
}

// nextDue is when a device is polled next: one interval after the time this poll was due, so that the polls keep their rhythm.  Taken
// from the moment the poll started, as it was, every poll came up to two seconds later than the interval (the poller looks at what
// is due every two seconds): the samples drifted from the chart's grid of one slot to an interval, and every half hour or so a slot
// was empty, the same one for every device.  A poll that was far behind (a device that was down, a recheck, a first poll) starts
// the rhythm again from now.
func nextDue(dueAt, now time.Time, every time.Duration) time.Time {
	if !dueAt.IsZero() && now.Sub(dueAt) >= 0 && now.Sub(dueAt) < every/4 {
		return dueAt.Add(every)
	}
	return now.Add(every)
}

// pollLimit is how long one poll of a device may take: 80% of the interval (at least 20 s), 90 s at least for a slow poll (the
// facts, the routes and the inventory).  A device that is slow but well gets twice what its last poll took (lastMS), up to what a
// slow poll gets: otherwise one that needs a little more than the fast limit fails, its next poll is a slow one (it is down) and
// passes, and it flaps down and up every other round.  The polls of a device never overlap, so a longer limit only delays its next.
//
// A limit that was set (explicit, from the settings or the device) is the limit of a fast poll as it stands; a slow poll gets 90 s
// at least, or the explicit limit if that is longer, and a slow device still gets twice its last poll up to what a slow poll gets.
func pollLimit(every time.Duration, slow bool, lastMS int64, explicit time.Duration) time.Duration {
	to := every * 8 / 10
	if to < 20*time.Second {
		to = 20 * time.Second
	}
	if explicit > 0 {
		to = explicit
	}
	if slow && to < 90*time.Second {
		to = 90 * time.Second
	}
	if need := 2 * time.Duration(lastMS) * time.Millisecond; need > to {
		to = min(need, max(to, 90*time.Second))
	}
	return to
}

func firstError(m map[string]string) string {
	for _, k := range []string{"login", "ping", "dns", "http", "ports", "interfaces", "resources", "sla", "members", "neighbors", "peers", "routing", "wireless", "services", "facts", "inventory", "routes"} {
		if e, ok := m[k]; ok {
			return k + ": " + strings.TrimPrefix(e, k+": ") // a driver that names the read itself is not named twice ("resources: resources: …")
		}
	}
	return ""
}

// checkPorts tries a connection to each port the device is to be tested on (all at once, a few seconds each) and keeps what
// happened.  Not a read: a closed port says something about the device, it does not make the poll fail.
func (s *Service) checkPorts(ctx context.Context, d device.Device, nu *Snapshot) {
	if len(d.PortChecks) == 0 || d.Address == "" {
		nu.PortChecks, nu.PortChecksAt = nil, 0
		return
	}
	res := make([]device.PortResult, len(d.PortChecks))
	var wg sync.WaitGroup
	for i, pc := range d.PortChecks {
		wg.Add(1)
		go func() {
			defer wg.Done()
			res[i] = tryPort(ctx, d.Address, pc)
		}()
	}
	wg.Wait()
	if ctx.Err() != nil {
		return // cut off by the poller stopping: keep what was known
	}
	nu.PortChecks, nu.PortChecksAt = res, nu.At
}

func tryPort(ctx context.Context, addr string, pc device.PortCheck) device.PortResult {
	r := device.PortResult{Proto: pc.Proto, Port: pc.Port}
	cctx, cancel := context.WithTimeout(ctx, 4*time.Second)
	defer cancel()
	t0 := time.Now()
	conn, err := device.DialName(cctx, &net.Dialer{}, "tcp", net.JoinHostPort(addr, strconv.Itoa(pc.Port)))
	if err != nil {
		r.State = "timeout"
		if strings.Contains(err.Error(), "refused") {
			r.State = "closed"
		}
		msg := err.Error()
		if i := strings.LastIndex(msg, ": "); i >= 0 && r.State != "timeout" {
			msg = msg[i+2:]
		}
		if r.State == "timeout" {
			msg = "no answer"
			if !errors.Is(cctx.Err(), context.DeadlineExceeded) {
				msg = err.Error()
			}
		}
		r.Error = msg
		return r
	}
	conn.Close()
	ms := float64(time.Since(t0).Microseconds()) / 1000
	r.State, r.RTTms = "open", &ms
	return r
}

// read runs the reads that are due on one device and puts the answers into nu.  It returns how many reads it asked and how many
// failed (a read the platform has no driver for is neither).
func (s *Service) read(ctx context.Context, d device.Device, c device.Credential, nu *Snapshot, med, slow bool) (asked, failed int) {
	now := nu.At
	limit := ""
	if dl, ok := ctx.Deadline(); ok {
		limit = fmt.Sprintf("%.0f s", time.Until(dl).Seconds())
	}
	fail := func(what string, err error) {
		if nu.Errors == nil {
			nu.Errors = map[string]string{}
		}
		msg := err.Error()
		if errors.Is(err, context.DeadlineExceeded) || strings.HasSuffix(msg, "context deadline exceeded") {
			// say what ran out: the poll's time, not something inside the device
			msg = strings.Replace(msg, "context deadline exceeded", "no answer within the poll's time limit ("+limit+")", 1)
		}
		nu.Errors[what] = msg
		failed++
	}
	unsupported := func(what string, err error) bool {
		if errors.Is(err, device.ErrUnsupported) {
			if nu.Unsupported == nil {
				nu.Unsupported = map[string]bool{}
			}
			nu.Unsupported[what] = true
			return true
		}
		return false
	}
	ctx, ct := device.WithCallTimes(ctx) // what each request to the device takes, for the reads that are slow
	start0, stop := readTimer(nu)
	start := func(what string) { ct.Mark(what); start0(what) }
	defer func() { stop(); noteCalls(nu, ct) }()
	if len(d.PortChecks) > 0 {
		start("port checks")
	}
	nu.PortsOnly = d.Platform == "tcp"
	s.checkPorts(ctx, d, nu) // before the login: a port is tested whether or not the device lets the poller in
	if d.Platform == "tcp" { // the ports are the whole device: nothing to log in to or read
		return
	}
	start("login")
	drv, err := s.open(d, c)
	if err != nil {
		asked++
		fail("login", err)
		return
	}
	defer drv.Close(context.Background())
	// the fast reads
	if r, ok := drv.(device.Reacher); ok { // ping: whether it answers is all there is
		asked++
		start("ping")
		rtt, err := r.Reach(ctx)
		what, kind, target := "ping", "icmp echo", d.Address
		if p, ok := drv.(interface{ ProbeAs() (string, string) }); ok { // a DNS or an HTTP check
			kind, target = p.ProbeAs()
			what = d.Platform
		}
		if err != nil {
			fail(what, err)
			if rtt <= 0 {
				return
			}
		}
		// the round trip is kept as a probe with the ID ping, so the device page has a latency graph (Latency tab)
		ms := float64(rtt.Microseconds()) / 1000
		loss, state := 0.0, "ok"
		if err != nil {
			state = "wrong answer"
		}
		nu.Probes, nu.ProbesAt = []device.Probe{{ID: "ping", Source: what, Tag: what, Type: kind, Target: target, State: state, RTTms: &ms, LossPct: &loss}}, now
		return
	}
	if p, ok := drv.(device.Porter); ok && !nu.Unsupported["ports"] {
		asked++
		start("ports")
		if ports, err := p.Ports(ctx); err != nil {
			if !unsupported("ports", err) {
				fail("ports", err)
			} else {
				asked--
			}
		} else if len(ports) == 0 && len(nu.Ports) > 0 {
			fail("ports", errors.New("the device answered with no interfaces; the last list is kept"))
		} else {
			nu.Ports, nu.PortsAt = ports, now
		}
	} else if !nu.Unsupported["interfaces"] { // a collector (flowdir, logdir) has no interfaces: not a failed read
		asked++
		start("interfaces")
		if ifs, err := drv.Interfaces(ctx); err != nil {
			if unsupported("interfaces", err) {
				asked--
			} else {
				fail("interfaces", err)
			}
		} else {
			ports := make([]device.Port, len(ifs))
			for i, x := range ifs {
				ports[i] = device.Port{Interface: x}
			}
			if len(ports) == 0 && len(nu.Ports) > 0 {
				fail("interfaces", errors.New("the device answered with no interfaces; the last list is kept"))
			} else {
				nu.Ports, nu.PortsAt = ports, now
			}
		}
	}
	if ctx.Err() != nil {
		return
	}
	wasStandby, wasHA, oldAvg, oldAvgAt := nu.standby(), "", 0.0, int64(0)
	if nu.Resources != nil {
		wasHA = nu.Resources.HA
		if nu.Resources.CPU != nil {
			oldAvg = nu.Resources.CPU.Avg
			if oldAvg == 0 {
				oldAvg = nu.Resources.CPU.Now
			}
			oldAvgAt = nu.ResAt
		}
	}
	if r, ok := drv.(device.Resourcer); ok && !nu.Unsupported["resources"] {
		asked++
		start("resources")
		if res, err := r.Resources(ctx); err != nil {
			if unsupported("resources", err) {
				asked--
			} else {
				fail("resources", err)
			}
		} else {
			nu.Resources, nu.ResAt = &res, now
			smoothCPU(res.CPU, oldAvg, oldAvgAt, now)
		}
	}
	haChanged := wasHA != "" && nu.Resources != nil && nu.Resources.HA != wasHA
	if wasStandby && !nu.standby() {
		nu.TookOver = nu.At
	}
	if !nu.standby() && nu.peersQuiet() {
		med = true // just taken over: the sessions are read again now, not in five minutes
	}
	if p, ok := drv.(device.SLAer); ok && !nu.Unsupported["sla"] {
		asked++
		start("sla")
		if ps, err := p.SLA(ctx); err != nil {
			if unsupported("sla", err) {
				asked--
			} else {
				fail("sla", err)
			}
		} else {
			nu.Probes, nu.ProbesAt = ps, now
		}
	}
	if ms, ok := drv.(device.MemberStater); ok && !nu.Unsupported["members"] {
		asked++
		start("members")
		if l, err := ms.MemberStates(ctx); err != nil {
			if unsupported("members", err) {
				asked--
			} else {
				fail("members", err)
			}
		} else {
			nu.Members, nu.MembersAt = l, now
		}
	}
	if sv, ok := drv.(device.Servicer); ok { // the services the device's option "services" names (Linux, Windows)
		if names := device.WatchedServices(d); len(names) > 0 {
			asked++
			start("services")
			if l, err := sv.Services(ctx, names); err != nil {
				fail("services", err)
			} else {
				nu.Services, nu.ServicesAt = l, now
			}
		} else {
			nu.Services, nu.ServicesAt = nil, 0
		}
	}
	_, live := drv.(device.LiveInventory) // and an HA pair's members are read again when the unit changes state
	if inv, ok := drv.(device.Inventorier); ok && !slow && (live || haChanged) && !nu.Unsupported["inventory"] {
		asked++
		start("inventory")
		if cs, err := inv.Inventory(ctx); err != nil {
			fail("inventory", err)
		} else {
			nu.Inventory, nu.InventoryAt = cs, now
		}
	}
	if !med || ctx.Err() != nil {
		return
	}
	asked++
	start("neighbors")
	if ns, err := drv.Neighbors(ctx); err != nil {
		if unsupported("neighbors", err) {
			asked--
		} else {
			fail("neighbors", err)
		}
	} else {
		nu.Neighbors, nu.NeighAt = ns, now
	}
	if r, ok := drv.(device.Router); ok && !nu.Unsupported["routing"] {
		asked++
		start("routing")
		rt, err := r.Routing(ctx)
		var late *device.LateError // some parts got no answer in time: the read counts as failed, the others are kept
		if errors.As(err, &late) {
			fail("routing", err)
			err = nil
		}
		if err != nil {
			if unsupported("routing", err) {
				asked--
			} else {
				fail("routing", err)
			}
		} else {
			nu.Routing, nu.RoutingAt = &rt, now
			// a driver whose routing answer holds its neighbors gives them from it: the device is not asked twice
			if pd, ok := drv.(device.PeerDeriver); ok {
				rep := pd.PeersFrom(rt)
				placePeers(&rep, nu.Ports)
				if late != nil {
					keepLatePeers(&rep, nu.Peers, late.Parts)
				}
				nu.Peers, nu.PeersAt = &rep, now
			}
		}
	}
	if w, ok := drv.(device.Wirelesser); ok && !nu.Unsupported["wireless"] {
		asked++
		start("wireless")
		if wl, err := w.Wireless(ctx); err != nil {
			if unsupported("wireless", err) {
				asked--
			} else {
				fail("wireless", err)
			}
		} else {
			nu.Wireless, nu.WirelessAt = &wl, now
		}
	}
	// The MAC, ARP and VLAN tables come with the medium polls.  A failed read is shown on the tab but does not make the device
	// amber: a switch that will not hand over its bridge table is still answering.
	// "l2_nodriver" is worked out afresh at every poll (a driver gains the read in a new release); "l2" is the device's own answer
	// that it has no such MIBs, asked again after six hours.
	if l, ok := drv.(device.L2er); !ok {
		if nu.Unsupported == nil {
			nu.Unsupported = map[string]bool{}
		}
		nu.Unsupported["l2_nodriver"] = true
	} else {
		delete(nu.Unsupported, "l2_nodriver")
		if nu.Unsupported["l2"] && nu.At-nu.L2Tried > 6*3600 {
			delete(nu.Unsupported, "l2")
		}
		if !nu.Unsupported["l2"] && ctx.Err() == nil {
			start("l2")
			lctx, lcancel := context.WithTimeout(s.baseCtx(), 2*time.Minute)
			t, err := l.L2(lctx)
			lcancel()
			switch {
			case err == nil:
				nu.L2, nu.L2At, nu.L2Err = keepL2(t), now, ""
			case errors.Is(err, device.ErrUnsupported):
				if nu.Unsupported == nil {
					nu.Unsupported = map[string]bool{}
				}
				nu.Unsupported["l2"], nu.L2Tried = true, nu.At
			default:
				nu.L2Err = strings.TrimPrefix(err.Error(), "l2: ")
			}
		}
	}
	if _, derived := drv.(device.PeerDeriver); derived && !nu.Unsupported["routing"] {
		// taken above from the routing protocols' answer (kept from the last poll when that read failed)
	} else if pl, ok := drv.(device.PeerLister); ok && !nu.Unsupported["peers"] {
		asked++
		start("peers")
		if rep, err := pl.RoutingPeers(ctx); err != nil {
			if unsupported("peers", err) {
				asked--
			} else {
				fail("peers", err)
			}
		} else {
			placePeers(&rep, nu.Ports)
			nu.Peers, nu.PeersAt = &rep, now
		}
	}
	// The routes are read with the slow polls, and again with each medium poll (every few minutes) while they have never been read or
	// the last read failed: a failure must not leave the table empty for the six hours to the next slow poll.
	retryRoutes := med && (nu.RoutesAt == 0 || nu.RoutesErr != "" || nu.RoutesMore)
	if (!slow && !retryRoutes) || ctx.Err() != nil {
		return
	}
	if slow {
		asked++
		start("facts")
		if f, err := drv.Facts(ctx); err != nil {
			fail("facts", err)
		} else {
			nu.Facts, nu.FactsAt = &f, now
		}
		if inv, ok := drv.(device.Inventorier); ok && !nu.Unsupported["inventory"] {
			asked++
			start("inventory")
			if cs, err := inv.Inventory(ctx); err != nil {
				if unsupported("inventory", err) {
					asked--
				} else {
					fail("inventory", err)
				}
			} else {
				nu.Inventory, nu.InventoryAt = cs, now
			}
		}
	}
	if r, ok := drv.(device.Router); ok && !nu.Unsupported["routes"] {
		asked++
		// the table has its own time (a large one takes a minute or more to read), not what the facts and the inventory left of the poll's
		rctx, rcancel := context.WithTimeout(s.baseCtx(), 3*time.Minute)
		start("routes")
		rs, err := r.Routes(rctx)
		rcancel()
		if err != nil {
			if unsupported("routes", err) {
				asked--
			} else {
				fail("routes", err)
				nu.RoutesErr = strings.TrimPrefix(err.Error(), "routes: ")
			}
		} else {
			nu.RouteCount = len(rs)
			if len(rs) > maxRoutesKept {
				rs = rs[:maxRoutesKept]
			}
			nu.Routes, nu.RoutesAt, nu.RoutesErr = rs, now, ""
			if ri, ok := drv.(interface{ RoutesIncomplete() bool }); ok {
				nu.RoutesMore = ri.RoutesIncomplete()
			}
		}
	}
	return
}

// keepL2 trims the MAC and ARP tables to what a snapshot keeps (the counts stay those of the whole tables).
func keepL2(t device.L2) *device.L2 {
	if t.MACCount == 0 {
		t.MACCount = len(t.MACs)
	}
	if t.ARPCount == 0 {
		t.ARPCount = len(t.ARP)
	}
	if len(t.MACs) > maxL2Kept {
		t.MACs = t.MACs[:maxL2Kept]
	}
	if len(t.ARP) > maxL2Kept {
		t.ARP = t.ARP[:maxL2Kept]
	}
	return &t
}

// Owner says which node polls a device now ("" when none), and whether that is this node.
// CopyOn is the node that keeps the copy of what is polled of a device ("" when none does).
func (s *Service) CopyOn(dev string) string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.copyOf[dev]
}

// pollsLocked says that this node polls the device (as the owner, or for a gateway of its own); s.mu is held.
func (s *Service) pollsLocked(dev string) bool {
	return s.owner[dev] == s.selfID || core.ContainsStr(s.extra[dev], s.selfID)
}

func (s *Service) Owner(dev string) (node string, here bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.owner[dev], s.owner[dev] != "" && s.owner[dev] == s.selfID
}

// placePeers names the interface of a neighbor the MIB gives no interface for (OSPFv2, BGP on a connected subnet): the port
// whose address's subnet holds the neighbor's address.
func placePeers(rep *device.PeerReport, ports []device.Port) {
	type sub struct {
		n    *net.IPNet
		name string
	}
	var subs []sub
	for _, p := range ports {
		for _, a := range p.Addresses {
			if _, n, err := net.ParseCIDR(a); err == nil {
				if ones, bits := n.Mask.Size(); ones < bits { // a host route says nothing about a neighbor
					subs = append(subs, sub{n, p.Name})
				}
			}
		}
	}
	for i := range rep.Peers {
		p := &rep.Peers[i]
		if p.Interface != "" {
			continue
		}
		ip := net.ParseIP(p.Address)
		if ip == nil {
			continue
		}
		best := -1
		for _, s := range subs {
			if ones, _ := s.n.Mask.Size(); s.n.Contains(ip) && ones > best {
				best, p.Interface = ones, s.name
			}
		}
	}
}

// servicesDown says which of the watched services are not running ("service not running: nginx, sshd"), or "" when all run.
func servicesDown(sn *Snapshot) string {
	var l []string
	for _, v := range sn.Services {
		if !v.Up {
			l = append(l, v.Name)
		}
	}
	if len(l) == 0 {
		return ""
	}
	if len(l) == 1 {
		return "service not running: " + l[0]
	}
	return "services not running: " + strings.Join(l, ", ")
}

// keepLatePeers puts into a new report the peers last known of the protocols whose read got no answer in time.
func keepLatePeers(rep *device.PeerReport, old *device.PeerReport, late []device.LatePart) {
	if old == nil {
		return
	}
	vrf := func(v string) string {
		if strings.EqualFold(v, "default") || strings.EqualFold(v, "global") {
			return ""
		}
		return v
	}
	have := map[string]bool{}
	for _, p := range rep.Peers {
		have[p.Key()] = true
	}
	for _, p := range old.Peers {
		if !have[p.Key()] && slices.ContainsFunc(late, func(l device.LatePart) bool { return l.Protocol == p.Protocol && vrf(l.VRF) == vrf(p.VRF) }) {
			rep.Peers = append(rep.Peers, p)
		}
	}
}
