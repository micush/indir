package device

// The routing neighbors over SNMP: BGP peers, OSPF and OSPFv3 neighbors and BFD sessions, from the standard MIBs and the
// vendors' own where the standard one misses something (IPv6 BGP peers, VRFs and routing instances).  The column numbers were
// checked against the MIB files (BGP4-MIB, CISCO-BGP4-MIB, BGP4-V2-MIB-JUNIPER, OSPF-MIB, OSPFV3-MIB, BFD-STD-MIB and Juniper's
// experimental copy of the BFD draft); no real router has been read with them yet.

import (
	"context"
	"errors"
	"net"
	"sort"
	"strconv"
	"strings"
)

// Peer is one routing neighbor in one shape for every protocol: a BGP peer, an OSPF or OSPFv3 neighbor, or a BFD session.
type Peer struct {
	Protocol  string `json:"protocol"`             // bgp, ospf, ospfv3, bfd
	Address   string `json:"address"`              // the neighbor's address (for OSPFv3 its link-local address)
	RouterID  string `json:"router_id,omitempty"`  // OSPF, and BGP where the MIB has it
	Local     string `json:"local,omitempty"`      // the device's own address of the session
	RemoteAS  int64  `json:"remote_as,omitempty"`  // BGP
	LocalAS   int64  `json:"local_as,omitempty"`   // BGP
	State     string `json:"state"`                // the protocol's own word: established, full, up, idle, init, …
	Up        bool   `json:"up"`                   // established (BGP), full or two-way (OSPF), up (BFD)
	AdminDown bool   `json:"admin_down,omitempty"` // switched off on the device: not a failure
	UpS       int64  `json:"up_s,omitempty"`       // seconds in the state (BGP: since established; 0 when the MIB has no figure)
	Prefixes  *int64 `json:"prefixes,omitempty"`   // BGP: accepted prefixes, all address families together
	Interface string `json:"interface,omitempty"`  // OSPFv3 and BFD from the MIB; OSPF from the subnet of a port, by the poller
	VRF       string `json:"vrf,omitempty"`        // Juniper's routing instance, when the MIB names one
	BFD       string `json:"bfd,omitempty"`        // "enabled": BFD is switched on for this neighbor in the configuration, and the device does not report the session itself (FortiOS)
}

// Key names a peer across polls: the protocol, the VRF and the address.
func (p Peer) Key() string { return p.Protocol + "|" + p.VRF + "|" + p.Address }

// PeerReport is what a device says of its routing neighbors, and which protocols it could not be asked about.
type PeerReport struct {
	Peers       []Peer            `json:"peers"`
	Unavailable map[string]string `json:"unavailable,omitempty"`
}

// PeerLister is a driver that lists its routing neighbors in the common shape.
type PeerLister interface {
	RoutingPeers(ctx context.Context) (PeerReport, error)
}

