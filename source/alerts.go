package main

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/tls"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"indir/internal/core"
)

// Alerts (Configure ▸ Alerts, Monitor ▸ Alerts).  Every node checks itself every alertTick against a fixed list of rules
// (alertDefs).  A rule makes an alert after its condition has held for as long as the rule says (a number of checks in a row,
// a number of minutes, M of the last N checks, or a value over a threshold for some minutes), and ends it after the condition
// has been good for the "clear after" time.  An alert is open, acknowledged (someone is on it), silenced (nobody wants to
// hear about it for a while) or closed.  Opening and closing go to the log (so to syslog) and to a webhook.  The settings are
// shared by the cluster (Settings.Alerts); the alerts, acknowledgements and silences are each node's own, kept in
// alerts.json in the state directory.

const alertTick = 15 * time.Second

const alertFlapWindow = time.Hour

// alertSettle is how long after starting an open alert may go unreported before that counts as good.
const alertSettle = 10 * time.Minute

const alertKeepDays = 30

const alertKeepMax = 1000

// ── alerts and silences ──────────────────────────────────────────────────────

// Alert is one alert.  Times are unix seconds; 0 = not yet / never.
type Alert struct {
	ID         string   `json:"id"`
	Rule       string   `json:"rule"`
	Title      string   `json:"title"`
	Subject    string   `json:"subject"`
	Node       string   `json:"node"`
	Severity   string   `json:"severity"`
	Message    string   `json:"message"`
	Detail     []string `json:"detail,omitempty"` // what the alert is about, one to a line (a gateway down: the devices behind it)
	Value      float64  `json:"value,omitempty"`
	Opened     int64    `json:"opened"`
	Closed     int64    `json:"closed,omitempty"`
	Count      int      `json:"count"`                // how many times it has opened (it comes back within an hour: the same alert)
	Recovering bool     `json:"recovering,omitempty"` // the condition is good, the clear time has not passed yet
	Acked      bool     `json:"acked,omitempty"`
	AckedBy    string   `json:"acked_by,omitempty"`
	AckedAt    int64    `json:"acked_at,omitempty"`
	Resolution string   `json:"resolution,omitempty"` // cleared, manual, rule off, auto fix
	ResolvedBy string   `json:"resolved_by,omitempty"`
	Notified   int64    `json:"notified,omitempty"` // when somebody was last told (webhook)
	Silenced   int64    `json:"silenced_until,omitempty"`
}

// Silence keeps the alerts that match quiet until it runs out.  An empty Rule or Subject matches any.
type Silence struct {
	ID      string `json:"id"`
	Rule    string `json:"rule,omitempty"`
	Subject string `json:"subject,omitempty"`
	Until   int64  `json:"until"`
	By      string `json:"by,omitempty"`
	Created int64  `json:"created"`
}

func (s Silence) matches(a *Alert) bool {
	return (s.Rule == "" || s.Rule == a.Rule) && (s.Subject == "" || s.Subject == a.Subject)
}

type alertSample struct {
	Detail                 []string
	Rule, Subject, Message string
	Bad                    bool
	Value                  float64
	At                     int64 // the poll it was read from (0: not from a poll): counted once however many checks see it
}

type alertTrack struct {
	lastAt              int64
	hist                []bool
	badRun, goodRun     int
	badSince, goodSince time.Time
	value               float64
	message             string
}

// AlertEngine keeps the alerts of this node.
type AlertEngine struct {
	mu       sync.Mutex
	path     string
	node     string
	cfg      func() *core.AlertsConfig
	sample   func(now time.Time) []alertSample
	now      func() time.Time
	alerts   map[string]*Alert // by ID
	tracks   map[string]*alertTrack
	since    time.Time // the first round of checks since the daemon started
	silences []Silence
	opened   uint64 // alerts opened, ever (an alert that comes back counts again)
	send     func(h core.AlertWebhook, body []byte) error
	mail     func(c core.AlertEmail, subject string, body mailBody) error // sends one alert mail (tests replace it)
	gui      func() string                                                // the address of this node's GUI, for the link in a mail ("": none)
	mailQ    chan mailJob
	mailOnce sync.Once
	mailMu   sync.Mutex // one message at a time: a burst of alerts is not a burst of connections
	lastErr  time.Time

	pendMu      sync.Mutex
	pending     []byte     // the state as it is to be written
	writeMu     sync.Mutex // one writer of the file; e.mu is not held
	written     []byte     // what the file has (nil: not known yet)
	saveErr     time.Time
	lastMailErr time.Time
	st          *StatusServer // what the rules read
	mg          *Mgmt
	cnt         map[string][]cntPoint
	phase       atomic.Value // what a round of checks is doing ("reading the state", "rules", "saving"): said when a list had to wait for the lock
}

