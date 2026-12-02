package device

import (
	"strings"
	"testing"
)

// FortiOS: the secondary IPv4 and the IPv6 addresses of an interface's configuration (fw1's own shapes); none is "0.0.0.0 0.0.0.0" or "::/0".
func TestFortiOSMoreAddresses(t *testing.T) {
	c := map[string]any{"ip": "10.0.193.1 255.255.255.0",
		"secondaryip": []any{map[string]any{"id": 1, "ip": "10.0.194.1 255.255.255.0"}},
		"ipv6":        map[string]any{"ip6-address": "2001:db8::1/64", "ip6-extra-addr": []any{map[string]any{"prefix": "2001:db8:1::1/64"}}}}
	got := fortiMoreAddrs([]string{"10.0.193.1/24"}, c)
	if strings.Join(got, " ") != "10.0.193.1/24 10.0.194.1/24 2001:db8::1/64 2001:db8:1::1/64" {
		t.Fatal(got)
	}
	none := map[string]any{"ip": "0.0.0.0 0.0.0.0", "secondaryip": []any{}, "ipv6": map[string]any{"ip6-address": "::/0", "ip6-extra-addr": []any{}}}
	if got := fortiMoreAddrs(nil, none); len(got) != 0 {
		t.Fatal(got)
	}
	// the monitor answered nothing (a DHCP interface not up yet): the configured address
	if got := fortiMoreAddrs(nil, map[string]any{"ip": "192.0.2.5 255.255.255.240"}); strings.Join(got, " ") != "192.0.2.5/28" {
		t.Fatal(got)
	}
}

// SNMP: IP-MIB's ipAddressTable gives the IPv6 addresses (and any IPv4 one the old table left out), broadcast left out.
func TestSNMPIPAddressTable(t *testing.T) {
	v6 := "2.16.32.1.13.184.0.0.0.0.0.0.0.0.0.0.0.1" // 2001:db8::1
	ll := "4.20.254.128.0.0.0.0.0.0.0.0.0.0.0.0.0.2.0.0.0.5"
	v4 := "1.4.10.0.5.1"
	bc := "1.4.10.0.5.255"
	ifx := map[string]snmpVar{v6: {Int: 7}, ll: {Int: 7}, v4: {Int: 7}, bc: {Int: 7}}
	typ := map[string]snmpVar{v6: {Int: 1}, ll: {Int: 1}, v4: {Int: 1}, bc: {Int: 3}}
	pfx := map[string]snmpVar{v6: {Str: "1.3.6.1.2.1.4.32.1.5.7.2.16.32.1.13.184.0.0.0.0.0.0.0.0.0.0.0.0.64"}, v4: {Str: "1.3.6.1.2.1.4.32.1.5.7.1.4.10.0.5.0.24"}, ll: {Str: "0.0"}}
	got := ipAddressTableAddrs(ifx, typ, pfx)
	if strings.Join(got["7"], " ") != "10.0.5.1/24 2001:db8::1/64 fe80::2" {
		t.Fatal(got)
	}
	addrs := map[string][]string{"7": {"10.0.5.1/24"}}
	mergeAddrs(addrs, got)
	if strings.Join(addrs["7"], " ") != "10.0.5.1/24 2001:db8::1/64 fe80::2" {
		t.Fatal(addrs)
	}
}

// Meraki: a switch's routed interfaces are ports with addresses and no counters.
func TestMerakiRoutedPorts(t *testing.T) {
	ps := merakiRoutedPorts([]any{map[string]any{"name": "users", "vlanId": float64(10), "interfaceIp": "10.0.10.1", "subnet": "10.0.10.0/24",
		"ipv6": map[string]any{"address": "2001:db8:10::1", "prefix": "2001:db8:10::/64"}}})
	if len(ps) != 1 || ps[0].Name != "Vlan10 users" || strings.Join(ps[0].Addresses, " ") != "10.0.10.1/24 2001:db8:10::1/64" || ps[0].Counters.InOctets != -1 {
		t.Fatalf("%+v", ps)
	}
}

// NX-OS: "show ipv6 interface vrf all" rows give each interface's IPv6 addresses, multicast groups left out.
func TestNXOSIPv6Addresses(t *testing.T) {
	rows := []map[string]any{{"intf-name": "Vlan10", "vrf-name-out": "default",
		"TABLE_addr":     map[string]any{"ROW_addr": []any{map[string]any{"addr": "2001:db8:10::1/64"}, map[string]any{"addr": "2001:db8:11::1/64"}}},
		"linklocal-addr": "fe80::1", "TABLE_maddr": map[string]any{"ROW_maddr": []any{map[string]any{"m-addr": "ff02::1"}}},
		"prefix": "2001:db8:10::/64"}}
	got := nxIPv6Addrs(rows)["Vlan10"]
	if strings.Join(got, " ") != "2001:db8:10::1/64 2001:db8:11::1/64 fe80::1" {
		t.Fatal(got)
	}
}
