package nms

import (
	"fmt"
	"math"
	"sort"
	"strconv"
	"strings"

	"indir/device"
)

// Changes are the events between the previous snapshot of a device and the new one.  A part that was not read in the new round
// (its time did not move) is not compared, and neither is a part the previous snapshot never had: the first round of a device
// (or of a part) records what is there, it does not report all of it as new.
func Changes(old, nu *Snapshot) []Event {
	if nu == nil {
		return nil
	}
	var out []Event
	ev := func(kind, subj, from, to, sev, text string) {
		out = append(out, Event{T: nu.At, Device: nu.Device, Node: nu.Node, Kind: kind, Subject: subj, From: from, To: to, Severity: sev, Text: text})
	}
	if old == nil {
		if nu.Status == "bad" {
			ev("device", "", "", "bad", "bad", "Not answering: "+nu.Detail)
		}
		return out
	}
	// the device as a whole
	if old.Status != nu.Status && (old.Status == "bad" || nu.Status == "bad") {
		if nu.Status == "bad" {
			ev("device", "", old.Status, nu.Status, "bad", "Not answering: "+nu.Detail)
		} else {
			ev("device", "", old.Status, nu.Status, "ok", "Answering again")
		}
	}
	if nu.Status == "bad" {
		if nu.PortsOnly && old.PortChecksAt > 0 && nu.PortChecksAt > old.PortChecksAt { // the ports were tried: say which closed
			out = append(out, portCheckChanges(old, nu)...)
		}
		return out // nothing else was read
	}
	if old.PortsAt > 0 && nu.PortsAt > old.PortsAt {
		out = append(out, portChanges(old, nu)...)
	}
	if old.NeighAt > 0 && nu.NeighAt > old.NeighAt {
		out = append(out, neighborChanges(old, nu)...)
	}
	if old.PeersAt > 0 && nu.PeersAt > old.PeersAt && old.Peers != nil && nu.Peers != nil && !old.peersQuiet() && !nu.peersQuiet() {
		out = append(out, peerChanges(old, nu)...)
	}
	if old.ResAt > 0 && nu.ResAt > old.ResAt && old.Resources != nil && nu.Resources != nil {
		out = append(out, sensorChanges(old, nu)...)
	}
	// "ok" is no HA state: an earlier version could read it off a BIG-IP in place of active or passive, and snapshots it kept have it
	if old.Resources != nil && nu.Resources != nil && haState(old.Resources.HA) != "" && haState(nu.Resources.HA) != "" && old.Resources.HA != nu.Resources.HA {
		out = append(out, Event{T: nu.At, Device: nu.Device, Node: nu.Node, Kind: "ha", Subject: nu.Device, From: old.Resources.HA, To: nu.Resources.HA,
			Severity: "warn", Text: "HA state: " + old.Resources.HA + " → " + nu.Resources.HA})
	}
	if old.ProbesAt > 0 && nu.ProbesAt > old.ProbesAt {
		out = append(out, probeChanges(old, nu)...)
	}
	if old.ServicesAt > 0 && nu.ServicesAt > old.ServicesAt {
		out = append(out, serviceChanges(old, nu)...)
	}
	if old.MembersAt > 0 && nu.MembersAt > old.MembersAt {
		out = append(out, memberChanges(old, nu)...)
	}
	if old.PortChecksAt > 0 && nu.PortChecksAt > old.PortChecksAt {
		out = append(out, portCheckChanges(old, nu)...)
	}
	if old.InventoryAt > 0 && nu.InventoryAt > old.InventoryAt {
		out = append(out, inventoryChanges(old, nu)...)
	}
	if old.WirelessAt > 0 && nu.WirelessAt > old.WirelessAt && old.Wireless != nil && nu.Wireless != nil && nu.Wireless.Protocols["self"] == nil {
		out = append(out, wirelessChanges(old, nu)...)
	}
	if old.FactsAt > 0 && nu.FactsAt > old.FactsAt && old.Facts != nil && nu.Facts != nil {
		if old.Facts.OSVersion != "" && nu.Facts.OSVersion != "" && old.Facts.OSVersion != nu.Facts.OSVersion {
			ev("device", "software", old.Facts.OSVersion, nu.Facts.OSVersion, "info", "Software changed from "+old.Facts.OSVersion+" to "+nu.Facts.OSVersion)
		}
		if old.Facts.UptimeS > 0 && nu.Facts.UptimeS > 0 && nu.Facts.UptimeS+(nu.FactsAt-old.FactsAt) < old.Facts.UptimeS {
			ev("device", "uptime", "", "", "warn", "Restarted (up "+fmtDur(nu.Facts.UptimeS)+")")
		}
	}
	return out
}

