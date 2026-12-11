package device

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"
)

// XCP-ng (and XenServer) through XAPI's JSON-RPC at https://POOLMASTER/jsonrpc (https://xapi-project.github.io/xen-api/): the
// credential is a user of the pool (root, or an AD user) and its password.  The driver logs in (session.login_with_password), sends the
// session reference as the first parameter of every call, signs in again once when the session has ended and logs out when closed.
// The address must be the pool master: a member answers HOST_IS_SLAVE, which the error says.
//
//   - Facts: the pool and the release of its master.  Interfaces: the hosts (live or not, enabled or not).  ActiveAlerts: a host that is
//     down or disabled, a storage repository over 90 % full.  Resources: each host's memory and each storage repository's use.
//   - Inventory: the hosts and the virtual machines (not the templates, snapshots and control domains), with state, host, address
//     (from the guest tools), vCPUs, memory and tags.
//   - Option vm (a VM's UUID) makes the device one virtual machine: its power state, vCPUs and memory, the OS the guest tools
//     report, its start time, and its virtual network interfaces with their network, MAC and addresses.  XAPI gives live CPU and
//     traffic only as round-robin databases, which are not read here.
//   - Show: show vms [state=running|halted|suspended|paused] [search=TEXT] [limit=N] | vm NAME|UUID | hosts | srs | networks | pool | version.
//   - APIGet: /Class.get_all_records, /Class.get_record?arg=REF ... (any read of a class below; sessions, users, roles, secrets and
//     authentication are refused).
//   - RawChange: POST /Class.method with the parameters after the session as a JSON array in the body (for a class that has
//     get_by_uuid the first parameter may be the UUID): POST /VM.clean_shutdown ["UUID"], /VM.start ["UUID", false, false].
//     With INDIR_DEVICE_GUARDS=1 only a VM's power and its name, description and tags are changed.

func init() { Register("xcpng", newXCPng) }

type xcpng struct {
	d    Device
	api  *apiClient
	user string
	pass string
	vm   string // one virtual machine's UUID (option vm), or "" for the pool

	mu   sync.Mutex
	sess string
}

var (
	xapiUUIDRE   = regexp.MustCompile(`^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$`)
	xapiMethodRE = regexp.MustCompile(`^/([A-Za-z_]+)\.([A-Za-z_]+)$`)
	xapiRefRE    = regexp.MustCompile(`^(OpaqueRef:[0-9a-fA-F-]{8,64}|NULL|[0-9a-fA-F-]{36})$`)
	// the classes that can be read; the rest of the API (sessions, users, roles, secrets, authentication, ...) is not
	xapiRead = map[string]bool{"VM": true, "host": true, "pool": true, "SR": true, "network": true, "PIF": true, "VIF": true, "VBD": true, "VDI": true, "PBD": true,
		"VM_metrics": true, "VM_guest_metrics": true, "host_metrics": true, "message": true, "task": true, "VLAN": true, "Bond": true, "bond": true, "host_cpu": true, "pool_patch": true,
		"VMPP": true, "VM_appliance": true, "pool_update": true}
	xapiNever = map[string]bool{"session": true, "user": true, "subject": true, "role": true, "secret": true, "auth": true}
	xapiPower = map[string]bool{"start": true, "start_on": true, "clean_shutdown": true, "hard_shutdown": true, "clean_reboot": true, "hard_reboot": true, "suspend": true,
		"resume": true, "resume_on": true, "pause": true, "unpause": true, "set_name_label": true, "set_name_description": true, "add_tags": true, "remove_tags": true}
)

func newXCPng(d Device, c Credential) (Driver, error) {
	if c.Username == "" || c.Password == "" {
		return nil, fmt.Errorf("device %s: XCP-ng needs the user name and password of a pool user (root, or an Active Directory user)", d.Name)
	}
	vm := strings.TrimSpace(d.Options["vm"])
	if vm != "" && !xapiUUIDRE.MatchString(vm) {
		return nil, fmt.Errorf("device %s: option vm is the UUID of a virtual machine (show vms lists them)", d.Name)
	}
	api, err := newAPIClient(d, 443)
	if err != nil {
		return nil, err
	}
	api.hdr.Set("User-Agent", "indir")
	return &xcpng{d: d, api: api, user: c.Username, pass: c.Password, vm: strings.ToLower(vm)}, nil
}

type xapiErr struct{ code, msg string }

