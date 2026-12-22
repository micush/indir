package web

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"sync"
	"time"

	"indir/internal/core"
)

// GET /api/alerts/all: the alerts of every node in one answer.  The page used to ask each node itself, every five seconds and from every
// open tab: eight answers through one connection, each with the closed alerts of a month.
//
//	closed=1   the closed alerts too (the lists that show them); without it the open ones only
//	fresh=1    ask the nodes now (after something was acknowledged); without it an answer a few seconds old is shared by who asks
//	have=SIG   what the page has: when nothing changed the answer says just that
//
// A node that does not answer in time is in the list with an error; the page goes on showing what it last said for a while.
const (
	alertsWait = 4 * time.Second // the longest another node is waited for
	alertsKeep = 3 * time.Second // how long a node's answer is shared
)

type alertNode struct {
	Addr string     `json:"addr"`
	Name string     `json:"name,omitempty"`
	Self bool       `json:"self,omitempty"`
	V    *alertList `json:"v,omitempty"`
	Err  string     `json:"error,omitempty"`
}

// alertList is a node's answer, its alerts passed on as they came.
type alertList struct {
	Node     string            `json:"node"`
	Now      int64             `json:"now"`
	Alerts   []json.RawMessage `json:"alerts"`
	Silences json.RawMessage   `json:"silences,omitempty"`
	Rules    json.RawMessage   `json:"rules,omitempty"` // this node's only: they are the cluster's settings, the same on every node
}

// openOnly leaves the closed alerts out (a node on an older version sends them all).
func (l *alertList) openOnly() {
	keep := make([]json.RawMessage, 0, len(l.Alerts))
	for _, a := range l.Alerts {
		var c struct {
			Closed int64 `json:"closed"`
		}
		if json.Unmarshal(a, &c) == nil && c.Closed == 0 {
			keep = append(keep, a)
		}
	}
	l.Alerts = keep
}

type alertsKept struct {
	done chan struct{} // closed when the answer is in
	at   time.Time
	v    *alertList
	err  error
}

// alertsCache is what the other nodes said a moment ago, by address (and whether closed ones are in it).
type alertsCache struct {
	mu sync.Mutex
	m  map[string]*alertsKept
}

// forget drops what is kept: something was changed, and the lists with and without closed alerts must both show it.
func (c *alertsCache) forget() {
	c.mu.Lock()
	c.m = nil
	c.mu.Unlock()
}

// get is the node's answer: one under way or a few seconds old is shared.
func (c *alertsCache) get(ctx context.Context, key string, ask func(context.Context) (*alertList, error)) (*alertList, error) {
	c.mu.Lock()
	if c.m == nil {
		c.m = map[string]*alertsKept{}
	}
	for k, e := range c.m { // nodes that left the cluster
		if !e.at.IsZero() && time.Since(e.at) > time.Minute {
			delete(c.m, k)
		}
	}
	e := c.m[key]
	if e != nil && (e.at.IsZero() || time.Since(e.at) < alertsKeep) {
		c.mu.Unlock()
		select {
		case <-e.done:
			return e.v, e.err
		case <-ctx.Done():
			return nil, errors.New("no answer")
		}
	}
	e = &alertsKept{done: make(chan struct{})}
	c.m[key] = e
	c.mu.Unlock()
	// not the page's own context: others may be waiting for this answer when the page is closed
	actx, cancel := context.WithTimeout(context.WithoutCancel(ctx), alertsWait)
	defer cancel()
	v, err := ask(actx)
	c.mu.Lock()
	e.v, e.err, e.at = v, err, time.Now()
	c.mu.Unlock()
	close(e.done)
	return v, err
}

