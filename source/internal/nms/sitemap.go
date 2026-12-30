package nms

// The lines of Topology ▸ Map: which gateways are linked to which, from the routing sessions and the LLDP and CDP cables between a
// device of one and a device of another.  A subnet two devices share is no link here: the same private subnet is often used at two
// places that have nothing to do with each other.

import (
	"context"
	"fmt"
	"net/netip"
	"sort"
	"strings"
)

// SiteLink is a line between two gateways, a the lower number.
type SiteLink struct {
	A     int      `json:"a"`
	B     int      `json:"b"`
	State string   `json:"state"`           // ok, warn (some of it is down), bad (all of it is)
	Lines []string `json:"lines,omitempty"` // what it is made of, what is down first
	More  int      `json:"more,omitempty"`  // lines left out
	Pairs []string `json:"pairs,omitempty"` // the devices at the ends of what is down
	ABps  *float64 `json:"a_bps,omitempty"` // bits per second from a to b, and from b to a, where a cable's end counted them
	BBps  *float64 `json:"b_bps,omitempty"`
}

// SiteMapReply is every line of the map.
type SiteMapReply struct {
	At     int64       `json:"at"`
	Links  []SiteLink  `json:"links"`
	Errors []NodeError `json:"node_errors,omitempty"`
}

const siteLinkLines = 8

// SiteMap asks every node and says how the gateways are linked.
func (s *Service) SiteMap(ctx context.Context) SiteMapReply {
	list, best, hidden, errs := s.mapInput(ctx)
	return SiteMapReply{At: s.now().Unix(), Links: BuildSiteLinks(list, best, hidden), Errors: errs}
}

// sitePart is one cable, or one kind of session between two devices.
type sitePart struct {
	what, a, b string
	ends       map[string][2]int // the device that said it → sessions up, down
}

func (p *sitePart) state() string {
	bad, down := false, false
	for _, e := range p.ends { // a device that went away leaves the other end's word: one end that has nothing up is enough
		bad = bad || e[1] > 0 && e[0] == 0
		down = down || e[1] > 0
	}
	switch {
	case bad:
		return "bad"
	case down:
		return "warn"
	}
	return "ok"
}

