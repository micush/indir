package main

import (
	"bufio"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/base64"
	"encoding/pem"
	"io"
	"math/big"
	"mime"
	"mime/multipart"
	"net"
	"net/mail"
	"strings"
	"sync"
	"testing"
	"time"

	"indir/internal/core"
)

// fakeSMTP is a mail server that keeps what it was sent.
type fakeSMTP struct {
	ln       net.Listener
	mu       sync.Mutex
	from     string
	rcpt     []string
	data     string
	authed   string // what the login was: mechanism user:pass
	tlsSeen  bool
	starttl  bool
	implicit bool
	mech     string // AUTH line to offer
	cert     tls.Certificate
}

func selfSigned(t *testing.T) tls.Certificate {
	k, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	tpl := &x509.Certificate{SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "localhost"}, NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(time.Hour), DNSNames: []string{"localhost"}, IPAddresses: []net.IP{net.ParseIP("127.0.0.1")}}
	der, err := x509.CreateCertificate(rand.Reader, tpl, tpl, &k.PublicKey, k)
	if err != nil {
		t.Fatal(err)
	}
	kb, _ := x509.MarshalECPrivateKey(k)
	c, err := tls.X509KeyPair(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}), pem.EncodeToMemory(&pem.Block{Type: "EC PRIVATE KEY", Bytes: kb}))
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func newFakeSMTP(t *testing.T, starttls, implicit bool, mech string) *fakeSMTP {
	f := &fakeSMTP{starttl: starttls, implicit: implicit, mech: mech, cert: selfSigned(t)}
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	f.ln = ln
	t.Cleanup(func() { ln.Close() })
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			go f.serve(c)
		}
	}()
	return f
}

func (f *fakeSMTP) serve(c net.Conn) {
	defer c.Close()
	c.SetDeadline(time.Now().Add(10 * time.Second))
	cfg := &tls.Config{Certificates: []tls.Certificate{f.cert}}
	if f.implicit {
		c = tls.Server(c, cfg)
		f.mu.Lock()
		f.tlsSeen = true
		f.mu.Unlock()
	}
	r := bufio.NewReader(c)
	w := func(s string) { io.WriteString(c, s+"\r\n") }
	w("220 fake ESMTP")
	for {
		line, err := r.ReadString('\n')
		if err != nil {
			return
		}
		line = strings.TrimRight(line, "\r\n")
		up := strings.ToUpper(line)
		switch {
		case strings.HasPrefix(up, "EHLO"):
			w("250-fake")
			if f.starttl && !f.tlsSeen {
				w("250-STARTTLS")
			}
			if f.mech != "" {
				w("250-AUTH " + f.mech)
			}
			w("250 8BITMIME")
		case up == "STARTTLS":
			w("220 go")
			c = tls.Server(c, cfg)
			r = bufio.NewReader(c)
			w = func(s string) { io.WriteString(c, s+"\r\n") }
			f.mu.Lock()
			f.tlsSeen = true
			f.mu.Unlock()
		case strings.HasPrefix(up, "AUTH PLAIN"):
			b, _ := base64.StdEncoding.DecodeString(strings.TrimSpace(line[len("AUTH PLAIN"):]))
			f.mu.Lock()
			f.authed = "PLAIN " + strings.ReplaceAll(string(b), "\x00", ":")
			f.mu.Unlock()
			w("235 ok")
		case up == "AUTH LOGIN":
			w("334 " + base64.StdEncoding.EncodeToString([]byte("Username:")))
			u, _ := r.ReadString('\n')
			w("334 " + base64.StdEncoding.EncodeToString([]byte("Password:")))
			p, _ := r.ReadString('\n')
			ub, _ := base64.StdEncoding.DecodeString(strings.TrimSpace(u))
			pb, _ := base64.StdEncoding.DecodeString(strings.TrimSpace(p))
			f.mu.Lock()
			f.authed = "LOGIN " + string(ub) + ":" + string(pb)
			f.mu.Unlock()
			w("235 ok")
		case strings.HasPrefix(up, "MAIL FROM:"):
			f.mu.Lock()
			f.from = line[len("MAIL FROM:"):]
			f.mu.Unlock()
			w("250 ok")
		case strings.HasPrefix(up, "RCPT TO:"):
			f.mu.Lock()
			f.rcpt = append(f.rcpt, line[len("RCPT TO:"):])
			f.mu.Unlock()
			w("250 ok")
		case up == "DATA":
			w("354 go")
			var b strings.Builder
			for {
				l, err := r.ReadString('\n')
				if err != nil || l == ".\r\n" {
					break
				}
				b.WriteString(l)
			}
			f.mu.Lock()
			f.data = b.String()
			f.mu.Unlock()
			w("250 queued")
		case up == "QUIT":
			w("221 bye")
			return
		default:
			w("250 ok")
		}
	}
}

func (f *fakeSMTP) addr() string { return f.ln.Addr().String() }

func testAlert() Alert {
	return Alert{Rule: "node_down", Title: "Node down", Subject: "lptxindir02", Severity: "critical", Message: "no answer for 3 checks — é", Opened: 1_700_000_000, Count: 1}
}

