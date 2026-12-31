package nms

import (
	"context"
	"sync"
	"testing"
	"time"

	"indir/device"
	"indir/internal/core"
)

// the collector of the tests, with names for the interfaces of sw1's exporter
type ifFake struct {
	fakeCollector
	top   *[]map[string]any
	empty bool
}

func (f ifFake) Read(ctx context.Context, tool string, args map[string]any) (any, error) {
	if tool == "flow_top" && args["by"] == "interface" {
		f.mu.Lock()
		*f.top = append(*f.top, args)
		f.mu.Unlock()
		return map[string]any{"rows": []any{
			map[string]any{"group": map[string]any{"exporter": "10.0.0.1", "ifindex": "7", "direction": "in"}, "names": map[string]any{"interface": "1/1/1"}},
			map[string]any{"group": map[string]any{"exporter": "10.0.0.1", "ifindex": "7", "direction": "out"}, "names": map[string]any{"interface": "1/1/1"}},
			map[string]any{"group": map[string]any{"exporter": "10.0.0.1", "ifindex": "21"}, "names": map[string]any{"interface": "HundredGigE1/0/21"}},
			map[string]any{"group": map[string]any{"exporter": "10.0.0.1", "ifindex": "9"}, "names": map[string]any{}}, // no name: unknown
		}}, nil
	}
	if tool == "flow_timeseries" && args["by"] == "interface" {
		if _, err := f.fakeCollector.Read(ctx, tool, args); err != nil || f.empty {
			return map[string]any{"series": []any{map[string]any{"points": []any{}}}}, err
		}
		return map[string]any{"step_sec": 60.0, "series": []any{map[string]any{"points": []any{}},
			map[string]any{"group": map[string]any{"ifindex": args["interface"], "direction": "in"}, "points": []any{map[string]any{"t": 60.0, "bytes": 10.0}}}}}, nil
	}
	return f.fakeCollector.Read(ctx, tool, args)
}

