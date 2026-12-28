package core

import (
	"errors"
	"fmt"
	"net/netip"
	"slices"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
)

// The interfaces of the devices in DNS: one name per interface with its addresses (A and AAAA) in every domain, and a PTR for each
// address, by dynamic update to the primary the SOA record of the zone names.  This file works out the records and brings DNS in
// line; internal/nms/ifdns.go says when, on which node, and keeps what was registered.
//
// A record that was there and holds something else is another's and stays, unless Replace is set.  What this wrote is remembered
// (IfDNSRec), so that it can be changed and taken out again when the interface or its address goes away.

const (
	ifDNSWorkers  = 8
	ifDNSShown    = 3000 // the records kept in a report
	ifDNSGiveUp   = 3    // a zone that refused this many updates in a row, and took none, is not asked again in the same run
	IfDNSOK       = "ok"
	IfDNSAdded    = "added"
	IfDNSChanged  = "changed"
	IfDNSRemoved  = "removed"
	IfDNSConflict = "not ours"
	IfDNSFailed   = "failed"
	IfDNSNoZone   = "no zone" // a PTR for an address nobody here serves the reverse zone of: nothing to put right on every run
)

// IfDNSDev is a device as the registration sees it.  Known is false when nothing is known of its interfaces now: what was
// registered for it stays.
type IfDNSDev struct {
	Name  string
	Host  string
	Known bool
	Ifs   []IfDNSIf
}

// IfDNSIf is one interface with its addresses ("10.0.0.1/24" or bare).
type IfDNSIf struct {
	Name  string
	Addrs []string
}

// IfDNSRec is one record that is registered: which device it is there for, and where it goes.
type IfDNSRec struct {
	Name   string `json:"name"`
	Type   string `json:"type"` // A, AAAA or PTR
	Value  string `json:"value"`
	Device string `json:"device"`
	Domain string `json:"domain,omitempty"` // the row its key comes from (A, AAAA)
}

// IfDNSRow is what a run did, or would do, with one name.
type IfDNSRow struct {
	Name   string `json:"name"`
	Type   string `json:"type"`
	Value  string `json:"value,omitempty"`
	Was    string `json:"was,omitempty"` // what DNS held, when that differs
	Device string `json:"device,omitempty"`
	Result string `json:"result"`
	Error  string `json:"error,omitempty"`
	Node   string `json:"node,omitempty"` // of a failure: the node that had the name
}

// IfDNSZone is a domain and where its updates go.
type IfDNSZone struct {
	Domain string `json:"domain"`
	Zone   string `json:"zone,omitempty"`
	Server string `json:"server,omitempty"`
	Signed bool   `json:"signed,omitempty"`
	Error  string `json:"error,omitempty"`
}

// IfDNSReport is the outcome of a run.
type IfDNSReport struct {
	Zones  []IfDNSZone    `json:"zones"`
	Counts map[string]int `json:"counts"`
	Rows   []IfDNSRow     `json:"rows"`
	More   int            `json:"more,omitempty"`  // rows left out of Rows
	Names  int            `json:"names,omitempty"` // how many names this node had to look after
	Error  string         `json:"error,omitempty"`
}

// rrset is what a name should hold.
type rrset struct {
	name, domain string
	typ          uint16
	want         []string
	ours         map[string]bool // what this registered there before
	recs         []IfDNSRec      // the records of want
	dev          string
}

var dnsTypeWord = map[uint16]string{dnsTypeA: "A", dnsTypeAAAA: "AAAA", dnsTypePTR: "PTR"}

func isReverseZone(d string) bool {
	return strings.HasSuffix(d, ".in-addr.arpa") || strings.HasSuffix(d, ".ip6.arpa")
}

func parseIfAddr(s string) netip.Addr {
	s, _, _ = strings.Cut(strings.TrimSpace(s), "/")
	a, err := netip.ParseAddr(s)
	if err != nil {
		return netip.Addr{}
	}
	return a.WithZone("").Unmap()
}

