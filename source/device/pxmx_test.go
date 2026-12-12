package device

import (
	"context"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"testing"
)

const pbsUPID = "UPID:pbs1:0000A1:0000B2:5F000001:garbage_collection:backup1:root@pam!nd:"

type pxState struct {
	mu      sync.Mutex
	prefix  string // PBSAPIToken or PDMAPIToken
	cookie  string
	secret  string
	gets    []string
	writes  []string
	logins  int
	polls   int
	product string
}

func pxStub(t *testing.T, st *pxState) Device {
	t.Helper()
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		st.mu.Lock()
		defer st.mu.Unlock()
		out := func(code int, data any) {
			w.WriteHeader(code)
			_ = json.NewEncoder(w).Encode(map[string]any{"data": data})
		}
		b, _ := io.ReadAll(r.Body)
		p := strings.TrimPrefix(r.URL.Path, "/api2/json")
		if p == "/access/ticket" {
			f, _ := url.ParseQuery(string(b))
			if f.Get("username") != "admin@pbs" || f.Get("password") != "S3CRET" {
				out(401, nil)
				return
			}
			st.logins++
			out(200, map[string]any{"ticket": "PBS:admin@pbs:T" + strconv.Itoa(st.logins), "CSRFPreventionToken": "C" + strconv.Itoa(st.logins)})
			return
		}
		if st.secret != "" {
			if r.Header.Get("Authorization") != st.prefix+"=root@pam!nd:"+st.secret {
				out(401, nil)
				return
			}
		} else {
			c, err := r.Cookie(st.cookie)
			if v, _ := url.QueryUnescape(c.Value); err != nil || !strings.HasPrefix(v, "PBS:admin@pbs:T") { // the ticket travels percent-encoded
				out(401, nil)
				return
			}
			if r.Method != "GET" && r.Header.Get("CSRFPreventionToken") != "C"+strconv.Itoa(st.logins) {
				out(403, nil)
				return
			}
		}
		if r.Method != "GET" {
			st.writes = append(st.writes, r.Method+" "+p)
		} else {
			st.gets = append(st.gets, r.URL.RequestURI()[len("/api2/json"):])
		}
		switch {
		case p == "/version":
			out(200, map[string]any{"version": "3.2", "release": "6", "repoid": "x"})
		case p == "/nodes/localhost/status":
			out(200, map[string]any{"uptime": 1234, "info": map[string]any{"fingerprint": "aa:bb"}})
		case p == "/status/datastore-usage":
			out(200, []map[string]any{{"store": "backup1", "total": 100, "used": 40}, {"store": "backup2", "total": 10, "used": 10}})
		case p == "/nodes/localhost/tasks":
			now := pxNow().Unix()
			out(200, []map[string]any{{"upid": "u1", "worker_type": "garbage_collection", "worker_id": "backup1", "starttime": now - 3600, "endtime": now - 3500, "status": "unable to open chunk store"},
				{"upid": "u2", "worker_type": "verificationjob", "starttime": now - 3600, "endtime": now - 3500, "status": "WARNINGS: 1"},
				{"upid": "u3", "worker_type": "backup", "worker_id": "vm/100", "starttime": now - 200000, "endtime": now - 199000, "status": "connection reset"},
				{"upid": "u4", "worker_type": "prune", "starttime": now - 100, "endtime": now - 90, "status": "OK"}})
		case p == "/resources/status":
			out(200, map[string]any{"failed_remotes": 1, "failed_remotes_list": []map[string]any{{"remote": "bk"}}, "pve_nodes": map[string]any{"online": 2, "offline": 1}})
		case p == "/nodes/localhost/network":
			out(200, []map[string]any{{"iface": "vmbr0", "type": "bridge", "active": 1, "cidr": "10.0.0.5/24"}})
		case p == "/admin/datastore/backup1/snapshots":
			out(200, []map[string]any{{"backup-id": "100", "backup-type": "vm", "password": "hunter2hunter2"}})
		case p == "/pve/remotes/prod/qemu/100/config" && r.URL.RawQuery == "state=active&node=pve1":
			out(200, map[string]any{"name": "web", "net0": "virtio=BC:24:11:AA:BB:CC,bridge=vmbr0,tag=10"})
		case p == "/pve/remotes/prod/lxc/200/config":
			out(200, map[string]any{"net0": "name=eth0,bridge=vmbr0,ip=10.9.0.20/24"})
		case p == "/resources/list":
			out(200, []map[string]any{
				{"remote": "prod", "resources": []map[string]any{
					{"type": "pve-node", "id": "remote/prod/node/pve1", "node": "pve1", "status": "online", "maxcpu": 16, "maxmem": 34359738368},
					{"type": "pve-qemu", "id": "remote/prod/guest/100", "vmid": 100, "name": "web", "node": "pve1", "status": "running", "cpu": 0.5, "mem": 4294967296, "maxcpu": 4, "maxmem": 8589934592, "maxdisk": 34359738368, "uptime": 99, "netin": 11, "netout": 22, "tags": []string{"a", "b"}},
					{"type": "pve-lxc", "id": "remote/prod/guest/200", "vmid": 200, "name": "ct", "node": "pve1", "status": "stopped", "template": true},
					{"type": "pve-storage", "id": "remote/prod/storage/pve1/local", "storage": "local"}}},
				{"remote": "pbs1", "resources": []map[string]any{{"type": "pbs-node", "id": "remote/pbs1/node/localhost", "name": "localhost"}, {"type": "pbs-datastore", "name": "d"}}},
				{"remote": "bk", "error": "connection refused"}})
		case p == "/remotes/remote":
			out(200, []map[string]any{{"id": "prod", "type": "pve"}, {"id": "bk", "type": "pbs"}})
		case p == "/pve/remotes/prod/qemu":
			out(200, []map[string]any{{"vmid": 100, "name": "web"}})
		case p == "/admin/datastore/backup1/gc" && r.Method == "POST":
			out(200, pbsUPID)
		case strings.HasSuffix(p, "/tasks/"+pbsUPID+"/status"), strings.HasSuffix(p, "/tasks/"+url.PathEscape(pbsUPID)+"/status"):
			st.polls++
			if st.polls < 2 {
				out(200, map[string]any{"status": "running"})
			} else {
				out(200, map[string]any{"status": "stopped", "exitstatus": "OK"})
			}
		case p == "/config/sync/job1" && r.Method == "PUT":
			out(200, nil)
		case p == "/config/sync/job1":
			out(200, map[string]any{"id": "job1", "schedule": "daily"})
		case p == "/pve/remotes/prod/qemu/100" && r.Method == "DELETE":
			out(200, nil)
		case p == "/pve/remotes/prod/qemu/100" && r.Method == "GET":
			out(200, map[string]any{})
		case p == "/pve/remotes/prod/qemu/100/start" && r.Method == "POST":
			out(200, "prod!"+pbsUPID)
		default:
			t.Errorf("unexpected %s %s", r.Method, r.URL)
			out(404, nil)
		}
	}))
	t.Cleanup(srv.Close)
	pxTaskNow = 1
	h, port, _ := net.SplitHostPort(srv.Listener.Addr().String())
	pn, _ := strconv.Atoi(port)
	return Device{Name: "x", Platform: st.product, Address: h, Port: pn, Insecure: true}
}

