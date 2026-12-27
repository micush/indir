package nms

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"sort"
	"strings"
	"testing"
	"time"

	"indir/device"
	"indir/internal/core"
)

// descDrv is a device whose ports take descriptions.
type descDrv struct {
	device.Driver
	ifs    []device.Interface
	refuse string
	calls  int
	saved  int
}

func (d *descDrv) Interfaces(context.Context) ([]device.Interface, error) {
	return append([]device.Interface(nil), d.ifs...), nil
}
func (d *descDrv) Close(context.Context)            {}
func (d *descDrv) SaveConfig(context.Context) error { d.saved++; return nil }
func (d *descDrv) Change(_ context.Context, c device.Change, _ bool) (device.ChangeResult, error) {
	d.calls++
	for _, p := range c.Ports {
		if p == d.refuse {
			return device.ChangeResult{}, errors.New("the device says no")
		}
	}
	for i := range d.ifs {
		if core.ContainsStr(c.Ports, d.ifs[i].Name) {
			d.ifs[i].Description = c.Value
		}
	}
	return device.ChangeResult{Applied: true}, nil
}

func (d *descDrv) text(port string) string {
	for _, i := range d.ifs {
		if i.Name == port {
			return i.Description
		}
	}
	return "?"
}

func yes(v bool) *bool { return &v }

type descLab struct {
	*Service
	drv *descDrv
	cfg *core.IfDescConfig
	at  time.Time
	sn  *Snapshot
}

// poll is what a poll does: the snapshot has what the device has now.
func (l *descLab) poll() {
	sn := *l.sn
	sn.At, sn.PortsAt, sn.L2At, sn.NeighAt = l.at.Unix(), l.at.Unix(), l.at.Unix(), l.at.Unix()
	sn.Ports = nil
	for _, i := range l.drv.ifs {
		sn.Ports = append(sn.Ports, device.Port{Interface: i})
	}
	if err := l.Store.SaveSnapshot(&sn); err != nil {
		panic(err)
	}
	l.mu.Lock()
	l.devs["sw1"] = &devState{last: &sn}
	l.owner["sw1"], l.selfID = "self", "self"
	l.mu.Unlock()
}

func (l *descLab) run(dry bool) *IfDescReport {
	l.poll()
	l.runIfDesc(context.Background(), dry, "")
	if dry {
		return l.ifa.descView
	}
	return l.ifa.desc.Report
}

