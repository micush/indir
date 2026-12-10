package device

import (
	"context"
	"fmt"
	"sort"
	"strings"
)

// A vCenter device with option vm (a virtual machine's ID, vm-123) is one virtual machine: its power state, what it is given
// (CPUs, memory, guest OS), the name and address its guest reports (VMware Tools), and its network adapters with their addresses.
// vCenter's REST API gives no live CPU or memory use, so there is none here.

// Inventory is the ESXi hosts and the virtual machines (at most the first 1000 of them: the API's own page).
func (v *vcenter) Inventory(ctx context.Context) ([]Component, error) {
	if v.vm != "" {
		return nil, ErrUnsupported
	}
	hs, err := v.hosts(ctx)
	if err != nil {
		return nil, err
	}
	var out []Component
	for _, h := range hs {
		st := strings.ToLower(str(h["connection_state"]))
		if st == "connected" && str(h["power_state"]) == "POWERED_OFF" {
			st = "powered off"
		}
		out = append(out, Component{Index: "host/" + str(h["host"]), Class: "Host", Name: firstOf(str(h["name"]), str(h["host"])), Status: st})
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	x, err := v.get(ctx, "/vcenter/vm")
	if err != nil {
		return out, nil // the hosts are still told
	}
	var vms []Component
	for _, r := range rows(x) {
		id := str(r["vm"])
		if id == "" {
			continue
		}
		vms = append(vms, Component{Index: "vm/" + id, Class: "VM", Name: str(r["name"]), Status: vcPower(str(r["power_state"])), CPUs: num(r["cpu_count"]), Mem: num(r["memory_size_MiB"]) << 20})
	}
	sort.SliceStable(vms, func(i, j int) bool { return strings.ToLower(vms[i].Name) < strings.ToLower(vms[j].Name) })
	return append(out, vms...), nil
}

func (v *vcenter) LiveInventory() {}

func vcPower(s string) string {
	switch s {
	case "POWERED_ON":
		return "running"
	case "POWERED_OFF":
		return "stopped"
	case "SUSPENDED":
		return "suspended"
	}
	return strings.ToLower(s)
}

func (v *vcenter) guestRecord(ctx context.Context) (map[string]any, error) {
	x, err := v.get(ctx, "/vcenter/vm/"+v.vm)
	if err != nil {
		return nil, fmt.Errorf("virtual machine %s: %v (it may have been deleted, or the login may not read it)", v.vm, err)
	}
	m, _ := x.(map[string]any)
	if m == nil {
		return nil, fmt.Errorf("no virtual machine %s", v.vm)
	}
	return m, nil
}

func (v *vcenter) guestFacts(ctx context.Context) (Facts, error) {
	if _, err := v.signIn(ctx); err != nil {
		return Facts{}, err
	}
	m, err := v.guestRecord(ctx)
	if err != nil {
		return Facts{}, err
	}
	f := Facts{Hostname: firstOf(str(m["name"]), v.d.Name), Vendor: "VMware", Serial: v.vm}
	cpu, _ := m["cpu"].(map[string]any)
	mem, _ := m["memory"].(map[string]any)
	f.Model = fmt.Sprintf("VM, %d CPU, %s", num(cpu["count"]), pveBytes(num(mem["size_MiB"])<<20))
	f.OSVersion = str(m["guest_OS"])
	if x, err := v.get(ctx, "/vcenter/vm/"+v.vm+"/guest/identity"); err == nil { // VMware Tools
		if id, ok := x.(map[string]any); ok {
			if n := str(id["host_name"]); n != "" {
				f.Hostname = n
			}
			if fn, ok := id["full_name"].(map[string]any); ok && str(fn["default_message"]) != "" {
				f.OSVersion = str(fn["default_message"])
			} else if s := str(id["full_name"]); s != "" {
				f.OSVersion = s
			}
		}
	}
	return f, nil
}

func (v *vcenter) power(ctx context.Context, m map[string]any) string {
	if p := str(m["power_state"]); p != "" {
		return p
	}
	if x, err := v.get(ctx, "/vcenter/vm/"+v.vm+"/power"); err == nil {
		if pm, ok := x.(map[string]any); ok {
			return str(pm["state"])
		}
	}
	return ""
}

func (v *vcenter) guestAlerts(ctx context.Context) ([]string, error) {
	m, err := v.guestRecord(ctx)
	if err != nil {
		return nil, err
	}
	if p := v.power(ctx, m); p != "" && p != "POWERED_ON" {
		return []string{"VM " + v.vm + " is " + vcPower(p)}, nil
	}
	return nil, nil
}

// Resources: the power state (there is no live use to give).
func (v *vcenter) Resources(ctx context.Context) (Resources, error) {
	if v.vm == "" {
		return Resources{}, ErrUnsupported
	}
	m, err := v.guestRecord(ctx)
	if err != nil {
		return Resources{}, err
	}
	p := v.power(ctx, m)
	st := "ok"
	switch p {
	case "POWERED_ON":
	case "SUSPENDED":
		st = "warn"
	default:
		st = "bad"
	}
	return Resources{Sensors: []Sensor{{Name: "VM status: " + vcPower(p), Kind: "other", State: st}}}, nil
}

// guestInterfaces: the adapters of the machine, with the addresses VMware Tools sees on them.
func (v *vcenter) guestInterfaces(ctx context.Context) ([]Interface, error) {
	m, err := v.guestRecord(ctx)
	if err != nil {
		return nil, err
	}
	on := v.power(ctx, m) == "POWERED_ON"
	var nics []map[string]any
	switch t := m["nics"].(type) { // a map by key in /api, a list in /rest
	case map[string]any:
		keys := make([]string, 0, len(t))
		for k := range t {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		for _, k := range keys {
			if nm, ok := t[k].(map[string]any); ok {
				nics = append(nics, nm)
			}
		}
	case []any:
		nics = rows(t)
	}
	var out []Interface
	byMAC := map[string]*Interface{}
	for i, n := range nics {
		name := firstOf(str(n["label"]), fmt.Sprintf("nic%d", i))
		x := Interface{Name: name, MAC: strings.ToLower(str(n["mac_address"]))}
		connected := str(n["state"]) == "CONNECTED"
		x.AdminUp, x.OperUp = boolp(connected || str(n["start_connected"]) == "true"), boolp(on && connected)
		if b, ok := n["backing"].(map[string]any); ok {
			x.Description = strings.TrimSpace(firstOf(str(b["network_name"]), str(b["network"])))
		}
		if t := str(n["type"]); t != "" {
			x.Description = strings.TrimSpace(x.Description + " " + strings.ToLower(t))
		}
		out = append(out, x)
	}
	for i := range out {
		if out[i].MAC != "" {
			byMAC[out[i].MAC] = &out[i]
		}
	}
	if on {
		if g, err := v.get(ctx, "/vcenter/vm/"+v.vm+"/guest/networking/interfaces"); err == nil {
			for _, gi := range rows(g) {
				x := byMAC[strings.ToLower(str(gi["mac_address"]))]
				if x == nil {
					continue
				}
				ip, _ := gi["ip"].(map[string]any)
				for _, a := range rows(ip["ip_addresses"]) {
					ad := str(a["ip_address"])
					if ad == "" || strings.HasPrefix(ad, "fe80:") {
						continue
					}
					x.Addresses = append(x.Addresses, ad+"/"+str(a["prefix_length"]))
				}
			}
		}
	}
	return out, nil
}
