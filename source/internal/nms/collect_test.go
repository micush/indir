package nms

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"reflect"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"indir/device"
	"indir/internal/core"
)

// fakeCollector is a flowdir or logdir driver that answers from tables and remembers what it was asked.
type fakeCollector struct {
	kind  string
	mu    *sync.Mutex
	calls *[]string
	args  *[]map[string]any
}

// No test asks the network which address of a collector serves its pages.
func init() {
	guiLookup = func(context.Context, string) ([]netip.Addr, error) { return nil, errors.New("no network in tests") }
	guiAnswers = func(context.Context, string) bool { return true }
}

func (f fakeCollector) Facts(context.Context) (device.Facts, error)            { return device.Facts{}, nil }
func (f fakeCollector) Interfaces(context.Context) ([]device.Interface, error) { return nil, nil }
func (f fakeCollector) Neighbors(context.Context) ([]device.Neighbor, error)   { return nil, nil }
func (f fakeCollector) Config(context.Context) (string, error)                 { return "", nil }
func (f fakeCollector) Show(context.Context, string) (string, error)           { return "", nil }
func (f fakeCollector) Close(context.Context)                                  {}
func (f fakeCollector) Kind() string                                           { return f.kind }

func (f fakeCollector) Read(_ context.Context, tool string, args map[string]any) (any, error) {
	if tool == "list_nodes" { // the web address of the collector: not one of the reads a test counts
		return []any{map[string]any{"addr": "node1:19997", "primary": true, "reachable": true}}, nil
	}
	f.mu.Lock()
	*f.calls = append(*f.calls, tool)
	*f.args = append(*f.args, args)
	f.mu.Unlock()
	src, _ := args["source"].(string)
	switch tool {
	case "flow_exporters":
		return map[string]any{"exporters": []any{
			map[string]any{"addr": "10.0.0.1", "name": "sw1"},
			map[string]any{"addr": "10.0.0.2", "name": "sw2"},
			map[string]any{"addr": "x.x.x.x"},
		}}, nil
	case "flow_timeseries":
		return map[string]any{"series": []any{map[string]any{"points": []any{map[string]any{"t": 1.0, "bytes": 10.0}}}}}, nil
	case "flow_top":
		if args["by"] == "service" {
			return nil, errors.New("boom")
		}
		return map[string]any{"rows": []any{}}, nil
	case "logs_senders":
		return map[string]any{"senders": []any{
			map[string]any{"addr": "10.0.0.1", "messages": 5.0},
			map[string]any{"addr": "10.9.9.9", "host": "SW1.example.com", "messages": 50.0},
			map[string]any{"addr": "10.0.0.3", "host": "sw3", "messages": 9.0},
		}}, nil
	case "logs_stats":
		n := map[string]float64{"10.0.0.1": 5, "10.9.9.9": 50, "": 7}[src]
		return map[string]any{"total": n, "by_severity": map[string]any{"err": n}, "step_s": 60.0,
			"series":          []any{map[string]any{"t": 60.0, "count": n}, map[string]any{"t": 120.0, "count": 1.0}},
			"severity_series": map[string]any{"error": []any{n, 1.0}},
			"top_programs":    []any{map[string]any{"name": "sshd", "count": n}}}, nil
	case "logs_search":
		if src == "" { // no source: every sender's
			return map[string]any{"messages": []any{
				map[string]any{"t": 100.0, "source": "10.0.0.1", "host": "x", "message": "one"},
				map[string]any{"t": 200.0, "source": "10.7.7.7", "host": "SW1.example.com", "message": "two"},
				map[string]any{"t": 300.0, "source": "10.8.8.8", "host": "stranger", "message": "three"}}}, nil
		}
		t := map[string]float64{"10.0.0.1": 300, "10.9.9.9": 200}[src]
		return map[string]any{"messages": []any{map[string]any{"t": t, "message": "from " + src}, map[string]any{"t": t + 1000, "message": "later " + src}}}, nil
	}
	return nil, errors.New("unknown tool " + tool)
}

