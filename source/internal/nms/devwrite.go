package nms

import (
	"context"
	"errors"
	"fmt"
	"net"
	"strings"
	"time"

	"indir/device"
	"indir/internal/core"
)

// What the monitor's pages change on a device: a port's admin state (shutdown, no shutdown) and a restart.  Both are done by the
// node that polls the device, with the device's own login, through the driver's typed change (checkpoint, read back, rollback; the
// driver refuses the port the daemon reaches the device on) or its restart request; the node keeps an event of it, so the device's events say who did it.  Only a session that may change things
// reaches these (the web layer refuses a read-only one before it asks).

const portChangeWait = 150 * time.Second

// ChangeReply is what a port change or a restart did, as the page shows it.
type ChangeReply struct {
	Changes   []device.PortChange `json:"changes,omitempty"`
	Unchanged []string            `json:"unchanged,omitempty"`
	Applied   bool                `json:"applied"`
	Note      string              `json:"note,omitempty"`
}

// ownsDevice says whether this node polls the device.
func (s *Service) ownsDevice(dev string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.devs[dev] != nil && s.pollsLocked(dev)
}

// addressesOf are the addresses a device's name or address stands for.
func addressesOf(addr string) []string {
	h := strings.Trim(strings.TrimSpace(addr), "[]")
	if ip := net.ParseIP(h); ip != nil {
		return []string{ip.String()}
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	l, err := net.DefaultResolver.LookupHost(ctx, h)
	if err != nil {
		return nil
	}
	out := make([]string, 0, len(l))
	for _, a := range l {
		if ip := net.ParseIP(a); ip != nil {
			out = append(out, ip.String())
		}
	}
	return out
}

// carriesAddress names the port among the ones to shut down that holds one of the device's own addresses: the way this daemon
// reaches it, so shutting it would cut the daemon off from the device (and from undoing it).  The drivers have the same check,
// but it is one of the guards that are off unless INDIR_DEVICE_GUARDS=1, and a click on a page is not worth that risk.
func carriesAddress(ifs []device.Interface, ports []string, addrs []string) string {
	if len(addrs) == 0 {
		return ""
	}
	want := map[string]bool{}
	for _, p := range ports {
		want[strings.ToLower(p)] = true
	}
	for _, i := range ifs {
		if !want[strings.ToLower(i.Name)] {
			continue
		}
		for _, a := range i.Addresses {
			if ip, _, err := net.ParseCIDR(a); err == nil {
				a = ip.String()
			} else if ip := net.ParseIP(a); ip != nil {
				a = ip.String()
			}
			for _, m := range addrs {
				if a == m {
					return i.Name
				}
			}
		}
	}
	return ""
}

func (s *Service) deviceEvent(dev, kind, subject, text, who string) {
	s.deviceEventSev(dev, kind, subject, text, who, "info")
}

// ChangeFailed keeps the failure of a change asked for in the background as an event of the device, since nobody waits for its answer.
func (s *Service) ChangeFailed(dev, port, what string, err error, who string) {
	text := what + " failed: " + err.Error()
	if port != "" {
		text = "port " + port + " " + text
	}
	s.deviceEventSev(dev, "change", port, text, who, "warn")
}

func (s *Service) deviceEventSev(dev, kind, subject, text, who, sev string) {
	if who != "" {
		text += " by " + who
	}
	if err := s.Store.AddEvents([]Event{{T: time.Now().Unix(), Device: dev, Node: s.selfID, Kind: kind, Subject: subject, Severity: sev, Text: text}}); err != nil {
		core.Warnf("nms: %s: keeping an event: %v", dev, err)
	}
	core.Warnf("nms: %s: %s", dev, text)
}

// changePorts shuts down or brings up the ports named, on a device this node polls.
func (s *Service) changePorts(dev, action string, ports []string, value, who string) (ChangeReply, error) {
	var rep ChangeReply
	switch action {
	case device.ActShutdown, device.ActNoShutdown, device.ActDescription, device.ActClearDescription, device.ActClearCounters:
	default:
		return rep, errors.New("action: shutdown, no_shutdown, description, clear_description or clear_counters")
	}
	c := device.Change{Action: action, Ports: ports, Value: value}
	if err := c.Validate(); err != nil {
		return rep, err
	}
	devs, creds, _ := s.inventory()
	for _, d := range devs {
		if d.Name != dev {
			continue
		}
		can := device.CanShutdownPorts
		switch action {
		case device.ActDescription, device.ActClearDescription:
			can = device.CanDescribePorts
		case device.ActClearCounters:
			can = device.CanClearCounters
		}
		if !can(d.Platform) {
			return rep, fmt.Errorf("a port of a %s device is not changed from here", d.Platform)
		}
		drv, err := s.open(d, creds[d.Credential])
		if err != nil {
			return rep, err
		}
		defer drv.Close(context.Background())
		ch, ok := drv.(device.Changer)
		if !ok {
			return rep, fmt.Errorf("a port of a %s device is not changed from here", d.Platform)
		}
		ctx, cancel := context.WithTimeout(context.Background(), portChangeWait)
		defer cancel()
		if action == device.ActShutdown {
			if ifs, err := drv.Interfaces(ctx); err == nil {
				if p := carriesAddress(ifs, ports, addressesOf(d.Address)); p != "" {
					return rep, fmt.Errorf("%s holds the address this daemon reaches %s on; shutting it down would cut %s off", p, dev, dev)
				}
			}
		}
		res, err := ch.Change(ctx, c, false)
		rep = ChangeReply{Changes: res.Changes, Unchanged: res.Unchanged, Applied: res.Applied, Note: res.Note}
		if res.RolledBack {
			rep.Note = strings.TrimSpace("The old state was put back. " + rep.Note)
		}
		if err != nil {
			return rep, err
		}
		verb := map[string]string{device.ActShutdown: "shut down", device.ActNoShutdown: "brought up", device.ActDescription: "described", device.ActClearDescription: "description removed", device.ActClearCounters: "counters cleared"}[action]
		for _, pc := range res.Changes {
			s.deviceEvent(dev, "change", pc.Port, "port "+pc.Port+" "+verb, who)
		}
		return rep, nil
	}
	return rep, fmt.Errorf("no device %q", dev)
}

// rebootDevice asks a device this node polls to restart.  Nothing is read afterwards: the device is going away.
func (s *Service) rebootDevice(dev, who string) (ChangeReply, error) {
	var rep ChangeReply
	devs, creds, _ := s.inventory()
	for _, d := range devs {
		if d.Name != dev {
			continue
		}
		if !device.CanReboot(d.Platform) {
			return rep, fmt.Errorf("a %s device is not restarted from here", d.Platform)
		}
		drv, err := s.open(d, creds[d.Credential])
		if err != nil {
			return rep, err
		}
		defer drv.Close(context.Background())
		raw, ok := device.RebootRaw(drv, d.Platform)
		rc, isRaw := drv.(device.RawChanger)
		if !ok || !isRaw {
			return rep, fmt.Errorf("a %s device is not restarted from here", d.Platform)
		}
		ctx, cancel := context.WithTimeout(context.Background(), portChangeWait)
		defer cancel()
		res, err := rc.RawChange(ctx, raw, false)
		if err != nil {
			return rep, err
		}
		rep = ChangeReply{Applied: res.Applied, Note: res.Note}
		s.deviceEvent(dev, "change", "", "restart asked", who)
		return rep, nil
	}
	return rep, fmt.Errorf("no device %q", dev)
}

func (s *Service) askOwner(ctx context.Context, m queryMsg, wait time.Duration) (ChangeReply, error) {
	reps, _ := s.fan(ctx, m, wait)
	for _, r := range reps {
		if !r.Done {
			continue
		}
		var out ChangeReply
		if r.Chg != nil {
			out = *r.Chg
		}
		if r.Err != "" {
			return out, errors.New(r.Err)
		}
		return out, nil
	}
	return ChangeReply{}, errors.New("no node polls " + m.Device + " now (it is paused, or not in the inventory)")
}

// ChangePorts shuts down or brings up ports of a device, or sets or removes their description, asked of the node that polls it;
// who is the account that asked.
func (s *Service) ChangePorts(ctx context.Context, dev, action string, ports []string, value, who string) (ChangeReply, error) {
	return s.askOwner(ctx, queryMsg{Op: "portchange", Device: dev, Action: action, Ports: ports, Value: value, User: who}, portChangeWait+10*time.Second)
}

// Reboot restarts a device, asked of the node that polls it.
func (s *Service) Reboot(ctx context.Context, dev, who string) (ChangeReply, error) {
	return s.askOwner(ctx, queryMsg{Op: "reboot", Device: dev, User: who}, portChangeWait+10*time.Second)
}

func firstPort(l []string) string {
	if len(l) == 1 {
		return l[0]
	}
	return ""
}

// setAccessVLAN puts one access port of a device this node polls in another VLAN.  A port that is not an access port is refused.
func (s *Service) setAccessVLAN(dev, port string, vlan int, who string) (ChangeReply, error) {
	var rep ChangeReply
	if port == "" {
		return rep, errors.New("name one port")
	}
	devs, creds, _ := s.inventory()
	for _, d := range devs {
		if d.Name != dev {
			continue
		}
		if !device.CanSetVLAN(d.Platform) {
			return rep, fmt.Errorf("the VLAN of a port of a %s device is not changed from here", d.Platform)
		}
		drv, err := s.open(d, creds[d.Credential])
		if err != nil {
			return rep, err
		}
		defer drv.Close(context.Background())
		v, ok := drv.(device.AccessVLANer)
		if !ok {
			return rep, fmt.Errorf("the VLAN of a port of a %s device is not changed from here", d.Platform)
		}
		ctx, cancel := context.WithTimeout(context.Background(), portChangeWait)
		defer cancel()
		res, err := v.SetAccessVLAN(ctx, port, vlan, false)
		rep = ChangeReply{Changes: res.Changes, Unchanged: res.Unchanged, Applied: res.Applied, Note: res.Note}
		if res.RolledBack {
			rep.Note = strings.TrimSpace("The old VLAN was set again. " + rep.Note)
		}
		if err != nil {
			return rep, err
		}
		for _, pc := range res.Changes {
			s.deviceEvent(dev, "change", pc.Port, fmt.Sprintf("port %s moved from VLAN %s to VLAN %s", pc.Port, pc.Before, pc.After), who)
		}
		return rep, nil
	}
	return rep, fmt.Errorf("no device %q", dev)
}

// SetAccessVLAN puts an access port of a device in another VLAN, asked of the node that polls it.
func (s *Service) SetAccessVLAN(ctx context.Context, dev, port string, vlan int, who string) (ChangeReply, error) {
	return s.askOwner(ctx, queryMsg{Op: "portvlan", Device: dev, Ports: []string{port}, VLAN: vlan, User: who}, portChangeWait+10*time.Second)
}

// setPeerAdmin shuts a BGP neighbor of a device this node polls down, or brings it back; ports holds its address, value its VRF.
func (s *Service) setPeerAdmin(dev, addr, vrf, action, who string) (ChangeReply, error) {
	var rep ChangeReply
	if action != device.ActShutdown && action != device.ActNoShutdown {
		return rep, errors.New("action: shutdown or no_shutdown")
	}
	down := action == device.ActShutdown
	devs, creds, _ := s.inventory()
	for _, d := range devs {
		if d.Name != dev {
			continue
		}
		if !device.CanPeerAdmin(d.Platform) {
			return rep, fmt.Errorf("a BGP neighbor of a %s device is not shut down from here", d.Platform)
		}
		drv, err := s.open(d, creds[d.Credential])
		if err != nil {
			return rep, err
		}
		defer drv.Close(context.Background())
		pa, ok := drv.(device.PeerAdminer)
		if !ok {
			return rep, fmt.Errorf("a BGP neighbor of a %s device is not shut down from here", d.Platform)
		}
		ctx, cancel := context.WithTimeout(context.Background(), portChangeWait)
		defer cancel()
		res, err := pa.SetPeerAdmin(ctx, device.PeerRef{Address: addr, VRF: vrf}, down)
		rep = ChangeReply{Note: res.Note}
		if err != nil {
			return rep, err
		}
		if res.Unchanged {
			rep.Unchanged = []string{addr}
			return rep, nil
		}
		rep.Applied = true
		rep.Changes = []device.PortChange{{Port: addr, Field: "admin", Before: map[bool]string{true: "shutdown", false: "up"}[res.Before], After: map[bool]string{true: "shutdown", false: "up"}[down]}}
		what := "shut down"
		if !down {
			what = "brought up"
		}
		in := ""
		if vrf != "" && !strings.EqualFold(vrf, "default") {
			in = " in VRF " + vrf
		}
		s.deviceEvent(dev, "change", addr, "BGP neighbor "+addr+in+" "+what, who)
		return rep, nil
	}
	return rep, fmt.Errorf("no device %q", dev)
}

// SetPeerAdmin shuts a BGP neighbor down or brings it back, asked of the node that polls the device.
func (s *Service) SetPeerAdmin(ctx context.Context, dev, addr, vrf, action, who string) (ChangeReply, error) {
	return s.askOwner(ctx, queryMsg{Op: "peeradmin", Device: dev, Ports: []string{addr}, Value: vrf, Action: action, User: who}, portChangeWait+10*time.Second)
}
