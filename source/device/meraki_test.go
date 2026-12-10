package device

import (
	"context"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

type merakiState struct {
	mu    sync.Mutex
	calls []string
	ports []J // the switch's port configuration
	limit int // answer 429 this many times first
	fail  bool
	orgs  []J
	puts  int
	usage []J // the network's uplink usage by minute
}

func (s *merakiState) saw(prefix string) int {
	s.mu.Lock()
	defer s.mu.Unlock()
	n := 0
	for _, c := range s.calls {
		if strings.HasPrefix(c, prefix) {
			n++
		}
	}
	return n
}

// merakiStub is the dashboard API on loopback: Bearer key KEY, one organization 1234 (or two), a switch Q2AA-BBBB-CCCC with 4 ports
// (port 4 is its uplink), a network, a VLAN that takes PUT.
func merakiStub(t *testing.T, st *merakiState) Device {
	t.Helper()
	merakiWait = time.Millisecond
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer KEY" {
			w.WriteHeader(401)
			_, _ = w.Write([]byte(`{"errors":["Invalid API key"]}`))
			return
		}
		st.mu.Lock()
		defer st.mu.Unlock()
		st.calls = append(st.calls, r.Method+" "+r.URL.RequestURI())
		if st.limit > 0 {
			st.limit--
			w.WriteHeader(429)
			return
		}
		out := func(v any) { _ = json.NewEncoder(w).Encode(v) }
		p := strings.TrimPrefix(r.URL.Path, "/api/v1")
		switch {
		case r.Method == "GET" && p == "/organizations":
			if st.orgs != nil {
				out(st.orgs)
			} else {
				out([]J{{"id": "1234", "name": "Acme"}})
			}
		case r.Method == "GET" && p == "/organizations/1234":
			out(J{"id": "1234", "name": "Acme"})
		case r.Method == "GET" && p == "/organizations/1234/devices":
			out([]J{{"serial": "Q2MX-1111-2222", "name": "mx1", "model": "MX68", "networkId": "N_1", "lanIp": "10.0.0.2", "mac": "aa:bb:cc:00:00:02", "firmware": "wired-18", "tags": []string{"edge", "hq"}},
				{"serial": "Q2AA-BBBB-CCCC", "name": "", "model": "MS225-24P", "networkId": "N_1", "mac": "aa:bb:cc:00:00:01"}})
		case r.Method == "GET" && p == "/devices/Q2MR-AAAA-BBBB":
			out(J{"name": "ap1", "model": "MR56", "serial": "Q2MR-AAAA-BBBB", "networkId": "N_1", "mac": "aa:bb:cc:00:00:50", "firmware": "wireless-31", "address": "Building 5"})
		case r.Method == "GET" && p == "/devices/Q2MR-AAAA-BBBB/wireless/status":
			out(J{"basicServiceSets": []J{{"ssidName": "corp", "band": "5 GHz", "channel": 100, "channelWidth": "40 MHz", "power": "18 dBm", "broadcasting": true, "enabled": true},
				{"ssidName": "guest", "band": "5 GHz", "channel": 100, "power": "18 dBm", "broadcasting": true, "enabled": true}, {"ssidName": "old", "band": "2.4 GHz", "channel": 6, "power": "12 dBm", "broadcasting": false, "enabled": true}}})
		case r.Method == "GET" && p == "/organizations/1234/wireless/devices/channelUtilization/byDevice":
			out([]J{{"serial": "Q2MR-AAAA-BBBB", "byBand": []J{{"band": "5", "wifi": J{"percentage": 33.12}, "nonWifi": J{"percentage": 1.84}, "total": J{"percentage": 75.0}}}}})
		case r.Method == "GET" && p == "/organizations/1234/devices/statuses" && r.URL.Query().Get("serials[]") == "Q2MR-AAAA-BBBB":
			out([]J{{"serial": "Q2MR-AAAA-BBBB", "status": "online"}})
		case r.Method == "GET" && p == "/organizations/1234/devices/statuses" && r.URL.Query().Get("productTypes[]") == "wireless":
			out([]J{{"serial": "Q2MR-AAAA-BBBB", "name": "ap1", "model": "MR56", "status": "online", "lanIp": "10.0.0.50"}, {"serial": "Q2MR-CCCC-DDDD", "name": "", "model": "CW9176I", "status": "offline"}})
		case r.Method == "GET" && p == "/networks/N_1/clients":
			if r.URL.Query().Get("recentDeviceConnections[]") != "Wireless" {
				t.Errorf("clients asked for %s", r.URL.RawQuery)
			}
			out([]J{{"mac": "aa:aa:aa:aa:aa:01", "description": "Sam's phone", "ip": "10.5.0.7", "ssid": "corp", "status": "Online", "recentDeviceSerial": "Q2MR-AAAA-BBBB", "usage": J{"sent": 10.0, "recv": 20.0}, "os": "iOS", "manufacturer": "Apple"},
				{"mac": "aa:aa:aa:aa:aa:02", "dhcpHostName": "laptop", "ssid": "guest", "status": "Online", "recentDeviceSerial": "Q2MR-AAAA-BBBB"},
				{"mac": "aa:aa:aa:aa:aa:03", "description": "gone", "ssid": "corp", "status": "Offline", "recentDeviceSerial": "Q2MR-AAAA-BBBB"},
				{"mac": "aa:aa:aa:aa:aa:04", "description": "other ap", "ssid": "corp", "status": "Online", "recentDeviceSerial": "Q2MR-ZZZZ-ZZZZ"}})
		case r.Method == "GET" && p == "/devices/Q2MX-1111-2222/appliance/performance":
			out(J{"perfScore": 12.5})
		case r.Method == "GET" && p == "/devices/Q2MX-1111-2222/lossAndLatencyHistory":
			if r.URL.Query().Get("uplink") != "wan1" || r.URL.Query().Get("ip") != "8.8.8.8" {
				t.Errorf("loss and latency asked for %s", r.URL.RawQuery)
			}
			out([]J{{"lossPercent": 0.0, "latencyMs": 11.5}, {"lossPercent": 2.0, "latencyMs": 14.25}, {"lossPercent": nil, "latencyMs": nil}})
		case r.Method == "GET" && p == "/organizations/1234/devices/statuses" && r.URL.Query().Get("serials[]") == "Q2MX-1111-2222":
			out([]J{{"serial": "Q2MX-1111-2222", "status": "alerting", "lastReportedAt": time.Now().Add(-30 * time.Second).UTC().Format(time.RFC3339)}})
		case r.Method == "GET" && p == "/organizations/1234/devices/statuses":
			out([]J{{"serial": "Q2AA-BBBB-CCCC", "status": "online"}, {"serial": "Q2DD-EEEE-FFFF", "status": "offline"}})
		case r.Method == "GET" && p == "/networks/N_1/appliance/uplinks/usageHistory":
			out(st.usage)
		case r.Method == "GET" && p == "/organizations/1234/appliance/uplink/statuses":
			out([]J{{"networkId": "N_1", "serial": "Q2MX-1111-2222", "uplinks": []J{{"interface": "wan1", "status": "active", "ip": "192.0.2.10"}, {"interface": "wan2", "status": "failed"}}}})
		case r.Method == "GET" && p == "/organizations/1234/networks":
			out([]J{{"id": "N_1", "name": "HQ"}})
		case r.Method == "GET" && p == "/devices/Q2AA-BBBB-CCCC":
			out(J{"name": "sw-core", "model": "MS225-24P", "serial": "Q2AA-BBBB-CCCC", "firmware": "switch-15-21", "lanIp": "10.0.0.9", "mac": "aa:bb:cc:00:00:01"})
		case r.Method == "GET" && p == "/devices/Q2AA-BBBB-CCCC/switch/ports":
			out(st.ports)
		case r.Method == "GET" && p == "/devices/Q2AA-BBBB-CCCC/switch/routing/interfaces":
			out([]J{{"name": "users", "vlanId": 10, "interfaceIp": "10.1.0.1", "subnet": "10.1.0.0/24"}})
		case r.Method == "GET" && p == "/devices/Q2AA-BBBB-CCCC/switch/ports/statuses":
			out([]J{{"portId": "1", "status": "Connected", "speed": "1 Gbps", "duplex": "full", "clientCount": 2, "trafficInKbps": J{"total": 800, "sent": 300, "recv": 500}}, {"portId": "2", "status": "Disconnected"},
				{"portId": "3", "status": "Disabled"}, {"portId": "4", "status": "Connected", "speed": "10 Gbps", "isUplink": true}})
		case r.Method == "GET" && p == "/devices/Q2AA-BBBB-CCCC/lldpCdp":
			out(J{"sourceMac": "aa", "ports": J{"4": J{"lldp": J{"systemName": "core-sw", "portId": "Gi1/0/1", "managementAddress": "10.0.0.1"}}, "1": J{"cdp": J{"deviceId": "ap1", "portId": "eth0"}}}})
		case r.Method == "GET" && p == "/devices/Q2MX-1111-2222/switch/ports":
			w.WriteHeader(400)
			_, _ = w.Write([]byte(`{"errors":["This endpoint only supports switches"]}`))
		case r.Method == "GET" && p == "/devices/Q2MX-1111-2222":
			out(J{"name": "mx1", "model": "MX68", "serial": "Q2MX-1111-2222", "lanIp": "10.0.0.2", "mac": "aa:bb:cc:00:00:02", "networkId": "N_1"})
		case r.Method == "PUT" && strings.HasPrefix(p, "/devices/Q2AA-BBBB-CCCC/switch/ports/"):
			var b map[string]any
			_ = json.NewDecoder(r.Body).Decode(&b)
			id := strings.TrimPrefix(p, "/devices/Q2AA-BBBB-CCCC/switch/ports/")
			for _, pt := range st.ports {
				if pt["portId"] == id {
					for k, v := range b {
						pt[k] = v
					}
				}
			}
			out(J{})
		case p == "/networks/N_1/appliance/vlans/10":
			if r.Method == "GET" {
				out(J{"id": 10, "name": "users", "subnet": "10.1.0.0/24"})
				return
			}
			st.puts++
			b, _ := io.ReadAll(r.Body)
			if st.fail {
				w.WriteHeader(500)
				return
			}
			_, _ = w.Write(b)
		default:
			t.Errorf("unexpected %s %s", r.Method, r.URL)
			w.WriteHeader(404)
		}
	}))
	t.Cleanup(srv.Close)
	host, port, _ := net.SplitHostPort(srv.Listener.Addr().String())
	pn, _ := strconv.Atoi(port)
	return Device{Name: "mk", Platform: "meraki", Address: host, Port: pn, Insecure: true, Options: map[string]string{}}
}

