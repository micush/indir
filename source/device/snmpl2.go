package device

import (
	"context"
	"net/netip"
	"sort"
	"strconv"
	"strings"
)

// The layer-2 tables of a device: which MAC address sits behind which port (the bridge forwarding table), which IP address has
// which MAC address (ARP and IPv6 neighbor discovery), and the VLANs with the ports that have them as their native VLAN.
//
// Read over SNMP from the standard MIBs: Q-BRIDGE-MIB's dot1qTpFdbTable (a MAC address per VLAN) or, when the device has only the
// older BRIDGE-MIB, dot1dTpFdbTable; IP-MIB's ipNetToPhysicalTable (IPv4 and IPv6) or the older ipNetToMediaTable; and the VLAN
// names of Q-BRIDGE-MIB (or Cisco's VTP MIB).  A table the agent does not have is not an error: it is named in Unavailable.
//
// Not tried against a real device: the OIDs follow the MIB definitions and the tests talk to an agent written from them.  Cisco
// switches keep a table for each VLAN in BRIDGE-MIB behind "community@vlan" indexing; that is not used here, the Q-BRIDGE table
// is (IOS-XE, NX-OS and most other vendors serve it).

// L2er is a driver that reads the MAC, ARP and VLAN tables.
type L2er interface {
	L2(ctx context.Context) (L2, error)
}

// L2 is the layer-2 state of a device.  MACCount and ARPCount are the sizes of the whole tables (a poller may keep fewer).
type L2 struct {
	MACs        []MACEntry        `json:"macs,omitempty"`
	ARP         []ARPEntry        `json:"arp,omitempty"`
	VLANs       []VLAN            `json:"vlans,omitempty"`
	MACCount    int               `json:"mac_count,omitempty"`
	ARPCount    int               `json:"arp_count,omitempty"`
	Unavailable map[string]string `json:"unavailable,omitempty"`
}

// MACEntry is one row of the bridge forwarding table.  Status is learned, static, self (the device's own address) or other.
type MACEntry struct {
	MAC    string `json:"mac"`
	VLAN   int    `json:"vlan,omitempty"`
	Port   string `json:"port,omitempty"`
	Status string `json:"status,omitempty"`
}

// ARPEntry is one IP-to-MAC binding.  State is the neighbor's state where the device has one (reachable, stale, ...).
type ARPEntry struct {
	IP        string `json:"ip"`
	MAC       string `json:"mac"`
	Interface string `json:"interface,omitempty"`
	Type      string `json:"type,omitempty"` // dynamic, static, local
	State     string `json:"state,omitempty"`
}

const (
	// BRIDGE-MIB
	oBasePortIf  = "1.3.6.1.2.1.17.1.4.1.2" // dot1dBasePortIfIndex
	oDot1dFdbPrt = "1.3.6.1.2.1.17.4.3.1.2" // dot1dTpFdbPort
	oDot1dFdbSt  = "1.3.6.1.2.1.17.4.3.1.3" // dot1dTpFdbStatus
	// Q-BRIDGE-MIB
	oDot1qFdbPrt = "1.3.6.1.2.1.17.7.1.2.2.1.2" // dot1qTpFdbPort
	oDot1qFdbSt  = "1.3.6.1.2.1.17.7.1.2.2.1.3" // dot1qTpFdbStatus
	oDot1qVlName = "1.3.6.1.2.1.17.7.1.4.3.1.1" // dot1qVlanStaticName
	oDot1qPvid   = "1.3.6.1.2.1.17.7.1.4.5.1.1" // dot1qPvid
	oVtpVlName   = "1.3.6.1.4.1.9.9.46.1.3.1.1.4"
	// IP-MIB
	oNtpMAC   = "1.3.6.1.2.1.4.35.1.4" // ipNetToPhysicalPhysAddress
	oNtpType  = "1.3.6.1.2.1.4.35.1.6" // ipNetToPhysicalType
	oNtpState = "1.3.6.1.2.1.4.35.1.7" // ipNetToPhysicalState
	oNtmMAC   = "1.3.6.1.2.1.4.22.1.2" // ipNetToMediaPhysAddress
	oNtmType  = "1.3.6.1.2.1.4.22.1.4" // ipNetToMediaType
)