const (
	// BGP4-MIB bgpPeerTable, indexed by the peer's IPv4 address
	oBgpLocalAs   = "1.3.6.1.2.1.15.2.0"
	oBgpPeerID    = "1.3.6.1.2.1.15.3.1.1"
	oBgpPeerState = "1.3.6.1.2.1.15.3.1.2"
	oBgpPeerAdmin = "1.3.6.1.2.1.15.3.1.3"
	oBgpPeerLocal = "1.3.6.1.2.1.15.3.1.5"
	oBgpPeerAS    = "1.3.6.1.2.1.15.3.1.9"
	oBgpPeerEstT  = "1.3.6.1.2.1.15.3.1.16"
	// CISCO-BGP4-MIB cbgpPeer2Table, indexed by type.length.address (IPv4 and IPv6); prefixes by type.length.address.afi.safi
	oCbgp2State   = "1.3.6.1.4.1.9.9.187.1.2.5.1.3"
	oCbgp2Admin   = "1.3.6.1.4.1.9.9.187.1.2.5.1.4"
	oCbgp2Local   = "1.3.6.1.4.1.9.9.187.1.2.5.1.6"
	oCbgp2LocalAS = "1.3.6.1.4.1.9.9.187.1.2.5.1.8"
	oCbgp2AS      = "1.3.6.1.4.1.9.9.187.1.2.5.1.11"
	oCbgp2ID      = "1.3.6.1.4.1.9.9.187.1.2.5.1.12"
	oCbgp2EstT    = "1.3.6.1.4.1.9.9.187.1.2.5.1.19"
	oCbgp2Pfx     = "1.3.6.1.4.1.9.9.187.1.2.8.1.1"
	// BGP4-V2-MIB-JUNIPER jnxBgpM2PeerTable, indexed by instance.localType.localLen.local.remoteType.remoteLen.remote; the
	// counters table augments it; the prefix counters are indexed by the peer's jnxBgpM2PeerIndex.afi.safi
	oJbgpState  = "1.3.6.1.4.1.2636.5.1.1.2.1.1.1.2"
	oJbgpStatus = "1.3.6.1.4.1.2636.5.1.1.2.1.1.1.3"
	oJbgpAS     = "1.3.6.1.4.1.2636.5.1.1.2.1.1.1.13"
	oJbgpIndex  = "1.3.6.1.4.1.2636.5.1.1.2.1.1.1.14"
	oJbgpEstT   = "1.3.6.1.4.1.2636.5.1.1.2.4.1.1.1"
	oJbgpPfxAcc = "1.3.6.1.4.1.2636.5.1.1.2.6.2.1.8"
	// OSPF-MIB ospfNbrTable, indexed by the neighbor's address.addressLessIndex
	oOspfNbrRtrID = "1.3.6.1.2.1.14.10.1.3"
	oOspfNbrState = "1.3.6.1.2.1.14.10.1.6"
	// OSPFV3-MIB ospfv3NbrTable, indexed by ifIndex.ifInstId.routerId
	oOspf3NbrAddr  = "1.3.6.1.2.1.191.1.9.1.5"
	oOspf3NbrState = "1.3.6.1.2.1.191.1.9.1.8"
	// BFD-STD-MIB bfdSessTable (RFC 7331), indexed by bfdSessIndex
	oBfdState = "1.3.6.1.2.1.222.1.2.1.11"
	oBfdAdmin = "1.3.6.1.2.1.222.1.2.1.9"
	oBfdIf    = "1.3.6.1.2.1.222.1.2.1.18"
	oBfdSrc   = "1.3.6.1.2.1.222.1.2.1.20"
	oBfdDst   = "1.3.6.1.2.1.222.1.2.1.22"
	// Juniper's experimental copy of the BFD draft (other column numbers): state .6, remote address .14, interface .18
	oJbfdState = "1.3.6.1.4.1.2636.5.3.1.1.2.1.6"
	oJbfdAddr  = "1.3.6.1.4.1.2636.5.3.1.1.2.1.14"
	oJbfdIf    = "1.3.6.1.4.1.2636.5.3.1.1.2.1.18"
	// CISCO-IETF-BFD-MIB ciscoBfdSessTable (IOS, IOS-XE, NX-OS: BFD-STD-MIB's draft, other columns), indexed by ciscoBfdSessIndex:
	// state .6, the neighbor's address .14, the interface .25
	oCbfdState = "1.3.6.1.4.1.9.10.137.1.2.1.6"
	oCbfdAddr  = "1.3.6.1.4.1.9.10.137.1.2.1.14"
	oCbfdIf    = "1.3.6.1.4.1.9.10.137.1.2.1.25"
	oCbfdDisc  = "1.3.6.1.4.1.9.10.137.1.2.1.3" // the local discriminator
)

var bgpStates = map[int64]string{1: "idle", 2: "connect", 3: "active", 4: "opensent", 5: "openconfirm", 6: "established"}
var ospfStates = map[int64]string{1: "down", 2: "attempt", 3: "init", 4: "two-way", 5: "exchange-start", 6: "exchange", 7: "loading", 8: "full"}
var bfdStates = map[int64]string{1: "admin-down", 2: "down", 3: "init", 4: "up", 5: "failing"}

func stateWord(m map[int64]string, v int64) string {
	if s, ok := m[v]; ok {
		return s
	}
	return "state-" + strconv.FormatInt(v, 10)
}

