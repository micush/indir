package nms

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"sort"
	"sync"
	"time"

	"indir/device"
	"indir/internal/cluster"
	"indir/internal/core"
)

// The poller's answers on the cluster port: one route, POST /cluster/nms/query, with an op.  Each node answers from what it
// polled itself; the node that was asked (fan) merges the answers.
//
//	snap      {device}               the snapshot this node kept of the device (handover, and the device page)
//	snaps     {}                     every snapshot this node kept, without the long parts (the devices list)
//	samples   {device, from, to}     the samples this node kept of the device in the range
//	events    {device, from, to, max} the events this node found
//	ifdns…, ifdesc…, ifarp           the names in DNS and the descriptions of the interfaces (ifauto.go)
//	costs     {}                     the polling costs of the devices this node polls (replica.go)
//	dash      {}                     the Dashboard's part of every device this node keeps (dashboard.go)
//	dashpast  {from, to}             the traffic of an earlier stretch, for the Dashboard's throughput chart (dashboard.go)
//	search    {query}                what the query finds in the devices this node keeps, and its events (search.go)
type queryMsg struct {
	Op     string    `json:"op"`
	Device string    `json:"device,omitempty"`
	From   int64     `json:"from,omitempty"`
	To     int64     `json:"to,omitempty"`
	Max    int       `json:"max,omitempty"`
	MinGap int64     `json:"min_gap,omitempty"` // samples: the least time between two samples wanted (0: all)
	NoIf   bool      `json:"no_if,omitempty"`   // samples: without the interface counters
	Lean   bool      `json:"lean,omitempty"`    // snap: without what the page does not show (the interfaces' properties, the routes as the device wrote them)
	Query  string    `json:"query,omitempty"`   // search: what was typed
	Bill   string    `json:"bill,omitempty"`    // billing: one bill (empty: all of them)
	Fleet  *FleetReq `json:"fleet,omitempty"`   // fleet: the question (fleet.go)
	OID    string    `json:"oid,omitempty"`     // snmpwalk: the subtree to read
	Action string    `json:"action,omitempty"`  // portchange: shutdown or no_shutdown
	Ports  []string  `json:"ports,omitempty"`   // portchange: the ports
	Value  string    `json:"value,omitempty"`   // portchange: the description to set
	VLAN   int       `json:"vlan,omitempty"`    // portvlan: the access VLAN to set
	Devs   []string  `json:"devs,omitempty"`    // days: the devices asked about
	Day    string    `json:"day,omitempty"`     // day: which one (YYYY-MM-DD)
	User   string    `json:"user,omitempty"`    // portchange, reboot: the account that asked, for the event

	Auto *ifAutoMsg `json:"auto,omitempty"` // ifdns…, ifdesc…, ifarp: the names in DNS and the descriptions of the interfaces (ifauto.go)
}

type queryReply struct {
	Snap    *Snapshot                      `json:"snap,omitempty"`
	Snaps   []*Snapshot                    `json:"snaps,omitempty"`
	Samples []Sample                       `json:"samples,omitempty"`
	Events  []Event                        `json:"events,omitempty"`
	Costs   map[string]float64             `json:"costs,omitempty"` // costs: the seconds a poll takes, of the devices this node polls
	Done    bool                           `json:"done,omitempty"`  // recheck: this node polls the device and has queued it
	Owner   string                         `json:"owner,omitempty"` // who this node thinks polls the device (snap)
	First   int64                          `json:"first,omitempty"` // snap: when the oldest sample this node keeps of the device was taken
	Dash    []dashPart                     `json:"dash,omitempty"`  // dash: the Dashboard's figures of the devices this node keeps
	Hits    []Hit                          `json:"hits,omitempty"`  // search: what this node found (search.go)
	Fleet   []FleetDev                     `json:"fleet,omitempty"` // fleet: what this node found (fleet.go)
	Map     []MapData                      `json:"map,omitempty"`   // map: what a drawing needs of each device (netmap.go)
	Roll    map[string][]RollPoint         `json:"roll,omitempty"`  // billing: the five-minute rollups of every billed interface, by bill|interface
	Svcs    []device.Service               `json:"svcs,omitempty"`  // services: every service of the host, listed by the node that polls it
	Err     string                         `json:"err,omitempty"`   // services and snmpwalk: why it could not be done
	Text    string                         `json:"text,omitempty"`  // snmpwalk: the variables, one to a line
	Chg     *ChangeReply                   `json:"chg,omitempty"`   // portchange and reboot: what was done
	Days    map[string]map[string]dayCount `json:"days,omitempty"`  // days: the samples held, by device and day (Done: all is counted)
	Blob    []byte                         `json:"blob,omitempty"`  // day: the samples, gzipped
	Hour    bool                           `json:"hour,omitempty"`  // day: they are hourly ones
	Auto    *ifAutoReply                   `json:"auto,omitempty"`  // ifdns…, ifdesc…, ifarp (ifauto.go)
	node    string
}

