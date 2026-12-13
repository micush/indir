package nms

import (
	"context"
	"encoding/json"
	"fmt"
	"net/netip"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"indir/device"
)

// The global search (the box at the top of every page): every node searches what it keeps of the devices it polls or keeps a
// copy of (op "search"), and the node asked merges the answers.  What is searched, of the newest snapshot of each device:
//
//	device     its name, host name, vendor, model, serial and software                 (the device page)
//	interface  name, description, MAC address, addresses                               (Interfaces)
//	neighbor   LLDP and CDP: local port, remote name, port, address and description     (Neighbors)
//	peer       BGP, OSPF, OSPFv3, BFD: address, router ID, local address, AS numbers, state, interface, VRF  (Routing)
//	route      prefix, next hop, interface, protocol, VRF                                (Routing)
//	routing    every value of the routing protocols as the device answered them        (Routing)
//	inventory  component name, description, model, serial, vendor, revisions            (Inventory)
//	probe      SLA probe ID, tag, type, target                                           (SLA)
//	mac, arp   the MAC table (MAC address, VLAN, port), the ARP and neighbor table (IP, MAC, interface), and VLANs (Layer 2)
//	note       the lines of the free-text notes of a device                                (Notes)
//	event      what changed, the last 7 days                                              (Events)
//
// A query is words that must all be found in the same thing, case ignored.  An address (10.1.2.3) also finds the interfaces
// whose subnet holds it and the routes that cover it, the most specific first; a prefix (10.1.0.0/16) finds the addresses and
// routes inside it; "AS65001" (or a bare number) finds the BGP sessions with that AS.  Secrets are never searched.

// Hit is one thing the search found.
type Hit struct {
	Kind   string `json:"kind"`
	Device string `json:"device,omitempty"`
	Tab    string `json:"tab,omitempty"`  // the device page's tab it is on ("" : the device's facts)
	Title  string `json:"title"`          // what it is: "Gi1/0/1", "BGP 10.0.0.1"
	Text   string `json:"text,omitempty"` // the line it was found in
	Find   string `json:"find,omitempty"` // what to look for on that page, to show the row
	Score  int    `json:"score"`
	At     int64  `json:"at,omitempty"` // events: when
	// Page is the GUI page of a hit that is not on a device's page (a setting: cfg_mcp, a node: nodes); Gateway the gateway of a
	// gateway hit (Topology)
	Page    string `json:"page,omitempty"`
	Gateway int    `json:"gateway,omitempty"`
}

// SearchMax is the most hits one search returns.
const SearchMax = 200

const (
	perDeviceKind = 25 // hits of one kind in one device at most (a route found in a full table is found in many)
	eventDays     = 7
)

// Query is a search, parsed.
type Query struct {
	Raw    string
	Words  []string     // lower case
	Addr   netip.Addr   // the query is an address
	Prefix netip.Prefix // the query is a prefix
	AS     int64        // the query is an AS number ("AS65001", or a bare number)
}

// ParseQuery reads what the person typed.
func ParseQuery(q string) Query {
	out := Query{Raw: strings.TrimSpace(q)}
	for _, w := range strings.Fields(strings.ToLower(out.Raw)) {
		out.Words = append(out.Words, w)
	}
	if len(out.Words) == 1 {
		w := out.Words[0]
		if a, err := netip.ParseAddr(w); err == nil {
			out.Addr = a.Unmap()
		} else if p, err := netip.ParsePrefix(w); err == nil {
			out.Prefix = p.Masked()
		}
		if n, err := strconv.ParseInt(strings.TrimPrefix(w, "as"), 10, 64); err == nil && n > 0 && n < 1<<32 {
			out.AS = n
		}
	}
	if len(out.Words) == 2 && (out.Words[0] == "as" || out.Words[0] == "asn") {
		if n, err := strconv.ParseInt(out.Words[1], 10, 64); err == nil && n > 0 && n < 1<<32 {
			out.AS = n
		}
	}
	return out
}

