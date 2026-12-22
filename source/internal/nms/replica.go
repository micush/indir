package nms

// The copy of what a node polls, kept on a second node of the device's site (settings.nms_copies, 2 by default), and the polling
// costs the nodes publish to each other.
//
// Every flushEvery the node that polls a device hands its new samples, its events and its latest snapshot to the device's second
// node (ReplicaOf: the node that would poll it if this one went away), POST /cluster/nms/replica.  The second node keeps them as
// if it had polled them; the queries already merge every node's samples (two equal times count once) and now drop equal events,
// so the copy is never counted twice.  A second node that does not answer gets the batch with the next flush; past maxQueued
// samples a device's oldest are dropped (the copy is a safety net, not a queue that grows without end).

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"math"
	"net/http"
	"sort"
	"sync"
	"time"

	"indir/internal/cluster"
	"indir/internal/core"
)

const (
	maxQueued       = 240 // samples a device keeps waiting for its second node (4 hours at 60 s)
	maxQueuedEvents = 2000
	costStep        = 0.25 // seconds: the smallest cost step; costs are published in powers of two of it

	replMaxBytes = cluster.MaxPeerBody * 3 / 4 // one message of copies; what is more goes in further messages
)

// replBatch is what one node hands another: samples and the latest snapshot by device, and events.
type replBatch struct {
	From    string               `json:"from"`
	Samples map[string][]Sample  `json:"samples,omitempty"`
	Snaps   map[string]*Snapshot `json:"snaps,omitempty"`
	Events  []Event              `json:"events,omitempty"`

	enc *replEnc // what was encoded to measure it: sent as it is (MarshalJSON), not encoded a second time
}

// replEnc is a message's content already encoded, in the pieces it was measured in.
type replEnc struct {
	samples map[string][][]byte // each piece a JSON list
	snaps   map[string][]byte
	events  [][]byte // each piece a JSON list
}

// MarshalJSON puts the message together from what was encoded when it was measured; a batch that was not measured is encoded as usual.
func (b *replBatch) MarshalJSON() ([]byte, error) {
	type plain replBatch
	if b.enc == nil {
		return json.Marshal((*plain)(b))
	}
	var out bytes.Buffer
	from, _ := json.Marshal(b.From)
	out.WriteString(`{"from":`)
	out.Write(from)
	list := func(parts [][]byte) { // lists joined into one
		out.WriteByte('[')
		n := 0
		for _, p := range parts {
			if len(p) <= 2 { // []
				continue
			}
			if n > 0 {
				out.WriteByte(',')
			}
			out.Write(p[1 : len(p)-1])
			n++
		}
		out.WriteByte(']')
	}
	key := func(i int, k string) {
		if i > 0 {
			out.WriteByte(',')
		}
		j, _ := json.Marshal(k)
		out.Write(j)
		out.WriteByte(':')
	}
	if len(b.enc.samples) > 0 {
		out.WriteString(`,"samples":{`)
		for i, d := range sortedMapKeys(b.enc.samples) {
			key(i, d)
			list(b.enc.samples[d])
		}
		out.WriteByte('}')
	}
	if len(b.enc.snaps) > 0 {
		out.WriteString(`,"snaps":{`)
		for i, d := range sortedMapKeys(b.enc.snaps) {
			key(i, d)
			out.Write(b.enc.snaps[d])
		}
		out.WriteByte('}')
	}
	if len(b.enc.events) > 0 {
		out.WriteString(`,"events":`)
		list(b.enc.events)
	}
	out.WriteByte('}')
	return out.Bytes(), nil
}

func (b *replBatch) empty() bool {
	return len(b.Samples) == 0 && len(b.Snaps) == 0 && len(b.Events) == 0
}

// queueReplica keeps a poll's results for the device's second node.  Called with s.mu held.
func (s *Service) queueReplica(node, dev string, smp *Sample, evs []Event, sn *Snapshot) {
	b := s.outbox[node]
	if b == nil {
		b = &replBatch{Samples: map[string][]Sample{}, Snaps: map[string]*Snapshot{}}
		s.outbox[node] = b
	}
	if smp != nil {
		q := append(b.Samples[dev], *smp)
		if len(q) > maxQueued {
			q = q[len(q)-maxQueued:]
		}
		b.Samples[dev] = q
	}
	b.Events = append(b.Events, evs...)
	if len(b.Events) > maxQueuedEvents {
		b.Events = b.Events[len(b.Events)-maxQueuedEvents:]
	}
	b.Snaps[dev] = sn
}

var lightWarned = struct {
	sync.Mutex
	at map[string]time.Time
}{at: map[string]time.Time{}}

