package device

import (
	"context"
	"sort"
	"strconv"
	"strings"
)

// OrgDevice is one device of a Meraki organization, as the dashboard lists it.
type OrgDevice struct {
	Name     string `json:"name"`
	Serial   string `json:"serial"`
	Model    string `json:"model,omitempty"`
	Network  string `json:"network,omitempty"`
	Status   string `json:"status,omitempty"` // online, alerting, offline, dormant
	LanIP    string `json:"lan_ip,omitempty"`
	PublicIP string `json:"public_ip,omitempty"`
	MAC      string `json:"mac,omitempty"`
	Firmware string `json:"firmware,omitempty"`
	Tags     string `json:"tags,omitempty"`
}

// orgDevices lists the organization's devices with their serial numbers, models, networks and state.
func (m *meraki) orgDevices(ctx context.Context) ([]OrgDevice, error) {
	org, err := m.orgID(ctx)
	if err != nil {
		return nil, err
	}
	v, err := m.get(ctx, "/organizations/"+org+"/devices?perPage=1000")
	if err != nil {
		return nil, err
	}
	nets := map[string]string{}
	if nv, err := m.get(ctx, "/organizations/"+org+"/networks?perPage=1000"); err == nil {
		for _, n := range rows(nv) {
			nets[str(n["id"])] = str(n["name"])
		}
	}
	state := map[string]map[string]any{}
	if sv, err := m.get(ctx, "/organizations/"+org+"/devices/statuses?perPage=1000"); err == nil {
		for _, d := range rows(sv) {
			state[str(d["serial"])] = d
		}
	}
	var out []OrgDevice
	for _, d := range rows(v) {
		o := OrgDevice{Name: str(d["name"]), Serial: str(d["serial"]), Model: str(d["model"]), Network: firstOf(nets[str(d["networkId"])], str(d["networkId"])),
			LanIP: str(d["lanIp"]), MAC: str(d["mac"]), Firmware: str(d["firmware"])}
		if t, ok := d["tags"].([]any); ok {
			var l []string
			for _, x := range t {
				l = append(l, str(x))
			}
			o.Tags = strings.Join(l, " ")
		}
		if s := state[o.Serial]; s != nil {
			o.Status, o.PublicIP = str(s["status"]), str(s["publicIp"])
			o.LanIP = firstOf(o.LanIP, str(s["lanIp"]))
		}
		if o.Name == "" {
			o.Name = firstOf(o.MAC, o.Serial)
		}
		out = append(out, o)
	}
	sort.SliceStable(out, func(i, j int) bool { return strings.ToLower(out[i].Name) < strings.ToLower(out[j].Name) })
	return out, nil
}

// MemberState is whether one device of a cloud organization is up, as the cloud says it now.
type MemberState struct {
	Serial string `json:"serial"`
	Name   string `json:"name,omitempty"`
	Status string `json:"status"` // the cloud's word: online, alerting, offline, dormant
}

// MemberStater is a driver of a cloud organization (Meraki) that can say which of its devices are up.  The poller asks on
// every poll; a device that is offline raises an alert.
type MemberStater interface {
	MemberStates(ctx context.Context) ([]MemberState, error)
}

// MemberStates is one read of the organization's device statuses (the first 1000), or of the one device the option serial names.
func (m *meraki) MemberStates(ctx context.Context) ([]MemberState, error) {
	org, err := m.orgID(ctx)
	if err != nil {
		return nil, err
	}
	v, err := m.get(ctx, "/organizations/"+org+"/devices/statuses?perPage=1000")
	if err != nil {
		return nil, err
	}
	var out []MemberState
	for _, d := range rows(v) {
		s := MemberState{Serial: str(d["serial"]), Name: firstOf(str(d["name"]), str(d["mac"]), str(d["serial"])), Status: strings.ToLower(str(d["status"]))}
		if s.Serial == "" || (m.serial != "" && !strings.EqualFold(s.Serial, m.serial)) {
			continue
		}
		out = append(out, s)
	}
	return out, nil
}

// Inventory is the organization's devices with their serial numbers, as the FortiGate lists its FortiSwitches and FortiAPs: one
// component each (class module).  One Meraki device (option serial) is a component of its own.
func (m *meraki) Inventory(ctx context.Context) ([]Component, error) {
	if m.serial != "" {
		v, err := m.get(ctx, "/devices/"+m.serial)
		if err != nil {
			return nil, err
		}
		o, _ := v.(map[string]any)
		return []Component{{Index: "1", Class: "chassis", Name: firstOf(str(o["name"]), m.serial), Model: str(o["model"]), Serial: firstOf(str(o["serial"]), m.serial), Vendor: "Cisco Meraki", Firmware: str(o["firmware"])}}, nil
	}
	l, err := m.orgDevices(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]Component, 0, len(l))
	for i, x := range l {
		var d []string
		for _, p := range []string{x.Status, x.Network, x.LanIP, x.PublicIP, x.MAC, x.Tags} {
			if p != "" {
				d = append(d, p)
			}
		}
		out = append(out, Component{Index: strconv.Itoa(i + 1), Class: "module", Name: x.Name, Descr: strings.Join(d, " · "), Model: x.Model, Serial: x.Serial, Vendor: "Cisco Meraki", Firmware: x.Firmware,
			Site: x.Network, Status: x.Status, IP: x.LanIP, PublicIP: x.PublicIP, MAC: x.MAC, Tags: x.Tags})
	}
	return out, nil
}