func TestSendAlertMailOverTheWire(t *testing.T) {
	cases := []struct {
		name     string
		starttls bool
		implicit bool
		sec      string
		mech     string
		user     string
		want     string
	}{
		{"none, no login", false, false, "none", "", "", ""},
		{"starttls, plain login", true, false, "starttls", "PLAIN LOGIN", "bob", "PLAIN :bob:pw"},
		{"tls, login (LOGIN only)", false, true, "tls", "LOGIN", "bob", "LOGIN bob:pw"},
		{"none, login in the clear", false, false, "none", "PLAIN", "bob", "PLAIN :bob:pw"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			f := newFakeSMTP(t, c.starttls, c.implicit, c.mech)
			cfg := core.AlertEmail{Server: f.addr(), Security: c.sec, Username: c.user, Password: "pw", From: "indir@example.com", To: []string{"a@example.com", "b@example.com"}, Insecure: true}
			subj, body := alertMailText("opened", testAlert(), "node1")
			if err := sendAlertMail(cfg, subj, body); err != nil {
				t.Fatal(err)
			}
			f.mu.Lock()
			defer f.mu.Unlock()
			if f.authed != c.want {
				t.Errorf("login %q, want %q", f.authed, c.want)
			}
			if c.sec != "none" && !f.tlsSeen {
				t.Error("the connection was not encrypted")
			}
			if !strings.Contains(f.from, "indir@example.com") || len(f.rcpt) != 2 {
				t.Errorf("from %q to %v", f.from, f.rcpt)
			}
			m, err := mail.ReadMessage(strings.NewReader(f.data))
			if err != nil {
				t.Fatal(err)
			}
			s, _ := new(mime.WordDecoder).DecodeHeader(m.Header.Get("Subject"))
			if !strings.Contains(s, "[critical] Node down") || !strings.Contains(s, "lptxindir02") {
				t.Errorf("subject %q", s)
			}
			if m.Header.Get("Date") == "" || m.Header.Get("Message-ID") == "" || !strings.Contains(m.Header.Get("To"), "b@example.com") {
				t.Errorf("headers: %v", m.Header)
			}
			mt, params, err := mime.ParseMediaType(m.Header.Get("Content-Type"))
			if err != nil || mt != "multipart/alternative" {
				t.Fatalf("content type %q %v", mt, err)
			}
			parts := map[string]string{}
			mr := multipart.NewReader(m.Body, params["boundary"])
			for {
				p, err := mr.NextPart()
				if err != nil {
					break
				}
				raw, _ := io.ReadAll(base64.NewDecoder(base64.StdEncoding, p))
				ct, _, _ := mime.ParseMediaType(p.Header.Get("Content-Type"))
				parts[ct] = string(raw)
			}
			if !strings.Contains(parts["text/plain"], "no answer for 3 checks — é") || !strings.Contains(parts["text/plain"], "Severity:") {
				t.Errorf("text part %q", parts["text/plain"])
			}
			if h := parts["text/html"]; !strings.Contains(h, "#d93025") || !strings.Contains(h, "Node down") || !strings.Contains(h, "no answer for 3 checks — é") {
				t.Errorf("html part %q", h)
			}
		})
	}
}

func TestSendAlertMailRefusals(t *testing.T) {
	f := newFakeSMTP(t, false, false, "")
	cfg := core.AlertEmail{Server: f.addr(), Security: "starttls", From: "indir@example.com", To: []string{"a@example.com"}, Insecure: true}
	if err := sendAlertMail(cfg, "s", mailBody{Text: "b"}); err == nil || !strings.Contains(err.Error(), "STARTTLS") {
		t.Errorf("a server without STARTTLS: %v", err)
	}
	f = newFakeSMTP(t, false, false, "CRAM-MD5")
	cfg = core.AlertEmail{Server: f.addr(), Security: "none", Username: "u", Password: "p", From: "indir@example.com", To: []string{"a@example.com"}}
	if err := sendAlertMail(cfg, "s", mailBody{Text: "b"}); err == nil || !strings.Contains(err.Error(), "offers no login") {
		t.Errorf("a login it cannot make: %v", err)
	}
	cfg.Server = "127.0.0.1:1"
	if err := sendAlertMail(cfg, "s", mailBody{Text: "b"}); err == nil {
		t.Error("nobody listens: no error")
	}
}

func TestAlertMailHeaderInjection(t *testing.T) {
	a := testAlert()
	a.Title = "x\r\nBcc: evil@example.com"
	subj, bd := alertMailText("opened", a, "n")
	_ = bd
	if strings.ContainsAny(subj, "\r\n") {
		t.Errorf("subject %q", subj)
	}
	msg := string(alertMailMessage(core.AlertEmail{From: "indir@example.com", To: []string{"a@example.com"}}, subj, mailBody{Text: "b"}, time.Now()))
	if strings.Contains(strings.SplitN(msg, "\r\n\r\n", 2)[0], "\r\nBcc:") {
		t.Errorf("header injected: %q", msg)
	}
}

