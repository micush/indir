package nms

// The Layer 2 and Layer 3 drawings of the Topology page: which device is wired to which (LLDP and CDP), and which devices share a
// subnet or speak a routing protocol with each other.  Every node answers with the little of its newest snapshots that a drawing
// needs, and the node that was asked puts the graph together.  Only devices of the inventory are drawn: a snapshot of a device that
// was deleted or renamed takes no part.

import (
	"context"
	"net/netip"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"indir/device"
)

// MapData is what a node keeps of one device that a drawing needs.
type MapData struct {
	Device    string            `json:"device"`
	At        int64             `json:"at"`
	Light     bool              `json:"light,omitempty"`
	Hostname  string            `json:"hostname,omitempty"`
	Ifs       []MapIf           `json:"ifs,omitempty"`
	Neighbors []device.Neighbor `json:"neighbors,omitempty"`
	Peers     []device.Peer     `json:"peers,omitempty"`
	Defaults  []MapRoute        `json:"defaults,omitempty"` // its IPv4 default routes
}

// MapRoute is a default route: where it leads and by which interface.
type MapRoute struct {
	NextHop   string `json:"next_hop,omitempty"`
	Interface string `json:"interface,omitempty"`
}

// MapIf is an interface with what places it: its addresses, its MAC and whether it is up.
type MapIf struct {
	Name      string   `json:"name"`
	MAC       string   `json:"mac,omitempty"`
	Down      bool     `json:"down,omitempty"`
	Addresses []string `json:"addresses,omitempty"`
	Temporary []string `json:"temporary,omitempty"` // of Addresses: not for DNS
	Rate      *MapRate `json:"rate,omitempty"`
}

// MapDevice is a device of the inventory as the drawing is asked for it.
type MapDevice struct {
	Name     string
	Platform string
	Address  string
	Gateways []int
}

// MapNode is a box of the drawing.
type MapNode struct {
	ID string `json:"id"`
	// Kind: internet (what the devices directly connected to it hang from), device (a device of this gateway), foreign (a device of another gateway), other (a neighbor that is no device here),
	// external (a routing neighbor that is no device here), subnet (three or more devices share it).
	Kind     string   `json:"kind"`
	Name     string   `json:"name"`
	Device   string   `json:"device,omitempty"`
	Platform string   `json:"platform,omitempty"`
	AS       int64    `json:"as,omitempty"`
	Info     []string `json:"info,omitempty"`  // lines for the tooltip
	Stubs    int      `json:"stubs,omitempty"` // Layer 3: subnets only this device is in
}

// MapLink is a line of the drawing.
type MapLink struct {
	A      string   `json:"a"`
	B      string   `json:"b"`
	Kind   string   `json:"kind"`              // cable, subnet, session, internet
	State  string   `json:"state"`             // ok, warn, bad, idle
	APorts []string `json:"a_ports,omitempty"` // Layer 2: the ports at each end, by position
	BPorts []string `json:"b_ports,omitempty"`
	Label  string   `json:"label,omitempty"`
	Info   []string `json:"info,omitempty"`
	Use    *LinkUse `json:"use,omitempty"` // Layer 2: the traffic on the line, where an end counted it
}

// MapReply is one drawing.
type MapReply struct {
	Layer   int         `json:"layer"`
	Gateway int         `json:"gateway"`
	At      int64       `json:"at"`
	Nodes   []MapNode   `json:"nodes"`
	Links   []MapLink   `json:"links"`
	NoData  []string    `json:"no_data,omitempty"` // devices of the gateway no node has a poll of
	Errors  []NodeError `json:"node_errors,omitempty"`
}

func mapDataOf(sn *Snapshot) MapData {
	d := MapData{Device: sn.Device, At: sn.At, Light: sn.Light, Neighbors: make([]device.Neighbor, 0, len(sn.Neighbors))}
	if sn.Facts != nil {
		d.Hostname = sn.Facts.Hostname
	}
	for _, p := range sn.Ports {
		if len(p.Addresses) == 0 && p.MAC == "" && (p.OperUp == nil || *p.OperUp) {
			continue
		}
		d.Ifs = append(d.Ifs, MapIf{Name: p.Name, MAC: p.MAC, Down: p.OperUp != nil && !*p.OperUp, Addresses: p.Addresses, Temporary: p.Temporary})
	}
	for _, n := range sn.Neighbors {
		if endpoint(n.Detail) {
			n.RemoteDesc = strings.TrimSpace(n.RemoteDesc + "\n" + endpointMark)
		}
		n.Detail = nil
		d.Neighbors = append(d.Neighbors, n)
	}
	if sn.Peers != nil {
		d.Peers = sn.Peers.Peers
	}
	for _, r := range sn.Routes {
		if r.Prefix == "0.0.0.0/0" {
			d.Defaults = append(d.Defaults, MapRoute{NextHop: r.NextHop, Interface: r.Interface})
		}
	}
	return d
}

func (s *Service) mapHere() []MapData {
	var out []MapData
	for _, sn := range s.Store.SnapshotsForSearch() {
		s.mu.Lock()
		if st := s.devs[sn.Device]; st != nil && st.last != nil && st.last.At >= sn.At {
			sn = st.last
		}
		s.mu.Unlock()
		d := mapDataOf(sn)
		d.addRates(s.ratesHere(sn.Device, s.now().Unix()))
		out = append(out, d)
	}
	return out
}

