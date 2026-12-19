package device

// The routing neighbors of the drivers whose Routing does not already hold them: Junos (REST RPCs), a Linux host running FRR
// (vtysh's JSON) and a Windows server with Routing and Remote Access (Get-BgpPeer).  Field names are those of Junos 21+, FRR 8+
// and Windows Server 2016+; none has been run against such a box yet.

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
)

// ── Junos ──

func (j *junos) RoutingPeers(ctx context.Context) (PeerReport, error) {
	s := newPeerSet()
	asked, failed := 0, 0
	var lastErr error
	read := func(proto, rpc string) map[string]any {
		asked++
		v, err := j.get(ctx, rpc, nil)
		if err != nil {
			failed++
			lastErr = err
			s.miss(proto, err.Error())
			return nil
		}
		return jtop(v)
	}
	for _, p := range jrows(jfirst(read("bgp", "get-bgp-summary-information"), "bgp-information"), "bgp-peer") {
		st := strings.ToLower(jv(p, "peer-state"))
		pr := Peer{Protocol: "bgp", Address: hostOnly(jv(p, "peer-address")), RemoteAS: num(jv(p, "peer-as")), State: st, Up: st == "established"}
		if pr.Up {
			pr.UpS = num(jattr(p, "elapsed-time", "junos:seconds"))
			if pr.UpS == 0 {
				pr.UpS = ageSecs(jv(p, "elapsed-time"))
			}
		}
		var n int64
		seen := false
		for _, rib := range jrows(p, "bgp-rib") {
			if name := jv(rib, "name"); pr.VRF == "" && strings.Contains(name, ".inet") && !strings.HasPrefix(name, "inet") {
				pr.VRF = name[:strings.Index(name, ".inet")] // "red.inet.0" is the routing instance red
			}
			if c := jv(rib, "accepted-prefix-count"); c != "" {
				n += num(c)
				seen = true
			}
		}
		if seen && pr.Up {
			pr.Prefixes = &n
		}
		s.add(pr)
	}
	// a neighbor that is deactivated in the configuration has no session and is not in the list above: it is listed here, switched off
	if cfg, err := j.bgpConfig(ctx); err == nil {
		have := map[string]bool{}
		for _, p := range s.rep.Peers {
			if p.Protocol == "bgp" {
				have[p.VRF+"|"+normAddr(p.Address)] = true
			}
		}
		for _, n := range cfg {
			if n.Inactive && !have[n.Instance+"|"+normAddr(n.Addr)] {
				s.add(Peer{Protocol: "bgp", Address: n.Addr, State: "inactive", AdminDown: true, VRF: n.Instance})
			}
		}
	}
	for _, c := range []struct{ proto, rpc, top, row string }{
		{"ospf", "get-ospf-neighbor-information", "ospf-neighbor-information", "ospf-neighbor"},
		{"ospfv3", "get-ospf3-neighbor-information", "ospf3-neighbor-information", "ospf3-neighbor"},
	} {
		for _, n := range jrows(jfirst(read(c.proto, c.rpc), c.top), c.row) {
			st := strings.ToLower(jv(n, "ospf-neighbor-state"))
			rid := jv(n, "neighbor-id")
			s.add(Peer{Protocol: c.proto, Address: firstOf(jv(n, "neighbor-address"), rid), RouterID: rid, State: st, Up: ospfUp(st), Interface: jv(n, "interface-name")})
		}
	}
	for _, b := range jrows(jfirst(read("bfd", "get-bfd-session-information"), "bfd-session-information"), "bfd-session") {
		st := strings.ToLower(jv(b, "session-state"))
		s.add(Peer{Protocol: "bfd", Address: jv(b, "session-neighbor"), State: st, Up: st == "up", AdminDown: st == "admindown", Interface: jv(b, "session-interface")})
	}
	if asked > 0 && failed == asked {
		return PeerReport{}, lastErr
	}
	return s.done(), nil
}

// ── Linux with FRR ──

const linuxPeersScript = `command -v vtysh >/dev/null 2>&1 || { echo @@nofrr; exit 0; }
echo @@bgp; vtysh -c 'show bgp vrf all summary json' 2>/dev/null
echo @@ospf; vtysh -c 'show ip ospf vrf all neighbor json' 2>/dev/null
echo @@ospf6; vtysh -c 'show ipv6 ospf6 neighbor json' 2>/dev/null
echo @@bfd; vtysh -c 'show bfd peers json' 2>/dev/null
true`

func (l *linux) RoutingPeers(ctx context.Context) (PeerReport, error) {
	out, err := l.run(ctx, "peers", linuxPeersScript, true)
	if err != nil {
		return PeerReport{}, err
	}
	return frrPeers(linuxSections(out)), nil
}

