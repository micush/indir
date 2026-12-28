package main

import (
	"bytes"
	"crypto/tls"
	"io"
	"net"
	"net/http"
	"strconv"
	"strings"
	"testing"
	"time"

	"indir/internal/core"
	"indir/internal/mcp"
)

// /speedtest is on the gateways' addresses only, when it is switched on, without a login, and also with the console off there.
func TestSpeedTestOnGatewayAddress(t *testing.T) {
	e, _ := mcpEnv(t, "127.0.0.1 rw")
	free, _ := net.Listen("tcp", "127.0.0.1:0")
	port := free.Addr().(*net.TCPAddr).Port
	free.Close()
	sup := e.ws.Status.Sup()
	set := func(c *core.SpeedTestConfig) { sup.Mu.Lock(); sup.Dc.Settings.SpeedTest = c; sup.Mu.Unlock() }
	sup.Mu.Lock()
	sup.Dc.Groups = []core.GroupConfig{{GroupID: 7, VIP4: "127.0.0.77/8"}}
	sup.Dc.Settings.MCPPort = port
	sup.Mu.Unlock()
	m := mcp.NewMCPListeners(e.ws)
	m.Start()
	defer m.Stop()
	client := func(from string) *http.Client {
		d := &net.Dialer{LocalAddr: &net.TCPAddr{IP: net.ParseIP(from)}}
		return &http.Client{Transport: &http.Transport{DialContext: d.DialContext, TLSClientConfig: &tls.Config{InsecureSkipVerify: true}, ForceAttemptHTTP2: true, DisableKeepAlives: true}, Timeout: 30 * time.Second}
	}
	base := "https://127.0.0.77:" + strconv.Itoa(port)
	do := func(from, method, p string, body io.Reader, hdr ...string) (*http.Response, []byte) {
		t.Helper()
		q, _ := http.NewRequest(method, base+p, body)
		for i := 0; i+1 < len(hdr); i += 2 {
			q.Header.Set(hdr[i], hdr[i+1])
		}
		r, err := client(from).Do(q)
		if err != nil {
			t.Fatal(err)
		}
		defer r.Body.Close()
		b, _ := io.ReadAll(r.Body)
		return r, b
	}
	const me, other = "127.0.0.1", "127.0.0.2"
	if r, _ := do(me, "GET", "/speedtest/", nil); r.StatusCode != 404 || r.ProtoMajor != 2 {
		t.Fatalf("switched off: %d %s", r.StatusCode, r.Proto)
	}
	set(&core.SpeedTestConfig{Enabled: true, MaxTests: 1})
	off := false
	pol := *e.ws.Policy.Load()
	pol.GatewayGUI = &off
	e.ws.Policy.Store(&pol)
	r, b := do(me, "GET", "/speedtest", nil)
	if r.StatusCode != 200 || r.ProtoMajor != 1 || !bytes.Contains(b, []byte("app.js")) || r.Header.Get("Set-Cookie") != "" {
		t.Fatalf("the page: %d %s", r.StatusCode, r.Proto)
	}
	if bytes.Contains(b, []byte("onclick=")) || bytes.Contains(b, []byte("<script>")) || !strings.Contains(r.Header.Get("Content-Security-Policy"), "script-src 'self';") {
		t.Fatal("the page has code of its own, or no policy against it")
	}
	for _, f := range []string{"app.js", "app.css", "darkmode.css", "theme.js", "LICENSE"} {
		if r, b := do(me, "GET", "/speedtest/"+f, nil); r.StatusCode != 200 || len(b) == 0 {
			t.Errorf("%s: %d", f, r.StatusCode)
		}
	}
	if _, b := do(me, "GET", "/speedtest/config.js", nil); !bytes.Contains(b, []byte("dlDuration = 12, ulDuration = 12, dlThreads = 6")) || bytes.Contains(b, []byte(me)) || !bytes.Contains(b, []byte(`var serverName = "`+core.SelfHost()+`";`)) {
		t.Errorf("config.js: %s", b)
	}
	for _, p := range []string{"/speedtest/../../VERSION", "/speedtest/%2e%2e/index.html", "/speedtest/README", "/speedtestx", "/speedtest/x/y"} {
		if r, _ := do(me, "GET", p, nil); r.StatusCode == 200 {
			t.Errorf("%s is served", p)
		}
	}
	if r, b := do(me, "GET", "/speedtest/downloading?n=0.5", nil); r.StatusCode != 200 || len(b) != 30<<20 || r.Header.Get("Content-Encoding") != "" {
		t.Fatalf("download: %d, %d bytes", r.StatusCode, len(b))
	}
	if r, _ := do(me, "POST", "/speedtest/upload", bytes.NewReader(make([]byte, 30<<20))); r.StatusCode != 200 {
		t.Fatalf("upload: %d", r.StatusCode)
	}
	if r, _ := do(me, "POST", "/speedtest/upload", nil, "Origin", "https://elsewhere.example"); r.StatusCode != 403 {
		t.Fatalf("a page elsewhere may upload: %d", r.StatusCode)
	}
	// one test at a time here: the second client waits, but can open the page
	if r, _ := do(other, "GET", "/speedtest/upload", nil); r.StatusCode != 503 {
		t.Fatalf("a second client: %d", r.StatusCode)
	}
	if r, _ := do(other, "GET", "/speedtest/", nil); r.StatusCode != 200 {
		t.Fatalf("the page for a second client: %d", r.StatusCode)
	}
	set(&core.SpeedTestConfig{Enabled: true, Allow: []string{me}})
	if r, _ := do(other, "GET", "/speedtest/", nil); r.StatusCode != 404 {
		t.Fatalf("a source not on the list: %d", r.StatusCode)
	}
	if r, _ := do(me, "GET", "/speedtest/", nil); r.StatusCode != 200 {
		t.Fatalf("a source on the list: %d", r.StatusCode)
	}
	// the node's own address has the console, not this
	if r, err := e.client.Get(e.ts.URL + "/speedtest/"); err != nil {
		t.Fatal(err)
	} else {
		r.Body.Close()
		if r.StatusCode != 404 {
			t.Fatalf("on the node's own address: %d", r.StatusCode)
		}
	}
}