func openPx(t *testing.T, platform string, st *pxState, c Credential) Driver {
	t.Helper()
	st.product = platform
	d := pxStub(t, st)
	drv, err := Open(d, c)
	if err != nil {
		t.Fatal(err)
	}
	return drv
}

func TestPBSRead(t *testing.T) {
	st := &pxState{prefix: "PBSAPIToken", secret: "SEC"}
	drv := openPx(t, "pbs", st, Credential{Name: "a", Token: "root@pam!nd:SEC"})
	ctx := context.Background()
	f, err := drv.Facts(ctx)
	if err != nil || f.OSVersion != "3.2-6" || f.UptimeS != 1234 || !strings.Contains(f.Model, "2 datastore") {
		t.Fatalf("facts: %+v %v", f, err)
	}
	ifs, err := drv.Interfaces(ctx)
	if err != nil || len(ifs) != 1 || ifs[0].Name != "vmbr0" || ifs[0].Addresses[0] != "10.0.0.5/24" {
		t.Fatalf("interfaces: %+v %v", ifs, err)
	}
	out, err := drv.Show(ctx, "show snapshots store=backup1")
	if err != nil || !strings.Contains(out, "backup-id") || strings.Contains(out, "hunter2") {
		t.Fatalf("show: %q %v", out, err)
	}
	for _, bad := range []string{"show snapshots", "show snapshots store=a/b", "show nothing", "show version x=1", "version"} {
		if _, err := drv.Show(ctx, bad); err == nil {
			t.Errorf("%q accepted", bad)
		}
	}
	// the user name and token ID as the user name, the secret as the token
	st2 := &pxState{prefix: "PBSAPIToken", secret: "SEC"}
	d2 := openPx(t, "pbs", st2, Credential{Name: "b", Username: "root@pam!nd", Token: "SEC"})
	if _, err := d2.Facts(ctx); err != nil {
		t.Fatalf("token as user name and secret: %v", err)
	}
	if _, err := Open(Device{Name: "x", Platform: "pbs", Address: "127.0.0.1"}, Credential{Name: "c"}); err == nil {
		t.Fatal("no login accepted")
	}
}

