package device

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"testing"
	"time"
)

// On a real switch a depth=4 read of the OSPF routers took minutes: it expands the routes and the link-state database, and the
// interfaces those point at.  The routers are read at depth 2 and only the links down to the neighbors are followed.
func cxWalkAnswers() map[string]any {
	ans := cxAnswers()
	const bgp = "/system/vrfs/default/bgp_routers"
	ans[bgp+"?depth=2"] = J{"65001": J{"bgp_neighbors": "/rest/v10.09" + bgp + "/65001/bgp_neighbors"}}
	ans[bgp+"/65001/bgp_neighbors?depth=2"] = J{"10.0.0.9": J{"remote_as": 65002, "status": J{"bgp_peer_state": "Established"}}}
	const base = "/system/vrfs/default/ospf_routers"
	link := func(p string) string { return "/rest/v10.09" + base + p }
	ans[base+"?depth=2"] = J{"1": J{"router_id": "1.1.1.1", "areas": link("/1/areas"), "ospf_lsas": link("/1/ospf_lsas"), "ospf_routes": link("/1/ospf_routes")}}
	ans[base+"/1/areas?depth=2"] = J{"0.0.0.0": J{"area_type": "default", "ospf_interfaces": link("/1/areas/0.0.0.0/ospf_interfaces")}}
	ans[base+"/1/areas/0.0.0.0/ospf_interfaces?depth=2"] = J{"1%2F1%2F1": J{"ospf_neighbors": link("/1/areas/0.0.0.0/ospf_interfaces/1%2F1%2F1/ospf_neighbors")}}
	ans[base+"/1/areas/0.0.0.0/ospf_interfaces/1%2F1%2F1/ospf_neighbors?depth=2"] = J{"2.2.2.2": J{"nbr_router_id": "2.2.2.2", "nbr_if_addr": "10.1.1.2", "nfsm_state": "full"}}
	return ans
}

func TestAOSCXOSPFWalk(t *testing.T) {
	d, state := cxStub(t, cxWalkAnswers())
	drv, err := Open(d, cxCred)
	if err != nil {
		t.Fatal(err)
	}
	a := drv.(*aoscx)
	rt, err := a.Routing(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	by := peersByKey(t, a.PeersFrom(rt), 2)
	if p := by["ospf 10.1.1.2"]; !p.Up || p.RouterID != "2.2.2.2" || p.Interface != "1/1/1" {
		t.Errorf("ospf %+v", p)
	}
	if p := by["bgp 10.0.0.9"]; !p.Up {
		t.Errorf("bgp %+v", p)
	}
	for _, r := range state.reqs {
		if strings.Contains(r, "_routers") && strings.Contains(r, "depth=4") {
			t.Errorf("a heavy read: %s", r)
		}
		if strings.Contains(r, "ospf") && (strings.Contains(r, "depth=4") || strings.Contains(r, "ospf_lsas") || strings.Contains(r, "ospf_routes")) {
			t.Errorf("a heavy read: %s", r)
		}
	}
}

// A read that gets no answer in time costs its own part, not the whole routing read, and the answer says which it was.
func TestAOSCXRoutingLate(t *testing.T) {
	ans := cxWalkAnswers()
	const slow = "/system/vrfs/default/ospf_routers/1/areas?depth=2"
	d, _ := cxStub(t, ans)
	drv, err := Open(d, cxCred)
	if err != nil {
		t.Fatal(err)
	}
	a := drv.(*aoscx)
	a.api.hc.Transport.(*http.Transport).ResponseHeaderTimeout = 300 * time.Millisecond
	ans[slow] = cxDelay{time.Second, ans[slow]}
	rt, err := a.Routing(context.Background())
	var late *LateError
	if !errors.As(err, &late) {
		t.Fatalf("err: %v", err)
	}
	if len(late.Parts) != 1 || late.Parts[0] != (LatePart{Protocol: "ospf", VRF: "default"}) {
		t.Errorf("late: %+v", late.Parts)
	}
	if rt.Protocols["bgp_routers_default"] == nil || rt.Protocols["ospf_routers_default"] != nil || rt.Unavailable["ospf_routers_default"] == "" {
		t.Errorf("routing: %+v", rt)
	}
}