// macDigits is the query as the hex digits of a MAC address (any of aa:bb:cc:dd:ee:ff, aabb.ccdd.eeff, aa-bb-cc, or twelve
// digits), lower case without separators; "" when the query is not one.  Four digits are enough when a separator shows it is one.
func (q Query) macDigits() string {
	if len(q.Words) != 1 {
		return ""
	}
	w, sep := q.Words[0], false
	var b strings.Builder
	for _, c := range w {
		switch {
		case c == ':' || c == '.' || c == '-':
			sep = true
		case (c >= '0' && c <= '9') || (c >= 'a' && c <= 'f'):
			b.WriteRune(c)
		default:
			return ""
		}
	}
	d := b.String()
	if (sep && len(d) >= 4 && len(d) <= 12) || len(d) == 12 {
		return d
	}
	return ""
}

// Empty is a query too short to search with.
func (q Query) Empty() bool { return len(strings.Join(q.Words, "")) < 2 }

// score of fields against the words: 0 is no match.  An exact field scores most, then a field that starts with the query,
// then words found anywhere.
func (q Query) score(fields ...string) int {
	if len(q.Words) == 0 {
		return 0
	}
	// every word in some field, without building anything: nearly every row of a table fails here
	for _, w := range q.Words {
		found := false
		for _, f := range fields {
			if containsFold(f, w) {
				found = true
				break
			}
		}
		if !found {
			return 0
		}
	}
	raw := strings.ToLower(q.Raw)
	best := 10
	for _, f := range fields {
		f = strings.ToLower(strings.TrimSpace(f))
		switch {
		case f == "":
		case f == raw:
			return 100
		case strings.HasPrefix(f, raw) && best < 60:
			best = 60
		case strings.Contains(f, raw) && best < 30:
			best = 30
		}
	}
	return best
}

// containsFold is strings.Contains(strings.ToLower(s), w) for a lower-case w, without the copy for text that is ASCII.
func containsFold(s, w string) bool {
	n := len(w)
	if n == 0 {
		return true
	}
	for i := 0; i < n; i++ {
		if w[i] >= 0x80 {
			return strings.Contains(strings.ToLower(s), w)
		}
	}
	c0 := w[0]
	for i := 0; i+n <= len(s); i++ {
		c := s[i]
		if c >= 0x80 {
			return strings.Contains(strings.ToLower(s), w)
		}
		if c >= 'A' && c <= 'Z' {
			c += 'a' - 'A'
		}
		if c != c0 {
			continue
		}
		j := 1
		for ; j < n; j++ {
			d := s[i+j]
			if d >= 0x80 {
				return strings.Contains(strings.ToLower(s), w)
			}
			if d >= 'A' && d <= 'Z' {
				d += 'a' - 'A'
			}
			if d != w[j] {
				break
			}
		}
		if j == n {
			return true
		}
	}
	return false
}

// addrIn: an address of the form 10.1.2.3/24 (an interface's) or 10.1.2.3, and whether the query's address or prefix is in it.
func (q Query) addrMatch(s string) (score int) {
	s = strings.TrimSpace(s)
	if s == "" || (!q.Addr.IsValid() && !q.Prefix.IsValid()) {
		return 0
	}
	if p, err := netip.ParsePrefix(s); err == nil {
		a := p.Addr().Unmap()
		switch {
		case q.Addr.IsValid() && a == q.Addr:
			return 100
		case q.Addr.IsValid() && p.Masked().Contains(q.Addr):
			return 70 + p.Bits()/4 // the subnet the address is on: before the routes that cover it
		case q.Prefix.IsValid() && q.Prefix.Contains(a):
			return 50
		}
		return 0
	}
	if a, err := netip.ParseAddr(s); err == nil {
		a = a.Unmap()
		switch {
		case q.Addr.IsValid() && a == q.Addr:
			return 100
		case q.Prefix.IsValid() && q.Prefix.Contains(a):
			return 50
		}
	}
	return 0
}