// mapInput asks every node for what the drawings are made of: the inventory with its gateways, the newest of each device, what is
// left off by a tag or by hand, and the nodes that did not answer.
func (s *Service) mapInput(ctx context.Context) ([]MapDevice, map[string]MapData, map[string]bool, []NodeError) {
	devs, _, groups := s.inventory()
	var list []MapDevice
	for _, d := range devs {
		md := MapDevice{Name: d.Name, Platform: d.Platform, Address: d.Address}
		for _, g := range groups {
			for _, n := range g.Devices {
				if n == d.Name {
					md.Gateways = append(md.Gateways, g.GroupID)
				}
			}
		}
		list = append(list, md)
	}
	reps, errs := s.fan(ctx, queryMsg{Op: "map"}, queryTimeout)
	best := map[string]MapData{}
	var all []MapData
	for _, r := range reps {
		all = append(all, r.Map...)
		for _, d := range r.Map {
			o, ok := best[d.Device]
			// of each device the newest, whole copy
			if !ok || (o.Light && !d.Light) || (o.Light == d.Light && d.At > o.At) {
				best[d.Device] = d
			}
		}
	}
	// the newest rates, whichever copy they came with
	for _, d := range all {
		if o, ok := best[d.Device]; ok {
			o.addRates(d.rates())
			best[d.Device] = o
		}
	}
	// a device tagged nomap is left off, under whichever of its inventory names it is drawn; so is every box hidden by hand
	hidden, alias := map[string]bool{}, newMapIndex(list, best).alias
	for _, d := range devs {
		for _, t := range d.Tags {
			if strings.EqualFold(t, noMapTag) {
				hidden["d:"+d.Name] = true
				if to := alias[d.Name]; to != "" {
					hidden["d:"+to] = true
				}
			}
		}
	}
	for _, id := range s.mapHidden() {
		hidden[id] = true
	}
	return list, best, hidden, errs
}

// Map asks every node and draws one layer (2 or 3) of one gateway.
func (s *Service) Map(ctx context.Context, gateway, layer int) MapReply {
	list, best, hidden, errs := s.mapInput(ctx)
	rep := untagged(BuildMap(list, best, gateway, layer), hidden)
	rep.At, rep.Errors = s.now().Unix(), errs
	return rep
}

// ── who is who ──

// netDevice reports whether a platform is a switch, router or firewall: they are drawn above the hosts.
var netPlatforms = map[string]bool{"ios": true, "iosxe": true, "nxos": true, "eos": true, "junos": true, "aoscx": true, "fortios": true, "panos": true,
	"snmp": true, "aci": true, "meraki": true, "bigip": true, "fortiap": true}

var serialSuffix = regexp.MustCompile(`\([^)]*\)\s*$`)

func fullName(s string) string {
	return strings.TrimSuffix(strings.ToLower(strings.TrimSpace(serialSuffix.ReplaceAllString(s, ""))), ".")
}

func shortName(s string) string {
	s = fullName(s)
	if _, err := netip.ParseAddr(s); err == nil {
		return s
	}
	if i := strings.IndexByte(s, '.'); i > 0 {
		return s[:i]
	}
	return s
}

func macKey(s string) string {
	var b strings.Builder
	for _, c := range strings.ToLower(s) {
		switch {
		case c >= '0' && c <= '9' || c >= 'a' && c <= 'f':
			b.WriteRune(c)
		case c == ':' || c == '-' || c == '.' || c == ' ':
		default:
			return ""
		}
	}
	if b.Len() != 12 || b.String() == "000000000000" {
		return ""
	}
	return b.String()
}

var endpointName = regexp.MustCompile(`(?i)^(fortiap|ap[-_0-9]|sep[0-9a-f]{12}|phone)`)

const endpointMark = "[endpoint]"

// endpoint reports whether what the switch heard of a neighbor says it is an access point or a phone.
func endpoint(detail map[string]any) bool {
	caps, _ := detail["capabilities"].(map[string]any)
	return caps["access-point"] != nil || caps["telephone"] != nil
}

var portName = regexp.MustCompile(`^([a-z-]+)[ ]?(\d[\d/:.]*)$`)

var portShort = map[string]string{"gigabitethernet": "gi", "tengigabitethernet": "te", "tengige": "te", "twogigabitethernet": "tw", "twentyfivegige": "twe",
	"fortygigabitethernet": "fo", "hundredgige": "hu", "hundredgigabitethernet": "hu", "fastethernet": "fa", "ethernet": "et", "eth": "eth",
	"port-channel": "po", "vlan": "vl", "fivegigabitethernet": "fi", "appgigabitethernet": "ap"}

// portKey makes "TenGigabitEthernet1/0/47" and "Te1/0/47" one port.
func portKey(s string) string {
	s = strings.ToLower(strings.TrimSpace(s))
	if m := portName.FindStringSubmatch(s); m != nil {
		if short, ok := portShort[m[1]]; ok {
			return short + m[2]
		}
	}
	return s
}

type mapIndex struct {
	devs  []MapDevice
	data  map[string]MapData
	alias map[string]string // a device that is another entry for the same box → the one drawn
	byIP  map[netip.Addr]map[string]bool
	byMAC map[string]map[string]bool
	full  map[string]map[string]bool
	short map[string]map[string]bool
}

func put[K comparable](m map[K]map[string]bool, k K, v string) {
	if m[k] == nil {
		m[k] = map[string]bool{}
	}
	m[k][v] = true
}

// virtualIf are interfaces whose addresses are a host's own business: the same ones exist on many hosts.
var loopbackIf = regexp.MustCompile(`(?i)^(lo$|lo[0-9.]|loopback)`)

var virtualIf = regexp.MustCompile(`(?i)^(lo|loopback|docker|br-|virbr|veth|cni|flannel|cali|kube|null)`)

func parseAddr(s string) (netip.Addr, int, bool) {
	s = strings.TrimSpace(s)
	if p, err := netip.ParsePrefix(s); err == nil {
		return p.Addr().Unmap(), p.Bits(), true
	}
	if i := strings.IndexByte(s, '%'); i > 0 {
		s = s[:i]
	}
	a, err := netip.ParseAddr(s)
	return a.Unmap(), -1, err == nil
}

