package device

import (
	"context"
	"fmt"
	"net/url"
	"strings"
	"sync"
	"time"
)

// A Proxmox device with option vmid is one VM or container of the cluster (the node it is on is found at every poll, so a
// migration is followed): its status, CPU, memory and disk, its network traffic as one port, and its network interfaces with their
// addresses (from the guest agent of a VM, from the container's own list).  Everything but the interfaces comes from the one
// /cluster/resources read, kept for a few seconds so the reads of one poll share it.

type pveGuest struct {
	node, kind, name, status string
	r                        map[string]any
	at                       time.Time
}

var pveGuestCache = struct {
	sync.Mutex
	m map[string]pveGuest
}{m: map[string]pveGuest{}}

// guest is the VM or container this device is.
func (p *proxmox) guest(ctx context.Context) (pveGuest, error) {
	key := fmt.Sprint(p.d.Address, "|", p.d.Port, "|", p.vmid, "|", p.d.Name)
	pveGuestCache.Lock()
	g, ok := pveGuestCache.m[key]
	pveGuestCache.Unlock()
	if ok && time.Since(g.at) < 5*time.Second {
		return g, nil
	}
	v, err := p.get(ctx, "/cluster/resources?type=vm")
	if err != nil {
		return pveGuest{}, err
	}
	for _, r := range rows(v) {
		if str(r["vmid"]) != p.vmid || !pveNodeRE.MatchString(str(r["node"])) {
			continue
		}
		g = pveGuest{node: str(r["node"]), kind: str(r["type"]), name: str(r["name"]), status: str(r["status"]), r: r, at: time.Now()}
		if g.kind != "qemu" && g.kind != "lxc" {
			break
		}
		pveGuestCache.Lock()
		pveGuestCache.m[key] = g
		pveGuestCache.Unlock()
		return g, nil
	}
	return pveGuest{}, fmt.Errorf("no VM or container %s in the cluster (it was deleted, or the login may not audit it)", p.vmid)
}

func (g pveGuest) label() string {
	if g.kind == "lxc" {
		return "LXC"
	}
	return "VM"
}

func (p *proxmox) guestFacts(ctx context.Context) (Facts, error) {
	g, err := p.guest(ctx)
	if err != nil {
		return Facts{}, err
	}
	f := Facts{Hostname: firstOf(g.name, p.d.Name), Vendor: "Proxmox", Serial: p.vmid, UptimeS: num(g.r["uptime"])}
	f.Model = fmt.Sprintf("%s on %s, %d CPU, %s", g.label(), g.node, num(g.r["maxcpu"]), pveBytes(num(g.r["maxmem"])))
	if g.kind == "qemu" && g.status == "running" { // the guest agent knows the system; a VM without one has none
		if v, err := p.get(ctx, "/nodes/"+g.node+"/qemu/"+p.vmid+"/agent/get-osinfo"); err == nil {
			if o, ok := v.(map[string]any); ok {
				if r, ok := o["result"].(map[string]any); ok {
					f.OSVersion = firstOf(str(r["pretty-name"]), strings.TrimSpace(str(r["name"])+" "+str(r["version"])))
				}
			}
		}
	} else if g.kind == "lxc" {
		if v, err := p.get(ctx, "/nodes/"+g.node+"/lxc/"+p.vmid+"/config"); err == nil {
			if c, ok := v.(map[string]any); ok {
				f.OSVersion = str(c["ostype"])
			}
		}
	}
	return f, nil
}

func pveBytes(n int64) string {
	switch {
	case n >= 1<<30:
		return fmt.Sprintf("%.1f GB", float64(n)/(1<<30))
	case n >= 1<<20:
		return fmt.Sprintf("%d MB", n>>20)
	}
	return fmt.Sprintf("%d B", n)
}

func (p *proxmox) guestAlerts(ctx context.Context) ([]string, error) {
	g, err := p.guest(ctx)
	if err != nil {
		return nil, err
	}
	if g.status != "running" && num(g.r["template"]) != 1 {
		return []string{g.label() + " " + p.vmid + " is " + g.status}, nil
	}
	return nil, nil
}

// Resources: the guest's CPU, memory and disk as the host sees them, and its status.
func (p *proxmox) Resources(ctx context.Context) (Resources, error) {
	if p.vmid == "" {
		return Resources{}, ErrUnsupported
	}
	g, err := p.guest(ctx)
	if err != nil {
		return Resources{}, err
	}
	var out Resources
	running := g.status == "running"
	if running {
		out.CPU = &CPU{Now: flt(g.r["cpu"]) * 100}
		if mx := num(g.r["maxmem"]); mx > 0 {
			u := num(g.r["mem"])
			out.Memory = []Memory{{Name: "Memory", Total: mx, Used: u, Free: mx - u, UsedPercent: float64(u) * 100 / float64(mx)}}
		}
		if mx, u := num(g.r["maxdisk"]), num(g.r["disk"]); mx > 0 && u > 0 { // a VM's disk use is not seen from outside: 0
			out.Storage = []Storage{{Name: "Disk", Size: mx, Free: mx - u, UsedPercent: float64(u) * 100 / float64(mx)}}
		}
	}
	st := "ok"
	switch g.status {
	case "running":
	case "paused", "suspended":
		st = "warn"
	default:
		st = "bad"
	}
	out.Sensors = append(out.Sensors, Sensor{Name: g.label() + " status: " + g.status, Kind: "other", State: st})
	return out, nil
}

