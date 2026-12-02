package device

import (
	"context"
	"encoding/json"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"sync"
	"testing"
)

// countingStub answers every GET with the body its path has in answers (404 otherwise) and counts the reads of each path.
func countingStub(t *testing.T, platform string, answers map[string]any) (Device, func() map[string]int) {
	t.Helper()
	var mu sync.Mutex
	n := map[string]int{}
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		n[r.URL.Path]++
		mu.Unlock()
		a, ok := answers[r.URL.Path]
		if r.Method != http.MethodGet || !ok {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(a)
	}))
	t.Cleanup(srv.Close)
	u, _ := url.Parse(srv.URL)
	host, port, _ := net.SplitHostPort(u.Host)
	pn, _ := strconv.Atoi(port)
	return Device{Name: "x", Platform: platform, Address: host, Port: pn, Insecure: true}, func() map[string]int {
		mu.Lock()
		defer mu.Unlock()
		c := map[string]int{}
		for k, v := range n {
			c[k] = v
		}
		return c
	}
}

// Ports reads each resource once.  On IOS-XE the interfaces-oper tree takes tens of seconds on a big switch; Ports read it
// twice (once more through Interfaces), so a poll ran out of time every other round and the switch flapped down and up.
func TestPortsReadEachResourceOnce(t *testing.T) {
	cases := []struct {
		platform string
		cred     Credential
		answers  map[string]any
		port     string
	}{
		{"iosxe", Credential{Username: "u", Password: "p"}, map[string]any{
			"/restconf/data/Cisco-IOS-XE-interfaces-oper:interfaces/interface": map[string]any{"Cisco-IOS-XE-interfaces-oper:interface": []any{
				map[string]any{"name": "GigabitEthernet1/0/1", "description": "uplink", "oper-status": "if-oper-state-ready", "admin-status": "if-state-up",
					"speed": "1000000000", "statistics": map[string]any{"in-octets": "10", "out-octets": "20"}}}}},
			"GigabitEthernet1/0/1"},
		{"fortios", Credential{Token: "t"}, map[string]any{
			"/api/v2/monitor/system/interface": map[string]any{"results": map[string]any{"port1": map[string]any{"link": true, "speed": 1000, "rx_bytes": 10, "tx_bytes": 20}}},
			"/api/v2/cmdb/system/interface":    map[string]any{"results": []any{map[string]any{"name": "port1", "description": "lan", "status": "up", "type": "physical"}}}},
			"port1"},
	}
	for _, c := range cases {
		d, counts := countingStub(t, c.platform, c.answers)
		drv, err := Open(d, c.cred)
		if err != nil {
			t.Fatalf("%s: %v", c.platform, err)
		}
		ports, err := drv.(Porter).Ports(context.Background())
		if err != nil {
			t.Fatalf("%s: %v", c.platform, err)
		}
		for p, k := range counts() {
			if k > 1 {
				t.Errorf("%s: Ports read %s %d times", c.platform, p, k)
			}
		}
		if len(ports) != 1 || ports[0].Name != c.port || ports[0].OperUp == nil || !*ports[0].OperUp || ports[0].Description == "" || ports[0].SpeedMbps != 1000 {
			t.Errorf("%s: ports %+v", c.platform, ports)
		}
	}
}