// ifDNSPlan works out what every name should hold.  have is what was registered; what is left of it with no place in the plan
// comes back as sets with nothing wanted (to be taken out).
func ifDNSPlan(cfg *IfDNSConfig, devs []IfDNSDev, have []IfDNSRec) []*rrset {
	sets := map[string]*rrset{}
	get := func(name, typ, domain string) *rrset {
		k := name + "/" + typ
		s := sets[k]
		if s == nil {
			t := map[string]uint16{"A": dnsTypeA, "AAAA": dnsTypeAAAA, "PTR": dnsTypePTR}[typ]
			s = &rrset{name: name, typ: t, domain: domain, ours: map[string]bool{}}
			sets[k] = s
		}
		return s
	}
	put := func(r IfDNSRec) {
		s := get(r.Name, r.Type, r.Domain)
		if r.Type == "PTR" && len(s.want) > 0 || ContainsStr(s.want, r.Value) { // one name to an address: the first device's, in the first domain
			return
		}
		s.want = append(s.want, r.Value)
		s.recs = append(s.recs, r)
		if s.dev == "" {
			s.dev = r.Device
		}
	}
	devs = append([]IfDNSDev(nil), devs...)
	sort.Slice(devs, func(i, j int) bool { return devs[i].Name < devs[j].Name })
	unknown := map[string]bool{}
	rules := cfg.NameRules()
	for _, d := range devs {
		if !d.Known {
			unknown[d.Name] = true
			continue
		}
		for _, x := range d.Ifs {
			name := IfDNSName(rules, d.Host, x.Name)
			if name == "" {
				continue
			}
			for _, as := range x.Addrs {
				a := parseIfAddr(as)
				if !dnsRegUsable(a) {
					continue
				}
				typ := "A"
				if a.Is6() {
					typ = "AAAA"
				}
				for _, dom := range cfg.Domains {
					if isReverseZone(dom.Domain) {
						continue
					}
					fq := name + "." + dom.Domain
					if !validDNSName(fq) {
						continue
					}
					put(IfDNSRec{Name: fq, Type: typ, Value: a.String(), Device: d.Name, Domain: dom.Domain})
					if !cfg.NoPTR {
						rn, _ := dnsRegReverse(a)
						put(IfDNSRec{Name: rn, Type: "PTR", Value: fq, Device: d.Name})
					}
				}
			}
		}
	}
	domains := map[string]bool{}
	for _, d := range cfg.Domains {
		domains[d.Domain] = true
	}
	for _, r := range have {
		if r.Type == "PTR" && cfg.NoPTR || r.Type != "PTR" && !domains[r.Domain] { // no longer looked after, or its key is gone: it stays as it is
			continue
		}
		get(r.Name, r.Type, r.Domain).ours[r.Value] = true
		if unknown[r.Device] {
			put(r)
		}
	}
	out := make([]*rrset, 0, len(sets))
	for _, s := range sets {
		sort.Strings(s.want)
		out = append(out, s)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].name != out[j].name {
			return out[i].name < out[j].name
		}
		return out[i].typ < out[j].typ
	})
	return out
}

func newIfDNSZones(r *dnsReg, cfg *IfDNSConfig) *ifDNSZones {
	zones := &ifDNSZones{r: r, keys: map[string]*tsigKey{}, bad: map[string]error{}, z: map[string]*ifZone{}}
	for _, d := range cfg.Domains {
		k, err := loadTSIGKey(d.Key)
		if err != nil {
			zones.bad[d.Domain] = fmt.Errorf("TSIG key: %v", err)
		}
		zones.keys[d.Domain] = k
		if zones.def == "" && !isReverseZone(d.Domain) {
			zones.def = d.Domain
		}
	}
	return zones
}

// ifDNSZones finds each zone once.
type ifDNSZones struct {
	r    *dnsReg
	keys map[string]*tsigKey // by domain
	bad  map[string]error    // a key that cannot be read
	def  string              // the first domain that is not a reverse zone: its key signs a reverse zone that has no row
	mu   sync.Mutex
	z    map[string]*ifZone
}

type ifZone struct {
	once    sync.Once
	z       dnsZone
	key     *tsigKey
	err     error
	none    bool // there is no zone (err says so)
	refused atomic.Int32
	took    atomic.Bool
	silent  atomic.Int32 // questions the server did not answer, while it answered none
	heard   atomic.Bool
	cut     atomic.Bool // an update did not get through at all
}

