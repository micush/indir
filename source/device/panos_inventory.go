package device

import (
	"context"
	"errors"
	"regexp"
	"sort"
	"strconv"
	"strings"
)

// Inventory of a Palo Alto firewall: the members of its HA pair with their serial numbers (or the one chassis), its power supplies and fans, the transceivers in its ports and the versions of
// its content packages.  A Panorama lists the firewalls it manages.  A command the model does not have leaves its rows out.
func (p *panos) Inventory(ctx context.Context) ([]Component, error) {
	s, err := p.system(ctx)
	if err != nil {
		return nil, err
	}
	const vendor = "Palo Alto Networks"
	out := []Component{{Index: "chassis", Class: "Chassis", Name: str(s["hostname"]), Descr: str(s["family"]), Model: str(s["model"]),
		Serial: str(s["serial"]), Vendor: vendor, Software: str(s["sw-version"]), MAC: str(s["mac-address"]), IP: str(s["ip-address"])}}
	// optional reads one part: a device that refuses it just has none
	optional := func(cmd string) (any, error) {
		v, err := p.get(ctx, cmd)
		if err != nil && ctx.Err() == nil {
			var se *statusError
			if errors.As(err, &se) {
				return nil, nil
			}
		}
		return v, err
	}
	if !p.panorama() {
		v, err := optional("<show><high-availability><state></state></high-availability></show>")
		if err != nil {
			return nil, err
		}
		if pair := panMembers(out[0], v); pair != nil {
			out = pair
		}
	}
	if p.panorama() {
		v, err := optional("<show><devices><all></all></devices></show>")
		if err != nil {
			return nil, err
		}
		var fws []Component
		seen := map[string]bool{}
		walkNamed(v, func(m map[string]any) {
			sn := firstOf(str(m["serial"]), str(m["name"]))
			if str(m["model"]) == "" || sn == "" || seen[sn] {
				return
			}
			seen[sn] = true
			state := "connected"
			if strings.EqualFold(str(m["connected"]), "no") {
				state = "not connected"
			}
			fws = append(fws, Component{Index: "fw/" + sn, Class: "Firewall", Name: str(m["hostname"]), Descr: state, Status: state,
				Model: str(m["model"]), Serial: sn, Software: str(m["sw-version"]), IP: str(m["ip-address"]), Vendor: vendor})
		})
		sort.Slice(fws, func(i, j int) bool { return fws[i].Name+fws[i].Serial < fws[j].Name+fws[j].Serial })
		out = append(out, fws...)
	} else {
		for _, part := range []struct{ class, cmd string }{
			{"Power supply", "<show><system><environmentals><power-supply></power-supply></environmentals></system></show>"},
			{"Fan", "<show><system><environmentals><fans></fans></environmentals></system></show>"},
		} {
			v, err := optional(part.cmd)
			if err != nil {
				return nil, err
			}
			out = append(out, panParts(part.class, v)...)
		}
		v, err := optional("<show><system><state><filter-pretty>sys.s*.p*.phy</filter-pretty></state></system></show>")
		if err != nil {
			return nil, err
		}
		text, _ := v.(string)
		out = append(out, panOptics(text)...)
	}
	for _, c := range []struct{ key, name string }{
		{"app-version", "Applications"}, {"threat-version", "Threats"}, {"av-version", "Antivirus"}, {"wildfire-version", "WildFire"},
		{"url-filtering-version", "URL filtering"}, {"global-protect-client-package-version", "GlobalProtect client"},
	} {
		if ver := str(s[c.key]); ver != "" && ver != "0" && ver != "0.0.0" {
			out = append(out, Component{Index: "content/" + c.key, Class: "Content", Name: c.name, Software: ver})
		}
	}
	return out, nil
}

