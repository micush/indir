package nms

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"

	"indir/device"
	"indir/internal/core"
)

// dnsLab is a cluster of nodes in one process, with a DNS that is a map.  What a node does to a name is done to the map, by the rules of core
// as far as they matter here: a name is written when it is not right, and taken out when it is the node's own.
type dnsLab struct {
	t     *testing.T
	ids   []string
	n     map[string]*Service
	mu    sync.Mutex
	up    map[string]bool
	cant  map[string][]string // by node: the domains it does not reach
	deny  map[string]bool     // nodes the server refuses
	zone  map[string]string   // name/type: value
	did   map[string][]string // by node: the names it did in the last run
	write int
	devs  []device.Device
	cfg   *core.IfDNSConfig
	at    time.Time
}

func newDNSLab(t *testing.T, nodes, devs int) *dnsLab {
	l := &dnsLab{t: t, n: map[string]*Service{}, up: map[string]bool{}, cant: map[string][]string{}, deny: map[string]bool{}, zone: map[string]string{}, did: map[string][]string{}, at: time.Unix(1_800_000_000, 0),
		cfg: &core.IfDNSConfig{Enabled: true, Domains: []core.IfDNSDomain{{Domain: "a.example"}}}}
	for i := range nodes {
		id := fmt.Sprintf("n%d", i)
		l.ids, l.up[id] = append(l.ids, id), true
	}
	for _, id := range l.ids {
		s, err := NewService(nil, nil, t.TempDir())
		if err != nil {
			t.Fatal(err)
		}
		l.n[id] = s
		s.invFn = func() ([]device.Device, map[string]device.Credential, []core.GroupConfig) { return l.devs, nil, nil }
		s.now = func() time.Time { l.mu.Lock(); defer l.mu.Unlock(); return l.at }
		s.ifa.wait = time.Millisecond
		s.ifa.cfgFn = func() (*core.IfDNSConfig, *core.IfDescConfig) { return l.cfg, nil }
		s.ifa.prbFn = func(cfg *core.IfDNSConfig, _ []string, _ time.Duration) ([]string, bool) {
			return l.cant[id], len(l.cant[id]) == len(cfg.Domains)
		}
		s.members = func() []Member {
			var m []Member
			for _, x := range l.ids {
				m = append(m, Member{NodeID: x, Self: x == id, Up: l.up[x] && l.up[id]})
			}
			return m
		}
		s.fanFn = func(_ context.Context, m queryMsg, _ time.Duration) ([]queryReply, []NodeError) {
			var out []queryReply
			var errs []NodeError
			for _, x := range l.ids {
				if x != id && (!l.up[x] || !l.up[id]) {
					errs = append(errs, NodeError{Node: x, Error: "down"})
					continue
				}
				var q queryMsg // over the wire and back
				var w queryReply
				j, _ := json.Marshal(m)
				json.Unmarshal(j, &q)
				j, _ = json.Marshal(l.n[x].answer(q))
				json.Unmarshal(j, &w)
				out = append(out, w)
			}
			return out, errs
		}
		s.ifa.runFn = l.run
	}
	for i := range devs { // each device is known to one node
		name := fmt.Sprintf("sw%d", i)
		l.devs = append(l.devs, device.Device{Name: name})
		l.addrs(l.ids[i%nodes], name, fmt.Sprintf("10.0.%d.%d/24", i/200, i%200+1))
	}
	return l
}

func (l *dnsLab) addrs(node, dev string, a ...string) {
	l.at = l.at.Add(time.Second)
	if err := l.n[node].Store.SaveSnapshot(&Snapshot{Device: dev, At: l.at.Unix(), Ports: []device.Port{{Interface: device.Interface{Name: "Vlan1", Addresses: a, Temporary: []string{"2001:db8::abcd/64"}}}}}); err != nil {
		l.t.Fatal(err)
	}
}