// NodeError is a node that did not answer a query.
type NodeError struct {
	Node  string `json:"node"`
	Error string `json:"error"`
}

// PeerRoutes are the poller's answers on the cluster port (Cluster.SetRoutes).
func PeerRoutes() map[string]cluster.PeerHandler {
	return map[string]cluster.PeerHandler{"POST /cluster/nms/query": handleQuery, "POST /cluster/nms/replica": handleReplica}
}

func handleQuery(rw http.ResponseWriter, r *http.Request, caller cluster.ClusterPeer, body []byte) {
	var m queryMsg
	if json.Unmarshal(body, &m) != nil || m.Op == "" {
		core.JsonError(rw, http.StatusBadRequest, "bad request")
		return
	}
	if Svc == nil {
		core.JsonError(rw, http.StatusServiceUnavailable, "this node runs no poller")
		return
	}
	core.WriteJSON(rw, http.StatusOK, Svc.answer(m))
}

// lean is a snapshot for a page: the same, without what the page does not show and is most of a switch's (10 MB of a 114-interface
// switch with 2600 routes: every property the device holds for each interface, the routes as the device wrote them).  The snapshot
// it is made from is not changed.
func lean(sn *Snapshot) *Snapshot {
	cp := *sn
	cp.Packed = nil
	if len(sn.Ports) > 0 {
		cp.Ports = make([]device.Port, len(sn.Ports))
		for i, p := range sn.Ports {
			p.Properties, p.Counters.All = nil, nil
			cp.Ports[i] = p
		}
	}
	if len(sn.Routes) > 0 {
		cp.Routes = make([]device.Route, len(sn.Routes))
		for i, r := range sn.Routes {
			r.Raw = nil
			cp.Routes[i] = r
		}
	}
	return &cp
}

// light is a snapshot without its long parts, for lists.
func light(sn *Snapshot) *Snapshot {
	cp := *sn
	cp.Packed = nil
	cp.Light = true
	cp.Ports, cp.Routes, cp.Inventory, cp.Routing, cp.Neighbors, cp.Wireless, cp.L2 = nil, nil, nil, nil, nil, nil, nil
	if sn.Peers != nil {
		for _, p := range sn.Peers.Peers {
			switch {
			case p.Protocol == "bfd": // not a routing protocol: not a routing session
			case p.Up:
				cp.PeersUp++
			case !p.AdminDown && !sn.peersQuiet():
				cp.PeersDown++
			}
		}
		cp.Peers = nil
	}
	if sn.Resources != nil {
		r := *sn.Resources
		r.Details = sn.Resources.Details
		r.Details.Protocols = nil
		cp.Resources = &r
	}
	return &cp
}

