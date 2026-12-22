package main

import (
	"bytes"
	"compress/gzip"
	"io"
	"net/http"
	"regexp"
	"strings"
	"testing"
)

// The browser keeps the scripts and styles by what is in them, and never the page that names them.
func TestAssetsAreKeptByContent(t *testing.T) {
	e := newWebEnv(t)
	page := e.do("GET", "/", nil)
	if page.hdr.Get("Cache-Control") != "no-store" || !strings.HasPrefix(page.hdr.Get("Content-Type"), "text/html") {
		t.Fatalf("the page: %v", page.hdr)
	}
	links := regexp.MustCompile(`(?:src|href)="(/[^"]+)"`).FindAllSubmatch(page.raw, -1)
	if len(links) < 25 || bytes.Contains(page.raw, []byte("help.js")) {
		t.Fatalf("%d links", len(links))
	}
	for _, l := range links {
		u := string(l[1])
		r := e.do("GET", u, nil)
		if r.code != 200 || len(r.raw) == 0 || !strings.Contains(u, "?v=") || !strings.Contains(r.hdr.Get("Cache-Control"), "immutable") {
			t.Errorf("%s: %d %q", u, r.code, r.hdr.Get("Cache-Control"))
		}
		if r.hdr.Get("Content-Security-Policy") == "" {
			t.Errorf("%s: no security headers", u)
		}
		// another build's name, or none: what is here, not kept
		for _, x := range []string{strings.SplitN(u, "?", 2)[0], strings.SplitN(u, "?", 2)[0] + "?v=0123456789abcdef"} {
			if o := e.do("GET", x, nil); o.code != 200 || o.hdr.Get("Cache-Control") != "no-store" || !bytes.Equal(o.raw, r.raw) {
				t.Errorf("%s: %d %q", x, o.code, o.hdr.Get("Cache-Control"))
			}
		}
	}
	// the help is named in core.js, and kept like the others
	core := e.do("GET", "/app/core.js", nil)
	m := regexp.MustCompile(`const HELP_SRC = "(/help\.js\?v=[0-9a-f]+)"`).FindSubmatch(core.raw)
	if m == nil {
		t.Fatal("core.js does not say where the help is")
	}
	if h := e.do("GET", string(m[1]), nil); !strings.Contains(h.hdr.Get("Cache-Control"), "immutable") || !bytes.Contains(h.raw, []byte("INDIR_HELP")) {
		t.Fatal("the help is not kept")
	}
	// compressed once, and readable
	z := e.do("GET", "/app/nms.js", nil, func(r *http.Request) { r.Header.Set("Accept-Encoding", "gzip") })
	if z.hdr.Get("Content-Encoding") != "gzip" {
		t.Fatal("not compressed")
	}
	zr, err := gzip.NewReader(bytes.NewReader(z.raw))
	if err != nil {
		t.Fatal(err)
	}
	if b, _ := io.ReadAll(zr); !bytes.Equal(b, e.do("GET", "/app/nms.js", nil).raw) {
		t.Fatal("the compressed file is another")
	}
}
