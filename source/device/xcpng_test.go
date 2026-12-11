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
)

const (
	xcVM1 = "11111111-2222-3333-4444-555555555555"
	xcVM2 = "aaaaaaaa-bbbb-cccc-dddd-eeeeeeeeeeee"
)

type xcState struct {
	mu     sync.Mutex
	calls  []string
	params map[string][]any
	logins int
	expire bool // the next call with S1 answers SESSION_INVALID
}

func (s *xcState) seen(m string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, c := range s.calls {
		if c == m {
			return true
		}
	}
	return false
}

// xcStub is a pool master: login root/pw gives S1 (S2 after an expiry).
func xcStub(t *testing.T, st *xcState) Device {
	t.Helper()
	st.params = map[string][]any{}
	type J = map[string]any
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/jsonrpc" || r.Method != "POST" {
			w.WriteHeader(404)
			return
		}
		b, _ := io.ReadAll(r.Body)
		var q struct {
			Method string `json:"method"`
			Params []any  `json:"params"`
		}
		json.Unmarshal(b, &q)
		st.mu.Lock()
		st.calls = append(st.calls, q.Method)
		st.params[q.Method] = q.Params
		st.mu.Unlock()
		send := func(v any) { json.NewEncoder(w).Encode(J{"jsonrpc": "2.0", "id": 1, "result": v}) }
		fail := func(code string, args ...any) {
			json.NewEncoder(w).Encode(J{"jsonrpc": "2.0", "id": 1, "error": J{"code": 1, "message": code, "data": args}})
		}
		if q.Method == "session.login_with_password" {
			if len(q.Params) < 2 || q.Params[0] != "root" || q.Params[1] != "pw" {
				fail("SESSION_AUTHENTICATION_FAILED", "root", "bad")
				return
			}
			st.mu.Lock()
			st.logins++
			n := st.logins
			st.mu.Unlock()
			send("OpaqueRef:session-" + strconv.Itoa(n))
			return
		}
		if q.Method == "session.logout" {
			send(nil)
			return
		}
		sess, _ := q.Params[0].(string)
		st.mu.Lock()
		if st.expire && sess == "OpaqueRef:session-1" {
			st.expire = false
			st.mu.Unlock()
			fail("SESSION_INVALID", sess)
			return
		}
		st.mu.Unlock()
		arg := ""
		if len(q.Params) > 1 {
			arg, _ = q.Params[1].(string)
		}
		switch q.Method {
		case "pool.get_all":
			send([]string{"OpaqueRef:pool"})
		case "pool.get_all_records":
			send(J{"OpaqueRef:pool": J{"uuid": "pppp", "name_label": "prod-pool", "master": "OpaqueRef:h1", "other_config": J{"secret": "x"}}})
		case "host.get_record":
			send(J{"name_label": "xcp1", "software_version": J{"product_brand": "XCP-ng", "product_version": "8.3.0", "build_number": "release/yangtze/master/7"}})
		case "host.get_all_records":
			send(J{"OpaqueRef:h1": J{"uuid": "h1uuid", "name_label": "xcp1", "address": "10.0.0.1", "enabled": true, "metrics": "OpaqueRef:hm1", "cpu_info": J{"cpu_count": "16"}, "other_config": J{"x": "y"}},
				"OpaqueRef:h2": J{"uuid": "h2uuid", "name_label": "xcp2", "address": "10.0.0.2", "enabled": true, "metrics": "OpaqueRef:hm2", "cpu_info": J{"cpu_count": "8"}}})
		case "host_metrics.get_all_records":
			send(J{"OpaqueRef:hm1": J{"live": true, "memory_total": "34359738368", "memory_free": "17179869184"}, "OpaqueRef:hm2": J{"live": false, "memory_total": "0", "memory_free": "0"}})
		case "SR.get_all_records":
			send(J{"OpaqueRef:sr1": J{"name_label": "Local", "type": "lvm", "physical_size": "1000", "physical_utilisation": "950"}, "OpaqueRef:sr2": J{"name_label": "DVD drives", "type": "udev", "physical_size": "0"}})
		case "VM.get_all_records":
			send(J{
				"OpaqueRef:vm1": J{"uuid": xcVM1, "name_label": "web01", "power_state": "Running", "resident_on": "OpaqueRef:h1", "VCPUs_max": "4", "memory_dynamic_max": "8589934592", "guest_metrics": "OpaqueRef:gm1", "tags": []any{"prod", "web"}},
				"OpaqueRef:vm2": J{"uuid": xcVM2, "name_label": "db01", "power_state": "Halted", "resident_on": "OpaqueRef:NULL", "VCPUs_max": "2", "memory_dynamic_max": "4294967296"},
				"OpaqueRef:tp":  J{"uuid": "t", "name_label": "Debian template", "is_a_template": true, "power_state": "Halted"},
				"OpaqueRef:dom": J{"uuid": "d", "name_label": "Control domain", "is_control_domain": true, "power_state": "Running"}})
		case "VM_guest_metrics.get_all_records":
			send(J{"OpaqueRef:gm1": J{"networks": J{"0/ip": "10.1.0.5", "0/ipv4/0": "10.1.0.5", "0/ipv6/0": "fd00::5", "0/ipv6/1": "fe80::1"}}})
		case "VM.get_by_uuid":
			switch arg {
			case xcVM1:
				send("OpaqueRef:vm1")
			case xcVM2:
				send("OpaqueRef:vm2")
			default:
				fail("UUID_INVALID", "VM", arg)
			}
		case "VM.get_by_name_label":
			if arg == "web01" {
				send([]string{"OpaqueRef:vm1"})
			} else {
				send([]string{})
			}
		case "VM.get_record":
			if arg == "OpaqueRef:vm1" {
				send(J{"uuid": xcVM1, "name_label": "web01", "power_state": "Running", "VCPUs_max": "4", "memory_dynamic_max": "8589934592", "guest_metrics": "OpaqueRef:gm1", "metrics": "OpaqueRef:vmm1", "other_config": J{"cloud": "SECRETDATA"}})
			} else {
				send(J{"uuid": xcVM2, "name_label": "db01", "power_state": "Halted", "VCPUs_max": "2", "memory_dynamic_max": "4294967296", "guest_metrics": "OpaqueRef:NULL", "metrics": "OpaqueRef:NULL"})
			}
		case "VM_guest_metrics.get_record":
			send(J{"os_version": J{"name": "Debian GNU/Linux 12 (bookworm)"}, "networks": J{"0/ip": "10.1.0.5", "0/ipv4/0": "10.1.0.5", "0/ipv6/0": "fd00::5", "0/ipv6/1": "fe80::1"}})
		case "VM_metrics.get_record":
			send(J{"start_time": "20200101T00:00:00Z", "memory_actual": "4294967296"})
		case "VIF.get_all_records":
			send(J{"OpaqueRef:vif1": J{"VM": "OpaqueRef:vm1", "device": "0", "MAC": "AA:BB:CC:00:00:01", "network": "OpaqueRef:n1", "currently_attached": true},
				"OpaqueRef:vif2": J{"VM": "OpaqueRef:other", "device": "0", "MAC": "AA:BB:CC:00:00:09", "network": "OpaqueRef:n1"}})
		case "network.get_all_records":
			send(J{"OpaqueRef:n1": J{"name_label": "Pool-wide network 0"}})
		case "VM.clean_shutdown", "VM.start":
			send(nil)
		default:
			t.Errorf("unexpected call %s", q.Method)
			fail("MESSAGE_METHOD_UNKNOWN", q.Method)
		}
	}))
	t.Cleanup(srv.Close)
	host, ps, _ := net.SplitHostPort(srv.Listener.Addr().String())
	port, _ := strconv.Atoi(ps)
	return Device{Name: "xcp", Platform: "xcpng", Address: host, Port: port, Insecure: true}
}