func newDescLab(t *testing.T) *descLab {
	t.Helper()
	d := &descDrv{ifs: []device.Interface{
		{Name: "GigabitEthernet1/0/1", OperUp: yes(true)},
		{Name: "GigabitEthernet1/0/2", OperUp: yes(true)},
		{Name: "GigabitEthernet1/0/3", OperUp: yes(true)},
		{Name: "GigabitEthernet1/0/4", OperUp: yes(true), Description: "typed by hand"},
		{Name: "GigabitEthernet1/0/5", OperUp: yes(false), Description: "old printer"},
		{Name: "GigabitEthernet1/0/6", OperUp: yes(true)},
		{Name: "GigabitEthernet1/0/7", OperUp: yes(false)},
		{Name: "Vlan10", OperUp: yes(true)},
	}}
	s := writeSvc(t, "iosxe", &writeDrv{})
	s.open = func(device.Device, device.Credential) (device.Driver, error) { return d, nil }
	l := &descLab{Service: s, drv: d, cfg: &core.IfDescConfig{Enabled: true}, at: time.Unix(1_800_000_000, 0)}
	s.now = func() time.Time { return l.at }
	s.ifa.cfgFn = func() (*core.IfDNSConfig, *core.IfDescConfig) { return nil, l.cfg }
	s.ifa.ptrFn = func(_ context.Context, ip string) string {
		return map[string]string{"10.0.10.3": "printer3.example.com", "10.0.10.61": "a.example.com", "10.0.10.62": "b.example.com", "10.0.10.99": "gw.example.com"}[ip]
	}
	l.sn = &Snapshot{Device: "sw1", Node: "self", Status: "ok",
		Neighbors: []device.Neighbor{
			{LocalPort: "Gi1/0/1", RemoteName: "Core1.example.com", RemotePort: "Ethernet1/7", Protocol: "lldp"},
			{LocalPort: "GigabitEthernet1/0/1", RemoteName: "other", RemotePort: "x", Protocol: "cdp"},
			{LocalPort: "Gi1/0/2", RemoteName: "N9K(FOC123)", RemotePort: "Ethernet1/8", Protocol: "cdp"},
			{LocalPort: "Gi1/0/4", RemoteName: "core2", RemotePort: "e1", Protocol: "lldp"},
			{LocalPort: "Gi1/0/7", RemoteName: "gone", RemotePort: "e1", Protocol: "lldp"},
		},
		L2: &device.L2{MACs: []device.MACEntry{{MAC: "00:11:22:33:44:03", Port: "Gi1/0/3"}, {MAC: "00:11:22:33:44:61", Port: "Gi1/0/6"}, {MAC: "00:11:22:33:44:62", Port: "Gi1/0/6"}},
			MACCount: 3,
			ARP: []device.ARPEntry{{IP: "10.0.10.3", MAC: "0011.2233.4403", Interface: "Vlan10"}, {IP: "10.0.10.61", MAC: "0011.2233.4461", Interface: "Vlan10"},
				{IP: "10.0.10.62", MAC: "0011.2233.4462", Interface: "Vlan10"}, {IP: "10.0.10.99", MAC: "0011.2233.4499", Interface: "Vlan10"}}}}
	return l
}

func TestIfDescWrites(t *testing.T) {
	l := newDescLab(t)
	rep := l.run(true)
	if l.drv.calls != 0 || len(rep.Rows) != 3 || rep.Counts["set"] != 3 || rep.Counts["kept"] != 1 || l.ifa.desc.At != 0 {
		t.Fatalf("preview: %d calls, %+v", l.drv.calls, rep)
	}
	l.cfg.Save = true
	rep = l.run(false)
	want := map[string]string{"1": "Core1 Ethernet1/7", "2": "N9K Ethernet1/8", "3": "printer3", "4": "typed by hand", "5": "old printer", "6": "", "7": ""}
	for p, w := range want {
		if got := l.drv.text("GigabitEthernet1/0/" + p); got != w {
			t.Errorf("port %s: %q, want %q", p, got, w)
		}
	}
	if l.drv.text("Vlan10") != "" || rep.Counts["set"] != 3 || l.drv.saved != 1 {
		t.Fatalf("%+v saved %d", rep, l.drv.saved)
	}
	if ev := l.Store.Events("sw1", 0, 1<<40, 9); len(ev) != 1 || !strings.Contains(ev[0].Text, "3 written, 0 removed, configuration saved by indir") {
		t.Fatal(ev)
	}

	// nothing new: nothing is sent
	n := l.drv.calls
	if rep = l.run(false); l.drv.calls != n || rep.Counts["ok"] != 3 {
		t.Fatalf("%+v", rep)
	}
	// the cable moves: its own text follows; one changed by hand meanwhile stays
	l.sn.Neighbors[0].RemotePort = "Ethernet1/9"
	l.sn.Neighbors[2].RemotePort = "Ethernet1/9"
	l.drv.ifs[1].Description = "mine now"
	l.run(false)
	if a, b := l.drv.text("GigabitEthernet1/0/1"), l.drv.text("GigabitEthernet1/0/2"); a != "Core1 Ethernet1/9" || b != "mine now" {
		t.Fatal(a, b)
	}
	// the neighbor is silent for once: the text stays
	l.sn.Neighbors = nil
	l.run(false)
	if a := l.drv.text("GigabitEthernet1/0/1"); a != "Core1 Ethernet1/9" {
		t.Fatal(a)
	}
}

