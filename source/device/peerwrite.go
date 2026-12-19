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
)

// Shutdown and no shutdown of one BGP neighbor (right-click a neighbor ▸ Shutdown / No shutdown).  A neighbor is named by its
// address and its VRF, and is found in what the device itself lists (RoutingPeers) before anything is sent: the text of the
// request is never put into a command as it came.  The change goes through the platform's own RawChange, so the safety it has
// (EOS's confirmed session, NX-OS's checkpoint, the read before a REST change and the put-back of a failed one) applies.
//
// Not offered: Junos (a deactivated neighbor leaves the device's own list, so it could not be brought back from here) and PAN-OS
// (the peer sits under a virtual router and a peer group, and the change needs a commit).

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

var peerAdminPlatforms = []string{"aoscx", "eos", "fortios", "iosxe", "linux", "nxos"}

// PeerAdminPlatforms lists the platforms a BGP neighbor is shut down on from the pages.
func PeerAdminPlatforms() []string { return append([]string(nil), peerAdminPlatforms...) }

// CanPeerAdmin says whether a platform's BGP neighbors are shut down from the pages.
func CanPeerAdmin(platform string) bool { return inList(peerAdminPlatforms, platform) }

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
	if p.AdminDown == down {
		res.Unchanged = true
		return res, nil
	}
	note, err := send(p)
	if err != nil {
		return res, err
	}
	res.Note = note
	if q, ok, err := find(); err == nil && ok && q.AdminDown != down {
		res.Note = strings.TrimSpace(res.Note + " The device does not list it as " + map[bool]string{true: "shut down", false: "up"}[down] + " yet.")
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
	return runPeerAdmin(ctx, x, ref, down, func(p Peer) (string, error) {
		if !defaultVRF(p.VRF) {
			return "", errors.New("a neighbor in a VRF is not changed on IOS-XE from here")
		}
		as, err := x.localAS(ctx)
		if err != nil {
			return "", err
		}
		base := "/restconf/data/Cisco-IOS-XE-native:native/router/bgp=" + url.PathEscape(as) + "/neighbor=" + url.PathEscape(p.Address)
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
			body := `{"Cisco-IOS-XE-native:neighbor":[{"id":` + strconv.Quote(p.Address) + `,"shutdown":` + v + `}]}`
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
		_, err := f.RawChange(ctx, Raw{Method: http.MethodPut, Path: "/api/v2/cmdb/router/bgp/neighbor/" + url.PathEscape(p.Address), Body: `{"shutdown":"` + v + `"}`}, false)
		return "", err
	})
}