func collectService(t *testing.T) (*Service, *[]string, *[]map[string]any) {
	s, err := NewService(nil, nil, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	var mu sync.Mutex
	var calls []string
	var args []map[string]any
	devs := []device.Device{
		{Name: "sw1", Platform: "iosxe", Address: "10.0.0.1", Credential: "x"},
		{Name: "flow1", Platform: "flowdir", Address: "10.5.0.1", Credential: "k"},
		{Name: "flow2", Platform: "flowdir", Address: "10.5.0.2", Credential: "k", Disabled: true},
		{Name: "log1", Platform: "logdir", Address: "10.6.0.1", Credential: "k"},
	}
	s.invFn = func() ([]device.Device, map[string]device.Credential, []core.GroupConfig) {
		return devs, map[string]device.Credential{"k": {Name: "k", Token: "t"}}, nil
	}
	s.open = func(d device.Device, c device.Credential) (device.Driver, error) {
		if c.Token != "t" {
			t.Errorf("%s opened with credential %+v", d.Name, c)
		}
		return fakeCollector{kind: strings.TrimSuffix(d.Platform, "dir"), mu: &mu, calls: &calls, args: &args}, nil
	}
	listMu.Lock()
	listCache = map[string]listEntry{}
	listMu.Unlock()
	return s, &calls, &args
}

func TestDeviceFlowsMatchExporter(t *testing.T) {
	s, calls, args := collectService(t)
	to := time.Now().Unix() - 60
	from := to - 3600
	rep, err := s.Flows(context.Background(), "sw1", from, to)
	if err != nil {
		t.Fatal(err)
	}
	if len(rep.Parts) != 1 || rep.Parts[0].Collector != "flow1" {
		t.Fatalf("parts %+v: want flow1 only (flow2 is off)", rep.Parts)
	}
	p := rep.Parts[0]
	if strings.Join(p.Matched, ",") != "10.0.0.1" || p.Hidden != 1 {
		t.Fatalf("matched %v hidden %d", p.Matched, p.Hidden)
	}
	d := p.Data.(map[string]any)
	if d["series"] == nil || d["conversations"] == nil || d["interfaces"] == nil || d["services"] != nil {
		t.Fatalf("data %v", d)
	}
	if !strings.Contains(p.Error, "services: boom") {
		t.Fatalf("error %q", p.Error)
	}
	for i, c := range *calls {
		if c != "flow_exporters" {
			a := (*args)[i]
			if a["exporter"] != "10.0.0.1" || a["from"] != fmt.Sprint(from) || a["to"] != fmt.Sprint(to) {
				t.Fatalf("%s asked with %v", c, a)
			}
		}
	}
	// the exporter list is kept: a second look asks for it no more
	n := 0
	s.Flows(context.Background(), "sw1", 1000, 4600)
	for _, c := range *calls {
		if c == "flow_exporters" {
			n++
		}
	}
	if n != 1 {
		t.Fatalf("flow_exporters asked %d times", n)
	}
	if _, err := s.Flows(context.Background(), "nope", 1, 2); err == nil {
		t.Fatal("an unknown device was answered")
	}
	// ten hours ago there are only whole hours: the totals are of the nearest ones, the series of every one the stretch touches
	*calls, *args = nil, nil
	if _, err = s.Flows(context.Background(), "sw1", from-10*3600, to-10*3600); err != nil {
		t.Fatal(err)
	}
	for i, a := range *args {
		f, _ := a["from"].(string)
		n, _ := strconv.ParseInt(f, 10, 64)
		if (*calls)[i] != "flow_exporters" && n%3600 != 0 {
			t.Fatalf("%s asked with %v", (*calls)[i], a)
		}
	}
}

func TestDeviceLogsBySenderAddressAndName(t *testing.T) {
	s, _, args := collectService(t)
	rep, err := s.Logs(context.Background(), "sw1", 0, 3600, "link down", "err", "", "", 3)
	if err != nil {
		t.Fatal(err)
	}
	p := rep.Parts[0]
	if p.Collector != "log1" || strings.Join(p.Matched, ",") != "10.9.9.9,10.0.0.1" {
		t.Fatalf("part %+v: want the named sender first (more messages), then the address", p)
	}
	d := p.Data.(map[string]any)
	st := d["stats"].(map[string]any)
	if st["total"] != 55.0 || st["by_severity"].(map[string]any)["err"] != 55.0 {
		t.Fatalf("stats %v", st)
	}
	if ss := st["severity_series"].(map[string]any)["error"].([]float64); ss[0] != 55 || ss[1] != 2 {
		t.Fatalf("severity series %v", ss)
	}
	if ser := st["series"].([]map[string]any); len(ser) != 2 || ser[0]["count"] != 55.0 {
		t.Fatalf("series %v", ser)
	}
	m := d["messages"].(map[string]any)
	ms := m["messages"].([]any)
	if len(ms) != 3 || m["truncated"] != true || ms[0].(map[string]any)["t"] != 300.0 || ms[2].(map[string]any)["t"] != 1300.0 {
		t.Fatalf("messages %v", m)
	}
	for _, a := range *args {
		if a["source"] != nil && (a["q"] != "link down" || a["severity"] != "err" || a["from"] != "0") {
			t.Fatalf("asked with %v", a)
		}
	}
	if _, err := s.Logs(context.Background(), "sw1", 0, 1, "", "bad", "", "", 0); err == nil {
		t.Fatal("a wrong severity was taken")
	}
	// the filter box's host= and program= reach LogDirector (both of its calls); a bad one is refused before any call
	n := len(*args)
	if _, err := s.Logs(context.Background(), "sw1", 0, 3600, "", "", "sw*", "sshd", 3); err != nil {
		t.Fatal(err)
	}
	seen := false
	for _, a := range (*args)[n:] {
		if a["source"] != nil {
			seen = true
			if a["host"] != "sw*" || a["program"] != "sshd" {
				t.Fatalf("asked with %v", a)
			}
		}
	}
	if !seen {
		t.Fatal("LogDirector was not asked")
	}
	if _, err := s.Logs(context.Background(), "sw1", 0, 1, "", "", "a b;", "", 0); err == nil {
		t.Fatal("a host with a space and a semicolon was taken")
	}
}

func TestNoCollectorSaysWhy(t *testing.T) {
	s, _, _ := collectService(t)
	s.invFn = func() ([]device.Device, map[string]device.Credential, []core.GroupConfig) {
		return []device.Device{{Name: "sw1", Platform: "iosxe", Address: "10.0.0.1"}}, nil, nil
	}
	rep, err := s.Flows(context.Background(), "sw1", 0, 1)
	if err != nil || rep.None == "" || len(rep.Parts) != 0 {
		t.Fatalf("%+v %v", rep, err)
	}
}

func TestMatchListNames(t *testing.T) {
	l := []map[string]any{{"addr": "1.2.3.4", "rdns": "core1.example.net."}, {"addr": "1.2.3.5", "rev": "core10"}, {"addr": "2001:db8:x:x::x"}}
	m, hidden := matchList(l, nil, []string{"core1"})
	if len(m) != 1 || str(m[0], "addr") != "1.2.3.4" || hidden != 1 {
		t.Fatalf("%v %d", m, hidden)
	}
	if logStep(3600) != "1m" || logStep(86400) != "30m" || logStep(90*86400) != "1d" {
		t.Fatal("steps")
	}
}

func TestOnSameGateway(t *testing.T) {
	cols := []device.Device{{Name: "flowdir-a"}, {Name: "flowdir-b"}}
	groups := []core.GroupConfig{
		{GroupID: 1, Devices: []string{"sw-a", "flowdir-a"}},
		{GroupID: 2, Devices: []string{"sw-b", "flowdir-b"}},
		{GroupID: 3, Devices: []string{"sw-c"}},
	}
	if got, same := onSameGateway("sw-b", cols, groups); !same || len(got) != 1 || got[0].Name != "flowdir-b" {
		t.Errorf("own gateway: %v %+v", same, got)
	}
	if got, same := onSameGateway("sw-c", cols, groups); same || len(got) != 2 {
		t.Errorf("no collector on its gateway: every one is asked: %v %+v", same, got)
	}
	if got, same := onSameGateway("sw-x", cols, groups); same || len(got) != 2 {
		t.Errorf("a device on no gateway: %v %+v", same, got)
	}
}

// The collector on the device's gateway answers; when it is down, the others are asked.
func TestFlowsCollectorFailover(t *testing.T) {
	s, err := NewService(nil, nil, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	var mu sync.Mutex
	var calls []string
	var args []map[string]any
	devs := []device.Device{
		{Name: "sw1", Platform: "iosxe", Address: "10.0.0.1", Credential: "x"},
		{Name: "flowA", Platform: "flowdir", Address: "10.5.0.1", Credential: "k"},
		{Name: "flowB", Platform: "flowdir", Address: "10.5.0.2", Credential: "k"},
	}
	groups := []core.GroupConfig{{GroupID: 1, Devices: []string{"sw1", "flowA"}}, {GroupID: 2, Devices: []string{"flowB"}}}
	s.invFn = func() ([]device.Device, map[string]device.Credential, []core.GroupConfig) {
		return devs, map[string]device.Credential{"k": {Name: "k", Token: "t"}}, groups
	}
	down := map[string]bool{}
	s.open = func(d device.Device, c device.Credential) (device.Driver, error) {
		if down[d.Name] {
			return nil, errors.New("connection refused")
		}
		return fakeCollector{kind: "flow", mu: &mu, calls: &calls, args: &args}, nil
	}
	listMu.Lock()
	listCache = map[string]listEntry{}
	listMu.Unlock()
	rep, err := s.Flows(context.Background(), "sw1", 1000, 4600)
	if err != nil || rep.Scope != "gateway" || len(rep.Parts) != 1 || rep.Parts[0].Collector != "flowA" {
		t.Fatalf("its own gateway's collector only: %v %+v", err, rep)
	}
	down["flowA"] = true
	rep, err = s.Flows(context.Background(), "sw1", 1000, 4600)
	if err != nil || rep.Scope != "other" || len(rep.Parts) != 2 || rep.Parts[0].Error == "" || rep.Parts[1].Collector != "flowB" || rep.Parts[1].Error != "" && !strings.Contains(rep.Parts[1].Error, "services") {
		t.Fatalf("the others are asked when it is down: %v %+v", err, rep)
	}
}

// With no collector on the device's gateway they are asked one after the other, the next only when the one before gave nothing.
func TestFlowsCollectorsOneByOne(t *testing.T) {
	s, err := NewService(nil, nil, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	var mu sync.Mutex
	var calls []string
	var args []map[string]any
	devs := []device.Device{
		{Name: "sw1", Platform: "iosxe", Address: "10.0.0.1", Credential: "x"},
		{Name: "flowA", Platform: "flowdir", Address: "10.5.0.1", Credential: "k"},
		{Name: "flowB", Platform: "flowdir", Address: "10.5.0.2", Credential: "k"},
		{Name: "flowC", Platform: "flowdir", Address: "10.5.0.3", Credential: "k"},
	}
	s.invFn = func() ([]device.Device, map[string]device.Credential, []core.GroupConfig) {
		return devs, map[string]device.Credential{"k": {Name: "k", Token: "t"}}, nil
	}
	down := map[string]bool{"flowA": true}
	opened := []string{}
	s.open = func(d device.Device, c device.Credential) (device.Driver, error) {
		mu.Lock()
		opened = append(opened, d.Name)
		mu.Unlock()
		if down[d.Name] {
			return nil, errors.New("connection refused")
		}
		return fakeCollector{kind: "flow", mu: &mu, calls: &calls, args: &args}, nil
	}
	listMu.Lock()
	listCache = map[string]listEntry{}
	listMu.Unlock()
	rep, err := s.Flows(context.Background(), "sw1", 1000, 4600)
	if err != nil || len(rep.Parts) != 2 || rep.Parts[0].Collector != "flowA" || rep.Parts[0].Error == "" || rep.Parts[1].Collector != "flowB" || strings.Join(opened, ",") != "flowA,flowB" {
		t.Fatalf("A is down, B knows the device, C is never asked: %v opened %v %+v", err, opened, rep.Parts)
	}
	if rep.Parts[0].GUI == "" || rep.Parts[1].GUI == "" { // the tiles on the Flows tab link to it: it must survive the collector's own answer
		t.Fatalf("gui lost: %q %q", rep.Parts[0].GUI, rep.Parts[1].GUI)
	}
}

func TestLogsAllMergesAndNamesDevices(t *testing.T) {
	s, _, args := collectService(t)
	rep, err := s.LogsAll(context.Background(), 1000, 4600, "boom", "err", "", "", 50)
	if err != nil {
		t.Fatal(err)
	}
	if len(rep.Parts) != 1 || rep.Parts[0].Collector != "log1" || rep.Parts[0].Error != "" {
		t.Fatalf("parts: %+v", rep.Parts)
	}
	d := rep.Parts[0].Data.(map[string]any)
	if n := d["stats"].(map[string]any)["total"]; n != 7.0 {
		t.Errorf("total %v", n)
	}
	var dev []string
	for _, x := range d["messages"].(map[string]any)["messages"].([]any) {
		m := x.(map[string]any)
		dev = append(dev, str(m, "message")+"="+str(m, "device"))
	}
	if strings.Join(dev, " ") != "one=sw1 two=sw1 three=" { // by address, by host name, and a stranger
		t.Errorf("devices: %v", dev)
	}
	for _, a := range *args {
		if _, has := a["source"]; has {
			t.Errorf("a fleet search names a source: %v", a)
		}
	}
	if _, err := s.LogsAll(context.Background(), 1, 2, "", "loud", "", "", 0); err == nil {
		t.Errorf("a bad severity was taken")
	}
}

func TestDedupeLogs(t *testing.T) {
	a := map[string]any{"messages": []any{map[string]any{"t": 1.0, "message": "m"}, map[string]any{"t": 2.0, "message": "n"}}}
	b := map[string]any{"messages": []any{map[string]any{"t": 1.0, "message": "m"}}}
	out := dedupeLogs([]map[string]any{a, b})
	if len(out[0]["messages"].([]any)) != 2 || len(out[1]["messages"].([]any)) != 0 {
		t.Errorf("%v", out)
	}
}

func TestCollectorGUI(t *testing.T) {
	for _, c := range []struct {
		addr string
		port int
		want string
	}{
		{"flow1.example.net", 0, "https://flow1.example.net"},
		{"10.0.5.30", 8443, "https://10.0.5.30:8443"},
		{"fd00::30", 443, "https://[fd00::30]"},
		{"evil.example/x", 0, ""},
		{"host:99", 0, ""},
		{"", 0, ""},
	} {
		if got := collectorGUI(device.Device{Address: c.addr, Port: c.port}); got != c.want {
			t.Errorf("%q:%d = %q, want %q", c.addr, c.port, got, c.want)
		}
	}
}

func TestCollectorGUINodes(t *testing.T) {
	nodes := []any{
		map[string]any{"addr": "flowdir2:19997", "primary": false, "reachable": true},
		map[string]any{"addr": "flowdir1:19997", "primary": true, "reachable": true},
	}
	hosts, port := guiNodes(nodes, "flowdir.cush.local")
	if want := []string{"flowdir1.cush.local", "flowdir1", "flowdir2.cush.local", "flowdir2"}; port != 19996 || !reflect.DeepEqual(hosts, want) {
		t.Errorf("primary first, short names with the domain too: %d %v", port, hosts)
	}
	down := map[string]any{"nodes": []any{map[string]any{"addr": "10.0.0.1:11155", "primary": true, "reachable": false}, map[string]any{"addr": "[fd00::2]:11155", "reachable": true}}}
	if hosts, port := guiNodes(down, "10.0.5.30"); port != 11154 || !reflect.DeepEqual(hosts, []string{"fd00::2"}) {
		t.Errorf("unreachable primary skipped: %d %v", port, hosts)
	}
	if hosts, port := guiNodes("junk", "x"); hosts != nil || port != 0 {
		t.Errorf("junk: %d %v", port, hosts)
	}
}

// The link is to an IP address that answers: the address the collector has here first, else a node's; never a name.
func TestGUIPick(t *testing.T) {
	lookup, answers := guiLookup, guiAnswers
	t.Cleanup(func() { guiLookup, guiAnswers = lookup, answers })
	guiLookup = func(_ context.Context, h string) ([]netip.Addr, error) {
		if h == "flow.example.net" {
			return []netip.Addr{netip.MustParseAddr("fd00::9"), netip.MustParseAddr("10.0.0.9")}, nil
		}
		return nil, errors.New("no such host")
	}
	up := map[string]bool{}
	guiAnswers = func(_ context.Context, hp string) bool { return up[hp] }
	hosts := []string{"flow.example.net", "flowdir1", "10.0.0.11"}
	for _, c := range []struct {
		up, want string
		answered bool
	}{
		{"10.0.0.9:19996", "https://10.0.0.9:19996", true},   // the configured name, as its address
		{"10.0.0.11:19996", "https://10.0.0.11:19996", true}, // a gateway's address serves no pages: the node's does
		{"", "https://10.0.0.9:19996", false},                // nothing answers: still an address
	} {
		up = map[string]bool{c.up: true}
		if got, ok := guiPick(context.Background(), hosts, 19996); got != c.want || ok != c.answered {
			t.Errorf("up %q: %q %v", c.up, got, ok)
		}
	}
	if got, _ := guiPick(context.Background(), []string{"flowdir1"}, 19996); got != "" {
		t.Errorf("a name that does not resolve is not linked: %q", got)
	}
}

// A node calls itself by a name that does not resolve and the configured address is a gateway's: the node's own address is linked.
func TestGUIFromTopology(t *testing.T) {
	lookup, answers := guiLookup, guiAnswers
	t.Cleanup(func() { guiLookup, guiAnswers = lookup, answers })
	guiLookup = func(context.Context, string) ([]netip.Addr, error) { return nil, errors.New("no such host") }
	guiAnswers = func(_ context.Context, hp string) bool { return hp == "10.5.0.22:19996" }
	topo := map[string]any{"gateways": []any{map[string]any{"members": []any{map[string]any{"ip": "fe80::1"}, map[string]any{"ip": "10.5.0.22"}}}}}
	if got := guiMembers(topo); !reflect.DeepEqual(got, []string{"10.5.0.22"}) {
		t.Fatalf("members: %v", got)
	}
	guiMu.Lock()
	guiCache = map[string]guiEntry{}
	guiMu.Unlock()
	var mu sync.Mutex
	var calls []string
	var args []map[string]any
	rd := topoCollector{fakeCollector{kind: "flow", mu: &mu, calls: &calls, args: &args}, topo}
	if got := collectorGUINode(context.Background(), rd, device.Device{Name: "f", Address: "10.5.0.1"}); got != "https://10.5.0.22:19996" {
		t.Errorf("%q", got)
	}
}

type topoCollector struct {
	fakeCollector
	topo any
}

func (c topoCollector) Read(ctx context.Context, tool string, args map[string]any) (any, error) {
	if tool == "get_topology" {
		return c.topo, nil
	}
	return c.fakeCollector.Read(ctx, tool, args)
}

var realGUIAnswers = guiAnswers // taken before init replaces it

// The real probe: a TLS listener answers, a port that is shut or speaks no TLS does not.
func TestGUIAnswers(t *testing.T) {
	tlsSrv := httptest.NewTLSServer(http.NotFoundHandler())
	defer tlsSrv.Close()
	plain := httptest.NewServer(http.NotFoundHandler())
	defer plain.Close()
	if !realGUIAnswers(context.Background(), tlsSrv.Listener.Addr().String()) {
		t.Error("a TLS listener does not answer")
	}
	if realGUIAnswers(context.Background(), plain.Listener.Addr().String()) || realGUIAnswers(context.Background(), "127.0.0.1:1") {
		t.Error("answered without TLS")
	}
}

// The tests never reach a real address: the collector's own address serves no web interface unless a test says so.
var realGUIServes = guiServes

func init() { guiServes = func(context.Context, string) bool { return false } }

// The address the collector is configured at is linked to when its web interface answers there (the gateway's address: the node of the
// gateway the person is on answers); the node list is then not asked at all.
func TestGUIOnTheConfiguredAddress(t *testing.T) {
	serves := guiServes
	t.Cleanup(func() { guiServes = serves })
	guiServes = realGUIServes
	page := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = w.Write([]byte("<html>flowdir</html>"))
	}))
	defer page.Close()
	apiOnly := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { http.NotFound(w, r) }))
	defer apiOnly.Close()
	addr := func(u string) device.Device {
		h, p, _ := strings.Cut(strings.TrimPrefix(u, "https://"), ":")
		port, _ := strconv.Atoi(p)
		return device.Device{Name: "f" + p, Address: h, Port: port}
	}
	var mu sync.Mutex
	var calls []string
	var args []map[string]any
	rd := topoCollector{fakeCollector{kind: "flow", mu: &mu, calls: &calls, args: &args}, nil}
	guiMu.Lock()
	guiCache = map[string]guiEntry{}
	guiMu.Unlock()
	d := addr(page.URL)
	if got := collectorGUINode(context.Background(), rd, d); got != page.URL {
		t.Errorf("a configured address that serves the page: %q, want %q", got, page.URL)
	}
	if len(calls) != 0 {
		t.Errorf("the node list was asked although the configured address serves the page: %v", calls)
	}
	// an API-only listener (404 on /) is not linked to: the node list decides, as before
	if guiServes(context.Background(), apiOnly.URL) {
		t.Errorf("a 404 on / is not a web interface")
	}
	if !guiServes(context.Background(), page.URL) {
		t.Errorf("a page is a web interface")
	}
}