// RoutingPeers reads the BGP, OSPF, OSPFv3 and BFD neighbors.  A protocol whose MIB the agent does not have is named in
// Unavailable; only an agent that answers nothing at all is an error.
func (i *ios) RoutingPeers(ctx context.Context) (PeerReport, error) {
	rep := PeerReport{Unavailable: map[string]string{}}
	walked, failed := 0, 0
	col := func(o string) map[string]snmpVar {
		walked++
		m, err := i.c.column(ctx, o)
		if err != nil {
			failed++
		}
		return m
	}
	ifNames := col(oIfName)
	ifName := func(idx int64) string {
		if idx <= 0 {
			return ""
		}
		k := strconv.FormatInt(idx, 10)
		if v, ok := ifNames[k]; ok && v.Text() != "" {
			return v.Text()
		}
		return "ifIndex " + k
	}

	// BGP: the Cisco table first (it has IPv6 peers), then Juniper's (routing instances, IPv6), else the standard one
	var bgp []Peer
	if st := col(oCbgp2State); len(st) > 0 {
		admin, local, las, as, id, est, pfx := col(oCbgp2Admin), col(oCbgp2Local), col(oCbgp2LocalAS), col(oCbgp2AS), col(oCbgp2ID), col(oCbgp2EstT), col(oCbgp2Pfx)
		accepted := map[string]int64{}
		for k, v := range pfx { // type.len.addr….afi.safi: drop the last two to get the peer's index
			if p := strings.Split(k, "."); len(p) > 2 {
				accepted[strings.Join(p[:len(p)-2], ".")] += v.Int
			}
		}
		for _, k := range snmpKeys(st) {
			_, addr, _ := inetIndex(strings.Split(k, "."))
			p := Peer{Protocol: "bgp", Address: addr, State: stateWord(bgpStates, st[k].Int), Up: st[k].Int == 6, AdminDown: admin[k].Int == 1,
				RemoteAS: as[k].Int, LocalAS: las[k].Int, RouterID: addrText(id[k]), Local: addrText(local[k])}
			if p.Up {
				p.UpS = est[k].Int
			}
			if n, ok := accepted[k]; ok {
				p.Prefixes = &n
			}
			bgp = append(bgp, p)
		}
	} else if st := col(oJbgpState); len(st) > 0 {
		status, as, idx, est, pfx := col(oJbgpStatus), col(oJbgpAS), col(oJbgpIndex), col(oJbgpEstT), col(oJbgpPfxAcc)
		accepted := map[int64]int64{}
		for k, v := range pfx { // peerIndex.afi.safi
			if p := strings.Split(k, "."); len(p) == 3 {
				n, _ := strconv.ParseInt(p[0], 10, 64)
				accepted[n] += v.Int
			}
		}
		for _, k := range snmpKeys(st) {
			parts := strings.Split(k, ".")
			if len(parts) < 2 {
				continue
			}
			inst := parts[0]
			_, local, rest := inetIndex(parts[1:])
			_, remote, _ := inetIndex(rest)
			p := Peer{Protocol: "bgp", Address: remote, Local: local, State: stateWord(bgpStates, st[k].Int), Up: st[k].Int == 6,
				AdminDown: status[k].Int == 1, RemoteAS: as[k].Int}
			if inst != "0" && inst != "1" { // 0 or 1 is the master instance on the releases seen in the field
				p.VRF = "instance " + inst
			}
			if p.Up {
				p.UpS = est[k].Int
			}
			if n, ok := accepted[idx[k].Int]; ok {
				p.Prefixes = &n
			}
			bgp = append(bgp, p)
		}
	} else if st := col(oBgpPeerState); len(st) > 0 {
		admin, local, as, id, est := col(oBgpPeerAdmin), col(oBgpPeerLocal), col(oBgpPeerAS), col(oBgpPeerID), col(oBgpPeerEstT)
		var localAS int64
		if vs, err := i.c.get(ctx, oBgpLocalAs); err == nil && len(vs) == 1 && !vs[0].End() {
			localAS = vs[0].Int
		}
		for _, k := range snmpKeys(st) {
			p := Peer{Protocol: "bgp", Address: k, State: stateWord(bgpStates, st[k].Int), Up: st[k].Int == 6, AdminDown: admin[k].Int == 1,
				RemoteAS: as[k].Int, LocalAS: localAS, RouterID: addrText(id[k]), Local: addrText(local[k])}
			if p.Up {
				p.UpS = est[k].Int
			}
			bgp = append(bgp, p)
		}
	} else {
		rep.Unavailable["bgp"] = "the agent has none of BGP4-MIB, CISCO-BGP4-MIB and BGP4-V2-MIB-JUNIPER (or runs no BGP)"
	}
	rep.Peers = append(rep.Peers, bgp...)

	// OSPF (v2)
	if st := col(oOspfNbrState); len(st) > 0 {
		rid := col(oOspfNbrRtrID)
		for _, k := range snmpKeys(st) {
			addr := k
			if p := strings.Split(k, "."); len(p) == 5 { // address.addressLessIndex
				addr = strings.Join(p[:4], ".")
			}
			rep.Peers = append(rep.Peers, Peer{Protocol: "ospf", Address: addr, RouterID: addrText(rid[k]), State: stateWord(ospfStates, st[k].Int), Up: st[k].Int == 8 || st[k].Int == 4})
		}
	} else {
		rep.Unavailable["ospf"] = "the agent has no OSPF-MIB neighbor table (or runs no OSPF)"
	}

	// OSPFv3
	if st := col(oOspf3NbrState); len(st) > 0 {
		addrs := col(oOspf3NbrAddr)
		for _, k := range snmpKeys(st) {
			p := strings.Split(k, ".") // ifIndex.instance.routerId
			pr := Peer{Protocol: "ospfv3", Address: addrText(addrs[k]), State: stateWord(ospfStates, st[k].Int), Up: st[k].Int == 8 || st[k].Int == 4}
			if len(p) == 3 {
				ifx, _ := strconv.ParseInt(p[0], 10, 64)
				pr.Interface = ifName(ifx)
				if r, err := strconv.ParseUint(p[2], 10, 32); err == nil {
					pr.RouterID = net.IPv4(byte(r>>24), byte(r>>16), byte(r>>8), byte(r)).String()
				}
			}
			if pr.Address == "" {
				pr.Address = pr.RouterID
			}
			rep.Peers = append(rep.Peers, pr)
		}
	} else {
		rep.Unavailable["ospfv3"] = "the agent has no OSPFV3-MIB neighbor table (or runs no OSPFv3)"
	}

	// BFD: the RFC's table, else Juniper's experimental one
	if st := col(oBfdState); len(st) > 0 {
		admin, ifx, src, dst := col(oBfdAdmin), col(oBfdIf), col(oBfdSrc), col(oBfdDst)
		for _, k := range snmpKeys(st) {
			rep.Peers = append(rep.Peers, Peer{Protocol: "bfd", Address: addrText(dst[k]), Local: addrText(src[k]), State: stateWord(bfdStates, st[k].Int),
				Up: st[k].Int == 4, AdminDown: st[k].Int == 1 || admin[k].Int == 2, Interface: ifName(ifx[k].Int)})
		}
	} else if st := col(oJbfdState); len(st) > 0 {
		addr, ifx := col(oJbfdAddr), col(oJbfdIf)
		for _, k := range snmpKeys(st) {
			rep.Peers = append(rep.Peers, Peer{Protocol: "bfd", Address: addrText(addr[k]), State: stateWord(bfdStates, st[k].Int), Up: st[k].Int == 4, AdminDown: st[k].Int == 1, Interface: ifName(ifx[k].Int)})
		}
	} else if st := col(oCbfdState); len(st) > 0 {
		addr, ifx, disc := col(oCbfdAddr), col(oCbfdIf), col(oCbfdDisc)
		twice := map[string]bool{}
		for _, k := range snmpKeys(st) {
			// an ISR lists every session twice (two index ranges, 327692 and 983052, with the same discriminators): once is enough
			if dk := addrText(addr[k]) + "|" + strconv.FormatInt(disc[k].Int, 10); disc[k].Int != 0 {
				if twice[dk] {
					continue
				}
				twice[dk] = true
			}
			// Cisco's table has one address, and it is the switch's own interface address, not the neighbor's
			rep.Peers = append(rep.Peers, Peer{Protocol: "bfd", Local: addrText(addr[k]), State: stateWord(bfdStates, st[k].Int), Up: st[k].Int == 4, AdminDown: st[k].Int == 1, Interface: ifName(ifx[k].Int)})
		}
		ciscoBFDNeighbors(rep.Peers)
	} else {
		rep.Unavailable["bfd"] = "the agent has none of BFD-STD-MIB, CISCO-IETF-BFD-MIB and Juniper's BFD MIB (or runs no BFD)"
	}

	if walked > 0 && failed == walked {
		_, err := i.c.get(ctx, oSysUp) // every walk failed: say why, in the client's words
		if err == nil {
			err = errors.New("the agent answered none of the routing MIBs")
		}
		return rep, err
	}
	for k, p := range rep.Peers {
		if p.Address == "" {
			rep.Peers[k].Address = "?"
		}
	}
	sort.SliceStable(rep.Peers, func(a, b int) bool {
		x, y := rep.Peers[a], rep.Peers[b]
		if x.Protocol != y.Protocol {
			return x.Protocol < y.Protocol
		}
		return x.VRF+"|"+x.Address < y.VRF+"|"+y.Address
	})
	if len(rep.Unavailable) == 0 {
		rep.Unavailable = nil
	}
	return rep, nil
}

