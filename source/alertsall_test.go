package main

import (
	"context"
	"encoding/json"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"indir/internal/core"
	"indir/internal/web"
)

func askAll(t *testing.T, n *tnode, q string) map[string]any {
	t.Helper()
	r := httptest.NewRequest("GET", "/api/alerts/all"+q, nil)
	r = r.WithContext(context.WithValue(r.Context(), web.ProxyCtxKey{}, &web.Session{User: "tester"}))
	rw := httptest.NewRecorder()
	n.mg.webH.ServeHTTP(rw, r)
	var b struct {
		Data map[string]any `json:"data"`
	}
	if rw.Code != 200 || json.Unmarshal(rw.Body.Bytes(), &b) != nil {
		t.Fatalf("%d %s", rw.Code, rw.Body)
	}
	return b.Data
}

// ids are the alerts of an answer by node, in the order of the nodes.
func ids(d map[string]any) string {
	var out []string
	for _, x := range d["nodes"].([]any) {
		n := x.(map[string]any)
		v, ok := n["v"].(map[string]any)
		if !ok {
			out = append(out, "error")
			continue
		}
		var l []string
		for _, a := range v["alerts"].([]any) {
			l = append(l, a.(map[string]any)["id"].(string))
		}
		out = append(out, strings.Join(l, "+"))
	}
	return strings.Join(out, ",")
}

// One question to the node the page is on gives the alerts of both, the closed ones only when asked for, and a page that has the
// answer already is told just that.
func TestAlertsOfEveryNodeInOneAnswer(t *testing.T) {
	a, b := twoNodeCluster(t)
	for _, n := range []*tnode{a, b} {
		withWeb(t, n)
		e := NewAlertEngine(t.TempDir(), n.name, func() *core.AlertsConfig { return &core.AlertsConfig{} })
		now := time.Now().Unix()
		e.alerts["open-"+n.name] = &Alert{ID: "open-" + n.name, Rule: "device_down", Subject: "sw1", Opened: now}
		e.alerts["shut-"+n.name] = &Alert{ID: "shut-" + n.name, Rule: "device_down", Subject: "sw2", Opened: now - 9, Closed: now}
		n.mg.alerts = e
	}
	d := askAll(t, a, "?closed=0")
	want := "open-" + a.name + ",open-" + b.name
	if ids(d) != want {
		t.Fatalf("open: %s, want %s", ids(d), want)
	}
	nodes := d["nodes"].([]any)
	if v := nodes[0].(map[string]any)["v"].(map[string]any); v["rules"] == nil {
		t.Fatal("this node's rules are missing")
	}
	if v := nodes[1].(map[string]any)["v"].(map[string]any); v["rules"] != nil {
		t.Fatal("the other node's rules are sent for nothing")
	}
	if got := ids(askAll(t, a, "?closed=1")); strings.Count(got, "shut-") != 2 {
		t.Fatalf("with the closed ones: %s", got)
	}
	sig := d["sig"].(string)
	if s := askAll(t, a, "?closed=0&have="+sig); s["same"] != true || s["nodes"] != nil || s["now"] == nil {
		t.Fatalf("nothing changed: %v", s)
	}
	// acknowledged on the other node: a fresh question shows it, in both kinds
	if err := b.mg.alerts.Ack("open-"+b.name, true, "tester"); err != nil {
		t.Fatal(err)
	}
	d = askAll(t, a, "?closed=0&fresh=1&have="+sig)
	if d["same"] == true {
		t.Fatal("the change was not seen")
	}
	al := d["nodes"].([]any)[1].(map[string]any)["v"].(map[string]any)["alerts"].([]any)[0].(map[string]any)
	if al["acked"] != true {
		t.Fatalf("%v", al)
	}
	// the other node goes away: it is named with an error, and this node's alerts are there
	b.mg.cl.Stop()
	d = askAll(t, a, "?closed=0&fresh=1")
	if ids(d) != "open-"+a.name+",error" || d["nodes"].([]any)[1].(map[string]any)["error"] == "" {
		t.Fatalf("%v", d)
	}
}

// The file is written when the alerts changed and left alone when they did not, and the lock is not held for it.
func TestAlertsFileIsWrittenOnlyWhenChanged(t *testing.T) {
	forMin := 0
	g := newAlertRig(t, "cpu_high", core.AlertRule{Threshold: 80, ForMin: &forMin})
	g.val = 90
	g.step(true, 3)
	if g.open() != 1 {
		t.Fatal("no alert")
	}
	st, err := os.Stat(g.e.path)
	if err != nil {
		t.Fatal(err)
	}
	old := st.ModTime().Add(-time.Hour)
	os.Chtimes(g.e.path, old, old)
	g.step(true, 3)
	if st, _ = os.Stat(g.e.path); !st.ModTime().Equal(old) {
		t.Fatal("written again with nothing changed")
	}
	id := g.e.View().Alerts[0].ID
	if err := g.e.Ack(id, true, "me"); err != nil {
		t.Fatal(err)
	}
	e2 := NewAlertEngine(strings.TrimSuffix(g.e.path, "/alerts.json"), "node1", g.e.cfg)
	if a := e2.alerts[id]; a == nil || !a.Acked {
		t.Fatalf("the acknowledgement is not in the file: %+v", a)
	}
	// a write that fails is tried again by the next round
	path := g.e.path
	g.e.path = "/nonexistent/alerts.json"
	if err := g.e.Silence(id, 60, "me"); err != nil {
		t.Fatal(err)
	}
	g.e.path = path
	g.step(true, 1)
	if e2 = NewAlertEngine(strings.TrimSuffix(path, "/alerts.json"), "node1", g.e.cfg); len(e2.silences) != 1 {
		t.Fatal("the silence was never written")
	}
}
