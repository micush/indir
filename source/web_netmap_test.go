package main

import (
	"context"
	"strings"
	"testing"

	"indir/internal/core"
	"indir/internal/nms"
)

// The Layer 2 and Layer 3 drawings are for a signed-in user, and their lists are lists even when there is nothing to draw.
func TestWebNetworkMap(t *testing.T) {
	e := newWebEnv(t)
	svc, err := nms.NewService(core.NewSupervisor(context.Background(), core.NewDaemonConfig()), e.mg.cl, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	old := nms.Svc
	nms.Svc = svc // not started: nothing is polled
	t.Cleanup(func() { nms.Svc = old })
	cookie = ""
	if r := e.do("GET", "/api/nms/map?gateway=1&layer=2", nil, withAuth(e, false)); r.code != 401 {
		t.Fatalf("without signing in: %d", r.code)
	}
	e.login("alice", "pw")
	for _, bad := range []string{"gateway=1&layer=4", "gateway=x&layer=2", "layer=2", "gateway=1"} {
		if r := e.do("GET", "/api/nms/map?"+bad, nil, withAuth(e, false)); r.code != 400 {
			t.Errorf("%s: %d", bad, r.code)
		}
	}
	for _, layer := range []string{"2", "3"} {
		r := e.do("GET", "/api/nms/map?gateway=1&layer="+layer, nil, withAuth(e, false))
		if r.code != 200 || !strings.Contains(string(r.raw), `"nodes":[]`) || !strings.Contains(string(r.raw), `"links":[]`) {
			t.Errorf("layer %s: %d %s", layer, r.code, r.raw)
		}
	}
}