func TestIfDescSurvivesARestart(t *testing.T) {
	l := newDescLab(t)
	l.run(false)
	l.ifa.loaded, l.ifa.desc = false, ifDescState{} // as a new process
	l.sn.Neighbors[0].RemotePort = "Ethernet1/9"
	l.run(false)
	if a := l.drv.text("GigabitEthernet1/0/1"); a != "Core1 Ethernet1/9" {
		t.Fatal("what it wrote before the restart was not known as its own: ", a)
	}
}

func TestIfDescOffline(t *testing.T) {
	l := newDescLab(t)
	port := "GigabitEthernet1/0/5"
	hours := func(n int) {
		for i := 0; i < n; i++ {
			l.at = l.at.Add(time.Hour)
			l.run(false)
		}
	}
	l.run(false)
	hours(7*24 - 1)
	if l.drv.text(port) != "old printer" {
		t.Fatal("removed before the 7 days")
	}
	if n := len(l.ifa.desc.Mem["sw1"].Down); n != 1 {
		t.Fatal(n)
	}
	// it was up for a moment between two looks: an event says so
	l.Store.AddEvents([]Event{{T: l.at.Unix() + 60, Device: "sw1", Kind: "interface", Subject: port, From: "up", To: "down"}})
	hours(3)
	if l.drv.text(port) != "old printer" {
		t.Fatal("removed though it was up in between")
	}
	// the device was not looked at for two days: the count starts again
	l.at = l.at.Add(48 * time.Hour)
	hours(6 * 24)
	if l.drv.text(port) != "old printer" {
		t.Fatal("removed though nobody looked for two days")
	}
	hours(30)
	if l.drv.text(port) != "" {
		t.Fatal("not removed after 7 days")
	}
	found := false
	for _, e := range l.Store.Events("sw1", 0, 1<<40, 0) {
		found = found || strings.Contains(e.Text, "0 written, 1 removed")
	}
	if !found {
		t.Fatal("no event of the removal")
	}
	// a text typed for tomorrow on a port that is still offline has its own 7 days
	l.drv.ifs[4].Description = "new server"
	hours(24)
	if l.drv.text(port) != "new server" {
		t.Fatal("a new text on an offline port was removed at once")
	}
	l2 := newDescLab(t)
	zero := 0
	l2.cfg.OfflineDays = &zero
	for i := 0; i < 24*8; i++ {
		l2.at = l2.at.Add(time.Hour)
		l2.run(false)
	}
	if l2.drv.text(port) != "old printer" {
		t.Fatal("0 days is never")
	}
}

func TestIfDescRefusedPortAndRules(t *testing.T) {
	l := newDescLab(t)
	l.sn.Neighbors[1] = device.Neighbor{LocalPort: "Gi1/0/2", RemoteName: "Core1.example.com", RemotePort: "Ethernet1/7", Protocol: "lldp"}
	l.sn.Neighbors[2] = device.Neighbor{}
	l.drv.refuse = "GigabitEthernet1/0/1"
	l.cfg.Rules = []core.IfDescRule{{Interfaces: "Gi1/0/3, vlan*"}, {Interfaces: "*", Neighbor: "to {neighbor_fqdn} ({neighbor_port}) via {protocol}", Host: "{neighbor}"}}
	rep := l.run(false)
	if l.drv.text("GigabitEthernet1/0/2") != "to Core1.example.com (Ethernet1/7) via LLDP" || l.drv.text("GigabitEthernet1/0/3") != "" {
		t.Fatalf("%+v", l.drv.ifs)
	}
	if rep.Counts["failed"] != 1 || rep.Rows[0].Error == "" {
		t.Fatalf("%+v", rep)
	}
	n := l.drv.calls
	l.at = l.at.Add(time.Hour)
	if rep = l.run(false); l.drv.calls != n || rep.Counts["failed"] != 1 {
		t.Fatalf("the refused text was sent again within the hour: %+v", rep)
	}
	l.drv.refuse = ""
	l.at = l.at.Add(24 * time.Hour)
	l.run(false)
	if l.drv.text("GigabitEthernet1/0/1") == "" {
		t.Fatal("not tried again a day later")
	}
	// a device outside the filter, and one that does not answer
	l.cfg.Devices = []string{"!sw*"}
	if rep = l.run(false); rep.Devices != 0 {
		t.Fatal(rep)
	}
	l.cfg.Devices = nil
	l.sn.Status = "bad"
	if rep = l.run(false); rep.Devices != 0 || len(rep.Skipped) != 1 {
		t.Fatal(rep)
	}
}