// warnLight says (at most once an hour for a device) that a copy was too big to go whole: it goes lean, and without its long tables if
// that is not enough, and the pages prefer the node that polls the device.
func warnLight(dev string, size, max int) {
	lightWarned.Lock()
	defer lightWarned.Unlock()
	if t, ok := lightWarned.at[dev]; ok && time.Since(t) < time.Hour {
		return
	}
	lightWarned.at[dev] = time.Now()
	slog.Warn(fmt.Sprintf("nms: the snapshot of %s is %.1f MB, more than one message to the second node may hold (%.1f MB): its copy goes without what the pages do not show (the interfaces' properties), and without the long tables if that is not enough", dev, float64(size)/(1<<20), float64(max)/(1<<20)))
}

// splitBatch cuts a batch into messages the other node will take (max bytes each, roughly).  The copies of a few dozen large
// switches are many times what one message may hold.
func splitBatch(b *replBatch, max int) []*replBatch {
	var out []*replBatch
	eachPart(b, max, func(p *replBatch) { out = append(out, p) })
	return out
}

// eachPart is splitBatch one message at a time: each is handed over as soon as it is full, with what was encoded to measure it, so that
// only one message's worth is held encoded.
func eachPart(b *replBatch, max int, give func(*replBatch)) {
	var cur *replBatch
	n := 0
	next := func() {
		if cur != nil {
			give(cur)
		}
		cur, n = &replBatch{From: b.From, Samples: map[string][]Sample{}, Snaps: map[string]*Snapshot{},
			enc: &replEnc{samples: map[string][][]byte{}, snaps: map[string][]byte{}}}, 0
	}
	next()
	room := func(size int) {
		if n > 0 && n+size > max {
			next()
		}
		n += size
	}
	encode := func(v any) []byte { // nil: it cannot be encoded, so it cannot be sent at all
		j, err := json.Marshal(v)
		if err != nil {
			slog.Warn(fmt.Sprintf("nms: a copy for the second node could not be encoded: %v", err))
			return nil
		}
		return j
	}
	devs := map[string]bool{}
	for d := range b.Samples {
		devs[d] = true
	}
	for d := range b.Snaps {
		devs[d] = true
	}
	for _, dev := range sortedMapKeys(devs) {
		for q := b.Samples[dev]; len(q) > 0; {
			k := len(q)
			j := encode(q[:k])
			for len(j) > max && k > 1 {
				k /= 2
				j = encode(q[:k])
			}
			if j != nil {
				room(len(j))
				cur.Samples[dev] = append(cur.Samples[dev], q[:k]...)
				cur.enc.samples[dev] = append(cur.enc.samples[dev], j)
			}
			q = q[k:]
		}
		if sn := b.Snaps[dev]; sn != nil {
			j := encode(sn)
			if len(j) > max { // one device too big by itself: its copy goes without what the pages do not show (the interfaces' properties)...
				warnLight(dev, len(j), max)
				sn = lean(sn)
				if j = encode(sn); len(j) > max { // ...and if that is not enough, without the long tables
					sn = light(sn)
					j = encode(sn)
				}
			}
			if j != nil {
				room(len(j))
				cur.Snaps[dev], cur.enc.snaps[dev] = sn, j
			}
		}
	}
	for ev := b.Events; len(ev) > 0; {
		k := min(len(ev), 500)
		if j := encode(ev[:k]); j != nil {
			room(len(j))
			cur.Events = append(cur.Events, ev[:k]...)
			cur.enc.events = append(cur.enc.events, j)
		}
		ev = ev[k:]
	}
	give(cur)
}

// joinBatches puts the messages that were not taken back into one.
func joinBatches(l []*replBatch) *replBatch {
	out := &replBatch{Samples: map[string][]Sample{}, Snaps: map[string]*Snapshot{}}
	for _, b := range l {
		for d, q := range b.Samples {
			out.Samples[d] = append(out.Samples[d], q...)
		}
		for d, sn := range b.Snaps {
			out.Snaps[d] = sn
		}
		out.Events = append(out.Events, b.Events...)
	}
	return out
}