func (e *xapiErr) Error() string { return e.msg }

// rpc sends one JSON-RPC call; a SESSION_INVALID answer starts a new session once.
func (x *xcpng) rpc(ctx context.Context, method string, params []any, withSession bool) (any, error) {
	for try := 0; ; try++ {
		ps := params
		if withSession {
			s, err := x.session(ctx)
			if err != nil {
				return nil, err
			}
			ps = append([]any{s}, params...)
		}
		body, _ := json.Marshal(map[string]any{"jsonrpc": "2.0", "method": method, "params": ps, "id": 1})
		b, err := x.api.do(ctx, http.MethodPost, "/jsonrpc", body, http.Header{"Content-Type": {"application/json"}})
		if err != nil {
			var se *statusError
			if errors.As(err, &se) && (se.Code == http.StatusNotFound || se.Code == http.StatusMethodNotAllowed) {
				return nil, errors.New("XCP-ng: the address answers no /jsonrpc (it must be a pool master's management address)")
			}
			return nil, err
		}
		var r struct {
			Result any             `json:"result"`
			Error  json.RawMessage `json:"error"`
		}
		dec := json.NewDecoder(bytes.NewReader(b))
		if err := dec.Decode(&r); err != nil {
			return nil, fmt.Errorf("XCP-ng: the answer to %s is not JSON: %v", method, err)
		}
		if len(r.Error) > 0 && string(r.Error) != "null" {
			xe := xapiError(r.Error)
			if xe.code == "SESSION_INVALID" && withSession && try == 0 {
				x.mu.Lock()
				x.sess = ""
				x.mu.Unlock()
				continue
			}
			return nil, xe
		}
		return r.Result, nil
	}
}

// xapiError reads an error: {"code": n, "message": "NAME"} or a list of the name and its arguments.
func xapiError(raw json.RawMessage) *xapiErr {
	var e struct {
		Code    any `json:"code"`
		Message any `json:"message"`
		Data    any `json:"data"`
	}
	var parts []string
	if json.Unmarshal(raw, &e) == nil {
		for _, v := range []any{e.Message, e.Data} {
			switch t := v.(type) {
			case string:
				parts = append(parts, t)
			case []any:
				for _, p := range t {
					parts = append(parts, str(p))
				}
			}
		}
	} else {
		var l []any
		if json.Unmarshal(raw, &l) == nil {
			for _, p := range l {
				parts = append(parts, str(p))
			}
		}
	}
	if len(parts) == 0 {
		parts = []string{string(raw)}
	}
	code := parts[0]
	msg := RedactText(strings.Join(parts, " "))
	switch code {
	case "SESSION_AUTHENTICATION_FAILED":
		msg = "XCP-ng: sign-in refused (wrong user name or password)"
	case "HOST_IS_SLAVE":
		msg = "XCP-ng: this host is a pool member: use the address of the pool master (" + strings.Join(parts[1:], " ") + ")"
	}
	return &xapiErr{code: code, msg: msg}
}

func (x *xcpng) session(ctx context.Context) (string, error) {
	x.mu.Lock()
	s := x.sess
	x.mu.Unlock()
	if s != "" {
		return s, nil
	}
	r, err := x.rpc(ctx, "session.login_with_password", []any{x.user, x.pass, "1.0", "indir"}, false)
	if err != nil {
		return "", err
	}
	if s = str(r); s == "" {
		return "", errors.New("XCP-ng: sign-in failed: the answer holds no session")
	}
	x.mu.Lock()
	x.sess = s
	x.mu.Unlock()
	return s, nil
}

func (x *xcpng) call(ctx context.Context, method string, params ...any) (any, error) {
	return x.rpc(ctx, method, params, true)
}

func (x *xcpng) records(ctx context.Context, class string) (map[string]map[string]any, error) {
	r, err := x.call(ctx, class+".get_all_records")
	if err != nil {
		return nil, err
	}
	out := map[string]map[string]any{}
	if m, ok := r.(map[string]any); ok {
		for k, v := range m {
			if rec, ok := v.(map[string]any); ok {
				out[k] = rec
			}
		}
	}
	return out, nil
}