// askAlerts is one node's list.
func (w *WebServer) askAlerts(ctx context.Context, p core.PeerView, closed bool, s *Session) (*alertList, error) {
	path := "/api/alerts?closed=0"
	if closed {
		path = "/api/alerts?closed=1"
	}
	resp, err := w.Mg.Cluster().Relay(ctx, p.Addr, core.ProxyReq{User: s.User, Method: http.MethodGet, Path: path, RO: w.ro(s)})
	if err != nil {
		if ctx.Err() != nil {
			return nil, errors.New("no answer")
		}
		return nil, err
	}
	var b struct {
		OK    bool       `json:"ok"`
		Error string     `json:"error"`
		Data  *alertList `json:"data"`
	}
	if err := json.Unmarshal(resp.Body, &b); err != nil || !b.OK || b.Data == nil {
		return nil, fmt.Errorf("%s", core.FirstNonEmpty(b.Error, fmt.Sprintf("answered %d", resp.Status)))
	}
	b.Data.Rules = nil
	if !closed {
		b.Data.openOnly()
	}
	return b.Data, nil
}

func (w *WebServer) handleAlertsAll(rw http.ResponseWriter, r *http.Request, s *Session) {
	q := r.URL.Query()
	closed, fresh := q.Get("closed") == "1", q.Get("fresh") == "1"
	if fresh {
		w.alertsSeen.forget()
	}
	own, err := w.Mg.Op("alerts.list", json.RawMessage(map[bool]string{false: `{"closed":"0"}`, true: `{"closed":"1"}`}[closed]), s.User)
	if err != nil {
		core.JsonError(rw, http.StatusUnprocessableEntity, err.Error())
		return
	}
	me := alertNode{Self: true, V: &alertList{}}
	if b, err := json.Marshal(own); err != nil || json.Unmarshal(b, me.V) != nil {
		core.JsonError(rw, http.StatusInternalServerError, "the alerts of this node could not be read")
		return
	}
	nodes := []alertNode{me}
	if cl := w.Mg.Cluster(); cl != nil && cl.Enabled() {
		nodes = nodes[:0]
		var wg sync.WaitGroup
		peers := cl.View().Peers
		nodes = make([]alertNode, len(peers))
		self := false
		for i, p := range peers {
			nodes[i] = alertNode{Addr: p.Addr, Name: p.Hostname, Self: p.Self}
			if p.Self {
				nodes[i].V, self = me.V, true
				continue
			}
			wg.Add(1)
			go func(n *alertNode, p core.PeerView) {
				defer wg.Done()
				t0 := time.Now()
				v, err := w.alertsSeen.get(r.Context(), fmt.Sprint(p.Addr, "|", closed), func(ctx context.Context) (*alertList, error) { return w.askAlerts(ctx, p, closed, s) })
				slowStep(r, t0, "alerts of "+p.Addr)
				if n.V = v; err != nil {
					n.V, n.Err = nil, err.Error()
				}
			}(&nodes[i], p)
		}
		wg.Wait()
		if !self {
			nodes = append(nodes, me)
		}
	}
	sig := alertsSig(nodes)
	if q.Get("have") == sig {
		core.WriteJSON(rw, http.StatusOK, map[string]any{"ok": true, "data": map[string]any{"same": true, "sig": sig, "now": me.V.Now}})
		return
	}
	core.WriteJSON(rw, http.StatusOK, map[string]any{"ok": true, "data": map[string]any{"sig": sig, "nodes": nodes}})
}

// alertsSig stands for all that an answer says but the time it was given.
func alertsSig(nodes []alertNode) string {
	h := sha256.New()
	for _, n := range nodes {
		fmt.Fprintf(h, "%q %q %v %q\n", n.Addr, n.Name, n.Self, n.Err)
		if n.V == nil {
			continue
		}
		fmt.Fprintf(h, "%q %d\n", n.V.Node, len(n.V.Alerts))
		for _, a := range n.V.Alerts {
			h.Write(a)
			h.Write([]byte{'\n'})
		}
		h.Write(n.V.Silences)
		h.Write([]byte{'\n'})
		h.Write(n.V.Rules)
	}
	return hex.EncodeToString(h.Sum(nil)[:12])
}