// flushReplicas hands every second node what was queued for it; what a node did not take waits for the next flush (in front of
// what was polled since).  It runs in the background, one flush at a time.
func (s *Service) flushReplicas(ctx context.Context) {
	s.mu.Lock()
	if s.flushing || len(s.outbox) == 0 {
		s.mu.Unlock()
		return
	}
	out := s.outbox
	s.outbox = map[string]*replBatch{}
	s.flushing = true
	self := s.selfID
	s.mu.Unlock()
	s.wg.Add(1)
	go func() {
		defer s.wg.Done()
		failed := map[string]*replBatch{}
		for node, b := range out {
			if b.empty() {
				continue
			}
			b.From = self
			var left []*replBatch // from the first message that was not taken on
			eachPart(b, replMaxBytes, func(p *replBatch) {
				if len(left) == 0 {
					cctx, cancel := context.WithTimeout(ctx, 20*time.Second)
					err := s.replSend(cctx, node, p)
					cancel()
					if err == nil {
						return
					}
					core.Warnf("nms: handing copies to the second node %s: %v", node, err)
				}
				p.enc = nil // it waits for the next flush, which measures it again
				left = append(left, p)
			})
			if len(left) > 0 {
				failed[node] = joinBatches(left)
			}
		}
		s.mu.Lock()
		defer s.mu.Unlock()
		s.flushing = false
		for node, old := range failed { // put it back in front of what came since
			nb := s.outbox[node]
			if nb == nil {
				s.outbox[node] = old
				continue
			}
			for dev, q := range nb.Samples {
				q = append(old.Samples[dev], q...)
				if len(q) > maxQueued {
					q = q[len(q)-maxQueued:]
				}
				old.Samples[dev] = q
			}
			for dev, sn := range nb.Snaps {
				old.Snaps[dev] = sn
			}
			old.Events = append(old.Events, nb.Events...)
			if len(old.Events) > maxQueuedEvents {
				old.Events = old.Events[len(old.Events)-maxQueuedEvents:]
			}
			s.outbox[node] = old
		}
	}()
}

// peerByID is the cluster peer with the node ID (nil when it is not known).
func (s *Service) peerByID(id string) *cluster.ClusterPeer {
	for _, p := range s.otherPeers() {
		if p.NodeID == id {
			return &p
		}
	}
	return nil
}

func (s *Service) sendReplica(ctx context.Context, node string, b *replBatch) error {
	p := s.peerByID(node)
	if p == nil {
		return errNoPeer
	}
	var r struct{}
	return s.cl.CallRetry(ctx, *p, "POST", "/cluster/nms/replica", b, &r, 20*time.Second)
}

type nmsErr string

func (e nmsErr) Error() string { return string(e) }

const errNoPeer = nmsErr("that node is not in the cluster")

func handleReplica(rw http.ResponseWriter, r *http.Request, caller cluster.ClusterPeer, body []byte) {
	var b replBatch
	if json.Unmarshal(body, &b) != nil {
		core.JsonError(rw, http.StatusBadRequest, "bad request")
		return
	}
	if Svc == nil {
		core.JsonError(rw, http.StatusServiceUnavailable, "this node runs no poller")
		return
	}
	if err := Svc.takeReplica(&b); err != nil {
		core.JsonError(rw, http.StatusInternalServerError, err.Error())
		return
	}
	core.WriteJSON(rw, http.StatusOK, map[string]bool{"ok": true})
}

// takeReplica keeps another node's batch.  A snapshot older than the one this node has (it polls the device itself now, or
// another copy came first) is not kept.
func (s *Service) takeReplica(b *replBatch) error {
	devs := make([]string, 0, len(b.Samples))
	for dev := range b.Samples {
		devs = append(devs, dev)
	}
	sort.Strings(devs)
	for _, dev := range devs {
		for _, smp := range b.Samples[dev] {
			if err := s.Store.Append(dev, smp); err != nil {
				return err
			}
		}
	}
	if err := s.Store.AddEvents(b.Events); err != nil {
		return err
	}
	for dev, sn := range b.Snaps {
		if sn == nil || sn.Device != dev {
			continue
		}
		s.mu.Lock()
		mine := s.devs[dev]
		s.mu.Unlock()
		if mine != nil && mine.last != nil && mine.last.At >= sn.At {
			continue
		}
		if at := s.Store.SnapshotAt(dev); at >= sn.At { // (not the whole file read into memory for its time)
			continue
		}
		if err := s.Store.SaveSnapshot(sn); err != nil {
			return err
		}
	}
	return nil
}

// nextCost moves a device's published cost toward what its last poll took (seconds).  The cost is published in powers of two of
// costStep and changes only when the poll is clearly outside its step (by a quarter), so the nodes, which each fetch the costs
// on their own clock, see the same figures nearly all the time and agree on who polls what.
func nextCost(cur, took float64) float64 {
	if took < costStep {
		took = costStep
	}
	step := costStep * math.Pow(2, math.Round(math.Log2(took/costStep)))
	if cur == 0 || took > cur*1.25*math.Sqrt2 || took < cur/(1.25*math.Sqrt2) {
		return step
	}
	return cur
}

// fetchCosts is every node's published costs together (this node's own included).  A device two nodes publish (a handover in
// progress) takes the larger figure, so every node picks the same.
func (s *Service) fetchCosts(ctx context.Context) map[string]float64 {
	reps, _ := s.fan(ctx, queryMsg{Op: "costs"}, 8*time.Second)
	out := map[string]float64{}
	for _, r := range reps {
		for dev, c := range r.Costs {
			if c > out[dev] {
				out[dev] = c
			}
		}
	}
	return out
}
