package device

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"testing"
)

// fakeVLAN is a port the runner can read and change.
type fakeVLAN struct {
	mode     string
	vlan     int
	vlans    map[int]bool
	sent     []Raw
	takes    bool // the change takes (the port holds the VLAN afterwards)
	failSend error
}

func (f *fakeVLAN) nameOK(p string) error { return ifaceNameOK(p) }
func (f *fakeVLAN) read(context.Context, string) (vlanPort, error) {
	return vlanPort{Mode: f.mode, VLAN: f.vlan}, nil
}
func (f *fakeVLAN) has(_ context.Context, v int) (bool, error) { return f.vlans[v], nil }
func (f *fakeVLAN) raw(p string, v int, _ vlanPort) (Raw, error) {
	return Raw{Lines: []string{"interface " + p, fmt.Sprintf("vlan %02d", v)}}, nil
}
func (f *fakeVLAN) RawChange(_ context.Context, r Raw, _ bool) (RawResult, error) {
	f.sent = append(f.sent, r)
	if f.failSend != nil {
		return RawResult{}, f.failSend
	}
	if f.takes || len(f.sent) > 1 { // the second send is the way back
		fmt.Sscanf(r.Lines[1], "vlan %d", &f.vlan)
	}
	return RawResult{Applied: true}, nil
}

func TestAccessVLANChangesAnAccessPort(t *testing.T) {
	f := &fakeVLAN{mode: "access", vlan: 10, vlans: map[int]bool{10: true, 20: true}, takes: true}
	res, err := runAccessVLAN(context.Background(), f, "Ethernet1", 20, false)
	if err != nil || !res.Applied || len(res.Changes) != 1 || res.Changes[0].Before != "10" || res.Changes[0].After != "20" {
		t.Fatalf("%+v %v", res, err)
	}
	if len(f.sent) != 1 {
		t.Fatalf("sent %d", len(f.sent))
	}
	// already there: nothing is sent
	f.sent = nil
	res, err = runAccessVLAN(context.Background(), f, "Ethernet1", 20, false)
	if err != nil || len(res.Unchanged) != 1 || len(f.sent) != 0 {
		t.Fatalf("%+v %v %d", res, err, len(f.sent))
	}
}

func TestAccessVLANDryRunSendsNothing(t *testing.T) {
	f := &fakeVLAN{mode: "access", vlan: 10, vlans: map[int]bool{20: true}}
	res, err := runAccessVLAN(context.Background(), f, "Ethernet1", 20, true)
	if err != nil || !res.DryRun || res.Applied || len(res.Changes) != 1 || len(f.sent) != 0 {
		t.Fatalf("%+v %v", res, err)
	}
}

// Only an access port is changed; a trunk, a routed port or what is no switchport is refused with nothing sent.
func TestAccessVLANRefusesWhatIsNotAnAccessPort(t *testing.T) {
	for _, mode := range []string{"trunk", "routed", "native-untagged", "dot1q-tunnel", ""} {
		f := &fakeVLAN{mode: mode, vlan: 10, vlans: map[int]bool{20: true}, takes: true}
		_, err := runAccessVLAN(context.Background(), f, "Ethernet1", 20, false)
		if err == nil || !strings.Contains(err.Error(), "not an access port") || len(f.sent) != 0 {
			t.Errorf("mode %q: %v sent %d", mode, err, len(f.sent))
		}
	}
}

func TestAccessVLANRefusesAMissingOrBadVLAN(t *testing.T) {
	f := &fakeVLAN{mode: "access", vlan: 10, vlans: map[int]bool{10: true}, takes: true}
	for _, v := range []int{0, 4095, -1} {
		if _, err := runAccessVLAN(context.Background(), f, "Ethernet1", v, false); err == nil {
			t.Errorf("VLAN %d went through", v)
		}
	}
	if _, err := runAccessVLAN(context.Background(), f, "Ethernet1", 30, false); err == nil || !strings.Contains(err.Error(), "not on the device") {
		t.Errorf("a VLAN the device does not have: %v", err)
	}
	if _, err := runAccessVLAN(context.Background(), f, "Ethernet1;reload", 20, false); err == nil {
		t.Error("a port name with a command in it")
	}
	if len(f.sent) != 0 {
		t.Fatalf("sent %d", len(f.sent))
	}
}