func usable(a netip.Addr) bool {
	return a.IsValid() && !a.IsLoopback() && !a.IsLinkLocalUnicast() && !a.IsUnspecified() && !a.IsMulticast()
}

func (x *mapIndex) weight(name string) int {
	d := x.data[name]
	return len(d.Neighbors)*4 + len(d.Peers)*2 + len(d.Ifs)
}

func (x *mapIndex) resolve(name string) string {
	if a, ok := x.alias[name]; ok {
		return a
	}
	return name
}

// pick is the one device a key stands for: several entries for one host (the host and an application on it) go to the one that
// reports the most.
func (x *mapIndex) pick(m map[string]bool) string {
	best := ""
	for n := range m {
		n = x.resolve(n)
		if best == "" || x.weight(n) > x.weight(best) || x.weight(n) == x.weight(best) && n < best {
			best = n
		}
	}
	return best
}

func newMapIndex(devs []MapDevice, data map[string]MapData) *mapIndex {
	x := &mapIndex{devs: devs, data: data, alias: map[string]string{}, byIP: map[netip.Addr]map[string]bool{}, byMAC: map[string]map[string]bool{},
		full: map[string]map[string]bool{}, short: map[string]map[string]bool{}}
	// Several inventory entries can be one box: the host and an application or an API on it, or a switch added once by its API
	// and once by SNMP.  An entry is folded into another of the same host name when its addresses are all among the other's, and
	// an entry with no interfaces and no neighbors into the one device its address or host name names.
	addrs := map[string]map[netip.Addr]bool{}
	for _, d := range devs {
		set := map[netip.Addr]bool{}
		for _, i := range data[d.Name].Ifs {
			if virtualIf.MatchString(i.Name) {
				continue
			}
			for _, s := range i.Addresses {
				if a, _, ok := parseAddr(s); ok && usable(a) {
					set[a] = true
				}
			}
		}
		addrs[d.Name] = set
	}
	sorted := append([]MapDevice(nil), devs...)
	sort.Slice(sorted, func(i, j int) bool {
		a, b := x.weight(sorted[i].Name), x.weight(sorted[j].Name)
		if a != b {
			return a > b
		}
		return sorted[i].Name < sorted[j].Name
	})
	host := func(d MapDevice) []string {
		var out []string
		at := d.Address
		if d.Platform == "fortiap" {
			at = ""
		}
		for _, h := range []string{at, data[d.Name].Hostname} {
			if _, err := netip.ParseAddr(h); err != nil && h != "" {
				out = append(out, shortName(h))
			} else if h != "" {
				out = append(out, h)
			}
		}
		return out
	}
	within := func(a, b map[netip.Addr]bool) bool {
		for k := range a {
			if !b[k] {
				return false
			}
		}
		return len(a) > 0
	}
	// an API's view of a host: addresses, but no MAC address, neighbor or routing neighbor of its own
	apiView := func(md MapData) bool {
		for _, i := range md.Ifs {
			if i.MAC != "" {
				return false
			}
		}
		return len(md.Neighbors) == 0 && len(md.Peers) == 0
	}
	for i := len(sorted) - 1; i > 0; i-- {
		d := sorted[i]
		md := data[d.Name]
		bare := len(addrs[d.Name]) == 0 && len(md.Neighbors) == 0 && len(md.Peers) == 0
		for _, o := range sorted[:i] {
			om := data[o.Name]
			same := within(addrs[d.Name], addrs[o.Name]) && (md.Hostname != "" && shortName(md.Hostname) == shortName(om.Hostname) || apiView(md) && !apiView(om))
			if !same && bare && (len(addrs[o.Name]) > 0 || len(om.Neighbors) > 0) {
				for _, h := range host(d) {
					same = same || om.Hostname != "" && h == shortName(om.Hostname) || h == shortName(o.Name) || h == o.Address && o.Platform != "fortiap"
				}
			}
			if same {
				x.alias[d.Name] = o.Name
				break
			}
		}
	}
	for from, to := range x.alias { // a chain ends at the entry that is drawn
		for x.alias[to] != "" {
			to = x.alias[to]
		}
		x.alias[from] = to
	}
	for _, d := range devs {
		n := d.Name
		md := data[n]
		put(x.full, fullName(n), n)
		put(x.short, shortName(n), n)
		if md.Hostname != "" {
			put(x.full, fullName(md.Hostname), n)
			put(x.short, shortName(md.Hostname), n)
		}
		if d.Platform == "fortiap" { // its address is the FortiGate's
		} else if a, err := netip.ParseAddr(d.Address); err == nil {
			put(x.byIP, a.Unmap(), n)
		} else if d.Address != "" {
			put(x.full, fullName(d.Address), n)
		}
		for _, i := range md.Ifs {
			if virtualIf.MatchString(i.Name) {
				continue
			}
			for _, s := range i.Addresses {
				if a, _, ok := parseAddr(s); ok && usable(a) {
					put(x.byIP, a, n)
				}
			}
			if m := macKey(i.MAC); m != "" {
				put(x.byMAC, m, n)
			}
		}
	}
	// A loopback address names its device too (routing sessions run between them), unless several hold it (anycast).
	loop := map[netip.Addr]map[string]bool{}
	for _, d := range devs {
		if x.alias[d.Name] != "" {
			continue
		}
		for _, i := range data[d.Name].Ifs {
			if !loopbackIf.MatchString(i.Name) {
				continue
			}
			for _, s := range i.Addresses {
				if a, _, ok := parseAddr(s); ok && usable(a) {
					put(loop, a, d.Name)
				}
			}
		}
	}
	for a, holders := range loop {
		if len(holders) == 1 && x.byIP[a] == nil {
			x.byIP[a] = holders
		}
	}
	return x
}

