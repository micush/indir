package main

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"indir/internal/core"
)

func TestMailPage(t *testing.T) {
	a := testAlert()
	a.Rule = "device_down"
	a.Subject = "n<1>"
	a.Title = "<script>alert(1)</script> & co"
	a.Message = `n<1> is not answering: x "y" <b>z</b>`
	a.Detail = []string{"<i>d</i> (10.0.0.1)"}
	_, body := alertMailText("open", a, "node<2>", mailInfo{Link: `https://n:1/#devices/"><img>`})
	for _, bad := range []string{"<script>", "<b>z</b>", "n<1>", "node<2>", "<i>d", "<img>"} {
		if strings.Contains(body.HTML, bad) {
			t.Errorf("not escaped: %s", bad)
		}
	}
	for _, want := range []string{"&lt;script&gt;", "CRITICAL", "#d93025", "n&lt;1&gt; is not answering."} {
		if !strings.Contains(body.HTML, want) {
			t.Errorf("page has no %q", want)
		}
	}
	if strings.Contains(body.HTML, "%!") || strings.Contains(body.Text, "%!") {
		t.Error("a format gone wrong")
	}
	a = testAlert()
	a.Closed, a.Resolution = a.Opened+740, "cleared"
	subj, body := alertMailText("resolved", a, "n", mailInfo{Value: true, Unit: "% full"})
	if !strings.HasPrefix(subj, "🟢 Resolved: lptxindir02") || !strings.Contains(subj, "after 12 minutes") || !strings.Contains(body.HTML, "#188038") ||
		!strings.Contains(body.Text, "Back to normal after 12 minutes.") || strings.Contains(body.Text, "Now ") {
		t.Errorf("resolved: %q %q", subj, body.Text)
	}
	a.Resolution, a.ResolvedBy = "manual", "bob"
	if _, b := alertMailText("resolved", a, "n", mailInfo{}); !strings.Contains(b.Text, "Marked as resolved by bob") {
		t.Errorf("manual: %q", b.Text)
	}
}

// Every rule makes a mail that names something, and a rule with a limit says the value and the limit.
func TestMailEveryRule(t *testing.T) {
	e := &AlertEngine{gui: func() string { return "https://n1:11161" }}
	for _, d := range core.AlertDefs {
		subject := ""
		if d.Subject != "" {
			subject = "sw1"
		}
		a := Alert{Rule: d.ID, Title: d.Title, Subject: subject, Severity: d.Sev, Message: "sw1: something", Value: 95, Opened: 1_700_000_000, Count: 1}
		for _, ev := range []string{"open", "repeat"} {
			s, b := alertMailText(ev, a, "n1", e.mailInfo(nil, a))
			if !strings.Contains(s, d.Title) || !strings.Contains(b.HTML, "https://n1:11161/#") || strings.Contains(b.HTML+b.Text, "%!") {
				t.Errorf("%s: %q", d.ID, s)
			}
			if (d.Kind == "value") != strings.Contains(b.Text, "Alerts "+map[bool]string{true: "below", false: "above"}[d.Below]) {
				t.Errorf("%s: value and limit: %q", d.ID, b.Text)
			}
		}
	}
	a := Alert{Rule: "device_interface_down", Subject: "sw1/a Gi1/0/1", Severity: "warning"}
	if l := e.mailInfo(nil, a).Link; l != "https://n1:11161/#devices/sw1%2Fa" {
		t.Errorf("link %q", l)
	}
}

func TestMailLongList(t *testing.T) {
	a := testAlert()
	for i := range 60 {
		a.Detail = append(a.Detail, fmt.Sprintf("dev%02d (10.0.0.%d)", i, i))
	}
	_, b := alertMailText("open", a, "n", mailInfo{})
	if strings.Contains(b.HTML, "dev25") || !strings.Contains(b.HTML, "and 35 more") || !strings.Contains(b.Text, "dev59") {
		t.Error("the page is cut at 25 lines and says so; the text has all")
	}
}

func TestMailWords(t *testing.T) {
	for s, want := range map[int64]string{-3: "0 seconds", 1: "1 second", 59: "59 seconds", 740: "12 minutes", 3599: "59 minutes", 3600: "1 hour", 22140: "6 h 9 min", 86400: "1 day", 270000: "3 days 3 h"} {
		if g := mailDur(s); g != want {
			t.Errorf("%d: %q, want %q", s, g, want)
		}
	}
	for _, c := range []struct{ rule, subject, msg, who, what, reason string }{
		{"device_down", "sw1", "sw1 is not answering: login: refused", "sw1", "sw1 is not answering.", "login: refused"},
		{"device_session_down", "sw1 BGP 10.0.0.1", "sw1: BGP 10.0.0.1 is idle", "sw1", "BGP 10.0.0.1 is idle.", ""},
		{"disk_full", "/var", "/var is 93% full", "node", "/var is 93% full.", ""},
		{"cpu_high", "", "CPU is at 97%", "node", "CPU is at 97%.", ""},
		{"gateway_down", "HQ", "gateway HQ is down: no node answers; every device has another gateway", "HQ", "HQ is down.", "no node answers; every device has another gateway"},
		{"backup_failed", "", "the last backup failed: disk full", "node", "The last backup failed.", "disk full"},
	} {
		a := Alert{Rule: c.rule, Subject: c.subject, Message: c.msg}
		who, _ := mailAbout(a, "node")
		what, reason := mailSentence(a, who)
		if who != c.who || what != c.what || reason != c.reason {
			t.Errorf("%s: %q %q %q", c.rule, who, what, reason)
		}
	}
}

func TestGUIAddress(t *testing.T) {
	guiName.name, guiName.at = "n1.example.com", time.Now()
	defer func() { guiName.name = "" }()
	w := func(listen, base string) core.WebConfig {
		c := core.WebConfig{Listen: listen}
		c.BaseURL = base
		return c
	}
	for _, c := range []struct{ listen, base, want string }{
		{":11161", "", "https://n1.example.com:11161"}, {"0.0.0.0:443", "", "https://n1.example.com"}, {"127.0.0.1:11161", "", ""}, {"", "", ""},
		{":11161", "https://indir.example.com/", "https://indir.example.com"},
	} {
		if g := guiAddress(w(c.listen, c.base), "n1"); g != c.want {
			t.Errorf("%+v: %q", c, g)
		}
	}
}