var xcCred = Credential{Name: "x", Username: "root", Password: "pw"}

func TestXCPng(t *testing.T) {
	st := &xcState{}
	d := xcStub(t, st)
	ctx := context.Background()
	drv, err := Open(d, xcCred)
	if err != nil {
		t.Fatal(err)
	}
	f, err := drv.Facts(ctx)
	if err != nil || f.Hostname != "prod-pool" || f.Vendor != "XCP-ng" || f.OSVersion != "8.3.0 build release/yangtze/master/7" || f.Model != "pool of 2 host(s)" {
		t.Fatalf("facts %+v %v", f, err)
	}
	if st.logins != 1 {
		t.Errorf("logins %d", st.logins)
	}
	ifs, err := drv.Interfaces(ctx)
	if err != nil || len(ifs) != 2 || ifs[0].Name != "xcp1" || !*ifs[0].OperUp || *ifs[1].OperUp {
		t.Fatalf("interfaces %+v %v", ifs, err)
	}
	al, err := drv.(AlertReporter).ActiveAlerts(ctx)
	if err != nil || len(al) != 2 || al[0] != "host xcp2 is down" || al[1] != "storage Local is 95% full" {
		t.Errorf("alerts %v %v", al, err)
	}
	r, err := drv.(Resourcer).Resources(ctx)
	if err != nil || len(r.Memory) != 1 || r.Memory[0].UsedPercent != 50 || len(r.Storage) != 1 || r.Storage[0].UsedPercent != 95 {
		t.Errorf("resources %+v %v", r, err)
	}
	inv, err := drv.(Inventorier).Inventory(ctx)
	if err != nil || len(inv) != 4 || inv[0].Class != "Host" || inv[0].CPUs != 16 || inv[1].Status != "down" || inv[2].Name != "db01" || inv[3].Name != "web01" {
		t.Fatalf("inventory %+v %v", inv, err)
	}
	w := inv[3]
	if w.Index != "vm/"+xcVM1 || w.Host != "xcp1" || w.Status != "running" || w.IP != "10.1.0.5" || w.CPUs != 4 || w.Mem != 8<<30 || w.Tags != "prod web" {
		t.Errorf("web01 %+v", w)
	}
	// the session ends: the driver signs in again and the call goes through
	st.expire = true
	out, err := drv.Show(ctx, "show vms state=running")
	if err != nil || !strings.Contains(out, "web01") || strings.Contains(out, "db01") || strings.Contains(out, "template") || st.logins != 2 {
		t.Fatalf("show vms: %v logins %d\n%s", err, st.logins, out)
	}
	out, err = drv.Show(ctx, "show vm web01")
	if err != nil || !strings.Contains(out, "Debian GNU/Linux 12") || strings.Contains(out, "SECRETDATA") {
		t.Errorf("show vm: %v\n%s", err, out)
	}
	if _, err := drv.Show(ctx, "show vm nope"); err == nil {
		t.Errorf("an unknown vm was found")
	}
	if out, err = drv.Show(ctx, "show pool"); err != nil || strings.Contains(out, `"secret"`) {
		t.Errorf("show pool: %v\n%s", err, out)
	}
	api := drv.(APIer)
	v, _, err := api.APIGet(ctx, "/VM.get_record?arg=OpaqueRef:vm1")
	if err != nil || strings.Contains(toJSON(v), "SECRETDATA") || !strings.Contains(toJSON(v), "web01") {
		t.Errorf("api get: %v %s", err, toJSON(v))
	}
	for _, bad := range []string{"/session.get_all_records", "/user.get_all_records", "/secret.get_all_records", "/VM.start", "/VM.destroy", "VM.get_all", "/VM/get_all", "/VM.get_all_records?x=1", "/foo.get_all"} {
		if _, _, err := api.APIGet(ctx, bad); err == nil {
			t.Errorf("api get %q was allowed", bad)
		}
	}
	if c, err := api.APICatalog(ctx); err != nil || !strings.Contains(toJSON(c), "VM.get_all_records") {
		t.Errorf("catalog %v", err)
	}
	drv.Close(ctx)
	if !st.seen("session.logout") {
		t.Errorf("no logout")
	}
}