func NewAlertEngine(stateDir, node string, cfg func() *core.AlertsConfig) *AlertEngine {
	e := &AlertEngine{path: filepath.Join(stateDir, "alerts.json"), node: node, cfg: cfg, now: time.Now,
		alerts: map[string]*Alert{}, tracks: map[string]*alertTrack{}, send: postWebhook, mail: sendAlertMail}
	e.load()
	return e
}

func (e *AlertEngine) load() {
	b, err := os.ReadFile(e.path)
	if err != nil {
		return
	}
	var st struct {
		Alerts   []*Alert  `json:"alerts"`
		Silences []Silence `json:"silences"`
		Opened   uint64    `json:"opened_total"`
	}
	if json.Unmarshal(b, &st) != nil {
		return
	}
	for _, a := range st.Alerts {
		if a != nil && a.ID != "" {
			e.alerts[a.ID] = a
		}
	}
	e.silences, e.opened = st.Silences, st.Opened
}

// saveLocked takes down the state as it is to be written; the caller holds e.mu, and calls flush once it let go of it: the lists do not
// wait for the disk.
func (e *AlertEngine) saveLocked() {
	var st struct {
		Alerts   []*Alert  `json:"alerts"`
		Silences []Silence `json:"silences"`
		Opened   uint64    `json:"opened_total"`
	}
	st.Opened = e.opened
	for _, a := range e.alerts {
		st.Alerts = append(st.Alerts, a)
	}
	// always in the same order, so that the same state is the same text
	sort.Slice(st.Alerts, func(i, j int) bool {
		if a, b := st.Alerts[i], st.Alerts[j]; a.Opened != b.Opened {
			return a.Opened < b.Opened
		} else {
			return a.ID < b.ID
		}
	})
	st.Silences = e.silences
	b, err := json.Marshal(st)
	if err != nil {
		core.Warnf("alerts: could not write down the alerts: %v", err)
		return
	}
	e.pendMu.Lock()
	e.pending = b
	e.pendMu.Unlock()
}

// flush writes what saveLocked took down, when it is not what the file has already.  The newest state is the one written, whoever comes
// first; a write that failed is tried again by the next round.
func (e *AlertEngine) flush() {
	e.writeMu.Lock()
	defer e.writeMu.Unlock()
	e.pendMu.Lock()
	b := e.pending
	e.pendMu.Unlock()
	if b == nil || bytes.Equal(b, e.written) {
		return
	}
	t0 := time.Now()
	if err := core.WriteAtomic(e.path, b, 0o600); err != nil {
		if time.Since(e.saveErr) > time.Hour {
			e.saveErr = time.Now()
			core.Warnf("alerts: could not save %s: %v", e.path, err)
		}
		return
	}
	e.written = b
	if d := time.Since(t0); d >= 500*time.Millisecond {
		core.Warnf("alerts: saving %s took %s", e.path, d.Round(time.Millisecond))
	}
}

func newAlertID() string {
	b := make([]byte, 6)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

// Run checks every alertTick until ctx ends.
func (e *AlertEngine) Run(ctx context.Context) {
	t := time.NewTicker(alertTick)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			e.Tick()
		}
	}
}

// Tick makes one round of checks.
func (e *AlertEngine) Tick() {
	t0 := time.Now()
	now := e.now()
	var samples []alertSample
	e.phase.Store("reading the state")
	if e.sample != nil {
		samples = e.sample(now)
	}
	read := time.Since(t0)
	e.apply(now, samples)
	e.phase.Store("")
	if d := time.Since(t0); d >= time.Second { // a slow round is what makes the lists wait: the Log says where the time went
		core.Warnf("alerts: a round of checks took %s: reading the state %s, the rules and saving %s", d.Round(time.Millisecond), read.Round(time.Millisecond), (d - read).Round(time.Millisecond))
	}
}

type alertNote struct {
	event string
	a     Alert
}

