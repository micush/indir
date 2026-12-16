package nms

import (
	"strings"
	"testing"

	"indir/device"
	"indir/internal/core"
)

func gwTest() ([]device.Device, []core.GroupConfig) {
	devs := []device.Device{
		{Name: "d1", Address: "10.1.0.1"}, {Name: "d2", Address: "10.1.0.2"}, {Name: "d3", Address: "10.1.0.3"}, {Name: "d4", Address: "10.2.0.4"},
		{Name: "off", Address: "10.1.0.9", Disabled: true},
	}
	groups := []core.GroupConfig{
		{GroupID: 1, Name: "hq", Devices: []string{"d1", "d2", "d3", "off"}},
		{GroupID: 2, Name: "dc", Devices: []string{"d3", "d4"}},
		{GroupID: 3, Name: "empty"},
	}
	return devs, groups
}

// A gateway whose nodes are all down is one outage, with the devices that have no other gateway; the nodes it explains are held back.
func TestGatewayOutage(t *testing.T) {
	devs, groups := gwTest()
	ms := []Member{
		{NodeID: "self", Addr: "10.2.0.1:1", Self: true, Up: true, Name: "dc1", Offnet: map[int]bool{1: true}},
		{NodeID: "n2", Addr: "10.1.0.11:1", Up: false, Name: "hq1", Offnet: map[int]bool{2: true}},
		{NodeID: "n3", Addr: "10.1.0.12:1", Up: false, Name: "hq2", Offnet: map[int]bool{2: true}},
	}
	outs, held := gatewayOutages(devs, groups, ms)
	if len(outs) != 1 || outs[0].label() != "hq" {
		t.Fatalf("outages: %+v", outs)
	}
	var names []string
	for _, d := range outs[0].Devices {
		names = append(names, d.Name)
	}
	if got := strings.Join(names, ","); got != "d1,d2" { // d3 has the gateway dc too, and a disabled device is not counted
		t.Errorf("devices behind it: %s", got)
	}
	if strings.Join(outs[0].Nodes, ",") != "hq1,hq2" {
		t.Errorf("nodes: %v", outs[0].Nodes)
	}
	if !held["10.1.0.11:1"] || !held["hq2"] || held["10.2.0.1:1"] {
		t.Errorf("held: %v", held)
	}
	st := outs[0].state()
	if st.Rule != "gateway_down" || st.Subject != "hq" || !st.Bad || !strings.Contains(st.Message, "down or cut off") || !strings.Contains(st.Message, "2 devices") || len(st.Detail) != 2 || st.Detail[0] != "d1 (10.1.0.1) is unreachable from here" {
		t.Errorf("state: %+v", st)
	}
}

// One node of a site still up, a node not heard from yet, or a node of the site that is down while another serves: no outage.
func TestGatewayNotDown(t *testing.T) {
	devs, groups := gwTest()
	self := Member{NodeID: "self", Addr: "10.2.0.1:1", Self: true, Up: true, Offnet: map[int]bool{1: true}}
	hq := func(up, checking bool) Member {
		return Member{NodeID: "n2", Addr: "10.1.0.11:1", Up: up, Checking: checking, Offnet: map[int]bool{2: true}}
	}
	if outs, held := gatewayOutages(devs, groups, []Member{self, hq(true, false)}); outs != nil || held != nil {
		t.Errorf("a node is up: %+v %v", outs, held)
	}
	if outs, _ := gatewayOutages(devs, groups, []Member{self, hq(false, true)}); outs != nil {
		t.Errorf("a node not heard from yet is taken to be up: %+v", outs)
	}
	// a node of both gateways is down: hq has no other node, so it is down, but the node also belongs to dc (which self serves),
	// so its loss is not explained by hq alone
	both := hq(false, false)
	both.Offnet = map[int]bool{}
	if outs, held := gatewayOutages(devs, groups, []Member{self, both}); len(outs) != 1 || outs[0].label() != "hq" || held["10.1.0.11:1"] {
		t.Errorf("a node of two gateways: %+v %v", outs, held)
	}
	// no node at the site at all (every node is on another subnet): the gateway cannot be served
	nobody := Member{NodeID: "self", Addr: "10.2.0.1:1", Self: true, Up: true, Offnet: map[int]bool{1: true}}
	outs, _ := gatewayOutages(devs, groups, []Member{nobody})
	if len(outs) != 1 || len(outs[0].Nodes) != 0 || !strings.Contains(outs[0].state().Message, "no node is configured") {
		t.Errorf("no node at the site: %+v", outs)
	}
}

// Many devices are named up to a limit and the rest counted.
func TestGatewayOutageCapsTheList(t *testing.T) {
	o := GatewayOutage{Group: core.GroupConfig{GroupID: 9, Name: "big"}}
	for i := 0; i < maxOutageDevices+5; i++ {
		o.Devices = append(o.Devices, device.Device{Name: "d"})
	}
	st := o.state()
	if len(st.Detail) != maxOutageDevices+1 || !strings.HasPrefix(st.Detail[maxOutageDevices], "... and 5 more") {
		t.Errorf("detail has %d lines, last %q", len(st.Detail), st.Detail[len(st.Detail)-1])
	}
}
