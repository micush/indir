package device

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// The "http" platform asks a web server for one page and judges the answer: the status code, optionally some text that the
// page must hold, and how long the certificate has left.  Up or down, and how long it took.  The device's address is the
// host and its port the port (443 for https, 80 for http); the options are
//
//	scheme     https (the default) or http
//	path       what is asked for, "/" when empty; it may hold a query
//	status     the codes that are right: "200", "200,204", "200-299"; empty: 200 to 399 (a redirect is not followed)
//	expect     text that the first 256 KB of the page must hold (GET only)
//	host       the Host header and the name the certificate is checked for, when it is not the address (a check by IP address)
//	method     GET (the default) or HEAD
//	cert_days  https: it is down when the certificate ends in fewer days than this; 0 turns it off; 14 when empty
//
// It needs no login.  The certificate is checked as the device's other drivers do (the device's Certificate setting: skip, or its
// own CA); the end date is read whatever that setting says.

func init() {
	Register("http", func(d Device, _ Credential) (Driver, error) { return &httpCheck{d: d}, nil })
}

const (
	httpTries   = 2
	httpWait    = 10 * time.Second
	httpBodyMax = 256 << 10
)

// httpKeys are the options of the platform.
var httpKeys = map[string]bool{"scheme": true, "path": true, "status": true, "expect": true, "host": true, "method": true, "cert_days": true}

type statusRange struct{ lo, hi int }

type httpOpts struct {
	scheme, path, host, method, expect string
	status                             []statusRange
	statusText                         string
	certDays                           int
}

var httpHostRE = regexp.MustCompile(`^[A-Za-z0-9._:\[\]-]{1,253}$`)

// httpOptions reads and checks the options of an HTTP check.
func httpOptions(o map[string]string) (httpOpts, error) {
	for k := range o {
		if !httpKeys[k] && !strings.HasPrefix(k, "backup_") {
			return httpOpts{}, fmt.Errorf("option %s is not one of an HTTP check's: scheme, path, status, expect, host, method, cert_days", k)
		}
	}
	r := httpOpts{scheme: strings.ToLower(strings.TrimSpace(o["scheme"])), path: strings.TrimSpace(o["path"]), host: strings.TrimSpace(o["host"]),
		method: strings.ToUpper(strings.TrimSpace(o["method"])), expect: strings.TrimSpace(o["expect"]), statusText: strings.TrimSpace(o["status"]), certDays: 14}
	switch r.scheme {
	case "":
		r.scheme = "https"
	case "http", "https":
	default:
		return r, errors.New("option scheme is https or http")
	}
	if r.path == "" {
		r.path = "/"
	}
	if r.path[0] != '/' || len(r.path) > 500 || strings.ContainsFunc(r.path, func(c rune) bool { return c <= ' ' || c == 0x7f || c == '#' }) {
		return r, errors.New("option path starts with /, is up to 500 characters, and has no spaces or # (write %20 for a space)")
	}
	if r.host != "" && !httpHostRE.MatchString(r.host) {
		return r, errors.New("option host is a host name or an address, without a scheme or a path")
	}
	switch r.method {
	case "":
		r.method = http.MethodGet
	case http.MethodGet, http.MethodHead:
	default:
		return r, errors.New("option method is GET or HEAD")
	}
	if len(r.expect) > 200 || strings.ContainsAny(r.expect, "\r\n\"") {
		return r, errors.New("option expect is up to 200 characters, without quotes or line breaks")
	}
	if r.expect != "" && r.method == http.MethodHead {
		return r, errors.New("option expect needs the method GET: a HEAD answer has no page")
	}
	if r.statusText == "" {
		r.status = []statusRange{{200, 399}}
	} else {
		for _, w := range strings.Split(r.statusText, ",") {
			lo, hi, ok := strings.Cut(strings.TrimSpace(w), "-")
			a, e1 := strconv.Atoi(lo)
			b, e2 := a, error(nil)
			if ok {
				b, e2 = strconv.Atoi(hi)
			}
			if e1 != nil || e2 != nil || a < 100 || b > 599 || a > b {
				return r, errors.New("option status is codes (100 to 599) or ranges, separated by commas: 200, 200,204 or 200-299")
			}
			r.status = append(r.status, statusRange{a, b})
		}
	}
	if v := strings.TrimSpace(o["cert_days"]); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 0 || n > 3650 {
			return r, errors.New("option cert_days is a number of days from 0 (no check) to 3650")
		}
		r.certDays = n
	}
	return r, nil
}

func (r httpOpts) statusOK(code int) bool {
	for _, s := range r.status {
		if code >= s.lo && code <= s.hi {
			return true
		}
	}
	return false
}

type httpCheck struct{ d Device }

func (c *httpCheck) port(o httpOpts) int {
	if o.scheme == "http" {
		return 80
	}
	return 443
}

// url is the address that is asked for (the address and port of the device, whatever the host option says).
func (c *httpCheck) url(o httpOpts) string {
	h := c.d.Address
	if strings.Contains(h, ":") && !strings.HasPrefix(h, "[") {
		h = "[" + h + "]" // an IPv6 address
	}
	if c.d.Port != 0 && c.d.Port != c.port(o) {
		h += ":" + strconv.Itoa(c.d.Port)
	}
	return o.scheme + "://" + h + o.path
}