func (x *xcpng) Close(ctx context.Context) {
	x.mu.Lock()
	s := x.sess
	x.sess = ""
	x.mu.Unlock()
	if s != "" {
		c, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
		body, _ := json.Marshal(map[string]any{"jsonrpc": "2.0", "method": "session.logout", "params": []any{s}, "id": 1})
		_, _ = x.api.do(c, http.MethodPost, "/jsonrpc", body, http.Header{"Content-Type": {"application/json"}})
		cancel()
	}
	x.api.close()
}

func (x *xcpng) Neighbors(context.Context) ([]Neighbor, error) { return nil, ErrUnsupported }
func (x *xcpng) Config(context.Context) (string, error)        { return "", ErrUnsupported }

// pool is the pool's record and its master's.
func (x *xcpng) pool(ctx context.Context) (map[string]any, map[string]any, error) {
	ps, err := x.records(ctx, "pool")
	if err != nil {
		return nil, nil, err
	}
	for _, p := range ps {
		var master map[string]any
		if ref := str(p["master"]); ref != "" {
			if r, err := x.call(ctx, "host.get_record", ref); err == nil {
				master, _ = r.(map[string]any)
			}
		}
		return p, master, nil
	}
	return nil, nil, errors.New("XCP-ng: the pool has no record")
}

func (x *xcpng) Facts(ctx context.Context) (Facts, error) {
	if x.vm != "" {
		return x.guestFacts(ctx)
	}
	p, m, err := x.pool(ctx)
	if err != nil {
		return Facts{}, err
	}
	hs, _ := x.records(ctx, "host")
	f := Facts{Hostname: firstOf(str(p["name_label"]), str(m["name_label"]), x.d.Address), Vendor: "XCP-ng", Model: fmt.Sprintf("pool of %d host(s)", len(hs)), Serial: str(p["uuid"])}
	if sv, ok := m["software_version"].(map[string]any); ok {
		f.Vendor = firstOf(str(sv["product_brand"]), f.Vendor)
		f.OSVersion = strings.TrimSpace(str(sv["product_version"]) + " build " + str(sv["build_number"]))
		if strings.HasSuffix(f.OSVersion, "build ") {
			f.OSVersion = strings.TrimSpace(strings.TrimSuffix(f.OSVersion, "build "))
		}
	}
	return f, nil
}

func xapiHostState(h map[string]any, live map[string]any) string {
	switch {
	case live != nil && live["live"] == false:
		return "down"
	case h["enabled"] == false:
		return "disabled"
	}
	return "running"
}

func (x *xcpng) hostsWithMetrics(ctx context.Context) (map[string]map[string]any, map[string]map[string]any, error) {
	hs, err := x.records(ctx, "host")
	if err != nil {
		return nil, nil, err
	}
	hm, _ := x.records(ctx, "host_metrics")
	return hs, hm, nil
}

func xapiKeys[V any](m map[string]V, name func(V) string) []string {
	ks := make([]string, 0, len(m))
	for k := range m {
		ks = append(ks, k)
	}
	sort.Slice(ks, func(i, j int) bool {
		a, b := strings.ToLower(name(m[ks[i]])), strings.ToLower(name(m[ks[j]]))
		if a != b {
			return a < b
		}
		return ks[i] < ks[j]
	})
	return ks
}

func (x *xcpng) ActiveAlerts(ctx context.Context) ([]string, error) {
	if x.vm != "" {
		return x.guestAlerts(ctx)
	}
	hs, hm, err := x.hostsWithMetrics(ctx)
	if err != nil {
		return nil, err
	}
	var out []string
	for _, k := range xapiKeys(hs, func(h map[string]any) string { return str(h["name_label"]) }) {
		h := hs[k]
		if st := xapiHostState(h, hm[str(h["metrics"])]); st != "running" {
			out = append(out, "host "+str(h["name_label"])+" is "+st)
		}
	}
	if srs, err := x.records(ctx, "SR"); err == nil {
		for _, k := range xapiKeys(srs, func(s map[string]any) string { return str(s["name_label"]) }) {
			s := srs[k]
			if sz := num(s["physical_size"]); sz > 0 && xapiSRReal(s) && num(s["physical_utilisation"])*100/sz >= 90 {
				out = append(out, fmt.Sprintf("storage %s is %d%% full", str(s["name_label"]), num(s["physical_utilisation"])*100/sz))
			}
		}
	}
	return out, nil
}

// xapiSRReal is a storage repository that holds data (not an ISO library, the XCP-ng tools disc or a udev one).
func xapiSRReal(s map[string]any) bool {
	switch str(s["type"]) {
	case "iso", "udev", "dummy", "":
		return false
	}
	return str(s["content_type"]) != "iso"
}