func TestIfDescChecksTheDeviceFirst(t *testing.T) {
	l := newDescLab(t)
	l.poll()
	l.drv.ifs[0].Description = "typed a second ago"
	l.runIfDesc(context.Background(), false, "")
	if l.drv.text("GigabitEthernet1/0/1") != "typed a second ago" {
		t.Fatal("a text typed since the last poll was written over")
	}
}

func TestIfDNSAcrossNodes(t *testing.T) {
	// two nodes; the first knows sw1, the second sw2, and sw3 is known to neither
	inv := func() ([]device.Device, map[string]device.Credential, []core.GroupConfig) {
		return []device.Device{{Name: "sw1.example.com"}, {Name: "sw2"}, {Name: "sw3"}, {Name: "lab1"}}, nil, nil
	}
	cfg := &core.IfDNSConfig{Enabled: true, Devices: []string{"*", "!lab*"}, Domains: []core.IfDNSDomain{{Domain: "a.example"}}}
	var got []core.IfDNSDev
	var had [][]core.IfDNSRec
	mk := func(id string, dev string) *Service {
		s, err := NewService(nil, nil, t.TempDir())
		if err != nil {
			t.Fatal(err)
		}
		s.invFn = inv
		s.started = time.Now().Add(-time.Hour)
		s.ifa.cfgFn = func() (*core.IfDNSConfig, *core.IfDescConfig) { return cfg, nil }
		s.ifa.runFn = func(_ *core.IfDNSConfig, d []core.IfDNSDev, h []core.IfDNSRec, dry, remove bool) (core.IfDNSReport, []core.IfDNSRec) {
			got, had = d, append(had, h)
			return core.IfDNSReport{Counts: map[string]int{}}, append(h, core.IfDNSRec{Name: fmt.Sprint(len(h))})
		}
		s.Store.SaveSnapshot(&Snapshot{Device: dev, At: time.Now().Unix(), Ports: []device.Port{{Interface: device.Interface{Name: "Vlan1", Addresses: []string{"10.0.0.1/24", "2001:db8::1/64", "2001:db8::abcd/64"}, Temporary: []string{"2001:db8::abcd/64"}}}}})
		return s
	}
	a, b := mk("a", "sw1.example.com"), mk("b", "sw2")
	up := map[string]bool{"a": true, "b": true}
	for _, x := range []struct {
		s  *Service
		id string
	}{{a, "a"}, {b, "b"}} {
		x.s.members = func() []Member {
			return []Member{{NodeID: x.id, Self: true, Up: true}, {NodeID: map[string]string{"a": "b", "b": "a"}[x.id], Up: up["a"] && up["b"]}}
		}
		x.s.fanFn = func(_ context.Context, m queryMsg, _ time.Duration) ([]queryReply, []NodeError) {
			var out []queryReply
			for id, n := range map[string]*Service{"a": a, "b": b} {
				if !up[id] {
					continue
				}
				var q queryMsg // over the wire and back
				var r, w queryReply
				j, _ := json.Marshal(m)
				json.Unmarshal(j, &q)
				r = n.answer(q)
				j, _ = json.Marshal(r)
				json.Unmarshal(j, &w)
				out = append(out, w)
			}
			return out, nil
		}
	}
	if !a.ifDNSLeader() || b.ifDNSLeader() {
		t.Fatal("one node registers, the lowest")
	}
	if err := b.RunIfDNS(context.Background(), false, false, "alice"); err != nil { // asked on b, done by a
		t.Fatal(err)
	}
	a.wg.Wait()
	b.wg.Wait()
	var names []string
	for _, d := range got {
		names = append(names, fmt.Sprintf("%s/%s/%v/%d", d.Name, d.Host, d.Known, len(d.Ifs)))
	}
	sort.Strings(names)
	if a := got[0].Ifs[0].Addrs; len(a) != 2 || a[1] != "2001:db8::1/64" {
		t.Fatal("a temporary address is there, or a lasting one is not: ", a)
	}
	if !reflect.DeepEqual(names, []string{"sw1.example.com/sw1/true/1", "sw2/sw2/true/1", "sw3/sw3/false/0"}) {
		t.Fatal(names)
	}
	if v := b.IfDNSStatus(context.Background()); v.Node != "a" || v.Records != 1 || v.Next <= v.At {
		t.Fatalf("%+v", v)
	}
	// a goes away: b goes on with what a registered
	up["a"] = false
	b.ifAutoDue()
	b.wg.Wait()
	if len(had) != 1 {
		t.Fatal("it ran again before the hour was over")
	}
	b.ifa.dns.At -= 3600
	b.ifAutoDue()
	b.wg.Wait()
	if len(had) != 2 || len(had[1]) != 1 {
		t.Fatalf("%v", had)
	}
}