func (l *dnsLab) run(cfg *core.IfDNSConfig, devs []core.IfDNSDev, have []core.IfDNSRec, dry, remove bool, sh *core.IfDNSShare) (core.IfDNSReport, core.IfDNSResult) {
	l.mu.Lock()
	defer l.mu.Unlock()
	rep := core.IfDNSReport{Counts: map[string]int{}, Zones: []core.IfDNSZone{{Domain: "a.example"}}, Rows: []core.IfDNSRow{}}
	res := core.IfDNSResult{Done: map[string][]core.IfDNSRec{}}
	want, ours, known := map[string]core.IfDNSRec{}, map[string]string{}, map[string]bool{}
	for _, d := range devs {
		known[d.Name] = d.Known
		for _, i := range d.Ifs {
			for _, a := range i.Addrs {
				if strings.Contains(a, "abcd") {
					l.t.Error("a temporary address")
				}
				a, _, _ = strings.Cut(a, "/")
				r := core.IfDNSRec{Name: core.IfDNSName(cfg.NameRules(), d.Host, i.Name) + ".a.example", Type: "A", Value: a, Device: d.Name, Domain: "a.example"}
				want[r.Key()] = r
			}
		}
	}
	keys := map[string]bool{}
	for k := range want {
		keys[k] = true
	}
	for _, h := range have {
		ours[h.Key()], keys[h.Key()] = h.Value, true
		if k, in := known[h.Device]; in && !k && !remove {
			want[h.Key()] = h
		}
	}
	var did []string
	for k := range keys {
		if sh.Owner(strings.TrimSuffix(k, "/A"), "a.example") != sh.Self {
			continue
		}
		rep.Names++
		did = append(did, k)
		w, wanted := want[k]
		cur := l.zone[k]
		switch {
		case wanted && cur == w.Value:
			rep.Counts[core.IfDNSOK]++
			if ours[k] == cur {
				res.Done[k] = []core.IfDNSRec{w}
			}
			continue
		case !wanted && cur == "":
			res.Done[k] = nil
			continue
		case cur != "" && cur != ours[k]:
			rep.Counts[core.IfDNSConflict]++
			res.Done[k] = nil
			continue
		}
		if l.deny[sh.Self] {
			rep.Counts[core.IfDNSFailed]++
			rep.Rows = append(rep.Rows, core.IfDNSRow{Name: k, Result: core.IfDNSFailed})
			res.Trouble = []core.IfDNSTrouble{{At: "a.example", Server: "ns", Refused: true}}
			continue
		}
		word := core.IfDNSAdded
		if !wanted {
			word = core.IfDNSRemoved
		}
		rep.Counts[word]++
		if dry {
			continue
		}
		l.write++
		if res.Done[k] = nil; wanted {
			l.zone[k] = w.Value
			res.Done[k] = []core.IfDNSRec{w}
		} else {
			delete(l.zone, k)
		}
	}
	sort.Strings(did)
	l.did[sh.Self] = did
	return rep, res
}

func (l *dnsLab) settle() {
	for idle := 0; idle < 3; idle++ { // one node may start the others again after they were looked at
		time.Sleep(10 * time.Millisecond)
		for _, s := range l.n {
			s.ifa.mu.Lock()
			if s.ifa.dnsRun != 0 || s.ifa.dnsStart || s.ifa.dnsRep {
				idle = -1
			}
			s.ifa.mu.Unlock()
		}
	}
}

func (l *dnsLab) go_(node string, dry, remove bool) {
	l.t.Helper()
	l.did, l.write = map[string][]string{}, 0
	l.mu.Lock()
	l.at = l.at.Add(time.Hour)
	l.mu.Unlock()
	if err := l.n[node].RunIfDNS(context.Background(), dry, remove, "alice"); err != nil {
		l.t.Fatal(err)
	}
	l.settle()
}

// once says that every name was done, and by one node.
func (l *dnsLab) once(names int) {
	l.t.Helper()
	seen, n := map[string]string{}, 0
	for node, d := range l.did {
		for _, k := range d {
			if seen[k] != "" {
				l.t.Errorf("%s was done by %s and %s", k, seen[k], node)
			}
			seen[k] = node
			n++
		}
	}
	if n != names {
		l.t.Errorf("%d names were done, not %d", n, names)
	}
}

// same says that all the nodes that are up remember the same.
func (l *dnsLab) same(recs int) {
	l.t.Helper()
	dig := ""
	for _, id := range l.ids {
		if !l.up[id] {
			continue
		}
		s := l.n[id]
		s.ifa.mu.Lock()
		d, r := s.ifDNSDigestLocked(), len(s.ifDNSRecsLocked())
		s.ifa.mu.Unlock()
		if dig == "" {
			dig = d
		}
		if d != dig || r != recs {
			l.t.Errorf("%s remembers %d records (want %d), digest %s, not %s", id, r, recs, d, dig)
		}
	}
}

