package device

import (
	"context"
	"fmt"
	"net/url"
	"regexp"
	"strings"
)

// A Datacenter Manager device with options remote and vmid is one virtual machine or container of one remote, read through Datacenter
// Manager (so the machine is found wherever the remote runs it): its state, CPU, memory, disk and network traffic from /resources/list,
// and its network devices from the guest's configuration (no addresses: Datacenter Manager does not pass the guest agent through).

var pdmRemoteRE = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,63}$`)

// guest is the machine's resource row and its kind.
func (p *pdm) guest(ctx context.Context) (map[string]any, string, error) {
	v, err := p.get(ctx, "/resources/list")
	if err != nil {
		return nil, "", err
	}
	for _, rem := range rows(v) {
		if firstOf(str(rem["remote"]), str(rem["id"]), str(rem["name"])) != p.remote {
			continue
		}
		if e := str(rem["error"]); e != "" {
			return nil, "", fmt.Errorf("Datacenter Manager cannot reach the remote %s: %s", p.remote, RedactText(e))
		}
		for _, r := range rows(rem["resources"]) {
			typ := pdmKind(str(r["type"]))
			if (typ == "qemu" || typ == "lxc") && str(r["vmid"]) == p.vmid {
				return r, typ, nil
			}
		}
	}
	return nil, "", fmt.Errorf("no VM or container %s in the remote %s (it was deleted, or the token may not see it)", p.vmid, p.remote)
}

func pdmLabel(kind string) string {
	if kind == "lxc" {
		return "LXC"
	}
	return "VM"
}

func (p *pdm) guestFacts(ctx context.Context) (Facts, error) {
	r, kind, err := p.guest(ctx)
	if err != nil {
		return Facts{}, err
	}
	f := Facts{Hostname: firstOf(str(r["name"]), p.d.Name), Vendor: "Proxmox", Serial: p.vmid, UptimeS: num(r["uptime"])}
	f.Model = fmt.Sprintf("%s on %s/%s, %d CPU, %s", pdmLabel(kind), p.remote, str(r["node"]), num(r["maxcpu"]), pveBytes(num(r["maxmem"])))
	return f, nil
}

func (p *pdm) guestAlerts(ctx context.Context) ([]string, error) {
	r, kind, err := p.guest(ctx)
	if err != nil {
		return nil, err
	}
	if st := str(r["status"]); st != "running" && num(r["template"]) != 1 && r["template"] != true {
		return []string{pdmLabel(kind) + " " + p.vmid + " is " + st}, nil
	}
	return nil, nil
}

// Resources: the guest's CPU, memory and disk as the host sees them, and its state.
func (p *pdm) Resources(ctx context.Context) (Resources, error) {
	if p.vmid == "" {
		return Resources{}, ErrUnsupported
	}
	r, kind, err := p.guest(ctx)
	if err != nil {
		return Resources{}, err
	}
	var out Resources
	st := str(r["status"])
	if st == "running" {
		out.CPU = &CPU{Now: flt(r["cpu"]) * 100}
		if mx := num(r["maxmem"]); mx > 0 {
			u := num(r["mem"])
			out.Memory = []Memory{{Name: "Memory", Total: mx, Used: u, Free: mx - u, UsedPercent: float64(u) * 100 / float64(mx)}}
		}
		if mx, u := num(r["maxdisk"]), num(r["disk"]); mx > 0 && u > 0 {
			out.Storage = []Storage{{Name: "Disk", Size: mx, Free: mx - u, UsedPercent: float64(u) * 100 / float64(mx)}}
		}
	}
	s := "ok"
	switch st {
	case "running":
	case "paused", "suspended":
		s = "warn"
	default:
		s = "bad"
	}
	out.Sensors = []Sensor{{Name: pdmLabel(kind) + " status: " + st, Kind: "other", State: s}}
	return out, nil
}

// Ports: the guest's network traffic in all, as one port.
func (p *pdm) Ports(ctx context.Context) ([]Port, error) {
	if p.vmid == "" {
		return nil, ErrUnsupported
	}
	r, _, err := p.guest(ctx)
	if err != nil {
		return nil, err
	}
	up := str(r["status"]) == "running"
	pt := Port{Interface: Interface{Name: "network", Description: "all of the guest's network interfaces", AdminUp: &up, OperUp: &up}, Type: "guest",
		Properties: map[string]any{"disk_read_bytes": num(r["diskread"]), "disk_write_bytes": num(r["diskwrite"])}}
	pt.Counters.InOctets, pt.Counters.OutOctets = num(r["netin"]), num(r["netout"])
	return []Port{pt}, nil
}

func (p *pdm) guestInterfaces(ctx context.Context) ([]Interface, error) {
	r, kind, err := p.guest(ctx)
	if err != nil {
		return nil, err
	}
	q := "?state=active" // the running configuration; Datacenter Manager requires it
	if n := str(r["node"]); pveNodeRE.MatchString(n) {
		q += "&node=" + url.QueryEscape(n)
	}
	cv, err := p.get(ctx, "/pve/remotes/"+url.PathEscape(p.remote)+"/"+kind+"/"+url.PathEscape(p.vmid)+"/config"+q)
	if err != nil {
		return nil, err
	}
	cfg, _ := cv.(map[string]any)
	return pveNets(cfg, kind, strings.EqualFold(str(r["status"]), "running")), nil
}