// A change that does not read back is set again to the old VLAN.
func TestAccessVLANPutsTheOldVLANBack(t *testing.T) {
	f := &fakeVLAN{mode: "access", vlan: 10, vlans: map[int]bool{10: true, 20: true}, takes: false}
	res, err := runAccessVLAN(context.Background(), f, "Ethernet1", 20, false)
	if err == nil || !res.RolledBack || res.Applied || len(f.sent) != 2 || f.vlan != 10 {
		t.Fatalf("%+v %v sent %d vlan %d", res, err, len(f.sent), f.vlan)
	}
	f = &fakeVLAN{mode: "access", vlan: 10, vlans: map[int]bool{20: true}, failSend: errors.New("refused")}
	if res, err = runAccessVLAN(context.Background(), f, "Ethernet1", 20, false); err == nil || res.Applied || len(f.sent) != 1 {
		t.Fatalf("a refused change: %+v %v", res, err)
	}
}

func TestVLANPortParsers(t *testing.T) {
	js := func(s string) map[string]any {
		var m map[string]any
		if err := json.Unmarshal([]byte(s), &m); err != nil {
			t.Fatal(err)
		}
		return m
	}
	// AOS-CX
	for _, c := range []struct {
		cfg  string
		want vlanPort
	}{
		{`{"routing":false,"vlan_mode":"access","vlan_tag":{"20":"/rest/v10.10/system/vlans/20"}}`, vlanPort{Mode: "access", VLAN: 20}},
		{`{"routing":false,"vlan_tag":"/rest/v1/system/vlans/30"}`, vlanPort{Mode: "access", VLAN: 30, StrRef: true}},
		{`{"routing":false}`, vlanPort{Mode: "access", VLAN: 1}},
		{`{"routing":false,"vlan_mode":"native-untagged","vlan_tag":{"1":"/rest/v10.10/system/vlans/1"}}`, vlanPort{Mode: "native-untagged", VLAN: 1}},
		{`{"routing":true}`, vlanPort{Mode: "routed", VLAN: 1}},
		{`{}`, vlanPort{Mode: "", VLAN: 1}},
	} {
		if got := cxVLANPort(js(c.cfg)); got != c.want {
			t.Errorf("aoscx %s: %+v, want %+v", c.cfg, got, c.want)
		}
	}
	// EOS
	for _, c := range []struct {
		out  string
		want vlanPort
	}{
		{`{"switchports":{"Ethernet1":{"enabled":true,"switchportInfo":{"mode":"access","accessVlanId":10}}}}`, vlanPort{Mode: "access", VLAN: 10}},
		{`{"switchports":{"Ethernet2":{"enabled":true,"switchportInfo":{"mode":"trunk","accessVlanId":1}}}}`, vlanPort{Mode: "trunk", VLAN: 1}},
		{`{"switchports":{"Ethernet3":{"enabled":false}}}`, vlanPort{Mode: "routed", VLAN: 0}},
		{`{"switchports":{}}`, vlanPort{}},
	} {
		if got := eosVLANPort(js(c.out)); got != c.want {
			t.Errorf("eos %s: %+v, want %+v", c.out, got, c.want)
		}
	}
	// NX-OS
	for _, c := range []struct {
		out  string
		want vlanPort
	}{
		{`{"TABLE_interface":{"ROW_interface":{"interface":"Ethernet1/1","oper_mode":"access","access_vlan":"10"}}}`, vlanPort{Mode: "access", VLAN: 10}},
		{`{"TABLE_interface":{"ROW_interface":{"interface":"Ethernet1/2","oper_mode":"trunk","access_vlan":"1"}}}`, vlanPort{Mode: "trunk", VLAN: 1}},
		{`{"TABLE_interface":{"ROW_interface":{"interface":"Ethernet1/3","switchport":"Disabled"}}}`, vlanPort{Mode: "", VLAN: 0}},
	} {
		if got := nxVLANPort(js(c.out)); got != c.want {
			t.Errorf("nxos %s: %+v, want %+v", c.out, got, c.want)
		}
	}
}

// AOS-CX end to end against a stub of its REST API: read the port, check the VLAN exists, PATCH the tag, read it back.
type cxV struct {
	mu      sync.Mutex
	mode    string
	routing bool
	tag     any // what vlan_tag holds: a map or a reference string
	vlans   map[int]bool
	patches []string
	ignore  bool // a PATCH that is accepted and does nothing
}

