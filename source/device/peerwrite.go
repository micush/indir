package device

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/netip"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// Shutdown and no shutdown of one BGP neighbor (right-click a neighbor ▸ Shutdown / No shutdown).  A neighbor is named by its
// address and its VRF, and is found in what the device itself lists (RoutingPeers) before anything is sent: the text of the
// request is never put into a command as it came.  The change goes through the platform's own RawChange, so the safety it has
// (EOS's confirmed session, NX-OS's checkpoint, the read before a REST change and the put-back of a failed one) applies.
//
// Junos is done by deactivating and activating the neighbor's statement; a deactivated neighbor leaves the device's own session list,
// so the Junos driver adds the inactive ones it reads from the configuration (junBGPConfig) to its list, switched off.
//
// Not offered: PAN-OS (the peer sits under a virtual router and a peer group, and the change needs a commit).

// PeerRef names a BGP neighbor.
type PeerRef struct {
	Address string
	VRF     string // as RoutingPeers lists it; empty or "default" is the default VRF
}

// PeerAdminResult is what a neighbor change did.
type PeerAdminResult struct {
	Unchanged bool   // the neighbor already was as asked
	Before    bool   // was admin down
	After     bool   // asked to be admin down
	Note      string // what the caller may need to know
}

// PeerAdminer is a driver that shuts a BGP neighbor down or brings it back.
type PeerAdminer interface {
	SetPeerAdmin(ctx context.Context, ref PeerRef, down bool) (PeerAdminResult, error)
}

var peerAdminPlatforms = []string{"aoscx", "eos", "fortios", "iosxe", "junos", "linux", "nxos"}

// PeerAdminPlatforms lists the platforms a BGP neighbor is shut down on from the pages.
func PeerAdminPlatforms() []string { return append([]string(nil), peerAdminPlatforms...) }

// CanPeerAdmin says whether a platform's BGP neighbors are shut down from the pages.
func CanPeerAdmin(platform string) bool { return inList(peerAdminPlatforms, platform) }

// peerSettle is how long a shut down neighbor is given to leave the established state before it is read again.
var peerSettle = 3 * time.Second