var (
	fdbStatus = map[int64]string{1: "other", 2: "invalid", 3: "learned", 4: "self", 5: "static"}
	ntpTypes  = map[int64]string{1: "other", 2: "invalid", 3: "dynamic", 4: "static", 5: "local"}
	ntpStates = map[int64]string{1: "reachable", 2: "stale", 3: "delay", 4: "probe", 5: "invalid", 6: "unknown", 7: "incomplete"}
	ntmTypes  = map[int64]string{1: "other", 2: "invalid", 3: "dynamic", 4: "static"}
)

// macOf is six index components as a MAC address (aa:bb:cc:dd:ee:ff), or "" when they are not six bytes.
func macOf(p []string) string {
	if len(p) != 6 {
		return ""
	}
	b := make([]byte, 6)
	for i, s := range p {
		n, err := strconv.Atoi(s)
		if err != nil || n < 0 || n > 255 {
			return ""
		}
		b[i] = byte(n)
	}
	return hexColon(b)
}

// ifLabels names every interface: its ifName, or its ifDescr when the device has no names.
func (i *ios) ifLabels(ctx context.Context) map[string]string {
	out := map[string]string{}
	descr, _ := i.c.column(ctx, oIfDescr)
	for k, v := range descr {
		out[k] = v.Text()
	}
	names, _ := i.c.column(ctx, oIfName)
	for k, v := range names {
		if t := v.Text(); t != "" {
			out[k] = t
		}
	}
	return out
}