func haState(s string) string {
	if s == "ok" {
		return ""
	}
	return s
}

// sortedAddrs is a port's addresses in one order: a device may hand the same ones over in another order each time.
func sortedAddrs(a []string) []string {
	out := append([]string(nil), a...)
	sort.Strings(out)
	return out
}

func operWord(p device.Port) string {
	switch {
	case p.AdminUp != nil && !*p.AdminUp:
		return "admin down"
	case p.OperUp == nil:
		return ""
	case *p.OperUp:
		return "up"
	}
	return "down"
}

func portChanges(old, nu *Snapshot) []Event {
	was := map[string]device.Port{}
	// hadV6: whether the device had an IPv6 address on any interface last time.  A driver that starts reading IPv6 (IOS-XE in
	// v33) adds them to every interface at once; that is not a change of the device's addresses.
	hadV6 := false
	for _, p := range old.Ports {
		was[p.Name] = p
		for _, a := range p.Addresses {
			hadV6 = hadV6 || strings.Contains(a, ":")
		}
	}
	var out []Event
	for _, p := range nu.Ports {
		o, ok := was[p.Name]
		if !ok {
			continue // a new interface (a module put in, a VLAN made) is not an outage
		}
		oa, na := sortedAddrs(o.Addresses), sortedAddrs(p.Addresses)
		if was, now := strings.Join(oa, ", "), strings.Join(na, ", "); was != now && !(!hadV6 && onlyAddsV6(oa, na)) {
			out = append(out, Event{T: nu.At, Device: nu.Device, Node: nu.Node, Kind: "interface", Subject: p.Name, From: was, To: now, Severity: "info",
				Text: "Interface " + p.Name + " addresses " + addrWords(was) + " → " + addrWords(now)})
		}
		a, b := operWord(o), operWord(p)
		if a == "" || b == "" || a == b {
			continue
		}
		sev := "info"
		switch {
		case b == "down" && a == "up":
			sev = "bad"
		case b == "up":
			sev = "ok"
		}
		desc := ""
		if p.Description != "" {
			desc = " (" + p.Description + ")"
		}
		out = append(out, Event{T: nu.At, Device: nu.Device, Node: nu.Node, Kind: "interface", Subject: p.Name, From: a, To: b, Severity: sev,
			Text: "Interface " + p.Name + desc + " " + b})
	}
	return out
}

func neighborKey(n device.Neighbor) string {
	return n.Protocol + "|" + device.CanonPort(n.LocalPort) + "|" + strings.ToLower(n.RemoteName)
}

func neighborChanges(old, nu *Snapshot) []Event {
	was, now := map[string]device.Neighbor{}, map[string]device.Neighbor{}
	for _, n := range old.Neighbors {
		was[neighborKey(n)] = n
	}
	for _, n := range nu.Neighbors {
		now[neighborKey(n)] = n
	}
	var out []Event
	for _, k := range sortedMapKeys(now) {
		if _, ok := was[k]; !ok {
			n := now[k]
			out = append(out, Event{T: nu.At, Device: nu.Device, Node: nu.Node, Kind: "neighbor", Subject: n.LocalPort, To: n.RemoteName, Severity: "info",
				Text: fmt.Sprintf("New %s neighbor %s on %s", strings.ToUpper(n.Protocol), nbrText(n), n.LocalPort)})
		}
	}
	for _, k := range sortedMapKeys(was) {
		if _, ok := now[k]; !ok {
			n := was[k]
			out = append(out, Event{T: nu.At, Device: nu.Device, Node: nu.Node, Kind: "neighbor", Subject: n.LocalPort, From: n.RemoteName, Severity: "warn",
				Text: fmt.Sprintf("%s neighbor %s on %s is gone", strings.ToUpper(n.Protocol), nbrText(n), n.LocalPort)})
		}
	}
	return out
}

