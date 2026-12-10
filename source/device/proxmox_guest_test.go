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

func guestStub(t *testing.T) Device {
	t.Helper()
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch strings.TrimPrefix(r.URL.Path, "/api2/json") {
		case "/cluster/resources":
			w.Write([]byte(`{"data":[
				{"id":"qemu/100","type":"qemu","vmid":100,"node":"pve2","name":"web","status":"running","cpu":0.25,"maxcpu":4,"mem":2147483648,"maxmem":8589934592,"disk":0,"maxdisk":34359738368,"netin":1000,"netout":2000,"diskread":5,"diskwrite":6,"uptime":3600},
				{"id":"lxc/200","type":"lxc","vmid":200,"node":"pve1","name":"ct","status":"stopped","maxcpu":1,"maxmem":536870912,"maxdisk":8589934592}]}`))
		case "/nodes/pve2/qemu/100/config":
			w.Write([]byte(`{"data":{"name":"web","net0":"virtio=BC:24:11:AA:BB:CC,bridge=vmbr0,tag=10,firewall=1","net1":"e1000=BC:24:11:00:00:02,bridge=vmbr1,link_down=1"}}`))
		case "/nodes/pve2/qemu/100/agent/get-osinfo":
			w.Write([]byte(`{"data":{"result":{"pretty-name":"Debian GNU/Linux 12 (bookworm)"}}}`))
		case "/nodes/pve2/qemu/100/agent/network-get-interfaces":
			w.Write([]byte(`{"data":{"result":[{"name":"lo","hardware-address":"00:00:00:00:00:00","ip-addresses":[{"ip-address":"127.0.0.1","prefix":8}]},{"name":"ens18","hardware-address":"bc:24:11:aa:bb:cc","ip-addresses":[{"ip-address":"10.1.0.5","prefix":24},{"ip-address":"fe80::1","prefix":64}]}]}}`))
		case "/nodes/pve1/lxc/200/config":
			w.Write([]byte(`{"data":{"ostype":"alpine","net0":"name=eth0,bridge=vmbr0,hwaddr=BC:24:11:CC:CC:CC,ip=10.2.0.9/24,type=veth"}}`))
		default:
			t.Errorf("unexpected %s", r.URL)
			w.WriteHeader(404)
		}
	}))
	t.Cleanup(srv.Close)
	host, ps, _ := net.SplitHostPort(srv.Listener.Addr().String())
	port, _ := strconv.Atoi(ps)
	return Device{Name: "web-vm", Platform: "proxmox", Address: host, Port: port, Insecure: true, Options: map[string]string{"vmid": "100"}}
}

// A device with option vmid is one VM or container: its facts, resources, traffic and interfaces.
func TestProxmoxGuestDevice(t *testing.T) {
	d := guestStub(t)
	ctx := context.Background()
	drv, err := newProxmox(d, Credential{Token: "a@pam!b=c"})
	if err != nil {
		t.Fatal(err)
	}
	f, err := drv.Facts(ctx)
	if err != nil || f.Hostname != "web" || f.Serial != "100" || f.UptimeS != 3600 || f.OSVersion != "Debian GNU/Linux 12 (bookworm)" || !strings.Contains(f.Model, "VM on pve2, 4 CPU, 8.0 GB") {
		t.Fatalf("facts %+v %v", f, err)
	}
	res, err := drv.(Resourcer).Resources(ctx)
	if err != nil || res.CPU.Now != 25 || len(res.Memory) != 1 || res.Memory[0].UsedPercent != 25 || len(res.Storage) != 0 || len(res.Sensors) != 1 || res.Sensors[0].State != "ok" {
		t.Fatalf("resources %+v %v", res, err)
	}
	ps, err := drv.(Porter).Ports(ctx)
	if err != nil || len(ps) != 1 || ps[0].Counters.InOctets != 1000 || ps[0].Counters.OutOctets != 2000 {
		t.Fatalf("ports %+v %v", ps, err)
	}
	ifs, err := drv.Interfaces(ctx)
	if err != nil || len(ifs) != 2 || ifs[0].Name != "net0" || ifs[0].MAC != "bc:24:11:aa:bb:cc" || ifs[0].Description != "bridge vmbr0 VLAN 10" || len(ifs[0].Addresses) != 1 || ifs[0].Addresses[0] != "10.1.0.5/24" ||
		!*ifs[0].OperUp || *ifs[1].AdminUp {
		t.Fatalf("interfaces %+v %v", ifs, err)
	}
	if _, err := drv.(LiveInventory).Inventory(ctx); err != ErrUnsupported {
		t.Errorf("a guest has no list: %v", err)
	}
	if a, err := drv.(AlertReporter).ActiveAlerts(ctx); err != nil || len(a) != 0 {
		t.Errorf("running: %v %v", a, err)
	}
	// a stopped container: no CPU, a bad status, an alert, the address it is given
	d.Options["vmid"] = "200"
	drv, _ = newProxmox(d, Credential{Token: "a@pam!b=c"})
	res, _ = drv.(Resourcer).Resources(ctx)
	if res.CPU != nil || len(res.Sensors) != 1 || res.Sensors[0].State != "bad" {
		t.Errorf("stopped %+v", res)
	}
	if a, _ := drv.(AlertReporter).ActiveAlerts(ctx); len(a) != 1 || !strings.Contains(a[0], "stopped") {
		t.Errorf("alerts %v", a)
	}
	if ifs, _ := drv.Interfaces(ctx); len(ifs) != 1 || ifs[0].Name != "eth0" || ifs[0].Addresses[0] != "10.2.0.9/24" || *ifs[0].OperUp {
		t.Errorf("lxc interfaces %+v", ifs)
	}
	// no such guest, and a vmid that is not a number
	d.Options["vmid"] = "999"
	drv, _ = newProxmox(d, Credential{Token: "a@pam!b=c"})
	if _, err := drv.Facts(ctx); err == nil || !strings.Contains(err.Error(), "no VM or container 999") {
		t.Errorf("missing: %v", err)
	}
	d.Options["vmid"] = "../x"
	if _, err := newProxmox(d, Credential{Token: "a@pam!b=c"}); err == nil {
		t.Errorf("a bad vmid was taken")
	}
	// the cluster itself has none of these
	delete(d.Options, "vmid")
	drv, _ = newProxmox(d, Credential{Token: "a@pam!b=c"})
	if _, err := drv.(Porter).Ports(ctx); err != ErrUnsupported {
		t.Errorf("cluster ports: %v", err)
	}
}