// reverseRow is the row of a reverse zone: the one with the longest name the zone is in, or that is in the zone.
func (s *ifDNSZones) reverseRow(zone string) string {
	best := ""
	for d := range s.keys {
		if isReverseZone(d) && (zone == d || strings.HasSuffix(zone, "."+d) || strings.HasSuffix(d, "."+zone)) && len(d) > len(best) {
			best = d
		}
	}
	return best
}

var cgnat = netip.MustParsePrefix("100.64.0.0/10")

// others says whether a reverse zone is somebody else's: that of a public address, on a server that has none of the domains, with no row
// of its own.  It is the provider's, who is not to be sent updates.
func (s *ifDNSZones) others(ptr, zone, host string) bool {
	a := ptrAddr(ptr)
	if !a.IsValid() || a.IsPrivate() || cgnat.Contains(a) || s.reverseRow(zone) != "" {
		return false
	}
	for d := range s.keys {
		if !isReverseZone(d) && strings.EqualFold(s.find(&rrset{name: d, domain: d, typ: dnsTypeA}).z.Host, host) {
			return false
		}
	}
	return true
}

// keyFor is the key for a zone: of the row with the longest name the zone is in, or that is in the zone.
func (s *ifDNSZones) keyFor(zone, domain string) (*tsigKey, error) {
	if domain != "" {
		return s.keys[domain], s.bad[domain]
	}
	best := s.reverseRow(zone)
	if best == "" {
		best = s.def
	}
	return s.keys[best], s.bad[best]
}

// at is what a zone is looked up for: the domain, or the /24 or /64 of a reverse name.
func (s *rrset) at() string {
	if s.typ != dnsTypePTR {
		return s.domain
	}
	n := strings.Split(s.name, ".")
	if strings.HasSuffix(s.name, ".ip6.arpa") && len(n) > 16 {
		return strings.Join(n[16:], ".")
	}
	return strings.Join(n[1:], ".")
}

func (s *ifDNSZones) find(set *rrset) *ifZone {
	at := set.at()
	s.mu.Lock()
	z := s.z[at]
	if z == nil {
		z = &ifZone{}
		s.z[at] = z
	}
	s.mu.Unlock()
	z.once.Do(func() {
		if set.typ == dnsTypePTR {
			z.z, z.err = s.findReverse(at)
		} else {
			z.z, z.err = s.r.findZone(&DNSRegConfig{}, at)
		}
		if z.err != nil {
			z.none = true
			return
		}
		zone := strings.ToLower(strings.TrimSuffix(z.z.Zone, "."))
		switch {
		case set.typ != dnsTypePTR && (zone != at && !strings.HasSuffix(at, "."+zone) || !strings.Contains(zone, ".") && zone != at):
			z.err = fmt.Errorf("no zone holds %s (the SOA found is that of %q)", at, zone)
			return
		}
		if set.typ == dnsTypePTR && s.others(set.name, zone, z.z.Host) {
			z.err, z.none = fmt.Errorf("the reverse zone %s is on %s, which has none of the domains: somebody else's (a row for the zone under Domains registers in it)", zone, z.z.Host), true
			return
		}
		dom := set.domain
		if set.typ == dnsTypePTR {
			dom = ""
		}
		z.key, z.err = s.keyFor(zone, dom)
	})
	return z
}

