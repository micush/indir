package device

// The routing neighbors of IOS-XE, NX-OS, PAN-OS, AOS-CX and BIG-IP, from what each one's Routing already read (so a poll asks
// the device once).  The field names are those of the vendors' documentation and published examples (IOS-XE 17 oper models,
// NX-API on NX-OS 9/10, PAN-OS 10/11 operational XML, AOS-CX 10 REST); none has been run against a real box of that kind yet,
// and a field a release names differently leaves that column empty rather than failing the read.

import (
	"context"
	"strings"
)

// ── IOS-XE (RESTCONF oper models) ──

func (x *iosxe) RoutingPeers(ctx context.Context) (PeerReport, error) {
	rep, err := peersVia(ctx, x, x)
	if err == nil {
		x.markShutdown(ctx, &rep)
	}
	return rep, err
}

// markShutdown flags the default-VRF BGP neighbors that carry "shutdown" in the configuration: the operational data does not say
// that a neighbor is switched off, only that its session is idle.  A configuration that cannot be read leaves the list as it was.
func (x *iosxe) markShutdown(ctx context.Context, rep *PeerReport) {
	v, err := x.get(ctx, "Cisco-IOS-XE-native:native/router/bgp")
	if err != nil {
		return
	}
	off := map[string]bool{}
	for _, b := range rows(v) {
		for _, n := range rows(b["neighbor"]) {
			if _, ok := n["shutdown"]; ok {
				off[normAddr(str(n["id"]))] = true
			}
		}
	}
	for i, p := range rep.Peers {
		if p.Protocol == "bgp" && p.VRF == "" && off[normAddr(p.Address)] {
			rep.Peers[i].AdminDown = true
		}
	}
}

func (x *iosxe) PeersFrom(r Routing) PeerReport {
	s := newPeerSet()
	s.missFrom(r, map[string]string{"bgp": "bgp", "ospf": "ospf", "ospfv3": "ospfv3", "bfd": "bfd"})
	// BGP: bgp-state-data/neighbors/neighbor, one row per address family
	walkMaps(r.Protocols["bgp"], nil, func(_ []string, m map[string]any) {
		addr := s1(m, "neighbor-id")
		st := peerState(firstOf(s1(m, "session-state"), str(dig(m, "connection", "state"))))
		if addr == "" || st == "" {
			return
		}
		p := Peer{Protocol: "bgp", Address: addr, State: st, Up: st == "established", RemoteAS: num(m["as"]), VRF: s1(m, "vrf-name"),
			Local: str(dig(m, "transport", "local-host"))}
		if p.Up {
			p.UpS = ageSecs(s1(m, "up-time"))
		}
		if c, ok := dig(m, "prefix-activity", "received").(map[string]any); ok {
			p.Prefixes = int64p(c, "current-prefixes")
		}
		s.add(p)
	})
	// OSPF and OSPFv3: …/ospf-interface (its name) /ospf-neighbor
	for _, c := range []struct{ part, proto string }{{"ospf", "ospf"}, {"ospfv3", "ospfv3"}} {
		walkMaps(r.Protocols[c.part], nil, func(_ []string, m map[string]any) {
			for _, k := range []string{"ospf-neighbor", "ospfv2-neighbor", "ospfv3-neighbor"} {
				for _, n := range rows(m[k]) {
					rid := s1(n, "neighbor-id", "nbr-id")
					st := peerState(s1(n, "state", "nbr-state"))
					s.add(Peer{Protocol: c.proto, Address: firstOf(s1(n, "address", "ip-address"), rid), RouterID: rid, State: st, Up: ospfUp(st), Interface: s1(m, "name", "if-name")})
				}
			}
		})
	}
	// BFD: bfd-state/sessions/session/…/ipv4-session (and the IPv6 and multihop lists)
	walkMaps(r.Protocols["bfd"], nil, func(path []string, m map[string]any) {
		// IOS-XE 17: sessions/session/bfd-nbrs/bfd-nbr (ip, state, interface), per address family; older models: …/ipv4-session
		if len(path) == 0 || !(strings.Contains(path[len(path)-1], "session") || path[len(path)-1] == "bfd-nbr") {
			return
		}
		addr, st := s1(m, "ip", "dest-ip", "neighbor"), peerState(s1(m, "state"))
		if addr == "" || st == "" {
			return
		}
		s.add(Peer{Protocol: "bfd", Address: addr, State: st, Up: st == "up", AdminDown: st == "admin-down", Interface: s1(m, "interface", "if-name")})
	})
	return s.done()
}

// ── NX-OS (NX-API JSON of the show commands) ──

func (x *nxos) RoutingPeers(ctx context.Context) (PeerReport, error) { return peersVia(ctx, x, x) }

