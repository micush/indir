package web

import (
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"io/fs"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"sync"

	"indir/internal/core"
)

// The GUI's own files: the page, its scripts, its styles and the help.  They are made ready once: the daemon's version put into the
// scripts, compressed as small as it goes, and named by what is in them (/app/nms.js?v=HASH).  The browser keeps a file asked for by
// the name it has now for good, so a page load fetches only the page itself (never kept) and what an upgrade changed.  A file asked for
// without a name, or by another build's (a page of a node on another version, during an upgrade), is given as it is here and not kept.
type asset struct {
	ctype     string
	plain, gz []byte
	ver       string
}

const keepForGood = "private, max-age=31536000, immutable"

// what the page's own links look like in index.html and in the scripts
var (
	assetLinkRE = regexp.MustCompile(`(src|href)="(/(?:app/[a-z_]+\.js|style\.css))"`)
	helpMark    = []byte("@@HELP@@")  // core.js: where the help is loaded from, the first time it is opened
	worldMark   = []byte("@@WORLD@@") // sitemap.js: likewise the outlines of the map
	buildMark   = []byte("@@BUILD@@")
)

func newAsset(ctype string, b []byte) *asset {
	sum := sha256.Sum256(b)
	var z bytes.Buffer
	zw, _ := gzip.NewWriterLevel(&z, gzip.BestCompression)
	zw.Write(b)
	zw.Close()
	return &asset{ctype: ctype, plain: b, gz: z.Bytes(), ver: hex.EncodeToString(sum[:8])}
}

// assets are the files by path.
var assets = sync.OnceValue(func() map[string]*asset {
	const js, css, html = "text/javascript; charset=utf-8", "text/css; charset=utf-8", "text/html; charset=utf-8"
	out := map[string]*asset{}
	read := func(name string) []byte { b, _ := fs.ReadFile(WebFS, "webui/"+name); return b }
	out["/help.js"] = newAsset(js, read("help.js"))
	out["/worldmap.js"] = newAsset(js, read("worldmap.js"))
	out["/style.css"] = newAsset(css, read("style.css"))
	es, _ := fs.ReadDir(WebFS, "webui/app")
	for _, e := range es {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".js") {
			continue
		}
		// a page left open across an upgrade knows from the version that it was loaded from an older daemon, and reloads itself
		// (see checkBuild in app/core.js)
		b := bytes.ReplaceAll(read("app/"+e.Name()), buildMark, []byte(core.Version()))
		b = bytes.ReplaceAll(b, helpMark, []byte("/help.js?v="+out["/help.js"].ver))
		b = bytes.ReplaceAll(b, worldMark, []byte("/worldmap.js?v="+out["/worldmap.js"].ver))
		out["/app/"+e.Name()] = newAsset(js, b)
	}
	out["/"] = newAsset(html, assetLinkRE.ReplaceAllFunc(read("index.html"), func(m []byte) []byte {
		p := assetLinkRE.FindSubmatch(m)
		a := out[string(p[2])]
		if a == nil {
			return m
		}
		return []byte(string(p[1]) + `="` + string(p[2]) + "?v=" + a.ver + `"`)
	}))
	return out
})

// serveAsset answers GET /, /app/{file}, /style.css, /help.js and /worldmap.js.
func serveAsset(rw http.ResponseWriter, r *http.Request) {
	a := assets()[r.URL.Path]
	if a == nil {
		http.NotFound(rw, r)
		return
	}
	h := rw.Header()
	h.Set("Content-Type", a.ctype)
	if r.URL.Path != "/" && r.URL.Query().Get("v") == a.ver {
		h.Set("Cache-Control", keepForGood)
	}
	h.Add("Vary", "Accept-Encoding")
	b := a.plain
	if strings.Contains(r.Header.Get("Accept-Encoding"), "gzip") {
		b = a.gz
		h.Set("Content-Encoding", "gzip")
	}
	h.Set("Content-Length", strconv.Itoa(len(b)))
	if r.Method != http.MethodHead {
		rw.Write(b)
	}
}
