package device

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"testing"
)

// The inventory of a Technitium server is the servers of its cluster.
func TestTechnitiumClusterInventory(t *testing.T) {
	answer := `{"status":"ok","response":{"clusterInitialized":true,"dnsServerDomain":"ns1.example.com","clusterNodes":[
		{"id":1,"name":"ns1.example.com","type":"Primary","state":"Self","ipAddress":"192.0.2.1","version":"15.0"},
		{"id":2,"name":"ns2.example.com","type":"Secondary","state":"Unreachable","ipAddresses":["192.0.2.2"]}]}}`
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/admin/cluster/state" || r.Header.Get("Authorization") != "Bearer tok" {
			t.Errorf("asked %s", r.URL)
		}
		w.Write([]byte(answer))
	}))
	defer srv.Close()
	u, _ := url.Parse(srv.URL)
	port, _ := strconv.Atoi(u.Port())
	drv, err := newTechnitium(Device{Name: "dns1", Platform: "technitium", Address: u.Hostname(), Port: port, Insecure: true}, Credential{Token: "tok"})
	if err != nil {
		t.Fatal(err)
	}
	inv := drv.(Inventorier)
	cs, err := inv.Inventory(context.Background())
	if err != nil || len(cs) != 2 {
		t.Fatalf("%v %+v", err, cs)
	}
	if cs[0].Name != "ns1.example.com" || cs[0].Descr != "Primary · answered · 192.0.2.1" || cs[0].Software != "15.0" || cs[1].Descr != "Secondary · unreachable · 192.0.2.2" {
		t.Fatalf("%+v", cs)
	}
	if cs[0].Role != "Primary" || cs[0].Status != "answered" || cs[0].IP != "192.0.2.1" || cs[1].Role != "Secondary" || cs[1].Status != "unreachable" || cs[1].IP != "192.0.2.2" {
		t.Fatalf("%+v", cs)
	}
	answer = `{"status":"ok","response":{"clusterInitialized":false,"dnsServerDomain":"lone","version":"15.0"}}`
	if cs, err = inv.Inventory(context.Background()); err != nil || len(cs) != 1 || cs[0].Name != "lone" || cs[0].Descr != "not in a cluster" {
		t.Fatalf("%v %+v", err, cs)
	}
}