// ciscoBFDNeighbors gives the BFD sessions that have only a local address the neighbors of the routing sessions that run over
// that address.  One session and one neighbor: that neighbor.  As many sessions as neighbors (two providers on one interface, say)
// and all in the same state: the sessions cannot be told apart, but each neighbor has a session in that state, so they are
// given the neighbors one by one.  Any other case keeps no neighbor.
func ciscoBFDNeighbors(peers []Peer) {
	groups := map[string][]int{}
	var order []string
	for i, b := range peers {
		if b.Protocol == "bfd" && b.Address == "" && b.Local != "" {
			if _, ok := groups[b.Local]; !ok {
				order = append(order, b.Local)
			}
			groups[b.Local] = append(groups[b.Local], i)
		}
	}
	for _, local := range order {
		ss := groups[local]
		var nbrs []string
		seen := map[string]bool{}
		for _, p := range peers {
			if p.Protocol != "bfd" && p.Local == local && p.Address != "" && !seen[p.Address] {
				seen[p.Address] = true
				nbrs = append(nbrs, p.Address)
			}
		}
		if len(nbrs) != len(ss) {
			continue
		}
		same := true
		for _, i := range ss {
			if peers[i].State != peers[ss[0]].State || peers[i].Up != peers[ss[0]].Up {
				same = false
			}
		}
		if len(ss) > 1 && !same {
			continue
		}
		for k, i := range ss {
			peers[i].Address = nbrs[k]
		}
	}
}

// inetIndex reads one InetAddressType, InetAddress pair from an index (type, length, the bytes) and returns the type, the
// address as text, and what follows it in the index.
func inetIndex(p []string) (int, string, []string) {
	if len(p) < 2 {
		return 0, "", nil
	}
	typ, _ := strconv.Atoi(p[0])
	n, _ := strconv.Atoi(p[1])
	if n < 0 || len(p) < 2+n {
		return typ, "", nil
	}
	b := make([]byte, n)
	for k := 0; k < n; k++ {
		v, err := strconv.ParseUint(p[2+k], 10, 8) // an octet: 0 to 255
		if err != nil {
			return typ, "", nil
		}
		b[k] = byte(v)
	}
	addr := ""
	switch {
	case n == 4 || n == 16:
		addr = net.IP(b).String()
	case n == 8 || n == 20: // ipv4z / ipv6z: the address then a 4-byte zone index
		addr = net.IP(b[:n-4]).String()
	default:
		addr = hexColon(b)
	}
	return typ, addr, p[2+n:]
}