func (x *nxos) PeersFrom(r Routing) PeerReport {
	s := newPeerSet()
	s.missFrom(r, map[string]string{"bgp": "bgp", "ospf": "ospf", "ospfv3": "ospfv3", "bfd": "bfd"})
	for _, part := range []string{"bgp", "bgp_ipv6"} {
		for _, v := range nxRows(r.Protocols[part], "TABLE_vrf") {
			vrf, las := s1(v, "vrf-name-out", "vrf_name_out"), num(v["vrf-local-as"])
			for _, n := range nxRows(v, "TABLE_neighbor") {
				st := strings.ToLower(s1(n, "state", "neighborstate"))
				p := Peer{Protocol: "bgp", Address: s1(n, "neighborid", "neighbor-id"), RemoteAS: num(n["neighboras"]), LocalAS: las, State: st, Up: st == "established", VRF: vrf}
				if strings.Contains(st, "shut") { // "Shut (Admin)": switched off on the device
					p.AdminDown = true
				}
				if p.Up {
					p.UpS = ageSecs(s1(n, "time", "neighborupdown", "uptime"))
					p.Prefixes = int64p(n, "prefixreceived")
				}
				s.add(p)
			}
		}
	}
	for _, c := range []struct{ part, proto string }{{"ospf", "ospf"}, {"ospfv3", "ospfv3"}} {
		for _, ctxRow := range nxRows(r.Protocols[c.part], "TABLE_ctx") {
			for _, n := range nxRows(ctxRow, "TABLE_nbr") {
				st := strings.ToLower(s1(n, "state"))
				rid := s1(n, "rid")
				p := Peer{Protocol: c.proto, Address: firstOf(s1(n, "addr", "ipv6addr"), rid), RouterID: rid, State: st, Up: ospfUp(st), Interface: s1(n, "intf"), VRF: s1(ctxRow, "cname")}
				if p.Up {
					p.UpS = ageSecs(s1(n, "uptime", "up"))
				}
				s.add(p)
			}
		}
	}
	for _, n := range nxRows(r.Protocols["bfd"], "TABLE_bfdNbr") {
		st := strings.ToLower(s1(n, "local_state", "state", "rh_rs"))
		s.add(Peer{Protocol: "bfd", Address: s1(n, "dest_ip_addr", "dest_ipv6_addr", "neigh_addr"), Local: s1(n, "src_ip_addr", "src_ipv6_addr"), State: st, Up: st == "up",
			AdminDown: st == "admindown", Interface: s1(n, "intf", "interface"), VRF: s1(n, "vrf_name")})
	}
	return s.done()
}

// ── PAN-OS (operational XML, as maps) ──

func (p *panos) RoutingPeers(ctx context.Context) (PeerReport, error) { return peersVia(ctx, p, p) }

func (p *panos) PeersFrom(r Routing) PeerReport {
	s := newPeerSet()
	s.missFrom(r, map[string]string{"bgp_peers": "bgp", "ospf_neighbors": "ospf", "bfd": "bfd"})
	for _, e := range rows(dig(r.Protocols["bgp_peers"], "entry")) {
		st := strings.ToLower(s1(e, "status"))
		pr := Peer{Protocol: "bgp", Address: hostOnly(s1(e, "peer-address")), Local: hostOnly(s1(e, "local-address")), RemoteAS: num(e["remote-as"]),
			RouterID: s1(e, "peer-router-id"), State: st, Up: st == "established", VRF: s1(e, "vr", "virtual-router", "logical-router")}
		if pr.Up {
			pr.UpS = num(e["status-duration"])
			var n int64
			seen := false
			for _, c := range rows(dig(e, "prefix-counter", "entry")) {
				if v, ok := c["incoming-accepted"]; ok {
					n += num(v)
					seen = true
				}
			}
			if seen {
				pr.Prefixes = &n
			}
		}
		s.add(pr)
	}
	for _, e := range rows(dig(r.Protocols["ospf_neighbors"], "entry")) {
		st := strings.ToLower(s1(e, "status"))
		rid := s1(e, "neighbor-router-id")
		s.add(Peer{Protocol: "ospf", Address: firstOf(s1(e, "neighbor-address"), rid), RouterID: rid, State: st, Up: ospfUp(st), VRF: s1(e, "virtual-router")})
	}
	for _, e := range rows(dig(r.Protocols["bfd"], "entry")) {
		// a PA-440 on 11.x lists a session as: session-id, interface, local-ip-address, neighbor-ip-address, state-local, discriminator-local, ...
		st := strings.ToLower(s1(e, "state-local", "state", "status", "local-state"))
		s.add(Peer{Protocol: "bfd", Address: hostOnly(s1(e, "neighbor-ip-address", "peer-ip", "remote-ip", "neighbor")), Local: hostOnly(s1(e, "local-ip-address", "local-ip")), State: st, Up: st == "up", Interface: s1(e, "interface"),
			VRF: s1(e, "virtual-router", "vr")})
	}
	return s.done()
}

// ── AOS-CX (REST, the VRF's bgp_routers and ospf_routers trees) ──

func (a *aoscx) RoutingPeers(ctx context.Context) (PeerReport, error) { return peersVia(ctx, a, a) }