func TestPBSTicketLogin(t *testing.T) {
	st := &pxState{cookie: "PBSAuthCookie"}
	drv := openPx(t, "pbs", st, Credential{Name: "a", Username: "admin@pbs", Password: "S3CRET"})
	if _, err := drv.Facts(context.Background()); err != nil || st.logins != 1 {
		t.Fatalf("ticket login: %v (%d logins)", err, st.logins)
	}
	if rc, _ := drv.(RawChanger); rc != nil {
		if _, err := rc.RawChange(context.Background(), Raw{Method: "POST", Path: "/admin/datastore/backup1/gc", Body: `{}`}, false); err != nil {
			t.Fatalf("a write with a ticket needs the CSRF token: %v", err)
		}
	}
}

func TestPBSAPIGet(t *testing.T) {
	st := &pxState{prefix: "PBSAPIToken", secret: "SEC"}
	a := openPx(t, "pbs", st, Credential{Name: "a", Token: "root@pam!nd:SEC"}).(APIer)
	ctx := context.Background()
	for _, ok := range []string{"/version", "/api2/json/version", "/status/datastore-usage", "/admin/datastore/backup1/snapshots"} {
		if _, _, err := a.APIGet(ctx, ok); err != nil {
			t.Errorf("%s: %v", ok, err)
		}
	}
	before := len(st.gets)
	for _, bad := range []string{"/access/users", "/access/ticket", "/nodes/localhost/termproxy", "/admin/datastore/b/pxar-file-download", "/admin/datastore/b/download", "/config/tape-encryption-keys",
		"/../access", "version", "/nodes/a b", "/version?%zz"} {
		if _, _, err := a.APIGet(ctx, bad); err == nil {
			t.Errorf("%s read", bad)
		}
	}
	if len(st.gets) != before {
		t.Errorf("a refused path reached PBS: %v", st.gets[before:])
	}
}

func TestPBSChange(t *testing.T) {
	st := &pxState{prefix: "PBSAPIToken", secret: "SEC"}
	rc := openPx(t, "pbs", st, Credential{Name: "a", Token: "root@pam!nd:SEC"}).(RawChanger)
	ctx := context.Background()
	for _, bad := range []Raw{
		{Method: "POST", Path: "/access/users", Body: `{}`},
		{Method: "PUT", Path: "/access/acl", Body: `{}`},
		{Method: "POST", Path: "/nodes/localhost/status", Body: `{"command":"shutdown"}`},
		{Method: "POST", Path: "/nodes/localhost/services/proxmox-backup-proxy/stop", Body: `{}`},
		{Method: "POST", Path: "/nodes/localhost/certificates/custom", Body: `{}`},
		{Method: "POST", Path: "/nodes/localhost/disks/wipedisk", Body: `{}`},
		{Method: "DELETE", Path: "/admin/datastore/backup1/snapshots"},
		{Method: "DELETE", Path: "/admin/datastore/backup1/groups"},
		{Method: "DELETE", Path: "/config/datastore/backup1"},
		{Method: "POST", Path: "/admin/datastore/backup1/prune-datastore", Body: `{"keep-last":1}`},
		{Method: "POST", Path: "/admin/prune/job1/run", Body: `{}`},
		{Method: "POST", Path: "/admin/sync/job1/run", Body: `{"remove-vanished":true}`},
		{Method: "POST", Path: "/version", Body: `{}`},
		{Method: "PUT", Path: "/config/sync/job1?x=1", Body: `{}`},
		{Method: "PUT", Path: "/config/sync/job1", Body: `{bad`},
		{Method: "PUT", Path: "/config/sync/job1"},
		{Method: "GET", Path: "/version"},
	} {
		if _, err := rc.RawChange(ctx, bad, false); err == nil {
			t.Errorf("%+v accepted", bad)
		}
	}
	if len(st.writes) != 0 {
		t.Fatalf("a refused change was sent: %v", st.writes)
	}
	r, err := rc.RawChange(ctx, Raw{Method: "PUT", Path: "/config/sync/job1", Body: `{"schedule":"hourly"}`}, true)
	if err != nil || r.Applied || !strings.Contains(r.Before, "daily") || len(st.writes) != 0 {
		t.Fatalf("dry run: %+v %v %v", r, err, st.writes)
	}
	if r, err = rc.RawChange(ctx, Raw{Method: "PUT", Path: "/api2/json/config/sync/job1", Body: `{"schedule":"hourly"}`}, false); err != nil || !r.Applied {
		t.Fatalf("put: %+v %v", r, err)
	}
	r, err = rc.RawChange(ctx, Raw{Method: "POST", Path: "/admin/datastore/backup1/gc", Body: `{}`}, false)
	if err != nil || !r.Applied || !strings.Contains(r.Answer, "ended: OK") || st.polls < 2 {
		t.Fatalf("task: %+v %v (%d polls)", r, err, st.polls)
	}
	if _, err := rc.RawChange(ctx, Raw{Method: "POST", Path: "/admin/datastore/backup1/prune-datastore", Body: `{"dry-run": true, "keep-last":1}`}, true); err != nil {
		t.Errorf("a dry-run prune: %v", err)
	}
}