// panMembers are the two firewalls of an HA pair, this one first, from "show high-availability state": nil when not paired.
// The names are the host name and the peer's management address, which stay put across a failover.
func panMembers(chassis Component, v any) []Component {
	m, _ := v.(map[string]any)
	g, _ := m["group"].(map[string]any)
	local, _ := g["local-info"].(map[string]any)
	peer, _ := g["peer-info"].(map[string]any)
	if str(m["enabled"]) != "yes" || local == nil || peer == nil {
		return nil
	}
	addr := func(s string) string { a, _, _ := strings.Cut(s, "/"); return a }
	me := chassis
	me.Index, me.Class = "member/local", "Cluster member"
	me.Status = strings.ToLower(str(local["state"]))
	me.Descr = me.Status + " (this unit)"
	other := Component{Index: "member/peer", Class: "Cluster member", Status: strings.ToLower(str(peer["state"])), Vendor: chassis.Vendor,
		Model: firstOf(str(peer["platform-model"]), chassis.Model), Serial: str(peer["serial-num"]), IP: addr(str(peer["mgmt-ip"])),
		Software: str(peer["build-rel"])}
	other.Name, other.Descr = firstOf(other.IP, "peer"), other.Status
	return []Component{me, other}
}

// panParts are the power supplies or fans of "show system environmentals": every entry with a description.
func panParts(class string, v any) []Component {
	var out []Component
	for _, x := range panSensors("", "", "", v) {
		m := x.Raw
		state := "ok"
		switch {
		case strings.EqualFold(str(m["Inserted"]), "false"):
			state = "not inserted"
		case x.State == "alarm":
			state = "alarm"
		}
		name := strings.TrimSpace(strings.TrimSuffix(x.Name, " RPM"))
		out = append(out, Component{Index: strings.ToLower(class) + "/" + strconv.Itoa(len(out)+1), Class: class, Name: name, Descr: state, Status: state})
	}
	return out
}

var (
	panPhyRE   = regexp.MustCompile(`^sys\.s(\d+)\.p(\d+)\.phy:`)
	panPhyKVRE = regexp.MustCompile(`^\s*"?([A-Za-z0-9_-]+)"?\s*:\s*(.*?)\s*,?\s*$`)
)

// panOptics reads the transceivers out of the text of "show system state filter-pretty sys.s*.p*.phy": a block per port, with an
// sfp part that names the maker, the part and the serial number.
func panOptics(text string) []Component {
	type port struct {
		slot, n int
		kv      map[string]string
	}
	var ports []*port
	var cur *port
	for _, line := range strings.Split(text, "\n") {
		line = strings.TrimRight(line, "\r")
		if m := panPhyRE.FindStringSubmatch(strings.TrimSpace(line)); m != nil {
			slot, _ := strconv.Atoi(m[1])
			n, _ := strconv.Atoi(m[2])
			cur = &port{slot: slot, n: n, kv: map[string]string{}}
			ports = append(ports, cur)
			continue
		}
		if m := panPhyKVRE.FindStringSubmatch(line); cur != nil && m != nil {
			if v := strings.Trim(m[2], `" `); v != "" && !strings.HasPrefix(v, "{") {
				cur.kv[strings.ToLower(m[1])] = v
			}
		}
	}
	sort.Slice(ports, func(i, j int) bool { return ports[i].slot*1000+ports[i].n < ports[j].slot*1000+ports[j].n })
	var out []Component
	for _, p := range ports {
		part, serial := p.kv["vendor-part-number"], firstOf(p.kv["vendor-serial-number"], p.kv["vendor-part-serial"], p.kv["vendor-serial"])
		if part == "" && serial == "" {
			continue // an empty cage, or a copper port
		}
		name := "ethernet" + strconv.Itoa(p.slot) + "/" + strconv.Itoa(p.n)
		out = append(out, Component{Index: "sfp/" + name, Class: "Transceiver", Name: name, Descr: firstOf(p.kv["transceiver"], p.kv["media"], p.kv["identifier"]),
			Model: part, Serial: serial, Vendor: p.kv["vendor-name"], Hardware: p.kv["vendor-part-rev"]})
	}
	return out
}
