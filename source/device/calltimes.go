package device

import (
	"context"
	"net/http"
	"sort"
	"strings"
	"sync"
	"time"
)

// CallTimes collects what each request to a device took during one read, so a read that is slow can be told apart by the
// request that makes it slow.  Requests are grouped by their path (the query is dropped: depth=2 and depth=3 of one path
// are one line).  A request that failed, or that the poll's time limit cut off, counts in Bad.
type CallTimes struct {
	mu  sync.Mutex
	cur string
	m   map[string]*CallStat
}

// CallStat is what the requests to one path took together.
type CallStat struct {
	Read  string `json:"read"` // the read of the poll that sent the requests ("routing", "routes", ...)
	Path  string `json:"path"`
	Calls int    `json:"calls"`
	MS    int64  `json:"ms"`     // all of them added
	MaxMS int64  `json:"max_ms"` // the slowest one
	Bytes int64  `json:"bytes"`  // all the answers added
	Bad   int    `json:"bad,omitempty"`
}

type callTimesKey struct{}

// WithCallTimes returns a context whose requests to the device are noted in the CallTimes it also returns.
func WithCallTimes(ctx context.Context) (context.Context, *CallTimes) {
	t := &CallTimes{m: map[string]*CallStat{}}
	return context.WithValue(ctx, callTimesKey{}, t), t
}

func noteCall(ctx context.Context, method, path string, d time.Duration, n int, err error) {
	t, _ := ctx.Value(callTimesKey{}).(*CallTimes)
	if t == nil || method != http.MethodGet {
		return
	}
	p, _, _ := strings.Cut(path, "?")
	t.mu.Lock()
	defer t.mu.Unlock()
	key := t.cur + "\x00" + p
	s := t.m[key]
	if s == nil {
		s = &CallStat{Read: t.cur, Path: p}
		t.m[key] = s
	}
	ms := d.Milliseconds()
	s.Calls++
	s.MS += ms
	s.MaxMS = max(s.MaxMS, ms)
	s.Bytes += int64(n)
	if err != nil {
		s.Bad++
	}
}

// Mark names the read the requests that follow belong to.
func (t *CallTimes) Mark(read string) {
	if t == nil {
		return
	}
	t.mu.Lock()
	t.cur = read
	t.mu.Unlock()
}

// Top is the n paths of one read that took the longest all together, the slowest first.
func (t *CallTimes) Top(read string, n int) []CallStat {
	if t == nil {
		return nil
	}
	t.mu.Lock()
	out := make([]CallStat, 0, len(t.m))
	for _, s := range t.m {
		if s.Read == read {
			out = append(out, *s)
		}
	}
	t.mu.Unlock()
	sort.Slice(out, func(i, j int) bool {
		if out[i].MS != out[j].MS {
			return out[i].MS > out[j].MS
		}
		return out[i].Path < out[j].Path
	})
	if len(out) > n {
		out = out[:n]
	}
	return out
}