// findReverse finds the reverse zone that holds a /24 or /64.  The resolver is asked first; one that answers for the private ranges itself
// (as unbound, dnsmasq and systemd-resolved do), or leaves the SOA record out, does not know a zone of this network, so the zones above
// are tried, and then the primary servers of the domains.
func (s *ifDNSZones) findReverse(at string) (dnsZone, error) {
	good := func(z dnsZone, err error) error {
		zone, host := strings.ToLower(z.Zone), strings.ToLower(z.Host)
		switch {
		case err != nil:
			return err
		case zone != at && !strings.HasSuffix(at, "."+zone):
			return fmt.Errorf("the SOA record found for %s is that of %s", at, zone)
		case strings.Contains(host, "iana.org") || strings.HasPrefix(host, "192.175.48.") || host == "localhost" || strings.HasSuffix(host, ".localhost") || strings.HasSuffix(host, ".invalid"): // an answer that stands for "nobody has it"
			return fmt.Errorf("no server of this network has the reverse zone %s", at)
		}
		return nil
	}
	z, err := s.r.findZone(&DNSRegConfig{}, at)
	first := good(z, err)
	if first == nil {
		return z, nil
	}
	if errors.Is(first, errNoSOA) {
		for n := strings.Split(at, ".")[1:]; len(n) > 2; n = n[1:] {
			z, err := s.r.findZone(&DNSRegConfig{}, strings.Join(n, "."))
			if err = good(z, err); err == nil {
				return z, nil
			}
			if !errors.Is(err, errNoSOA) {
				break
			}
		}
	}
	asked := map[string]bool{}
	for d := range s.keys {
		if isReverseZone(d) {
			continue
		}
		h := s.find(&rrset{name: d, domain: d, typ: dnsTypeA}).z
		if h.Host == "" || asked[h.Host] {
			continue
		}
		asked[h.Host] = true
		z, err := s.r.zoneFrom([]dnsSrv{{h.Host, h.Port}}, false, at)
		if good(z, err) == nil {
			return z, nil
		}
	}
	return dnsZone{}, first
}

// ptrAddr is the address a reverse name stands for.
func ptrAddr(name string) netip.Addr {
	if l, ok := strings.CutSuffix(name, ".in-addr.arpa"); ok {
		p := strings.Split(l, ".")
		slices.Reverse(p)
		a, _ := netip.ParseAddr(strings.Join(p, "."))
		return a
	}
	if l, ok := strings.CutSuffix(name, ".ip6.arpa"); ok {
		p := strings.Split(l, ".")
		slices.Reverse(p)
		var b strings.Builder
		for i, x := range p {
			if i > 0 && i%4 == 0 {
				b.WriteByte(':')
			}
			b.WriteString(x)
		}
		a, _ := netip.ParseAddr(b.String())
		return a
	}
	return netip.Addr{}
}

// pointsBack says whether one of the names a PTR record holds has the address of the record.  When that cannot be found out, it counts as
// yes: a record is not written over on a guess.
func (s *ifDNSZones) pointsBack(ptr string, names []string) bool {
	a := ptrAddr(ptr)
	if !a.IsValid() {
		return true
	}
	typ := uint16(dnsTypeA)
	if a.Is6() {
		typ = dnsTypeAAAA
	}
	for _, n := range names {
		z, err := s.r.findZone(&DNSRegConfig{}, n)
		if err != nil {
			return true
		}
		rep, err := dnsAsk(z.Host, z.Port, n, typ)
		if err != nil || rep.Rcode != 0 && rep.Rcode != 3 {
			return true
		}
		for _, g := range rep.Answers { // through a CNAME too
			if x, err := netip.ParseAddr(g.Data); err == nil && g.Type == typ && x == a {
				return true
			}
		}
	}
	return false
}

func onlyFrom(cur []string, ours map[string]bool, want []string) bool {
	for _, c := range cur {
		if !ours[c] && !ContainsStr(want, c) {
			return false
		}
	}
	return true
}