// answer is this node's part of a query.
func (s *Service) answer(m queryMsg) queryReply {
	var r queryReply
	switch m.Op {
	case "snap":
		s.mu.Lock()
		st := s.devs[m.Device]
		if st != nil && st.last != nil {
			r.Snap = st.last
		}
		r.Owner = s.owner[m.Device]
		s.mu.Unlock()
		if r.Snap == nil {
			r.Snap = s.Store.LoadSnapshot(m.Device)
		}
		if m.Lean { // for the page
			r.First = s.Store.First(m.Device)
		}
		if r.Snap != nil && !m.Lean { // whole: what is packed is unpacked for the one that asks
			r.Snap = unpacked(r.Snap)
		}
		if m.Lean && r.Snap != nil {
			r.Snap = lean(r.Snap)
		}
	case "services":
		s.mu.Lock()
		mine := s.devs[m.Device] != nil && s.pollsLocked(m.Device)
		s.mu.Unlock()
		if mine {
			r.Done = true
			l, err := s.listServices(m.Device)
			if err != nil {
				r.Err = err.Error()
			}
			r.Svcs = l
		}
	case "snmpwalk":
		s.mu.Lock()
		mine := s.devs[m.Device] != nil && s.pollsLocked(m.Device)
		s.mu.Unlock()
		if mine {
			r.Done = true
			t, err := s.walkOID(m.Device, m.OID)
			if err != nil {
				r.Err = err.Error()
			}
			r.Text = t
		}
	case "portchange", "reboot":
		if s.ownsDevice(m.Device) {
			r.Done = true
			var c ChangeReply
			var err error
			if m.Op == "reboot" {
				c, err = s.rebootDevice(m.Device, m.User)
			} else {
				c, err = s.changePorts(m.Device, m.Action, m.Ports, m.Value, m.User)
			}
			if err != nil {
				r.Err = err.Error()
			}
			r.Chg = &c
		}
	case "portvlan":
		if s.ownsDevice(m.Device) {
			r.Done = true
			c, err := s.setAccessVLAN(m.Device, firstPort(m.Ports), m.VLAN, m.User)
			if err != nil {
				r.Err = err.Error()
			}
			r.Chg = &c
		}
	case "peeradmin":
		if s.ownsDevice(m.Device) {
			r.Done = true
			c, err := s.setPeerAdmin(m.Device, firstPort(m.Ports), m.Value, m.Action, m.User)
			if err != nil {
				r.Err = err.Error()
			}
			r.Chg = &c
		}
	case "recheck":
		// the node that polls the device polls it again at the next round (2 s), the slow reads too
		s.mu.Lock()
		if st := s.devs[m.Device]; st != nil && s.pollsLocked(m.Device) {
			st.nextFast, st.nextMed, st.nextSlow = time.Time{}, time.Time{}, time.Time{}
			r.Done = true
		}
		s.mu.Unlock()
	case "ifdns", "ifdnsrun", "ifdnskeep", "ifdnsprobe", "ifdnsgo", "ifdnsdevs", "ifdnsmem", "ifdnsadd", "ifdnsview", "ifdesc", "ifdescrun", "ifdescmem", "ifdesckeep", "ifarp":
		r = s.answerIfAuto(m)
	case "days": // the chart history another node looks for (refill.go)
		r.Days, r.Done = s.Store.daysOf(m.Devs)
	case "day":
		b, hour, err := s.Store.dayBlob(m.Device, m.Day)
		if err != nil {
			r.Err = err.Error()
		}
		r.Blob, r.Hour = b, hour
	case "overview": // what the Devices list and the Dashboard show of the devices this node keeps, in one answer
		r.Snaps = s.Store.LightSnapshots()
		r.Dash = s.dashCached() // never waited for: the caller gives this answer a few seconds only
	case "snaps":
		r.Snaps = s.Store.LightSnapshots()
	case "samples":
		r.Samples = cachedSamples(s.Store, m.Device, m.From, m.To, m.MinGap, m.NoIf)
	case "billing":
		r.Roll = s.answerBilling(m)
	case "events":
		r.Events = s.Store.Events(m.Device, m.From, m.To, m.Max)
	case "dash":
		r.Dash = s.dashParts()
	case "dashpast":
		r.Dash, r.Done = s.dashPast(m.From, m.To), true
	case "search":
		if q := ParseQuery(m.Query); !q.Empty() {
			r.Hits = s.searchHere(q)
		}
	case "map":
		r.Map = s.mapHere()
	case "fleet":
		if m.Fleet != nil {
			r.Fleet = s.fleetHere(*m.Fleet)
		}
	case "costs":
		s.mu.Lock()
		r.Costs = make(map[string]float64, len(s.myCost))
		for k, v := range s.myCost {
			r.Costs[k] = v
		}
		s.mu.Unlock()
	}
	return r
}

func (s *Service) otherPeers() []cluster.ClusterPeer {
	if s.cl == nil || !s.cl.Enabled() {
		return nil
	}
	return s.cl.Node.Snapshot().Peers
}