func TestPortDescr(t *testing.T) {
	for i, v := range []map[string]any{
		{"port": map[string]any{"id": map[string]any{"value": "aa:bb:cc:dd:ee:ff"}, "descr": "eth3"}},
		{"neighbor_info": map[string]any{"port_description": "eth3"}},
		{"lldp-remote-port-description": []any{map[string]any{"data": "eth3"}}},
		{"neighborInterfaceInfo": map[string]any{"interfaceDescription": "eth3"}},
	} {
		if got := portDescr(v); got != "eth3" {
			t.Errorf("%d: %q", i, got)
		}
		n := []device.Neighbor{{RemoteName: "srv", RemotePort: "aa:bb:cc:dd:ee:ff", Protocol: "lldp", Detail: v}}
		if w, _ := neighborText(&core.DefIfDescRules[0], n, "sw1", "e1", 100); w.text != "srv eth3" {
			t.Errorf("%d: %+v", i, w)
		}
	}
	n := []device.Neighbor{{RemoteName: "srv", RemotePort: "aa:bb:cc:dd:ee:ff", Protocol: "lldp"}}
	if w, _ := neighborText(&core.DefIfDescRules[0], n, "sw1", "e1", 100); w.text != "srv" {
		t.Errorf("%+v", w)
	}
}

func TestIfDescLeavesTheProperOneAlone(t *testing.T) {
	l := newDescLab(t)
	port := "GigabitEthernet1/0/1"
	l.drv.ifs[0].Description = "core1 Et1/7" // typed, and says what this would write
	l.drv.ifs[1].Description, l.drv.ifs[2].Description = "N9K Ethernet1/8", "printer3"
	if rep := l.run(false); l.drv.calls != 0 || rep.Counts["ok"] != 3 {
		t.Fatalf("%d changes, %+v", l.drv.calls, rep)
	}
	l.sn.Neighbors[0].RemotePort = "Ethernet1/9" // it is still the one somebody typed
	if rep := l.run(false); l.drv.text(port) != "core1 Et1/7" || rep.Counts["kept"] != 1+1 {
		t.Fatalf("%q %+v", l.drv.text(port), rep)
	}
}