func TestIfDNSShared(t *testing.T) {
	const devs = 160
	l := newDNSLab(t, 8, devs)
	l.go_("n5", true, false)
	if v := l.n["n2"].IfDNSStatus(context.Background()); l.write != 0 || v.Preview == nil || v.Preview.Report.Counts[core.IfDNSAdded] != devs || len(v.Preview.Nodes) != 8 || v.Last != nil {
		t.Fatalf("preview: %d writes, %+v", l.write, v)
	}
	l.once(devs)
	l.go_("n5", false, false)
	l.once(devs)
	l.same(devs)
	for id, d := range l.did {
		if len(d) < devs/8/2 || len(d) > devs/8*2 {
			t.Errorf("%s has %d of %d names", id, len(d), devs)
		}
	}
	v := l.n["n0"].IfDNSStatus(context.Background())
	if v.Records != devs || v.Last.Report.Names != devs || v.Last.Report.Counts[core.IfDNSAdded] != devs || len(v.Last.Nodes) != 8 || v.Running || v.Preview != nil {
		t.Fatalf("%+v", v)
	}
	before := l.did

	// nothing to do: nothing is written, and all still agree
	if l.go_("n1", false, false); l.write != 0 {
		t.Fatal(l.write)
	}
	l.same(devs)

	// a node goes: the others do its names and leave their own where they are; its devices are not known now, and keep theirs
	l.up["n3"] = false
	l.go_("n0", false, false)
	l.once(devs)
	if l.write != 0 || len(l.zone) != devs {
		t.Fatalf("%d writes, %d names", l.write, len(l.zone))
	}
	for id, d := range before {
		for _, k := range d {
			if id != "n3" && !core.ContainsStr(l.did[id], k) {
				t.Fatalf("%s moved away from %s, which is there", k, id)
			}
		}
	}
	// while it is away an address changes, and a device leaves the inventory: whoever has the name now does it, whoever wrote it
	l.addrs("n0", "sw0", "10.9.9.9/24")
	l.devs = l.devs[:devs-1]
	l.go_("n0", false, false)
	if l.zone["sw0-vlan1.a.example/A"] != "10.9.9.9" || l.zone[fmt.Sprintf("sw%d-vlan1.a.example/A", devs-1)] != "" || l.write != 2 {
		t.Fatalf("%d writes, %q", l.write, l.zone["sw0-vlan1.a.example/A"])
	}
	l.same(devs - 1)

	// it comes back with what it knew before: it learns what is new, and brings nothing back
	l.up["n3"] = true
	l.go_("n3", false, false)
	l.once(devs - 1)
	if l.write != 0 || len(l.zone) != devs-1 {
		t.Fatalf("%d writes, %d names", l.write, len(l.zone))
	}
	l.same(devs - 1)

	// all out, and nothing is brought back by a node that restarts
	l.go_("n2", false, true)
	if len(l.zone) != 0 {
		t.Fatalf("%d names are left", len(l.zone))
	}
	l.same(0)
	s := l.n["n4"]
	s.ifa.loaded, s.ifa.dns = false, ifDNSMem{}
	s.answer(queryMsg{Op: "ifdnsview"})
	l.same(0)
}