// apply feeds one round of samples through the rules.
func (e *AlertEngine) apply(now time.Time, samples []alertSample) {
	cfg := e.cfg()
	var notes []alertNote
	e.mu.Lock()
	e.phase.Store("the rules")
	seen := map[string]bool{}
	if e.since.IsZero() {
		e.since = now
	}
	for _, s := range samples {
		def, ok := core.AlertDefByID(s.Rule)
		if !ok {
			continue
		}
		r := cfg.Rule(def)
		if !r.Enabled {
			continue
		}
		key := s.Rule + "|" + s.Subject
		seen[key] = true
		notes = e.feedLocked(now, key, s, r, notes)
	}
	// An alert still open from before a restart has no track.  Once the devices have had time to be polled again it gets one, so
	// that a subject no longer reported can clear like any other.
	if now.Sub(e.since) >= alertSettle {
		for _, a := range e.alerts {
			if key := a.Rule + "|" + a.Subject; a.Closed == 0 && e.tracks[key] == nil {
				e.tracks[key] = &alertTrack{}
			}
		}
	}
	// a subject that was not reported this round (a server taken away, a rule turned off) counts as good
	for key := range e.tracks {
		if seen[key] {
			continue
		}
		rule, subject, _ := strings.Cut(key, "|")
		def, ok := core.AlertDefByID(rule)
		r := cfg.Rule(def)
		if !ok || !r.Enabled {
			notes = e.closeKeyLocked(now, key, "rule off", "", notes)
			delete(e.tracks, key)
			continue
		}
		notes = e.feedLocked(now, key, alertSample{Rule: rule, Subject: subject}, r, notes)
	}
	// alerts of a rule that was switched off
	for _, a := range e.alerts {
		if a.Closed != 0 {
			continue
		}
		def, ok := core.AlertDefByID(a.Rule)
		if !ok || !cfg.Rule(def).Enabled {
			notes = e.closeAlertLocked(now, a, "rule off", "", notes)
		}
	}
	// tell again
	if cfg != nil && cfg.RepeatHours > 0 {
		for _, a := range e.alerts {
			if a.Closed == 0 && !a.Acked && !e.silencedLocked(a, now) && now.Unix()-a.Notified >= int64(cfg.RepeatHours)*3600 {
				a.Notified = now.Unix()
				notes = append(notes, alertNote{"repeat", *a})
			}
		}
	}
	e.trimLocked(now)
	e.saveLocked()
	e.mu.Unlock()
	e.phase.Store("saving")
	e.flush()
	e.phase.Store("notifying")
	e.notify(cfg, notes)
}

func (e *AlertEngine) silencedLocked(a *Alert, now time.Time) bool {
	for _, s := range e.silences {
		if s.Until > now.Unix() && s.matches(a) {
			return true
		}
	}
	return false
}

// feedLocked adds one sample to the key's track and opens or closes its alert when the rule says so.
func (e *AlertEngine) feedLocked(now time.Time, key string, s alertSample, r core.RuleView, notes []alertNote) []alertNote {
	t := e.tracks[key]
	if t == nil {
		t = &alertTrack{}
		e.tracks[key] = t
	}
	// A device is polled every minute or so and checked here every 15 seconds: the same poll seen again is not another reading, so
	// "in a row" and "M of N" count polls, as the rule says.  (Minutes are wall time and need no such care.)
	if repeat := s.At != 0 && s.At == t.lastAt; !repeat {
		t.lastAt = s.At
		t.hist = append(t.hist, s.Bad)
		if len(t.hist) > core.AlertHistLen {
			t.hist = t.hist[len(t.hist)-core.AlertHistLen:]
		}
		if s.Bad {
			if t.badRun == 0 {
				t.badSince = now
			}
			t.badRun++
			t.goodRun, t.goodSince = 0, time.Time{}
		} else {
			if t.goodRun == 0 {
				t.goodSince = now
			}
			t.goodRun++
			t.badRun, t.badSince = 0, time.Time{}
		}
	}
	if s.Bad {
		t.value, t.message = s.Value, s.Message
	}
	open := e.openAlertLocked(key)
	if open == nil {
		if s.Bad && alertTriggered(r, t, now) {
			notes = e.openLocked(now, key, s, r, notes)
		} else if !s.Bad && t.goodRun > core.AlertHistLen {
			delete(e.tracks, key) // nothing to follow: a subject that has been fine for a long while
		}
		return notes
	}
	open.Value = t.value
	if s.Bad {
		open.Recovering = false
		if s.Message != "" {
			open.Message = s.Message
		}
		if s.Detail != nil {
			open.Detail = s.Detail
		}
		open.Severity = r.Severity
		return notes
	}
	if alertCleared(r, t, now) {
		return e.closeAlertLocked(now, open, "cleared", "", notes)
	}
	open.Recovering = true
	return notes
}