func TestPDMReadAndChange(t *testing.T) {
	st := &pxState{prefix: "PDMAPIToken", secret: "SEC"}
	drv := openPx(t, "pdm", st, Credential{Name: "a", Token: "root@pam!nd:SEC"})
	ctx := context.Background()
	f, err := drv.Facts(ctx)
	if err != nil || f.OSVersion != "3.2-6" || !strings.Contains(f.Model, "2 remote") {
		t.Fatalf("facts: %+v %v", f, err)
	}
	out, err := drv.Show(ctx, "show pve-qemu remote=prod")
	if err != nil || !strings.Contains(out, "web") {
		t.Fatalf("show: %q %v", out, err)
	}
	if _, err := drv.Show(ctx, "show pve-qemu"); err == nil {
		t.Error("a per-remote read without remote= accepted")
	}
	a := drv.(APIer)
	if _, _, err := a.APIGet(ctx, "/remotes/remote"); err != nil {
		t.Fatal(err)
	}
	if _, _, err := a.APIGet(ctx, "/access/users"); err == nil {
		t.Error("/access read")
	}
	rc := drv.(RawChanger)
	for _, bad := range []Raw{
		{Method: "DELETE", Path: "/remotes/remote/prod"},
		{Method: "POST", Path: "/pve/remotes/prod/qemu/100/remote-migrate", Body: `{}`},
		{Method: "POST", Path: "/pve/remotes/prod/qemu/100/snapshot/s1/rollback", Body: `{}`},
		{Method: "POST", Path: "/access/users", Body: `{}`},
		{Method: "POST", Path: "/nodes/localhost/status", Body: `{}`},
	} {
		if _, err := rc.RawChange(ctx, bad, false); err == nil {
			t.Errorf("%+v accepted", bad)
		}
	}
	// a guest is deleted, with its disks when the body says so; a remote is not
	if r, err := rc.RawChange(ctx, Raw{Method: "DELETE", Path: "/pve/remotes/prod/qemu/100", Body: `{"purge":1}`}, false); err != nil || !r.Applied {
		t.Errorf("delete a guest: %+v %v", r, err)
	}
	r, err := rc.RawChange(ctx, Raw{Method: "POST", Path: "/pve/remotes/prod/qemu/100/start", Body: `{}`}, false)
	if err != nil || !r.Applied || !strings.Contains(r.Note, "task was started") {
		t.Fatalf("start: %+v %v", r, err)
	}
}

func TestPxmxDefaultPorts(t *testing.T) {
	if DefaultPort("pbs") != 8007 || DefaultPort("pdm") != 8443 {
		t.Fatal("ports")
	}
}

// Backup Server's /admin tree and a datastore called "backup" are read over MCP and by the driver; the places of accounts, consoles and the
// backup protocol are not.
func TestPBSPathsAndDatastoreNames(t *testing.T) {
	for _, plat := range []string{"pbs", "pdm", "proxmox"} {
		if err := CheckAPIPathMCPFor(plat, "/admin/datastore/backup/snapshots"); err != nil {
			t.Errorf("%s: the MCP check refuses a datastore tree: %v", plat, err)
		}
	}
	p := &pxmx{spec: pbsSpec}
	for _, ok := range []string{"/admin/datastore", "/admin/datastore/backup/status", "/admin/datastore/backup/snapshots", "/config/datastore/backup",
		"/admin/gc", "/admin/sync", "/status/datastore-usage", "/nodes/localhost/tasks?errors=1", "/config/remote/access"} {
		if _, err := p.read(ok); err != nil {
			t.Errorf("read %s: %v", ok, err)
		}
	}
	for _, no := range []string{"/access/users", "/backup", "/admin/datastore/s1/download", "/nodes/localhost/termproxy", "/admin/datastore/s1/pxar-file-download", "/tfa"} {
		if _, err := p.read(no); err == nil {
			t.Errorf("read %s is allowed", no)
		}
	}
	// a change: a datastore called backup is changed like any other, the backup protocol and downloads are not
	if err := p.rawGuard("POST", "/admin/datastore/backup/gc"); err != nil {
		t.Errorf("a datastore called backup: %v", err)
	}
	for _, no := range []string{"/access/users", "/backup", "/admin/datastore/s1/download"} {
		if err := p.rawGuard("POST", no); err == nil {
			t.Errorf("change %s is allowed", no)
		}
	}
}

