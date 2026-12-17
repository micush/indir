package device

import (
	"context"
	"fmt"
	"testing"
	"time"
)

// cxForgetNextHops empties the cache, which is kept by the switch's address: every stub has the same one.
func cxForgetNextHops() {
	cxNHCache.Lock()
	cxNHCache.m = map[string]map[string]cxNHEntry{}
	cxNHCache.Unlock()
}

// n routes in the default VRF, each with next hops of its own that take a while to answer; the mgmt VRF has a route table that
// is read at once.
func cxSlowRoutes(n, age int, wait time.Duration) map[string]any {
	ans := cxAnswers()
	ans["/system/vrfs?depth=1"] = J{"default": "/rest/v10.09/system/vrfs/default", "mgmt": "/rest/v10.09/system/vrfs/mgmt"}
	table := J{}
	for i := range n {
		key := fmt.Sprintf("10.%d.0.0%%2F24", i)
		link := "/system/vrfs/default/routes/" + key + "/nexthops"
		table[key+",ospf"] = J{"prefix": fmt.Sprintf("10.%d.0.0/24", i), "from": "ospf", "distance": 110, "metric": 20, "route_age": age, "nexthops": "/rest/v10.09" + link}
		ans[link+"?depth=2"] = cxDelay{wait, J{"0": J{"ip_address": "10.0.0.2"}}}
	}
	ans["/system/vrfs/default/routes?depth=2"] = table
	ans["/system/vrfs/mgmt/routes?depth=2"] = J{}
	return ans
}

func cxReadRoutes(t *testing.T, d Device) (withHop int, more bool) {
	t.Helper()
	drv, err := Open(d, cxCred)
	if err != nil {
		t.Fatal(err)
	}
	rs, err := drv.(Router).Routes(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range rs {
		if r.NextHop != "" {
			withHop++
		}
	}
	return withHop, drv.(*aoscx).RoutesIncomplete()
}

// A read that ran out of time in one VRF says so, whatever the VRFs after it had to do.
func TestAOSCXNextHopsIncomplete(t *testing.T) {
	defer func(b time.Duration) { cxNHBudget = b }(cxNHBudget)
	cxNHBudget = 250 * time.Millisecond
	cxForgetNextHops()
	d, _ := cxStub(t, cxSlowRoutes(10, 5, 100*time.Millisecond))
	if n, more := cxReadRoutes(t, d); n >= 10 || !more {
		t.Errorf("%d of 10 next hops, incomplete %v", n, more)
	}
}

// Each read takes a batch, the next one goes on from there, and the next hops read before are kept, also when the switch
// counts a route's age up from one read to the next.
func TestAOSCXNextHopsInBatches(t *testing.T) {
	defer func(b time.Duration) { cxNHBudget = b }(cxNHBudget)
	cxNHBudget = 250 * time.Millisecond
	cxForgetNextHops()
	ans := cxSlowRoutes(8, 0, 60*time.Millisecond)
	d, state := cxStub(t, ans)
	had := 0
	for read := 1; ; read++ {
		for k, v := range cxSlowRoutes(8, read, 60*time.Millisecond) {
			if k == "/system/vrfs/default/routes?depth=2" {
				state.mu.Lock()
				ans[k] = v // the same routes, older
				state.mu.Unlock()
			}
		}
		began := time.Now()
		n, more := cxReadRoutes(t, d)
		if took := time.Since(began); took > 2*time.Second {
			t.Fatalf("read %d took %v", read, took)
		}
		if n < had {
			t.Fatalf("read %d shows %d next hops, the one before showed %d", read, n, had)
		}
		had = n
		if !more {
			break
		}
		if read > 8 {
			t.Fatalf("still incomplete after %d reads with %d of 8 next hops", read, n)
		}
	}
	if had != 8 {
		t.Errorf("complete with %d of 8 next hops", had)
	}
}
