package nms

import (
	"sync"
	"time"
)

// A page of one device asks for the same samples again and again: every chart of the Interfaces tab is a request of its own, a few
// seconds apart or at once, and each read a week of files (a second of work, 100 MB).  Requests for the same device and span
// (to the quarter minute) share one read, and a read of up to 3000 samples is kept for ten seconds for the ones that follow.
const (
	sampleKeep    = 10 * time.Second
	sampleKeepMax = 3000 // samples (about 30 MB of a 56-port switch): a longer answer is shared with the requests that wait for it, not kept
	sampleSlots   = 8
)

type sampleKey struct {
	st       *Store
	dev      string
	from, to int64
	gap      int64
	noIf     bool
}

type sampleEntry struct {
	done chan struct{}
	smp  []Sample
	at   time.Time
}

var sampleCache = struct {
	sync.Mutex
	m map[sampleKey]*sampleEntry
}{m: map[sampleKey]*sampleEntry{}}

// cachedSamples is st.Samples(dev, from, to) for the span widened to 15 seconds each side of the grid it falls on, read once for
// the requests that come at the same time or within ten seconds.  What it returns must not be changed.
func cachedSamples(st *Store, dev string, from, to, minGap int64, noIf bool) []Sample {
	const grid = 15
	k := sampleKey{st, dev, from - from%grid, to - to%grid + grid, minGap, noIf}
	now := time.Now()
	sampleCache.Lock()
	for kk, e := range sampleCache.m { // forget what is old (an entry still being read has no time yet)
		if !e.at.IsZero() && now.Sub(e.at) > sampleKeep {
			delete(sampleCache.m, kk)
		}
	}
	if e := sampleCache.m[k]; e != nil {
		sampleCache.Unlock()
		<-e.done
		return e.smp
	}
	if len(sampleCache.m) >= sampleSlots { // too many different spans at once: this one is read alone
		sampleCache.Unlock()
		return st.SamplesGap(dev, from, to, minGap, noIf)
	}
	e := &sampleEntry{done: make(chan struct{})}
	sampleCache.m[k] = e
	sampleCache.Unlock()
	e.smp = st.SamplesGap(dev, k.from, k.to, minGap, noIf)
	e.at = time.Now()
	close(e.done)
	if len(e.smp) > sampleKeepMax {
		sampleCache.Lock()
		delete(sampleCache.m, k)
		sampleCache.Unlock()
	}
	return e.smp
}
