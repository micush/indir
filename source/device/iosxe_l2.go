package device

import (
	"context"
	"sort"
	"strings"
)

// The layer-2 tables of an IOS-XE switch over RESTCONF: the VLANs (as VLANs reads them), the MAC address table
// (Cisco-IOS-XE-matm-oper) and the ARP table (Cisco-IOS-XE-arp-oper).  IPv6 neighbors are not read.
//
// Not tried against a real switch: the answers are searched for the entries by their leaf names (mac and port; address and
// hardware) rather than by their place in the tree, so a model that nests them differently from what is expected still reads.
// A table the switch will not give is named in Unavailable, not an error.

func (x *iosxe) L2(ctx context.Context) (L2, error) {
	out := L2{Unavailable: map[string]string{}}
	vl, err := x.VLANs(ctx)
	if err != nil {
		out.Unavailable["vlan"] = unavailableWhy(err)
	}
	out.VLANs = vl

	if v, err := x.get(ctx, "Cisco-IOS-XE-matm-oper:matm-oper-data"); err != nil {
		out.Unavailable["mac"] = unavailableWhy(err)
	} else if v == nil {
		out.Unavailable["mac"] = "the switch has no MAC table model"
	} else {
		seen := map[string]bool{}
		walkRows(v, "", func(m map[string]any, ctxKey string) {
			mac := macCanon(str(m["mac"]))
			if mac == "" {
				return
			}
			vlan := int(num(firstAny(m["vlan-id"], m["vlan"])))
			if vlan == 0 {
				vlan = vlanFromName(ctxKey)
			}
			k := mac + "/" + str(vlan)
			if seen[k] {
				return
			}
			seen[k] = true
			t := strings.ToLower(firstOf(str(m["mat-addr-type"]), str(m["type"]), str(m["mac-addr-type"])))
			st := "learned"
			switch {
			case strings.Contains(t, "static"):
				st = "static"
			case strings.Contains(t, "self") || strings.Contains(t, "cpu") || strings.Contains(t, "system"):
				st = "self"
			case t != "" && !strings.Contains(t, "dynamic") && !strings.Contains(t, "learn"):
				st = "other"
			}
			out.MACs = append(out.MACs, MACEntry{MAC: mac, VLAN: vlan, Port: firstOf(str(m["port"]), str(m["interface"])), Status: st})
		})
	}

	if v, err := x.get(ctx, "Cisco-IOS-XE-arp-oper:arp-data"); err != nil {
		out.Unavailable["arp"] = unavailableWhy(err)
	} else if v == nil {
		out.Unavailable["arp"] = "the switch has no ARP table model"
	} else {
		walkRows(v, "", func(m map[string]any, _ string) {
			ip, mac := str(m["address"]), macCanon(str(m["hardware"]))
			if ip == "" || mac == "" {
				return
			}
			t := "dynamic"
			if md := strings.ToLower(str(m["mode"])); strings.Contains(md, "static") {
				t = "static"
			} else if strings.Contains(md, "interface") {
				t = "local"
			}
			out.ARP = append(out.ARP, ARPEntry{IP: ip, MAC: mac, Interface: str(m["interface"]), Type: t})
		})
	}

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
	return out, nil
}

// walkRows calls fn for every object in the tree, with the vlan-id-name (or vlan-id) of the nearest enclosing object that has one.
func walkRows(v any, vlan string, fn func(m map[string]any, vlan string)) {
	switch t := v.(type) {
	case map[string]any:
		if s := firstOf(str(t["vlan-id-name"]), str(t["vlan-id"])); s != "" {
			vlan = s
		}
		fn(t, vlan)
		for _, c := range t {
			walkRows(c, vlan, fn)
		}
	case []any:
		for _, c := range t {
			walkRows(c, vlan, fn)
		}
	}
}

// vlanFromName is the VLAN number at the start of a "vlan-id-name" such as "10" or "10 users".
func vlanFromName(s string) int {
	n := 0
	for _, c := range strings.TrimSpace(s) {
		if c < '0' || c > '9' {
			break
		}
		n = n*10 + int(c-'0')
	}
	return n
}

// macCanon is a MAC address in any common form (0011.2233.4455, 00-11-22-33-44-55, 00:11:22:33:44:55) as aa:bb:cc:dd:ee:ff, or "".
func macCanon(s string) string {
	h := strings.ToLower(strings.NewReplacer(":", "", "-", "", ".", "").Replace(strings.TrimSpace(s)))
	if len(h) != 12 {
		return ""
	}
	for _, c := range h {
		if !(c >= '0' && c <= '9' || c >= 'a' && c <= 'f') {
			return ""
		}
	}
	var b strings.Builder
	for i := 0; i < 12; i += 2 {
		if i > 0 {
			b.WriteByte(':')
		}
		b.WriteString(h[i : i+2])
	}
	return b.String()
}