// frrPeers reads vtysh's JSON; a host without FRR has no routing neighbors of its own, which the report says.
func frrPeers(sec map[string]string) PeerReport {
	s := newPeerSet()
	if _, ok := sec["nofrr"]; ok {
		s.miss("bgp", "no routing daemon this driver reads (FRR's vtysh) is on the host")
		return s.done()
	}
	parse := func(proto, k string) any {
		t := strings.TrimSpace(sec[k])
		var v any
		if t == "" || json.Unmarshal([]byte(t), &v) != nil {
			s.miss(proto, "vtysh gave no answer (the daemon is not running, or the user cannot use vtysh)")
			return nil
		}
		return v
	}
	// {"default": {"ipv4Unicast": {"as": 65000, "peers": {"10.0.0.1": {...}}}, "ipv6Unicast": {...}}, "red": {...}}
	if bgp, ok := parse("bgp", "bgp").(map[string]any); ok {
		for vrf, vv := range bgp {
			af, _ := vv.(map[string]any)
			for _, a := range af {
				am, _ := a.(map[string]any)
				ps, _ := am["peers"].(map[string]any)
				for addr, pv := range ps {
					p, _ := pv.(map[string]any)
					st := strings.ToLower(s1(p, "state"))
					pr := Peer{Protocol: "bgp", Address: addr, RemoteAS: num(p["remoteAs"]), LocalAS: num(firstOfAny(p["localAs"], am["as"])), State: st, Up: st == "established", VRF: vrf}
					if b, ok := p["idleReason"].(string); ok && strings.Contains(strings.ToLower(b), "admin") {
						pr.AdminDown = true
					}
					if pr.Up {
						pr.UpS = num(p["peerUptimeMsec"]) / 1000
						pr.Prefixes = int64p(p, "pfxRcd", "prefixReceivedCount")
					}
					s.add(pr)
				}
			}
		}
	}
	// {"neighbors": {"2.2.2.2": [{...}]}}, or that per VRF under the VRF's name
	walkMaps(parse("ospf", "ospf"), nil, func(path []string, m map[string]any) {
		ns, ok := m["neighbors"].(map[string]any)
		if !ok {
			return
		}
		vrf := s1(m, "vrfName")
		for rid, lv := range ns {
			for _, n := range rows(lv) {
				st := strings.ToLower(s1(n, "nbrState", "state"))
				ifn, _, _ := strings.Cut(s1(n, "ifaceName", "interfaceName"), ":")
				pr := Peer{Protocol: "ospf", Address: firstOf(s1(n, "ifaceAddress", "address"), rid), RouterID: rid, State: st, Up: ospfUp(st), Interface: ifn, VRF: vrf}
				if pr.Up {
					pr.UpS = num(n["upTimeInMsec"]) / 1000
				}
				s.add(pr)
			}
		}
	})
	if v, ok := parse("ospfv3", "ospf6").(map[string]any); ok {
		for _, n := range rows(v["neighbors"]) {
			st := strings.ToLower(s1(n, "state"))
			rid := s1(n, "neighborId")
			s.add(Peer{Protocol: "ospfv3", Address: firstOf(s1(n, "neighborAddress"), rid), RouterID: rid, State: st, Up: ospfUp(st), Interface: s1(n, "interfaceName")})
		}
	}
	for _, n := range rows(parse("bfd", "bfd")) {
		st := strings.ToLower(s1(n, "status"))
		pr := Peer{Protocol: "bfd", Address: s1(n, "peer"), Local: s1(n, "local"), State: st, Up: st == "up", AdminDown: st == "shutdown", Interface: s1(n, "interface"), VRF: s1(n, "vrf")}
		if pr.Up {
			pr.UpS = num(n["uptime"])
		}
		s.add(pr)
	}
	// a daemon that is not configured answers {} (or nothing): that is "none", not "could not ask"
	rep := s.done()
	return rep
}

func firstOfAny(v ...any) any {
	for _, x := range v {
		if x != nil {
			return x
		}
	}
	return nil
}

// ── Windows with Routing and Remote Access ──

const winPeersScript = `if (-not (Get-Command Get-BgpPeer -ErrorAction SilentlyContinue)) { 'null'; return }
$r=@(Get-BgpPeer -ErrorAction SilentlyContinue | ForEach-Object { [pscustomobject]@{name=$_.PeerName; local=[string]$_.LocalIPAddress; peer=[string]$_.PeerIPAddress; las=[int64]$_.LocalASN; ras=[int64]$_.PeerASN; state=[string]$_.ConnectivityStatus; rd=[string]$_.RoutingDomain} })
ConvertTo-Json -InputObject $r -Compress`

func (w *windows) RoutingPeers(ctx context.Context) (PeerReport, error) {
	out, err := w.run(ctx, "peers", winPeersScript)
	if err != nil {
		return PeerReport{}, err
	}
	return winPeers(out)
}

func winPeers(out string) (PeerReport, error) {
	s := newPeerSet()
	if strings.TrimSpace(out) == "null" || strings.TrimSpace(out) == "" {
		s.miss("bgp", "Routing and Remote Access (its BGP) is not installed on this server")
		return s.done(), nil
	}
	var rs []map[string]any
	if err := psJSON(out, &rs); err != nil {
		return PeerReport{}, errors.New("peers: the host's answer is not JSON: " + err.Error())
	}
	for _, r := range rs {
		st := strings.ToLower(s1(r, "state"))
		s.add(Peer{Protocol: "bgp", Address: s1(r, "peer"), Local: s1(r, "local"), RemoteAS: num(r["ras"]), LocalAS: num(r["las"]), State: st, Up: st == "connected",
			AdminDown: st == "stopped", VRF: s1(r, "rd")})
	}
	return s.done(), nil
}
