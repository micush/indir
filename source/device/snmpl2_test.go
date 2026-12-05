package device

import (
	"context"
	"errors"
	"sort"
	"testing"
	"time"
)

func openMIB(t *testing.T, mib []snmpVar) (Driver, context.Context) {
	sort.Slice(mib, func(i, j int) bool { return oidLess(mib[i].OID, mib[j].OID) })
	a := &testAgent{mib: mib, comm: "ro-comm-7q2x"}
	drv, err := Open(iosDevice(startAgent(t, a)), Credential{Name: "x", Token: "ro-comm-7q2x"})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { drv.Close(context.Background()) })
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	t.Cleanup(cancel)
	return drv, ctx
}

func TestSNMPL2Modern(t *testing.T) {
	m := iosMIB()
	m = append(m,
		// bridge port 5 is ifIndex 1
		vInt(oBasePortIf+".5", 1),
		// Q-BRIDGE: aa:bb:cc:00:00:01 learned in VLAN 10 on port 5; the device's own address in VLAN 10 (port 0); an invalid row
		vInt(oDot1qFdbPrt+".10.170.187.204.0.0.1", 5), vInt(oDot1qFdbSt+".10.170.187.204.0.0.1", 3),
		vInt(oDot1qFdbPrt+".10.0.26.43.60.77.94", 0), vInt(oDot1qFdbSt+".10.0.26.43.60.77.94", 4),
		vInt(oDot1qFdbPrt+".20.170.187.204.0.0.2", 5), vInt(oDot1qFdbSt+".20.170.187.204.0.0.2", 2),
		vStr(oDot1qVlName+".10", "users"), vStr(oDot1qVlName+".30", "voice"),
		vGauge(oDot1qPvid+".5", 10),
		// IP-MIB: IPv4 10.1.10.50 on ifIndex 2, dynamic, reachable; IPv6 2001:db8::1 on ifIndex 2, static
		vBytes(oNtpMAC+".2.1.4.10.1.10.50", []byte{0xaa, 0xbb, 0xcc, 0, 0, 1}), vInt(oNtpType+".2.1.4.10.1.10.50", 3), vInt(oNtpState+".2.1.4.10.1.10.50", 1),
		vBytes(oNtpMAC+".2.2.16.32.1.13.184.0.0.0.0.0.0.0.0.0.0.0.1", []byte{0xaa, 0xbb, 0xcc, 0, 0, 9}), vInt(oNtpType+".2.2.16.32.1.13.184.0.0.0.0.0.0.0.0.0.0.0.1", 4),
	)
	drv, ctx := openMIB(t, m)
	l2, err := drv.(L2er).L2(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(l2.MACs) != 2 || l2.MACCount != 2 {
		t.Fatalf("macs (the invalid row is not one): %+v", l2.MACs)
	}
	if e := l2.MACs[0]; e.MAC != "00:1a:2b:3c:4d:5e" || e.VLAN != 10 || e.Status != "self" || e.Port != "" {
		t.Errorf("own address: %+v", e)
	}
	if e := l2.MACs[1]; e.MAC != "aa:bb:cc:00:00:01" || e.VLAN != 10 || e.Port != "Gi1/0/1" || e.Status != "learned" {
		t.Errorf("learned address (bridge port 5 is ifIndex 1, Gi1/0/1): %+v", e)
	}
	if len(l2.ARP) != 2 {
		t.Fatalf("arp: %+v", l2.ARP)
	}
	got := map[string]ARPEntry{}
	for _, a := range l2.ARP {
		got[a.IP] = a
	}
	if a := got["10.1.10.50"]; a.MAC != "aa:bb:cc:00:00:01" || a.Interface != "Vl10" || a.Type != "dynamic" || a.State != "reachable" {
		t.Errorf("ipv4 neighbor: %+v", a)
	}
	if a := got["2001:db8::1"]; a.MAC != "aa:bb:cc:00:00:09" || a.Type != "static" {
		t.Errorf("ipv6 neighbor: %+v", a)
	}
	byID := map[int64]VLAN{}
	for _, v := range l2.VLANs {
		byID[v.ID] = v
	}
	if v := byID[10]; v.Name != "users" || len(v.Ports) != 1 || v.Ports[0] != "Gi1/0/1" {
		t.Errorf("vlan 10 (named, with the port whose native VLAN it is): %+v", v)
	}
	if v := byID[30]; v.Name != "voice" || len(v.Ports) != 0 {
		t.Errorf("vlan 30: %+v", v)
	}
	if l2.Unavailable != nil {
		t.Errorf("everything was there: %v", l2.Unavailable)
	}
}

func TestSNMPL2Legacy(t *testing.T) {
	m := iosMIB()
	m = append(m,
		// BRIDGE-MIB only (no VLAN column), ipNetToMedia only; port 1 is ifIndex 1 by default (no dot1dBasePortIfIndex)
		vInt(oDot1dFdbPrt+".170.187.204.0.0.7", 1), vInt(oDot1dFdbSt+".170.187.204.0.0.7", 3),
		vBytes(oNtmMAC+".2.10.1.10.77", []byte{0xaa, 0xbb, 0xcc, 0, 0, 7}), vInt(oNtmType+".2.10.1.10.77", 3),
	)
	drv, ctx := openMIB(t, m)
	l2, err := drv.(L2er).L2(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(l2.MACs) != 1 || l2.MACs[0].MAC != "aa:bb:cc:00:00:07" || l2.MACs[0].Port != "Gi1/0/1" || l2.MACs[0].VLAN != 0 {
		t.Errorf("macs: %+v", l2.MACs)
	}
	if len(l2.ARP) != 1 || l2.ARP[0].IP != "10.1.10.77" || l2.ARP[0].Interface != "Vl10" || l2.ARP[0].Type != "dynamic" {
		t.Errorf("arp: %+v", l2.ARP)
	}
	if l2.Unavailable["vlan"] == "" {
		t.Errorf("no VLAN table should be said: %v", l2.Unavailable)
	}
}

func TestSNMPL2None(t *testing.T) {
	drv, ctx := openMIB(t, iosMIB())
	if _, err := drv.(L2er).L2(ctx); !errors.Is(err, ErrUnsupported) {
		t.Fatalf("a device with none of these tables is unsupported, not failing: %v", err)
	}
}

func TestNtpIndex(t *testing.T) {
	for _, c := range []struct {
		k    string
		ifx  int64
		ip   string
		good bool
	}{
		{"3.1.4.192.0.2.1", 3, "192.0.2.1", true},
		{"3.3.8.192.0.2.1.0.0.0.7", 3, "192.0.2.1", true}, // ipv4z: the zone is left out
		{"3.1.4.192.0.2", 0, "", false},
		{"3.16.4.1.2.3.4", 0, "", false}, // a DNS name
		{"x.1.4.1.2.3.4", 0, "", false},
	} {
		ifx, ip, ok := ntpIndex(c.k)
		if ok != c.good || ifx != c.ifx || ip != c.ip {
			t.Errorf("%s: %d %q %v", c.k, ifx, ip, ok)
		}
	}
}

// A Cisco switch answers no bridge table in the default context: each VLAN has its own, behind community@vlan.
func TestSNMPL2CiscoPerVLAN(t *testing.T) {
	m := iosMIB()
	m = append(m,
		vInt(oBasePortIf+".5", 1),
		vStr(oVtpVlName+".1.10", "users"), vStr(oVtpVlName+".1.20", "voice"), vStr(oVtpVlName+".1.1002", "fddi-default"),
	)
	v10 := []snmpVar{vInt(oBasePortIf+".7", 2), vInt(oDot1dFdbPrt+".170.187.204.0.0.1", 7), vInt(oDot1dFdbSt+".170.187.204.0.0.1", 3)}
	v20 := []snmpVar{vInt(oBasePortIf+".5", 1), vInt(oDot1dFdbPrt+".170.187.204.0.0.2", 5), vInt(oDot1dFdbSt+".170.187.204.0.0.2", 3)}
	sort.Slice(m, func(i, j int) bool { return oidLess(m[i].OID, m[j].OID) })
	sort.Slice(v10, func(i, j int) bool { return oidLess(v10[i].OID, v10[j].OID) })
	sort.Slice(v20, func(i, j int) bool { return oidLess(v20[i].OID, v20[j].OID) })
	a := &testAgent{mib: m, comm: "ro-comm-7q2x", vlanMIB: map[string][]snmpVar{"10": v10, "20": v20}}
	drv, err := Open(iosDevice(startAgent(t, a)), Credential{Name: "x", Token: "ro-comm-7q2x"})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { drv.Close(context.Background()) })
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	l2, err := drv.(L2er).L2(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(l2.MACs) != 2 || l2.Unavailable["mac"] != "" {
		t.Fatalf("%+v", l2)
	}
	if e := l2.MACs[0]; e.VLAN != 10 || e.MAC != "aa:bb:cc:00:00:01" || e.Port != "Vl10" {
		t.Errorf("%+v", e)
	}
	if e := l2.MACs[1]; e.VLAN != 20 || e.Port != "Gi1/0/1" {
		t.Errorf("%+v", e)
	}
}