func (e *AlertEngine) openAlertLocked(key string) *Alert {
	rule, subject, _ := strings.Cut(key, "|")
	for _, a := range e.alerts {
		if a.Closed == 0 && a.Rule == rule && a.Subject == subject {
			return a
		}
	}
	return nil
}

func alertTriggered(r core.RuleView, t *alertTrack, now time.Time) bool {
	if r.Kind != "updown" {
		return t.badRun > 0 && now.Sub(t.badSince) >= time.Duration(r.ForMinNow)*time.Minute
	}
	switch r.Mode {
	case "minutes":
		return t.badRun > 0 && now.Sub(t.badSince) >= time.Duration(r.After)*time.Minute
	case "m_of_n":
		last := t.hist
		if len(last) > r.Of {
			last = last[len(last)-r.Of:]
		}
		n := 0
		for _, b := range last {
			if b {
				n++
			}
		}
		return t.badRun > 0 && n >= r.After
	}
	return t.badRun >= r.After
}

func alertCleared(r core.RuleView, t *alertTrack, now time.Time) bool {
	if r.ClearMode == "minutes" {
		return t.goodRun > 0 && now.Sub(t.goodSince) >= time.Duration(r.Clear)*time.Minute
	}
	return t.goodRun >= r.Clear
}

func (e *AlertEngine) openLocked(now time.Time, key string, s alertSample, r core.RuleView, notes []alertNote) []alertNote {
	var a *Alert
	for _, c := range e.alerts { // back within the hour: the same alert again
		if c.Closed != 0 && c.Rule == s.Rule && c.Subject == s.Subject && now.Unix()-c.Closed < int64(alertFlapWindow/time.Second) {
			a = c
			break
		}
	}
	if a == nil {
		a = &Alert{ID: newAlertID(), Rule: s.Rule, Title: r.Title, Subject: s.Subject, Node: e.node}
		e.alerts[a.ID] = a
	}
	a.Count++
	e.opened++
	a.Opened, a.Closed = now.Unix(), 0
	a.Severity, a.Message, a.Value, a.Detail = r.Severity, s.Message, s.Value, s.Detail
	a.Recovering, a.Acked, a.AckedBy, a.AckedAt, a.Resolution, a.ResolvedBy = false, false, "", 0, "", ""
	if !e.silencedLocked(a, now) {
		a.Notified = now.Unix()
		notes = append(notes, alertNote{"open", *a})
	}
	return notes
}

func (e *AlertEngine) closeKeyLocked(now time.Time, key, how, by string, notes []alertNote) []alertNote {
	if a := e.openAlertLocked(key); a != nil {
		return e.closeAlertLocked(now, a, how, by, notes)
	}
	return notes
}

func (e *AlertEngine) closeAlertLocked(now time.Time, a *Alert, how, by string, notes []alertNote) []alertNote {
	a.Closed, a.Recovering, a.Resolution, a.ResolvedBy = now.Unix(), false, how, by
	if !e.silencedLocked(a, now) {
		notes = append(notes, alertNote{"resolved", *a})
	}
	if t := e.tracks[a.Rule+"|"+a.Subject]; t != nil && how == "manual" {
		t.badRun, t.hist = 0, nil // a manual close starts the count again, so it reopens only if the condition goes on
	}
	return notes
}

func (e *AlertEngine) trimLocked(now time.Time) {
	cut := now.Add(-alertKeepDays * 24 * time.Hour).Unix()
	var closed []*Alert
	for id, a := range e.alerts {
		if a.Closed != 0 {
			if a.Closed < cut {
				delete(e.alerts, id)
				continue
			}
			closed = append(closed, a)
		}
	}
	if len(closed) > alertKeepMax {
		sort.Slice(closed, func(i, j int) bool { return closed[i].Closed < closed[j].Closed })
		for _, a := range closed[:len(closed)-alertKeepMax] {
			delete(e.alerts, a.ID)
		}
	}
	live := e.silences[:0]
	for _, s := range e.silences {
		if s.Until > now.Unix()-3600 { // kept for an hour after it ran out, so the list can say so
			live = append(live, s)
		}
	}
	e.silences = live
}