// routeMatch: a route that covers the query's address (the more specific the better) or lies in the query's prefix.
func (q Query) routeMatch(prefix string) int {
	p, err := netip.ParsePrefix(strings.TrimSpace(prefix))
	if err != nil {
		if a, err2 := netip.ParseAddr(strings.TrimSpace(prefix)); err2 == nil {
			p = netip.PrefixFrom(a, a.BitLen())
		} else {
			return 0
		}
	}
	p = p.Masked()
	switch {
	case q.Addr.IsValid() && p.Contains(q.Addr):
		if p.Bits() == 0 {
			return 15 // the default route covers everything: last
		}
		return 20 + p.Bits()*2
	case q.Prefix.IsValid() && p == q.Prefix:
		return 100
	case q.Prefix.IsValid() && q.Prefix.Contains(p.Addr()) && p.Bits() >= q.Prefix.Bits():
		return 50
	}
	return 0
}

// SearchSnapshot is what the query finds in one snapshot.
func SearchSnapshot(sn *Snapshot, q Query) []Hit {
	if sn == nil {
		return nil
	}
	var out []Hit
	count := map[string]int{}
	add := func(h Hit) {
		if count[h.Kind] >= perDeviceKind {
			return
		}
		count[h.Kind]++
		h.Device = sn.Device
		out = append(out, h)
	}
	f := sn.Facts
	if f == nil {
		f = &device.Facts{}
	}
	if sc := q.score(sn.Device, f.Hostname, f.Vendor, f.Model, f.Serial, f.OSVersion); sc > 0 {
		add(Hit{Kind: "device", Title: sn.Device, Text: joinNon(" · ", f.Hostname, f.Vendor, f.Model, f.Serial, f.OSVersion), Score: sc + 5})
	}
	for _, p := range sn.Ports {
		sc := q.score(append([]string{p.Name, p.Description, p.MAC}, p.Addresses...)...)
		for _, a := range p.Addresses {
			if s := q.addrMatch(a); s > sc {
				sc = s
			}
		}
		if sc > 0 {
			add(Hit{Kind: "interface", Tab: "Interfaces", Title: p.Name, Text: joinNon(" · ", p.Description, strings.Join(p.Addresses, ", "), p.MAC), Find: p.Name, Score: sc})
		}
	}
	for _, n := range sn.Neighbors {
		sc := q.score(n.LocalPort, n.RemoteName, n.RemotePort, n.RemoteAddr, n.RemoteDesc, n.Protocol)
		if s := q.addrMatch(n.RemoteAddr); s > sc {
			sc = s
		}
		if sc > 0 {
			find := n.RemoteName
			if find == "" {
				find = n.LocalPort
			}
			add(Hit{Kind: "neighbor", Tab: "Neighbors", Title: joinNon(" ", strings.ToUpper(n.Protocol), n.RemoteName),
				Text: joinNon(" · ", n.LocalPort+" → "+n.RemotePort, n.RemoteAddr, n.RemoteDesc), Find: find, Score: sc})
		}
	}
	if sn.Peers != nil {
		for _, p := range sn.Peers.Peers {
			sc := q.score(p.Protocol, p.Address, p.RouterID, p.Local, asText(p.RemoteAS), asText(p.LocalAS), p.State, p.Interface, p.VRF)
			for _, a := range []string{p.Address, p.RouterID, p.Local} {
				if s := q.addrMatch(a); s > sc {
					sc = s
				}
			}
			if q.AS > 0 && (p.RemoteAS == q.AS || p.LocalAS == q.AS) {
				sc = 100
			}
			if sc > 0 {
				state := p.State
				if p.AdminDown {
					state += " (shut)"
				}
				text := joinNon(" · ", state, ifNon(p.RemoteAS != 0, "AS "+strconv.FormatInt(p.RemoteAS, 10)), ifNon(p.RouterID != "", "router ID "+p.RouterID), p.Interface, ifNon(p.VRF != "", "VRF "+p.VRF))
				add(Hit{Kind: "peer", Tab: "Routing", Title: strings.ToUpper(p.Protocol) + " " + p.Address, Text: text, Find: p.Address, Score: sc})
			}
		}
	}
	// routes: the most specific first when an address is looked up, so a full table gives its best answers within the cap
	type rh struct {
		r  device.Route
		sc int
	}
	var rs []rh
	for _, r := range sn.Routes {
		sc := 0
		if q.Addr.IsValid() || q.Prefix.IsValid() {
			sc = q.routeMatch(r.Prefix)
			if s := q.addrMatch(r.NextHop); s > sc {
				sc = s - 10
			}
		} else {
			sc = q.score(r.Prefix, r.NextHop, r.Interface, r.Protocol, r.VRF)
		}
		if sc > 0 {
			rs = append(rs, rh{r, sc})
		}
	}
	sort.SliceStable(rs, func(i, j int) bool { return rs[i].sc > rs[j].sc })
	for _, x := range rs {
		add(Hit{Kind: "route", Tab: "Routing", Title: x.r.Prefix, Text: joinNon(" · ", ifNon(x.r.NextHop != "", "via "+x.r.NextHop), x.r.Interface, x.r.Protocol, ifNon(x.r.VRF != "", "VRF "+x.r.VRF)), Find: x.r.Prefix, Score: x.sc})
	}
	if sn.Routing != nil && (len(q.Words) > 0) {
		walkValues(sn.Routing.Protocols, "", func(path, v string) bool {
			sc := q.score(v)
			if s := q.addrMatch(v); s > sc {
				sc = s
			}
			if q.AS > 0 && v == strconv.FormatInt(q.AS, 10) {
				sc = 80
			}
			if sc > 0 {
				add(Hit{Kind: "routing", Tab: "Routing", Title: path, Text: v, Find: v, Score: sc - 5})
			}
			return count["routing"] < perDeviceKind
		})
	}
	for _, c := range sn.Inventory {
		if sc := q.score(c.Name, c.Descr, c.Model, c.Serial, c.Vendor, c.Hardware, c.Firmware, c.Software); sc > 0 {
			find := c.Serial
			if find == "" {
				find = c.Name
			}
			add(Hit{Kind: "inventory", Tab: "Inventory", Title: joinNon(" ", c.Name, ifNon(c.Name == "", c.Descr)), Text: joinNon(" · ", c.Model, ifNon(c.Serial != "", "serial "+c.Serial), c.Descr), Find: find, Score: sc})
		}
	}
	if sn.L2 != nil {
		hexq := q.macDigits()
		macScore := func(mac string, fields ...string) int {
			sc := q.score(append([]string{mac}, fields...)...)
			if hexq != "" {
				d := strings.ReplaceAll(mac, ":", "")
				switch {
				case d == hexq:
					return 100
				case strings.Contains(d, hexq) && sc < 60:
					return 60
				}
			}
			return sc
		}
		for _, m := range sn.L2.MACs {
			vlan := ifNon(m.VLAN > 0, "VLAN "+strconv.Itoa(m.VLAN))
			if sc := macScore(m.MAC, m.Port, vlan, m.Status); sc > 0 {
				add(Hit{Kind: "mac", Tab: "Layer 2", Title: m.MAC, Text: joinNon(" · ", vlan, ifNon(m.Port != "", "port "+m.Port), m.Status), Find: m.MAC, Score: sc})
			}
		}
		for _, a := range sn.L2.ARP {
			sc := macScore(a.MAC, a.IP, a.Interface, a.Type, a.State)
			if s := q.addrMatch(a.IP); s > sc {
				sc = s
			}
			if sc > 0 {
				add(Hit{Kind: "arp", Tab: "Layer 2", Title: a.IP, Text: joinNon(" · ", a.MAC, a.Interface, a.Type, a.State), Find: a.IP, Score: sc})
			}
		}
		for _, v := range sn.L2.VLANs {
			if sc := q.score("vlan "+strconv.FormatInt(v.ID, 10), v.Name); sc > 0 && v.Name != "" {
				add(Hit{Kind: "vlan", Tab: "Layer 2", Title: "VLAN " + strconv.FormatInt(v.ID, 10), Text: joinNon(" · ", v.Name, ifNon(len(v.Ports) > 0, strconv.Itoa(len(v.Ports))+" port(s)")), Find: strconv.FormatInt(v.ID, 10), Score: sc})
			}
		}
	}
	if sn.Wireless != nil && sn.Wireless.Protocols["self"] == nil { // the wireless clients (by name, address, MAC, SSID, user) and the access points; an access point's own reading repeats its controller's
		hexq := q.macDigits()
		item := func(v any) map[string]any { m, _ := v.(map[string]any); return m }
		for _, x := range anyList(sn.Wireless.Protocols["clients"]) {
			c := item(x)
			if c == nil {
				continue
			}
			mac, ip := wstr(c["mac"]), wstr(c["ip"])
			sc := q.score(wstr(c["hostname"]), mac, ip, wstr(c["ssid"]), wstr(c["user"]), wstr(c["wtp_name"]), wstr(c["os"]), wstr(c["manufacturer"]))
			if s := q.addrMatch(ip); s > sc {
				sc = s
			}
			if d := strings.ReplaceAll(strings.ToLower(mac), ":", ""); hexq != "" && d != "" && strings.Contains(d, hexq) && sc < 60 {
				sc = 60
			}
			if sc > 0 {
				add(Hit{Kind: "client", Tab: "Wireless", Title: joinNon(" ", wstr(c["hostname"]), ifNon(wstr(c["hostname"]) == "", mac)),
					Text: joinNon(" · ", ifNon(wstr(c["hostname"]) != "", mac), ip, ifNon(wstr(c["ssid"]) != "", "SSID "+wstr(c["ssid"])), ifNon(wstr(c["wtp_name"]) != "", "on "+wstr(c["wtp_name"]))), Find: firstNonEmpty(mac, ip, wstr(c["hostname"])), Score: sc})
			}
		}
		for _, x := range anyList(sn.Wireless.Protocols["aps"]) {
			a := item(x)
			if a == nil {
				continue
			}
			if sc := q.score(wstr(a["name"]), wstr(a["wtp_id"]), wstr(a["model"]), wstr(a["mac"]), wstr(a["ip"])); sc > 0 {
				add(Hit{Kind: "accesspoint", Tab: "Wireless", Title: wstr(a["name"]), Text: joinNon(" · ", wstr(a["wtp_id"]), wstr(a["model"]), wstr(a["ip"]), wstr(a["connection_state"])), Find: wstr(a["name"]), Score: sc - 5})
			}
		}
	}
	for _, p := range sn.Probes {
		sc := q.score(p.ID, p.Tag, p.Type, p.Target, p.State)
		if s := q.addrMatch(p.Target); s > sc {
			sc = s
		}
		if sc > 0 {
			add(Hit{Kind: "probe", Tab: "SLA", Title: joinNon(" ", p.ID, p.Tag), Text: joinNon(" · ", p.Type, p.Target, p.State), Find: p.ID, Score: sc})
		}
	}
	return out
}

