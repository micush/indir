package cluster

import (
	"compress/gzip"
	"net/http"
	"strings"
)

// gzipJSON compresses the JSON a node answers another node with, when that node says it can read it (Go's HTTP client says so and
// unpacks it by itself).  The overviews, snapshots and states that cross the WAN are text with long runs of the same words, and
// shrink to a fraction.  Anything that is not JSON (a release, a troubleshooting bundle: already packed) is let through as it is.
func gzipJSON(rw http.ResponseWriter, r *http.Request) (http.ResponseWriter, func()) {
	if !strings.Contains(r.Header.Get("Accept-Encoding"), "gzip") {
		return rw, func() {}
	}
	g := &gzResp{ResponseWriter: rw}
	return g, func() {
		if g.zw != nil {
			g.zw.Close()
		}
	}
}

type gzResp struct {
	http.ResponseWriter
	zw      *gzip.Writer
	decided bool
}

func (g *gzResp) decide() {
	if g.decided {
		return
	}
	g.decided = true
	h := g.Header()
	if strings.HasPrefix(h.Get("Content-Type"), "application/json") && h.Get("Content-Encoding") == "" {
		h.Del("Content-Length")
		h.Set("Content-Encoding", "gzip")
		h.Add("Vary", "Accept-Encoding")
		g.zw = gzip.NewWriter(g.ResponseWriter)
	}
}

func (g *gzResp) WriteHeader(code int) {
	g.decide()
	g.ResponseWriter.WriteHeader(code)
}

func (g *gzResp) Write(b []byte) (int, error) {
	g.decide()
	if g.zw != nil {
		return g.zw.Write(b)
	}
	return g.ResponseWriter.Write(b)
}

func (g *gzResp) Flush() {
	if g.zw != nil {
		g.zw.Flush()
	}
	if f, ok := g.ResponseWriter.(http.Flusher); ok {
		f.Flush()
	}
}