func TestIfDNSWithoutTheServer(t *testing.T) {
	l := newDNSLab(t, 4, 100)
	l.cant["n0"] = []string{"a.example"} // no way to the server from here
	l.deny["n1"] = true                  // and here it is reached, and says no: that is known only after trying
	l.go_("n0", false, false)
	if len(l.zone) != 100 {
		t.Fatalf("%d of 100 names; the run was to be repeated without the node that is refused", len(l.zone))
	}
	if len(l.did["n0"]) != 0 || len(l.did["n1"]) != 0 {
		t.Fatal("names were given to nodes that can do nothing: ", len(l.did["n0"]), len(l.did["n1"]))
	}
	l.same(100)
	v := l.n["n3"].IfDNSStatus(context.Background())
	if v.Last.Report.Error != "" || !strings.Contains(v.Last.Nodes[0].Notes[0], "none of the DNS servers") || !strings.Contains(v.Last.Nodes[1].Notes[0], "for a.example") {
		t.Fatalf("%+v", v.Last)
	}
	// a day later the server is asked again, and takes it
	l.deny["n1"] = false
	delete(l.cant, "n0")
	l.at = l.at.Add(25 * time.Hour)
	l.go_("n2", false, false)
	if len(l.did["n0"]) == 0 || len(l.did["n1"]) == 0 {
		t.Fatal("a node that can again has no names")
	}
	// refused everywhere: it is seen, and not tried for ever
	for _, id := range l.ids {
		l.deny[id] = true
	}
	l.zone = map[string]string{}
	l.go_("n2", false, false)
	if v = l.n["n3"].IfDNSStatus(context.Background()); v.Last.Report.Counts[core.IfDNSFailed] != 100 {
		t.Fatalf("%+v", v.Last.Report.Counts)
	}
}

func TestIfDNSAnyNodeStarts(t *testing.T) {
	l := newDNSLab(t, 3, 30)
	due := func() {
		for _, id := range l.ids {
			if l.up[id] {
				l.n[id].ifAutoDue()
				l.settle()
			}
		}
	}
	runs := func() int64 {
		if x := l.n["n2"].IfDNSStatus(context.Background()).Last; x != nil {
			return x.At
		}
		return 0
	}
	for _, s := range l.n { // the wait between the nodes is not for a test
		s.ifa.dns.At = l.at.Unix() - 3600
		s.ifa.dns.Names, s.ifa.loaded = map[string]*ifDNSName{}, true
	}
	due() // n0 starts it; the others have heard of it and do not
	first := runs()
	if first == 0 || len(l.zone) != 30 {
		t.Fatal(first, len(l.zone))
	}
	l.at = l.at.Add(59 * time.Minute)
	if due(); runs() != first {
		t.Fatal("before the hour was over")
	}
	l.up["n0"] = false
	l.at = l.at.Add(time.Minute)
	if due(); runs() == first {
		t.Fatal("nobody started it when the first node was away")
	}
}

func TestIfDNSFromBefore(t *testing.T) { // the memory of v423, and a node of v423 that still does all the names
	l := newDNSLab(t, 2, 4)
	old := &ifDNSOld{At: l.at.Unix(), Node: "n9", Report: &core.IfDNSReport{Counts: map[string]int{"ok": 2}}}
	for i := range 2 {
		n := fmt.Sprintf("sw%d-vlan1.a.example", i)
		l.zone[n+"/A"] = "10.0.0.250" // the addresses have changed since
		old.Recs = append(old.Recs, core.IfDNSRec{Name: n, Type: "A", Value: "10.0.0.250", Device: fmt.Sprintf("sw%d", i), Domain: "a.example"})
	}
	b, _ := json.Marshal(old)
	for _, s := range l.n {
		if err := os.WriteFile(s.ifAutoPath("ifdns.json"), b, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if v := l.n["n0"].IfDNSStatus(context.Background()); v.Records != 2 || v.Last == nil || v.Last.Nodes[0].Node != "n9" {
		t.Fatalf("%+v", v)
	}
	l.same(2)
	l.go_("n0", false, false)
	if l.zone["sw0-vlan1.a.example/A"] != "10.0.0.1" || len(l.zone) != 4 { // known as ours, so they follow
		t.Fatal(l.zone)
	}
	// the node of before has done its run and passes it on
	l.at = l.at.Add(time.Minute)
	old.At = l.at.Unix()
	old.Recs = append(old.Recs[:0], core.IfDNSRec{Name: "x.a.example", Type: "A", Value: "10.0.0.9", Device: "sw3", Domain: "a.example"})
	for _, s := range l.n {
		s.answer(queryMsg{Op: "ifdnskeep", Auto: &ifAutoMsg{DNS: old}})
	}
	l.same(5)
	r := l.n["n1"].answer(queryMsg{Op: "ifdns"})
	if r.Auto.DNS == nil || r.Auto.DNS.At != old.At || len(r.Auto.DNS.Recs) != 5 {
		t.Fatalf("%+v", r.Auto.DNS)
	}
}
