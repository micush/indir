package main

import "testing"

// GET /api/search through the real server: signed in only; too short a query finds nothing; the configuration is searched.
func TestSearchEndpoint(t *testing.T) {
	e := newWebEnv(t)
	cookie = ""
	if r := e.do("GET", "/api/search?q=info", nil, withAuth(e, false)); r.code != 401 {
		t.Fatalf("not signed in: %d", r.code)
	}
	e.login("alice", "pw")
	hits := func(q string) []any {
		r := e.do("GET", "/api/search?q="+q, nil, withAuth(e, false))
		if r.code != 200 {
			t.Fatalf("%s: %d %s", q, r.code, r.raw)
		}
		d, _ := r.body["data"].(map[string]any)
		l, _ := d["hits"].([]any)
		return l
	}
	if l := hits("i"); len(l) != 0 {
		t.Errorf("one letter searched: %v", l)
	}
	l := hits("session_idle")
	if len(l) == 0 {
		t.Fatal("a setting was not found")
	}
	h, _ := l[0].(map[string]any)
	if h["kind"] != "setting" || h["page"] != "cfg_web" {
		t.Errorf("first hit %v", h)
	}
}