func newMerakiState() *merakiState {
	return &merakiState{ports: []J{{"portId": "1", "name": "uplink pc", "enabled": true}, {"portId": "2", "name": "", "enabled": true},
		{"portId": "3", "name": "old", "enabled": false}, {"portId": "4", "name": "to core", "enabled": true}}}
}

func openMeraki(t *testing.T, d Device, key string) Driver {
	t.Helper()
	drv, err := Open(d, Credential{Name: "k", Token: key})
	if err != nil {
		t.Fatal(err)
	}
	return drv
}

func TestMerakiOrgReads(t *testing.T) {
	st := newMerakiState()
	d := merakiStub(t, st)
	drv := openMeraki(t, d, "KEY")
	ctx := context.Background()
	f, err := drv.Facts(ctx)
	if err != nil || f.Hostname != "Acme" || f.Vendor != "Cisco Meraki" || !strings.Contains(f.Model, "2 devices (1 online)") {
		t.Fatalf("facts %+v %v", f, err)
	}
	ifs, err := drv.Interfaces(ctx)
	if err != nil || len(ifs) != 2 || ifs[0].Name != "Q2MX-1111-2222 wan1" || ifs[0].OperUp == nil || !*ifs[0].OperUp || *ifs[1].OperUp || ifs[0].Addresses[0] != "192.0.2.10" {
		t.Fatalf("interfaces %+v %v", ifs, err)
	}
	if _, err := drv.Neighbors(ctx); err != ErrUnsupported {
		t.Errorf("neighbors at org level: %v", err)
	}
	out, err := drv.Show(ctx, "show networks")
	if err != nil || !strings.Contains(out, `"HQ"`) {
		t.Fatalf("show networks: %q %v", out, err)
	}
	for _, bad := range []string{"show", "show nothing", "show networks | include x", "show clients", "show clients network=../x", "show device", "show networks serial=bad"} {
		if _, err := drv.Show(ctx, bad); err == nil {
			t.Errorf("%q accepted", bad)
		}
	}
	v, _, err := drv.(APIer).APIGet(ctx, "/api/v1/organizations/1234/networks")
	if err != nil || len(rows(v)) != 1 {
		t.Fatalf("api get: %v %v", v, err)
	}
	for _, bad := range []string{"/admin", "/organizations/../x", "/api/v1/x", "organizations", "/organizations/1 2"} {
		if _, _, err := drv.(APIer).APIGet(ctx, bad); err == nil {
			t.Errorf("%q read", bad)
		}
	}
	// two organizations: say which
	st.orgs = []J{{"id": "1", "name": "A"}, {"id": "2", "name": "B"}}
	if _, err := openMeraki(t, d, "KEY").Facts(ctx); err == nil || !strings.Contains(err.Error(), "option org") {
		t.Errorf("two orgs: %v", err)
	}
	// a wrong key
	if _, err := openMeraki(t, d, "BAD").Facts(ctx); err == nil || strings.Contains(err.Error(), "BAD") {
		t.Errorf("wrong key: %v", err)
	}
}