// ── telling people ───────────────────────────────────────────────────────────

func (e *AlertEngine) notify(cfg *core.AlertsConfig, notes []alertNote) {
	for _, n := range notes {
		a := n.a
		line := fmt.Sprintf("alert %s: [%s] %s — %s (%s)", n.event, a.Severity, a.Title, a.Message, e.node)
		switch {
		case n.event == "resolved":
			core.Infof("%s", line)
		case a.Severity == "info":
			core.Infof("%s", line)
		default:
			core.Warnf("%s", line)
		}
		if cfg == nil {
			continue
		}
		for _, hook := range cfg.Hooks() {
			if !hook.SeverityOK(a.Severity) {
				continue
			}
			body := alertWebhookBody(n.event, a, e.node)
			go func(hook core.AlertWebhook) {
				if err := e.send(hook, body); err != nil && time.Since(e.lastErrAt()) > time.Minute {
					e.setLastErr()
					core.Warnf("alerts: the webhook %s did not take the message: %v", hook.Label(), err)
				}
			}(hook)
		}
		if cfg.Email.Ready() && cfg.Email.SeverityOK(a.Severity) {
			subject, body := alertMailText(n.event, a, e.node, e.mailInfo(cfg, a))
			e.queueMail(*cfg.Email, subject, body)
		}
	}
}

// queueMail sends alert mail one message at a time, in the order the alerts came (a "resolved" never overtakes its "opened"), in the
// background: a slow mail server holds up the mail and nothing else.  A queue that is full (a server down through a storm of alerts)
// drops the newest.
func (e *AlertEngine) queueMail(c core.AlertEmail, subject string, body mailBody) {
	e.mailOnce.Do(func() {
		e.mailQ = make(chan mailJob, 200)
		go func() {
			for j := range e.mailQ {
				e.mailMu.Lock()
				err := e.mail(j.c, j.subject, j.body)
				e.mailMu.Unlock()
				if err != nil && time.Since(e.lastMailErrAt()) > time.Minute {
					e.setLastMailErr()
					core.Warnf("alerts: the mail was not sent: %v", err)
				}
			}
		}()
	})
	select {
	case e.mailQ <- mailJob{c, subject, body}:
	default:
		core.Warnf("alerts: %d mails are waiting for the mail server: this one is dropped", cap(e.mailQ))
	}
}

type mailJob struct {
	c       core.AlertEmail
	subject string
	body    mailBody
}

func (e *AlertEngine) lastMailErrAt() time.Time {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.lastMailErr
}
func (e *AlertEngine) setLastMailErr()      { e.mu.Lock(); e.lastMailErr = time.Now(); e.mu.Unlock() }
func (e *AlertEngine) lastErrAt() time.Time { e.mu.Lock(); defer e.mu.Unlock(); return e.lastErr }
func (e *AlertEngine) setLastErr()          { e.mu.Lock(); e.lastErr = time.Now(); e.mu.Unlock() }

func alertWebhookBody(event string, a Alert, node string) []byte {
	text := fmt.Sprintf("[%s] %s — %s (%s)", a.Severity, a.Title, a.Message, node)
	for _, d := range a.Detail {
		text += "\n- " + d
	}
	switch event {
	case "resolved":
		text = "RESOLVED " + text
	case "repeat":
		text = "STILL OPEN " + text
	}
	m := map[string]any{"event": event, "text": text, "content": text, "node": node, "severity": a.Severity, "rule": a.Rule,
		"title": a.Title, "subject": a.Subject, "message": a.Message, "opened": a.Opened, "count": a.Count}
	if len(a.Detail) > 0 {
		m["detail"] = a.Detail
	}
	if a.Closed != 0 {
		m["closed"] = a.Closed
		m["duration_seconds"] = a.Closed - a.Opened
		m["resolution"] = a.Resolution
	}
	b, _ := json.Marshal(m)
	return b
}

