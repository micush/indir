package nms

import (
	"context"
	"sort"
	"sync"
	"time"

	"indir/internal/cluster"
)

// What the Devices list and the Dashboard show of the other nodes' devices is kept here, and refreshed in the background while a page
// is open, so a page is drawn from memory and a node across the WAN is never waited on for it.  A page that finds nothing (or something
// old) for a node asks it once, there and then.
const (
	viewEvery  = 8 * time.Second  // how often the nodes are asked while pages are being looked at
	viewIdle   = 3 * time.Minute  // after this long without a page asking, the background asks stop
	viewFresh  = 20 * time.Second // older than this when a page asks: ask now, and wait for the answer
	viewExpire = 90 * time.Second // older than this: not shown (the node is shown as not answering)
)

type peerView struct {
	snaps []*Snapshot
	dash  []dashPart
	at    time.Time
}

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
			pto := liveTimeout
			if s.peerBad(p.Addr) {
				pto = badPeerWait
			}
			cctx, cancel := context.WithTimeout(ctx, pto)
			defer cancel()
			var r queryReply
			err := s.cl.CallRetry(cctx, p, "POST", "/cluster/nms/query", queryMsg{Op: "overview"}, &r, pto)
			s.markPeer(p.Addr, err == nil)
			if err != nil {
				return
			}
			s.pvMu.Lock()
			if s.pv == nil {
				s.pv = map[string]peerView{}
			}
			s.pv[p.Addr] = peerView{snaps: r.Snaps, dash: r.Dash, at: time.Now()}
			s.pvMu.Unlock()
		}(p)
	}
	wg.Wait()
}

// viewLoop keeps the other nodes' part fresh while someone is looking.
func (s *Service) viewLoop(ctx context.Context) {
	t := time.NewTicker(viewEvery)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
		s.pvMu.Lock()
		looking := time.Since(s.viewedAt) < viewIdle
		s.pvMu.Unlock()
		if looking && s.cl != nil && s.cl.Enabled() {
			s.refreshPeers(ctx, s.otherPeers())
		}
	}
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
	var ask []cluster.ClusterPeer
	s.pvMu.Lock()
	for _, p := range peers {
		if v, ok := s.pv[p.Addr]; !ok || time.Since(v.at) > viewFresh {
			ask = append(ask, p)
		}
	}
	s.pvMu.Unlock()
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
		case !ok || time.Since(v.at) > viewExpire:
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
