package nms

import (
	"fmt"
	"sort"

	"indir/device"
	"indir/internal/core"
)

// GatewayOutage is a gateway (a site) that no node can serve now: every node of the site is down or has dropped out of it, so
// the devices that are behind it and behind no other working gateway are not being polled.
type GatewayOutage struct {
	Group   core.GroupConfig
	Nodes   []string        // the nodes of the site, by name
	Devices []device.Device // the devices that are unreachable because of it
}

// maxOutageDevices is how many devices an alert names; the rest are counted.
const maxOutageDevices = 200

// label is how the gateway is called in an alert.
func (o GatewayOutage) label() string {
	return core.FirstNonEmpty(o.Group.Name, fmt.Sprintf("group %d", o.Group.GroupID))
}

// state is the alert reading of the outage: one line, and the devices below it.
func (o GatewayOutage) state() AlertState {
	nodes := "no node is configured for its site"
	if len(o.Nodes) > 0 {
		nodes = "no node of its site answers (" + joinWords(o.Nodes) + ")"
	}
	// from here a gateway that is down and one that is only cut off from the rest of the network look the same
	msg := fmt.Sprintf("gateway %s is down or cut off from the rest of the cluster: %s", o.label(), nodes)
	var detail []string
	for i, d := range o.Devices {
		if i == maxOutageDevices {
			detail = append(detail, fmt.Sprintf("... and %d more", len(o.Devices)-maxOutageDevices))
			break
		}
		line := d.Name
		if d.Address != "" {
			line += " (" + d.Address + ")"
		}
		detail = append(detail, line+" is unreachable from here")
	}
	switch len(o.Devices) {
	case 0:
		msg += "; every device behind it has another gateway that works"
	case 1:
		msg += "; 1 device behind it is not being polled from here and is unreachable"
	default:
		msg += fmt.Sprintf("; %d devices behind it are not being polled from here and are unreachable", len(o.Devices))
	}
	return AlertState{Rule: "gateway_down", Subject: o.label(), Bad: true, Message: msg, Detail: detail}
}

func joinWords(l []string) string {
	s := ""
	for i, w := range l {
		if i > 0 {
			s += ", "
		}
		s += w
	}
	return s
}

// gatewayOutages finds the gateways that have devices and no node able to poll them (see Candidates: a node that is up and on the
// site), the devices that are unreachable because of it, and the nodes whose own loss it explains (every gateway a node belongs to
// is down), by address and by name.  A node not heard from since this one started is taken to be up.
func gatewayOutages(devs []device.Device, groups []core.GroupConfig, ms []Member) ([]GatewayOutage, map[string]bool) {
	site := func(g core.GroupConfig) []Member {
		var out []Member
		for _, m := range ms {
			if !m.Offnet[g.GroupID] && !core.ContainsStr(g.ExcludedNodes, m.NodeID) {
				out = append(out, m)
			}
		}
		return out
	}
	down, used := map[int]bool{}, map[int]bool{} // used: the gateways that have a device to poll
	for _, g := range groups {
		n := 0
		for _, d := range devs {
			if !d.Disabled && core.ContainsStr(g.Devices, d.Name) {
				n++
			}
		}
		if n == 0 {
			continue
		}
		used[g.GroupID] = true
		alive := false
		for _, m := range site(g) {
			if m.Up || m.Checking {
				alive = true
			}
		}
		if !alive {
			down[g.GroupID] = true
		}
	}
	if len(down) == 0 {
		return nil, nil
	}
	// a device is unreachable when every gateway it is on is down
	cut := map[string]bool{}
	for _, d := range devs {
		if d.Disabled {
			continue
		}
		on, ok := 0, true
		for _, g := range groups {
			if core.ContainsStr(g.Devices, d.Name) {
				on++
				if !down[g.GroupID] {
					ok = false
				}
			}
		}
		if on > 0 && ok {
			cut[d.Name] = true
		}
	}
	var outs []GatewayOutage
	for _, g := range groups {
		if !down[g.GroupID] {
			continue
		}
		o := GatewayOutage{Group: g}
		for _, m := range site(g) {
			o.Nodes = append(o.Nodes, core.FirstNonEmpty(m.Name, core.FirstNonEmpty(m.Addr, m.NodeID)))
		}
		sort.Strings(o.Nodes)
		for _, d := range devs {
			if cut[d.Name] && core.ContainsStr(g.Devices, d.Name) {
				o.Devices = append(o.Devices, d)
			}
		}
		sort.Slice(o.Devices, func(i, j int) bool { return o.Devices[i].Name < o.Devices[j].Name })
		outs = append(outs, o)
	}
	sort.Slice(outs, func(i, j int) bool { return outs[i].label() < outs[j].label() })
	held := map[string]bool{}
	for _, m := range ms {
		if m.Self {
			continue
		}
		in, all := 0, true
		for _, g := range groups {
			if used[g.GroupID] && !m.Offnet[g.GroupID] && !core.ContainsStr(g.ExcludedNodes, m.NodeID) {
				in++
				if !down[g.GroupID] {
					all = false
				}
			}
		}
		if in > 0 && all {
			held[m.Addr] = true
			if m.Name != "" {
				held[m.Name] = true
			}
		}
	}
	return outs, held
}