func nbrText(n device.Neighbor) string {
	if n.RemotePort != "" {
		return n.RemoteName + " (" + n.RemotePort + ")"
	}
	return n.RemoteName
}

// badState says whether a sensor's or a probe's state is a fault.
func badState(s string) bool {
	switch s {
	case "", "ok", "running", "completed", "normal", "not present":
		return false
	}
	return true
}

// byName is a device's sensors with one for each kind and name, in the order first met.  Where several share a name they count
// as one, in the worst of their states: nothing tells them apart, so comparing one with another would report changes that
// did not happen.
func byName(sensors []device.Sensor) ([]string, map[string]device.Sensor) {
	rank := func(state string) int {
		switch {
		case state == "warning":
			return 2
		case badState(state):
			return 3
		case state != "":
			return 1
		}
		return 0
	}
	var keys []string
	m := map[string]device.Sensor{}
	for _, s := range sensors {
		k := s.Kind + "|" + s.Name
		o, ok := m[k]
		if !ok {
			keys = append(keys, k)
		}
		if !ok || rank(s.State) > rank(o.State) {
			m[k] = s
		}
	}
	return keys, m
}

func sensorChanges(old, nu *Snapshot) []Event {
	_, was := byName(old.Resources.Sensors)
	keys, now := byName(nu.Resources.Sensors)
	var out []Event
	for _, k := range keys {
		s := now[k]
		o, ok := was[k]
		if !ok || o.State == s.State || (o.State == "" && s.State == "") {
			continue
		}
		sev := "info"
		if badState(s.State) {
			sev = "bad"
			if s.State == "warning" {
				sev = "warn"
			}
		} else if badState(o.State) {
			sev = "ok"
		}
		what := map[string]string{"psu": "Power supply", "fan": "Fan", "temperature": "Temperature sensor", "battery": "Battery", "ups": "UPS"}[s.Kind]
		if what == "" {
			what = "Sensor"
		}
		out = append(out, Event{T: nu.At, Device: nu.Device, Node: nu.Node, Kind: "sensor", Subject: s.Name, From: o.State, To: s.State, Severity: sev,
			Text: what + " " + s.Name + ": " + nonEmpty(o.State, "?") + " → " + nonEmpty(s.State, "?")})
	}
	return out
}

// portCheckChanges: a port that was open and is not (or the other way round).
func portCheckChanges(old, nu *Snapshot) []Event {
	was := map[string]string{}
	for _, p := range old.PortChecks {
		was[fmt.Sprintf("%s/%d", p.Proto, p.Port)] = p.State
	}
	var out []Event
	for _, p := range nu.PortChecks {
		k := fmt.Sprintf("%s/%d", p.Proto, p.Port)
		o, ok := was[k]
		if !ok || o == p.State {
			continue
		}
		sev, text := "ok", "Port "+k+" is open again"
		if p.State != "open" {
			sev, text = "warn", "Port "+k+" is "+p.State
		}
		out = append(out, Event{T: nu.At, Device: nu.Device, Node: nu.Node, Kind: "port", Subject: k, From: o, To: p.State, Severity: sev, Text: text})
	}
	return out
}

// memberName is how a member of an organization is written: its name, and its site when the inventory has it.
func memberName(sn *Snapshot, m device.MemberState) string {
	for _, c := range sn.Inventory {
		if c.Serial == m.Serial && c.Site != "" {
			return m.Name + " (" + c.Site + ")"
		}
	}
	return m.Name
}