func cxVLANStub(t *testing.T, st *cxV) Device {
	t.Helper()
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		st.mu.Lock()
		defer st.mu.Unlock()
		_, below, _ := strings.Cut(strings.TrimPrefix(r.URL.EscapedPath(), "/rest/"), "/")
		below = "/" + below
		switch {
		case below == "/login" && r.Method == http.MethodPost:
			http.SetCookie(w, &http.Cookie{Name: "id", Value: "s", Secure: true, Path: "/"})
		case below == "/logout":
		case below == "/system" && r.Method == http.MethodGet: // the read that must still work after a change
			_ = json.NewEncoder(w).Encode(map[string]any{"hostname": "cx1"})
		case below == "/system/interfaces/1%2F1%2F5" && r.Method == http.MethodGet:
			cfg := map[string]any{"name": "1/1/5", "routing": st.routing}
			if st.mode != "" {
				cfg["vlan_mode"] = st.mode
			}
			if st.tag != nil {
				cfg["vlan_tag"] = st.tag
			}
			_ = json.NewEncoder(w).Encode(cfg)
		case strings.HasPrefix(below, "/system/vlans/") && r.Method == http.MethodGet:
			n, _ := strconv.Atoi(strings.TrimPrefix(below, "/system/vlans/"))
			if !st.vlans[n] {
				w.WriteHeader(404)
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"id": n})
		case below == "/system/interfaces/1%2F1%2F5" && r.Method == http.MethodPatch:
			b, _ := io.ReadAll(r.Body)
			st.patches = append(st.patches, string(b))
			var m struct {
				Tag any `json:"vlan_tag"`
			}
			_ = json.Unmarshal(b, &m)
			if !st.ignore {
				st.tag = m.Tag
			}
		default:
			t.Errorf("unexpected %s %s", r.Method, r.URL)
			w.WriteHeader(404)
		}
	}))
	t.Cleanup(srv.Close)
	host, port, _ := net.SplitHostPort(srv.Listener.Addr().String())
	pn, _ := strconv.Atoi(port)
	return Device{Name: "cx1", Platform: "aoscx", Address: host, Port: pn, Insecure: true}
}

func TestAOSCXSetAccessVLAN(t *testing.T) {
	st := &cxV{mode: "access", tag: map[string]any{"10": "/rest/v10.09/system/vlans/10"}, vlans: map[int]bool{10: true, 20: true}}
	d := cxVLANStub(t, st)
	drv := open(t, d, Credential{Username: "admin", Password: "s3cret"}).(AccessVLANer)
	ctx := context.Background()
	res, err := drv.SetAccessVLAN(ctx, "1/1/5", 20, true)
	if err != nil || !res.DryRun || len(res.Changes) != 1 || len(st.patches) != 0 {
		t.Fatalf("dry run: %+v %v %v", res, err, st.patches)
	}
	res, err = drv.SetAccessVLAN(ctx, "1/1/5", 20, false)
	if err != nil || !res.Applied || len(st.patches) != 1 || st.patches[0] != `{"vlan_tag":{"20":"/rest/v10.09/system/vlans/20"}}` {
		t.Fatalf("apply: %+v %v %v", res, err, st.patches)
	}
	// a VLAN the switch does not have
	if _, err = drv.SetAccessVLAN(ctx, "1/1/5", 30, false); err == nil || !strings.Contains(err.Error(), "not on the device") || len(st.patches) != 1 {
		t.Fatalf("missing VLAN: %v %v", err, st.patches)
	}
	// a trunk and a routed port are refused, nothing sent
	st.mode, st.routing = "native-untagged", false
	if _, err = drv.SetAccessVLAN(ctx, "1/1/5", 10, false); err == nil || !strings.Contains(err.Error(), "not an access port") || len(st.patches) != 1 {
		t.Fatalf("trunk: %v %v", err, st.patches)
	}
	st.mode, st.routing = "", true
	if _, err = drv.SetAccessVLAN(ctx, "1/1/5", 10, false); err == nil || !strings.Contains(err.Error(), "routed") || len(st.patches) != 1 {
		t.Fatalf("routed: %v %v", err, st.patches)
	}
	// a port that holds its VLAN as a reference string (an older API) is written the same way
	st.mode, st.routing, st.tag = "access", false, "/rest/v10.09/system/vlans/10"
	if _, err = drv.SetAccessVLAN(ctx, "1/1/5", 20, false); err != nil || st.patches[1] != `{"vlan_tag":"/rest/v10.09/system/vlans/20"}` {
		t.Fatalf("string form: %v %v", err, st.patches)
	}
	// a PATCH that is accepted and does not take is set again to the old VLAN (which does not take either here: said so)
	st.tag, st.ignore = map[string]any{"10": "x"}, true
	res, err = drv.SetAccessVLAN(ctx, "1/1/5", 20, false)
	if err == nil || res.Applied || len(st.patches) != 4 {
		t.Fatalf("does not take: %+v %v %v", res, err, st.patches)
	}
}