func TestAlertEmailValidate(t *testing.T) {
	ok := core.AlertsConfig{Email: &core.AlertEmail{Server: "mail.example.com:2525", From: "Indir <indir@example.com>", To: []string{"A <a@example.com>", "b@example.com"}, MinSeverity: "warning"}}
	if err := ok.Validate(); err != nil {
		t.Fatal(err)
	}
	if ok.Email.To[0] != "a@example.com" || ok.Email.Security != "starttls" {
		t.Errorf("not tidied: %+v", ok.Email)
	}
	for name, m := range map[string]core.AlertEmail{
		"scheme":   {Server: "smtp://x", From: "a@b.c", To: []string{"a@b.c"}},
		"port":     {Server: "x:99999", From: "a@b.c", To: []string{"a@b.c"}},
		"from":     {Server: "x", From: "nobody", To: []string{"a@b.c"}},
		"no to":    {Server: "x", From: "a@b.c"},
		"bad to":   {Server: "x", From: "a@b.c", To: []string{"nope"}},
		"security": {Server: "x", From: "a@b.c", To: []string{"a@b.c"}, Security: "ssl"},
		"severity": {Server: "x", From: "a@b.c", To: []string{"a@b.c"}, MinSeverity: "loud"},
		"crlf":     {Server: "x", From: "a@b.c", To: []string{"a@b.c"}, Username: "u\r\nX"},
	} {
		c := core.AlertsConfig{Email: &m}
		if err := c.Validate(); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
	empty := core.AlertsConfig{Email: &core.AlertEmail{}}
	if err := empty.Validate(); err != nil || empty.Email != nil {
		t.Errorf("an empty block is dropped: %v %v", err, empty.Email)
	}
}

// An alert opening, repeating and resolving is mailed, but not below the severity chosen.
func TestAlertMailNotify(t *testing.T) {
	g := newAlertRig(t, "node_down", core.AlertRule{})
	g.cfg.Email = &core.AlertEmail{Server: "x", From: "a@b.c", To: []string{"a@b.c"}, MinSeverity: "critical"}
	var mu sync.Mutex
	var subjects []string
	g.e.mail = func(c core.AlertEmail, s string, b mailBody) error {
		mu.Lock()
		subjects = append(subjects, s)
		mu.Unlock()
		return nil
	}
	g.e.notify(g.cfg, []alertNote{{event: "opened", a: Alert{Severity: "warning", Title: "w"}}, {event: "opened", a: Alert{Severity: "critical", Title: "c"}}, {event: "resolved", a: Alert{Severity: "critical", Title: "c"}}})
	time.Sleep(50 * time.Millisecond)
	mu.Lock()
	defer mu.Unlock()
	if len(subjects) != 2 || !strings.Contains(subjects[0], "[critical] c") || !strings.HasPrefix(subjects[1], "RESOLVED") {
		t.Errorf("mailed %q", subjects)
	}
}

func TestAlertTestSendsBoth(t *testing.T) {
	g := newAlertRig(t, "node_down", core.AlertRule{})
	got := 0
	g.e.mail = func(c core.AlertEmail, s string, b mailBody) error { got++; return nil }
	now := &core.AlertEmail{Server: "x", From: "a@b.c", To: []string{"Bob <b@b.c>"}}
	sent, err := g.e.Test("me", "", now, nil)
	if err != nil || got != 1 || len(sent) != 2 || !strings.Contains(sent[1], "b@b.c") {
		t.Errorf("sent %v err %v mails %d", sent, err, got)
	}
	g.cfg.Webhooks = nil
	g.e.mail = func(core.AlertEmail, string, mailBody) error { return io.ErrUnexpectedEOF }
	if _, err := g.e.Test("me", "", now, nil); err == nil || !strings.Contains(err.Error(), "mail:") {
		t.Errorf("a refused mail is reported: %v", err)
	}
	if _, err := g.e.Test("me", "", &core.AlertEmail{}, nil); err == nil {
		t.Error("nothing to try")
	}
}

func TestAlertMailHTML(t *testing.T) {
	a := testAlert()
	a.Title = "<script>alert(1)</script> & co"
	a.Message = `x "y" <b>z</b>`
	h := alertMailHTML("opened", a, "n<1>")
	for _, bad := range []string{"<script>", "<b>z</b>", "n<1>"} {
		if strings.Contains(h, bad) {
			t.Errorf("not escaped: %s", bad)
		}
	}
	if !strings.Contains(h, "&lt;script&gt;") || !strings.Contains(h, "CRITICAL") {
		t.Error("title or badge missing")
	}
	a.Closed, a.Resolution = a.Opened+125, "cleared"
	r := alertMailHTML("resolved", a, "n")
	if !strings.Contains(r, "#188038") || !strings.Contains(r, "RESOLVED") || !strings.Contains(r, "2m5s") || !strings.Contains(r, "cleared") {
		t.Error("resolved mail: green band, RESOLVED, how long, how")
	}
	if w := alertMailHTML("opened", Alert{Severity: "warning", Title: "t"}, "n"); !strings.Contains(w, "#e37400") {
		t.Error("warning colour")
	}
}
