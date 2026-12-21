package device

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Aruba ArubaOS-CX (10.04 and later) over its REST API, /rest/<version>/...  The credential is a user name and a password:
// the driver logs in once (POST /rest/<version>/login, the credentials in the form body, never in a URL), keeps the session
// cookie and logs out in Close.  The login is the only POST; everything else is a GET.  The option "api_version" picks the
// REST version ("v10.09" by default; a release that does not have it answers 404 and the option names one it has).
//
// ArubaOS-CX's REST API runs no CLI commands, so Show answers ErrUnsupported.
//
// A resource is read with ?depth=2 (a collection with its members in full, not as URIs) and ?selector=status, configuration
// or statistics, the way the API's own documentation does.  The names of the REST keys come from Aruba's API reference;
// the ones that were only seen in the test stub are listed in the changelog.
// The one read of another version is the transceivers' pm_monitor (optics.go), which v10.09 does not give.

func init() { Register("aoscx", newAOSCX) }

var cxVersionRE = regexp.MustCompile(`^v\d{1,2}(\.\d{1,2})?$`)

type aoscx struct {
	more   bool // routes were read whose next hops are not all known yet
	d      Device
	api    *apiClient
	user   string
	pass   string
	ver    string
	loaded bool // logged in

	tabMu sync.Mutex
	tabs  map[string]cxTable // interface tables read a moment ago, by selector
}

// cxTable is an interface table read lately.
type cxTable struct {
	at time.Time
	m  map[string]map[string]any
}

// cxTableFor is how long one read of the interface table serves the others of the same poll.
const cxTableFor = 20 * time.Second

func newAOSCX(d Device, c Credential) (Driver, error) {
	if c.Username == "" || c.Password == "" {
		return nil, fmt.Errorf("device %s: ArubaOS-CX needs a username and a password", d.Name)
	}
	ver := d.Options["api_version"]
	if ver == "" {
		ver = "v10.09"
	}
	if !cxVersionRE.MatchString(ver) {
		return nil, fmt.Errorf("device %s: option api_version %q is not a REST version such as v10.09", d.Name, ver)
	}
	api, err := newAPIClient(d, 443)
	if err != nil {
		return nil, err
	}
	return &aoscx{d: d, api: api, user: c.Username, pass: c.Password, ver: ver}, nil
}

func (a *aoscx) path(p string) string { return "/rest/" + a.ver + p }

// login opens the session, once.
func (a *aoscx) login(ctx context.Context) error {
	if a.loaded {
		return nil
	}
	form := url.Values{"username": {a.user}, "password": {a.pass}}.Encode()
	_, err := a.api.do(ctx, http.MethodPost, a.path("/login"), form, http.Header{
		"Content-Type": {"application/x-www-form-urlencoded"}, "Accept": {"*/*"}})
	if err != nil {
		return fmt.Errorf("login: %w", err)
	}
	a.loaded = true
	return nil
}

// get reads a resource as JSON; p is below /rest/<version>.
func (a *aoscx) get(ctx context.Context, p string) (any, error) { return a.getTry(ctx, p, cxTries) }

// A read the switch answers with 429 (it has a bulk request of that kind in progress for someone else) is asked again after a pause
// of 3 s, then 6 s: three asks and at most 9 s of waiting.  It used to be six asks and 45 s, which is the whole time a poll has: one
// busy read made the poll run out of time and lose the routing reads that came after it.  A read that is still refused is given up
// as that read's failure ("429: ..."), and the others go on.
const cxTries = 3

func cxPause(try int) time.Duration { return time.Duration(try) * 3 * time.Second }

// getTry is get with at most tries asks: a 429 is asked again after a pause until then.
func (a *aoscx) getTry(ctx context.Context, p string, tries int) (any, error) {
	return a.getURL(ctx, a.path(p), tries)
}

// getURL is getTry of a whole path, for a read of another REST version than the device's.
func (a *aoscx) getURL(ctx context.Context, full string, tries int) (any, error) {
	if err := a.login(ctx); err != nil {
		return nil, err
	}
	// The switch allows few bulk requests of a kind at a time (429: "Route resource bulk request(s) limit reached"): another reader
	// (a person, another poller) has one in progress.  Ask again after a pause rather than give up.
	for try := 1; ; try++ {
		var v any
		err := a.api.getJSON(ctx, full, &v)
		var se *statusError
		if err == nil {
			return v, nil
		}
		if !errors.As(err, &se) || se.Code != http.StatusTooManyRequests || try >= tries {
			return nil, err
		}
		select {
		case <-ctx.Done():
			return nil, err
		case <-time.After(cxPause(try)):
		}
	}
}

// getSel reads a resource once for each selector and merges what the answers say about it (status over configuration);
// a selector the device refuses is skipped, and the last error is returned when none is answered.
func (a *aoscx) getSel(ctx context.Context, p string, sels ...string) (map[string]any, error) {
	out := map[string]any{}
	var last error
	got := false
	for _, s := range sels {
		sep := "?"
		if strings.Contains(p, "?") {
			sep = "&"
		}
		v, err := a.get(ctx, p+sep+"selector="+s)
		if err != nil {
			if isDeviceRefusal(err) {
				last = err
				continue
			}
			return nil, err
		}
		if m, ok := v.(map[string]any); ok {
			got = true
			cxMerge(out, m)
		}
	}
	if !got {
		if last == nil {
			last = errors.New("the device answered nothing")
		}
		return nil, last
	}
	return out, nil
}

// cxMerge adds what src says to dst: an object in both is merged member by member (a collection answered for the status and again for
// the statistics gives each member both), anything else in src replaces what dst has.
func cxMerge(dst, src map[string]any) {
	for k, x := range src {
		if xm, ok := x.(map[string]any); ok {
			if dm, ok := dst[k].(map[string]any); ok {
				cxMerge(dm, xm)
				continue
			}
		}
		dst[k] = x
	}
}

// getStatus reads a resource for its status and its statistics (CPU, memory, fan speed are counters on some releases and status on
// others), merged; the path is read as it is when the device refuses both selectors.
func (a *aoscx) getStatus(ctx context.Context, p string) (any, error) {
	m, err := a.getSel(ctx, p, "status", "statistics")
	if err == nil {
		return m, nil
	}
	if !isDeviceRefusal(err) {
		return nil, err
	}
	if v, err2 := a.get(ctx, p); err2 == nil {
		return v, nil
	}
	return nil, err
}