// owner is the device a neighbor report speaks of, "" when it is none of ours.
func (x *mapIndex) owner(nb device.Neighbor) string {
	if a, _, ok := parseAddr(nb.RemoteAddr); ok && usable(a) {
		if m := x.byIP[a]; len(m) > 0 {
			return x.pick(m)
		}
	}
	if m := x.full[fullName(nb.RemoteName)]; len(m) > 0 {
		return x.pick(m)
	}
	if m := x.short[shortName(nb.RemoteName)]; len(m) > 0 && nb.RemoteName != "" {
		return x.pick(m)
	}
	// a port ID that is a MAC address names the device when only one has it
	if m := x.byMAC[macKey(nb.RemotePort)]; len(m) == 1 {
		return x.pick(m)
	}
	return ""
}

// portOf is the remote port by its interface name where the report gave a MAC address.
func (x *mapIndex) portOf(dev, port string) string {
	m := macKey(port)
	if m == "" || dev == "" {
		return port
	}
	for _, i := range x.data[dev].Ifs {
		if macKey(i.MAC) == m && !virtualIf.MatchString(i.Name) {
			return i.Name
		}
	}
	return port
}

func (x *mapIndex) portDown(dev, port string) bool {
	k := portKey(port)
	for _, i := range x.data[dev].Ifs {
		if portKey(i.Name) == k {
			return i.Down
		}
	}
	return false
}

// ifName is a port by the name the device's own interface list has it ("Te1/0/47" → "TenGigabitEthernet1/0/47"), so that a click
// on the line opens that interface.
func (x *mapIndex) ifName(node, port string) string {
	k := portKey(port)
	for _, i := range x.data[strings.TrimPrefix(node, "d:")].Ifs {
		if strings.HasPrefix(node, "d:") && portKey(i.Name) == k {
			return i.Name
		}
	}
	return port
}

// ── who faces the internet ──

var cgnat = netip.MustParsePrefix("100.64.0.0/10")

// public4 is an IPv4 address of the internet (IPv6 is not asked: a host deep inside a network has a public IPv6 address too).
func public4(a netip.Addr) bool {
	return a.Is4() && a.IsGlobalUnicast() && !a.IsPrivate() && !cgnat.Contains(a)
}

// wayOut is one direct connection of a device to the internet.
type wayOut struct {
	how, port string
	down      bool
}

// internet says how a device is directly connected to the internet, nothing when it is not.  Where the device's default routes are
// known, one of them must leave through an interface with a public address, or lead to a next hop that is public (or a
// provider's shared range) and no device of ours.  A device that reports no default route counts by a public address of its own.
func (x *mapIndex) internet(name string) (ways []wayOut) {
	d := x.data[name]
	seen := map[string]bool{}
	add := func(how, port string, down bool) {
		if k := portKey(port); !seen[k] {
			seen[k] = true
			ways = append(ways, wayOut{how, port, down})
		}
	}
	if len(d.Defaults) == 0 {
		for _, i := range d.Ifs {
			if virtualIf.MatchString(i.Name) {
				continue
			}
			for _, s := range i.Addresses {
				if a, bits, ok := parseAddr(s); ok && public4(a) && bits != 32 {
					add(i.Name+" has the public address "+s, i.Name, i.Down)
				}
			}
		}
		return ways
	}
routes:
	for _, r := range d.Defaults {
		k := portKey(r.Interface)
		for _, i := range d.Ifs {
			if k == "" || portKey(i.Name) != k || virtualIf.MatchString(i.Name) {
				continue
			}
			for _, s := range i.Addresses {
				if a, _, ok := parseAddr(s); ok && public4(a) {
					add("Default route out "+i.Name+" ("+s+")", i.Name, i.Down)
					continue routes
				}
			}
		}
		if a, _, ok := parseAddr(r.NextHop); ok && (public4(a) || cgnat.Contains(a)) && len(x.byIP[a]) == 0 {
			add("Default route to "+r.NextHop, x.ifName("d:"+name, r.Interface), false)
		}
	}
	return ways
}

// addInternet hangs every device drawn that is directly connected to the internet under one "Internet" node.
func (b *mapBuild) addInternet(links []MapLink) []MapLink {
	var names []string
	for _, n := range b.nodes {
		if n.Device != "" {
			names = append(names, n.Device)
		}
	}
	sort.Strings(names)
	const id = "i:internet"
	for _, n := range names {
		for _, w := range b.x.internet(n) {
			if b.nodes[id] == nil {
				b.nodes[id] = &MapNode{ID: id, Kind: "internet", Name: "Internet"}
			}
			l := MapLink{A: id, B: "d:" + n, Kind: "internet", State: "ok", Info: []string{w.how}}
			if w.port != "" {
				l.BPorts = []string{w.port}
			}
			if w.down {
				l.State = "bad"
			}
			links = append(links, l)
		}
	}
	return links
}

// ends is the interface list of one end of a Layer 3 line, each once.  The order is kept: it is that of the line's subnets, so
// the two names shown first are the two ends of the subnet the line is labelled with.
func ends(ifs []string) []string { return dedupe(ifs) }

// ── the drawing ──

type mapBuild struct {
	x       *mapIndex
	gateway int
	info    map[string]MapDevice
	nodes   map[string]*MapNode
}

// anyGateway in place of a gateway's number draws the devices of all of them.
const anyGateway = -1

func (b *mapBuild) inGateway(name string) bool {
	if b.gateway == anyGateway {
		return true
	}
	for _, g := range b.info[name].Gateways {
		if g == b.gateway {
			return true
		}
	}
	return false
}