func postWebhook(h core.AlertWebhook, body []byte) error {
	req, err := newJSONPost(h.URL, body)
	if err != nil {
		return err
	}
	cl := core.Ipv4FirstClient(10 * time.Second)
	if t, ok := cl.Transport.(*http.Transport); ok && h.Insecure {
		t.TLSClientConfig = &tls.Config{InsecureSkipVerify: true, MinVersion: tls.VersionTLS12}
	}
	resp, err := cl.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode/100 != 2 {
		return fmt.Errorf("%s answered %s", req.URL.Host, resp.Status)
	}
	return nil
}

// ── what the pages ask for ───────────────────────────────────────────────────

// alertBefore is the order of the Alerts page: newest first, and alerts opened in the same second by
// node, rule, subject and ID, so that the list comes out the same on every poll (e.alerts is a map).
func alertBefore(a, b Alert) bool {
	if a.Opened != b.Opened {
		return a.Opened > b.Opened
	}
	if a.Node != b.Node {
		return a.Node < b.Node
	}
	if a.Rule != b.Rule {
		return a.Rule < b.Rule
	}
	if a.Subject != b.Subject {
		return a.Subject < b.Subject
	}
	return a.ID < b.ID
}

// AlertView is the Monitor ▸ Alerts page's data.
type AlertView struct {
	Node     string          `json:"node"`
	Now      int64           `json:"now"`
	Alerts   []Alert         `json:"alerts"`
	Silences []Silence       `json:"silences"`
	Rules    []core.RuleView `json:"rules"`
}

// View is the list with the closed alerts.
func (e *AlertEngine) View() AlertView { return e.view(true) }

func (e *AlertEngine) view(closed bool) AlertView {
	now := e.now()
	cfg := e.cfg()
	t0 := time.Now()
	holder, _ := e.phase.Load().(string)
	e.mu.Lock()
	defer e.mu.Unlock()
	if d := time.Since(t0); d >= 500*time.Millisecond {
		core.Warnf("alerts: a list waited %s for the alerts lock (a round of checks was: %s)", d.Round(time.Millisecond), core.FirstNonEmpty(holder, "not running when it began"))
	}
	v := AlertView{Node: e.node, Now: now.Unix(), Alerts: []Alert{}, Silences: []Silence{}}
	for _, a := range e.alerts {
		if a.Closed != 0 && !closed {
			continue
		}
		c := *a
		if c.Closed == 0 {
			for _, s := range e.silences {
				if s.Until > now.Unix() && s.matches(a) && s.Until > c.Silenced {
					c.Silenced = s.Until
				}
			}
		}
		v.Alerts = append(v.Alerts, c)
	}
	sort.Slice(v.Alerts, func(i, j int) bool { return alertBefore(v.Alerts[i], v.Alerts[j]) })
	for _, s := range e.silences {
		if s.Until > now.Unix() {
			v.Silences = append(v.Silences, s)
		}
	}
	for _, d := range core.AlertDefs {
		v.Rules = append(v.Rules, cfg.Rule(d))
	}
	return v
}

// counts is the number of open alerts that are not silenced, and of those that someone has acknowledged, by severity.
func (e *AlertEngine) counts() (active, acked map[string]int, opened uint64) {
	now := e.now()
	active, acked = map[string]int{}, map[string]int{}
	e.mu.Lock()
	defer e.mu.Unlock()
	opened = e.opened
	for _, a := range e.alerts {
		if a.Closed != 0 || e.silencedLocked(a, now) {
			continue
		}
		if a.Acked {
			acked[a.Severity]++
		} else {
			active[a.Severity]++
		}
	}
	return
}

func (e *AlertEngine) find(id string) *Alert {
	if a := e.alerts[id]; a != nil {
		return a
	}
	return nil
}

// Ack sets or clears the acknowledgement of an open alert.
func (e *AlertEngine) Ack(id string, ack bool, by string) error {
	defer e.flush() // after the lock is let go
	e.mu.Lock()
	defer e.mu.Unlock()
	a := e.find(id)
	if a == nil || a.Closed != 0 {
		return errors.New("that alert is not open any more")
	}
	a.Acked = ack
	if ack {
		a.AckedBy, a.AckedAt = by, e.now().Unix()
	} else {
		a.AckedBy, a.AckedAt = "", 0
	}
	core.Infof("alerts: %q %s %q (%s)", by, map[bool]string{true: "acknowledged", false: "took back the acknowledgement of"}[ack], a.Title, a.Subject)
	e.saveLocked()
	return nil
}

