package cluster

import (
	"compress/gzip"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestGzipJSON(t *testing.T) {
	body := strings.Repeat(`{"name":"core-sw1","status":"ok"},`, 500)
	json := func(rw http.ResponseWriter, r *http.Request) {
		zw, done := gzipJSON(rw, r)
		defer done()
		zw.Header().Set("Content-Type", "application/json")
		zw.WriteHeader(200)
		io.WriteString(zw, body)
	}
	// a reader that says it can read gzip gets it
	rec := httptest.NewRecorder()
	req := httptest.NewRequest("POST", "/x", nil)
	req.Header.Set("Accept-Encoding", "gzip")
	json(rec, req)
	if rec.Header().Get("Content-Encoding") != "gzip" || rec.Body.Len() >= len(body)/4 {
		t.Fatalf("not compressed: %q, %d of %d bytes", rec.Header().Get("Content-Encoding"), rec.Body.Len(), len(body))
	}
	zr, err := gzip.NewReader(rec.Body)
	if err != nil {
		t.Fatal(err)
	}
	if got, _ := io.ReadAll(zr); string(got) != body {
		t.Fatalf("the unpacked body differs")
	}
	// one that does not, gets the text
	rec = httptest.NewRecorder()
	json(rec, httptest.NewRequest("POST", "/x", nil))
	if rec.Header().Get("Content-Encoding") != "" || rec.Body.String() != body {
		t.Fatalf("compressed for a reader that did not ask")
	}
	// something that is not JSON (an archive) is let through
	rec = httptest.NewRecorder()
	req = httptest.NewRequest("GET", "/x", nil)
	req.Header.Set("Accept-Encoding", "gzip")
	zw, done := gzipJSON(rec, req)
	zw.Header().Set("Content-Type", "application/gzip")
	io.WriteString(zw, "ABC")
	done()
	if rec.Header().Get("Content-Encoding") != "" || rec.Body.String() != "ABC" {
		t.Fatalf("a non-JSON answer was changed")
	}
}
