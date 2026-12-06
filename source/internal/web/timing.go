package web

import (
	"net/http"
	"net/url"
	"sort"
	"strings"
	"time"

	"indir/internal/core"
)

type statusWriter struct {
	http.ResponseWriter
	code int
}

func (s *statusWriter) WriteHeader(c int) {
	if s.code == 0 {
		s.code = c
	}
	s.ResponseWriter.WriteHeader(c)
}

func (s *statusWriter) Write(b []byte) (int, error) {
	if s.code == 0 {
		s.code = http.StatusOK
	}
	return s.ResponseWriter.Write(b)
}

func (s *statusWriter) Flush() {
	if f, ok := s.ResponseWriter.(http.Flusher); ok {
		f.Flush()
	}
}

func (s *statusWriter) Unwrap() http.ResponseWriter { return s.ResponseWriter }

// timed starts timing a request: it swaps in a response writer that sees the status and a request whose context carries a trace,
// and the function it returns, called when the handler is done, records the request (core.RecordRequest) and logs a slow one.
func timed(rw *http.ResponseWriter, r **http.Request) func() {
	ctx, tr := core.NewTrace((*r).Context())
	*r = (*r).WithContext(ctx)
	sw := &statusWriter{ResponseWriter: *rw}
	*rw = sw
	req, start := *r, time.Now()
	return func() {
		d := time.Since(start)
		_, relayed := req.Context().Value(ProxyCtxKey{}).(*Session)
		code := sw.code
		if code == 0 {
			code = http.StatusOK
		}
		rt := core.ReqTime{At: start.Unix(), Method: req.Method, Path: pathAndKeys(req.URL), Status: code, Ms: d.Milliseconds(), Relayed: relayed, Steps: tr.Steps()}
		core.RecordRequest(rt)
		if d >= core.SlowRequest {
			var st []string
			for _, x := range rt.Steps {
				st = append(st, x.Name+" "+time.Duration(x.Took*int64(time.Millisecond)).String())
			}
			core.Warnf("web: slow request %s %s took %s, status %d%s; steps: %s", rt.Method, rt.Path, d.Round(time.Millisecond), code, map[bool]string{true: " (relayed from another node)"}[relayed], strings.Join(st, ", "))
		}
	}
}

// pathAndKeys is the path with its query: the names of the parameters, and the values only of the ones that say what is asked
// (device, range, kind, node), since other values may be addresses or tokens.
func pathAndKeys(u *url.URL) string {
	q := u.Query()
	if len(q) == 0 {
		return u.Path
	}
	var k []string
	for n := range q {
		switch n {
		case "name", "device", "range", "kind", "node", "tab":
			k = append(k, n+"="+q.Get(n))
		default:
			k = append(k, n)
		}
	}
	sort.Strings(k)
	return u.Path + "?" + strings.Join(k, "&")
}
