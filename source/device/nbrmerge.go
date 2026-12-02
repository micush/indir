package device

import (
	"regexp"
	"strings"
)

var portNameRE = regexp.MustCompile(`^([A-Za-z][A-Za-z-]*?)\s*(\d.*)$`)

// CanonPort is a port name in one spelling, so the short and the long form of the same port compare equal: Gi1/0/13 and
// GigabitEthernet1/0/13 are both "gigabitethernet1/0/13" (LLDP names ports one way, CDP and the interface list the other).
func CanonPort(name string) string {
	n := strings.ToLower(strings.TrimSpace(name))
	m := portNameRE.FindStringSubmatch(n)
	if m == nil {
		return n
	}
	if full, ok := portTypes[m[1]]; ok {
		return strings.ToLower(full) + m[2]
	}
	return m[1] + m[2]
}

// dropCoveredCDP leaves out the CDP neighbors on a port that LLDP already has a neighbor on: the same neighbor seen twice
// (the address and platform CDP gave are kept on the LLDP entry of the same name).
// A switch's CDP table can also hold only one of several neighbors that share a name and swap which one it keeps (identical
// access points), which would read as neighbors coming and going on every poll; LLDP keeps them all.
func dropCoveredCDP(ns []Neighbor) []Neighbor {
	lldp := map[string][]int{}
	for i, n := range ns {
		if n.Protocol == "lldp" {
			p := CanonPort(n.LocalPort)
			lldp[p] = append(lldp[p], i)
		}
	}
	short := func(s string) string { s, _, _ = strings.Cut(strings.ToLower(s), "."); return s }
	for _, n := range ns { // what CDP says that LLDP did not (the address, the platform) goes onto the same device's LLDP entry
		if n.Protocol != "cdp" {
			continue
		}
		for _, i := range lldp[CanonPort(n.LocalPort)] {
			l := &ns[i]
			if short(l.RemoteName) != short(n.RemoteName) {
				continue
			}
			if l.RemoteAddr == "" {
				l.RemoteAddr = n.RemoteAddr
			}
			if l.RemoteDesc == "" {
				l.RemoteDesc = n.RemoteDesc
			}
		}
	}
	out := ns[:0]
	for _, n := range ns {
		if n.Protocol == "cdp" && len(lldp[CanonPort(n.LocalPort)]) > 0 {
			continue
		}
		out = append(out, n)
	}
	return out
}