// L2 reads the MAC, ARP and VLAN tables.
func (i *ios) L2(ctx context.Context) (L2, error) {
	var out L2
	out.Unavailable = map[string]string{}
	labels := i.ifLabels(ctx)
	ifName := func(idx int64) string {
		k := strconv.FormatInt(idx, 10)
		if n := labels[k]; n != "" {
			return n
		}
		return k
	}
	// the bridge port number is not the ifIndex: dot1dBasePortIfIndex maps one to the other (a device without the table uses the
	// port number as the index)
	basePort, _ := i.c.column(ctx, oBasePortIf)
	portName := func(bp int64) string {
		if bp == 0 {
			return ""
		}
		if v, ok := basePort[strconv.FormatInt(bp, 10)]; ok && v.Int > 0 {
			return ifName(v.Int)
		}
		return ifName(bp)
	}

	// the forwarding table: Q-BRIDGE (per VLAN) first, the older BRIDGE-MIB when that is empty
	q, qerr := i.c.column(ctx, oDot1qFdbPrt)
	if len(q) > 0 {
		st, _ := i.c.column(ctx, oDot1qFdbSt)
		for k, v := range q {
			p := strings.Split(k, ".")
			if len(p) != 7 {
				continue
			}
			vlan, err := strconv.Atoi(p[0])
			mac := macOf(p[1:])
			if err != nil || mac == "" {
				continue
			}
			s := fdbStatus[st[k].Int]
			if s == "invalid" {
				continue
			}
			out.MACs = append(out.MACs, MACEntry{MAC: mac, VLAN: vlan, Port: portName(v.Int), Status: s})
		}
	} else {
		d, derr := i.c.column(ctx, oDot1dFdbPrt)
		if len(d) > 0 {
			st, _ := i.c.column(ctx, oDot1dFdbSt)
			for k, v := range d {
				mac := macOf(strings.Split(k, "."))
				s := fdbStatus[st[k].Int]
				if mac == "" || s == "invalid" {
					continue
				}
				out.MACs = append(out.MACs, MACEntry{MAC: mac, Port: portName(v.Int), Status: s})
			}
		} else {
			err := qerr
			if err == nil {
				err = derr
			}
			out.Unavailable["mac"] = unavailableWhy(err)
		}
	}
	out.MACCount = len(out.MACs)
	sort.Slice(out.MACs, func(a, b int) bool {
		x, y := out.MACs[a], out.MACs[b]
		if x.VLAN != y.VLAN {
			return x.VLAN < y.VLAN
		}
		return x.MAC < y.MAC
	})

	// ARP and neighbor discovery: IP-MIB's table for both address families, the IPv4-only one when that is empty
	phys, perr := i.c.column(ctx, oNtpMAC)
	if len(phys) > 0 {
		typ, _ := i.c.column(ctx, oNtpType)
		sta, _ := i.c.column(ctx, oNtpState)
		for k, v := range phys {
			ifx, ip, ok := ntpIndex(k)
			if !ok || len(v.Bytes) != 6 {
				continue
			}
			if t := ntpTypes[typ[k].Int]; t == "invalid" {
				continue
			}
			out.ARP = append(out.ARP, ARPEntry{IP: ip, MAC: hexColon(v.Bytes), Interface: ifName(ifx), Type: ntpTypes[typ[k].Int], State: ntpStates[sta[k].Int]})
		}
	} else {
		m, merr := i.c.column(ctx, oNtmMAC)
		if len(m) > 0 {
			typ, _ := i.c.column(ctx, oNtmType)
			for k, v := range m {
				p := strings.SplitN(k, ".", 2)
				if len(p) != 2 || len(v.Bytes) != 6 {
					continue
				}
				ifx, err := strconv.ParseInt(p[0], 10, 64)
				a, aerr := netip.ParseAddr(p[1])
				if err != nil || aerr != nil || ntmTypes[typ[k].Int] == "invalid" {
					continue
				}
				out.ARP = append(out.ARP, ARPEntry{IP: a.String(), MAC: hexColon(v.Bytes), Interface: ifName(ifx), Type: ntmTypes[typ[k].Int]})
			}
		} else {
			err := perr
			if err == nil {
				err = merr
			}
			out.Unavailable["arp"] = unavailableWhy(err)
		}
	}
	out.ARPCount = len(out.ARP)
	sort.Slice(out.ARP, func(a, b int) bool {
		x, y := out.ARP[a], out.ARP[b]
		if x.Interface != y.Interface {
			return x.Interface < y.Interface
		}
		ax, ex := netip.ParseAddr(x.IP)
		ay, ey := netip.ParseAddr(y.IP)
		if ex != nil || ey != nil {
			return x.IP < y.IP
		}
		return ax.Less(ay)
	})

	// VLANs: Q-BRIDGE's names, Cisco's VTP names where there are none; the ports are those whose native VLAN it is
	names := map[int]string{}
	vn, _ := i.c.column(ctx, oDot1qVlName)
	for k, v := range vn {
		if id, err := strconv.Atoi(k); err == nil {
			names[id] = v.Text()
		}
	}
	if len(names) == 0 {
		vtp, _ := i.c.column(ctx, oVtpVlName)
		for k, v := range vtp {
			p := strings.Split(k, ".")
			if id, err := strconv.Atoi(p[len(p)-1]); err == nil {
				names[id] = v.Text()
			}
		}
	}
	// A Cisco switch keeps its bridge table once per VLAN, behind the VLAN's context, and answers neither Q-BRIDGE nor the plain
	// BRIDGE-MIB without it: ask each VLAN in its own context.
	if len(out.MACs) == 0 && len(names) > 0 {
		ids := make([]int, 0, len(names))
		for id := range names {
			if id > 0 && id < 4095 && (id < 1002 || id > 1005) { // 1002-1005 are the legacy FDDI and Token Ring VLANs
				ids = append(ids, id)
			}
		}
		sort.Ints(ids)
		if macs := i.vlanMACs(ctx, ids, ifName); len(macs) > 0 {
			sort.Slice(macs, func(a, b int) bool {
				if macs[a].VLAN != macs[b].VLAN {
					return macs[a].VLAN < macs[b].VLAN
				}
				return macs[a].MAC < macs[b].MAC
			})
			out.MACs = macs
			out.MACCount = len(macs)
			delete(out.Unavailable, "mac")
		}
	}
	ports := map[int][]string{}
	pv, _ := i.c.column(ctx, oDot1qPvid)
	for k, v := range pv {
		if bp, err := strconv.ParseInt(k, 10, 64); err == nil && v.Int > 0 {
			ports[int(v.Int)] = append(ports[int(v.Int)], portName(bp))
		}
	}
	ids := map[int]bool{}
	for id := range names {
		ids[id] = true
	}
	for id := range ports {
		ids[id] = true
	}
	for _, m := range out.MACs {
		if m.VLAN > 0 {
			ids[m.VLAN] = true
		}
	}
	for id := range ids {
		v := VLAN{ID: int64(id), Name: names[id], Ports: ports[id]}
		sort.Strings(v.Ports)
		out.VLANs = append(out.VLANs, v)
	}
	sort.Slice(out.VLANs, func(a, b int) bool { return out.VLANs[a].ID < out.VLANs[b].ID })
	if len(out.VLANs) == 0 {
		out.Unavailable["vlan"] = "the device has no VLAN table"
	}

	if len(out.Unavailable) == 0 {
		out.Unavailable = nil
	}
	if len(out.MACs) == 0 && len(out.ARP) == 0 && len(out.VLANs) == 0 {
		if ctx.Err() != nil {
			return out, ctx.Err()
		}
		return out, ErrUnsupported // no such MIBs: the poller does not ask again
	}
	return out, nil
}

