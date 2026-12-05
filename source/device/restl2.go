package device

import (
	"context"
	"net/url"
	"sort"
	"strings"
)

// The layer-2 tables of the drivers that read over an API: NX-OS (NX-API), EOS (eAPI), Junos (REST), FortiOS, PAN-OS and BIG-IP.
// IOS-XE and ArubaOS-CX have their own files.
//
// Not tried against a real device: the key names follow each vendor's documentation, the entries are found by their leaf names
// wherever the answer nests them, and what each reader does with an answer is tested on the shapes written from the documentation.
// A table a device will not give is named in Unavailable and the others still show.  The ARP tables hold what the device has
// in its neighbor cache; the MAC table is the bridge table, which a router or firewall in routed mode does not have.

// l2Done sorts the tables, counts them and drops an empty Unavailable.
func l2Done(out *L2) {
	sort.SliceStable(out.MACs, func(a, b int) bool {
		if out.MACs[a].VLAN != out.MACs[b].VLAN {
			return out.MACs[a].VLAN < out.MACs[b].VLAN
		}
		return out.MACs[a].MAC < out.MACs[b].MAC
	})
	sort.SliceStable(out.ARP, func(a, b int) bool { return out.ARP[a].IP < out.ARP[b].IP })
	out.MACCount, out.ARPCount = len(out.MACs), len(out.ARP)
	if len(out.Unavailable) == 0 {
		out.Unavailable = nil
	}
}

func l2Status(t string) string {
	t = strings.ToLower(t)
	switch {
	case t == "" || strings.Contains(t, "dynamic") || strings.Contains(t, "learn"):
		return "learned"
	case strings.Contains(t, "static"):
		return "static"
	case strings.Contains(t, "self") || strings.Contains(t, "cpu") || strings.Contains(t, "system") || strings.Contains(t, "router"):
		return "self"
	}
	return "other"
}

// trailingNum is the number a name ends in ("vlan-100" -> 100), or 0.
func trailingNum(s string) int {
	i := len(s)
	for i > 0 && s[i-1] >= '0' && s[i-1] <= '9' {
		i--
	}
	return vlanFromName(s[i:])
}

// ---- NX-OS ----

func nxL2MACs(v any) []MACEntry {
	var out []MACEntry
	walkRows(v, "", func(m map[string]any, _ string) {
		if mac := macCanon(str(m["disp_mac_addr"])); mac != "" {
			st := "learned"
			if s := strings.ToLower(str(m["disp_is_static"])); s == "enabled" || s == "true" || s == "yes" {
				st = "static"
			}
			out = append(out, MACEntry{MAC: mac, VLAN: int(num(m["disp_vlan"])), Port: nxIfName(str(m["disp_port"])), Status: st})
		}
	})
	return out
}

func nxL2ARP(v any) []ARPEntry {
	var out []ARPEntry
	walkRows(v, "", func(m map[string]any, _ string) {
		ip, mac := firstOf(str(m["ip-addr-out"]), str(m["ipv6-addr"])), macCanon(firstOf(str(m["mac"]), str(m["mac-addr"])))
		if ip != "" && mac != "" {
			out = append(out, ARPEntry{IP: ip, MAC: mac, Interface: nxIfName(firstOf(str(m["intf-out"]), str(m["intf"]))), Type: "dynamic", State: strings.ToLower(str(m["state"]))})
		}
	})
	return out
}

func (x *nxos) L2(ctx context.Context) (L2, error) {
	out := L2{Unavailable: map[string]string{}}
	if vl, err := x.VLANs(ctx); err != nil {
		out.Unavailable["vlan"] = unavailableWhy(err)
	} else {
		out.VLANs = vl
	}
	if v, err := x.get(ctx, "show mac address-table"); err != nil {
		out.Unavailable["mac"] = unavailableWhy(err)
	} else {
		out.MACs = nxL2MACs(v)
	}
	if v, err := x.get(ctx, "show ip arp vrf all"); err != nil {
		out.Unavailable["arp"] = unavailableWhy(err)
	} else {
		out.ARP = nxL2ARP(v)
	}
	if v, err := x.get(ctx, "show ipv6 neighbor vrf all"); err == nil { // a switch without IPv6 refuses it: not an error
		out.ARP = append(out.ARP, nxL2ARP(v)...)
	}
	l2Done(&out)
	return out, nil
}

// ---- EOS ----

func eosL2MACs(v any) []MACEntry {
	var out []MACEntry
	walkRows(v, "", func(m map[string]any, _ string) {
		if mac := macCanon(str(m["macAddress"])); mac != "" {
			out = append(out, MACEntry{MAC: mac, VLAN: int(num(m["vlanId"])), Port: str(m["interface"]), Status: l2Status(str(m["entryType"]))})
		}
	})
	return out
}

