package device

// The routing neighbors of a FortiGate in the common Peer shape, from the REST monitor answers Routing reads: BGP (IPv4 and IPv6 sessions) and
// OSPF and OSPFv3 neighbors.  The BGP fields are those FortiOS 7.6 answers (admin_status, local_ip, neighbor_ip, remote_as,
// state, type); the OSPF ones are read under the names the releases have used, as they differ.

import (
	"context"
	"net/netip"
	"sort"
	"strings"
)

func (f *fortios) RoutingPeers(ctx context.Context) (PeerReport, error) { return peersVia(ctx, f, f) }

// PeersFrom implements PeerDeriver: the neighbors are in the monitor's answers Routing read.
func (f *fortios) PeersFrom(r Routing) PeerReport {
	s := newPeerSet()
	s.missFrom(r, map[string]string{"bgp_neighbors": "bgp", "ospf_neighbors": "ospf", "ospf6_neighbors": "ospfv3"})
	// FortiOS has no REST monitor for BFD (its router monitor answers BGP, OSPF, routes and SD-WAN): the sessions show only in the CLI
	// (get router info bfd neighbor), which indir does not use on a FortiGate.
	s.miss("bfd", "FortiOS answers BFD sessions only in its CLI (get router info bfd neighbor); its REST API has no BFD monitor, so the state of a session is not shown: a neighbor with BFD switched on in the configuration says \"on\"")
	bfdBGP, bfdOSPF := fortiBFDConfig(r)
	for _, part := range []string{"bgp_neighbors", "bgp_neighbors_ipv6"} {
		for _, row := range fortiList(r.Protocols[part]) {
			st := str(row["state"])
			p := Peer{Protocol: "bgp", Address: firstOf(str(row["neighbor_ip"]), str(row["ip"])), Local: str(row["local_ip"]), RemoteAS: num(row["remote_as"]),
				State: strings.ToLower(st), Up: strings.EqualFold(st, "established"), VRF: firstOf(str(row["vrf"]), str(row["vdom"]))}
			if a, ok := row["admin_status"].(bool); ok && !a {
				p.AdminDown = true
			}
			if bfdBGP[normAddr(p.Address)] {
				p.BFD = "enabled"
			}
			s.add(p)
		}
	}
	for _, c := range []struct{ proto, part string }{{"ospf", "ospf_neighbors"}, {"ospfv3", "ospf6_neighbors"}} {
		for _, row := range fortiList(r.Protocols[c.part]) {
			st := strings.ToLower(str(row["state"]))
			rid := firstOf(str(row["router_id"]), str(row["neighbor_id"]))
			pr := Peer{Protocol: c.proto, Address: firstOf(str(row["neighbor_ip"]), str(row["address"]), str(row["ip"]), rid), RouterID: rid, State: st,
				Up: ospfUp(st), Interface: firstOf(str(row["interface"]), str(row["interface_name"])), VRF: str(row["vdom"])}
			if c.proto == "ospf" && bfdOSPF(pr.Interface) {
				pr.BFD = "enabled"
			}
			s.add(pr)
		}
	}
	return s.done()
}

// fortiList is a monitor answer as rows: a list, or a map of rows by name.
func fortiList(v any) []map[string]any {
	if m, ok := v.(map[string]any); ok {
		keys := make([]string, 0, len(m))
		for k := range m {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		var out []map[string]any
		for _, k := range keys {
			if r, ok := m[k].(map[string]any); ok {
				out = append(out, r)
			}
		}
		if len(out) == len(m) {
			return out
		}
	}
	return rows(v)
}

// ospfUp is an OSPF adjacency that works: full, or two-way between two routers that are neither DR nor BDR.
func ospfUp(st string) bool {
	st = strings.ToLower(strings.TrimSpace(st))
	if i := strings.IndexByte(st, '/'); i >= 0 { // "full/dr", "2way/drother"
		st = st[:i]
	}
	switch st {
	case "full", "2-way", "2way", "two-way", "twoway", "2 ways":
		return true
	}
	return false
}

// fortiBFDConfig reads where BFD is switched on in the configuration, since the REST API has no BFD session monitor: the BGP neighbors with
// "set bfd enable" (by address), and the OSPF interfaces (the interface's own setting wins, else the one of the OSPF process).
func fortiBFDConfig(r Routing) (map[string]bool, func(iface string) bool) {
	bgp := map[string]bool{}
	if m, ok := r.Protocols["config_bgp"].(map[string]any); ok {
		for _, key := range []string{"neighbor"} {
			for _, n := range fortiList(m[key]) {
				if strings.EqualFold(str(n["bfd"]), "enable") {
					bgp[normAddr(str(n["ip"]))] = true
				}
			}
		}
	}
	global, byIf := false, map[string]string{}
	if m, ok := r.Protocols["config_ospf"].(map[string]any); ok {
		global = strings.EqualFold(str(m["bfd"]), "enable")
		for _, e := range fortiList(m["ospf-interface"]) {
			byIf[str(e["interface"])] = strings.ToLower(str(e["bfd"]))
		}
	}
	return bgp, func(iface string) bool {
		switch byIf[iface] {
		case "enable":
			return true
		case "disable":
			return false
		}
		return global && iface != ""
	}
}

// normAddr is an address in one spelling, for comparing the monitor's with the configuration's.
func normAddr(a string) string {
	if ip, err := netip.ParseAddr(strings.TrimSpace(a)); err == nil {
		return ip.String()
	}
	return strings.ToLower(strings.TrimSpace(a))
}
