package main

import (
	"encoding/json"
	"strings"
	"sync"
	"testing"
	"time"

	"indir/internal/core"
)

type alertRig struct {
	t    *testing.T
	e    *AlertEngine
	cfg  *core.AlertsConfig
	now  time.Time
	bad  bool
	val  float64
	rule string
	mu   sync.Mutex
	sent []string
}

func newAlertRig(t *testing.T, rule string, r core.AlertRule) *alertRig {
	g := &alertRig{t: t, rule: rule, now: time.Unix(1_700_000_000, 0)}
	g.cfg = &core.AlertsConfig{Webhook: "http://hook.example/x", Rules: map[string]core.AlertRule{rule: r}}
	if err := g.cfg.Validate(); err != nil {
		t.Fatal(err)
	}
	g.e = NewAlertEngine(t.TempDir(), "node1", func() *core.AlertsConfig { return g.cfg })
	g.e.now = func() time.Time { return g.now }
	g.e.send = func(h core.AlertWebhook, b []byte) error {
		var m map[string]any
		_ = json.Unmarshal(b, &m)
		g.mu.Lock()
		g.sent = append(g.sent, m["event"].(string))
		g.mu.Unlock()
		return nil
	}
	g.e.sample = func(time.Time) []alertSample {
		return []alertSample{{Rule: g.rule, Subject: "s1", Bad: g.bad, Value: g.val, Message: "msg"}}
	}
	return g
}

// step makes n checks, alertTick apart, with the condition bad or good.
func (g *alertRig) step(bad bool, n int) {
	g.bad = bad
	for i := 0; i < n; i++ {
		g.now = g.now.Add(alertTick)
		g.e.Tick()
	}
	time.Sleep(10 * time.Millisecond) // the webhook goes out in a goroutine
}

func (g *alertRig) open() int {
	n := 0
	for _, a := range g.e.View().Alerts {
		if a.Closed == 0 {
			n++
		}
	}
	return n
}

func (g *alertRig) events() string {
	g.mu.Lock()
	defer g.mu.Unlock()
	return strings.Join(g.sent, ",")
}

func TestAlertValueNeedsToStayPastTheThreshold(t *testing.T) {
	forMin := 1
	g := newAlertRig(t, "cpu_high", core.AlertRule{Threshold: 80, ForMin: &forMin})
	g.val = 95
	g.step(true, 3) // 45 s
	if g.open() != 0 {
		t.Fatal("opened before the minute")
	}
	g.step(true, 2)
	if g.open() != 1 {
		t.Fatal("not open after the minute")
	}
	g.val = 10
	g.step(false, 19) // 4m45s of good, the default clear is 5 minutes
	if g.open() != 1 {
		t.Fatal("closed before 5 minutes of good")
	}
	g.step(false, 2)
	if g.open() != 0 {
		t.Fatal("not closed after 5 minutes of good")
	}
}

// Alerts opened in the same second must come out in one fixed order on every View, not in the
// map's order: the Alerts page polls, and rows that swap places look like values changing.
func TestAlertViewOrderStableForSameSecond(t *testing.T) {
	e := NewAlertEngine(t.TempDir(), "node1", func() *core.AlertsConfig { return &core.AlertsConfig{} })
	e.now = func() time.Time { return time.Unix(1_700_000_100, 0) }
	add := func(id, rule, subject string, opened, closed int64) {
		e.alerts[id] = &Alert{ID: id, Rule: rule, Subject: subject, Node: "node1", Opened: opened, Closed: closed}
	}
	add("c3", "upstream_down", "203.0.113.3", 1000, 1360)
	add("a1", "upstream_falseticker", "203.0.113.1", 1000, 1360)
	add("b2", "upstream_down", "203.0.113.2", 1000, 1360)
	add("d4", "listener_down", "gateway 100 v4", 2000, 2180)
	add("e5", "upstream_down", "203.0.113.2", 1000, 1360) // same subject too: the ID decides
	want := []string{"d4", "b2", "e5", "c3", "a1"}
	for i := 0; i < 200; i++ {
		var got []string
		for _, a := range e.View().Alerts {
			got = append(got, a.ID)
		}
		if strings.Join(got, ",") != strings.Join(want, ",") {
			t.Fatalf("view %d: order %v, want %v", i, got, want)
		}
	}
}