// memberChanges: a device of the organization that went offline or started alerting, or came back from either.
func memberChanges(old, nu *Snapshot) []Event {
	trouble := func(status string) string { // "" for a status that is neither
		if status == "offline" || status == "alerting" {
			return status
		}
		return ""
	}
	was := map[string]string{}
	for _, m := range old.Members {
		was[m.Serial] = m.Status
	}
	var out []Event
	for _, m := range nu.Members {
		o, ok := was[m.Serial]
		if !ok || trouble(o) == trouble(m.Status) {
			continue
		}
		sev, text := "ok", memberName(nu, m)+" is "+m.Status+" again"
		switch trouble(m.Status) {
		case "offline":
			sev, text = "bad", memberName(nu, m)+" is offline"
		case "alerting":
			sev, text = "warn", memberName(nu, m)+" is alerting"
		}
		out = append(out, Event{T: nu.At, Device: nu.Device, Node: nu.Node, Kind: "member", Subject: m.Name, From: o, To: m.Status, Severity: sev, Text: text})
	}
	return out
}

// serviceChanges: a watched service that stopped, or runs again.
func serviceChanges(old, nu *Snapshot) []Event {
	was := map[string]device.Service{}
	for _, s := range old.Services {
		was[s.Name] = s
	}
	var out []Event
	for _, s := range nu.Services {
		o, ok := was[s.Name]
		if !ok || o.Up == s.Up {
			continue
		}
		sev, text := "ok", "Service "+s.Name+" is running again"
		if !s.Up {
			sev, text = "bad", "Service "+s.Name+" is "+s.State
		}
		out = append(out, Event{T: nu.At, Device: nu.Device, Node: nu.Node, Kind: "service", Subject: s.Name, From: o.State, To: s.State, Severity: sev, Text: text})
	}
	return out
}

func probeChanges(old, nu *Snapshot) []Event {
	was := map[string]device.Probe{}
	for _, p := range old.Probes {
		was[p.ID] = p
	}
	var out []Event
	for _, p := range nu.Probes {
		o, ok := was[p.ID]
		if !ok || badState(o.State) == badState(p.State) {
			continue // a probe's own word for "fine" may change (running, completed) without anything happening
		}
		name := p.Tag
		if name == "" {
			name = p.ID
		}
		if p.Target != "" {
			name += " to " + p.Target
		}
		sev, text := "ok", "SLA probe "+name+" is ok again"
		if badState(p.State) {
			sev, text = "bad", "SLA probe "+name+": "+p.State
		}
		out = append(out, Event{T: nu.At, Device: nu.Device, Node: nu.Node, Kind: "probe", Subject: p.ID, From: o.State, To: p.State, Severity: sev, Text: text})
	}
	return out
}

// inventoryChanges compares the components that have a serial number, by their place (index and name): a serial that changed is
// a part swapped, one that appeared a part put in, one that went a part taken out.
func inventoryChanges(old, nu *Snapshot) []Event {
	key := func(c device.Component) string { return c.Index + "|" + c.Name }
	was, now := map[string]device.Component{}, map[string]device.Component{}
	for _, c := range old.Inventory {
		if c.Serial != "" {
			was[key(c)] = c
		}
	}
	for _, c := range nu.Inventory {
		if c.Serial != "" {
			now[key(c)] = c
		}
	}
	var out []Event
	label := func(c device.Component) string {
		l := nonEmpty(c.Name, c.Descr, c.Class, "component "+c.Index)
		if c.Model != "" && !strings.Contains(l, c.Model) {
			l += " (" + c.Model + ")"
		}
		return l
	}
	for _, k := range sortedMapKeys(now) {
		c := now[k]
		if o, ok := was[k]; !ok {
			out = append(out, Event{T: nu.At, Device: nu.Device, Node: nu.Node, Kind: "inventory", Subject: label(c), To: c.Serial, Severity: "info", Text: "Added " + label(c) + ", serial " + c.Serial})
		} else if o.Serial != c.Serial {
			out = append(out, Event{T: nu.At, Device: nu.Device, Node: nu.Node, Kind: "inventory", Subject: label(c), From: o.Serial, To: c.Serial, Severity: "warn",
				Text: "Replaced " + label(c) + ": serial " + o.Serial + " → " + c.Serial})
		}
	}
	for _, k := range sortedMapKeys(was) {
		if _, ok := now[k]; !ok {
			c := was[k]
			out = append(out, Event{T: nu.At, Device: nu.Device, Node: nu.Node, Kind: "inventory", Subject: label(c), From: c.Serial, Severity: "warn", Text: "Removed " + label(c) + ", serial " + c.Serial})
		}
	}
	return out
}

