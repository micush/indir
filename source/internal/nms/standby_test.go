package nms

import (
	"context"
	"strings"
	"testing"
	"time"

	"indir/device"
)

type haDrv struct {
	collectorDrv
	ha    string
	up    bool
	reads int
}

func (h *haDrv) Resources(context.Context) (device.Resources, error) {
	return device.Resources{HA: h.ha}, nil
}
func (h *haDrv) Routing(context.Context) (device.Routing, error) {
	h.reads++
	return device.Routing{}, nil
}
func (h *haDrv) Routes(context.Context) ([]device.Route, error) { return nil, nil }
func (h *haDrv) PeersFrom(device.Routing) device.PeerReport {
	state := "idle"
	if h.up {
		state = "established"
	}
	return device.PeerReport{Peers: []device.Peer{{Protocol: "bgp", Address: "10.0.0.9", State: state, Up: h.up}}}
}

// The passive firewall of a pair has its BGP sessions down, and that is not a fault.
func TestPassiveUnitSessionsNotAlerted(t *testing.T) {
	clk := &clock{t: time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)}
	n := &fakeNet{now: clk.now, opens: map[string]int{}}
	ds := []device.Device{{Name: "fw", Platform: "panos", Address: "fw", Credential: "x"}}
	ms := []Member{{NodeID: "a", Up: true, Offnet: map[int]bool{}}}
	s := testService(t, "a", n, clk, ds, &ms)
	d := &haDrv{collectorDrv: collectorDrv{asked: map[string]int{}}, ha: "passive"}
	s.open = func(device.Device, device.Credential) (device.Driver, error) { return d, nil }
	round := func(after time.Duration) {
		clk.add(after)
		s.roundAndWait(t)
	}
	alerted := func() bool {
		for _, a := range s.AlertStates() {
			if a.Rule == "device_session_down" && a.Bad {
				return true
			}
		}
		return false
	}
	round(0)
	if alerted() || light(s.Store.LoadSnapshot("fw")).PeersDown != 0 {
		t.Fatal("passive: its sessions are judged")
	}
	d.ha = "active"
	round(time.Minute)
	if d.reads != 2 || alerted() {
		t.Fatalf("taking over: sessions read %d times, alerted %v", d.reads, alerted())
	}
	round(time.Minute) // still coming up: read again at once
	if d.reads != 3 || alerted() {
		t.Fatalf("grace: read %d, alerted %v", d.reads, alerted())
	}
	round(5 * time.Minute)
	if !alerted() {
		t.Fatal("an active unit with a session down is not alerted")
	}
	var text []string
	for _, e := range s.Store.Events("fw", 0, clk.now().Unix()+1, 50) {
		text = append(text, e.Text)
	}
	if all := strings.Join(text, "\n"); !strings.Contains(all, "HA state: passive → active") || strings.Contains(all, "is down") {
		t.Errorf("events:\n%s", all)
	}
}