func TestMerakiRateLimit(t *testing.T) {
	st := newMerakiState()
	st.limit = 2
	d := merakiStub(t, st)
	if _, err := openMeraki(t, d, "KEY").Facts(context.Background()); err != nil {
		t.Fatalf("two 429s are waited out: %v", err)
	}
	st.limit = 5
	if _, err := openMeraki(t, d, "KEY").Facts(context.Background()); err == nil {
		t.Error("five 429s gave an answer")
	}
}

func TestMerakiRedirect(t *testing.T) {
	mk := func(u string) (*http.Request, []*http.Request) {
		a, _ := http.NewRequest("GET", "https://api.meraki.com/x", nil)
		a.Header.Set("Authorization", "Bearer KEY")
		b, _ := http.NewRequest("GET", u, nil)
		return b, []*http.Request{a}
	}
	if r, via := mk("https://n123.meraki.com/api/v1/x"); merakiRedirect(r, via) != nil || r.Header.Get("Authorization") != "Bearer KEY" {
		t.Error("a meraki shard is followed with the key")
	}
	for _, u := range []string{"https://evil.example.com/x", "http://n1.meraki.com/x", "https://meraki.com.evil.net/x", "https://xmeraki.com.cn.evil/"} {
		if r, via := mk(u); merakiRedirect(r, via) == nil || r.Header.Get("Authorization") != "" {
			t.Errorf("%s followed", u)
		}
	}
}