// An alert left open by the last run, for a subject this one never reports, clears; one still reported stays open.
func TestAlertOpenBeforeRestartClearsWhenNoLongerReported(t *testing.T) {
	g := newAlertRig(t, "device_session_down", core.AlertRule{})
	g.e.alerts["old"] = &Alert{ID: "old", Rule: g.rule, Subject: "gone", Opened: g.now.Unix()}
	g.e.alerts["still"] = &Alert{ID: "still", Rule: g.rule, Subject: "s1", Opened: g.now.Unix()}
	g.step(true, 30) // 7m30s: the devices may not all have been polled yet
	if g.open() != 2 {
		t.Fatal("closed too soon:", g.open())
	}
	g.step(true, 60)
	if g.e.alerts["old"].Closed == 0 || g.e.alerts["still"].Closed != 0 {
		t.Fatalf("old %+v still %+v", *g.e.alerts["old"], *g.e.alerts["still"])
	}
}

// A rule that wants a minimum (the time since a restart) is bad under its threshold, the others over it.
func TestValueRuleDirection(t *testing.T) {
	re, _ := core.AlertDefByID("device_rebooted")
	cpu, _ := core.AlertDefByID("device_cpu_high")
	if !re.Below || cpu.Below {
		t.Fatalf("directions: restart below=%v, cpu below=%v", re.Below, cpu.Below)
	}
	if !valueBad(re.Below, 3, 15) || valueBad(re.Below, 30, 15) || !valueBad(cpu.Below, 95, 90) || valueBad(cpu.Below, 50, 90) {
		t.Error("a reading is on the wrong side of its threshold")
	}
}

// An alert can carry lines about what it is about (a gateway down: its devices): they stay with the alert, go into the webhook's text
// and detail, and into the mail.
func TestAlertDetailLines(t *testing.T) {
	g := newAlertRig(t, "gateway_down", core.AlertRule{})
	g.e.sample = func(time.Time) []alertSample {
		return []alertSample{{Rule: "gateway_down", Subject: "hq", Bad: true, Message: "gateway hq is down", Detail: []string{"d1 (10.1.0.1) is unreachable: not polled", "d2 is unreachable: not polled"}}}
	}
	g.step(true, 8)
	var a Alert
	for _, x := range g.e.View().Alerts {
		if x.Closed == 0 {
			a = x
		}
	}
	if a.Rule != "gateway_down" || len(a.Detail) != 2 {
		t.Fatalf("the alert: %+v", a)
	}
	var m map[string]any
	if err := json.Unmarshal(alertWebhookBody("open", a, "n1"), &m); err != nil {
		t.Fatal(err)
	}
	if d, _ := m["detail"].([]any); len(d) != 2 || !strings.Contains(m["text"].(string), "\n- d1 (10.1.0.1) is unreachable") {
		t.Errorf("webhook: %v", m)
	}
	_, body := alertMailText("open", a, "n1")
	if !strings.Contains(body.Text, "gateway hq is down\r\n\r\n  - d1 (10.1.0.1) is unreachable: not polled\r\n  - d2 is unreachable: not polled\r\n") {
		t.Errorf("mail text: %q", body.Text)
	}
	if !strings.Contains(body.HTML, "<li>d2 is unreachable: not polled</li>") {
		t.Errorf("mail html has no list")
	}
}

// A device that is polled once a minute is checked by the engine every 15 seconds, but a rule that counts "in a row" counts
// polls: one poll seen on four checks is still one.
func TestAlertCountsPollsNotChecks(t *testing.T) {
	g := newAlertRig(t, "device_down", core.AlertRule{Mode: "in_a_row", After: 3})
	poll := int64(1000)
	g.e.sample = func(time.Time) []alertSample {
		return []alertSample{{Rule: "device_down", Subject: "d1", Bad: g.bad, Message: "msg", At: poll}}
	}
	for p := 1; p <= 2; p++ { // two polls, each seen on four checks
		poll += 60
		g.step(true, 4)
	}
	if g.open() != 0 {
		t.Fatal("opened after two failed polls with the rule at three in a row")
	}
	poll += 60
	g.step(true, 4)
	if g.open() != 1 {
		t.Fatal("not open after three failed polls")
	}
	// two good polls close it (clear is 2 checks by default: polls, here)
	poll += 60
	g.step(false, 4)
	if g.open() != 1 {
		t.Fatal("closed after one good poll")
	}
	poll += 60
	g.step(false, 4)
	if g.open() != 0 {
		t.Fatal("not closed after two good polls")
	}
}