// fan asks every node (this one too) and returns the answers and the nodes that did not answer.
func (s *Service) fan(ctx context.Context, m queryMsg, to time.Duration) ([]queryReply, []NodeError) {
	if s.fanFn != nil {
		return s.fanFn(ctx, m, to)
	}
	peers := s.otherPeers()
	var mu sync.Mutex
	var wg sync.WaitGroup
	var reps []queryReply
	var errs []NodeError
	for _, p := range peers {
		wg.Add(1)
		go func(p cluster.ClusterPeer) {
			defer wg.Done()
			// a node that did not answer lately (it is rebooting, or gone) is given a couple of seconds, not the whole timeout, so a page does not
			// wait on it; the first answer clears the mark
			if s.cl.PeerDown(p.Addr) { // the cluster's own status round has just failed to reach it: do not wait at all
				mu.Lock()
				errs = append(errs, NodeError{Node: p.Addr, Error: "not reachable"})
				mu.Unlock()
				return
			}
			pto := to
			if s.peerBad(p.Addr) && pto > badPeerWait {
				pto = badPeerWait
			}
			cctx, cancel := context.WithTimeout(ctx, pto)
			defer cancel()
			var r queryReply
			t0 := time.Now()
			err := s.cl.CallRetry(cctx, p, "POST", "/cluster/nms/query", m, &r, pto)
			traceCall(ctx, t0, p.Addr, m.Op, err)
			s.markPeer(p.Addr, err == nil)
			mu.Lock()
			defer mu.Unlock()
			if err != nil {
				errs = append(errs, NodeError{Node: p.Addr, Error: err.Error()})
				return
			}
			r.node = p.Addr
			reps = append(reps, r)
		}(p)
	}
	local := s.answer(m)
	wg.Wait()
	reps = append(reps, local)
	sort.Slice(errs, func(i, j int) bool { return errs[i].Node < errs[j].Node })
	logMissing("the answers of the cluster", errs)
	return reps, errs
}

// fanSome is fan for a question one node's answer can settle: it asks every node at the same time, but once an answer that is
// enough (enough says so of what came so far) is in, the rest are given only grace to come after it, and the nodes that are
// still silent then are named in the errors.  A page must not wait twenty seconds for one slow node when the node it needs has
// already answered.
func (s *Service) fanSome(ctx context.Context, m queryMsg, to, grace time.Duration, enough func([]queryReply) bool) ([]queryReply, []NodeError) {
	if s.fanFn != nil {
		return s.fanFn(ctx, m, to)
	}
	peers := s.otherPeers()
	type res struct {
		r    queryReply
		addr string
		err  error
	}
	ch := make(chan res, len(peers))
	for _, p := range peers {
		go func(p cluster.ClusterPeer) {
			if s.cl.PeerDown(p.Addr) {
				ch <- res{addr: p.Addr, err: errors.New("not reachable")}
				return
			}
			pto := to
			if s.peerBad(p.Addr) && pto > badPeerWait {
				pto = badPeerWait
			}
			cctx, cancel := context.WithTimeout(ctx, pto)
			defer cancel()
			var r queryReply
			t0 := time.Now()
			err := s.cl.CallRetry(cctx, p, "POST", "/cluster/nms/query", m, &r, pto)
			traceCall(ctx, t0, p.Addr, m.Op, err)
			s.markPeer(p.Addr, err == nil)
			r.node = p.Addr
			ch <- res{r: r, addr: p.Addr, err: err}
		}(p)
	}
	tl := time.Now()
	reps := []queryReply{s.answer(m)}
	traceCall(ctx, tl, "this node", m.Op, nil)
	var errs []NodeError
	pending := map[string]bool{}
	for _, p := range peers {
		pending[p.Addr] = true
	}
	var timer <-chan time.Time
	for len(pending) > 0 {
		select {
		case x := <-ch:
			delete(pending, x.addr)
			if x.err != nil {
				errs = append(errs, NodeError{Node: x.addr, Error: x.err.Error()})
			} else {
				reps = append(reps, x.r)
			}
		case <-timer:
			for a := range pending {
				errs = append(errs, NodeError{Node: a, Error: "did not answer in time"})
			}
			pending = nil
		case <-ctx.Done():
			pending = nil
		}
		if timer == nil && len(pending) > 0 && enough(reps) {
			timer = time.After(grace)
		}
	}
	sort.Slice(errs, func(i, j int) bool { return errs[i].Node < errs[j].Node })
	logMissing("the answers of the cluster", errs)
	return reps, errs
}

// fetchFromPeers is the newest snapshot of a device the other nodes kept (nil when none has one).
func (s *Service) fetchFromPeers(ctx context.Context, dev string) *Snapshot {
	peers := s.otherPeers()
	if len(peers) == 0 {
		return nil
	}
	var best *Snapshot
	var mu sync.Mutex
	var wg sync.WaitGroup
	for _, p := range peers {
		wg.Add(1)
		go func(p cluster.ClusterPeer) {
			defer wg.Done()
			var r queryReply
			if s.cl.CallRetry(ctx, p, "POST", "/cluster/nms/query", queryMsg{Op: "snap", Device: dev, Lean: true}, &r, 8*time.Second) != nil || r.Snap == nil || r.Snap.Device != dev {
				return
			}
			mu.Lock()
			if best == nil || r.Snap.At > best.At {
				best = r.Snap
			}
			mu.Unlock()
		}(p)
	}
	wg.Wait()
	return best
}