func TestMerakiSwitch(t *testing.T) {
	st := newMerakiState()
	d := merakiStub(t, st)
	d.Options["serial"] = "q2aa-bbbb-cccc"
	drv := openMeraki(t, d, "KEY")
	ctx := context.Background()
	f, err := drv.Facts(ctx)
	if err != nil || f.Hostname != "sw-core" || f.Model != "MS225-24P" || f.OSVersion != "switch-15-21" || f.Serial != "Q2AA-BBBB-CCCC" {
		t.Fatalf("facts %+v %v", f, err)
	}
	ports, err := drv.(Porter).Ports(ctx)
	// the four switch ports, then the routed interface with its address
	if err != nil || len(ports) != 5 || ports[4].Name != "Vlan10 users" || len(ports[4].Addresses) != 1 || ports[4].Addresses[0] != "10.1.0.1/24" || ports[0].Name != "1" || ports[0].SpeedMbps != 1000 || ports[3].SpeedMbps != 10000 ||
		ports[2].AdminUp == nil || *ports[2].AdminUp || ports[3].Properties["isUplink"] != true || ports[0].Description != "uplink pc" {
		t.Fatalf("ports %+v %v", ports, err)
	}
	nb, err := drv.Neighbors(ctx)
	if err != nil || len(nb) != 2 || nb[0].LocalPort != "1" || nb[0].Protocol != "cdp" || nb[0].RemoteName != "ap1" || nb[1].RemoteName != "core-sw" || nb[1].RemoteAddr != "10.0.0.1" {
		t.Fatalf("neighbors %+v %v", nb, err)
	}
	// an MX has no switch ports: its management address is the one interface
	d.Options["serial"] = "Q2MX-1111-2222"
	ifs, err := openMeraki(t, d, "KEY").Interfaces(ctx)
	if err != nil || len(ifs) != 3 || ifs[0].Name != "management" || ifs[0].Addresses[0] != "10.0.0.2" || ifs[1].Name != "wan1" || *ifs[1].OperUp != true || ifs[2].Name != "wan2" || *ifs[2].OperUp != false {
		t.Fatalf("mx interfaces %+v %v", ifs, err)
	}
	// and the ports read (the Interfaces tab) answers the same, not the switch's 400
	ps, err := openMeraki(t, d, "KEY").(Porter).Ports(ctx)
	if err != nil || len(ps) != 3 || ps[1].Addresses[0] != "192.0.2.10" || ps[1].Properties == nil {
		t.Fatalf("mx ports %+v %v", ps, err)
	}
	for _, bad := range []string{"nope", "Q2AA-BBBB", "../x"} {
		d.Options["serial"] = bad
		if _, err := Open(d, Credential{Name: "k", Token: "KEY"}); err == nil {
			t.Errorf("serial %q accepted", bad)
		}
	}
}

