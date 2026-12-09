package device

import (
	"context"
	"crypto/x509"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"
)

// httpStub is a web server: /ok says "hello world", /bad answers 500, /moved 302, /host says the Host header it was asked with,
// and /query says the query.
func httpStub(t *testing.T, tls bool) (host string, port int) {
	t.Helper()
	mux := http.NewServeMux()
	mux.HandleFunc("/ok", func(w http.ResponseWriter, r *http.Request) { fmt.Fprint(w, "hello world") })
	mux.HandleFunc("/bad", func(w http.ResponseWriter, r *http.Request) { http.Error(w, "boom", 500) })
	mux.HandleFunc("/moved", func(w http.ResponseWriter, r *http.Request) { http.Redirect(w, r, "/ok", 302) })
	mux.HandleFunc("/host", func(w http.ResponseWriter, r *http.Request) { fmt.Fprint(w, "host="+r.Host) })
	mux.HandleFunc("/query", func(w http.ResponseWriter, r *http.Request) { fmt.Fprint(w, "q="+r.URL.RawQuery+" ua="+r.UserAgent()) })
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) { http.NotFound(w, r) })
	var s *httptest.Server
	if tls {
		s = httptest.NewTLSServer(mux)
	} else {
		s = httptest.NewServer(mux)
	}
	t.Cleanup(s.Close)
	h, p, _ := net.SplitHostPort(s.Listener.Addr().String())
	n, _ := strconv.Atoi(p)
	return h, n
}

func httpDev(host string, port int, insecure bool, o map[string]string) *httpCheck {
	return &httpCheck{d: Device{Name: "web", Platform: "http", Address: host, Port: port, Insecure: insecure, Options: o}}
}

func TestHTTPCheckJudgesTheAnswer(t *testing.T) {
	ctx := context.Background()
	host, port := httpStub(t, true)
	cases := []struct {
		name string
		opts map[string]string
		want string // "" is up, else what the error holds
	}{
		{"a page that is there", map[string]string{"path": "/ok"}, ""},
		{"the text is on the page", map[string]string{"path": "/ok", "expect": "hello"}, ""},
		{"the text is not", map[string]string{"path": "/ok", "expect": "goodbye"}, `no "goodbye"`},
		{"a missing page", nil, "404"},
		{"a server error", map[string]string{"path": "/bad"}, "500"},
		{"a server error that is expected", map[string]string{"path": "/bad", "status": "500"}, ""},
		{"a range", map[string]string{"path": "/bad", "status": "200-299,500-504"}, ""},
		{"a redirect is a right answer, and is not followed", map[string]string{"path": "/moved"}, ""},
		{"a redirect when only 200 is", map[string]string{"path": "/moved", "status": "200"}, "302"},
		{"the host header", map[string]string{"path": "/host", "host": "www.example.com", "expect": "host=www.example.com"}, ""},
		{"the query", map[string]string{"path": "/query?a=1&b=2", "expect": "q=a=1&b=2 ua=indir"}, ""},
		{"the certificate check off", map[string]string{"path": "/ok", "cert_days": "0"}, ""},
		{"HEAD", map[string]string{"path": "/ok", "method": "HEAD"}, ""},
	}
	for _, c := range cases {
		rtt, err := httpDev(host, port, true, c.opts).Reach(ctx)
		if c.want == "" {
			if err != nil || rtt <= 0 {
				t.Errorf("%s: %v %v", c.name, rtt, err)
			}
			continue
		}
		if err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: %v", c.name, err)
		}
		if rtt <= 0 {
			t.Errorf("%s: a wrong answer still has the time it took", c.name)
		}
	}
}