func (x *xcpng) Interfaces(ctx context.Context) ([]Interface, error) {
	if x.vm != "" {
		return x.guestInterfaces(ctx)
	}
	hs, hm, err := x.hostsWithMetrics(ctx)
	if err != nil {
		return nil, err
	}
	var out []Interface
	for _, k := range xapiKeys(hs, func(h map[string]any) string { return str(h["name_label"]) }) {
		h := hs[k]
		st := xapiHostState(h, hm[str(h["metrics"])])
		i := Interface{Name: str(h["name_label"]), Description: "host " + str(h["address"]) + ", " + st, AdminUp: boolp(h["enabled"] != false), OperUp: boolp(st == "running")}
		out = append(out, i)
	}
	return out, nil
}

// Resources: the memory of each host and the use of each storage repository.
func (x *xcpng) Resources(ctx context.Context) (Resources, error) {
	if x.vm != "" {
		return x.guestResources(ctx)
	}
	hs, hm, err := x.hostsWithMetrics(ctx)
	if err != nil {
		return Resources{}, err
	}
	var out Resources
	for _, k := range xapiKeys(hs, func(h map[string]any) string { return str(h["name_label"]) }) {
		m := hm[str(hs[k]["metrics"])]
		if t := num(m["memory_total"]); t > 0 {
			f := num(m["memory_free"])
			out.Memory = append(out.Memory, Memory{Name: str(hs[k]["name_label"]), Total: t, Used: t - f, Free: f, UsedPercent: float64(t-f) * 100 / float64(t)})
		}
	}
	if srs, err := x.records(ctx, "SR"); err == nil {
		for _, k := range xapiKeys(srs, func(s map[string]any) string { return str(s["name_label"]) }) {
			s := srs[k]
			if sz := num(s["physical_size"]); sz > 0 && xapiSRReal(s) {
				u := num(s["physical_utilisation"])
				out.Storage = append(out.Storage, Storage{Name: str(s["name_label"]), Size: sz, Free: sz - u, UsedPercent: float64(u) * 100 / float64(sz)})
			}
		}
	}
	return out, nil
}

// ---- the inventory ----

func xapiPower2(s string) string {
	switch s {
	case "Running":
		return "running"
	case "Halted":
		return "stopped"
	}
	return strings.ToLower(s)
}

// vmIP is the first address the guest tools report, the lowest interface first.
func vmIP(gm map[string]any) string {
	nets, _ := gm["networks"].(map[string]any)
	keys := make([]string, 0, len(nets))
	for k := range nets {
		if strings.HasSuffix(k, "/ip") || strings.Contains(k, "/ipv4/") {
			keys = append(keys, k)
		}
	}
	sort.Strings(keys)
	for _, k := range keys {
		if s := str(nets[k]); s != "" {
			return s
		}
	}
	return ""
}

func (x *xcpng) Inventory(ctx context.Context) ([]Component, error) {
	if x.vm != "" {
		return nil, ErrUnsupported
	}
	hs, hm, err := x.hostsWithMetrics(ctx)
	if err != nil {
		return nil, err
	}
	hostName := map[string]string{}
	var out []Component
	for _, k := range xapiKeys(hs, func(h map[string]any) string { return str(h["name_label"]) }) {
		h := hs[k]
		hostName[k] = str(h["name_label"])
		ci, _ := h["cpu_info"].(map[string]any)
		out = append(out, Component{Index: "host/" + str(h["uuid"]), Class: "Host", Name: str(h["name_label"]), IP: str(h["address"]), Status: xapiHostState(h, hm[str(h["metrics"])]),
			CPUs: num(ci["cpu_count"]), Mem: num(hm[str(h["metrics"])]["memory_total"])})
	}
	vms, err := x.records(ctx, "VM")
	if err != nil {
		return out, nil
	}
	gms, _ := x.records(ctx, "VM_guest_metrics")
	var list []Component
	for _, v := range vms {
		if v["is_a_template"] == true || v["is_a_snapshot"] == true || v["is_control_domain"] == true {
			continue
		}
		var tags []string
		if ts, ok := v["tags"].([]any); ok {
			for _, t := range ts {
				tags = append(tags, str(t))
			}
		}
		list = append(list, Component{Index: "vm/" + str(v["uuid"]), Class: "VM", Name: str(v["name_label"]), Host: hostName[str(v["resident_on"])], Status: xapiPower2(str(v["power_state"])),
			IP: vmIP(gms[str(v["guest_metrics"])]), CPUs: num(v["VCPUs_max"]), Mem: num(v["memory_dynamic_max"]), Tags: strings.Join(tags, " ")})
	}
	sort.SliceStable(list, func(i, j int) bool { return strings.ToLower(list[i].Name) < strings.ToLower(list[j].Name) })
	return append(out, list...), nil
}