func eosL2ARP(v any) []ARPEntry {
	var out []ARPEntry
	walkRows(v, "", func(m map[string]any, _ string) {
		ip, mac := str(m["address"]), macCanon(str(m["hwAddress"]))
		if ip != "" && mac != "" {
			t := "dynamic"
			if strings.Contains(strings.ToLower(str(m["state"])), "static") {
				t = "static"
			}
			out = append(out, ARPEntry{IP: ip, MAC: mac, Interface: str(m["interface"]), Type: t, State: strings.ToLower(str(m["state"]))})
		}
	})
	return out
}

func (e *eos) L2(ctx context.Context) (L2, error) {
	out := L2{Unavailable: map[string]string{}}
	if vl, err := e.VLANs(ctx); err != nil {
		out.Unavailable["vlan"] = unavailableWhy(err)
	} else {
		out.VLANs = vl
	}
	if v, err := e.get(ctx, "show mac address-table"); err != nil {
		out.Unavailable["mac"] = unavailableWhy(err)
	} else {
		out.MACs = eosL2MACs(v)
	}
	if v, err := e.get(ctx, "show ip arp vrf all"); err != nil {
		out.Unavailable["arp"] = unavailableWhy(err)
	} else {
		out.ARP = eosL2ARP(v)
	}
	if v, err := e.get(ctx, "show ipv6 neighbors vrf all"); err == nil {
		out.ARP = append(out.ARP, eosL2ARP(v)...)
	}
	l2Done(&out)
	return out, nil
}

// ---- Junos ----

// junWalk calls fn for every object below v (Junos wraps each value as [{"data": ...}], jv reads that).
func junWalk(v any, fn func(m map[string]any)) {
	switch t := v.(type) {
	case map[string]any:
		fn(t)
		for _, c := range t {
			junWalk(c, fn)
		}
	case []any:
		for _, c := range t {
			junWalk(c, fn)
		}
	}
}

func junL2MACs(v any) []MACEntry {
	var out []MACEntry
	junWalk(v, func(m map[string]any) {
		if mac := macCanon(jv(m, "mac-address")); mac != "" {
			port := firstOf(jv(m, "mac-interface"), jv(m, "mac-interfaces-list"), jv(m, "mac-interfaces"))
			out = append(out, MACEntry{MAC: mac, VLAN: trailingNum(firstOf(jv(m, "mac-vlan"), jv(m, "mac-vlan-name"))), Port: port, Status: l2Status(jv(m, "mac-type"))})
		}
	})
	return out
}

func junL2ARP(v any) []ARPEntry {
	var out []ARPEntry
	junWalk(v, func(m map[string]any) {
		ip, mac := firstOf(jv(m, "ip-address"), jv(m, "nd-neighbor-address")), macCanon(firstOf(jv(m, "mac-address"), jv(m, "nd-lladdr")))
		if ip != "" && mac != "" {
			out = append(out, ARPEntry{IP: ip, MAC: mac, Interface: firstOf(jv(m, "interface-name"), jv(m, "nd-interface-name")), Type: "dynamic", State: strings.ToLower(jv(m, "nd-state"))})
		}
	})
	return out
}

func (j *junos) L2(ctx context.Context) (L2, error) {
	out := L2{Unavailable: map[string]string{}}
	if v, err := j.get(ctx, "get-ethernet-switching-table-information", nil); err != nil {
		out.Unavailable["mac"] = unavailableWhy(err)
	} else {
		out.MACs = junL2MACs(v)
	}
	if v, err := j.get(ctx, "get-arp-table-information", url.Values{"no-resolve": {""}}); err != nil {
		out.Unavailable["arp"] = unavailableWhy(err)
	} else {
		out.ARP = junL2ARP(v)
	}
	if v, err := j.get(ctx, "get-ipv6-nd-information", url.Values{"no-resolve": {""}}); err == nil {
		out.ARP = append(out.ARP, junL2ARP(v)...)
	}
	out.Unavailable["vlan"] = "the VLAN list is not read from Junos"
	l2Done(&out)
	return out, nil
}

// ---- FortiOS ----

func fortiL2ARP(res any) []ARPEntry {
	var out []ARPEntry
	for _, r := range rows(res) {
		if ip, mac := str(r["ip"]), macCanon(str(r["mac"])); ip != "" && mac != "" {
			out = append(out, ARPEntry{IP: ip, MAC: mac, Interface: str(r["interface"]), Type: "dynamic"})
		}
	}
	return out
}