// SearchEvents is what the query finds in events.
func SearchEvents(evs []Event, q Query) []Hit {
	var out []Hit
	per := map[string]int{}
	for _, e := range evs {
		sc := q.score(e.Device, e.Kind, e.Subject, e.From, e.To, e.Text)
		if s := q.addrMatch(e.Subject); s > sc {
			sc = s
		}
		if sc == 0 || per[e.Device] >= perDeviceKind {
			continue
		}
		per[e.Device]++
		out = append(out, Hit{Kind: "event", Device: e.Device, Tab: "Events", Title: joinNon(" ", e.Subject, ifNon(e.Subject == "", e.Kind)), Text: e.Text, Find: e.Text, Score: sc/2 + 1, At: e.T})
	}
	return out
}

// searchHere is this node's part of a search: the newest snapshot it keeps of each device, and its events.
func (s *Service) searchHere(q Query) []Hit {
	snaps := s.Store.SnapshotsForSearch()
	for i, sn := range snaps {
		s.mu.Lock()
		if st := s.devs[sn.Device]; st != nil && st.last != nil && st.last.At >= sn.At {
			snaps[i] = st.last
		}
		s.mu.Unlock()
	}
	// the devices are searched side by side, one share for each core; the hits keep the devices' order
	parts := make([][]Hit, len(snaps))
	var wg sync.WaitGroup
	workers := runtime.GOMAXPROCS(0)
	for w := 0; w < workers; w++ {
		wg.Add(1)
		go func(w int) {
			defer wg.Done()
			for i := w; i < len(snaps); i += workers {
				parts[i] = SearchSnapshot(snaps[i], q)
			}
		}(w)
	}
	wg.Wait()
	var out []Hit
	for _, p := range parts {
		out = append(out, p...)
	}
	out = append(out, s.searchNotes(snaps, q)...)
	now := time.Now().Unix()
	out = append(out, SearchEvents(s.Store.recentEvents(now), q)...)
	return out
}

