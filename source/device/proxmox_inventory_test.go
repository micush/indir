package device

import (
	"context"
	"net"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
)

func TestProxmoxInventory(t *testing.T) {
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api2/json/cluster/resources":
			w.Write([]byte(`{"data":[
				{"id":"lxc/200","type":"lxc","node":"pve1","name":"ct","status":"running","maxcpu":1,"maxmem":536870912,"maxdisk":8589934592},
				{"id":"storage/pve1/local","type":"storage","node":"pve1","storage":"local","status":"available"},
				{"id":"qemu/9000","type":"qemu","node":"pve1","name":"tmpl","status":"stopped","template":1},
				{"id":"qemu/100","type":"qemu","node":"pve2","name":"web","status":"stopped","maxcpu":4,"maxmem":8589934592,"tags":"prod;web"},
				{"id":"node/pve2","type":"node","node":"pve2","status":"offline"},
				{"id":"node/pve1","type":"node","node":"pve1","status":"online","maxcpu":32,"maxmem":137438953472}]}`))
		case "/api2/json/cluster/status":
			w.Write([]byte(`{"data":[{"type":"cluster","name":"prod"},{"type":"node","name":"pve1","ip":"10.0.0.1"},{"type":"node","name":"pve2","ip":"10.0.0.2"}]}`))
		default:
			t.Errorf("unexpected %s", r.URL)
			w.WriteHeader(404)
		}
	}))
	defer srv.Close()
	host, ps, _ := net.SplitHostPort(srv.Listener.Addr().String())
	port, _ := strconv.Atoi(ps)
	drv, err := newProxmox(Device{Name: "pve", Platform: "proxmox", Address: host, Port: port, Insecure: true}, Credential{Token: "a@pam!b=c"})
	if err != nil {
		t.Fatal(err)
	}
	l, err := drv.(LiveInventory).Inventory(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, c := range l {
		got = append(got, c.Class+" "+c.Name)
	}
	if s := strings.Join(got, ", "); s != "Node pve1, Node pve2, VM web, VM template tmpl, LXC ct" {
		t.Fatal(s)
	}
	if l[0].IP != "10.0.0.1" || l[0].CPUs != 32 || l[2].Host != "pve2" || l[2].Status != "stopped" || l[2].Tags != "prod web" || l[4].Disk != 8589934592 {
		t.Fatalf("%+v", l)
	}
}