// An appliance's uplink usage by minute becomes counters that grow; its dashboard status is a sensor.
func TestMerakiApplianceUsageAndStatus(t *testing.T) {
	st := newMerakiState()
	d := merakiStub(t, st)
	d.Options["serial"] = "Q2MX-1111-2222"
	d.Name = "mx-usage"
	ctx := context.Background()
	bucket := func(ago int, sent, recv int64) J {
		end := time.Now().Add(-time.Duration(ago) * time.Second).UTC()
		return J{"startTime": end.Add(-time.Minute).Format(time.RFC3339), "endTime": end.Format(time.RFC3339), "byInterface": []J{{"interface": "wan1", "sent": sent, "received": recv}}}
	}
	st.usage = []J{bucket(300, 1000, 5000), bucket(240, 1000, 5000), bucket(180, 1000, 5000)}
	drv := openMeraki(t, d, "KEY").(Porter)
	ps, err := drv.Ports(ctx)
	if err != nil || len(ps) != 3 || ps[1].Name != "wan1" || ps[1].Counters.InOctets != 0 {
		t.Fatalf("first look starts at 0: %+v %v", ps, err)
	}
	st.usage = append(st.usage, bucket(120, 2000, 7000), bucket(10, 99999, 99999)) // the last is too fresh: left out
	ps, _ = openMeraki(t, d, "KEY").(Porter).Ports(ctx)
	if ps[1].Counters.InOctets != 7000 || ps[1].Counters.OutOctets != 2000 {
		t.Fatalf("one new minute is added: in %d out %d", ps[1].Counters.InOctets, ps[1].Counters.OutOctets)
	}
	ps, _ = openMeraki(t, d, "KEY").(Porter).Ports(ctx)
	if ps[1].Counters.InOctets != 7000 {
		t.Fatalf("a minute is not added twice: %d", ps[1].Counters.InOctets)
	}
	res, err := openMeraki(t, d, "KEY").(Resourcer).Resources(ctx)
	if err != nil || len(res.Sensors) != 5 || res.Sensors[0].Name != "Meraki status" || res.Sensors[0].State != "warn" || res.Sensors[1].Reading == nil || *res.Sensors[1].Reading < 29 || *res.Sensors[1].Reading > 40 {
		t.Fatalf("sensors %+v %v", res.Sensors, err)
	}
	if u := res.Sensors[2]; u.Name != "Appliance utilization" || *u.Reading != 12.5 {
		t.Errorf("utilization %+v", u)
	}
	// wan1 is active (wan2 failed: not asked); the newest sample with a figure is the second
	if l, o := res.Sensors[3], res.Sensors[4]; l.Name != "wan1 latency to 8.8.8.8" || *l.Reading != 14.25 || l.Units != "ms" || o.Name != "wan1 loss to 8.8.8.8" || *o.Reading != 2 || o.State != "warn" {
		t.Errorf("uplink sensors %+v %+v", l, o)
	}
}

