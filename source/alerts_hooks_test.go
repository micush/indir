package main

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"indir/internal/core"
)

// The single address of before the list becomes the list's first entry when it is saved.
func TestAlertWebhookMigratesAndValidates(t *testing.T) {
	c := core.AlertsConfig{Webhook: " https://hooks.example.com/a "}
	if err := c.Validate(); err != nil {
		t.Fatal(err)
	}
	if c.Webhook != "" || len(c.Webhooks) != 1 || c.Webhooks[0].URL != "https://hooks.example.com/a" || c.Webhooks[0].Name != "Webhook" {
		t.Errorf("not moved: %+v", c)
	}
	// an unsaved config of the old kind still posts
	if h := (&core.AlertsConfig{Webhook: "http://x/y"}).Hooks(); len(h) != 1 || h[0].URL != "http://x/y" {
		t.Errorf("hooks of the old kind: %v", h)
	}
	ok := core.AlertsConfig{Webhooks: []core.AlertWebhook{{Name: "chat", URL: "https://a.example/x", MinSeverity: "info"}, {}, {URL: "http://b.example/y", MinSeverity: "critical", Insecure: true}}}
	if err := ok.Validate(); err != nil || len(ok.Webhooks) != 2 || ok.Webhooks[0].MinSeverity != "" {
		t.Errorf("%v %+v", err, ok.Webhooks)
	}
	for name, w := range map[string]core.AlertWebhook{"scheme": {URL: "ftp://x/y"}, "nohost": {URL: "http://"}, "sev": {URL: "http://x/y", MinSeverity: "loud"}, "name": {Name: "a\\nb", URL: "http://x/y"}, "long": {URL: "http://x/" + strings.Repeat("a", 2100)}} {
		w.Name = strings.ReplaceAll(w.Name, "\\n", "\n")
		c := core.AlertsConfig{Webhooks: []core.AlertWebhook{w}}
		if err := c.Validate(); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
	many := core.AlertsConfig{}
	for i := 0; i < 21; i++ {
		many.Webhooks = append(many.Webhooks, core.AlertWebhook{URL: "http://x/y"})
	}
	if err := many.Validate(); err == nil {
		t.Error("21 webhooks accepted")
	}
	if e := (core.AlertsConfig{Webhooks: []core.AlertWebhook{{URL: "http://x/y"}}, Email: &core.AlertEmail{}}); e.Validate() != nil {
		t.Error("an empty mail block must not fail")
	}
}

// An alert goes to every webhook that wants its severity, each once.
func TestAlertGoesToEveryWebhook(t *testing.T) {
	g := newAlertRig(t, "node_down", core.AlertRule{})
	g.cfg.Webhooks = []core.AlertWebhook{{Name: "chat", URL: "http://a/x"}, {Name: "pager", URL: "http://b/y", MinSeverity: "critical"}, {Name: "log", URL: "http://c/z", MinSeverity: "warning"}}
	var mu sync.Mutex
	got := map[string]int{}
	g.e.send = func(h core.AlertWebhook, b []byte) error {
		mu.Lock()
		got[h.Name]++
		mu.Unlock()
		return nil
	}
	g.e.notify(g.cfg, []alertNote{{event: "opened", a: Alert{Severity: "warning", Title: "w"}}, {event: "opened", a: Alert{Severity: "critical", Title: "c"}}, {event: "opened", a: Alert{Severity: "info", Title: "i"}}})
	time.Sleep(50 * time.Millisecond)
	mu.Lock()
	defer mu.Unlock()
	if got["chat"] != 3 || got["pager"] != 1 || got["log"] != 2 {
		t.Errorf("deliveries: %v", got)
	}
}

// A webhook on a server with a self-signed certificate is posted to when told not to check it, and refused when it is not.
func TestPostWebhookCertificate(t *testing.T) {
	var mu sync.Mutex
	var body string
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		mu.Lock()
		body = string(b)
		mu.Unlock()
	}))
	defer srv.Close()
	if err := postWebhook(core.AlertWebhook{URL: srv.URL}, []byte(`{"a":1}`)); err == nil {
		t.Error("a self-signed certificate was accepted")
	}
	if err := postWebhook(core.AlertWebhook{URL: srv.URL, Insecure: true}, []byte(`{"a":1}`)); err != nil {
		t.Fatal(err)
	}
	mu.Lock()
	defer mu.Unlock()
	if body != `{"a":1}` {
		t.Errorf("body %q", body)
	}
	bad := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { http.Error(w, "no", 500) }))
	defer bad.Close()
	if err := postWebhook(core.AlertWebhook{URL: bad.URL}, nil); err == nil || !strings.Contains(err.Error(), "500") {
		t.Errorf("a refusal is reported: %v", err)
	}
}

func TestAlertTestTargets(t *testing.T) {
	g := newAlertRig(t, "node_down", core.AlertRule{})
	g.cfg.Webhooks = []core.AlertWebhook{{Name: "one", URL: "http://a/x"}, {Name: "two", URL: "http://b/y"}}
	g.cfg.Email = &core.AlertEmail{Server: "x", From: "a@b.c", To: []string{"a@b.c"}}
	var posted []string
	mails := 0
	g.e.send = func(h core.AlertWebhook, b []byte) error { posted = append(posted, h.Name); return nil }
	g.e.mail = func(core.AlertEmail, string, mailBody) error { mails++; return nil }
	if sent, err := g.e.Test("me", "webhook", nil, nil); err != nil || len(sent) != 2 || mails != 0 {
		t.Errorf("webhooks only: %v %v mails %d", sent, err, mails)
	}
	posted = nil
	if sent, err := g.e.Test("me", "webhook", nil, &core.AlertWebhook{Name: "new", URL: "https://c/z"}); err != nil || len(sent) != 1 || len(posted) != 1 || posted[0] != "new" {
		t.Errorf("the one on the page: %v %v %v", sent, err, posted)
	}
	posted = nil
	if sent, err := g.e.Test("me", "email", nil, nil); err != nil || len(sent) != 1 || len(posted) != 0 || mails != 1 {
		t.Errorf("mail only: %v %v %v %d", sent, err, posted, mails)
	}
	if _, err := g.e.Test("me", "webhook", nil, &core.AlertWebhook{URL: "nonsense"}); err == nil {
		t.Error("a bad address was posted to")
	}
	g.cfg.Webhooks = nil
	if _, err := g.e.Test("me", "webhook", nil, nil); err == nil || !strings.Contains(err.Error(), "no webhook") {
		t.Errorf("nothing to try: %v", err)
	}
	g.e.send = func(core.AlertWebhook, []byte) error { return io.ErrClosedPipe }
	if _, err := g.e.Test("me", "webhook", nil, &core.AlertWebhook{Name: "x", URL: "http://a/x"}); err == nil || !strings.Contains(err.Error(), "webhook x") {
		t.Errorf("a refusal names the webhook: %v", err)
	}
}