func (x *xcpng) LiveInventory() {}

// ---- one virtual machine ----

// guest finds the machine by its UUID.
func (x *xcpng) guest(ctx context.Context) (string, map[string]any, error) {
	ref, err := x.call(ctx, "VM.get_by_uuid", x.vm)
	if err != nil {
		var xe *xapiErr
		if errors.As(err, &xe) && xe.code == "UUID_INVALID" {
			return "", nil, fmt.Errorf("no virtual machine %s in the pool (it was deleted, or the login may not see it)", x.vm)
		}
		return "", nil, err
	}
	rec, err := x.call(ctx, "VM.get_record", str(ref))
	if err != nil {
		return "", nil, err
	}
	m, _ := rec.(map[string]any)
	if m == nil {
		return "", nil, fmt.Errorf("no virtual machine %s", x.vm)
	}
	return str(ref), m, nil
}

func xapiTime(s string) time.Time {
	t, err := time.Parse("20060102T15:04:05Z", s)
	if err != nil {
		t, _ = time.Parse(time.RFC3339, s)
	}
	return t
}

func (x *xcpng) sub(ctx context.Context, class, ref string) map[string]any {
	if ref == "" || ref == "OpaqueRef:NULL" {
		return nil
	}
	r, err := x.call(ctx, class+".get_record", ref)
	if err != nil {
		return nil
	}
	m, _ := r.(map[string]any)
	return m
}

func (x *xcpng) guestFacts(ctx context.Context) (Facts, error) {
	_, v, err := x.guest(ctx)
	if err != nil {
		return Facts{}, err
	}
	f := Facts{Hostname: firstOf(str(v["name_label"]), x.d.Name), Vendor: "XCP-ng", Serial: x.vm}
	f.Model = fmt.Sprintf("VM, %d vCPU, %s", num(v["VCPUs_max"]), pveBytes(num(v["memory_dynamic_max"])))
	if gm := x.sub(ctx, "VM_guest_metrics", str(v["guest_metrics"])); gm != nil {
		if os, ok := gm["os_version"].(map[string]any); ok {
			f.OSVersion = firstOf(str(os["name"]), str(os["uname"]))
		}
	}
	if m := x.sub(ctx, "VM_metrics", str(v["metrics"])); m != nil && str(v["power_state"]) == "Running" {
		if t := xapiTime(str(m["start_time"])); !t.IsZero() && t.Year() > 1971 {
			f.UptimeS = int64(time.Since(t).Seconds())
		}
	}
	return f, nil
}

func (x *xcpng) guestAlerts(ctx context.Context) ([]string, error) {
	_, v, err := x.guest(ctx)
	if err != nil {
		return nil, err
	}
	if p := str(v["power_state"]); p != "Running" {
		return []string{"VM " + str(v["name_label"]) + " is " + xapiPower2(p)}, nil
	}
	return nil, nil
}

// guestResources: the power state and the memory the machine has been given now.
func (x *xcpng) guestResources(ctx context.Context) (Resources, error) {
	_, v, err := x.guest(ctx)
	if err != nil {
		return Resources{}, err
	}
	var out Resources
	p := str(v["power_state"])
	if m := x.sub(ctx, "VM_metrics", str(v["metrics"])); m != nil && p == "Running" {
		if t, a := num(v["memory_dynamic_max"]), num(m["memory_actual"]); t > 0 && a > 0 {
			out.Memory = []Memory{{Name: "Memory given", Total: t, Used: a, Free: t - a, UsedPercent: float64(a) * 100 / float64(t)}}
		}
	}
	st := "ok"
	switch p {
	case "Running":
	case "Paused", "Suspended":
		st = "warn"
	default:
		st = "bad"
	}
	out.Sensors = []Sensor{{Name: "VM status: " + xapiPower2(p), Kind: "other", State: st}}
	return out, nil
}

