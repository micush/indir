package web

import (
	"bytes"
	"crypto/rand"
	"encoding/json"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"net/netip"
	"path"
	"strconv"
	"strings"
	"sync"
	"time"

	"indir/internal/core"
)

// The speed test (OpenSpeedTest, webui/speedtest; its README says what was changed) at /speedtest on the gateways' addresses, without a
// login: Configure ▸ Settings ▸ Speed Test switches it on and says who may use it.  Its page asks for random bytes as fast as they come
// (downloading) and sends some that are thrown away (upload).  It knows nothing of sessions and reaches none of the API.

const (
	speedChunk    = 1 << 20
	speedDownload = 30 << 20 // one download; the page asks for the next until its time is over
	speedUpload   = 35 << 20 // the page sends 30 MB at a time
	speedReqTime  = 2 * time.Minute
	speedHold     = 10 * time.Second // a place is kept this long after a client's last request: between two parts of a test nothing is asked for
)

type speedClient struct {
	open int // requests being answered
	last time.Time
}

type SpeedTest struct {
	w       *WebServer
	random  func() []byte
	mu      sync.Mutex
	clients map[netip.Addr]*speedClient
}

func NewSpeedTest(w *WebServer) *SpeedTest {
	return &SpeedTest{w: w, clients: map[netip.Addr]*speedClient{},
		random: sync.OnceValue(func() []byte { b := make([]byte, speedChunk); rand.Read(b); return b })} // random: nothing on the way can pack it
}

// IsSpeedTest says whether a path is the speed test's.
func IsSpeedTest(p string) bool { return p == "/speedtest" || strings.HasPrefix(p, "/speedtest/") }

func speedFrom(remote string) netip.Addr {
	ap, _ := netip.ParseAddrPort(remote)
	return ap.Addr().Unmap().WithZone("")
}

// Allowed says whether the speed test is on for the client at this address (host:port).
func (s *SpeedTest) Allowed(remote string) bool {
	_, ok := s.w.Status.Sup().SpeedTest(speedFrom(remote))
	return ok
}

// take gives a client a place, or false when as many others are testing or it has more requests open than a test needs.
func (s *SpeedTest) take(a netip.Addr, c core.SpeedTestConfig) bool {
	now := time.Now()
	s.mu.Lock()
	defer s.mu.Unlock()
	for k, x := range s.clients {
		if x.open == 0 && now.Sub(x.last) > speedHold {
			delete(s.clients, k)
		}
	}
	x := s.clients[a]
	if x == nil {
		if len(s.clients) >= c.MaxTests {
			return false
		}
		x = &speedClient{}
		s.clients[a] = x
		core.Infof("speed test: started from %s", a)
	}
	if x.open >= 2*c.Connections+2 {
		return false
	}
	x.open++
	return true
}

func (s *SpeedTest) done(a netip.Addr) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if x := s.clients[a]; x != nil {
		x.open--
		x.last = time.Now()
	}
}

func (s *SpeedTest) ServeHTTP(rw http.ResponseWriter, r *http.Request) {
	from := speedFrom(r.RemoteAddr)
	cfg, ok := s.w.Status.Sup().SpeedTest(from)
	if !ok {
		http.NotFound(rw, r)
		return
	}
	h := rw.Header()
	// style attributes: the drawing and its needle have them
	h.Set("Content-Security-Policy", "default-src 'none'; script-src 'self'; style-src 'self' 'unsafe-inline'; img-src 'self' data:; "+
		"connect-src 'self'; base-uri 'none'; form-action 'none'; frame-ancestors 'none'")
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("X-Frame-Options", "DENY")
	h.Set("Referrer-Policy", "no-referrer")
	h.Set("Cross-Origin-Opener-Policy", "same-origin")
	h.Set("Cross-Origin-Resource-Policy", "same-origin")
	h.Set("Cache-Control", "no-store")
	if r.URL.Path == "/speedtest" {
		q := ""
		if r.URL.RawQuery != "" {
			q = "?" + r.URL.RawQuery
		}
		h.Set("Location", "/speedtest/"+q)
		rw.WriteHeader(http.StatusFound)
		return
	}
	name := strings.TrimPrefix(r.URL.Path, "/speedtest/")
	get := r.Method == http.MethodGet || r.Method == http.MethodHead
	switch {
	case name == "downloading" && get, name == "upload" && (get || r.Method == http.MethodPost):
		if !sameOrigin(r) || r.Header.Get("Sec-Fetch-Site") == "cross-site" {
			http.Error(rw, "cross-origin request refused", http.StatusForbidden)
			return
		}
		if !s.take(from, cfg) {
			h.Set("Retry-After", "5")
			http.Error(rw, "busy: another test is running", http.StatusServiceUnavailable)
			return
		}
		defer s.done(from)
		rc := http.NewResponseController(rw)
		rc.SetReadDeadline(time.Now().Add(speedReqTime))
		rc.SetWriteDeadline(time.Now().Add(speedReqTime))
		h.Set("Content-Type", "application/octet-stream")
		if name == "upload" {
			io.Copy(io.Discard, http.MaxBytesReader(rw, r.Body, speedUpload))
			h.Set("Content-Length", "0")
			return
		}
		h.Set("Content-Length", strconv.Itoa(speedDownload))
		if r.Method == http.MethodHead {
			return
		}
		for b, n := s.random(), 0; n < speedDownload; n += len(b) {
			if _, err := rw.Write(b); err != nil {
				return // the page breaks off what is still coming when its time is over
			}
		}
	case !get:
		http.Error(rw, "method not allowed", http.StatusMethodNotAllowed)
	case name == "config.js":
		h.Set("Content-Type", "text/javascript; charset=utf-8")
		host, _ := json.Marshal(core.SelfHost())
		fmt.Fprintf(rw, speedConfigJS, cfg.Seconds, cfg.Seconds, cfg.Connections, cfg.Connections, host)
	default:
		if name == "" {
			name = "index.html"
		}
		ctype := map[string]string{"index.html": "text/html; charset=utf-8", "app.js": "text/javascript; charset=utf-8", "theme.js": "text/javascript; charset=utf-8",
			"app.css": "text/css; charset=utf-8", "darkmode.css": "text/css; charset=utf-8", "LICENSE": "text/plain; charset=utf-8"}[name]
		b, err := fs.ReadFile(WebFS, path.Join("webui/speedtest", name))
		if ctype == "" || err != nil {
			http.NotFound(rw, r)
			return
		}
		h.Set("Content-Type", ctype)
		http.ServeContent(rw, r, "", time.Time{}, bytes.NewReader(b))
	}
}

// speedConfigJS is what app.js reads.  A visitor may choose what is tested and start it by the address of the page (?test=download,
// ?run), not how long it runs, with how many connections, or another server.
const speedConfigJS = `var openSpeedTestServerList = [{ServerName: "Home", Download: "downloading", Upload: "upload", ServerIcon: "DefaultIcon"}];
var pingSamples = 10, jitterFinalSample = 0.5, setPingSamples = false, pingTimeOut = 5000, setPingTimeout = false, pingMethod = "GET", pingFile = "Upload";
var ulDataSize = 30, ulDelay = 300, dlDelay = 300, upAdjust = 1.04, dlAdjust = 1.04, enableClean = true;
var dlDuration = %d, ulDuration = %d, dlThreads = %d, ulThreads = %d, setHTTPReq = false;
var stressTest = false, selectTest = true, selectServer = false, enableRun = true;
var serverName = %s;
`