func TestXCPngLoginRefused(t *testing.T) {
	st := &xcState{}
	d := xcStub(t, st)
	drv, _ := Open(d, Credential{Name: "x", Username: "root", Password: "bad"})
	if _, err := drv.Facts(context.Background()); err == nil || !strings.Contains(err.Error(), "sign-in refused") {
		t.Errorf("login: %v", err)
	}
}

func TestXCPngGuest(t *testing.T) {
	st := &xcState{}
	d := xcStub(t, st)
	ctx := context.Background()
	d.Options = map[string]string{"vm": strings.ToUpper(xcVM1)}
	g, err := Open(d, xcCred)
	if err != nil {
		t.Fatal(err)
	}
	f, err := g.Facts(ctx)
	if err != nil || f.Hostname != "web01" || f.Serial != xcVM1 || f.OSVersion != "Debian GNU/Linux 12 (bookworm)" || f.Model != "VM, 4 vCPU, 8.0 GB" || f.UptimeS < 3e7 {
		t.Fatalf("facts %+v %v", f, err)
	}
	r, err := g.(Resourcer).Resources(ctx)
	if err != nil || len(r.Memory) != 1 || r.Memory[0].UsedPercent != 50 || r.Sensors[0].State != "ok" {
		t.Errorf("resources %+v %v", r, err)
	}
	ifs, err := g.Interfaces(ctx)
	if err != nil || len(ifs) != 1 || ifs[0].Name != "vif0" || ifs[0].MAC != "aa:bb:cc:00:00:01" || ifs[0].Description != "Pool-wide network 0" || !*ifs[0].OperUp ||
		len(ifs[0].Addresses) != 2 || ifs[0].Addresses[0] != "10.1.0.5" || ifs[0].Addresses[1] != "fd00::5" {
		t.Errorf("interfaces %+v %v", ifs, err)
	}
	if _, err := g.(Inventorier).Inventory(ctx); err != ErrUnsupported {
		t.Errorf("a machine has no list: %v", err)
	}
	d.Options["vm"] = xcVM2
	g, _ = Open(d, xcCred)
	if a, _ := g.(AlertReporter).ActiveAlerts(ctx); len(a) != 1 || !strings.Contains(a[0], "stopped") {
		t.Errorf("alerts %v", a)
	}
	if r, _ := g.(Resourcer).Resources(ctx); len(r.Sensors) != 1 || r.Sensors[0].State != "bad" || len(r.Memory) != 0 {
		t.Errorf("stopped %+v", r)
	}
	d.Options["vm"] = "99999999-2222-3333-4444-555555555555"
	g, _ = Open(d, xcCred)
	if _, err := g.Facts(ctx); err == nil || !strings.Contains(err.Error(), "no virtual machine") {
		t.Errorf("missing: %v", err)
	}
	d.Options["vm"] = "../x"
	if _, err := Open(d, xcCred); err == nil {
		t.Errorf("a bad vm was taken")
	}
}