// dev is the node of a device of ours, made on first use.
func (b *mapBuild) dev(name string) string {
	id := "d:" + name
	if b.nodes[id] == nil {
		d := b.info[name]
		n := &MapNode{ID: id, Kind: "device", Name: name, Device: name, Platform: d.Platform}
		if !b.inGateway(name) {
			n.Kind = "foreign"
		}
		for alias, to := range b.x.alias {
			if to == name {
				n.Info = append(n.Info, "Also in the inventory as "+alias)
			}
		}
		sort.Strings(n.Info)
		b.nodes[id] = n
	}
	return id
}

// BuildMap draws one layer of one gateway from what was polled of every device of the inventory.
func BuildMap(devs []MapDevice, data map[string]MapData, gateway, layer int) MapReply {
	x := newMapIndex(devs, data)
	b := &mapBuild{x: x, gateway: gateway, info: map[string]MapDevice{}, nodes: map[string]*MapNode{}}
	for _, d := range devs {
		b.info[d.Name] = d
	}
	rep := MapReply{Layer: layer, Gateway: gateway, Nodes: []MapNode{}, Links: []MapLink{}}
	var mine []string
	for _, d := range devs {
		if !b.inGateway(d.Name) || x.alias[d.Name] != "" {
			continue
		}
		mine = append(mine, d.Name)
		b.dev(d.Name)
		if _, ok := data[d.Name]; !ok {
			rep.NoData = append(rep.NoData, d.Name)
		}
	}
	sort.Strings(mine)
	sort.Strings(rep.NoData)
	if layer == 3 {
		rep.Links = b.layer3(mine)
	} else {
		rep.Links = b.layer2(mine)
	}
	rep.Links = b.addInternet(rep.Links)
	if layer == 2 {
		for i := range rep.Links {
			rep.Links[i].Use = x.use(rep.Links[i])
		}
	}
	for _, n := range b.nodes {
		rep.Nodes = append(rep.Nodes, *n)
	}
	sort.Slice(rep.Nodes, func(i, j int) bool { return rep.Nodes[i].ID < rep.Nodes[j].ID })
	sort.Slice(rep.Links, func(i, j int) bool {
		p, q := rep.Links[i], rep.Links[j]
		if p.A != q.A {
			return p.A < q.A
		}
		if p.B != q.B {
			return p.B < q.B
		}
		return p.Kind < q.Kind
	})
	return rep
}

// cable is one adjacency between two ports; either port may still be unknown.
type cable struct {
	a, b     string // node IDs, a < b
	pa, pb   string
	fromA    bool // a reported it
	fromB    bool
	protocol string
}

type report struct {
	from, fromPort string
	to, toPort     string // to: a device name, "" unknown
	nb             device.Neighbor
}

func (b *mapBuild) layer2(mine []string) []MapLink {
	x := b.x
	names := make([]string, 0, len(x.data))
	for n := range x.data {
		if _, ok := b.info[n]; ok && x.alias[n] == "" { // only the inventory's devices: an old snapshot is not a device
			names = append(names, n)
		}
	}
	sort.Strings(names)
	var reps []report
	for _, n := range names {
		for _, nb := range x.data[n].Neighbors {
			to := x.owner(nb)
			if to == n {
				continue
			}
			reps = append(reps, report{from: n, fromPort: nb.LocalPort, to: to, toPort: x.portOf(to, nb.RemotePort), nb: nb})
		}
	}
	// A neighbor whose name fits no device (a firewall that announces another name) is the device that reports the sender on the
	// very same pair of ports.
	for i := range reps {
		r := &reps[i]
		if r.to != "" || r.toPort == "" {
			continue
		}
		for _, o := range reps {
			if o.to == r.from && portKey(o.fromPort) == portKey(r.toPort) && portKey(o.toPort) == portKey(r.fromPort) {
				r.to = o.from
				break
			}
		}
	}
	// A port that hears several neighbors, one of which hears us back, is cabled to that one: the others speak through it.
	back := map[string]bool{}
	for _, r := range reps {
		if r.to != "" {
			back[r.to+"|"+r.from] = true
		}
	}
	confirmed := map[string]bool{}
	for _, r := range reps {
		if r.to != "" && back[r.from+"|"+r.to] {
			confirmed[r.from+"|"+portKey(r.fromPort)] = true
		}
	}
	// Access points and phones of one model answer to one name: each is the one on its port.  Any other unknown name is one box,
	// however many links it has.
	portOfReport := func(r report) string { return r.from + "|" + portKey(r.fromPort) + "|" + shortName(r.nb.RemoteName) }
	endpoint := map[string]bool{}
	for _, r := range reps {
		if r.to == "" && (endpointName.MatchString(r.nb.RemoteName) || r.nb.Protocol == "lldp" && strings.Contains(r.nb.RemoteDesc, endpointMark)) {
			endpoint[portOfReport(r)] = true
		}
	}
	var cables []*cable
	for _, r := range reps {
		if confirmed[r.from+"|"+portKey(r.fromPort)] && (r.to == "" || !back[r.from+"|"+r.to]) {
			continue
		}
		if !b.inGateway(r.from) && (r.to == "" || !b.inGateway(r.to)) {
			continue
		}
		from := b.dev(r.from)
		to := ""
		if r.to != "" {
			to = b.dev(r.to)
		} else {
			key := shortName(r.nb.RemoteName)
			if key == "" {
				key = strings.ToLower(r.nb.RemoteAddr + r.nb.RemotePort)
			}
			if endpoint[portOfReport(r)] {
				key += "|" + r.from + "|" + portKey(r.fromPort)
			}
			to = "x:" + key
			if b.nodes[to] == nil {
				name := serialSuffix.ReplaceAllString(r.nb.RemoteName, "")
				if name == "" {
					name = r.nb.RemoteAddr + r.nb.RemotePort
				}
				n := &MapNode{ID: to, Kind: "other", Name: name}
				for _, l := range []string{r.nb.RemoteAddr, strings.SplitN(r.nb.RemoteDesc, "\n", 2)[0]} {
					if l != "" && l != endpointMark {
						n.Info = append(n.Info, l)
					}
				}
				b.nodes[to] = n
			}
		}
		c := &cable{a: from, b: to, pa: r.fromPort, pb: r.toPort, fromA: true, protocol: r.nb.Protocol}
		if to < from {
			c = &cable{a: to, b: from, pa: r.toPort, pb: r.fromPort, fromB: true, protocol: r.nb.Protocol}
		}
		merged := false
		for _, o := range cables {
			if o.a != c.a || o.b != c.b {
				continue
			}
			samePa := o.pa != "" && c.pa != "" && portKey(o.pa) == portKey(c.pa)
			samePb := o.pb != "" && c.pb != "" && portKey(o.pb) == portKey(c.pb)
			// the end a report speaks from is certain; the other may be a MAC address or another spelling
			if c.fromA && samePa || c.fromB && samePb {
				if c.fromA {
					o.pa, o.fromA = c.pa, true
					if !o.fromB && c.pb != "" && (macKey(c.pb) == "" || o.pb == "") {
						o.pb = c.pb
					}
				} else {
					o.pb, o.fromB = c.pb, true
					if !o.fromA && c.pa != "" && (macKey(c.pa) == "" || o.pa == "") {
						o.pa = c.pa
					}
				}
				merged = true
				break
			}
		}
		if !merged {
			cables = append(cables, c)
		}
	}
	out := make([]MapLink, 0, len(cables))
	for _, c := range cables { // every cable is a line of its own
		l := MapLink{A: c.a, B: c.b, Kind: "cable", State: "ok", APorts: []string{x.ifName(c.a, c.pa)}, BPorts: []string{x.ifName(c.b, c.pb)}}
		if x.portDown(strings.TrimPrefix(c.a, "d:"), c.pa) || x.portDown(strings.TrimPrefix(c.b, "d:"), c.pb) {
			l.State = "bad"
		}
		out = append(out, l)
	}
	return out
}

