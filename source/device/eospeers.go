package device

// The routing neighbors of an Arista switch in the common Peer shape, from the eAPI's JSON (show ip/ipv6 bgp summary vrf all,
// show ip/ipv6 ospf neighbor vrf all, show bfd peers).  The field names are those of EOS 4.2x; not yet run against a switch.

import (
	"context"
	"sort"
	"strconv"
	"strings"
	"time"
)

func (e *eos) RoutingPeers(ctx context.Context) (PeerReport, error) {
	rep := PeerReport{Unavailable: map[string]string{}}
	asked, failed := 0, 0
	read := func(cmd string) map[string]any {
		asked++
		v, err := e.obj(ctx, cmd)
		if err != nil {
			failed++
			return nil
		}
		return v
	}
	now := time.Now().Unix()
	for _, cmd := range []string{"show ip bgp summary vrf all", "show ipv6 bgp summary vrf all"} {
		for vrf, vv := range eosMap(read(cmd), "vrfs") {
			v, _ := vv.(map[string]any)
			las := eosInt(v["asn"])
			for addr, pp := range eosMap(v, "peers") {
				p, _ := pp.(map[string]any)
				st := strings.ToLower(eosStr(p["peerState"]))
				pr := Peer{Protocol: "bgp", Address: addr, State: st, Up: st == "established", RemoteAS: eosInt(p["asn"]), LocalAS: las, VRF: eosVRF(vrf)}
				pr.AdminDown = strings.Contains(strings.ToLower(eosStr(p["idleReason"])), "admin")
				if t := eosFloat(p["upDownTime"]); pr.Up && t > 0 && int64(t) <= now {
					pr.UpS = now - int64(t)
				}
				if _, ok := p["prefixAccepted"]; ok {
					n := eosInt(p["prefixAccepted"])
					pr.Prefixes = &n
				}
				rep.Peers = append(rep.Peers, pr)
			}
		}
	}
	for _, c := range []struct{ cmd, list, proto string }{{"show ip ospf neighbor vrf all", "ospfNeighborEntries", "ospf"}, {"show ipv6 ospf neighbor vrf all", "ospf3NeighborEntries", "ospfv3"}} {
		for vrf, vv := range eosMap(read(c.cmd), "vrfs") {
			v, _ := vv.(map[string]any)
			for _, iv := range eosMap(v, "instList") {
				inst, _ := iv.(map[string]any)
				list, _ := inst[c.list].([]any)
				for _, x := range list {
					n, _ := x.(map[string]any)
					st := strings.ToLower(eosStr(n["adjacencyState"]))
					addr := eosStr(n["interfaceAddress"])
					if addr == "" {
						addr = eosStr(n["routerId"])
					}
					rep.Peers = append(rep.Peers, Peer{Protocol: c.proto, Address: addr, RouterID: eosStr(n["routerId"]), State: st, Up: st == "full" || st == "2 ways" || st == "2-way",
						Interface: eosStr(n["interfaceName"]), VRF: eosVRF(vrf)})
				}
			}
		}
	}
	for vrf, vv := range eosMap(read("show bfd peers"), "vrfs") {
		v, _ := vv.(map[string]any)
		for _, fam := range []string{"ipv4Neighbors", "ipv6Neighbors"} {
			for addr, nv := range eosMap(v, fam) {
				n, _ := nv.(map[string]any)
				for ifn, sv := range eosMap(n, "peerStats") {
					s, _ := sv.(map[string]any)
					st := strings.ToLower(eosStr(s["status"]))
					rep.Peers = append(rep.Peers, Peer{Protocol: "bfd", Address: addr, State: st, Up: st == "up", AdminDown: st == "admindown", Interface: ifn, VRF: eosVRF(vrf)})
				}
			}
		}
	}
	if asked > 0 && failed == asked {
		_, err := e.obj(ctx, "show version")
		if err == nil {
			err = ErrUnsupported
		}
		return rep, err
	}
	if failed > 0 {
		rep.Unavailable["some"] = strconv.Itoa(failed) + " of " + strconv.Itoa(asked) + " commands failed (a protocol that is not configured is refused by some releases)"
	}
	sort.SliceStable(rep.Peers, func(a, b int) bool { return rep.Peers[a].Key() < rep.Peers[b].Key() })
	if len(rep.Unavailable) == 0 {
		rep.Unavailable = nil
	}
	return rep, nil
}

func eosVRF(v string) string {
	if v == "default" {
		return ""
	}
	return v
}

func eosMap(m map[string]any, k string) map[string]any {
	v, _ := m[k].(map[string]any)
	return v
}

func eosStr(v any) string {
	switch x := v.(type) {
	case string:
		return x
	case float64:
		return strconv.FormatFloat(x, 'f', -1, 64)
	}
	return ""
}

func eosFloat(v any) float64 {
	switch x := v.(type) {
	case float64:
		return x
	case string:
		f, _ := strconv.ParseFloat(x, 64)
		return f
	}
	return 0
}

func eosInt(v any) int64 {
	if s, ok := v.(string); ok { // "65000.65001" is asdot: 65000 × 65536 + 65001
		if a, b, ok := strings.Cut(s, "."); ok {
			hi, err1 := strconv.ParseInt(a, 10, 64)
			lo, err2 := strconv.ParseInt(b, 10, 64)
			if err1 == nil && err2 == nil {
				return hi<<16 | lo
			}
		}
	}
	return int64(eosFloat(v))
}