var peerVRFRE = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_.:-]{0,63}$`)

func defaultVRF(v string) bool { return v == "" || strings.EqualFold(v, "default") }

// check validates the reference and returns the address as the device lists it (normalised) and the VRF.
func (r PeerRef) check() (netip.Addr, string, error) {
	a, err := netip.ParseAddr(strings.TrimSpace(r.Address))
	if err != nil {
		return a, "", fmt.Errorf("%q is not an address", r.Address)
	}
	v := strings.TrimSpace(r.VRF)
	if !defaultVRF(v) && !peerVRFRE.MatchString(v) {
		return a, "", fmt.Errorf("%q is not a VRF name", r.VRF)
	}
	if defaultVRF(v) {
		v = ""
	}
	return a.Unmap(), v, nil
}

// runPeerAdmin finds the neighbor on the device, does nothing when it already is as asked, otherwise calls send with the
// neighbor as the device lists it, and reads the list again: a device that has not yet reported the new state gets a note, not an
// error (a session takes a moment to go down).
func runPeerAdmin(ctx context.Context, l PeerLister, ref PeerRef, down bool, send func(p Peer) (string, error)) (PeerAdminResult, error) {
	return runPeerAdminOpt(ctx, l, ref, down, false, send)
}

// runPeerAdminOpt is runPeerAdmin; always sends even when the list says the neighbor already is as asked (for a platform whose list
// cannot be trusted to say that a neighbor is switched off: a request that changes nothing is harmless).
func runPeerAdminOpt(ctx context.Context, l PeerLister, ref PeerRef, down, always bool, send func(p Peer) (string, error)) (PeerAdminResult, error) {
	res := PeerAdminResult{After: down}
	addr, vrf, err := ref.check()
	if err != nil {
		return res, err
	}
	find := func() (Peer, bool, error) {
		rep, err := l.RoutingPeers(ctx)
		if err != nil {
			return Peer{}, false, err
		}
		for _, p := range rep.Peers {
			pv := p.VRF
			if defaultVRF(pv) {
				pv = ""
			}
			if p.Protocol != "bgp" || pv != vrf {
				continue
			}
			if pa, err := netip.ParseAddr(p.Address); err == nil && pa.Unmap() == addr {
				return p, true, nil
			}
		}
		return Peer{}, false, nil
	}
	p, ok, err := find()
	if err != nil {
		return res, fmt.Errorf("reading the neighbors: %w", err)
	}
	if !ok {
		return res, fmt.Errorf("the device lists no BGP neighbor %s%s", addr, vrfWord(vrf))
	}
	res.Before = p.AdminDown
	if p.AdminDown == down && !always {
		res.Unchanged = true
		return res, nil
	}
	note, err := send(p)
	if err != nil {
		return res, err
	}
	res.Note = note
	if down {
		// a session that is shut down goes at once: the device is asked again after a moment, and one that is still established did
		// not take the change (the request was accepted and did nothing)
		select {
		case <-time.After(peerSettle):
		case <-ctx.Done():
			return res, ctx.Err()
		}
	}
	if q, ok, err := find(); err == nil && ok {
		if down && q.Up && !q.AdminDown {
			return res, fmt.Errorf("the request was accepted, but the session with %s is still established %d seconds later: the device did not shut it down", addr, int(peerSettle/time.Second))
		}
		if q.AdminDown != down {
			res.Note = strings.TrimSpace(res.Note + " The device does not list it as " + map[bool]string{true: "shut down", false: "up"}[down] + " yet.")
		}
	}
	return res, nil
}

func vrfWord(v string) string {
	if v == "" {
		return ""
	}
	return " in VRF " + v
}

func asText(as int64) (string, error) {
	if as <= 0 {
		return "", errors.New("the device does not say which AS this neighbor is configured under")
	}
	return strconv.FormatInt(as, 10), nil
}

// ---- Arista EOS: router bgp AS [/ vrf V] / neighbor A shutdown ----

func eosPeerLines(as, vrf, addr string, down bool) []string {
	l := []string{"router bgp " + as}
	if vrf != "" {
		l = append(l, "vrf "+vrf)
	}
	if down {
		return append(l, "neighbor "+addr+" shutdown")
	}
	return append(l, "no neighbor "+addr+" shutdown")
}

func (e *eos) SetPeerAdmin(ctx context.Context, ref PeerRef, down bool) (PeerAdminResult, error) {
	return runPeerAdmin(ctx, e, ref, down, func(p Peer) (string, error) {
		as, err := asText(p.LocalAS)
		if err != nil {
			return "", err
		}
		r, err := e.RawChange(ctx, Raw{Lines: eosPeerLines(as, eosVRF(p.VRF), p.Address, down)}, false)
		return r.Note, err
	})
}

// ---- Cisco NX-OS: router bgp AS / vrf V / neighbor A / shutdown ----

func nxosPeerLines(as, vrf, addr string, down bool) []string {
	l := []string{"router bgp " + as}
	if vrf != "" {
		l = append(l, "vrf "+vrf)
	}
	l = append(l, "neighbor "+addr)
	if down {
		return append(l, "shutdown")
	}
	return append(l, "no shutdown")
}

func (x *nxos) SetPeerAdmin(ctx context.Context, ref PeerRef, down bool) (PeerAdminResult, error) {
	return runPeerAdmin(ctx, x, ref, down, func(p Peer) (string, error) {
		as, err := asText(p.LocalAS)
		if err != nil {
			return "", err
		}
		v := p.VRF
		if defaultVRF(v) {
			v = ""
		}
		r, err := x.RawChange(ctx, Raw{Lines: nxosPeerLines(as, v, p.Address, down)}, false)
		return r.Note, err
	})
}

// ---- FRR on Linux: vtysh, as root ----

func frrPeerLine(as, vrf, addr string, down bool) string {
	r := "router bgp " + as
	if vrf != "" {
		r += " vrf " + vrf
	}
	n := "neighbor " + addr + " shutdown"
	if !down {
		n = "no " + n
	}
	return "vtysh -c 'configure terminal' -c '" + r + "' -c '" + n + "'"
}

func (l *linux) SetPeerAdmin(ctx context.Context, ref PeerRef, down bool) (PeerAdminResult, error) {
	return runPeerAdmin(ctx, l, ref, down, func(p Peer) (string, error) {
		as, err := asText(p.LocalAS)
		if err != nil {
			return "", err
		}
		v := p.VRF
		if defaultVRF(v) {
			v = ""
		}
		_, err = l.RawChange(ctx, Raw{Lines: []string{frrPeerLine(as, v, p.Address, down)}}, false)
		return "FRR keeps this in its running configuration: it is gone after a restart unless the configuration is saved on the host.", err
	})
}

// ---- Cisco IOS-XE: RESTCONF, neighbor/shutdown of router bgp AS (default VRF) ----
// The BGP nodes belong to the Cisco-IOS-XE-bgp model, so the body is named Cisco-IOS-XE-bgp:neighbor and the path says so too (a body
// named Cisco-IOS-XE-native:neighbor was answered HTTP 400 malformed-message by a Catalyst).

func (x *iosxe) localAS(ctx context.Context) (string, error) {
	v, err := x.get(ctx, "Cisco-IOS-XE-native:native/router/bgp")
	if err != nil {
		return "", err
	}
	var as []string
	for _, r := range rows(v) {
		if id := str(r["id"]); id != "" {
			as = append(as, id)
		}
	}
	if len(as) != 1 {
		return "", errors.New("the switch does not have exactly one BGP process: the one to change cannot be told")
	}
	return as[0], nil
}

func (x *iosxe) SetPeerAdmin(ctx context.Context, ref PeerRef, down bool) (PeerAdminResult, error) {
	return runPeerAdminOpt(ctx, x, ref, down, true, func(p Peer) (string, error) {
		if !defaultVRF(p.VRF) {
			return "", errors.New("a neighbor in a VRF is not changed on IOS-XE from here")
		}
		as, err := x.localAS(ctx)
		if err != nil {
			return "", err
		}
		base := "/restconf/data/Cisco-IOS-XE-native:native/router/Cisco-IOS-XE-bgp:bgp=" + url.PathEscape(as) + "/neighbor=" + url.PathEscape(p.Address)
		if !down {
			// removing the leaf: a switch that holds none answers 404, which is the state asked for
			_, err := x.RawChange(ctx, Raw{Method: http.MethodDelete, Path: base + "/shutdown"}, false)
			if se := (*statusError)(nil); err != nil && errors.As(err, &se) && se.Code == http.StatusNotFound {
				err = nil
			}
			return "", err
		}
		// the model gives shutdown as an empty leaf ([null]) or, on some releases, as a container ({}): the second is tried when the
		// switch refuses the first as malformed
		var last error
		for _, v := range []string{"[null]", "{}"} {
			body := `{"Cisco-IOS-XE-bgp:neighbor":[{"id":` + strconv.Quote(p.Address) + `,"shutdown":` + v + `}]}`
			_, err := x.RawChange(ctx, Raw{Method: http.MethodPatch, Path: base, Body: body}, false)
			if err == nil {
				return "", nil
			}
			last = err
			if se := (*statusError)(nil); !errors.As(err, &se) || se.Code != http.StatusBadRequest {
				break
			}
		}
		return "", last
	})
}

// ---- Aruba AOS-CX: PATCH of the neighbor's shutdown ----

func (a *aoscx) SetPeerAdmin(ctx context.Context, ref PeerRef, down bool) (PeerAdminResult, error) {
	return runPeerAdmin(ctx, a, ref, down, func(p Peer) (string, error) {
		vrf := p.VRF
		if vrf == "" {
			vrf = "default"
		}
		if !peerVRFRE.MatchString(vrf) {
			return "", fmt.Errorf("%q is not a VRF name", vrf)
		}
		if err := a.login(ctx); err != nil {
			return "", err
		}
		rpath := a.path("/system/vrfs/" + cxEsc(vrf) + "/bgp_routers")
		v, err := a.get(ctx, rpath)
		if err != nil {
			return "", fmt.Errorf("reading the BGP routers of VRF %s: %w", vrf, err)
		}
		m, _ := v.(map[string]any)
		if len(m) != 1 {
			return "", errors.New("the switch does not have exactly one BGP router in this VRF: the one to change cannot be told")
		}
		var asn string
		for k := range m {
			asn = k
		}
		if _, err := strconv.ParseUint(asn, 10, 32); err != nil {
			return "", errors.New("the BGP router of this VRF has no AS number the change can use")
		}
		body := `{"shutdown":` + strconv.FormatBool(down) + `}`
		_, err = a.RawChange(ctx, Raw{Method: http.MethodPatch, Path: rpath + "/" + asn + "/bgp_neighbors/" + cxEsc(p.Address), Body: body}, false)
		return "", err
	})
}

// ---- Fortinet FortiOS: cmdb router/bgp/neighbor/ADDR, shutdown enable|disable ----

func (f *fortios) SetPeerAdmin(ctx context.Context, ref PeerRef, down bool) (PeerAdminResult, error) {
	return runPeerAdmin(ctx, f, ref, down, func(p Peer) (string, error) {
		v := "disable"
		if down {
			v = "enable"
		}
		// The neighbor is addressed by the key the device itself lists, spelled out with every colon escaped.
		a, err := f.get(ctx, "/api/v2/cmdb/router/bgp/neighbor")
		if err != nil {
			return "", err
		}
		key, ok := fortiNeighborKey(a.Results, p.Address)
		if !ok {
			return "", fmt.Errorf("%s is not a neighbor of its own in the FortiGate's BGP configuration (a neighbor range or group may hold it)", p.Address)
		}
		_, err = f.RawChange(ctx, Raw{Method: http.MethodPut, Path: "/api/v2/cmdb/router/bgp/neighbor/" + fortiKeyEsc(key), Body: `{"shutdown":"` + v + `"}`}, false)
		return "", err
	})
}

// fortiNeighborKey finds the configured neighbor whose address is addr, as the device spells it.
func fortiNeighborKey(results any, addr string) (string, bool) {
	rows, _ := results.([]any)
	for _, r := range rows {
		m, _ := r.(map[string]any)
		if ip, _ := m["ip"].(string); ip != "" && normAddr(ip) == normAddr(addr) {
			return ip, true
		}
	}
	return "", false
}

// fortiKeyEsc escapes a table key for the URL path; IPv6 colons are escaped as well.
func fortiKeyEsc(k string) string {
	return strings.ReplaceAll(url.PathEscape(k), ":", "%3A")
}

// ---- Juniper Junos: deactivate / activate the neighbor's statement ----

// junNbr is one BGP neighbor of the committed configuration.
type junNbr struct {
	Instance string // "" for the main routing instance
	Group    string
	Addr     string
	Inactive bool
}

func junInactive(m map[string]any) bool {
	for _, k := range []string{"attributes", "@"} {
		if a, ok := m[k].(map[string]any); ok && jstr(a["inactive"]) != "" {
			return true
		}
	}
	return false
}

// junBGPConfig lists the neighbors of protocols bgp and of every routing instance's protocols bgp, from the reply to
// get-configuration (the REST API's JSON of the XML).
func junBGPConfig(v any) []junNbr {
	var out []junNbr
	bgp := func(inst string, prot map[string]any) {
		for _, b := range jrows(prot, "bgp") {
			for _, g := range jrows(b, "group") {
				gi := junInactive(g)
				for _, n := range jrows(g, "neighbor") {
					out = append(out, junNbr{Instance: inst, Group: jv(g, "name"), Addr: hostOnly(jv(n, "name")), Inactive: gi || junInactive(n)})
				}
			}
		}
	}
	for _, c := range jrows(jtop(v), "configuration") {
		for _, p := range jrows(c, "protocols") {
			bgp("", p)
		}
		for _, ri := range jrows(c, "routing-instances") {
			for _, in := range jrows(ri, "instance") {
				for _, p := range jrows(in, "protocols") {
					bgp(jv(in, "name"), p)
				}
			}
		}
	}
	return out
}

func (j *junos) bgpConfig(ctx context.Context) ([]junNbr, error) {
	v, err := j.post(ctx, `<get-configuration database="committed"><configuration><protocols><bgp/></configuration><configuration><routing-instances/></configuration></get-configuration>`)
	if err != nil {
		return nil, err
	}
	return junBGPConfig(v), nil
}

var junNameRE = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_.:/-]{0,63}$`)