func TestHTTPCheckJudgesTheCertificate(t *testing.T) {
	o, _ := httpOptions(nil) // 14 days
	c := &httpCheck{}
	at := func(d time.Duration) httpAnswer {
		return httpAnswer{code: 200, status: "200 OK", cert: &x509.Certificate{NotAfter: time.Now().Add(d)}}
	}
	if err := c.judge(o, "https://x/", at(30*24*time.Hour), nil); err != nil {
		t.Errorf("30 days left: %v", err)
	}
	if err := c.judge(o, "https://x/", at(3*24*time.Hour), nil); err == nil || !strings.Contains(err.Error(), "certificate ends in 2 days") {
		t.Errorf("3 days left: %v", err)
	}
	if err := c.judge(o, "https://x/", at(-time.Hour), nil); err == nil || !strings.Contains(err.Error(), "certificate ended on") {
		t.Errorf("ended: %v", err)
	}
	o.certDays = 0
	if err := c.judge(o, "https://x/", at(-time.Hour), nil); err != nil {
		t.Errorf("the check is off: %v", err)
	}
	if err := c.judge(o, "https://x/", httpAnswer{code: 200, status: "200 OK"}, nil); err != nil {
		t.Errorf("plain http has no certificate: %v", err)
	}
}

func TestHTTPCheckPlainAndDefaults(t *testing.T) {
	ctx := context.Background()
	host, port := httpStub(t, false)
	if _, err := httpDev(host, port, false, map[string]string{"scheme": "http", "path": "/ok", "expect": "world"}).Reach(ctx); err != nil {
		t.Errorf("plain http: %v", err)
	}
	// nothing listens: no time, and an error that names the address
	l, _ := net.Listen("tcp", "127.0.0.1:0")
	closed := l.Addr().(*net.TCPAddr).Port
	l.Close()
	rtt, err := httpDev("127.0.0.1", closed, false, map[string]string{"scheme": "http"}).Reach(ctx)
	if err == nil || rtt != 0 || !strings.Contains(err.Error(), "no answer from http://127.0.0.1:") {
		t.Errorf("a closed port: %v %v", rtt, err)
	}
	// the certificate is checked unless the device skips it, and the error says what to do
	hostT, portT := httpStub(t, true)
	_, err = httpDev(hostT, portT, false, map[string]string{"path": "/ok"}).Reach(ctx)
	if err == nil || !strings.Contains(err.Error(), "Certificate setting") {
		t.Errorf("an untrusted certificate: %v", err)
	}
	k, tg := httpDev("10.0.0.2", 0, false, nil).ProbeAs()
	if k != "https GET" || tg != "https://10.0.0.2/" {
		t.Errorf("probe: %q %q", k, tg)
	}
	k, tg = httpDev("fd00::1", 8080, false, map[string]string{"scheme": "http", "path": "/health"}).ProbeAs()
	if k != "http GET" || tg != "http://[fd00::1]:8080/health" {
		t.Errorf("probe: %q %q", k, tg)
	}
}

func TestHTTPOptionsAreChecked(t *testing.T) {
	for name, o := range map[string]map[string]string{
		"scheme":         {"scheme": "ftp"},
		"path":           {"path": "health"},
		"a space":        {"path": "/a b"},
		"a fragment":     {"path": "/a#b"},
		"host":           {"host": "http://x"},
		"method":         {"method": "POST"},
		"status":         {"status": "20x"},
		"status range":   {"status": "300-200"},
		"status too big": {"status": "600"},
		"expect quotes":  {"expect": `a"b`},
		"expect on HEAD": {"method": "HEAD", "expect": "x"},
		"cert days":      {"cert_days": "-1"},
		"unknown":        {"timeout": "5"},
	} {
		if _, err := httpOptions(o); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
	if _, err := httpOptions(map[string]string{"scheme": "HTTP", "status": "200, 204,300-399", "method": "head", "backup_login": "x"}); err != nil {
		t.Errorf("a good set: %v", err)
	}
	if !NoLogin("http") {
		t.Error("an HTTP check needs no login")
	}
	d := Device{Name: "w", Platform: "http", Address: "10.0.0.2", Options: map[string]string{"path": "nope"}}
	if _, err := Open(d, Credential{}); err != nil {
		t.Logf("open: %v", err) // the options are checked when the device is saved and when it is asked, not when it is opened
	}
}