// ifDNSSet brings one name in line (or, dry, says what would be done).  kept is what is registered there afterwards.
func ifDNSSet(r *dnsReg, zones *ifDNSZones, cfg *IfDNSConfig, s *rrset, dry bool) (row IfDNSRow, kept []IfDNSRec) {
	row = IfDNSRow{Name: s.name, Type: dnsTypeWord[s.typ], Value: strings.Join(s.want, ", "), Device: s.dev}
	old := func() []IfDNSRec { // what was registered before stays ours
		var l []IfDNSRec
		for v := range s.ours {
			rec := IfDNSRec{Name: s.name, Type: row.Type, Value: v, Domain: s.domain, Device: s.dev}
			for _, x := range s.recs {
				if x.Value == v {
					rec = x
				}
			}
			l = append(l, rec)
		}
		return l
	}
	fail := func(err error) (IfDNSRow, []IfDNSRec) {
		row.Result, row.Error = IfDNSFailed, err.Error()
		return row, old()
	}
	z := zones.find(s)
	if z.none && s.typ == dnsTypePTR && len(s.want) > 0 {
		row.Result, row.Error = IfDNSNoZone, z.err.Error()
		return row, old()
	}
	if z.err != nil {
		return fail(z.err)
	}
	if z.silent.Load() >= ifDNSGiveUp && !z.heard.Load() {
		return fail(fmt.Errorf("%s does not answer", z.z.Host))
	}
	cur, err := r.current(z.z, s.name, s.typ)
	if err != nil {
		z.silent.Add(1)
		return fail(err)
	}
	z.heard.Store(true)
	for i := range cur {
		cur[i] = strings.TrimSuffix(cur[i], ".")
	}
	if sameStrings(cur, s.want) {
		if len(s.want) == 0 { // already gone
			row.Result = ""
			return row, nil
		}
		row.Result = IfDNSOK
		for _, x := range s.recs { // one that was right before this ever wrote it stays somebody else's: it is never taken out
			if s.ours[x.Value] {
				kept = append(kept, x)
			}
		}
		return row, kept
	}
	row.Was = strings.Join(cur, ", ")
	if len(cur) > 0 && !onlyFrom(cur, s.ours, s.want) && !(cfg.Replace && len(s.want) > 0) {
		if len(s.want) == 0 { // somebody took the name over: it is not ours to take out
			row.Result = ""
			return row, nil
		}
		row.Result = IfDNSConflict
		return row, nil
	}
	if len(cur) > 0 && s.typ == dnsTypePTR && len(s.want) > 0 && !onlyFrom(cur, s.ours, s.want) && zones.pointsBack(s.name, cur) { // Replace is on, but this one is right as it is
		row.Result, row.Error = IfDNSConflict, "it points back to the address, so it stays"
		return row, nil
	}
	switch {
	case len(s.want) == 0:
		row.Result, row.Value = IfDNSRemoved, ""
	case len(cur) == 0:
		row.Result = IfDNSAdded
	default:
		row.Result = IfDNSChanged
	}
	if dry {
		return row, old()
	}
	if z.refused.Load() >= ifDNSGiveUp && !z.took.Load() {
		return fail(fmt.Errorf("%s refused the updates before this one", z.z.Host))
	}
	ops := []dnsUpdateOp{{Name: s.name, Type: s.typ}}
	ttl := uint32(orDef(cfg.TTL, ifDNSTTLDef))
	for _, v := range s.want {
		rd, err := dnsRegRData(s.typ, v)
		if err != nil {
			return fail(err)
		}
		ops = append(ops, dnsUpdateOp{Add: true, Name: s.name, Type: s.typ, TTL: ttl, RData: rd})
	}
	if err := r.update(z.z, ops, z.key); err != nil {
		if strings.Contains(err.Error(), " answered ") {
			z.refused.Add(1)
			return fail(err)
		}
		z.cut.Store(true)
		row, kept = fail(err) // no answer: it may have been done, and is this one's then
		for _, x := range s.recs {
			if !s.ours[x.Value] {
				kept = append(kept, x)
			}
		}
		return row, kept
	}
	z.took.Store(true)
	now, err := r.current(z.z, s.name, s.typ) // a server that keeps something else at the name (a CNAME) says yes and changes nothing
	if err == nil {
		for i := range now {
			now[i] = strings.TrimSuffix(now[i], ".")
		}
		if !sameStrings(now, s.want) {
			return fail(fmt.Errorf("%s took the update, but the name does not hold it (is there a CNAME at the name?)", z.z.Host))
		}
	}
	return row, s.recs
}

// ifDNSRun does all the names, on one node: what the tests of the records use.
func ifDNSRun(r *dnsReg, cfg *IfDNSConfig, devs []IfDNSDev, have []IfDNSRec, dry, remove bool) (IfDNSReport, []IfDNSRec) {
	rep, res := ifDNSShareRun(r, cfg, devs, have, dry, remove, nil)
	if dry {
		return rep, have
	}
	var now []IfDNSRec
	for _, h := range have { // what was not looked after stays registered as it is
		if _, ok := res.Done[h.Key()]; !ok {
			now = append(now, h)
		}
	}
	for _, l := range res.Done {
		now = append(now, l...)
	}
	return rep, now
}

