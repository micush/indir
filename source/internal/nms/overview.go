package nms

import (
	"context"
	"sort"
	"sync"
	"time"

	"indir/internal/cluster"
)

// What the Devices list and the Dashboard show of the other nodes' devices is kept here, and refreshed in the background, so a page is
// drawn from memory and a node across the WAN is never waited on for it.  While pages are open the nodes are asked every viewEvery.
// For viewKeep after the last page (or MCP call) they are still asked, every viewSlow: something that asks every five minutes found
// nothing fresh each time and waited for every node.  Only a request that finds nothing, or something older than viewExpire, waits.
const (
	viewEvery  = 8 * time.Second  // how often the nodes are asked while pages are being looked at
	viewIdle   = 3 * time.Minute  // after this long without a page asking, the nodes are asked every viewSlow
	viewSlow   = 30 * time.Second // how often they are asked then
	viewKeep   = 15 * time.Minute // after this long without a page asking, the background asks stop
	viewFresh  = 20 * time.Second // older than this when a page asks: it is given as it is, and the nodes are asked behind it
	viewExpire = 90 * time.Second // older than this: not shown (the node is asked and waited for, or shown as not answering)
	viewRetry  = time.Minute      // a node that did not answer is not waited for again for this long: the background goes on asking it
)

type peerView struct {
	snaps  []*Snapshot
	dash   []dashPart
	at     time.Time // zero: it never answered
	failed time.Time // when it last did not answer (zero: it answered since)
}

// peerAsk is one question to a node under way: who asks meanwhile waits for the same answer.
type peerAsk struct{ done chan struct{} }

// refreshPeers asks these nodes for their overview, all at once, and keeps what they say.
func (s *Service) refreshPeers(ctx context.Context, peers []cluster.ClusterPeer) {
	var wg sync.WaitGroup
	for _, p := range peers {
		if s.cl.PeerDown(p.Addr) {
			continue
		}
		wg.Add(1)
		go func(p cluster.ClusterPeer) {
			defer wg.Done()
			s.refreshPeer(ctx, p)
		}(p)
	}
	wg.Wait()
}

func (s *Service) refreshPeer(ctx context.Context, p cluster.ClusterPeer) {
	t0 := time.Now()
	s.pvMu.Lock()
	if s.pvAsk == nil {
		s.pvAsk = map[string]*peerAsk{}
	}
	if a := s.pvAsk[p.Addr]; a != nil { // it is being asked already
		s.pvMu.Unlock()
		select {
		case <-a.done:
		case <-ctx.Done():
		}
		traceCall(ctx, t0, p.Addr, "overview (already asked)", ctx.Err())
		return
	}
	a := &peerAsk{done: make(chan struct{})}
	s.pvAsk[p.Addr] = a
	s.pvMu.Unlock()
	pto := liveTimeout
	if s.peerBad(p.Addr) {
		pto = badPeerWait
	}
	// not the page's context: a page that is closed meanwhile must not take the answer away from the others that wait for it
	cctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), pto)
	defer cancel()
	if s.base != nil { // but the poller's end ends it
		defer context.AfterFunc(s.base, cancel)()
	}
	r, err := s.askOverview(cctx, p, pto)
	s.markPeer(p.Addr, err == nil)
	traceCall(ctx, t0, p.Addr, "overview", err)
	s.pvMu.Lock()
	if s.pv == nil {
		s.pv = map[string]peerView{}
	}
	if err != nil {
		v := s.pv[p.Addr]
		v.failed = time.Now()
		s.pv[p.Addr] = v
	} else {
		s.pv[p.Addr] = peerView{snaps: r.Snaps, dash: r.Dash, at: time.Now()}
	}
	delete(s.pvAsk, p.Addr)
	s.pvMu.Unlock()
	close(a.done)
}