// A switch port's average speed becomes counters that grow; an access point has its radios as sensors.
func TestMerakiSwitchTrafficAndAccessPoint(t *testing.T) {
	st := newMerakiState()
	d := merakiStub(t, st)
	d.Options["serial"] = "Q2AA-BBBB-CCCC"
	d.Name = "sw-traffic"
	ctx := context.Background()
	ps, err := openMeraki(t, d, "KEY").(Porter).Ports(ctx)
	if err != nil || ps[0].Counters.InOctets != 0 || ps[0].Properties["clientCount"] != 2.0 {
		t.Fatalf("first look: %+v %v", ps[0], err)
	}
	if st.saw("GET /api/v1/devices/Q2AA-BBBB-CCCC/switch/ports/statuses?timespan=1800") == 0 {
		t.Errorf("the window is not asked: %v", st.calls)
	}
	drv := openMeraki(t, d, "KEY").(*meraki)
	key := drv.ckey + "|Q2AA-BBBB-CCCC|port|1"
	merakiPortTotals.Lock()
	merakiPortTotals.m[key].at = time.Now().Add(-10 * time.Second)
	merakiPortTotals.Unlock()
	ps, _ = drv.Ports(ctx)
	if in, out := ps[0].Counters.InOctets, ps[0].Counters.OutOctets; in < 500*125*9 || in > 500*125*11 || out < 300*125*9 || out > 300*125*11 {
		t.Fatalf("10 s at 500 and 300 kb/s: in %d out %d", in, out)
	}
	d.Options["serial"] = "Q2MR-AAAA-BBBB"
	res, err := openMeraki(t, d, "KEY").(Resourcer).Resources(ctx)
	got := map[string]float64{}
	for _, sn := range res.Sensors {
		if sn.Reading != nil {
			got[sn.Name] = *sn.Reading
		}
	}
	if err != nil || got["5 GHz channel"] != 100 || got["5 GHz transmit power"] != 18 || got["5 GHz channel utilization"] != 75 || len(got) != 3 { // channel, power, utilization; the SSID that does not broadcast is left out
		t.Fatalf("access point sensors %+v %v", res.Sensors, err)
	}
	for _, sn := range res.Sensors {
		if sn.Name == "5 GHz channel utilization" && sn.State != "warn" {
			t.Errorf("75%% is warn: %s", sn.State)
		}
	}
}

func TestMerakiChange(t *testing.T) {
	st := newMerakiState()
	d := merakiStub(t, st)
	d.Options["serial"] = "Q2AA-BBBB-CCCC"
	drv := openMeraki(t, d, "KEY")
	ctx := context.Background()
	ch, err := drv.(Changer), error(nil)
	c, err := ParseChange(`change the description for ports 1-2 to read "desks"`)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := ch.Change(ctx, c, true); err != nil || st.saw("PUT") != 0 {
		t.Fatalf("dry run: %v, %d puts", err, st.saw("PUT"))
	}
	if _, err := ch.Change(ctx, c, false); err != nil || st.ports[0]["name"] != "desks" || st.ports[1]["name"] != "desks" {
		t.Fatalf("describe: %v %v", err, st.ports)
	}
	c, _ = ParseChange("shut port 2 down")
	if _, err := ch.Change(ctx, c, false); err != nil || st.ports[1]["enabled"] != false {
		t.Fatalf("shut: %v %v", err, st.ports[1])
	}
	c, _ = ParseChange("no shutdown 3")
	if _, err := ch.Change(ctx, c, false); err != nil || st.ports[2]["enabled"] != true {
		t.Fatalf("no shut: %v %v", err, st.ports[2])
	}
	// the uplink is never shut down, and nothing is written
	puts := st.saw("PUT")
	c, _ = ParseChange("shut down 3-4")
	if _, err := ch.Change(ctx, c, false); err == nil || !strings.Contains(err.Error(), "uplink") || st.saw("PUT") != puts {
		t.Fatalf("uplink: %v", err)
	}
	// a port the switch lacks
	c, _ = ParseChange("shut down 9")
	if _, err := ch.Change(ctx, c, false); err == nil || !strings.Contains(err.Error(), "no port 9") {
		t.Fatalf("missing port: %v", err)
	}
	// an organization-level device cannot do typed port changes
	d.Options["serial"] = ""
	c, _ = ParseChange("shut down 1")
	if _, err := openMeraki(t, d, "KEY").(Changer).Change(ctx, c, false); err == nil || !strings.Contains(err.Error(), "serial") {
		t.Fatalf("org-level change: %v", err)
	}
}

