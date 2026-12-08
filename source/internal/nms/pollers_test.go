package nms

import (
	"fmt"
	"testing"

	"indir/device"
	"indir/internal/core"
)

// Four gateways of two nodes each, and one device on all of them: a node of every gateway polls it.
func TestDeviceOnFourGatewaysIsPolledFromEach(t *testing.T) {
	var ms []Member
	for i := 0; i < 8; i++ {
		ms = append(ms, Member{NodeID: fmt.Sprint("n", i), Up: true, Offnet: map[int]bool{}})
	}
	var groups []core.GroupConfig
	for g := 0; g < 4; g++ {
		gc := core.GroupConfig{GroupID: 161 + g, Devices: []string{"www"}}
		for i, m := range ms {
			if i/2 != g {
				gc.ExcludedNodes = append(gc.ExcludedNodes, m.NodeID)
			}
		}
		groups = append(groups, gc)
	}
	devs := []device.Device{{Name: "www", Platform: "dns", Address: "10.0.0.2"}}
	assign := AssignBalanced(devs, groups, ms, nil)
	all := append([]string{assign["www"]}, ExtraPollers(devs, groups, ms, assign)["www"]...)
	sites := map[string]bool{}
	for _, id := range all {
		var i int
		fmt.Sscanf(id, "n%d", &i)
		sites[fmt.Sprint(i/2)] = true
	}
	if len(all) != 4 || len(sites) != 4 {
		t.Fatalf("polled by %v", all)
	}
	// each node's own poll is shown, and a copy another node keeps counts for the node that polled
	v := views(all[:2], "www", []queryReply{{Snap: &Snapshot{Device: "www", Node: all[0], At: 5, Status: "ok"}}, {Snap: &Snapshot{Device: "www", Node: all[0], At: 3, Status: "bad"}}})
	if len(v) != 2 || v[0].Status != "ok" || v[1].Status != "" || v[1].Node != all[1] {
		t.Fatalf("views: %+v", v)
	}
}
