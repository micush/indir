package device

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestCallTimesGroupByPathAndRead(t *testing.T) {
	ctx, ct := WithCallTimes(context.Background())
	ct.Mark("routing")
	noteCall(ctx, http.MethodGet, "/system/vrfs/a/bgp_routers?depth=2", 30*time.Millisecond, 100, nil)
	noteCall(ctx, http.MethodGet, "/system/vrfs/a/bgp_routers?depth=3", 50*time.Millisecond, 200, errors.New("cut"))
	noteCall(ctx, http.MethodGet, "/system/route_maps?depth=3", 10*time.Millisecond, 5, nil)
	noteCall(ctx, http.MethodPost, "/login", time.Second, 1, nil) // only reads are noted
	ct.Mark("routes")
	noteCall(ctx, http.MethodGet, "/system/vrfs/a/bgp_routers", 7*time.Millisecond, 1, nil)

	top := ct.Top("routing", 5)
	if len(top) != 2 || top[0].Path != "/system/vrfs/a/bgp_routers" {
		t.Fatalf("top = %+v", top)
	}
	if g := top[0]; g.Calls != 2 || g.MS != 80 || g.MaxMS != 50 || g.Bytes != 300 || g.Bad != 1 {
		t.Fatalf("grouped = %+v", g)
	}
	if n := len(ct.Top("routes", 5)); n != 1 {
		t.Fatalf("routes lines = %d", n)
	}
	if n := len(ct.Top("routing", 1)); n != 1 {
		t.Fatalf("limit not applied: %d", n)
	}
	var none *CallTimes
	none.Mark("x")
	if none.Top("x", 3) != nil {
		t.Fatal("nil CallTimes should give nothing")
	}
	noteCall(context.Background(), http.MethodGet, "/x", time.Second, 1, nil) // a context without one: nothing happens
}

func TestAPIClientNotesItsRequests(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/bad" {
			http.Error(w, "no", http.StatusInternalServerError)
			return
		}
		_, _ = w.Write([]byte(`{"a":1}`))
	}))
	defer srv.Close()
	c := &apiClient{base: srv.URL, hc: srv.Client()}
	ctx, ct := WithCallTimes(context.Background())
	ct.Mark("routing")
	var v any
	if err := c.getJSON(ctx, "/system/x?depth=2", &v); err != nil {
		t.Fatal(err)
	}
	_ = c.getJSON(ctx, "/system/x?depth=3", &v)
	_ = c.getJSON(ctx, "/bad", &v)
	top := ct.Top("routing", 5)
	if len(top) != 2 {
		t.Fatalf("top = %+v", top)
	}
	for _, s := range top {
		switch s.Path {
		case "/system/x":
			if s.Calls != 2 || s.Bytes != 14 || s.Bad != 0 {
				t.Fatalf("x = %+v", s)
			}
		case "/bad":
			if s.Calls != 1 || s.Bad != 1 {
				t.Fatalf("bad = %+v", s)
			}
		default:
			t.Fatalf("path %q", s.Path)
		}
	}
}