func (a *aoscx) PeersFrom(r Routing) PeerReport {
	s := newPeerSet()
	for part, v := range r.Protocols {
		var proto, vrf string
		switch {
		case strings.HasPrefix(part, "bfd_sessions_"):
			s.cxBFD(v, strings.TrimPrefix(part, "bfd_sessions_"))
			continue
		case strings.HasPrefix(part, "bgp_routers_"):
			proto, vrf = "bgp", strings.TrimPrefix(part, "bgp_routers_")
		case strings.HasPrefix(part, "ospfv3_routers_"):
			proto, vrf = "ospfv3", strings.TrimPrefix(part, "ospfv3_routers_")
		case strings.HasPrefix(part, "ospf_routers_"):
			proto, vrf = "ospf", strings.TrimPrefix(part, "ospf_routers_")
		default:
			continue
		}
		walkMaps(v, nil, func(path []string, m map[string]any) {
			if proto == "bgp" {
				ns, _ := m["bgp_neighbors"].(map[string]any)
				for addr, nv := range ns {
					n, ok := nv.(map[string]any)
					if !ok {
						continue
					}
					// a peer group is listed beside the neighbors, under its name: settings, never a session
					if b, ok := n["is_peer_group"].(bool); ok && b || strings.EqualFold(s1(n, "is_peer_group"), "true") {
						continue
					}
					st := strings.ToLower(s1(n, "status.bgp_peer_state"))
					if stm, ok := n["status"].(map[string]any); ok {
						st = strings.ToLower(s1(stm, "bgp_peer_state", "state"))
					}
					p := Peer{Protocol: "bgp", Address: cxUnescape(addr), RemoteAS: num(n["remote_as"]), State: st, Up: st == "established", VRF: vrf}
					// switched off on the switch ("shutdown" under the neighbor): the attribute is a boolean, a string on some releases
					if b, ok := n["shutdown"].(bool); ok && b || strings.EqualFold(s1(n, "shutdown"), "true") || strings.EqualFold(s1(n, "status.admin_state"), "down") || strings.EqualFold(s1(n, "admin_state"), "down") {
						p.AdminDown = true
					}
					if p.Up {
						p.UpS = num(dig(n, "status", "bgp_peer_uptime"))
					}
					s.add(p)
				}
				return
			}
			ns, _ := m["ospf_neighbors"].(map[string]any)
			ifn := ""
			if len(path) >= 2 && path[len(path)-2] == "ospf_interfaces" {
				ifn = cxUnescape(path[len(path)-1]) // the key of a collection is URL-encoded
			}
			for rid, nv := range ns {
				n, ok := nv.(map[string]any)
				if !ok {
					continue
				}
				st := strings.ToLower(s1(n, "nfsm_state", "state"))
				id := firstOf(s1(n, "nbr_router_id"), rid)
				s.add(Peer{Protocol: proto, Address: firstOf(s1(n, "nbr_if_addr"), id), RouterID: id, State: st, Up: ospfUp(st), Interface: ifn, VRF: vrf})
			}
		})
	}
	return s.done()
}

// cxBFD adds the BFD sessions of one VRF: the answer is the sessions by key (from,instance,mode,dst_ip,src_port), each with its
// status.  The words are read under the names the releases may use for them.
func (s *peerSet) cxBFD(v any, vrf string) {
	m, ok := v.(map[string]any)
	if !ok {
		return
	}
	for key, sv := range m {
		n, ok := sv.(map[string]any)
		if !ok {
			continue
		}
		st := n
		if x, ok := n["status"].(map[string]any); ok {
			st = x
		}
		parts := strings.Split(key, ",")
		dst := firstOf(s1(n, "dst_ip"), s1(st, "dst_ip"))
		if dst == "" && len(parts) >= 4 {
			dst = parts[3]
		}
		// "state" is an object: session (the whole local session), async, echo and remote, each admin_down, down, init or up
		state := strings.ToLower(strings.ReplaceAll(firstOf(str(dig(n, "state", "session")), str(dig(st, "state", "session")), s1(n, "state"), s1(st, "state", "bfd_state", "session_state", "oper_state")), "_", ""))
		if state == "" {
			state = "unknown"
		}
		p := Peer{Protocol: "bfd", Address: dst, Local: firstOf(s1(n, "src_ip"), s1(st, "src_ip")), State: state, Up: state == "up", AdminDown: state == "admindown", VRF: vrf,
			Interface: firstOf(s1(n, "interface"), s1(st, "interface"), firstOf(append(cxRefs(n["src_port"]), "")[0], append(cxRefs(n["egress_phy_port"]), "")[0]))}
		s.add(p)
	}
}

// ── BIG-IP ──

// BIG-IP keeps the state of its BGP, OSPF and BFD sessions in its routing daemon (ZebOS), which only imish shows; iControl
// REST has the configuration, and running imish takes util/bash, which indir does not use.  The report says so.
func (b *bigip) RoutingPeers(context.Context) (PeerReport, error) { return b.PeersFrom(Routing{}), nil }

func (b *bigip) PeersFrom(Routing) PeerReport {
	why := "BIG-IP shows the state of its routing sessions only in imish (the ZebOS shell), which needs util/bash; indir reads iControl REST only, so the configuration is shown instead"
	return PeerReport{Peers: []Peer{}, Unavailable: map[string]string{"bgp": why, "bfd": why}}
}