func TestMerakiRawChange(t *testing.T) {
	st := newMerakiState()
	d := merakiStub(t, st)
	drv := openMeraki(t, d, "KEY").(RawChanger)
	ctx := context.Background()
	body := `{"name":"staff"}`
	r, err := drv.RawChange(ctx, Raw{Method: "PUT", Path: "/networks/N_1/appliance/vlans/10", Body: body}, true)
	if err != nil || r.Applied || !strings.Contains(r.Before, "users") || st.puts != 0 {
		t.Fatalf("dry: %+v %v", r, err)
	}
	r, err = drv.RawChange(ctx, Raw{Method: "PUT", Path: "/api/v1/networks/N_1/appliance/vlans/10", Body: body}, false)
	if err != nil || !r.Applied || st.puts != 1 || r.RolledBack {
		t.Fatalf("put: %+v %v", r, err)
	}
	// a 5xx puts the old copy back (a second PUT)
	st.fail, st.puts = true, 0
	r, err = drv.RawChange(ctx, Raw{Method: "PUT", Path: "/networks/N_1/appliance/vlans/10", Body: body}, false)
	if err == nil || st.puts != 2 || !r.RolledBack && !strings.Contains(r.Note, "back") {
		t.Fatalf("5xx: %+v %v puts %d", r, err, st.puts)
	}
	st.fail = false
	before := len(st.calls)
	for _, bad := range []Raw{
		{Method: "PATCH", Path: "/networks/N_1/appliance/vlans/10", Body: body},
		{Method: "PUT", Path: "/organizations/1234/admins/5", Body: body},
		{Method: "POST", Path: "/organizations/1234/saml/idps", Body: body},
		{Method: "PUT", Path: "/networks/N_1/snmp", Body: body},
		{Method: "PUT", Path: "/devices/Q2AA-BBBB-CCCC/managementInterface", Body: body},
		{Method: "POST", Path: "/networks/N_1/devices/remove", Body: body},
		{Method: "POST", Path: "/networks/N_1/firmwareUpgrades", Body: body},
		{Method: "DELETE", Path: "/networks/N_1"},
		{Method: "DELETE", Path: "/organizations/1234"},
		{Method: "PUT", Path: "/x/y", Body: body},
		{Method: "PUT", Path: "/networks/N_1/appliance/vlans/10?x=1", Body: body},
		{Method: "PUT", Path: "/networks/N_1/../x", Body: body},
		{Method: "PUT", Path: "/networks/N_1/appliance/vlans/10", Body: "{bad"},
		{Lines: []string{"x"}},
	} {
		if _, err := drv.RawChange(ctx, bad, false); err == nil {
			t.Errorf("%+v accepted", bad)
		}
	}
	if len(st.calls) != before {
		t.Errorf("a refused change reached the API: %v", st.calls[before:])
	}
}

func TestMerakiDefaultAddress(t *testing.T) {
	devs := []Device{{Name: "m1", Platform: "meraki", Credential: "k"}, {Name: "s1", Platform: "iosxe", Credential: "k"}}
	err := Validate(devs, []Credential{{Name: "k", Token: "KEY"}})
	if err == nil || !strings.Contains(err.Error(), "s1") {
		t.Fatalf("an IOS-XE device with no address must still be refused: %v", err)
	}
	devs = devs[:1]
	if err := Validate(devs, []Credential{{Name: "k", Token: "KEY"}}); err != nil || devs[0].Address != "api.meraki.com" {
		t.Fatalf("meraki without an address: %v %q", err, devs[0].Address)
	}
}

func TestMerakiInventory(t *testing.T) {
	st := newMerakiState()
	d := merakiStub(t, st)
	ctx := context.Background()
	inv, ok := openMeraki(t, d, "KEY").(Inventorier)
	if !ok {
		t.Fatal("no Inventorier")
	}
	got, err := inv.Inventory(ctx)
	if err != nil || len(got) != 2 {
		t.Fatalf("%+v %v", got, err)
	}
	// by name: the one without a name takes its MAC
	if got[0].Name != "aa:bb:cc:00:00:01" || got[0].Serial != "Q2AA-BBBB-CCCC" || got[0].Class != "module" || !strings.Contains(got[0].Descr, "online") || !strings.Contains(got[0].Descr, "HQ") {
		t.Errorf("%+v", got[0])
	}
	if got[1].Name != "mx1" || got[1].Model != "MX68" || got[1].Serial != "Q2MX-1111-2222" || !strings.Contains(got[1].Descr, "edge hq") || got[1].Firmware != "wired-18" {
		t.Errorf("%+v", got[1])
	}
	if got[0].Site != "HQ" || got[0].Status != "online" || got[0].MAC != "aa:bb:cc:00:00:01" || got[1].Tags != "edge hq" {
		t.Errorf("columns: %+v", got)
	}
	ms, err := openMeraki(t, d, "KEY").(MemberStater).MemberStates(ctx)
	if err != nil || len(ms) == 0 || ms[0].Serial == "" || ms[0].Status == "" {
		t.Errorf("states: %+v %v", ms, err)
	}
	one := d
	one.Options = map[string]string{"serial": "Q2AA-BBBB-CCCC"}
	c, err := openMeraki(t, one, "KEY").(Inventorier).Inventory(ctx)
	if err != nil || len(c) != 1 || c[0].Serial != "Q2AA-BBBB-CCCC" || c[0].Model != "MS225-24P" {
		t.Errorf("one device: %+v %v", c, err)
	}
}