func TestPDMInventory(t *testing.T) {
	st := &pxState{prefix: "PDMAPIToken", secret: "SEC"}
	drv := openPx(t, "pdm", st, Credential{Name: "a", Token: "root@pam!nd:SEC"})
	inv, err := drv.(Inventorier).Inventory(context.Background())
	if err != nil || len(inv) != 5 || inv[0].Class != "Remote" || inv[0].Status != "unreachable" || inv[2].Class != "Node" || inv[2].Name != "pve1" || inv[2].Host != "prod/pve1" ||
		inv[1].Class != "Backup Server" || inv[3].Class != "VM" || inv[3].Index != "qemu/prod/100" || inv[3].Mem != 8<<30 || inv[4].Class != "LXC template" || inv[4].IP != "10.9.0.20" || inv[3].IP != "" {
		t.Fatalf("inventory %+v %v", inv, err)
	}
}

func TestPDMGuest(t *testing.T) {
	st := &pxState{prefix: "PDMAPIToken", secret: "SEC"}
	ctx := context.Background()
	st.product = "pdm"
	d := pxStub(t, st)
	d.Options = map[string]string{"remote": "prod", "vmid": "100"}
	cred := Credential{Name: "a", Token: "root@pam!nd:SEC"}
	openPxDev := func(t *testing.T, d Device, _ *pxState, c Credential) Driver {
		drv, err := Open(d, c)
		if err != nil {
			t.Fatal(err)
		}
		return drv
	}
	drv := openPxDev(t, d, st, cred)
	f, err := drv.Facts(ctx)
	if err != nil || f.Hostname != "web" || f.Serial != "100" || f.UptimeS != 99 || f.Model != "VM on prod/pve1, 4 CPU, 8.0 GB" {
		t.Fatalf("facts %+v %v", f, err)
	}
	r, err := drv.(Resourcer).Resources(ctx)
	if err != nil || r.CPU == nil || r.CPU.Now != 50 || len(r.Memory) != 1 || r.Memory[0].UsedPercent != 50 || r.Sensors[0].State != "ok" {
		t.Errorf("resources %+v %v", r, err)
	}
	ps, err := drv.(Porter).Ports(ctx)
	if err != nil || len(ps) != 1 || ps[0].Counters.InOctets != 11 || ps[0].Counters.OutOctets != 22 {
		t.Errorf("ports %+v %v", ps, err)
	}
	ifs, err := drv.Interfaces(ctx)
	if err != nil || len(ifs) != 1 || ifs[0].MAC != "bc:24:11:aa:bb:cc" || ifs[0].Description != "bridge vmbr0 VLAN 10" {
		t.Errorf("interfaces %+v %v", ifs, err)
	}
	if _, err := drv.(Inventorier).Inventory(ctx); err != ErrUnsupported {
		t.Errorf("a guest has no list: %v", err)
	}
	d.Options["vmid"] = "200"
	drv = openPxDev(t, d, st, Credential{Name: "a", Token: "root@pam!nd:SEC"})
	if a, err := drv.(AlertReporter).ActiveAlerts(ctx); err != nil || len(a) != 0 { // a template is not an alert
		t.Errorf("template alerts %v %v", a, err)
	}
	d.Options["vmid"] = "999"
	drv = openPxDev(t, d, st, Credential{Name: "a", Token: "root@pam!nd:SEC"})
	if _, err := drv.Facts(ctx); err == nil || !strings.Contains(err.Error(), "no VM or container 999") {
		t.Errorf("missing: %v", err)
	}
	d.Options = map[string]string{"remote": "bk"}
	if _, err := newPDM(d, Credential{Name: "a", Token: "root@pam!nd:SEC"}); err == nil {
		t.Errorf("remote without vmid was taken")
	}
}