// Recheck asks for a device to be polled again now, whichever node polls it; false when no node does (paused or unknown).
func (s *Service) Recheck(ctx context.Context, dev string) bool {
	reps, _ := s.fan(ctx, queryMsg{Op: "recheck", Device: dev}, 8*time.Second)
	for _, r := range reps {
		if r.Done {
			return true
		}
	}
	return false
}

// listServices opens the device and lists every service it has (Linux and Windows hosts), to choose the ones to watch from.
func (s *Service) listServices(dev string) ([]device.Service, error) {
	devs, creds, _ := s.inventory()
	for _, d := range devs {
		if d.Name != dev {
			continue
		}
		drv, err := s.open(d, creds[d.Credential])
		if err != nil {
			return nil, err
		}
		defer drv.Close(context.Background())
		sv, ok := drv.(device.Servicer)
		if !ok {
			return nil, fmt.Errorf("services of a %s device cannot be watched (Linux and Windows hosts)", d.Platform)
		}
		ctx, cancel := context.WithTimeout(context.Background(), 25*time.Second)
		defer cancel()
		return sv.AllServices(ctx)
	}
	return nil, fmt.Errorf("no device %q", dev)
}

// SNMPWalkMax is the most variables a walk of the Devices menu reads (the driver's own limit).
const SNMPWalkMax = 500

// walkOID reads a subtree of an SNMP device with the device's own login, as the poller would: the text is one "OID = value" a line.
func (s *Service) walkOID(dev, oid string) (string, error) {
	devs, creds, _ := s.inventory()
	for _, d := range devs {
		if d.Name != dev {
			continue
		}
		if d.Platform != "ios" {
			return "", fmt.Errorf("an SNMP walk is for devices of the platform SNMP (any vendor); %s is %s", dev, d.Platform)
		}
		drv, err := s.open(d, creds[d.Credential])
		if err != nil {
			return "", err
		}
		defer drv.Close(context.Background())
		ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
		defer cancel()
		return drv.Show(ctx, "show oid "+oid)
	}
	return "", fmt.Errorf("no device %q", dev)
}

// SNMPWalk reads a subtree of a device, asked of the node that polls it.
func (s *Service) SNMPWalk(ctx context.Context, dev, oid string) (string, error) {
	reps, _ := s.fan(ctx, queryMsg{Op: "snmpwalk", Device: dev, OID: oid}, 50*time.Second)
	for _, r := range reps {
		if r.Done {
			if r.Err != "" {
				return "", errors.New(r.Err)
			}
			return r.Text, nil
		}
	}
	return "", errors.New("no node polls " + dev + " now (it is paused, or not in the inventory)")
}

// ServicesOf lists the services of a device, asked of the node that polls it.
func (s *Service) ServicesOf(ctx context.Context, dev string) ([]device.Service, error) {
	reps, _ := s.fan(ctx, queryMsg{Op: "services", Device: dev}, 30*time.Second)
	for _, r := range reps {
		if r.Done {
			if r.Err != "" {
				return nil, errors.New(r.Err)
			}
			return r.Svcs, nil
		}
	}
	return nil, errors.New("no node polls " + dev + " now (it is paused, or not in the inventory)")
}

// badPeerWait is how long a node that failed to answer in the last minute is waited for.
const badPeerWait = 2 * time.Second

var peerFails = struct {
	sync.Mutex
	at map[string]time.Time
}{at: map[string]time.Time{}}

func (s *Service) peerBad(addr string) bool {
	peerFails.Lock()
	defer peerFails.Unlock()
	t, ok := peerFails.at[addr]
	return ok && time.Since(t) < time.Minute
}

func (s *Service) markPeer(addr string, ok bool) {
	peerFails.Lock()
	defer peerFails.Unlock()
	if ok {
		delete(peerFails.at, addr)
	} else {
		peerFails.at[addr] = time.Now()
	}
}

// traceCall adds the call to a node to the trace of the request being answered, if there is one.
func traceCall(ctx context.Context, t0 time.Time, addr, op string, err error) {
	tr := core.TraceFrom(ctx)
	if tr == nil {
		return
	}
	if err != nil {
		tr.Step(t0, "node %s %s: %v", addr, op, err)
		return
	}
	tr.Step(t0, "node %s %s", addr, op)
}