func (f *fortios) L2(ctx context.Context) (L2, error) {
	out := L2{Unavailable: map[string]string{"mac": "a FortiGate in routed mode has no bridge table to read"}}
	if vl, err := f.VLANs(ctx); err != nil {
		out.Unavailable["vlan"] = unavailableWhy(err)
	} else {
		out.VLANs = vl
	}
	var last error
	got := false
	err := f.eachVDOM(ctx, func(g *fortios, vd string, first bool) error {
		for _, p := range []string{"/api/v2/monitor/network/arp", "/api/v2/monitor/system/arp"} {
			a, err := g.get(ctx, p)
			if err != nil {
				last = err
				continue
			}
			got = true
			out.ARP = append(out.ARP, fortiL2ARP(a.Results)...)
			break
		}
		return nil
	})
	if err != nil && !got {
		last = err
	}
	if !got {
		out.Unavailable["arp"] = unavailableWhy(last)
	}
	l2Done(&out)
	return out, nil
}

// ---- PAN-OS ----

func panL2ARP(v any) []ARPEntry {
	var out []ARPEntry
	walkRows(v, "", func(m map[string]any, _ string) {
		if ip, mac := str(m["ip"]), macCanon(str(m["mac"])); ip != "" && mac != "" {
			t := "dynamic"
			if strings.EqualFold(str(m["status"]), "s") {
				t = "static"
			}
			out = append(out, ARPEntry{IP: ip, MAC: mac, Interface: str(m["interface"]), Type: t})
		}
	})
	return out
}

func panL2MACs(v any) []MACEntry {
	var out []MACEntry
	walkRows(v, "", func(m map[string]any, _ string) {
		if mac := macCanon(str(m["mac"])); mac != "" && str(m["ip"]) == "" {
			out = append(out, MACEntry{MAC: mac, VLAN: trailingNum(str(m["vlan"])), Port: str(m["interface"]), Status: "learned"})
		}
	})
	return out
}

func (p *panos) L2(ctx context.Context) (L2, error) {
	out := L2{Unavailable: map[string]string{}}
	if vl, err := p.VLANs(ctx); err != nil {
		out.Unavailable["vlan"] = unavailableWhy(err)
	} else {
		out.VLANs = vl
	}
	if v, err := p.get(ctx, "<show><mac>all</mac></show>"); err != nil {
		out.Unavailable["mac"] = "the firewall has no MAC table (it is read only for interfaces in layer 2 mode): " + unavailableWhy(err)
	} else {
		out.MACs = panL2MACs(v)
	}
	if v, err := p.get(ctx, "<show><arp><entry name='all'/></arp></show>"); err != nil {
		out.Unavailable["arp"] = unavailableWhy(err)
	} else {
		out.ARP = panL2ARP(v)
	}
	l2Done(&out)
	return out, nil
}

// ---- BIG-IP ----

func bigipL2ARP(items []map[string]any) []ARPEntry {
	var out []ARPEntry
	for _, r := range items {
		if ip, mac := firstOf(str(r["ipAddress"]), str(r["name"])), macCanon(str(r["macAddress"])); ip != "" && mac != "" {
			out = append(out, ARPEntry{IP: ip, MAC: mac, Interface: base(str(r["vlan"])), Type: "dynamic", State: strings.ToLower(str(r["status"]))})
		}
	}
	return out
}

func bigipL2MACs(items []map[string]any, vlanIDs map[string]int) []MACEntry {
	var out []MACEntry
	for _, it := range items {
		name := base(str(it["name"]))
		walkRows(it, "", func(m map[string]any, _ string) {
			if mac := macCanon(str(m["macAddress"])); mac != "" {
				out = append(out, MACEntry{MAC: mac, VLAN: vlanIDs[name], Port: firstOf(str(m["interfaceName"]), str(m["interface"]), str(m["trunkName"])), Status: l2Status(str(m["type"]))})
			}
		})
	}
	return out
}

func (b *bigip) L2(ctx context.Context) (L2, error) {
	out := L2{Unavailable: map[string]string{}}
	ids := map[string]int{}
	if vl, err := b.VLANs(ctx); err != nil {
		out.Unavailable["vlan"] = unavailableWhy(err)
	} else {
		out.VLANs = vl
		for _, v := range vl {
			ids[v.Name] = int(v.ID)
		}
	}
	if it, err := b.items(ctx, "/mgmt/tm/net/fdb/vlan?expandSubcollections=true"); err != nil {
		out.Unavailable["mac"] = unavailableWhy(err)
	} else {
		out.MACs = bigipL2MACs(it, ids)
	}
	if it, err := b.items(ctx, "/mgmt/tm/net/arp"); err != nil {
		out.Unavailable["arp"] = unavailableWhy(err)
	} else {
		out.ARP = bigipL2ARP(it)
	}
	if it, err := b.items(ctx, "/mgmt/tm/net/ndp"); err == nil {
		out.ARP = append(out.ARP, bigipL2ARP(it)...)
	}
	l2Done(&out)
	return out, nil
}