// ntpIndex splits the index of an ipNetToPhysicalTable row: ifIndex, address type, address length, address (and a zone for the
// "z" types, which is left out).
func ntpIndex(k string) (int64, string, bool) {
	p := strings.Split(k, ".")
	if len(p) < 4 {
		return 0, "", false
	}
	ifx, err1 := strconv.ParseInt(p[0], 10, 64)
	typ, err2 := strconv.Atoi(p[1])
	n, err3 := strconv.Atoi(p[2])
	if err1 != nil || err2 != nil || err3 != nil || len(p) != 3+n {
		return 0, "", false
	}
	want := 0
	switch typ {
	case 1, 3:
		want = 4
	case 2, 4:
		want = 16
	default:
		return 0, "", false
	}
	if n < want {
		return 0, "", false
	}
	b := make([]byte, want)
	for j := 0; j < want; j++ {
		v, err := strconv.Atoi(p[3+j])
		if err != nil || v < 0 || v > 255 {
			return 0, "", false
		}
		b[j] = byte(v)
	}
	a, ok := netip.AddrFromSlice(b)
	if !ok {
		return 0, "", false
	}
	return ifx, a.String(), true
}

// unavailableWhy is the reason a table is missing: the agent has no such MIB, or the read failed.
func unavailableWhy(err error) string {
	if err != nil {
		return err.Error()
	}
	return "the device has no such table"
}

// vlanMACs reads the BRIDGE-MIB forwarding table of each VLAN in that VLAN's context (Cisco: community@vlan, or the v3 context
// vlan-N).  It stops at once when the device does not answer in a context (a timeout), rather than wait for every VLAN.
func (i *ios) vlanMACs(ctx context.Context, ids []int, ifName func(int64) string) []MACEntry {
	if len(ids) > 1024 {
		ids = ids[:1024]
	}
	defer func() { i.c.vlan = 0 }()
	var out []MACEntry
	failed := 0
	for _, id := range ids {
		if ctx.Err() != nil {
			break
		}
		i.c.vlan = id
		d, err := i.c.column(ctx, oDot1dFdbPrt)
		if err != nil && len(d) == 0 {
			if failed++; failed >= 2 && len(out) == 0 {
				break
			}
			continue
		}
		if len(d) == 0 {
			continue
		}
		bp, _ := i.c.column(ctx, oBasePortIf)
		st, _ := i.c.column(ctx, oDot1dFdbSt)
		for k, v := range d {
			mac := macOf(strings.Split(k, "."))
			s := fdbStatus[st[k].Int]
			if mac == "" || s == "invalid" {
				continue
			}
			port := ""
			if v.Int > 0 {
				idx := v.Int
				if b, ok := bp[strconv.FormatInt(v.Int, 10)]; ok && b.Int > 0 {
					idx = b.Int
				}
				port = ifName(idx)
			}
			out = append(out, MACEntry{MAC: mac, VLAN: id, Port: port, Status: s})
		}
	}
	return out
}
