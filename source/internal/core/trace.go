package core

import (
	"context"
	"fmt"
	"sync"
	"time"
)

// Request timings.  Every API request of the GUI is timed; the newest ReqTimesKeep are kept in memory and go into the
// troubleshooting bundle (indir/request-timings.json), and one that takes SlowRequest or longer is also logged with its steps.
// A step is a named part of the request (a call to a node, a read of the disk); a handler or a service it calls adds one with
// TraceFrom(ctx).Step, which does nothing when the context has no trace.

const (
	ReqTimesKeep = 400
	SlowRequest  = 3 * time.Second
)

type TraceStep struct {
	Name string `json:"name"`
	At   int64  `json:"at_ms"`   // when it ended, from the start of the request
	Took int64  `json:"took_ms"` // how long it took (steps may overlap: the calls to nodes run side by side)
}

type Trace struct {
	mu    sync.Mutex
	start time.Time
	steps []TraceStep
}

type traceKey struct{}

// NewTrace starts a trace and puts it in the context.
func NewTrace(ctx context.Context) (context.Context, *Trace) {
	t := &Trace{start: time.Now()}
	return context.WithValue(ctx, traceKey{}, t), t
}

func TraceFrom(ctx context.Context) *Trace {
	t, _ := ctx.Value(traceKey{}).(*Trace)
	return t
}

// Step records a part of the request that began at since and ends now.
func (t *Trace) Step(since time.Time, format string, a ...any) {
	if t == nil {
		return
	}
	now := time.Now()
	t.mu.Lock()
	if len(t.steps) < 64 {
		t.steps = append(t.steps, TraceStep{Name: fmt.Sprintf(format, a...), At: now.Sub(t.start).Milliseconds(), Took: now.Sub(since).Milliseconds()})
	}
	t.mu.Unlock()
}

func (t *Trace) Steps() []TraceStep {
	t.mu.Lock()
	defer t.mu.Unlock()
	return append([]TraceStep(nil), t.steps...)
}

// ReqTime is one timed request.
type ReqTime struct {
	At      int64       `json:"at"` // unix seconds
	Method  string      `json:"method"`
	Path    string      `json:"path"` // the path and the names of the query parameters, not their values
	Status  int         `json:"status"`
	Ms      int64       `json:"ms"`
	Relayed bool        `json:"relayed,omitempty"` // arrived from another node of the cluster
	Steps   []TraceStep `json:"steps,omitempty"`
}

var reqTimes = struct {
	sync.Mutex
	ring []ReqTime
	next int
}{}

func RecordRequest(r ReqTime) {
	reqTimes.Lock()
	defer reqTimes.Unlock()
	if len(reqTimes.ring) < ReqTimesKeep {
		reqTimes.ring = append(reqTimes.ring, r)
		return
	}
	reqTimes.ring[reqTimes.next] = r
	reqTimes.next = (reqTimes.next + 1) % ReqTimesKeep
}

// RequestTimes returns the kept requests, oldest first.
func RequestTimes() []ReqTime {
	reqTimes.Lock()
	defer reqTimes.Unlock()
	out := append([]ReqTime(nil), reqTimes.ring[reqTimes.next:]...)
	return append(out, reqTimes.ring[:reqTimes.next]...)
}