func (x *xcpng) guestInterfaces(ctx context.Context) ([]Interface, error) {
	ref, v, err := x.guest(ctx)
	if err != nil {
		return nil, err
	}
	on := str(v["power_state"]) == "Running"
	vifs, err := x.records(ctx, "VIF")
	if err != nil {
		return nil, err
	}
	nets, _ := x.records(ctx, "network")
	gm := x.sub(ctx, "VM_guest_metrics", str(v["guest_metrics"]))
	gnets, _ := gm["networks"].(map[string]any)
	var out []Interface
	for _, k := range xapiKeys(vifs, func(r map[string]any) string { return fmt.Sprintf("%05d", num(r["device"])) }) {
		r := vifs[k]
		if str(r["VM"]) != ref {
			continue
		}
		dev := str(r["device"])
		attached := r["currently_attached"] == true
		ifc := Interface{Name: "vif" + dev, MAC: strings.ToLower(str(r["MAC"])), AdminUp: boolp(true), OperUp: boolp(on && attached), Description: str(nets[str(r["network"])]["name_label"])}
		var addrs []string
		keys := make([]string, 0)
		for gk := range gnets {
			if strings.HasPrefix(gk, dev+"/ip") {
				keys = append(keys, gk)
			}
		}
		sort.Strings(keys)
		for _, gk := range keys {
			a := str(gnets[gk])
			if a == "" || strings.HasPrefix(a, "fe80:") || contains(addrs, a) {
				continue
			}
			addrs = append(addrs, a)
		}
		ifc.Addresses = addrs
		out = append(out, ifc)
	}
	return out, nil
}

func contains(l []string, s string) bool {
	for _, e := range l {
		if e == s {
			return true
		}
	}
	return false
}

// ---- show ----

const xapiUsage = "show vms [state=running|halted|suspended|paused] [search=TEXT] [limit=N] | vm NAME|UUID | hosts | srs | networks | pool | version"

// xapiClean takes out what a record holds that is not for reading: free-form maps that carry cloud-init and other user data.
func xapiClean(m map[string]any) map[string]any {
	out := map[string]any{}
	for k, v := range m {
		switch k {
		case "other_config", "xenstore_data", "sm_config", "license_params", "guest_agent_config", "blobs", "HVM_boot_params", "platform", "NVRAM":
			continue
		}
		out[k] = v
	}
	return out
}