func TestXCPngChange(t *testing.T) {
	st := &xcState{}
	d := xcStub(t, st)
	ctx := context.Background()
	drv, _ := Open(d, xcCred)
	rc := drv.(RawChanger)
	res, err := rc.RawChange(ctx, Raw{Method: "POST", Path: "/VM.clean_shutdown", Body: `["` + xcVM1 + `"]`}, true)
	if err != nil || res.Applied || !res.DryRun || st.seen("VM.clean_shutdown") {
		t.Fatalf("dry run: %+v %v", res, err)
	}
	res, err = rc.RawChange(ctx, Raw{Method: "POST", Path: "/VM.clean_shutdown", Body: `["` + xcVM1 + `"]`}, false)
	if err != nil || !res.Applied || st.params["VM.clean_shutdown"][1] != "OpaqueRef:vm1" {
		t.Fatalf("change: %+v %v %v", res, err, st.params["VM.clean_shutdown"])
	}
	for _, r := range []Raw{
		{Method: "GET", Path: "/VM.clean_shutdown"},
		{Method: "POST", Path: "/session.logout_subject_identifier"},
		{Method: "POST", Path: "/user.create", Body: `[]`},
		{Method: "POST", Path: "/secret.create", Body: `[]`},
		{Method: "POST", Path: "/VM.get_all_records"},
		{Method: "POST", Path: "/VM.start", Body: `{not json`},
		{Method: "POST", Path: "/VM/start"},
		{Method: "POST", Path: "/VM.start", Lines: []string{"x"}},
	} {
		if _, err := rc.RawChange(ctx, r, false); err == nil {
			t.Errorf("%+v was allowed", r)
		}
	}
	SetGuards(true)
	defer SetGuards(false)
	if _, err := rc.RawChange(ctx, Raw{Method: "POST", Path: "/VM.destroy", Body: `["` + xcVM1 + `"]`}, false); err == nil {
		t.Errorf("a destroy was allowed with the guards on")
	}
	if _, err := rc.RawChange(ctx, Raw{Method: "POST", Path: "/VM.start", Body: `["` + xcVM1 + `", false, false]`}, false); err != nil {
		t.Errorf("a start was refused: %v", err)
	}
}