// BuildSiteLinks finds the lines from what was polled of every device.  hidden are the boxes left off the maps ("d:" and the name).
func BuildSiteLinks(devs []MapDevice, data map[string]MapData, hidden map[string]bool) []SiteLink {
	x := newMapIndex(devs, data)
	at := map[string][]int{} // the gateways of a device, with those of its other names in the inventory
	for _, d := range devs {
		n := x.resolve(d.Name)
		for _, g := range d.Gateways {
			dup := false
			for _, have := range at[n] {
				dup = dup || have == g
			}
			if !dup {
				at[n] = append(at[n], g)
			}
		}
	}
	// two devices on a gateway in common are at the same place: no line
	apart := func(a, b string) bool {
		if a == b || len(at[a]) == 0 || len(at[b]) == 0 || hidden["d:"+a] || hidden["d:"+b] {
			return false
		}
		for _, g := range at[a] {
			for _, o := range at[b] {
				if g == o {
					return false
				}
			}
		}
		return true
	}
	type pair [2]int
	type tally struct {
		parts map[string]string // line → state
		pairs map[string]bool
		ab    *float64
		ba    *float64
	}
	sites := map[pair]*tally{}
	// add puts a part on the line between the first gateway of each device
	add := func(a, b, line, state string, ab, ba *float64) {
		ga, gb := at[a][0], at[b][0]
		if ga > gb {
			ga, gb, ab, ba = gb, ga, ba, ab
		}
		t := sites[pair{ga, gb}]
		if t == nil {
			t = &tally{parts: map[string]string{}, pairs: map[string]bool{}}
			sites[pair{ga, gb}] = t
		}
		t.parts[line] = state
		if state != "ok" {
			t.pairs[a], t.pairs[b] = true, true
		}
		sum := func(to **float64, v *float64) {
			if v == nil {
				return
			}
			if *to == nil {
				*to = new(float64)
			}
			**to += *v
		}
		sum(&t.ab, ab)
		sum(&t.ba, ba)
	}

	// the routing sessions between two devices
	sessions := map[string]*sitePart{}
	for _, d := range devs {
		n := d.Name
		if x.alias[n] != "" {
			continue
		}
		for _, p := range data[n].Peers {
			if p.AdminDown {
				continue
			}
			to, v6 := "", false
			for i, s := range []string{p.Address, p.RouterID} {
				a, _, ok := parseAddr(s)
				if i == 0 {
					v6 = ok && !a.Is4()
				}
				if to == "" && ok && usable(a) {
					to = x.only(a)
				}
			}
			if to == "" || !apart(n, to) {
				continue
			}
			a, b := n, to
			if b < a {
				a, b = b, a
			}
			what := strings.ToUpper(p.Protocol)
			if v6 && what == "BGP" {
				what = "BGP (IPv6)"
			}
			k := what + "\x00" + a + "\x00" + b
			if sessions[k] == nil {
				sessions[k] = &sitePart{what: what, a: a, b: b, ends: map[string][2]int{}}
			}
			e := sessions[k].ends[n]
			if p.Up {
				e[0]++
			} else {
				e[1]++
			}
			sessions[k].ends[n] = e
		}
	}
	word := map[string]string{"ok": "up", "warn": "partly down", "bad": "down"}
	for _, p := range sessions {
		st := p.state()
		add(p.a, p.b, fmt.Sprintf("%s %s – %s: %s", p.what, p.a, p.b, word[st]), st, nil, nil)
	}

	// the cables, as on Layer 2
	b := &mapBuild{x: x, gateway: anyGateway, info: map[string]MapDevice{}, nodes: map[string]*MapNode{}}
	var mine []string
	for _, d := range devs {
		b.info[d.Name] = d
		if x.alias[d.Name] == "" {
			mine = append(mine, d.Name)
		}
	}
	sort.Strings(mine)
	for _, l := range b.layer2(mine) {
		da, okA := strings.CutPrefix(l.A, "d:")
		db, okB := strings.CutPrefix(l.B, "d:")
		if !okA || !okB || l.Kind != "cable" || !apart(da, db) {
			continue
		}
		st := l.State
		if st == "idle" {
			st = "ok"
		}
		var ab, ba *float64
		if u := x.use(l); u != nil {
			ab, ba = &u.Down, &u.Up
		}
		end := func(d string, ports []string) string {
			return strings.TrimSpace(d + " " + strings.Join(dedupe(ports), ", "))
		}
		add(da, db, fmt.Sprintf("Cable %s – %s: %s", end(da, l.APorts), end(db, l.BPorts), word[st]), st, ab, ba)
	}

	out := []SiteLink{}
	rank := map[string]int{"bad": 0, "warn": 1, "ok": 2}
	for k, t := range sites {
		l := SiteLink{A: k[0], B: k[1], ABps: t.ab, BBps: t.ba}
		n := map[string]int{}
		for line, st := range t.parts {
			l.Lines = append(l.Lines, line)
			n[st]++
		}
		switch {
		case n["bad"] == len(t.parts):
			l.State = "bad"
		case n["ok"] == len(t.parts):
			l.State = "ok"
		default:
			l.State = "warn"
		}
		sort.Slice(l.Lines, func(i, j int) bool {
			if p, q := rank[t.parts[l.Lines[i]]], rank[t.parts[l.Lines[j]]]; p != q {
				return p < q
			}
			return l.Lines[i] < l.Lines[j]
		})
		if len(l.Lines) > siteLinkLines {
			l.More = len(l.Lines) - siteLinkLines
			l.Lines = l.Lines[:siteLinkLines]
		}
		for d := range t.pairs {
			l.Pairs = append(l.Pairs, d)
		}
		sort.Strings(l.Pairs)
		out = append(out, l)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].A != out[j].A {
			return out[i].A < out[j].A
		}
		return out[i].B < out[j].B
	})
	return out
}

// only is the one device that holds an address.  An address several devices have (the same private subnet at two places, a VRRP
// address) names none of them.
func (x *mapIndex) only(a netip.Addr) string {
	one := ""
	for n := range x.byIP[a] {
		n = x.resolve(n)
		if one != "" && n != one {
			return ""
		}
		one = n
	}
	return one
}