func TestInterfaceFlows(t *testing.T) {
	s, err := NewService(nil, nil, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	var mu sync.Mutex
	var calls []string
	var args, top []map[string]any
	devs := []device.Device{
		{Name: "sw1", Platform: "iosxe", Address: "10.0.0.1", Credential: "x"},
		{Name: "flow1", Platform: "flowdir", Address: "10.5.0.1", Credential: "k"},
	}
	s.invFn = func() ([]device.Device, map[string]device.Credential, []core.GroupConfig) {
		return devs, map[string]device.Credential{"k": {Name: "k", Token: "t"}}, nil
	}
	s.open = func(d device.Device, c device.Credential) (device.Driver, error) {
		return ifFake{fakeCollector: fakeCollector{kind: "flow", mu: &mu, calls: &calls, args: &args}, top: &top}, nil
	}
	listMu.Lock()
	listCache = map[string]listEntry{}
	listMu.Unlock()
	ifMu.Lock()
	ifCache = map[string]ifMap{}
	ifReplies = map[string]ifReply{}
	ifMu.Unlock()

	rep, err := s.InterfaceFlows(context.Background(), "sw1", "1/1/1", 1000, 4600)
	if err != nil || len(rep.Parts) != 1 || rep.Parts[0].Error != "" || rep.Parts[0].Data == nil {
		t.Fatalf("the interface is found by its name: %v %+v", err, rep)
	}
	d := rep.Parts[0].Data.(map[string]any)
	if d["exporter"] != "10.0.0.1" || d["ifindex"] != "7" || d["series"] == nil {
		t.Fatalf("data %+v", d)
	}
	var got map[string]any
	for _, a := range args {
		if a["by"] == "interface" && a["interface"] != nil {
			got = a
		}
	}
	if got == nil || got["interface"] != "7" || got["exporter"] != "10.0.0.1" {
		t.Fatalf("the series is asked for that ifIndex of that exporter: %+v", args)
	}
	// the names are kept: a second interface does not ask for them again; the name is matched without regard to case
	rep, _ = s.InterfaceFlows(context.Background(), "sw1", "1/1/2", 1000, 4600)
	if len(rep.Parts) != 1 || rep.Parts[0].Data != nil || rep.Parts[0].Error != "" {
		t.Fatalf("an interface the exporter never named has nothing: %+v", rep.Parts)
	}
	rep, _ = s.InterfaceFlows(context.Background(), "sw1", "1/1/1", 1000, 4600)
	if rep.Parts[0].Data == nil {
		t.Fatalf("again: %+v", rep.Parts)
	}
	if len(top) != 1 {
		t.Fatalf("the interface names are asked once, not %d times", len(top))
	}
	// the exporter writes the type in full, the device in short
	rep, _ = s.InterfaceFlows(context.Background(), "sw1", "Hu1/0/21", 1000, 4600)
	if rep.Parts[0].Data == nil || rep.Parts[0].Data.(map[string]any)["ifindex"] != "21" {
		t.Fatalf("Hu1/0/21 is HundredGigE1/0/21: %+v", rep.Parts)
	}
	// a device that no exporter is: nothing
	devs[0].Address = "10.9.9.9"
	ifMu.Lock()
	ifReplies = map[string]ifReply{}
	ifMu.Unlock()
	rep, _ = s.InterfaceFlows(context.Background(), "sw1", "1/1/1", 1000, 4600)
	for _, p := range rep.Parts {
		if p.Data != nil {
			t.Fatalf("no exporter is this device: %+v", p)
		}
	}
}

func TestIfKeyLongAndShort(t *testing.T) {
	if ifKey("HundredGigE1/0/21") != ifKey("Hu1/0/21") || ifKey("Hu1/0/21") == ifKey("Hu1/0/22") {
		t.Errorf("%q %q", ifKey("HundredGigE1/0/21"), ifKey("Hu1/0/21"))
	}
}

func TestInterfaceFlowsAnswerIsKeptHalfAMinute(t *testing.T) {
	s, _, args := collectService(t)
	ifMu.Lock()
	ifReplies = map[string]ifReply{}
	ifMu.Unlock()
	now := time.Now().Unix()
	for i := 0; i < 3; i++ {
		if _, err := s.InterfaceFlows(context.Background(), "sw1", "1/1/1", now-3600+int64(i), now+int64(i)); err != nil {
			t.Fatal(err)
		}
	}
	n := 0
	for _, a := range *args {
		if a["by"] == "interface" {
			n++
		}
	}
	if n > 1 {
		t.Fatalf("asked %d times", n)
	}
	// the charts dragged back: another stretch of the same width is not answered with this one
	for _, back := range []int64{7200, 14400, 14400} {
		if _, err := s.InterfaceFlows(context.Background(), "sw1", "1/1/1", now-3600-back, now-back); err != nil {
			t.Fatal(err)
		}
	}
	m := 0
	for _, a := range *args {
		if a["by"] == "interface" {
			m++
		}
	}
	if m-n != 2 {
		t.Fatalf("two stretches of the past asked %d times", m-n)
	}
}

func TestPortIfIndexFromFortiGateAndAOSCX(t *testing.T) {
	s, err := NewService(nil, nil, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	_ = s
	for _, c := range []struct {
		props map[string]any
		want  string
	}{
		{map[string]any{"snmp-index": float64(13), "name": "port13"}, "13"},
		{map[string]any{"status": map[string]any{"ifindex": float64(5)}}, "5"},
		{map[string]any{"if_index": "7"}, "7"},
		{map[string]any{"snmp-index": float64(0)}, ""},
		{map[string]any{"if-index": float64(20), "name": "GigabitEthernet1/0/12"}, "20"},
	} {
		if got := ifIndexOf(c.props); got != c.want {
			t.Errorf("%v: %q, want %q", c.props, got, c.want)
		}
	}
}

// The device's ports' ifIndexes are read from its snapshot once, not for every chart.
func TestPortIfIndexIsKept(t *testing.T) {
	s, err := NewService(nil, nil, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	asked := 0
	port := func(n string, x float64) device.Port {
		return device.Port{Interface: device.Interface{Name: n}, Properties: map[string]any{"snmp-index": x}}
	}
	sn := &Snapshot{Device: "fw1", At: 1, Ports: []device.Port{port("port13", 13), port("port14", 14)}}
	s.fanFn = func(context.Context, queryMsg, time.Duration) ([]queryReply, []NodeError) {
		asked++
		return []queryReply{{Snap: sn}}, nil
	}
	for _, c := range [][2]string{{"port13", "13"}, {"port14", "14"}, {"port15", ""}, {"port13", "13"}} {
		if got := portIfIndex(s, context.Background(), "fw1", c[0]); got != c[1] {
			t.Errorf("%s: %q", c[0], got)
		}
	}
	if asked != 1 {
		t.Errorf("the snapshot was asked for %d times", asked)
	}
}

// A server that exports nothing has the flows to and from its interface's addresses; any other device does not.
func TestInterfaceFlowsOfAServer(t *testing.T) {
	for _, c := range []struct {
		platform, address, ifname string
		empty, want               bool
	}{
		{"linux", "10.9.9.9", "eth0", false, true},
		{"linux", "10.0.0.1", "eth0", true, true},   // it exports, but nothing under this ifIndex
		{"linux", "10.9.9.9", "lo", false, false},   // an anycast address
		{"linux", "10.9.9.9", "eth1", false, false}, // link-local only
		{"iosxe", "10.9.9.9", "eth0", false, false},
	} {
		s, err := NewService(nil, nil, t.TempDir())
		if err != nil {
			t.Fatal(err)
		}
		var mu sync.Mutex
		var calls []string
		var args, top []map[string]any
		s.invFn = func() ([]device.Device, map[string]device.Credential, []core.GroupConfig) {
			return []device.Device{{Name: "web1", Platform: c.platform, Address: c.address}, {Name: "flow1", Platform: "flowdir", Address: "10.5.0.1", Credential: "k"}},
				map[string]device.Credential{"k": {Name: "k", Token: "t"}}, nil
		}
		s.open = func(device.Device, device.Credential) (device.Driver, error) {
			return ifFake{fakeCollector: fakeCollector{kind: "flow", mu: &mu, calls: &calls, args: &args}, top: &top, empty: c.empty}, nil
		}
		port := func(n string, x float64, a ...string) device.Port {
			return device.Port{Interface: device.Interface{Name: n, Addresses: a}, Properties: map[string]any{"ifindex": x}}
		}
		sn := &Snapshot{Device: "web1", At: 1, Ports: []device.Port{port("lo", 1, "127.0.0.1/8", "10.253.0.1/32"),
			port("eth0", 2, "10.1.1.5/24", "2001:db8::5/64", "fe80::1/64"), port("eth1", 3, "fe80::2/64")}}
		s.fanFn = func(context.Context, queryMsg, time.Duration) ([]queryReply, []NodeError) {
			return []queryReply{{Snap: sn}}, nil
		}
		listMu.Lock()
		listCache = map[string]listEntry{}
		listMu.Unlock()
		ifMu.Lock()
		ifCache, ifReplies = map[string]ifMap{}, map[string]ifReply{}
		ifMu.Unlock()
		rep, err := s.InterfaceFlows(context.Background(), "web1", c.ifname, 0, 4600)
		if err != nil || len(rep.Parts) != 1 {
			t.Fatalf("%+v: %v %+v", c, err, rep)
		}
		d, _ := rep.Parts[0].Data.(map[string]any)
		if (d != nil) != c.want {
			t.Errorf("%+v: data %+v", c, d)
			continue
		}
		if !c.want {
			continue
		}
		asked := map[string]any{}
		for _, a := range args {
			for _, k := range []string{"src", "dst"} {
				if a[k] != nil {
					asked[k] = a[k]
				}
			}
		}
		if asked["src"] != "10.1.1.5,2001:db8::5" || asked["dst"] != asked["src"] || d["hosts"] == nil || rep.Parts[0].Error != "" {
			t.Errorf("%+v: asked %v, %+v", c, asked, rep.Parts[0])
		}
	}
}