// ifDNSShareRun does the names of one node (share nil: all of them).
func ifDNSShareRun(r *dnsReg, cfg *IfDNSConfig, devs []IfDNSDev, have []IfDNSRec, dry, remove bool, share *IfDNSShare) (IfDNSReport, IfDNSResult) {
	res := IfDNSResult{Done: map[string][]IfDNSRec{}}
	rep := IfDNSReport{Zones: []IfDNSZone{}, Counts: map[string]int{}, Rows: []IfDNSRow{}}
	zones := newIfDNSZones(r, cfg)
	domains := map[string]bool{}
	for _, d := range cfg.Domains {
		domains[d.Domain] = true
	}
	if zones.def == "" {
		rep.Error = "no domain to register in"
		return rep, res
	}
	if remove {
		devs = nil
	}
	sets := ifDNSPlan(cfg, devs, have)
	if share != nil {
		mine := sets[:0]
		for _, x := range sets {
			if share.Owner(x.name, x.at()) == share.Self {
				mine = append(mine, x)
			}
		}
		sets = mine
	}
	rep.Names = len(sets)
	for _, d := range cfg.Domains { // the domains first, so that one that cannot be used says so once
		if isReverseZone(d.Domain) {
			continue
		}
		z := zones.find(&rrset{name: d.Domain, domain: d.Domain, typ: dnsTypeA})
		iz := IfDNSZone{Domain: d.Domain, Zone: z.z.Zone, Server: z.z.Host, Signed: z.key != nil}
		if z.err != nil {
			iz.Error = z.err.Error()
		}
		rep.Zones = append(rep.Zones, iz)
	}
	usable := false
	for _, z := range rep.Zones {
		usable = usable || z.Error == ""
	}
	if !usable {
		rep.Error = "none of the domains can be used: " + rep.Zones[0].Error
		return rep, res
	}
	rows, kept := make([]IfDNSRow, len(sets)), make([][]IfDNSRec, len(sets))
	var wg sync.WaitGroup
	next := make(chan int)
	for w := 0; w < share.workers(); w++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := range next {
				rows[i], kept[i] = ifDNSSet(r, zones, cfg, sets[i], dry)
			}
		}()
	}
	for i := range sets {
		next <- i
	}
	close(next)
	wg.Wait()
	for i, row := range rows {
		res.Done[sets[i].name+"/"+dnsTypeWord[sets[i].typ]] = kept[i]
		if row.Result == "" {
			continue
		}
		rep.Counts[row.Result]++
		rep.Rows = append(rep.Rows, row)
	}
	SortIfDNSRows(&rep)
	for _, h := range have { // no longer looked after (its domain left the list), at a name that is: it stays registered too
		if l, ok := res.Done[h.Key()]; ok && h.Type != "PTR" && !domains[h.Domain] {
			res.Done[h.Key()] = append(l, h)
		}
	}
	res.Trouble = zones.trouble()
	if dry {
		res.Done = nil
	}
	return rep, res
}

// SortIfDNSRows puts what needs a look first, and keeps no more rows than are shown.
func SortIfDNSRows(rep *IfDNSReport) {
	order := map[string]int{IfDNSFailed: 0, IfDNSConflict: 1, IfDNSRemoved: 2, IfDNSChanged: 3, IfDNSAdded: 4, IfDNSNoZone: 5, IfDNSOK: 6}
	sort.SliceStable(rep.Rows, func(i, j int) bool {
		a, b := rep.Rows[i], rep.Rows[j]
		if order[a.Result] != order[b.Result] {
			return order[a.Result] < order[b.Result]
		}
		return a.Name < b.Name
	})
	if len(rep.Rows) > ifDNSShown {
		rep.More += len(rep.Rows) - ifDNSShown
		rep.Rows = rep.Rows[:ifDNSShown]
	}
}