// cxItems reads a collection answered with depth=2: an object keyed by the member's name (URL-encoded) holding its attributes,
// or a list.  A member without a "name" attribute is named by its key.
func cxItems(v any) []map[string]any {
	switch t := v.(type) {
	case map[string]any:
		if len(t) > 0 {
			all := true
			for _, x := range t {
				if _, ok := x.(map[string]any); !ok {
					all = false
					break
				}
			}
			if !all { // one object, not a collection
				return []map[string]any{t}
			}
		}
		keys := make([]string, 0, len(t))
		for k := range t {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		out := make([]map[string]any, 0, len(t))
		for _, k := range keys {
			m := t[k].(map[string]any)
			if str(m["name"]) == "" {
				c := make(map[string]any, len(m)+1)
				for kk, vv := range m {
					c[kk] = vv
				}
				c["name"] = cxUnescape(k)
				m = c
			}
			out = append(out, m)
		}
		return out
	case []any:
		return rows(t)
	}
	return nil
}

func cxUnescape(s string) string {
	if u, err := url.PathUnescape(s); err == nil {
		return u
	}
	return s
}

// cxKeys are the names of a collection read with depth=1 (an object keyed by name, the values URIs) or a list of URIs.
func cxKeys(v any) []string {
	var out []string
	switch t := v.(type) {
	case map[string]any:
		for k := range t {
			out = append(out, cxUnescape(k))
		}
	case []any:
		for _, x := range t {
			if s, ok := x.(string); ok {
				out = append(out, cxLast(s))
			}
		}
	}
	sort.Strings(out)
	return out
}

// cxLast is the last path segment of a URI, decoded ("/rest/v10.09/system/interfaces/1%2F1%2F1" -> "1/1/1").
func cxLast(s string) string {
	s, _, _ = strings.Cut(s, "?")
	return cxUnescape(s[strings.LastIndex(s, "/")+1:])
}

// cxRefs are the names a reference attribute points at: an object keyed by name (or whose values are URIs), a URI, or a list.
func cxRefs(v any) []string {
	switch t := v.(type) {
	case string:
		if t != "" {
			return []string{cxLast(t)}
		}
	case map[string]any:
		return cxKeys(t)
	case []any:
		var out []string
		for _, x := range t {
			out = append(out, cxRefs(x)...)
		}
		return out
	}
	return nil
}

func cxEsc(s string) string { return url.PathEscape(s) }

// subBase is the path of one subsystem.  The names the collection lists can differ from the key the resource answers under
// ("Fan tray,1/1" against fan_tray,1%2F1; the comma escaped or not), so the spellings are tried in turn until one is answered, and the
// spelling that worked is tried first for the next one.
func (a *aoscx) subBase(ctx context.Context, name string, hint *int) string {
	norm := strings.ToLower(strings.ReplaceAll(name, " ", "_"))
	slash := func(x string) string { return strings.ReplaceAll(strings.ReplaceAll(x, "/", "%2F"), " ", "%20") }
	cands := []string{cxEsc(name), slash(name), cxEsc(norm), slash(norm)}
	seen := map[string]bool{}
	var uniq []string
	for _, c := range cands {
		if !seen[c] {
			seen[c] = true
			uniq = append(uniq, c)
		}
	}
	for n := range uniq {
		i := (n + *hint) % len(uniq)
		if _, err := a.get(ctx, "/system/subsystems/"+uniq[i]+"?selector=status"); err == nil {
			*hint = i
			return "/system/subsystems/" + uniq[i]
		}
	}
	return "/system/subsystems/" + uniq[0]
}

func (a *aoscx) Facts(ctx context.Context) (Facts, error) {
	sys, err := a.getSel(ctx, "/system", "status", "configuration")
	if err != nil {
		return Facts{}, err
	}
	out := Facts{Vendor: "Aruba", Hostname: str(sys["hostname"]), Model: str(sys["platform_name"]), OSVersion: str(sys["software_version"])}
	if bt := num(sys["boot_time"]); bt > 0 {
		if bt > 1e11 { // milliseconds
			bt /= 1000
		}
		if up := nowUnix() - bt; up > 0 {
			out.UptimeS = up
		}
	}
	// the serial number and the product name are the chassis's
	if ch, err := a.getSel(ctx, a.subBase(ctx, "chassis,1", new(int)), "status"); err == nil {
		if pi, ok := ch["product_info"].(map[string]any); ok {
			out.Serial = str(pi["serial_number"])
			out.Model = firstOf(str(pi["product_name"]), out.Model)
		}
	}
	return out, nil
}

// interfaces reads the interfaces by selector: status (state, speed, MAC), configuration (description, addresses, VLANs) and,
// for ports, statistics.
// ifaceTable is ifaceMaps for the readers of one poll (the ports, the neighbors, the VLANs, the layer-2 tables): the whole
// interface table is a heavy request for the switch, and a poll asked it for the same thing five or six times.  What was read
// in the last few seconds is used again.  The counters (statistics) and the writers use ifaceMaps, which always asks.
func (a *aoscx) ifaceTable(ctx context.Context, sel string) (map[string]map[string]any, error) {
	a.tabMu.Lock()
	if c, ok := a.tabs[sel]; ok && time.Since(c.at) < cxTableFor {
		a.tabMu.Unlock()
		return c.m, nil
	}
	a.tabMu.Unlock()
	// the configuration (descriptions, addresses, VLANs) changes when someone changes it, not every minute: the polls in between
	// use the table of the last one (a change made through indir drops it, see dropTables)
	ckey := a.d.Name + "|" + a.d.Address
	if sel == "configuration" {
		cxConfTabs.Lock()
		c, ok := cxConfTabs.m[ckey]
		cxConfTabs.Unlock()
		if ok && time.Since(c.at) < cxConfTableFor {
			return c.m, nil
		}
	}
	m, err := a.ifaceMaps(ctx, sel)
	if err != nil {
		return nil, err
	}
	if sel == "configuration" {
		cxConfTabs.Lock()
		cxConfTabs.m[ckey] = cxTable{at: time.Now(), m: m}
		cxConfTabs.Unlock()
	}
	a.tabMu.Lock()
	if a.tabs == nil {
		a.tabs = map[string]cxTable{}
	}
	a.tabs[sel] = cxTable{at: time.Now(), m: m}
	a.tabMu.Unlock()
	return m, nil
}

// cxConfTableFor is how long the configuration table of the interfaces is kept between polls.
const cxConfTableFor = 5 * time.Minute

var cxConfTabs = struct {
	sync.Mutex
	m map[string]cxTable
}{m: map[string]cxTable{}}

// dropTables forgets the interface tables read lately.
func (a *aoscx) dropTables() {
	cxConfTabs.Lock()
	delete(cxConfTabs.m, a.d.Name+"|"+a.d.Address)
	cxConfTabs.Unlock()
	a.tabMu.Lock()
	a.tabs = nil
	a.tabMu.Unlock()
}

func (a *aoscx) ifaceMaps(ctx context.Context, sel string) (map[string]map[string]any, error) {
	v, err := a.get(ctx, "/system/interfaces?depth=2&selector="+sel)
	if err != nil {
		return nil, err
	}
	m := map[string]map[string]any{}
	for _, r := range cxItems(v) {
		if n := str(r["name"]); n != "" { // an empty answer reads as one object with no name
			m[n] = r
		}
	}
	return m, nil
}

func (a *aoscx) ifaces(ctx context.Context) ([]Interface, map[string]map[string]any, map[string]map[string]any, error) {
	st, err := a.ifaceTable(ctx, "status")
	if err != nil {
		return nil, nil, nil, err
	}
	cf, err := a.ifaceTable(ctx, "configuration")
	if err != nil {
		if !isDeviceRefusal(err) {
			return nil, nil, nil, err
		}
		cf = map[string]map[string]any{}
	}
	names := map[string]bool{}
	for n := range st {
		names[n] = true
	}
	for n := range cf {
		names[n] = true
	}
	if len(names) == 0 { // an answer with no interface at all is the switch busy or throttling, not a switch without ports
		return nil, nil, nil, errors.New("the switch answered with no interfaces")
	}
	var out []Interface
	for n := range names {
		s, c := st[n], cf[n]
		i := Interface{Name: n, Description: str(c["description"])}
		if st := str(s["admin_state"]); st != "" {
			i.AdminUp = boolp(st == "up")
		} else if uc, ok := c["user_config"].(map[string]any); ok && str(uc["admin"]) != "" {
			i.AdminUp = boolp(str(uc["admin"]) == "up")
		}
		if l := str(s["link_state"]); l != "" {
			i.OperUp = boolp(l == "up")
		}
		if sp := num(s["link_speed"]); sp > 0 { // bits per second
			i.SpeedMbps = sp / 1_000_000
		}
		i.MAC = firstOf(str(s["mac_in_use"]), str(c["mac"]))
		if ip := firstOf(str(c["ip4_address"]), str(s["ip4_address"])); ip != "" {
			i.Addresses = append(i.Addresses, ip)
		}
		for _, k := range []string{"ip4_address_secondary"} {
			if l, ok := c[k].([]any); ok {
				for _, x := range l {
					if s := str(x); s != "" {
						i.Addresses = append(i.Addresses, s)
					}
				}
			}
		}
		if m, ok := c["ip6_address"].(map[string]any); ok {
			for _, k := range cxKeys(m) {
				i.Addresses = append(i.Addresses, k)
			}
		}
		out = append(out, i)
	}
	sort.Slice(out, func(x, y int) bool { return out[x].Name < out[y].Name })
	return out, st, cf, nil
}

func (a *aoscx) Interfaces(ctx context.Context) ([]Interface, error) {
	a.dropTables() // asked for by itself (a change checks the address the gateway uses): always read afresh
	out, _, _, err := a.ifaces(ctx)
	return out, err
}

// Ports are the interfaces with their statistics (rx/tx bytes, packets, errors, drops) and every attribute of their status
// and configuration as properties.
func (a *aoscx) Ports(ctx context.Context) ([]Port, error) {
	ifs, st, cf, err := a.ifaces(ctx)
	if err != nil {
		return nil, err
	}
	stats, err := a.ifaceMaps(ctx, "statistics")
	if err != nil {
		if !isDeviceRefusal(err) {
			return nil, err
		}
		stats = map[string]map[string]any{}
	}
	out := make([]Port, 0, len(ifs))
	for _, i := range ifs {
		p := Port{Interface: i, Type: str(st[i.Name]["type"]), MTU: num(st[i.Name]["mtu"]), Duplex: str(st[i.Name]["duplex"])}
		if p.Type == "" {
			p.Type = str(cf[i.Name]["type"])
		}
		if m := stats[i.Name]; m != nil {
			s, ok := m["statistics"].(map[string]any)
			if !ok {
				s = m
			}
			p.Counters = countersOf(redactMap(s))
			p.Counters.InDiscards = firstNum(p.Counters.InDiscards, num(s["rx_dropped"]))
			p.Counters.OutDiscards = firstNum(p.Counters.OutDiscards, num(s["tx_dropped"]))
		}
		p.Properties = map[string]any{}
		if m := st[i.Name]; m != nil {
			p.Properties["status"] = redactMap(m)
		}
		if m := cf[i.Name]; m != nil {
			p.Properties["configuration"] = redactMap(m)
		}
		out = append(out, p)
	}
	return out, nil
}

func firstNum(a, b int64) int64 {
	if a != 0 {
		return a
	}
	return b
}

// Neighbors are the LLDP neighbors of each port that is up (a request per port: the API has the neighbors below the port).
func (a *aoscx) Neighbors(ctx context.Context) ([]Neighbor, error) {
	ifs, _, _, err := a.ifaces(ctx)
	if err != nil {
		return nil, err
	}
	var out []Neighbor
	n := 0
	for _, i := range ifs {
		if !strings.Contains(i.Name, "/") || i.OperUp != nil && !*i.OperUp { // a front-panel port (1/1/1), and one that is up
			continue
		}
		if n++; n > 256 {
			break
		}
		v, err := a.get(ctx, "/system/interfaces/"+cxEsc(i.Name)+"/lldp_neighbors?depth=2")
		if err != nil {
			if isDeviceRefusal(err) {
				continue
			}
			return nil, err
		}
		for _, r := range cxItems(v) {
			info, _ := r["neighbor_info"].(map[string]any)
			at := func(k string) string { return firstOf(str(info[k]), str(r[k])) }
			nb := Neighbor{LocalPort: i.Name, RemoteName: at("chassis_name"), RemotePort: firstOf(str(r["port_id"]), at("port_description")),
				RemoteDesc: at("chassis_description"), Protocol: "lldp", Detail: redactMap(r)}
			if nb.RemoteName == "" {
				nb.RemoteName = str(r["chassis_id"])
			}
			ip, _, _ := strings.Cut(at("mgmt_ip_list"), ",")
			nb.RemoteAddr = strings.TrimSpace(ip)
			out = append(out, nb)
		}
	}
	return out, nil
}

// Config is the running configuration as the API's fullconfigs resource answers it (JSON), indented.
func (a *aoscx) Config(ctx context.Context) (string, error) {
	if err := a.login(ctx); err != nil {
		return "", err
	}
	b, err := a.api.do(ctx, http.MethodGet, a.path("/fullconfigs/running-config"), nil, nil)
	if err != nil {
		return "", err
	}
	var v any
	if json.Unmarshal(b, &v) == nil {
		if ind, err := json.MarshalIndent(v, "", "  "); err == nil {
			return string(ind), nil
		}
	}
	return string(b), nil
}

func (a *aoscx) Show(context.Context, string) (string, error) { return "", ErrUnsupported }

// vrfs are the names of the VRFs, "default" first.
func (a *aoscx) vrfs(ctx context.Context) ([]string, error) {
	v, err := a.get(ctx, "/system/vrfs?depth=1")
	if err != nil {
		return nil, err
	}
	names := cxKeys(v)
	sort.SliceStable(names, func(x, y int) bool { return names[x] == "default" && names[y] != "default" })
	if len(names) > 16 {
		names = names[:16]
	}
	return names, nil
}

// Routes are the routes of every VRF (one entry per next hop).
func (a *aoscx) Routes(ctx context.Context) ([]Route, error) {
	vrfs, err := a.vrfs(ctx)
	if err != nil {
		return nil, err
	}
	// every VRF's table first, then the next hops of all of them together: one time limit, spent where it matters most
	type table struct {
		vrf string
		v   any
	}
	var tables []table
	var todo []cxNHItem
	for _, vrf := range vrfs {
		// Depth 2 answers every route with its attributes in one request (the next hops are only a link there).  Depth 3, which has the
		// next hops in it, is not asked: on a switch with a large table it runs for minutes, the switch goes on with it after the reader
		// has given up, and while it does every other bulk read of the routes is answered 429 (a bundle showed exactly that).
		base := "/system/vrfs/" + cxEsc(vrf) + "/routes"
		v, err := a.get(ctx, base+"?depth=2")
		if err != nil {
			if isDeviceRefusal(err) && !isTooMany(err) {
				continue // a VRF without the resource
			}
			return nil, err
		}
		if m, ok := v.(map[string]any); ok {
			todo = append(todo, a.knownNextHops(vrf, m)...)
		}
		tables = append(tables, table{vrf, v})
	}
	a.fillNextHops(ctx, todo)
	var out []Route
	for _, t := range tables {
		out = append(out, cxRoutes(t.v, t.vrf)...)
	}
	return out, nil
}

func isTooMany(err error) bool {
	var se *statusError
	return errors.As(err, &se) && se.Code == http.StatusTooManyRequests
}

// cxRoutes turns the answer for a VRF's routes (a collection keyed by prefix and source) into routes, one per next hop.
func cxRoutes(v any, vrf string) []Route {
	var out []Route
	for _, r := range cxItems(v) {
		key := str(r["name"])
		prefix, from := key, ""
		if i := strings.LastIndex(key, ","); i >= 0 { // the key is "prefix,from": 10.0.0.0/8,connected
			prefix, from = key[:i], key[i+1:]
		}
		base := Route{Protocol: firstOf(str(r["from"]), from), Prefix: firstOf(str(r["prefix"]), prefix), VRF: vrf, Distance: num(r["distance"]), Metric: num(r["metric"])}
		nhs := cxItems(r["nexthops"])
		if len(nhs) == 0 {
			base.Raw = redactMap(r)
			out = append(out, base)
			continue
		}
		for _, nh := range nhs {
			rt := base
			rt.NextHop = firstOf(str(nh["ip_address"]), str(nh["name"]))
			if p := cxRefs(nh["port"]); len(p) > 0 {
				rt.Interface = p[0]
			} else if m, ok := nh["port"].(map[string]any); ok {
				rt.Interface = str(m["name"])
			}
			rt.Raw = redactMap(r)
			out = append(out, rt)
		}
	}
	return out
}

// Routing: the configuration and state of BGP, OSPF and the static routes of each VRF, and the route maps and prefix lists.
func (a *aoscx) Routing(ctx context.Context) (Routing, error) {
	vrfs, err := a.vrfs(ctx)
	if err != nil {
		return Routing{}, err
	}
	var parts []part
	for _, vrf := range vrfs {
		e := cxEsc(vrf)
		parts = append(parts,
			part{"bgp_routers_" + vrf, "/system/vrfs/" + e + "/bgp_routers?depth=2"},
			part{"ospf_routers_" + vrf, "/system/vrfs/" + e + "/ospf_routers?depth=2"},
			part{"ospfv3_routers_" + vrf, "/system/vrfs/" + e + "/ospfv3_routers?depth=2"},
			part{"static_routes_" + vrf, "/system/vrfs/" + e + "/static_routes?depth=3"},
			part{"bfd_sessions_" + vrf, "/system/vrfs/" + e + "/bfd_sessions?depth=3&selector=status"})
	}
	parts = append(parts, part{"route_maps", "/system/route_maps?depth=3"}, part{"prefix_lists", "/system/prefix_lists?depth=3"})
	// a part that gets no answer in time does not take the others with it
	var late []LatePart
	var lateErr error
	rt, err := gather(parts, func(p string) (any, error) {
		// a part that is one request (BFD sessions, static routes, route maps, prefix lists) is given routingPartCap: a request the
		// switch never answers costs that, not the rest of the poll (it was 45 to 60 s and took the VRFs, route maps and prefix
		// lists behind it with it).  The BGP and OSPF routers are many requests and keep the poll's own limit.
		pctx, cancel := ctx, context.CancelFunc(func() {})
		if !strings.Contains(p, "/bgp_routers") && !strings.Contains(p, "/ospf") {
			pctx, cancel = context.WithTimeout(ctx, routingPartCap)
		}
		defer cancel()
		var v any
		var err error
		switch {
		case strings.Contains(p, "/bfd_sessions"): // the session state is a status attribute, the key and the timers configuration: both are read
			v, err = a.bfdSessions(pctx, strings.TrimSuffix(p, "?depth=3&selector=status"))
		case strings.Contains(p, "/bgp_routers"):
			v, err = a.routerTree(pctx, p, []string{"bgp_neighbors"})
		case strings.Contains(p, "/ospf_routers") || strings.Contains(p, "/ospfv3_routers"):
			v, err = a.routerTree(pctx, p, []string{"areas"}, []string{"ospf_interfaces", "ospfv3_interfaces"}, []string{"ospf_neighbors", "ospfv3_neighbors"})
		default:
			v, err = a.get(pctx, p)
		}
		var ne net.Error
		if err == nil || ctx.Err() != nil || !errors.As(err, &ne) || !ne.Timeout() {
			return v, err
		}
		if lateErr == nil {
			lateErr = err
		}
		late = append(late, latePartOf(p))
		return nil, &statusError{Code: http.StatusGatewayTimeout, Body: "no answer in time"}
	})
	if err == nil && len(late) > 0 {
		err = &LateError{Parts: late, Err: lateErr}
	}
	return rt, err
}

// routingPartCap is the time a part of the routing read that is one request (the BFD sessions of a VRF, its static routes, the route maps) has.
var routingPartCap = 15 * time.Second // a variable for the tests

func cxTimeout(err error) bool {
	var ne net.Error
	return errors.As(err, &ne) && ne.Timeout()
}

// bfdOneByOneMax is how many BFD sessions a VRF may have to be read one by one; with more, the collection is read as one.
var bfdOneByOneMax = 500

// bfdSessions reads the BFD sessions of a VRF.  The list of their names is read first (it is cheap), then each session at its own
// time limit: a switch that never answers for the whole collection (nptxcoreswi03's default VRF: 60 s of waiting every poll) answers
// for the sessions one by one in a fraction of a second.  A VRF with more than bfdOneByOneMax sessions is read as one collection (a
// request for each of them would be too many); a session that is refused is left out; one that gets no answer in time ends the read
// (the part is then late, as any other).
func (a *aoscx) bfdSessions(ctx context.Context, base string) (any, error) {
	list, err := a.get(ctx, base+"?depth=1")
	if err != nil {
		return nil, err
	}
	keys := cxKeys(list)
	if len(keys) > bfdOneByOneMax {
		return a.getSel(ctx, base+"?depth=3", "status", "configuration")
	}
	out := map[string]any{}
	for _, k := range keys {
		mctx, stop := context.WithTimeout(ctx, 5*time.Second)
		m, err := a.getSel(mctx, base+"/"+cxEsc(k), "status", "configuration")
		stop()
		if err != nil {
			if isDeviceRefusal(err) {
				continue
			}
			return nil, err
		}
		out[cxEsc(k)] = m
	}
	return out, nil
}

// latePartOf is the protocol and VRF a routing path reads: /system/vrfs/<vrf>/<protocol>_...
func latePartOf(p string) LatePart {
	rest, ok := strings.CutPrefix(p, "/system/vrfs/")
	if !ok {
		return LatePart{}
	}
	vrf, res, _ := strings.Cut(rest, "/")
	proto, _, _ := strings.Cut(res, "_")
	return LatePart{Protocol: proto, VRF: cxUnescape(vrf)}
}

// routerTree reads the BGP, OSPF or OSPFv3 routers of a VRF down to their neighbors and nothing else; steps names, level by
// level, the links that lead there.  A deeper read of the whole collection has the switch expand everything below the routers
// (for OSPF every route and link-state advertisement, and the interfaces those point at): minutes on a real switch, more than
// a poll has.  So the routers are read at depth 2 and only those links are followed, one read each.
func (a *aoscx) routerTree(ctx context.Context, p string, steps ...[]string) (any, error) {
	v, err := a.get(ctx, p)
	if err != nil {
		return nil, err
	}
	var follow func(members any, step int) error
	follow = func(members any, step int) error {
		m, _ := members.(map[string]any)
		for _, x := range m {
			obj, ok := x.(map[string]any)
			if !ok {
				continue
			}
			for _, key := range steps[step] {
				if link, ok := obj[key].(string); ok {
					i := strings.Index(link, "/system/")
					if i < 0 {
						continue
					}
					below, err := a.get(ctx, link[i:]+"?depth=2")
					if err != nil {
						if isDeviceRefusal(err) && !isTooMany(err) {
							continue // nothing of this kind here: the link stays
						}
						return err
					}
					obj[key] = below
				}
				if step+1 < len(steps) {
					if err := follow(obj[key], step+1); err != nil {
						return err
					}
				}
			}
		}
		return nil
	}
	if err := follow(v, 0); err != nil {
		return nil, err
	}
	return v, nil
}

// Firewall: the ACLs with their entries and hit counters, the object groups and the policies.
func (a *aoscx) Firewall(ctx context.Context) (Firewall, error) {
	return gather([]part{
		{"acls", "/system/acls?depth=3"},
		{"acl_statistics", "/system/acls?depth=3&selector=statistics"},
		{"object_groups", "/system/object_groups?depth=2"},
		{"classes", "/system/classes?depth=3"},
		{"policies", "/system/policies?depth=3"},
	}, func(p string) (any, error) { return a.get(ctx, p) })
}

// Resources: CPU and memory from the subsystems' resource utilization, fans, temperatures and power supplies from the
// subsystems' children.
//
// Every fan, sensor and power supply of every subsystem is a handful of requests, and the switch spends real CPU on each: the
// whole read was some sixty requests a minute.  The CPU and memory change from poll to poll; the sensors are read again every
// cxSensorsFor and what they said is used in between.  The subsystem the CPU figure came from is remembered, and the polls in
// between read just that one.
func (a *aoscx) Resources(ctx context.Context) (Resources, error) {
	key := a.d.Name + "|" + a.d.Address
	if c := cxResGet(key); c != nil {
		if m, err := a.getStatus(ctx, c.base); err == nil {
			if r, ok := cxResFromCache(c, m); ok {
				return a.withBusyDaemons(ctx, r, c.base), nil
			}
		}
	}
	r, err := a.resourcesFull(ctx, key)
	if err == nil {
		if c := cxResGet(key); c != nil {
			r = a.withBusyDaemons(ctx, r, c.base)
		}
	}
	return r, err
}

// cxBusyCPU is the CPU use (percent) from which the processes of the switch are read, to say which of them is busy.
const cxBusyCPU = 40

// withBusyDaemons adds the busiest processes of the switch (its daemons: restd is the REST API, bgpd, and so on) as sensors of the
// kind "process" while the CPU is busy, so the Health tab says what the CPU is spent on.  They are not kept in the cache of the
// sensors.  A switch that does not answer the read has that said in the details.
func (a *aoscx) withBusyDaemons(ctx context.Context, r Resources, base string) Resources {
	if r.CPU == nil || r.CPU.Now < cxBusyCPU {
		return r
	}
	v, err := a.getStatus(ctx, base+"/daemons?depth=2")
	if err != nil {
		un := map[string]string{}
		for k, x := range r.Details.Unavailable {
			un[k] = x
		}
		un["processes"] = "the switch's processes could not be read: " + err.Error()
		r.Details.Unavailable = un
		return r
	}
	type dm struct {
		name     string
		cpu, mem float64
	}
	var l []dm
	for _, d := range cxItems(v) {
		ru, _ := d["resource_utilization"].(map[string]any)
		c := flt(ru["cpu"])
		if ru == nil {
			c = flt(d["cpu"])
		}
		if c > 0 {
			l = append(l, dm{str(d["name"]), c, flt(ru["memory"])})
		}
	}
	sort.Slice(l, func(i, j int) bool { return l[i].cpu > l[j].cpu })
	if len(l) > 6 {
		l = l[:6]
	}
	out := append([]Sensor(nil), r.Sensors...)
	for _, x := range l {
		c := x.cpu
		out = append(out, Sensor{Name: x.name, Kind: "process", State: "ok", Units: "%", Reading: &c})
	}
	r.Sensors = out
	if len(l) == 0 {
		un := map[string]string{}
		for k, x := range r.Details.Unavailable {
			un[k] = x
		}
		un["processes"] = "the switch answered the read of its processes but none had a CPU figure"
		r.Details.Unavailable = un
	}
	return r
}

// cxSensorsFor is how long the fans, temperatures and power supplies of a switch are kept between reads.
const cxSensorsFor = 5 * time.Minute

type cxResCache struct {
	at   time.Time // the sensors were read
	sub  string    // the subsystem the CPU and memory are read from
	base string    // its path
	res  Resources // what the full read gave (the sensors in it are the ones used)
}

var cxResCaches = struct {
	sync.Mutex
	m map[string]*cxResCache
}{m: map[string]*cxResCache{}}

func cxResGet(key string) *cxResCache {
	cxResCaches.Lock()
	defer cxResCaches.Unlock()
	if c := cxResCaches.m[key]; c != nil && time.Since(c.at) < cxSensorsFor {
		return c
	}
	return nil
}

func cxResFromCache(c *cxResCache, v any) (Resources, bool) {
	m, ok := v.(map[string]any)
	if !ok {
		return Resources{}, false
	}
	ru, ok := m["resource_utilization"].(map[string]any)
	if !ok {
		return Resources{}, false
	}
	out := c.res
	out.CPU, out.Memory = nil, nil
	if _, has := ru["cpu"]; has {
		out.CPU = &CPU{Now: flt(ru["cpu"])}
	}
	if _, has := ru["memory"]; has {
		out.Memory = []Memory{{Name: "system", UsedPercent: flt(ru["memory"])}}
	}
	if out.CPU == nil && out.Memory == nil {
		return Resources{}, false
	}
	// the details are the full read's, with this subsystem as it is now
	pr := make(map[string]any, len(c.res.Details.Protocols))
	for k, x := range c.res.Details.Protocols {
		pr[k] = x
	}
	pr[c.sub] = Redact(v)
	out.Details.Protocols = pr
	return out, true
}

func (a *aoscx) resourcesFull(ctx context.Context, key string) (Resources, error) {
	v, err := a.get(ctx, "/system/subsystems?depth=1")
	if err != nil {
		return Resources{}, err
	}
	subs := cxKeys(v)
	if len(subs) > 32 {
		subs = subs[:32]
	}
	var parts []part
	hint := 0
	for _, s := range subs {
		e := a.subBase(ctx, s, &hint)
		parts = append(parts, part{s, e},
			part{s + " fans", e + "/fans?depth=2"},
			part{s + " temp_sensors", e + "/temp_sensors?depth=2"},
			part{s + " power_supplies", e + "/power_supplies?depth=2"})
	}
	d, err := gather(parts, func(p string) (any, error) { return a.getStatus(ctx, p) })
	out := Resources{Details: d}
	if err != nil {
		return out, err
	}
	cpuSub, cpuBase := "", ""
	for i, s := range subs {
		if m, ok := d.Protocols[s].(map[string]any); ok && out.CPU == nil {
			if ru, ok := m["resource_utilization"].(map[string]any); ok {
				if _, has := ru["cpu"]; has {
					out.CPU = &CPU{Now: flt(ru["cpu"])}
					cpuSub, cpuBase = s, parts[i*4].path
				}
				if _, has := ru["memory"]; has {
					out.Memory = []Memory{{Name: "system", UsedPercent: flt(ru["memory"])}}
				}
			}
		}
		for _, r := range cxItems(d.Protocols[s+" fans"]) {
			sn := Sensor{Name: str(r["name"]), Kind: "fan", State: str(r["status"]), Units: "rpm", Raw: r}
			for _, k := range []string{"rpm", "speed"} { // rpm is the figure; speed is a number on some releases and a word (slow, normal, fast) on others
				if _, ok := r[k].(string); ok && str(r[k]) != "" && flt(r[k]) == 0 {
					continue
				}
				if _, ok := r[k]; ok {
					sn.Reading = new(float64)
					*sn.Reading = flt(r[k])
					break
				}
			}
			out.Sensors = append(out.Sensors, sn)
		}
		for _, r := range cxItems(d.Protocols[s+" temp_sensors"]) {
			sn := Sensor{Name: str(r["name"]), Kind: "temperature", State: str(r["status"]), Units: "C", Raw: r}
			if _, ok := r["temperature"]; ok {
				t := flt(r["temperature"])
				if t >= 1000 || t <= -1000 { // the API counts millidegrees
					t /= 1000
				}
				sn.Reading = &t
			}
			out.Sensors = append(out.Sensors, sn)
		}
		for _, r := range cxItems(d.Protocols[s+" power_supplies"]) {
			sn := Sensor{Name: str(r["name"]), Kind: "psu", State: str(r["status"]), Units: "W", Raw: r}
			if ch, ok := r["characteristics"].(map[string]any); ok {
				if _, ok := ch["instantaneous_power"]; ok {
					sn.Reading = new(float64)
					*sn.Reading = flt(ch["instantaneous_power"])
				}
			}
			out.Sensors = append(out.Sensors, sn)
		}
	}
	out.Sensors = append(out.Sensors, a.optics(ctx)...)
	if cpuSub != "" {
		cxResCaches.Lock()
		cxResCaches.m[key] = &cxResCache{at: time.Now(), sub: cpuSub, base: cpuBase, res: out}
		cxResCaches.Unlock()
	}
	return out, nil
}

// VLANs are the VLANs with their state, and the ports that carry each (an access or native VLAN, or a trunk's allowed VLANs).
func (a *aoscx) VLANs(ctx context.Context) ([]VLAN, error) {
	v, err := a.get(ctx, "/system/vlans?depth=2")
	if err != nil {
		return nil, err
	}
	cf, err := a.ifaceTable(ctx, "configuration")
	if err != nil {
		if !isDeviceRefusal(err) {
			return nil, err
		}
		cf = nil
	}
	ports := map[int64][]string{}
	for n, c := range cf {
		seen := map[int64]bool{}
		for _, k := range []string{"vlan_tag", "vlan_trunks"} {
			for _, id := range cxRefs(c[k]) {
				if x := num(id); x > 0 && !seen[x] {
					seen[x] = true
					ports[x] = append(ports[x], n)
				}
			}
		}
	}
	var out []VLAN
	for _, r := range cxItems(v) {
		id := num(r["id"])
		if id == 0 {
			id = num(r["name"])
		}
		l := VLAN{ID: id, Name: str(r["name"]), Status: firstOf(str(r["oper_state"]), str(r["admin"])), Raw: redactMap(r)}
		if n := str(r["name"]); n == str(id) { // the key is its name when the VLAN has none
			l.Name = ""
		}
		l.Ports = ports[id]
		sort.Strings(l.Ports)
		out = append(out, l)
	}
	sort.Slice(out, func(x, y int) bool { return out[x].ID < out[y].ID })
	return out, nil
}

// APIGet reads any resource below /rest/.  The login and logout resources are not read here.
func (a *aoscx) APIGet(ctx context.Context, path string) (any, bool, error) {
	if !strings.HasPrefix(path, "/rest/") {
		return nil, false, errors.New("path: ArubaOS-CX reads /rest/<version>/... (e.g. /rest/v10.09/system/vrfs?depth=2)")
	}
	p, _, _ := strings.Cut(strings.ToLower(path), "?")
	for _, seg := range strings.Split(p, "/") {
		if seg == "login" || seg == "logout" {
			return nil, false, errors.New("path: the login and logout resources are not read here")
		}
	}
	if err := a.login(ctx); err != nil {
		return nil, false, err
	}
	return apiGet(ctx, a.api, path, nil)
}

func (a *aoscx) APICatalog(ctx context.Context) (any, error) {
	return map[string]any{
		"how": "GET /rest/" + a.ver + "/<resource> reads it. ?depth=1 lists a collection's members as URIs, ?depth=2 and more expand them. " +
			"?selector=configuration, status or statistics picks the part of the attributes; use one, a plain GET of a big resource is heavy on the switch. " +
			"A key with / or , in it is URL-encoded (interface 1/1/1 is 1%2F1%2F1). Aruba's AOS-CX REST API reference lists every resource; the switch has no index to ask. " +
			"The option api_version on the device picks the REST version (it is " + a.ver + ").",
		"examples": []string{"/rest/" + a.ver + "/system?selector=status", "/rest/" + a.ver + "/system/interfaces?depth=2&selector=status",
			"/rest/" + a.ver + "/system/vrfs/default/routes?depth=3", "/rest/" + a.ver + "/system/vlans?depth=2", "/rest/" + a.ver + "/system/acls?depth=3"},
	}, nil
}

// Close logs out, so the session does not stay one of the user's few.
func (a *aoscx) Close(ctx context.Context) {
	if a.loaded {
		ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
		defer cancel()
		_, _ = a.api.do(ctx, http.MethodPost, a.path("/logout"), nil, http.Header{"Accept": {"*/*"}})
		a.loaded = false
	}
	a.api.close()
}

// Inventory reads the subsystems (the chassis, line cards, management modules) with their product information, and each one's
// power supplies and fans.
func (a *aoscx) Inventory(ctx context.Context) ([]Component, error) {
	v, err := a.get(ctx, "/system/subsystems?depth=1")
	if err != nil {
		return nil, err
	}
	subs := cxKeys(v)
	if len(subs) > 32 {
		subs = subs[:32]
	}
	info := func(m map[string]any) (map[string]any, bool) {
		for _, k := range []string{"product_info", "identity"} {
			if pi, ok := m[k].(map[string]any); ok && len(pi) > 0 {
				return pi, true
			}
		}
		return nil, false
	}
	var out []Component
	hint := 0
	for _, s := range subs {
		e := a.subBase(ctx, s, &hint)
		stv, err := a.getStatus(ctx, e)
		st, _ := stv.(map[string]any)
		if err != nil || st == nil {
			continue
		}
		cl := "module"
		if strings.HasPrefix(s, "chassis") {
			cl = "chassis"
		}
		idx := strconv.Itoa(len(out) + 1)
		c := Component{Index: idx, Class: cl, Name: s, Vendor: "Aruba"}
		if pi, ok := info(st); ok {
			c.Model, c.Serial, c.Descr = firstOf(str(pi["part_number"]), str(pi["product_name"])), str(pi["serial_number"]), str(pi["product_name"])
			c.Hardware = firstOf(str(pi["part_revision"]), str(pi["hardware_revision"]))
			c.Vendor = firstOf(str(pi["vendor"]), "Aruba")
		}
		out = append(out, c)
		for _, ch := range []struct{ path, class string }{{"/power_supplies", "psu"}, {"/fans", "fan"}} {
			cv, err := a.getStatus(ctx, e+ch.path+"?depth=2")
			if err != nil {
				continue
			}
			for _, r := range cxItems(cv) {
				name := firstOf(str(r["name"]), str(r["identity"]))
				pc := Component{Index: strconv.Itoa(len(out) + 1), Parent: idx, Class: ch.class, Name: name, Vendor: "Aruba"}
				if pi, ok := info(r); ok {
					pc.Model, pc.Serial = firstOf(str(pi["part_number"]), str(pi["product_name"])), str(pi["serial_number"])
				}
				if name == "" && pc.Model == "" && pc.Serial == "" {
					continue
				}
				out = append(out, pc)
			}
		}
	}
	return out, nil
}

// RawGetter is a driver that can show one of its device's answers as it came, for the troubleshooting bundle.
type RawGetter interface {
	RawGet(ctx context.Context, path string) (string, error)
}

// RawGet reads a REST path of the switch (a GET, as every read here) and returns the answer as text, cut at 12 KB.
func (a *aoscx) RawGet(ctx context.Context, p string) (string, error) {
	v, err := a.get(ctx, p)
	if err != nil {
		return "", err
	}
	b, _ := json.Marshal(Redact(v))
	if len(b) > 12000 {
		b = append(b[:12000], []byte("… (cut)")...)
	}
	return string(b), nil
}

// The next hops of a route are a collection of their own (the route lists only the link to it): one small request per route.  They are
// asked one at a time, gently (a read of the whole table with them in it keeps the switch busy for minutes and it answers 429 to
// everything else meanwhile), and a read takes only a batch of them, so that it does not hold up the device's polls: what was
// answered is kept, and while routes are left the table is read again with the next medium poll.  The ones never read come first,
// then the routes that changed (from, distance or metric), then those whose age alone is another: they keep showing the next hops
// they had meanwhile (a switch may count the age up from one read to the next).  One 429 ends the batch.
const cxNHPerRead = 600

var cxNHBudget = 20 * time.Second // the time one read gives the next hops (a variable for the tests)

type cxNHEntry struct {
	sig, age string
	at       time.Time
	nhs      map[string]any
}

var cxNHCache = struct {
	sync.Mutex
	m map[string]map[string]cxNHEntry // by switch, then VRF and prefix
}{m: map[string]map[string]cxNHEntry{}}

// cxNHItem is a route whose next hops are to be read.
type cxNHItem struct {
	key, link, sig, age string
	class, rank, plen   int // class 0: never read; 1: the route changed; 2: only its age did
	at                  time.Time
	rm                  map[string]any
}

// RoutesIncomplete says that the last read of the routes left some without their next hops (the rest are fetched on the next read).
func (a *aoscx) RoutesIncomplete() bool { return a.more }

// knownNextHops puts into a VRF's routes the next hops read before, and lists the routes whose next hops are to be read.
func (a *aoscx) knownNextHops(vrf string, routes map[string]any) []cxNHItem {
	var todo []cxNHItem
	cxNHCache.Lock()
	defer cxNHCache.Unlock()
	cache := cxNHCache.m[a.d.Address]
	if cache == nil {
		cache = map[string]cxNHEntry{}
		cxNHCache.m[a.d.Address] = cache
	}
	live := map[string]bool{}
	for key, rv := range routes {
		rm, ok := rv.(map[string]any)
		if !ok {
			continue
		}
		link, ok := rm["nexthops"].(string)
		if !ok || link == "" {
			continue
		}
		it := cxNHItem{key: vrf + "|" + key, link: link, rm: rm,
			sig: fmt.Sprint(rm["from"], "|", rm["distance"], "|", rm["metric"]), age: fmt.Sprint(rm["route_age"])}
		live[it.key] = true
		if e, ok := cache[it.key]; ok {
			switch {
			case e.sig != it.sig:
				it.class = 1
			case e.age != it.age:
				it.class, it.at = 2, e.at
				rm["nexthops"] = e.nhs
			default:
				rm["nexthops"] = e.nhs
				continue
			}
		}
		switch str(rm["from"]) {
		case "connected", "local":
			it.rank = 0
		case "static":
			it.rank = 1
		case "ospf":
			it.rank = 2
		default:
			it.rank = 3
		}
		if i := strings.LastIndexByte(key, '/'); i >= 0 {
			it.plen, _ = strconv.Atoi(key[i+1:])
		}
		todo = append(todo, it)
	}
	for k := range cache { // routes that are gone
		if strings.HasPrefix(k, vrf+"|") && !live[k] {
			delete(cache, k)
		}
	}
	return todo
}

// fillNextHops reads a batch of next hops into the routes.
func (a *aoscx) fillNextHops(ctx context.Context, todo []cxNHItem) {
	sort.Slice(todo, func(i, j int) bool {
		x, y := todo[i], todo[j]
		if x.class != y.class {
			return x.class < y.class
		}
		if !x.at.Equal(y.at) {
			return x.at.Before(y.at) // the oldest first
		}
		if x.rank != y.rank {
			return x.rank < y.rank
		}
		if x.plen != y.plen {
			return x.plen < y.plen // the shorter prefixes (the defaults and the aggregates) first
		}
		return x.key < y.key
	})
	missing := 0 // routes shown without their next hops
	for _, it := range todo {
		if it.class < 2 {
			missing++
		}
	}
	defer func() { a.more = missing > 0 }()
	if len(todo) > cxNHPerRead {
		todo = todo[:cxNHPerRead]
	}
	cctx, cancel := context.WithTimeout(ctx, cxNHBudget)
	defer cancel()
	for _, it := range todo {
		if cctx.Err() != nil {
			return
		}
		i := strings.Index(it.link, "/system/")
		if i < 0 {
			if it.class < 2 { // nothing to read, now or later
				missing--
			}
			continue
		}
		v, err := a.getTry(cctx, it.link[i:]+"?depth=2", 1)
		if err != nil {
			if isTooMany(err) || cctx.Err() != nil { // the rest, this one too, with the next read
				return
			}
			v = map[string]any{} // this route's next hops cannot be read (a refusal): not asked again while the route is the same
		}
		nhs, ok := v.(map[string]any)
		if !ok {
			nhs = map[string]any{}
		}
		it.rm["nexthops"] = nhs
		if it.class < 2 {
			missing--
		}
		cxNHCache.Lock()
		cxNHCache.m[a.d.Address][it.key] = cxNHEntry{sig: it.sig, age: it.age, at: time.Now(), nhs: nhs}
		cxNHCache.Unlock()
		select {
		case <-cctx.Done():
			return
		case <-time.After(40 * time.Millisecond):
		}
	}
}
