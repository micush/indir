package nms

import (
	"context"
	"net"
	"testing"

	"indir/device"
)

func TestTryPortAndChanges(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Skip(err)
	}
	open := ln.Addr().(*net.TCPAddr).Port
	r := tryPort(context.Background(), "127.0.0.1", device.PortCheck{Proto: "tcp", Port: open})
	if r.State != "open" || r.RTTms == nil {
		t.Fatalf("open port: %+v", r)
	}
	ln.Close()
	r = tryPort(context.Background(), "127.0.0.1", device.PortCheck{Proto: "tcp", Port: open})
	if r.State != "closed" {
		t.Fatalf("closed port: %+v", r)
	}
	old := &Snapshot{PortChecks: []device.PortResult{{Proto: "tcp", Port: 22, State: "open"}}}
	nu := &Snapshot{Device: "x", PortChecks: []device.PortResult{{Proto: "tcp", Port: 22, State: "closed"}, {Proto: "tcp", Port: 80, State: "open"}}}
	ev := portCheckChanges(old, nu)
	if len(ev) != 1 || ev[0].Subject != "tcp/22" || ev[0].Severity != "warn" {
		t.Fatalf("events: %+v", ev)
	}
}

func TestPortChecksValidate(t *testing.T) {
	devs := []device.Device{{Name: "a", Platform: "ping", Address: "10.0.0.1", PortChecks: []device.PortCheck{{Port: 80}, {Proto: "TCP", Port: 80}, {Proto: "tcp", Port: 443}}}}
	if err := device.Validate(devs, nil); err != nil {
		t.Fatal(err)
	}
	if len(devs[0].PortChecks) != 2 || devs[0].PortChecks[0].Proto != "tcp" {
		t.Fatalf("%+v", devs[0].PortChecks)
	}
	devs[0].PortChecks = []device.PortCheck{{Proto: "udp", Port: 53}}
	if device.Validate(devs, nil) == nil {
		t.Fatal("udp accepted")
	}
}

func TestPortSampleSeries(t *testing.T) {
	sn := &Snapshot{Device: "x", At: 100, PortChecksAt: 100, PortChecks: []device.PortResult{{Proto: "tcp", Port: 22, State: "open", RTTms: func() *float64 { v := 1.5; return &v }()}, {Proto: "tcp", Port: 80, State: "closed"}}}
	smp := SampleOf(sn)
	if smp.Port["22"] != 1.5 || smp.Port["80"] != -1 {
		t.Fatalf("%+v", smp.Port)
	}
	if v := PortPick("22")(smp); *v["up"] != 1 || *v["rtt"] != 1.5 {
		t.Fatalf("open: %+v", v)
	}
	if v := PortPick("80")(smp); *v["up"] != 0 || v["rtt"] != nil {
		t.Fatalf("closed: %+v", v)
	}
}