type member struct {
	dev   string
	addrs []string
	ifs   []string
	down  bool
}

type session struct {
	from, to string // device names; to "" is outside
	peer     device.Peer
}

func sessionLine(s session) string {
	t := strings.ToUpper(s.peer.Protocol) + " " + s.from + " → " + s.peer.Address + " " + s.peer.State
	return t
}

type subnetGroup struct {
	prefixes []netip.Prefix
	members  map[string]*member
	ids      []string
}

func (g *subnetGroup) holds(a netip.Addr) bool {
	for _, p := range g.prefixes {
		if p.Contains(a) {
			return true
		}
	}
	return false
}

func stateOf(up, down int) string {
	switch {
	case down == 0 && up == 0:
		return "idle"
	case down == 0:
		return "ok"
	case up == 0:
		return "bad"
	}
	return "warn"
}

func (b *mapBuild) layer3(mine []string) []MapLink {
	x := b.x
	names := make([]string, 0, len(b.info))
	for n := range b.info {
		if x.alias[n] == "" {
			if _, ok := x.data[n]; ok {
				names = append(names, n)
			}
		}
	}
	sort.Strings(names)
	// an address several devices hold (a container bridge, an anycast address) places none of them
	holders := map[netip.Addr]map[string]bool{}
	for _, n := range names {
		for _, i := range x.data[n].Ifs {
			for _, s := range i.Addresses {
				if a, _, ok := parseAddr(s); ok && usable(a) {
					put(holders, a, n)
				}
			}
		}
	}
	nets := map[netip.Prefix]map[string]*member{}
	type bare struct {
		dev, ifn string
		a        netip.Addr
		down     bool
	}
	var bares []bare
	join := func(p netip.Prefix, dev, ifn string, a netip.Addr, down bool) {
		if nets[p] == nil {
			nets[p] = map[string]*member{}
		}
		m := nets[p][dev]
		if m == nil {
			m = &member{dev: dev, down: down}
			nets[p][dev] = m
		}
		m.addrs = append(m.addrs, a.String())
		m.ifs = append(m.ifs, ifn)
		m.down = m.down && down
	}
	for _, n := range names {
		for _, i := range x.data[n].Ifs {
			if virtualIf.MatchString(i.Name) {
				continue
			}
			for _, s := range i.Addresses {
				a, bits, ok := parseAddr(s)
				if !ok || !usable(a) || len(holders[a]) > 1 {
					continue
				}
				if bits < 0 { // some platforms give IPv6 addresses without the length: they join a subnet that holds them
					bares = append(bares, bare{n, i.Name, a, i.Down})
					continue
				}
				if bits >= a.BitLen() || bits == 0 {
					continue
				}
				p, _ := a.Prefix(bits)
				join(p, n, i.Name, a, i.Down)
			}
		}
	}
	for _, q := range bares {
		var best netip.Prefix
		for p := range nets {
			if p.Contains(q.a) && (!best.IsValid() || p.Bits() > best.Bits()) {
				best = p
			}
		}
		if best.IsValid() {
			join(best, q.dev, q.ifn, q.a, q.down)
		}
	}
	// subnets with the same members are one line or one box (the IPv4 and the IPv6 subnet of a link)
	groups := map[string]*subnetGroup{}
	var prefixes []netip.Prefix
	for p := range nets {
		prefixes = append(prefixes, p)
	}
	sort.Slice(prefixes, func(i, j int) bool {
		if c := prefixes[i].Addr().Compare(prefixes[j].Addr()); c != 0 {
			return c < 0
		}
		return prefixes[i].Bits() < prefixes[j].Bits()
	})
	for _, p := range prefixes {
		ms := nets[p]
		var ids []string
		mineToo := false
		for n := range ms {
			ids = append(ids, n)
			mineToo = mineToo || b.inGateway(n)
		}
		if !mineToo {
			continue
		}
		if len(ids) == 1 {
			b.nodes[b.dev(ids[0])].Stubs++
			continue
		}
		sort.Strings(ids)
		k := strings.Join(ids, "\x00")
		g := groups[k]
		if g == nil {
			g = &subnetGroup{members: map[string]*member{}, ids: ids}
			groups[k] = g
		}
		g.prefixes = append(g.prefixes, p)
		for n, m := range ms {
			if have := g.members[n]; have != nil {
				have.addrs = append(have.addrs, m.addrs...)
				have.ifs = append(have.ifs, m.ifs...)
				have.down = have.down && m.down
			} else {
				cp := *m
				g.members[n] = &cp
			}
		}
	}
	// A dual-stack network where only some have IPv6 is still one network: a set of members that is part of a larger one, each
	// on the same interface, joins it.
	var bySize []string
	for k := range groups {
		bySize = append(bySize, k)
	}
	sort.Slice(bySize, func(i, j int) bool {
		a, c := len(groups[bySize[i]].ids), len(groups[bySize[j]].ids)
		if a != c {
			return a < c
		}
		return bySize[i] < bySize[j]
	})
	within := func(small, big *subnetGroup) bool {
		for n, m := range small.members {
			o := big.members[n]
			if o == nil {
				return false
			}
			same := false
			for _, i := range m.ifs {
				same = same || containsStr(o.ifs, i)
			}
			if !same {
				return false
			}
		}
		return true
	}
	for i, k := range bySize {
		for _, bk := range bySize[i+1:] {
			small, big := groups[k], groups[bk]
			if big == nil || len(big.ids) <= len(small.ids) || !within(small, big) {
				continue
			}
			big.prefixes = append(big.prefixes, small.prefixes...)
			for n, m := range small.members {
				big.members[n].addrs = append(big.members[n].addrs, m.addrs...)
			}
			delete(groups, k)
			break
		}
	}
	// routing sessions: between two devices, or to the outside
	var sessions []session
	for _, n := range names {
		for _, p := range x.data[n].Peers {
			proto := strings.ToLower(p.Protocol)
			if proto == "bgp" && p.LocalAS > 0 && b.inGateway(n) {
				b.nodes[b.dev(n)].AS = p.LocalAS
			}
			if p.AdminDown {
				continue
			}
			to := ""
			for _, s := range []string{p.Address, p.RouterID} {
				if a, _, ok := parseAddr(s); to == "" && ok && usable(a) && len(x.byIP[a]) > 0 {
					to = x.pick(x.byIP[a])
				}
			}
			if to == n || !b.inGateway(n) && (to == "" || !b.inGateway(to)) {
				continue
			}
			if a, _, ok := parseAddr(p.Address); to == "" && (!ok || a.IsLinkLocalUnicast()) {
				continue
			}
			sessions = append(sessions, session{n, to, p})
		}
	}
	type tally struct {
		up, down int
		lines    []string
		protos   map[string]bool
		ifs      map[string][]string // by node ID
	}
	newTally := func() *tally { return &tally{protos: map[string]bool{}} }
	count := func(t *tally, s session) {
		if s.peer.Up {
			t.up++
		} else {
			t.down++
		}
		if s.peer.Interface != "" {
			if t.ifs == nil {
				t.ifs = map[string][]string{}
			}
			t.ifs["d:"+s.from] = append(t.ifs["d:"+s.from], x.ifName("d:"+s.from, s.peer.Interface))
		}
		t.lines = append(t.lines, sessionLine(s))
		t.protos[strings.ToUpper(s.peer.Protocol)] = true
	}
	protoList := func(t *tally) string {
		var l []string
		for p := range t.protos {
			l = append(l, p)
		}
		sort.Strings(l)
		return strings.Join(l, " ")
	}
	shared := func(a, c, addr string) *subnetGroup { // the group both are in that holds the session's address, else the smallest
		var best *subnetGroup
		var bk string
		ip, _, ok := parseAddr(addr)
		rank := func(g *subnetGroup) int {
			if ok && g.holds(ip) {
				return len(g.ids)
			}
			return len(g.ids) + 1<<20
		}
		for k, g := range groups {
			if g.members[a] != nil && g.members[c] != nil && (best == nil || rank(g) < rank(best) || rank(g) == rank(best) && k < bk) {
				best, bk = g, k
			}
		}
		return best
	}
	pair := map[[2]string][]session{} // the sessions between two nodes
	spoke := map[[2]string]*tally{}   // (device, subnet key): the sessions its membership of a shared subnet carries
	at := func(m map[[2]string]*tally, k [2]string) *tally {
		if m[k] == nil {
			m[k] = newTally()
		}
		return m[k]
	}
	ordered := func(a, c string) [2]string {
		if c < a {
			a, c = c, a
		}
		return [2]string{a, c}
	}
	for _, s := range sessions {
		if s.to == "" {
			id := "e:" + s.peer.Address
			name := s.peer.Address
			if s.peer.RemoteAS > 0 {
				id, name = "e:as"+strconv.FormatInt(s.peer.RemoteAS, 10), "AS "+strconv.FormatInt(s.peer.RemoteAS, 10)
			}
			if b.nodes[id] == nil {
				b.nodes[id] = &MapNode{ID: id, Kind: "external", Name: name, AS: s.peer.RemoteAS}
			}
			if n := b.nodes[id]; !containsStr(n.Info, s.peer.Address) && len(n.Info) < 12 {
				n.Info = append(n.Info, s.peer.Address)
			}
			k := ordered(b.dev(s.from), id)
			pair[k] = append(pair[k], s)
			continue
		}
		g := shared(s.from, s.to, s.peer.Address)
		if g != nil && len(g.ids) > 2 {
			k := strings.Join(g.ids, "\x00")
			count(at(spoke, [2]string{s.from, k}), s)
			count(at(spoke, [2]string{s.to, k}), s)
			continue
		}
		k := ordered(b.dev(s.from), b.dev(s.to))
		pair[k] = append(pair[k], s)
	}
	out := []MapLink{} // the page reads a list, never null
	keys := make([]string, 0, len(groups))
	for k := range groups {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		g := groups[k]
		var subs []string
		for _, p := range g.prefixes {
			subs = append(subs, p.String())
		}
		line := func(n string) string {
			m := g.members[n]
			return n + " " + strings.Join(dedupe(m.ifs), ", ") + ": " + strings.Join(dedupe(m.addrs), ", ")
		}
		if len(g.ids) == 2 {
			key := ordered(b.dev(g.ids[0]), b.dev(g.ids[1]))
			first, second := g.ids[0], g.ids[1] // the members by the ends of the line
			if "d:"+first != key[0] {
				first, second = second, first
			}
			// every link is a line of its own: the subnets on one pair of interfaces (IPv4 and IPv6) are one link
			type wire struct {
				a, b         string
				prefixes     []netip.Prefix
				aDown, bDown bool
			}
			var wires []*wire
			byIfs := map[[2]string]*wire{}
			for _, p := range g.prefixes {
				ma, mb := nets[p][first], nets[p][second]
				ia, ib := dedupe(ma.ifs), dedupe(mb.ifs)
				for i := 0; i < max(len(ia), len(ib)); i++ {
					ends := [2]string{ia[min(i, len(ia)-1)], ib[min(i, len(ib)-1)]}
					w := byIfs[ends]
					if w == nil {
						w = &wire{a: ends[0], b: ends[1], aDown: true, bDown: true}
						byIfs[ends] = w
						wires = append(wires, w)
					}
					w.prefixes = append(w.prefixes, p)
					w.aDown, w.bDown = w.aDown && ma.down, w.bDown && mb.down
				}
			}
			for _, w := range wires {
				t := newTally()
				var rest []session
				for _, s := range pair[key] {
					ip, _, ok := parseAddr(s.peer.Address)
					if ok && (&subnetGroup{prefixes: w.prefixes}).holds(ip) {
						count(t, s)
					} else {
						rest = append(rest, s)
					}
				}
				pair[key] = rest
				label := w.prefixes[0].String()
				var subnets []string
				for _, p := range w.prefixes {
					subnets = append(subnets, p.String())
				}
				end := func(n, ifn string) string {
					var addrs []string
					for _, p := range w.prefixes {
						addrs = append(addrs, nets[p][n].addrs...)
					}
					return n + " " + ifn + ": " + strings.Join(dedupe(addrs), ", ")
				}
				l := MapLink{A: key[0], B: key[1], APorts: []string{w.a}, BPorts: []string{w.b}, Kind: "subnet", State: "ok", Label: label,
					Info: append([]string{strings.Join(subnets, "  "), end(first, w.a), end(second, w.b)}, dedupe(t.lines)...)}
				if len(t.protos) > 0 {
					l.Label += " · " + protoList(t)
					l.State = stateOf(t.up, t.down)
				}
				if w.aDown || w.bDown {
					l.State = "bad"
				}
				out = append(out, l)
			}
			continue
		}
		id := "n:" + subs[0]
		sub := &MapNode{ID: id, Kind: "subnet", Name: subs[0], Info: append([]string(nil), subs...)}
		b.nodes[id] = sub
		for _, n := range g.ids {
			t := spoke[[2]string{n, k}]
			state := "ok"
			info := []string{line(n)}
			if t != nil {
				state = stateOf(t.up, t.down)
				sort.Strings(t.lines)
				info = append(info, dedupe(t.lines)...)
			}
			if g.members[n].down {
				state = "bad"
			}
			for _, ifn := range dedupe(g.members[n].ifs) {
				out = append(out, MapLink{A: id, B: b.dev(n), BPorts: []string{ifn}, Kind: "subnet", State: state, Info: info})
			}
		}
	}
	// sessions no subnet line carries (between loopbacks, or to the outside): each a line of its own.  The two ends' reports
	// of one session are one line.
	var rest [][2]string
	for k, l := range pair {
		if len(l) > 0 {
			rest = append(rest, k)
		}
	}
	sort.Slice(rest, func(i, j int) bool { return rest[i][0]+rest[i][1] < rest[j][0]+rest[j][1] })
	for _, k := range rest {
		l := pair[k]
		sort.SliceStable(l, func(i, j int) bool { return l[i].peer.Address < l[j].peer.Address })
		var lines []*tally
		nth := map[string]int{} // how many this end has had of this protocol and address family
		of := map[string]*tally{}
		for _, s := range l {
			fam := strings.ToUpper(s.peer.Protocol)
			if a, _, ok := parseAddr(s.peer.Address); ok && !a.Is4() {
				fam += "6"
			}
			at := fam + " " + strconv.Itoa(nth[s.from+" "+fam])
			nth[s.from+" "+fam]++
			if of[at] == nil {
				of[at] = newTally()
				lines = append(lines, of[at])
			}
			count(of[at], s)
		}
		for _, t := range lines {
			out = append(out, MapLink{A: k[0], B: k[1], APorts: ends(t.ifs[k[0]]), BPorts: ends(t.ifs[k[1]]), Kind: "session", State: stateOf(t.up, t.down), Label: protoList(t), Info: dedupe(t.lines)})
		}
	}
	return out
}

func containsStr(l []string, s string) bool {
	for _, x := range l {
		if x == s {
			return true
		}
	}
	return false
}
