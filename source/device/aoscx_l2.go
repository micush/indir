package device

import (
	"context"
	"sort"
	"strconv"
	"strings"
)

// The layer-2 tables of an ArubaOS-CX switch, over REST: the VLANs (as VLANs reads them), each VLAN's MAC table
// (/system/vlans/<id>/macs) and each VRF's neighbor table (/system/vrfs/<vrf>/neighbors, IPv4 ARP and IPv6 ND).
//
// Not tried against a real switch: the key names (mac_addr, port, from; ip_address, mac, port, state) follow Aruba's REST
// reference.  A table the switch will not give is named in Unavailable, not an error, and the other tables still show.

const cxMaxMACVLANs = 256 // VLANs whose MAC table is asked for, one request each

func (a *aoscx) L2(ctx context.Context) (L2, error) {
	out := L2{Unavailable: map[string]string{}}
	vl, err := a.VLANs(ctx)
	if err != nil {
		if !isDeviceRefusal(err) {
			return L2{}, err
		}
		out.Unavailable["vlan"] = unavailableWhy(err)
	}
	out.VLANs = vl

	asked, failed := 0, 0
	var lastErr error
	for _, v := range vl {
		if asked >= cxMaxMACVLANs || ctx.Err() != nil {
			break
		}
		if strings.EqualFold(v.Status, "down") { // no port of it is up: it has no addresses, and each VLAN is a request to the switch
			continue
		}
		asked++
		r, err := a.get(ctx, "/system/vlans/"+strconv.FormatInt(v.ID, 10)+"/macs?depth=2")
		if err != nil {
			failed++
			lastErr = err
			continue
		}
		for _, m := range cxItems(r) {
			mac := normMAC(firstOf(str(m["mac_addr"]), cxMACKey(str(m["name"]))))
			if mac == "" {
				continue
			}
			st := strings.ToLower(firstOf(str(m["from"]), cxMACFrom(str(m["name"]))))
			switch {
			case st == "dynamic":
				st = "learned"
			case st == "static":
			case st == "":
				st = "learned"
			default:
				st = "other"
			}
			e := MACEntry{MAC: mac, VLAN: int(v.ID), Status: st}
			if p := cxRefs(m["port"]); len(p) > 0 {
				e.Port = p[0]
			}
			out.MACs = append(out.MACs, e)
		}
	}
	if asked > 0 && failed == asked {
		out.Unavailable["mac"] = unavailableWhy(lastErr)
	}

	vrfs, err := a.vrfs(ctx)
	if err != nil {
		if !isDeviceRefusal(err) {
			return L2{}, err
		}
		out.Unavailable["arp"] = unavailableWhy(err)
	}
	askedV, failedV := 0, 0
	for _, vrf := range vrfs {
		askedV++
		r, err := a.get(ctx, "/system/vrfs/"+cxEsc(vrf)+"/neighbors?depth=2")
		if err != nil {
			failedV++
			lastErr = err
			continue
		}
		for _, n := range cxItems(r) {
			ip := firstOf(str(n["ip_address"]), str(n["ip"]))
			mac := normMAC(str(n["mac"]))
			if ip == "" {
				continue
			}
			e := ARPEntry{IP: ip, MAC: mac, State: strings.ToLower(str(n["state"])), Type: "dynamic"}
			if p := cxRefs(n["port"]); len(p) > 0 {
				e.Interface = p[0]
			}
			if s, ok := n["is_static"]; ok && str(s) == "true" {
				e.Type = "static"
			}
			out.ARP = append(out.ARP, e)
		}
	}
	if askedV > 0 && failedV == askedV {
		out.Unavailable["arp"] = unavailableWhy(lastErr)
	}
	sort.SliceStable(out.MACs, func(x, y int) bool {
		if out.MACs[x].VLAN != out.MACs[y].VLAN {
			return out.MACs[x].VLAN < out.MACs[y].VLAN
		}
		return out.MACs[x].MAC < out.MACs[y].MAC
	})
	sort.SliceStable(out.ARP, func(x, y int) bool { return out.ARP[x].IP < out.ARP[y].IP })
	out.MACCount, out.ARPCount = len(out.MACs), len(out.ARP)
	if len(out.Unavailable) == 0 {
		out.Unavailable = nil
	}
	return out, nil
}

// cxMACKey is the address in a MAC entry's key ("dynamic,aa:bb:cc:dd:ee:ff"), when the entry has no mac_addr field.
func cxMACKey(k string) string {
	if i := strings.LastIndex(k, ","); i >= 0 {
		return k[i+1:]
	}
	return ""
}

// cxMACFrom is the origin in a MAC entry's key ("dynamic,..."), when the entry has no from field.
func cxMACFrom(k string) string {
	if i := strings.Index(k, ","); i >= 0 {
		return k[:i]
	}
	return ""
}