func sortedMapKeys[V any](m map[string]V) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

func nonEmpty(s ...string) string {
	for _, x := range s {
		if x != "" {
			return x
		}
	}
	return ""
}

func fmtDur(s int64) string {
	d := float64(s)
	switch {
	case d >= 86400:
		return fmt.Sprintf("%.0fd", math.Floor(d/86400))
	case d >= 3600:
		return fmt.Sprintf("%.0fh", math.Floor(d/3600))
	case d >= 60:
		return fmt.Sprintf("%.0fm", math.Floor(d/60))
	}
	return fmt.Sprintf("%ds", s)
}

// SampleOf is the fast part of a snapshot as a sample.
func SampleOf(sn *Snapshot) Sample {
	smp := Sample{T: sn.At, Node: sn.Node}
	if sn.PortsAt == sn.At && len(sn.Ports) > 0 {
		smp.If = make(map[string][10]int64, len(sn.Ports))
		for _, p := range sn.Ports {
			c := p.Counters
			oper := int64(-1)
			if p.OperUp != nil {
				oper = 0
				if *p.OperUp {
					oper = 1
				}
			}
			smp.If[p.Name] = [10]int64{c.InOctets, c.OutOctets, c.InPackets, c.OutPackets, c.InErrors, c.OutErrors, c.InDiscards, c.OutDiscards, oper, p.SpeedMbps}
		}
	}
	if sn.ResAt == sn.At && sn.Resources != nil {
		r := sn.Resources
		if r.CPU != nil {
			v := r.CPU.Level()
			smp.CPU = &v
		}
		if v, ok := device.MemoryPercent(r.Memory); ok {
			smp.Mem = &v
		}
		for _, m := range r.Memory {
			if m.Total > 0 || m.UsedPercent > 0 {
				if smp.MemP == nil {
					smp.MemP = map[string]float64{}
				}
				name := m.Name
				if name == "" {
					name = "memory"
				}
				smp.MemP[name] = m.UsedPercent
			}
		}
		for _, st := range r.Storage {
			if st.Name != "" && (st.Size > 0 || st.UsedPercent > 0) {
				if smp.Disk == nil {
					smp.Disk = map[string]float64{}
				}
				smp.Disk[st.Name] = st.UsedPercent
			}
		}
		for _, s := range r.Sensors {
			if s.Reading != nil {
				if smp.Sens == nil {
					smp.Sens = map[string]float64{}
				}
				smp.Sens[s.Name] = *s.Reading
			}
		}
	}
	if sn.ProbesAt == sn.At && len(sn.Probes) > 0 {
		smp.Probe = make(map[string]ProbeSample, len(sn.Probes))
		for _, p := range sn.Probes {
			smp.Probe[p.ID] = ProbeSample{RTT: p.RTTms, Loss: p.LossPct, Jit: p.JitterMs, MOS: p.MOS, State: p.State}
		}
	}
	if sn.Facts != nil && sn.Facts.UptimeS > 0 && sn.FactsAt > 0 && sn.At >= sn.FactsAt { // facts are read now and then: the uptime then, plus the time since
		u := float64(sn.Facts.UptimeS + (sn.At - sn.FactsAt))
		smp.Up = &u
	}
	if sn.ServicesAt == sn.At && len(sn.Services) > 0 {
		smp.Svc = make(map[string]float64, len(sn.Services))
		for _, v := range sn.Services {
			up := 0.0
			if v.Up {
				up = 1
			}
			smp.Svc[v.Name] = up
		}
	}
	if sn.PortChecksAt == sn.At && len(sn.PortChecks) > 0 {
		smp.Port = make(map[string]float64, len(sn.PortChecks))
		for _, p := range sn.PortChecks {
			v := -1.0
			if p.State == "open" && p.RTTms != nil {
				v = *p.RTTms
			}
			smp.Port[strconv.Itoa(p.Port)] = v
		}
	}
	return smp
}