// searchNotes finds the lines of the free-text notes (Notes tab) of the devices whose snapshots this node searches, as the snapshots
// are, so the node asked does not find a device's notes twice.
func (s *Service) searchNotes(snaps []*Snapshot, q Query) []Hit {
	devs, _, _ := s.inventory()
	notes := map[string]string{}
	for _, d := range devs {
		if d.Notes != "" {
			notes[d.Name] = d.Notes
		}
	}
	var out []Hit
	for _, sn := range snaps {
		n, ok := notes[sn.Device]
		if !ok {
			continue
		}
		hits := 0
		for _, line := range strings.Split(n, "\n") {
			line = strings.TrimSpace(line)
			if line == "" || hits >= 5 {
				continue
			}
			if sc := q.score(line); sc > 0 {
				if r := []rune(line); len(r) > 200 {
					line = string(r[:200])
				}
				out = append(out, Hit{Kind: "note", Device: sn.Device, Tab: "Notes", Title: "Notes", Text: line, Find: line, Score: sc})
				hits++
			}
		}
	}
	return out
}

// recentEvents is the last week's events (the newest 5000) for a search.  Reading them is the dearest part of a search (every line of
// both event files is parsed: 450 ms for 25 MB), so the answer is kept for evCacheTTL, and longer while the files do not change.
// What a search shows of the events is at most that much behind.
func (st *Store) recentEvents(now int64) []Event {
	sig := func() string {
		var b strings.Builder
		for _, n := range []string{"events.1.jsonl", "events.jsonl"} {
			if fi, err := os.Stat(filepath.Join(st.dir, n)); err == nil {
				fmt.Fprint(&b, n, fi.Size(), fi.ModTime().UnixNano(), ";")
			}
		}
		return b.String()
	}
	st.evMu.Lock()
	defer st.evMu.Unlock()
	t := time.Now()
	if st.evCache != nil && t.Sub(st.evAt) < evCacheTTL {
		return st.evCache
	}
	g := sig()
	if st.evCache != nil && g == st.evSig {
		st.evAt = t
		return st.evCache
	}
	st.evCache = st.Events("", now-eventDays*86400, now, 5000)
	st.evSig, st.evAt = g, t
	return st.evCache
}