// askOverview is the question itself (a test answers in its place).
func (s *Service) askOverview(ctx context.Context, p cluster.ClusterPeer, to time.Duration) (queryReply, error) {
	if s.askFn != nil {
		return s.askFn(ctx, p)
	}
	var r queryReply
	err := s.cl.CallRetry(ctx, p, "POST", "/cluster/nms/query", queryMsg{Op: "overview"}, &r, to)
	return r, err
}

// viewDue says whether the background asks the nodes now: idle is how long ago a page last asked, last how long ago the nodes were asked.
func viewDue(idle, last time.Duration) bool {
	switch {
	case idle < viewIdle:
		return true
	case idle < viewKeep:
		return last >= viewSlow-viewEvery/2
	}
	return false
}

// viewLoop keeps the other nodes' part fresh while someone is looking, and for a while after.
func (s *Service) viewLoop(ctx context.Context) {
	t := time.NewTicker(viewEvery)
	defer t.Stop()
	var last time.Time
	for {
		kicked := false
		select {
		case <-ctx.Done():
			return
		case <-s.viewKick: // a page was given something old: ask now
			kicked = true
		case <-t.C:
		}
		s.pvMu.Lock()
		idle := time.Since(s.viewedAt)
		s.pvMu.Unlock()
		if (kicked || viewDue(idle, time.Since(last))) && s.cl != nil && s.cl.Enabled() {
			last = time.Now()
			s.refreshPeers(ctx, s.otherPeers())
		}
	}
}

// viewPlan sorts the nodes by what a page does about each: wait for it (nothing to show, and it has not just failed), and whether any
// is to be asked behind the page's back.
func (s *Service) viewPlan(peers []cluster.ClusterPeer, now time.Time) (ask []cluster.ClusterPeer, behind bool) {
	s.pvMu.Lock()
	defer s.pvMu.Unlock()
	for _, p := range peers {
		v := s.pv[p.Addr]
		age := now.Sub(v.at)
		switch {
		case !v.at.IsZero() && age <= viewFresh:
		case !v.at.IsZero() && age <= viewExpire, !v.failed.IsZero() && now.Sub(v.failed) < viewRetry:
			behind = true
		default:
			ask = append(ask, p)
		}
	}
	return ask, behind
}

// overview is the cluster's devices: this node's own, fresh, and the other nodes' as they last said (see above).  The answers have the
// shape of fan's, one per node, with the snapshots in the light form and the Dashboard's figures.
func (s *Service) overview(ctx context.Context) ([]queryReply, []NodeError) {
	if s.fanFn != nil { // tests: the cluster is a function
		a, ea := s.fan(ctx, queryMsg{Op: "snaps"}, liveTimeout)
		b, _ := s.fan(ctx, queryMsg{Op: "dash"}, liveTimeout)
		return append(a, b...), ea
	}
	s.pvMu.Lock()
	s.viewedAt = time.Now()
	s.pvMu.Unlock()
	peers := s.otherPeers()
	ask, behind := s.viewPlan(peers, time.Now())
	if behind {
		select {
		case s.viewKick <- struct{}{}:
		default: // asked for already
		}
	}
	if len(ask) > 0 {
		s.refreshPeers(ctx, ask)
	}
	reps := []queryReply{s.answer(queryMsg{Op: "overview"})}
	var errs []NodeError
	s.pvMu.Lock()
	for _, p := range peers {
		v, ok := s.pv[p.Addr]
		switch {
		case s.cl.PeerDown(p.Addr):
			errs = append(errs, NodeError{Node: p.Addr, Error: "not reachable"})
		case !ok || v.at.IsZero() || time.Since(v.at) > viewExpire:
			errs = append(errs, NodeError{Node: p.Addr, Error: "no recent answer"})
		default:
			reps = append(reps, queryReply{Snaps: v.snaps, Dash: v.dash, node: p.Addr})
		}
	}
	s.pvMu.Unlock()
	sort.Slice(errs, func(i, j int) bool { return errs[i].Node < errs[j].Node })
	logMissing("the overview", errs)
	return reps, errs
}