func (x *xcpng) Show(ctx context.Context, cmd string) (string, error) {
	f := strings.Fields(cmd)
	if len(f) < 2 || !strings.EqualFold(f[0], "show") || strings.Contains(cmd, "|") {
		return "", errors.New(xapiUsage)
	}
	list := func(class string, keep func(map[string]any) bool) ([]map[string]any, error) {
		rs, err := x.records(ctx, class)
		if err != nil {
			return nil, err
		}
		var out []map[string]any
		for _, k := range xapiKeys(rs, func(r map[string]any) string { return str(r["name_label"]) }) {
			if keep == nil || keep(rs[k]) {
				c := xapiClean(rs[k])
				c["ref"] = k
				out = append(out, c)
			}
		}
		return out, nil
	}
	w := strings.ToLower(f[1])
	switch w {
	case "hosts", "srs", "networks":
		if len(f) != 2 {
			return "", errors.New(xapiUsage)
		}
		class := map[string]string{"hosts": "host", "srs": "SR", "networks": "network"}[w]
		rs, err := list(class, nil)
		if err != nil {
			return "", err
		}
		return nsList(rs, len(rs), len(rs)+1, ""), nil
	case "pool":
		p, m, err := x.pool(ctx)
		if err != nil {
			return "", err
		}
		return dnsText(map[string]any{"pool": xapiClean(p), "master": xapiClean(m)}), nil
	case "version":
		_, m, err := x.pool(ctx)
		if err != nil {
			return "", err
		}
		return dnsText(m["software_version"]), nil
	case "vms":
		a, err := centArgs(f[2:], "state", "search", "limit")
		if err != nil {
			return "", err
		}
		st := strings.ToLower(a["state"])
		if st != "" && st != "running" && st != "halted" && st != "suspended" && st != "paused" {
			return "", errors.New("state: running, halted, suspended or paused")
		}
		rs, err := list("VM", func(r map[string]any) bool {
			if r["is_a_template"] == true || r["is_a_snapshot"] == true || r["is_control_domain"] == true {
				return false
			}
			if st != "" && strings.ToLower(str(r["power_state"])) != st {
				return false
			}
			return a["search"] == "" || centContains(str(r["name_label"])+" "+str(r["uuid"]), a["search"])
		})
		if err != nil {
			return "", err
		}
		slim := make([]map[string]any, 0, len(rs))
		for _, r := range rs {
			slim = append(slim, map[string]any{"uuid": r["uuid"], "name": r["name_label"], "power_state": r["power_state"], "vcpus": r["VCPUs_max"], "memory": r["memory_dynamic_max"], "ref": r["ref"]})
		}
		return nsList(slim, len(slim), centLimit(a), ""), nil
	case "vm":
		ref := strings.Join(f[2:], " ")
		if ref == "" || len(ref) > 128 {
			return "", errors.New("show vm NAME|UUID (show vms lists them)")
		}
		var r any
		var err error
		if xapiUUIDRE.MatchString(ref) {
			r, err = x.call(ctx, "VM.get_by_uuid", strings.ToLower(ref))
		} else {
			r, err = x.call(ctx, "VM.get_by_name_label", ref)
			if l, ok := r.([]any); ok {
				switch len(l) {
				case 0:
					return "", fmt.Errorf("no virtual machine %q (show vms lists them)", ref)
				case 1:
					r = l[0]
				default:
					return "", fmt.Errorf("%d virtual machines are called %q: give the UUID", len(l), ref)
				}
			}
		}
		if err != nil {
			return "", err
		}
		rec, err := x.call(ctx, "VM.get_record", str(r))
		if err != nil {
			return "", err
		}
		m, _ := rec.(map[string]any)
		out := map[string]any{"vm": xapiClean(m)}
		if gm := x.sub(ctx, "VM_guest_metrics", str(m["guest_metrics"])); gm != nil {
			out["guest_metrics"] = xapiClean(gm)
		}
		if mm := x.sub(ctx, "VM_metrics", str(m["metrics"])); mm != nil {
			out["metrics"] = xapiClean(mm)
		}
		return dnsText(out), nil
	}
	return "", errors.New(xapiUsage)
}

// ---- reading and changing through the API ----

// xapiPath reads "/Class.method".
func xapiPath(p string) (class, method string, err error) {
	m := xapiMethodRE.FindStringSubmatch(p)
	if m == nil {
		return "", "", errors.New("path: /Class.method such as /VM.get_all_records or /host.get_record?arg=OpaqueRef:... (see device_api_catalog)")
	}
	if xapiNever[strings.ToLower(m[1])] || strings.Contains(strings.ToLower(m[2]), "password") {
		return "", "", errors.New("path: sessions, users, roles, secrets and authentication are not read or changed here")
	}
	return m[1], m[2], nil
}

func (x *xcpng) APIGet(ctx context.Context, path string) (any, bool, error) {
	pp, qs, _ := strings.Cut(path, "?")
	class, method, err := xapiPath(pp)
	if err != nil {
		return nil, false, err
	}
	if !xapiRead[class] {
		return nil, false, errors.New("path: the classes read are " + strings.Join(xapiClasses(), ", "))
	}
	if method != "get_all" && method != "get_all_records" && !strings.HasPrefix(method, "get_") {
		return nil, false, errors.New("path: only get_ methods are read (get_all_records, get_record, get_by_uuid, get_<field>)")
	}
	q, err := url.ParseQuery(qs)
	if err != nil {
		return nil, false, errors.New("query: arg=VALUE, in the order of the method's parameters")
	}
	var params []any
	for k, vs := range q {
		if k != "arg" {
			return nil, false, errors.New("query: arg=VALUE, in the order of the method's parameters")
		}
		for _, v := range vs {
			params = append(params, v)
		}
	}
	for _, p := range params {
		if s := p.(string); len(s) > 256 || strings.ContainsAny(s, "\x00\r\n") {
			return nil, false, errors.New("query: an argument is a reference, a UUID or a name")
		}
	}
	r, err := x.call(ctx, class+"."+method, params...)
	if err != nil {
		return nil, false, err
	}
	return obsScrub(Redact(dnsHide(stripUserData(r)))), false, nil
}

