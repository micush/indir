package nms

import (
	"sync"
	"time"

	"indir/internal/core"
)

// A node that did not answer a query is a matter for the log (Monitor ▸ Log), not for a banner on every page that asks.  Pages
// ask every few seconds, so each node and reason is logged once, then again after logMissingEvery if it still goes on.
const logMissingEvery = 10 * time.Minute

var (
	missingMu   sync.Mutex
	missingSeen = map[string]time.Time{}
)

// logMissing writes the nodes that did not answer to the log, each at most once in logMissingEvery.
func logMissing(what string, errs []NodeError) {
	if len(errs) == 0 {
		return
	}
	now := time.Now()
	missingMu.Lock()
	defer missingMu.Unlock()
	for _, e := range errs {
		k := e.Node + "|" + e.Error
		if t, ok := missingSeen[k]; ok && now.Sub(t) < logMissingEvery {
			continue
		}
		if len(missingSeen) > 256 {
			missingSeen = map[string]time.Time{}
		}
		missingSeen[k] = now
		core.Warnf("nms: node %s did not answer (%s): what it polled is missing from %s", e.Node, e.Error, what)
	}
}