// The Wireless tab: an access point with its radios and the clients on it; the organization with its access points.
func TestMerakiWireless(t *testing.T) {
	st := newMerakiState()
	d := merakiStub(t, st)
	ctx := context.Background()
	d.Options["serial"] = "Q2MR-AAAA-BBBB"
	w, err := openMeraki(t, d, "KEY").(Wirelesser).Wireless(ctx)
	if err != nil || len(w.Unavailable) != 0 {
		t.Fatalf("access point: %+v %v", w, err)
	}
	aps := maps(w.Protocols["aps"])
	cls := maps(w.Protocols["clients"])
	if len(aps) != 1 || aps[0]["name"] != "ap1" || aps[0]["connection_state"] != "online" || aps[0]["os_version"] != "wireless-31" || aps[0]["clients"] != 2.0 {
		t.Fatalf("ap %+v", aps)
	}
	radios := maps(aps[0]["radio"])
	if len(radios) != 1 || radios[0]["radio_type"] != "5G" || radios[0]["oper_chan"] != 100.0 || radios[0]["oper_txpower"] != 18.0 || radios[0]["channel_utilization_percent"] != 75.0 || radios[0]["client_count"] != 2.0 {
		t.Fatalf("radios %+v", radios)
	}
	if len(cls) != 2 || cls[0]["ssid"] != "corp" || cls[0]["hostname"] != "Sam's phone" || cls[0]["bytes_rx"] != 20480.0 || cls[0]["channel"] != "100" || cls[1]["hostname"] != "laptop" { // not the one that left, not another access point's
		t.Fatalf("clients %+v", cls)
	}
	// every access point of the network asks the same list: it is read once
	before := st.saw("GET /api/v1/networks/N_1/clients")
	if _, err := openMeraki(t, d, "KEY").(Wirelesser).Wireless(ctx); err != nil || st.saw("GET /api/v1/networks/N_1/clients") != before {
		t.Errorf("the client list is read again: %d then %d, %v", before, st.saw("GET /api/v1/networks/N_1/clients"), err)
	}
	// a switch has no Wireless
	d.Options["serial"] = "Q2AA-BBBB-CCCC"
	if _, err := openMeraki(t, d, "KEY").(Wirelesser).Wireless(ctx); err != ErrUnsupported {
		t.Errorf("switch: %v", err)
	}
	// the organization
	delete(d.Options, "serial")
	ow, err := openMeraki(t, d, "KEY").(Wirelesser).Wireless(ctx)
	if err != nil {
		t.Fatal(err)
	}
	oaps := maps(ow.Protocols["aps"])
	if len(oaps) != 2 || oaps[0]["name"] != "ap1" || oaps[1]["name"] != "Q2MR-CCCC-DDDD" || oaps[1]["connection_state"] != "offline" || ow.Unavailable["clients"] == "" {
		t.Fatalf("org %+v", ow)
	}
	if r := maps(oaps[0]["radio"]); len(r) != 1 || r[0]["channel_utilization_percent"] != 75.0 {
		t.Errorf("org radios %+v", r)
	}
}

// maps is a decoded list of objects.
func maps(v any) []map[string]any {
	var out []map[string]any
	l, _ := v.([]any)
	for _, x := range l {
		if m, ok := x.(map[string]any); ok {
			out = append(out, m)
		}
	}
	return out
}