var protoName = map[string]string{"bgp": "BGP", "ospf": "OSPF", "ospfv3": "OSPFv3", "bfd": "BFD"}

func peerText(p device.Peer) string {
	t := protoName[p.Protocol]
	if t == "" {
		t = strings.ToUpper(p.Protocol)
	}
	t += " " + p.Address
	if p.RemoteAS > 0 {
		t += fmt.Sprintf(" (AS %d)", p.RemoteAS)
	} else if p.RouterID != "" && p.RouterID != p.Address {
		t += " (router " + p.RouterID + ")"
	}
	if p.VRF != "" {
		t += " in " + p.VRF
	}
	if p.Interface != "" {
		t += " on " + p.Interface
	}
	return t
}

// peerChanges: a session that went down or came back, one that flapped between two polls (still up, but up for less time than
// the polls are apart), and neighbors that appeared or went.  A session switched off on the device is not a failure.
func peerChanges(old, nu *Snapshot) []Event {
	was, now := map[string]device.Peer{}, map[string]device.Peer{}
	for _, p := range old.Peers.Peers {
		was[p.Key()] = p
	}
	for _, p := range nu.Peers.Peers {
		now[p.Key()] = p
	}
	gap := nu.PeersAt - old.PeersAt
	var out []Event
	add := func(p device.Peer, from, to, sev, text string) {
		out = append(out, Event{T: nu.At, Device: nu.Device, Node: nu.Node, Kind: p.Protocol, Subject: p.Address, From: from, To: to, Severity: sev, Text: text})
	}
	for _, k := range sortedMapKeys(now) {
		p := now[k]
		o, ok := was[k]
		switch {
		case !ok:
			sev := "info"
			if !p.Up && !p.AdminDown {
				sev = "warn"
			}
			add(p, "", p.State, sev, "New "+peerText(p)+": "+p.State)
		case o.Up && !p.Up:
			if p.AdminDown {
				add(p, o.State, p.State, "info", peerText(p)+" switched off on the device")
			} else {
				add(p, o.State, p.State, "bad", peerText(p)+" is down: "+p.State)
			}
		case !o.Up && p.Up:
			add(p, o.State, p.State, "ok", peerText(p)+" is up again: "+p.State)
		case o.Up && p.Up && p.UpS > 0 && o.UpS > 0 && p.UpS < o.UpS && p.UpS < gap:
			add(p, o.State, p.State, "warn", fmt.Sprintf("%s flapped: up again for %s", peerText(p), fmtDur(p.UpS)))
		case p.Protocol == "bgp" && o.Up && p.Up && o.Prefixes != nil && p.Prefixes != nil && *o.Prefixes >= 10 && *p.Prefixes*2 < *o.Prefixes:
			add(p, fmt.Sprint(*o.Prefixes), fmt.Sprint(*p.Prefixes), "warn", fmt.Sprintf("%s: accepted prefixes fell from %d to %d", peerText(p), *o.Prefixes, *p.Prefixes))
		}
	}
	for _, k := range sortedMapKeys(was) {
		if _, ok := now[k]; !ok {
			p := was[k]
			sev := "info"
			if p.Up {
				sev = "warn"
			}
			add(p, p.State, "", sev, peerText(p)+" is no longer listed")
		}
	}
	return out
}

// onlyAddsV6 says whether now is was with IPv6 addresses added and nothing else changed.
func onlyAddsV6(was, now []string) bool {
	var v4 []string
	for _, a := range now {
		if !strings.Contains(a, ":") {
			v4 = append(v4, a)
		}
	}
	return strings.Join(v4, ",") == strings.Join(was, ",") && len(now) > len(was)
}

// addrWords is an address list as an event says it: "none" for no address.
func addrWords(s string) string {
	if s == "" {
		return "none"
	}
	return s
}