const evCacheTTL = 20 * time.Second

// Search asks every node and merges: one hit per thing (a device's second node keeps the same), the best first.
func (s *Service) Search(ctx context.Context, raw string) ([]Hit, []NodeError) {
	q := ParseQuery(raw)
	if q.Empty() {
		return []Hit{}, nil
	}
	reps, errs := s.fan(ctx, queryMsg{Op: "search", Query: raw}, queryTimeout)
	seen := map[string]bool{}
	out := []Hit{}
	for _, r := range reps {
		for _, h := range r.Hits {
			k := fmt.Sprint(h.Kind, "|", h.Device, "|", h.Title, "|", h.Text, "|", h.At)
			if !seen[k] {
				seen[k] = true
				out = append(out, h)
			}
		}
	}
	SortHits(out)
	return out, errs
}

// kindRank: which kind comes first among hits that score the same.
var kindRank = map[string]int{"device": 0, "gateway": 1, "node": 2, "interface": 3, "peer": 4, "neighbor": 5, "route": 6, "mac": 6, "arp": 6, "client": 6, "accesspoint": 6, "vlan": 6, "inventory": 7, "probe": 8, "routing": 9, "setting": 10, "event": 11}

// SortHits puts the best first: score, then kind, then device and title (numbers as numbers would be nicer; this is stable).
func SortHits(hs []Hit) {
	sort.SliceStable(hs, func(i, j int) bool {
		a, b := hs[i], hs[j]
		if a.Score != b.Score {
			return a.Score > b.Score
		}
		if kindRank[a.Kind] != kindRank[b.Kind] {
			return kindRank[a.Kind] < kindRank[b.Kind]
		}
		if a.Kind == "event" && a.At != b.At {
			return a.At > b.At
		}
		if a.Device != b.Device {
			return a.Device < b.Device
		}
		return a.Title < b.Title
	})
}