// Ports: the guest's network traffic in all (its counters since it started) as one port.
func (p *proxmox) Ports(ctx context.Context) ([]Port, error) {
	if p.vmid == "" {
		return nil, ErrUnsupported
	}
	g, err := p.guest(ctx)
	if err != nil {
		return nil, err
	}
	up := g.status == "running"
	pt := Port{Interface: Interface{Name: "network", Description: "all of the guest's network interfaces", AdminUp: &up, OperUp: &up}, Type: "guest",
		Properties: map[string]any{"disk_read_bytes": num(g.r["diskread"]), "disk_write_bytes": num(g.r["diskwrite"])}}
	pt.Counters.InOctets, pt.Counters.OutOctets = num(g.r["netin"]), num(g.r["netout"])
	return []Port{pt}, nil
}

// guestInterfaces: the network devices of the guest's configuration (net0, net1, ...), with the addresses the guest agent of a VM or the
// container's own list gives for them.
func (p *proxmox) guestInterfaces(ctx context.Context) ([]Interface, error) {
	g, err := p.guest(ctx)
	if err != nil {
		return nil, err
	}
	cv, err := p.get(ctx, "/nodes/"+g.node+"/"+g.kind+"/"+p.vmid+"/config")
	if err != nil {
		return nil, err
	}
	cfg, _ := cv.(map[string]any)
	up := g.status == "running"
	out := pveNets(cfg, g.kind, up)
	if !up {
		return out, nil
	}
	// the addresses in use
	byMAC := map[string]*Interface{}
	for i := range out {
		if out[i].MAC != "" {
			byMAC[out[i].MAC] = &out[i]
		}
	}
	addr := func(mac, a string) {
		x := byMAC[strings.ToLower(mac)]
		if x == nil || a == "" {
			return
		}
		for _, e := range x.Addresses {
			if e == a {
				return
			}
		}
		x.Addresses = append(x.Addresses, a)
	}
	if g.kind == "qemu" {
		if v, err := p.get(ctx, "/nodes/"+g.node+"/qemu/"+url.PathEscape(p.vmid)+"/agent/network-get-interfaces"); err == nil {
			if o, ok := v.(map[string]any); ok {
				for _, ni := range rows(o["result"]) {
					for _, ia := range rows(ni["ip-addresses"]) {
						a := str(ia["ip-address"])
						if strings.HasPrefix(a, "fe80:") || a == "" {
							continue
						}
						addr(str(ni["hardware-address"]), a+"/"+str(ia["prefix"]))
					}
				}
			}
		}
	} else if v, err := p.get(ctx, "/nodes/"+g.node+"/lxc/"+url.PathEscape(p.vmid)+"/interfaces"); err == nil {
		for _, ni := range rows(v) {
			addr(str(ni["hwaddr"]), str(ni["inet"]))
			if a := str(ni["inet6"]); a != "" && !strings.HasPrefix(a, "fe80:") {
				addr(str(ni["hwaddr"]), a)
			}
		}
	}
	return out, nil
}

func ifStr(ok bool, s string) string {
	if ok {
		return s
	}
	return ""
}

// pveNets: the network devices of a guest's configuration (net0, net1, ...) as interfaces; up says whether the guest runs.
func pveNets(cfg map[string]any, kind string, up bool) []Interface {
	var out []Interface
	for i := 0; i < 32; i++ {
		key := fmt.Sprintf("net%d", i)
		raw := str(cfg[key])
		if raw == "" {
			continue
		}
		kv := map[string]string{}
		var first string
		for j, part := range strings.Split(raw, ",") {
			k, v, ok := strings.Cut(part, "=")
			if !ok {
				continue
			}
			kv[k] = v
			if j == 0 && kind == "qemu" { // virtio=BC:24:..: the model, then its MAC
				first = v
			}
		}
		x := Interface{Name: key, MAC: strings.ToLower(firstOf(kv["hwaddr"], first)), AdminUp: boolp(kv["link_down"] != "1"), OperUp: boolp(up && kv["link_down"] != "1")}
		if kind == "lxc" && kv["name"] != "" {
			x.Name = kv["name"]
		}
		x.Description = strings.TrimSpace("bridge " + kv["bridge"] + ifStr(kv["tag"] != "", " VLAN "+kv["tag"]))
		if ip := kv["ip"]; strings.Contains(ip, "/") {
			x.Addresses = append(x.Addresses, ip)
		}
		out = append(out, x)
	}
	return out
}