// junPeerLine is the statement to deactivate or activate; the names come from the device's configuration and are checked again.
func junPeerLine(n junNbr, down bool) (string, error) {
	if !junNameRE.MatchString(n.Group) || (n.Instance != "" && !junNameRE.MatchString(n.Instance)) {
		return "", errors.New("the group or routing instance has a name this change does not send")
	}
	addr, err := netip.ParseAddr(n.Addr)
	if err != nil {
		return "", fmt.Errorf("%q is not an address", n.Addr)
	}
	verb := "activate"
	if down {
		verb = "deactivate"
	}
	base := "protocols bgp group " + n.Group + " neighbor " + addr.String()
	if n.Instance != "" {
		base = "routing-instances " + n.Instance + " " + base
	}
	return verb + " " + base, nil
}

func (j *junos) SetPeerAdmin(ctx context.Context, ref PeerRef, down bool) (PeerAdminResult, error) {
	return runPeerAdmin(ctx, j, ref, down, func(p Peer) (string, error) {
		cfg, err := j.bgpConfig(ctx)
		if err != nil {
			return "", fmt.Errorf("reading the BGP configuration: %w", err)
		}
		var hit []junNbr
		for _, n := range cfg {
			if a, err := netip.ParseAddr(n.Addr); err == nil && a.Unmap().String() == normAddr(p.Address) && n.Instance == junInstance(p.VRF) {
				hit = append(hit, n)
			}
		}
		if len(hit) != 1 {
			return "", fmt.Errorf("the configuration holds %d neighbor statements for %s: the one to change cannot be told", len(hit), p.Address)
		}
		line, err := junPeerLine(hit[0], down)
		if err != nil {
			return "", err
		}
		r, err := j.RawChange(ctx, Raw{Lines: []string{line}}, false)
		return r.Note, err
	})
}

func junInstance(v string) string {
	if defaultVRF(v) || v == "master" {
		return ""
	}
	return v
}