// ProbeAs is what the latency graph calls this check: its kind and what is asked.
func (c *httpCheck) ProbeAs() (kind, target string) {
	o, err := httpOptions(c.d.Options)
	if err != nil {
		return "http", c.d.Address
	}
	return strings.ToLower(o.scheme) + " " + o.method, c.url(o)
}

// Reach asks for the page.  No connection is no time (0) and an error; an answer that is not the right one gives the time it took
// and an error that says what was wrong.
func (c *httpCheck) Reach(ctx context.Context) (time.Duration, error) {
	o, err := httpOptions(c.d.Options)
	if err != nil {
		return 0, err
	}
	tc := &tls.Config{MinVersion: tls.VersionTLS12, ServerName: o.host}
	switch {
	case c.d.Insecure:
		tc.InsecureSkipVerify = true
	case c.d.CAPEM != "":
		pool := x509.NewCertPool()
		if !pool.AppendCertsFromPEM([]byte(c.d.CAPEM)) {
			return 0, fmt.Errorf("device %s: ca_pem holds no PEM certificate", c.d.Name)
		}
		tc.RootCAs = pool
	}
	tr := &http.Transport{TLSClientConfig: tc, Proxy: nil, DialContext: dialCached, DisableKeepAlives: true, TLSHandshakeTimeout: httpWait}
	defer tr.CloseIdleConnections()
	hc := &http.Client{Transport: tr, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	target := c.url(o)
	var last error
	for i := 0; i < httpTries && ctx.Err() == nil; i++ {
		rtt, res, body, err := c.once(ctx, hc, o, target)
		if err != nil {
			last = err
			continue
		}
		return rtt, c.judge(o, target, res, body)
	}
	if last == nil {
		last = ctx.Err()
	}
	msg := fmt.Sprintf("no answer from %s: %v", target, last)
	var cv *tls.CertificateVerificationError
	if errors.As(last, &cv) {
		msg += " (the device's Certificate setting can skip the check, or name its CA)"
	}
	return 0, errors.New(msg)
}

type httpAnswer struct {
	code   int
	status string
	cert   *x509.Certificate
}

// once sends one request and reads the answer; the time is that of the whole answer, the body read (up to httpBodyMax) included.
func (c *httpCheck) once(ctx context.Context, hc *http.Client, o httpOpts, target string) (time.Duration, httpAnswer, []byte, error) {
	ctx, cancel := context.WithTimeout(ctx, httpWait)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, o.method, target, nil)
	if err != nil {
		return 0, httpAnswer{}, nil, err
	}
	if o.host != "" {
		req.Host = o.host
	}
	req.Header.Set("User-Agent", "indir")
	req.Header.Set("Accept", "*/*")
	t0 := time.Now()
	res, err := hc.Do(req)
	if err != nil {
		return 0, httpAnswer{}, nil, err
	}
	defer res.Body.Close()
	var body []byte
	if o.method == http.MethodGet {
		if body, err = io.ReadAll(io.LimitReader(res.Body, httpBodyMax)); err != nil {
			return 0, httpAnswer{}, nil, err
		}
	}
	a := httpAnswer{code: res.StatusCode, status: res.Status}
	if res.TLS != nil && len(res.TLS.PeerCertificates) > 0 {
		a.cert = res.TLS.PeerCertificates[0]
	}
	return time.Since(t0), a, body, nil
}

// judge compares the answer with what is expected: the code, the text, the certificate, in that order.
func (c *httpCheck) judge(o httpOpts, target string, a httpAnswer, body []byte) error {
	if !o.statusOK(a.code) {
		want := o.statusText
		if want == "" {
			want = "200-399"
		}
		return fmt.Errorf("%s answered %s, expected %s", target, strings.TrimSpace(a.status), want)
	}
	if o.expect != "" && !strings.Contains(string(body), o.expect) {
		return fmt.Errorf("%s answered %d, but the page has no %q", target, a.code, o.expect)
	}
	if a.cert != nil && o.certDays > 0 {
		left := time.Until(a.cert.NotAfter)
		switch {
		case left <= 0:
			return fmt.Errorf("%s: the certificate ended on %s", target, a.cert.NotAfter.UTC().Format("2006-01-02"))
		case left < time.Duration(o.certDays)*24*time.Hour:
			return fmt.Errorf("%s: the certificate ends in %d days (%s)", target, int(left/(24*time.Hour)), a.cert.NotAfter.UTC().Format("2006-01-02"))
		}
	}
	return nil
}

// Facts is the same check, as the health check of the Topology page asks for it.
func (c *httpCheck) Facts(ctx context.Context) (Facts, error) {
	if _, err := c.Reach(ctx); err != nil {
		return Facts{}, err
	}
	return Facts{}, nil
}

func (c *httpCheck) Interfaces(context.Context) ([]Interface, error) { return nil, ErrUnsupported }
func (c *httpCheck) Neighbors(context.Context) ([]Neighbor, error)   { return nil, ErrUnsupported }
func (c *httpCheck) Config(context.Context) (string, error)          { return "", ErrUnsupported }
func (c *httpCheck) Show(context.Context, string) (string, error)    { return "", ErrUnsupported }
func (c *httpCheck) Close(context.Context)                           {}

// RawChange refuses: an HTTP check has nothing to change.
func (c *httpCheck) RawChange(context.Context, Raw, bool) (RawResult, error) {
	return RawResult{}, errors.New("an HTTP check has nothing to change: it only asks for its page")
}
