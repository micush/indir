package device

// Routing neighbors in the common Peer shape, for the drivers whose routing answer (Routing) already holds them: the poller
// takes them from that answer instead of asking the device a second time, and RoutingPeers (the API, MCP) reads Routing once
// and does the same.  The helpers here read the words and the shapes the vendors use.

import (
	"context"
	"net"
	"net/netip"
	"regexp"
	"sort"
	"strconv"
	"strings"
)

// PeerDeriver is a driver whose Routing answer holds its routing neighbors.
type PeerDeriver interface {
	PeersFrom(r Routing) PeerReport
}

// peersVia is RoutingPeers for a PeerDeriver: one read of Routing.
func peersVia(ctx context.Context, r Router, d PeerDeriver) (PeerReport, error) {
	rt, err := r.Routing(ctx)
	if err != nil {
		return PeerReport{}, err
	}
	return d.PeersFrom(rt), nil
}

// peerSet gathers peers, one per protocol, VRF and address (a BGP peer answered once per address family is one peer, its
// prefixes added up).
type peerSet struct {
	rep PeerReport
	at  map[string]int
}

func newPeerSet() *peerSet {
	return &peerSet{rep: PeerReport{Unavailable: map[string]string{}}, at: map[string]int{}}
}

func (s *peerSet) add(p Peer) {
	if p.Address == "" {
		return
	}
	if strings.EqualFold(p.VRF, "default") || strings.EqualFold(p.VRF, "global") {
		p.VRF = ""
	}
	if i, ok := s.at[p.Key()]; ok {
		o := &s.rep.Peers[i]
		if p.Prefixes != nil {
			n := *p.Prefixes
			if o.Prefixes != nil {
				n += *o.Prefixes
			}
			o.Prefixes = &n
		}
		if p.Up && !o.Up {
			o.Up, o.State = true, p.State
		}
		return
	}
	s.at[p.Key()] = len(s.rep.Peers)
	s.rep.Peers = append(s.rep.Peers, p)
}

// miss names a protocol the device could not be asked about (unless it answered for it elsewhere).
func (s *peerSet) miss(proto, why string) {
	if _, ok := s.rep.Unavailable[proto]; !ok {
		s.rep.Unavailable[proto] = why
	}
}

func (s *peerSet) done() PeerReport {
	for _, p := range s.rep.Peers {
		delete(s.rep.Unavailable, p.Protocol)
	}
	if len(s.rep.Unavailable) == 0 {
		s.rep.Unavailable = nil
	}
	sort.SliceStable(s.rep.Peers, func(a, b int) bool { return s.rep.Peers[a].Key() < s.rep.Peers[b].Key() })
	return s.rep
}

// missFrom names in the set what the Routing answer could not read, for the protocols it lists.
func (s *peerSet) missFrom(r Routing, names map[string]string) {
	for part, proto := range names {
		if why, ok := r.Unavailable[part]; ok {
			s.miss(proto, why)
		}
	}
}

// ageRe reads the uptimes routers print: 1y2w, 3w4d, 2d03h, 05:12:33, 1d02:03:04, 12345 (seconds) and 4h5m6s.
var ageRe = regexp.MustCompile(`(\d+)\s*([ywdhms])`)

func ageSecs(s string) int64 {
	s = strings.ToLower(strings.TrimSpace(s))
	if s == "" || s == "never" {
		return 0
	}
	if n, err := strconv.ParseInt(s, 10, 64); err == nil {
		return n
	}
	var t int64
	if i := strings.LastIndexByte(s, ' '); i < 0 && strings.Count(s, ":") == 2 { // [1d]05:12:33
		d := int64(0)
		if j := strings.IndexByte(s, 'd'); j > 0 {
			d, _ = strconv.ParseInt(s[:j], 10, 64)
			s = s[j+1:]
		}
		f := strings.Split(s, ":")
		hh, _ := strconv.ParseInt(f[0], 10, 64)
		mm, _ := strconv.ParseInt(f[1], 10, 64)
		ss, _ := strconv.ParseInt(f[2], 10, 64)
		return d*86400 + hh*3600 + mm*60 + ss
	}
	for _, m := range ageRe.FindAllStringSubmatch(s, -1) {
		n, _ := strconv.ParseInt(m[1], 10, 64)
		t += n * map[string]int64{"y": 365 * 86400, "w": 7 * 86400, "d": 86400, "h": 3600, "m": 60, "s": 1}[m[2]]
	}
	return t
}

// hostOnly is an address without its port: 10.0.0.1:179, [2001:db8::1]:179, 10.0.0.1+179 (Junos).
func hostOnly(s string) string {
	s = strings.TrimSpace(s)
	if i := strings.IndexByte(s, '+'); i > 0 {
		s = s[:i]
	}
	if h, _, err := net.SplitHostPort(s); err == nil {
		return h
	}
	// an IPv6 address with its port and no brackets (PAN-OS: "2620:ad:8081:8080:208:67:128:41:179"): too long to be an address, and the part
	// before the last colon is one
	if i := strings.LastIndexByte(s, ':'); i > 0 && strings.Count(s, ":") >= 3 {
		if _, err := netip.ParseAddr(s); err != nil {
			if _, err2 := netip.ParseAddr(s[:i]); err2 == nil {
				return s[:i]
			}
		}
	}
	return s
}

// peerState is a state word without the prefixes some models put on it: "fsm-established", "ospf-nbr-full", "bfd-state-up".
func peerState(s string) string {
	s = strings.ToLower(strings.TrimSpace(s))
	for _, p := range []string{"fsm-", "ospf-nbr-", "ospfv3-nbr-", "nbr-state-", "bfd-state-", "bgp-st-"} {
		s = strings.TrimPrefix(s, p)
	}
	return s
}

func bfdUp(st string) bool { return peerState(st) == "up" }

// int64p is a count as a pointer (nil when the answer has no such field).
func int64p(m map[string]any, keys ...string) *int64 {
	for _, k := range keys {
		if v, ok := m[k]; ok && v != nil && v != "" {
			n := num(v)
			return &n
		}
	}
	return nil
}

// walkMaps calls f with every object in v and the keys that lead to it.
func walkMaps(v any, path []string, f func(path []string, m map[string]any)) {
	switch t := v.(type) {
	case map[string]any:
		f(path, t)
		keys := make([]string, 0, len(t))
		for k := range t {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		for _, k := range keys {
			walkMaps(t[k], append(path[:len(path):len(path)], k), f)
		}
	case []any:
		for _, e := range t {
			walkMaps(e, path, f)
		}
	}
}

// s1 is the first of the keys a map has text under.
func s1(m map[string]any, keys ...string) string {
	for _, k := range keys {
		if s := str(m[k]); s != "" {
			return s
		}
	}
	return ""
}
