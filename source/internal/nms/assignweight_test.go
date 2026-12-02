package nms

import (
	"testing"

	"indir/device"
	"indir/internal/core"
)

// One slow device (a switch whose polls take 20 s) and five quick ones on two nodes: the nodes get three each, not one and five
// (a slow poll mostly waits on the device, so it weighs little more than a quick one).
func TestSlowDeviceDoesNotEmptyANode(t *testing.T) {
	names := []string{"switch1", "fw1", "pve10", "pve11", "grav1", "grav2"}
	var devs []device.Device
	for _, n := range names {
		devs = append(devs, device.Device{Name: n, Platform: "linux", Address: n})
	}
	groups := []core.GroupConfig{{GroupID: 161, Devices: names}}
	ms := []Member{{NodeID: "indir1", Up: true, Offnet: map[int]bool{}}, {NodeID: "indir2", Up: true, Offnet: map[int]bool{}}}
	costs := map[string]float64{"switch1": 20, "fw1": 1.2, "pve10": 1.5, "pve11": 1.4, "grav1": 0.9, "grav2": 0.8}
	got := AssignBalanced(devs, groups, ms, costs)
	n := map[string]int{}
	for _, node := range got {
		n[node]++
	}
	if n["indir1"] != 3 || n["indir2"] != 3 {
		t.Fatalf("split %v: %v", n, got)
	}
	if w := deviceWeight(0); w != 1 {
		t.Fatalf("no measure weighs %v", w)
	}
	if w := deviceWeight(600); w != 2 {
		t.Fatalf("a very slow device weighs %v", w)
	}
}

// A poll time that wobbles a little does not change a device's weight (so it does not move between nodes).
func TestWeightIsSteady(t *testing.T) {
	if deviceWeight(1.2) != deviceWeight(2.9) || deviceWeight(19) != deviceWeight(21) {
		t.Fatalf("weights %v %v %v %v", deviceWeight(1.2), deviceWeight(2.9), deviceWeight(19), deviceWeight(21))
	}
}