func TestIfDescSeveralNeighbors(t *testing.T) {
	l := newDescLab(t)
	port := "GigabitEthernet1/0/3" // ARP knows one host there: printer3
	phone := device.Neighbor{LocalPort: "Gi1/0/3", RemoteName: "SEP001122334455", RemotePort: "Port 1", Protocol: "lldp", Detail: map[string]any{"capabilities": map[string]any{"mac-bridge": []any{nil}, "telephone": []any{nil}}}}
	pc := device.Neighbor{LocalPort: "Gi1/0/3", RemoteName: "pc7.example.com", RemotePort: "00:11:22:33:44:77", Protocol: "lldp"}
	sw := device.Neighbor{LocalPort: "Gi1/0/3", RemoteName: "desk-sw", RemotePort: "Gi0/8", Protocol: "lldp", Detail: map[string]any{"capabilities": map[string]any{"mac-bridge": []any{nil}}}}
	l.sn.Neighbors = []device.Neighbor{phone, pc}
	rep := l.run(false)
	if l.drv.text(port) != "" || rep.Counts["several"] != 1 || len(rep.Rows) != 1 || rep.Rows[0].Error != "SEP001122334455 Port 1, pc7" || rep.Rows[0].From != "lldp" {
		t.Fatalf("%q %+v", l.drv.text(port), rep)
	}
	l.sn.Neighbors = []device.Neighbor{phone, sw, sw} // the switch, seen twice
	if rep = l.run(false); l.drv.text(port) != "desk-sw Gi0/8" || rep.Counts["several"] != 0 {
		t.Fatalf("%q %+v", l.drv.text(port), rep)
	}
	l.sn.Neighbors = []device.Neighbor{sw, pc} // not known what the other one is; what was written stays
	if rep = l.run(false); l.drv.text(port) != "desk-sw Gi0/8" || rep.Counts["several"] != 1 {
		t.Fatalf("%q %+v", l.drv.text(port), rep)
	}
	l.drv.ifs[2].Description = "typed" // nothing would be written there anyway: not listed
	if rep = l.run(false); rep.Counts["several"] != 0 || rep.Counts["kept"] == 0 {
		t.Fatalf("%+v", rep)
	}
}

func TestNeighborKind(t *testing.T) {
	m := func(k string, v any) map[string]any { return map[string]any{k: v} }
	for i, c := range []struct {
		proto  string
		detail map[string]any
		want   int
	}{
		{"lldp", m("neighbor_info", map[string]any{"chassis_capability_available": "Bridge, WLAN, Router, Telephone", "chassis_capability_enabled": "Bridge, Router"}), kindSwitch}, // AOS-CX
		{"lldp", m("neighbor_info", m("chassis_capability_enabled", "Bridge, Telephone")), kindEnd},
		{"lldp", m("systemCapabilities", map[string]any{"bridge": true, "router": false}), kindSwitch}, // EOS
		{"lldp", m("systemCapabilities", map[string]any{"stationOnly": true}), kindEnd},
		{"lldp", m("enabledCapability", "B, R"), kindSwitch}, // NX-OS
		{"lldp", m("enabled_capability", "S"), kindEnd},
		{"cdp", m("capability", []any{"router", "switch", "IGMP_cnd_filtering"}), kindSwitch},
		{"cdp", m("capability", "R S I"), kindSwitch},
		{"cdp", m("capability", "Switch IGMP"), kindSwitch}, // IOS-XE
		{"cdp", m("capability", "Host Phone Two-port Mac Relay"), kindEnd},
		{"cdp", m("capability", "Router Trans-Bridge"), kindEnd},
		{"lldp", m("lldp-remote-system-capabilities-enabled", []any{m("data", "Bridge Router")}), kindSwitch},                                                                     // Junos
		{"lldp", m("chassis", m("sw9", m("capability", []any{map[string]any{"type": "Bridge", "enabled": true}, map[string]any{"type": "Wlan", "enabled": false}}))), kindSwitch}, // lldpctl
		{"lldp", m("chassis", m("srv", m("capability", map[string]any{"type": "Station", "enabled": true}))), kindEnd},
		{"lldp", m("port", m("descr", "bridge")), kindUnknown},
		{"lldp", nil, kindUnknown},
	} {
		if got := neighborKind(&device.Neighbor{Protocol: c.proto, Detail: c.detail}); got != c.want {
			t.Errorf("%d: %d, want %d", i, got, c.want)
		}
	}
}
