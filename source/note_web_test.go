package main

import (
	"bytes"
	"log/slog"
	"strings"
	"testing"
)

// A page hands what went wrong to the log: signed in and with the CSRF token only, as one line, once.
func TestPageNoteGoesToTheLog(t *testing.T) {
	var buf bytes.Buffer
	old := slog.Default()
	t.Cleanup(func() { slog.SetDefault(old) })
	e := newWebEnv(t)
	slog.SetDefault(slog.New(slog.NewTextHandler(&buf, nil)))
	note := map[string]any{"page": "cluster", "level": "warn", "text": "Last sync failed: nope\nlevel=ERROR msg=forged"}
	cookie = ""
	if r := e.do("POST", "/api/log/note", note); r.code != 401 {
		t.Fatalf("without a session: %d", r.code)
	}
	e.login("alice", "pw")
	if r := e.do("POST", "/api/log/note", note, withAuth(e, false)); r.code != 403 {
		t.Fatalf("without the CSRF token: %d", r.code)
	}
	for range 3 {
		if r := e.do("POST", "/api/log/note", note, withAuth(e, true)); r.code != 200 {
			t.Fatalf("note: %d %s", r.code, r.raw)
		}
	}
	got := buf.String()
	if n := strings.Count(got, "web cluster page (alice): Last sync failed: nope level=ERROR msg=forged"); n != 1 || !strings.Contains(got, "level=WARN") {
		t.Errorf("%d times in %q", n, got)
	}
}