// stripUserData takes the free-form maps out of records.
func stripUserData(v any) any {
	switch t := v.(type) {
	case map[string]any:
		out := map[string]any{}
		for k, e := range t {
			switch k {
			case "other_config", "xenstore_data", "sm_config", "license_params", "blobs", "guest_agent_config", "NVRAM":
				continue
			}
			out[k] = stripUserData(e)
		}
		return out
	case []any:
		out := make([]any, len(t))
		for i, e := range t {
			out[i] = stripUserData(e)
		}
		return out
	}
	return v
}

func xapiClasses() []string {
	l := make([]string, 0, len(xapiRead))
	for k := range xapiRead {
		l = append(l, k)
	}
	sort.Strings(l)
	return l
}

func (x *xcpng) APICatalog(context.Context) (any, error) {
	return map[string]any{
		"how": "XAPI's JSON-RPC, called as a path: /Class.method, with the parameters after the session as repeated ?arg=VALUE (references are OpaqueRef:..., most objects also have get_by_uuid). " +
			"Classes read: " + strings.Join(xapiClasses(), ", ") + ". Sessions, users, roles, secrets and authentication are refused. " +
			"Changes are device_change_raw: POST /VM.clean_shutdown with the body [\"VM-UUID\"]; the first parameter may be a UUID. Only get_ methods are read here.",
		"examples": []string{"/pool.get_all_records", "/host.get_all_records", "/host_metrics.get_all_records", "/VM.get_all_records", "/VM.get_by_uuid?arg=UUID", "/VM.get_record?arg=OpaqueRef:...",
			"/VM_guest_metrics.get_all_records", "/SR.get_all_records", "/network.get_all_records", "/PIF.get_all_records", "/VIF.get_all_records", "/message.get_all_records"},
		"tip": "show vm NAME|UUID answers a machine with its guest metrics and metrics in one call; the full API is at https://xapi-project.github.io/xen-api/.",
	}, nil
}

func xcpGuard(class, method string) error {
	if class == "VM" && xapiPower[method] {
		return nil
	}
	return errors.New("path: only a virtual machine's power (start, shutdown, reboot, suspend, resume, pause) and its name, description and tags are changed here")
}

// RawChange: Method POST, Path /Class.method, Body the JSON array of the parameters after the session.
func (x *xcpng) RawChange(ctx context.Context, r Raw, dry bool) (RawResult, error) {
	res := RawResult{DryRun: dry}
	r.Method = strings.ToUpper(strings.TrimSpace(r.Method))
	if r.Method != http.MethodPost {
		return res, errors.New("method: POST (XAPI is called with /Class.method and the parameters as a JSON array in the body)")
	}
	if len(r.Lines) > 0 {
		return res, errors.New("lines: this platform is changed with a path (/Class.method) and a body, not lines of configuration")
	}
	if err := pathOK(r.Path); err != nil {
		return res, err
	}
	if len(r.Body) > rawMaxBody {
		return res, errors.New("body: larger than 256 KB")
	}
	class, method, err := xapiPath(r.Path)
	if err != nil {
		return res, err
	}
	if strings.HasPrefix(method, "get_") || method == "get_all" {
		return res, errors.New("path: a read; use device_api_get")
	}
	if guardsOn {
		if err := xcpGuard(class, method); err != nil {
			return res, err
		}
	}
	var params []any
	if s := strings.TrimSpace(r.Body); s != "" {
		if err := json.Unmarshal([]byte(s), &params); err != nil {
			return res, errors.New("body: a JSON array of the parameters after the session, such as [\"VM-UUID\", false, false]")
		}
	}
	if len(params) > 0 {
		if s, ok := params[0].(string); ok && xapiUUIDRE.MatchString(s) {
			ref, err := x.call(ctx, class+".get_by_uuid", strings.ToLower(s))
			if err != nil {
				return res, fmt.Errorf("nothing was changed: %s %s is not known (%w)", class, s, err)
			}
			params[0] = str(ref)
		}
	}
	if _, err := x.call(ctx, "pool.get_all"); err != nil {
		return res, fmt.Errorf("XCP-ng did not answer a read (nothing was changed): %w", err)
	}
	if dry {
		res.Note = fmt.Sprintf("would call %s.%s; nothing was changed", class, method)
		return res, nil
	}
	ans, err := x.call(ctx, class+"."+method, params...)
	if err != nil {
		return res, fmt.Errorf("%s.%s: %w", class, method, err)
	}
	res.Applied = true
	b, _ := json.Marshal(Redact(ans))
	res.Answer = rawTrunc(b)
	return res, nil
}