// walkValues calls fn with the path and text of every leaf of v (JSON as decoded), secrets left out; fn false stops.
func walkValues(v any, path string, fn func(path, v string) bool) bool {
	switch x := v.(type) {
	case map[string]any:
		keys := make([]string, 0, len(x))
		for k := range x {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		for _, k := range keys {
			if device.SecretName(k) {
				continue
			}
			p := k
			if path != "" {
				p = path + " › " + k
			}
			if !walkValues(x[k], p, fn) {
				return false
			}
		}
	case []any:
		for _, e := range x {
			if !walkValues(e, path, fn) {
				return false
			}
		}
	case string:
		if x != "" && x != "(hidden)" {
			return fn(path, x)
		}
	case float64:
		return fn(path, strconv.FormatFloat(x, 'f', -1, 64))
	case json.Number:
		return fn(path, x.String())
	case int, int64:
		return fn(path, fmt.Sprint(x))
	case bool:
	}
	return true
}

// WalkValues is walkValues for the web server's search of the configuration.
func WalkValues(v any, path string, fn func(path, v string) bool) { walkValues(v, path, fn) }

func asText(n int64) string {
	if n == 0 {
		return ""
	}
	return strconv.FormatInt(n, 10)
}

func joinNon(sep string, parts ...string) string {
	var keep []string
	for _, p := range parts {
		if p = strings.TrimSpace(p); p != "" {
			keep = append(keep, p)
		}
	}
	return strings.Join(keep, sep)
}

func ifNon(ok bool, s string) string {
	if ok {
		return s
	}
	return ""
}

// ScoreFields is the query's score against some fields (0: no match), for the web server's own searches.
func ScoreFields(q Query, fields ...string) int { return q.score(fields...) }

// AddrScore is the query's score against an address or a prefix (0: no match).
func AddrScore(q Query, s string) int { return q.addrMatch(s) }

func anyList(v any) []any {
	l, _ := v.([]any)
	return l
}

func firstNonEmpty(v ...string) string {
	for _, x := range v {
		if x != "" {
			return x
		}
	}
	return ""
}