// Silence keeps the alerts of this alert's rule and subject quiet for the given minutes (0 ends it).
func (e *AlertEngine) Silence(id string, minutes int, by string) error {
	if minutes < 0 || minutes > 60*24*90 {
		return errors.New("a silence lasts up to 90 days")
	}
	defer e.flush() // after the lock is let go
	e.mu.Lock()
	defer e.mu.Unlock()
	a := e.find(id)
	if a == nil {
		return errors.New("there is no such alert")
	}
	now := e.now().Unix()
	keep := e.silences[:0]
	for _, s := range e.silences {
		if !(s.Rule == a.Rule && s.Subject == a.Subject) {
			keep = append(keep, s)
		}
	}
	e.silences = keep
	if minutes > 0 {
		e.silences = append(e.silences, Silence{ID: newAlertID(), Rule: a.Rule, Subject: a.Subject, Until: now + int64(minutes)*60, By: by, Created: now})
		core.Infof("alerts: %q silenced %q (%s) for %d minutes, until %s", by, a.Title, a.Subject, minutes, time.Unix(now+int64(minutes)*60, 0).Format("2006-01-02 15:04:05"))
	} else {
		core.Infof("alerts: %q ended the silence of %q (%s)", by, a.Title, a.Subject)
	}
	e.saveLocked()
	return nil
}

// Resolve closes an alert by hand.  It opens again when the condition is still there and holds long enough again.
func (e *AlertEngine) Resolve(id, by string) error {
	e.mu.Lock()
	a := e.find(id)
	if a == nil || a.Closed != 0 {
		e.mu.Unlock()
		return errors.New("that alert is not open any more")
	}
	notes := e.closeAlertLocked(e.now(), a, "manual", by, nil)
	core.Infof("alerts: %q marked %q (%s) resolved", by, a.Title, a.Subject)
	e.saveLocked()
	cfg := e.cfg()
	e.mu.Unlock()
	e.flush()
	e.notify(cfg, notes)
	return nil
}

// Test sends a message so the settings can be tried.  target is "email" (the mail only), "webhook" (the webhooks only) or "" (both).
// mailNow and hookNow, when given, are the mail settings and the one webhook as they are on the page (not saved yet): they are tried
// instead of the saved ones.  It says what was sent.
func (e *AlertEngine) Test(by, target string, mailNow *core.AlertEmail, hookNow *core.AlertWebhook) ([]string, error) {
	cfg := e.cfg()
	var sent, errs []string
	a := Alert{Rule: "test", Title: "Test alert", Message: "This is a test from " + by, Severity: "info", Opened: e.now().Unix(), Count: 1}
	if target != "email" {
		hooks := cfg.Hooks()
		if hookNow != nil {
			hooks = []core.AlertWebhook{*hookNow}
		}
		for _, hook := range hooks {
			if err := hook.Check(); err != nil {
				errs = append(errs, "webhook: "+err.Error())
			} else if err := e.send(hook, alertWebhookBody("test", a, e.node)); err != nil {
				errs = append(errs, "webhook "+hook.Label()+": "+err.Error())
			} else {
				sent = append(sent, "webhook "+hook.Label())
			}
		}
	}
	m := mailNow
	if m == nil && cfg != nil {
		m = cfg.Email
	}
	if target != "webhook" && m != nil {
		c := *m
		c.To = append([]string(nil), m.To...)
		if err := c.Check(); err != nil {
			errs = append(errs, "mail: "+err.Error())
		} else {
			subject, body := alertMailText("test", a, e.node, e.mailInfo(cfg, a))
			e.mailMu.Lock()
			err := e.mail(c, subject, body)
			e.mailMu.Unlock()
			if err != nil {
				errs = append(errs, "mail: "+err.Error())
			} else {
				sent = append(sent, "mail to "+strings.Join(c.To, ", "))
			}
		}
	}
	if len(errs) > 0 {
		return sent, errors.New(strings.Join(errs, "; "))
	}
	if len(sent) == 0 {
		switch target {
		case "email":
			return nil, errors.New("there is no mail server to try")
		case "webhook":
			return nil, errors.New("there is no webhook to try")
		}
		return nil, errors.New("there is no webhook or mail server to try")
	}
	return sent, nil
}

func newJSONPost(u string, body []byte) (*http.Request, error) {
	req, err := http.NewRequest("POST", u, bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("User-Agent", "indir")
	return req, nil
}
