package nms

import (
	"context"
	"net"
	"strconv"
	"strings"
	"testing"
	"time"

	"indir/device"
)

// A TCP ports device is ok when every port accepts, warn when some do, bad when none do; its port history is kept while it is bad.
func TestTCPPortsDeviceStatus(t *testing.T) {
	var lns []net.Listener
	var checks []device.PortCheck
	for range 2 {
		ln, err := net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			t.Skip(err)
		}
		lns = append(lns, ln)
		checks = append(checks, device.PortCheck{Proto: "tcp", Port: ln.Addr().(*net.TCPAddr).Port})
	}
	clk := &clock{t: time.Date(2026, 12, 14, 12, 0, 0, 0, time.UTC)}
	d := device.Device{Name: "svc", Platform: "tcp", Address: "127.0.0.1", PortChecks: checks}
	var members []Member
	n := &fakeNet{now: clk.now, gi2Up: map[string]bool{}, probeBad: map[string]bool{}, dead: map[string]bool{}, fanState: map[string]string{}, serial: map[string]string{}, opens: map[string]int{}}
	s := testService(t, "n1", n, clk, []device.Device{d}, &members)
	s.open = func(device.Device, device.Credential) (device.Driver, error) {
		t.Fatal("a TCP ports device opens no driver")
		return nil, nil
	}
	poll := func() *Snapshot {
		s.pollOne(context.Background(), d, device.Credential{}, time.Minute, time.Hour)
		clk.add(time.Minute)
		return s.Store.Snapshots()[0]
	}
	if sn := poll(); sn.Status != "ok" || sn.Detail != "" || len(sn.PortChecks) != 2 || len(sn.Errors) != 0 {
		t.Fatalf("all open: %s %q %+v %v", sn.Status, sn.Detail, sn.PortChecks, sn.Errors)
	}
	lns[0].Close()
	if sn := poll(); sn.Status != "warn" || !strings.HasPrefix(sn.Detail, "1 of 2 ports not answering: "+strconv.Itoa(checks[0].Port)+" closed") {
		t.Fatalf("one closed: %s %q", sn.Status, sn.Detail)
	}
	s.owner = map[string]string{"svc": s.selfID} // pollOne alone assigns no poller
	oneBad := 0
	for _, a := range s.AlertStates() {
		if a.Rule == "device_port_closed" && a.Bad {
			oneBad++
		}
	}
	if oneBad != 1 { // one of two ports closed: the device only warns, and the port still alerts
		t.Fatalf("port alerts with one port closed: %d", oneBad)
	}
	lns[1].Close()
	sn := poll()
	if sn.Status != "bad" || !strings.HasPrefix(sn.Detail, "2 of 2 ") {
		t.Fatalf("both closed: %s %q", sn.Status, sn.Detail)
	}
	closed := 0
	for _, e := range s.Store.Events("svc", 0, clk.now().Unix(), 100) {
		if e.Kind == "port" && e.To == "closed" {
			closed++
		}
	}
	if closed != 2 { // the last one too, though the device went down with it
		t.Fatalf("port events: %d", closed)
	}
	smp := s.Store.Samples("svc", 0, clk.now().Unix())
	if len(smp) != 3 || len(smp[2].Port) != 2 || smp[2].Port[strconv.Itoa(checks[1].Port)] != -1 {
		t.Fatalf("samples: %+v", smp)
	}
	s.owner = map[string]string{"svc": s.selfID} // pollOne alone assigns no poller
	bad := 0
	for _, a := range s.AlertStates() {
		if a.Rule == "device_port_closed" && a.Bad {
			bad++
		}
	}
	if bad != 2 {
		t.Fatalf("port alerts: %d", bad)
	}
}

func TestTCPPortsDeviceValidate(t *testing.T) {
	devs := []device.Device{{Name: "a", Platform: "tcp", Address: "10.0.0.1"}}
	if err := device.Validate(devs, nil); err == nil || !strings.Contains(err.Error(), "at least one port") {
		t.Fatalf("no ports: %v", err)
	}
	devs[0].PortChecks = []device.PortCheck{{Port: 22}}
	if err := device.Validate(devs, nil); err != nil {
		t.Fatal(err)
	}
}
