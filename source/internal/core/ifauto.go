package core

import (
	"errors"
	"fmt"
	"regexp"
	"strings"

	"indir/device"
)

// The settings of the two things done with the interfaces of the devices on a schedule (Configure ▸ Devices ▸ DNS and
// ▸ Descriptions), shared by the cluster: their addresses are kept in DNS (ifdns.go), and their descriptions are written on the
// devices from what is connected (internal/nms/ifdesc.go).  Both are off until they are switched on.

const (
	ifAutoMinDef  = 60    // minutes between two runs
	ifAutoMinMax  = 10080 // a week
	ifOfflineDef  = 7     // days a port is offline before its description is removed
	ifOfflineMax  = 3650
	ifDNSTTLDef   = 900
	ifAutoRowsMax = 200
)

// IfDNSConfig is the registration of the devices' interfaces in DNS.
type IfDNSConfig struct {
	Enabled bool          `json:"enabled,omitempty"`
	Minutes int           `json:"interval_min,omitempty"` // 0: 60
	Devices []string      `json:"devices,omitempty"`      // wildcards on the device's name, "!" in front leaves out; empty: every device
	Domains []IfDNSDomain `json:"domains,omitempty"`      // every device goes into every one of them
	Rules   []IfDNSRule   `json:"rules,omitempty"`        // the first that matches the interface names it; empty: {host}-{interface}
	TTL     int           `json:"ttl,omitempty"`          // seconds; 0: 900
	NoPTR   bool          `json:"no_ptr,omitempty"`       // leave the reverse records alone
	Replace bool          `json:"replace,omitempty"`      // overwrite a record that was there and is not one of ours
}

// IfDNSDomain is a domain the interfaces are registered in, with the TSIG key its server wants ("" for none).  A row with a reverse
// zone (….in-addr.arpa, ….ip6.arpa) gives the key of that zone; nothing is registered in it by name.
type IfDNSDomain struct {
	Domain string `json:"domain"`
	Key    string `json:"key,omitempty"`
}

// IfDNSRule names the interfaces that match one of the wildcards (separated by commas).  An empty name leaves them out.
type IfDNSRule struct {
	Interfaces string `json:"interfaces"`
	Name       string `json:"name,omitempty"`
}

// IfDescConfig is the writing of interface descriptions.
type IfDescConfig struct {
	Enabled     bool         `json:"enabled,omitempty"`
	Minutes     int          `json:"interval_min,omitempty"` // 0: 60
	Devices     []string     `json:"devices,omitempty"`      // as IfDNSConfig.Devices
	Rules       []IfDescRule `json:"rules,omitempty"`
	OfflineDays *int         `json:"offline_days,omitempty"` // nil: 7; 0: a description is never removed
	Save        bool         `json:"save_config,omitempty"`  // save the device's running configuration after a change
}

// IfDescRule is the text for the interfaces that match: Neighbor from what LLDP or CDP says is connected, Host from the reverse
// name of the one host whose address ARP has there.  A rule with neither leaves the interfaces alone altogether.
type IfDescRule struct {
	Interfaces string `json:"interfaces"`
	Neighbor   string `json:"neighbor,omitempty"`
	Host       string `json:"host,omitempty"`
}

// DefIfDNSRules and DefIfDescRules are what holds while no rule is written.
var (
	DefIfDNSRules  = []IfDNSRule{{Interfaces: "*", Name: "{host}-{interface}"}}
	DefIfDescRules = []IfDescRule{{Interfaces: "*", Neighbor: "{neighbor} {neighbor_port}", Host: "{neighbor}"}}
)

func orDef(n, def int) int {
	if n <= 0 {
		return def
	}
	return n
}

// Every is the minutes between two runs.
func (c *IfDNSConfig) Every() int { return orDef(c.Minutes, ifAutoMinDef) }

// Every is the minutes between two runs.
func (c *IfDescConfig) Every() int { return orDef(c.Minutes, ifAutoMinDef) }

// Offline is the days a port is offline before its description is removed (0: never).
func (c *IfDescConfig) Offline() int {
	if c.OfflineDays == nil {
		return ifOfflineDef
	}
	return *c.OfflineDays
}

// NameRules are the rules in force.
func (c *IfDNSConfig) NameRules() []IfDNSRule {
	if len(c.Rules) == 0 {
		return DefIfDNSRules
	}
	return c.Rules
}

// TextRules are the rules in force.
func (c *IfDescConfig) TextRules() []IfDescRule {
	if len(c.Rules) == 0 {
		return DefIfDescRules
	}
	return c.Rules
}

// WildMatch matches a whole name against a pattern with * (any characters, a / too) and ? (one character), case ignored.
func WildMatch(pat, s string) bool {
	p, t := []rune(strings.ToLower(pat)), []rune(strings.ToLower(s))
	i, j, star, mark := 0, 0, -1, 0
	for j < len(t) {
		switch {
		case i < len(p) && p[i] == '*':
			star, mark = i, j
			i++
		case i < len(p) && (p[i] == '?' || p[i] == t[j]):
			i++
			j++
		case star >= 0:
			mark++
			i, j = star+1, mark
		default:
			return false
		}
	}
	for i < len(p) && p[i] == '*' {
		i++
	}
	return i == len(p)
}

// DeviceWanted says whether a device's name is in a list of wildcards: one of them matches (or there is none that includes), and
// none with a "!" in front does.
func DeviceWanted(pats []string, name string) bool {
	in, any := false, false
	for _, p := range pats {
		if q, not := strings.CutPrefix(p, "!"); not {
			if WildMatch(q, name) {
				return false
			}
			continue
		}
		any = true
		in = in || WildMatch(p, name)
	}
	return in || !any
}

// ifPatMatch says whether an interface matches a rule's wildcards (separated by commas), and whether only a bare * did.  "Gi1/0/*"
// matches GigabitEthernet1/0/3 and the other way round.
func ifPatMatch(pats, ifname string) (ok, bare bool) {
	canon := device.CanonPort(ifname)
	for _, p := range strings.Split(pats, ",") {
		p = strings.TrimSpace(p)
		switch {
		case p == "":
		case p == "*":
			ok, bare = true, true
		case WildMatch(p, ifname) || WildMatch(device.CanonPort(p), canon):
			return true, false
		}
	}
	return ok, bare
}

// hostOnlyIf are interfaces whose addresses mean something on their own host alone (the same ones are on every host that runs
// containers).  A rule with a bare * does not take them; one that names them does.
var hostOnlyIf = regexp.MustCompile(`(?i)^(docker|br-[0-9a-f]{6}|virbr|veth|cni|flannel|cali|kube|null)`)

var ifNameRE = regexp.MustCompile(`^([a-z][a-z-]*?)[ -]*(\d.*)$`)

// IfNameWords are {type} and {port} of an interface's name: "Ethernet1/2" is "ethernet" and "1-2", "1/1/1" has no type.
func IfNameWords(ifname string) (typ, port string) {
	n := strings.ToLower(strings.TrimSpace(ifname))
	if m := ifNameRE.FindStringSubmatch(n); m != nil {
		return dnsLabelOf(m[1]), dnsLabelOf(m[2])
	}
	if n != "" && n[0] >= '0' && n[0] <= '9' {
		return "", dnsLabelOf(n)
	}
	return dnsLabelOf(n), ""
}

var dashesRE = regexp.MustCompile(`-{2,}`)

// dnsLabelOf makes a DNS label of a text: lower case, one dash for whatever a label cannot hold.
func dnsLabelOf(s string) string {
	return strings.Trim(dashesRE.ReplaceAllString(dnsRegLabel(s), "-"), "-")
}

var placeRE = regexp.MustCompile(`\{([^{}]*)\}`)

func fillPlaces(tpl string, v map[string]string) string {
	return placeRE.ReplaceAllStringFunc(tpl, func(m string) string { return v[m[1:len(m)-1]] })
}

// {interface} is the interface as the device writes it, with a dash only where a name cannot hold what is there: eth0, ethernet1-2, 1-1-1.
// IfDNSName is the name (without the domain) of an interface by the rules, "" when it is left out.
func IfDNSName(rules []IfDNSRule, host, ifname string) string {
	for _, r := range rules {
		ok, bare := ifPatMatch(r.Interfaces, ifname)
		if !ok || bare && hostOnlyIf.MatchString(ifname) {
			continue
		}
		typ, port := IfNameWords(ifname)
		name := fillPlaces(r.Name, map[string]string{"host": dnsLabelOf(host), "interface": dnsLabelOf(ifname), "type": typ, "port": port})
		var labels []string
		for _, l := range strings.Split(name, ".") { // a name may have more than one label: {interface}.{host}
			if l = dnsLabelOf(l); l != "" {
				labels = append(labels, l)
			}
		}
		return strings.Join(labels, ".")
	}
	return ""
}

// IfDescRuleFor is the rule for an interface (nil: none, the interface is left alone).
func IfDescRuleFor(rules []IfDescRule, ifname string) *IfDescRule {
	for i, r := range rules {
		if ok, _ := ifPatMatch(r.Interfaces, ifname); ok {
			if strings.TrimSpace(r.Neighbor) == "" && strings.TrimSpace(r.Host) == "" {
				return nil
			}
			return &rules[i]
		}
	}
	return nil
}

var (
	emptyPairRE = regexp.MustCompile(`\(\s*\)|\[\s*\]`)
	spacesRE    = regexp.MustCompile(`\s+`)
)

// IfDescText fills a rule's text.  What an empty placeholder leaves behind (a pair of brackets, a dash at the end) goes with it.
func IfDescText(tpl string, v map[string]string, max int) string {
	clean := map[string]string{}
	for k, x := range v {
		clean[k] = strings.TrimSpace(spacesRE.ReplaceAllString(strings.Map(func(r rune) rune {
			switch {
			case r < ' ' || r == 0x7f:
				return ' '
			case r > 0x7e || r == '"' || r == '\\' || r == '?' || r == '`' || r == '$': // what a command line takes for something else
				return -1
			}
			return r
		}, x), " "))
	}
	s := emptyPairRE.ReplaceAllString(fillPlaces(tpl, clean), "")
	s = strings.Trim(spacesRE.ReplaceAllString(s, " "), " -:,/|_")
	if len(s) > max {
		s = strings.TrimRight(s[:max], " -:,/|_")
	}
	return s
}

func checkPlaces(tpl string, known ...string) error {
	for _, m := range placeRE.FindAllStringSubmatch(tpl, -1) {
		if !ContainsStr(known, m[1]) {
			return fmt.Errorf("{%s} is not one of {%s}", m[1], strings.Join(known, "}, {"))
		}
	}
	if rest := placeRE.ReplaceAllString(tpl, ""); strings.ContainsAny(rest, "{}") {
		return errors.New("a brace without its other half")
	}
	return nil
}

func checkAutoCommon(what string, minutes int, devices []string, rules int) error {
	if minutes != 0 && (minutes < 5 || minutes > ifAutoMinMax) {
		return fmt.Errorf("%s: the interval must be between 5 and %d minutes", what, ifAutoMinMax)
	}
	if len(devices) > ifAutoRowsMax || rules > ifAutoRowsMax {
		return fmt.Errorf("%s: at most %d rows", what, ifAutoRowsMax)
	}
	for _, d := range devices {
		if q := strings.TrimPrefix(d, "!"); q == "" || len(d) > 128 || strings.ContainsAny(q, " \t\r\n,!") {
			return fmt.Errorf("%s: %q is not a device name or a wildcard", what, d)
		}
	}
	return nil
}

func checkIfPats(what, p string) error {
	if strings.Trim(p, ", ") == "" || len(p) > 256 || strings.ContainsAny(p, "\r\n\x00") {
		return fmt.Errorf("%s: a rule needs the interfaces it is for (* for all)", what)
	}
	return nil
}

// Validate checks the settings and puts the names in one spelling.
func (c *IfDNSConfig) Validate() error {
	const what = "interface names in DNS"
	if err := checkAutoCommon(what, c.Minutes, c.Devices, len(c.Rules)); err != nil {
		return err
	}
	if c.TTL != 0 && (c.TTL < 1 || c.TTL > 604800) {
		return errors.New(what + ": the TTL must be between 1 and 604800 seconds")
	}
	if len(c.Domains) > 50 {
		return errors.New(what + ": at most 50 domains")
	}
	seen := map[string]bool{}
	for i := range c.Domains {
		d := &c.Domains[i]
		d.Domain = strings.ToLower(strings.Trim(strings.TrimSpace(d.Domain), "."))
		if !validDNSName(d.Domain) {
			return fmt.Errorf("%s: %q is not a domain name", what, d.Domain)
		}
		if seen[d.Domain] {
			return fmt.Errorf("%s: %s is there twice", what, d.Domain)
		}
		seen[d.Domain] = true
		if d.Key = strings.TrimSpace(d.Key); d.Key != "" {
			if strings.ContainsAny(d.Key, "\r\n\x00") {
				return fmt.Errorf("%s: the key of %s is not valid", what, d.Domain)
			}
			if _, file := tsigKeyFile(d.Key); !file {
				if _, err := parseTSIGSpec(d.Key); err != nil {
					return fmt.Errorf("%s: the key of %s must be NAME:SECRET[:ALGORITHM] or the path of a key file (%v)", what, d.Domain, err)
				}
			}
		}
	}
	for _, r := range c.Rules {
		if err := checkIfPats(what, r.Interfaces); err != nil {
			return err
		}
		if len(r.Name) > 200 {
			return errors.New(what + ": a name is at most 200 characters")
		}
		if err := checkPlaces(r.Name, "host", "interface", "type", "port"); err != nil {
			return fmt.Errorf("%s: %q: %v", what, r.Name, err)
		}
	}
	return nil
}

// Clone is a copy that shares nothing with c.
func (c *IfDNSConfig) Clone() *IfDNSConfig {
	if c == nil {
		return nil
	}
	n := *c
	n.Devices = append([]string(nil), c.Devices...)
	n.Domains = append([]IfDNSDomain(nil), c.Domains...)
	n.Rules = append([]IfDNSRule(nil), c.Rules...)
	return &n
}

// Clone is a copy that shares nothing with c.
func (c *IfDescConfig) Clone() *IfDescConfig {
	if c == nil {
		return nil
	}
	n := *c
	n.Devices = append([]string(nil), c.Devices...)
	n.Rules = append([]IfDescRule(nil), c.Rules...)
	if c.OfflineDays != nil {
		d := *c.OfflineDays
		n.OfflineDays = &d
	}
	return &n
}

// Empty says that nothing was ever set.
func (c *IfDNSConfig) Empty() bool {
	return c == nil || !c.Enabled && c.Minutes == 0 && len(c.Devices) == 0 && len(c.Domains) == 0 && len(c.Rules) == 0 && c.TTL == 0 && !c.NoPTR && !c.Replace
}

// Validate checks the settings.
func (c *IfDescConfig) Validate() error {
	const what = "interface descriptions"
	if err := checkAutoCommon(what, c.Minutes, c.Devices, len(c.Rules)); err != nil {
		return err
	}
	if c.OfflineDays != nil && (*c.OfflineDays < 0 || *c.OfflineDays > ifOfflineMax) {
		return fmt.Errorf("%s: the days offline must be between 0 and %d", what, ifOfflineMax)
	}
	for _, r := range c.Rules {
		if err := checkIfPats(what, r.Interfaces); err != nil {
			return err
		}
		for _, t := range []string{r.Neighbor, r.Host} {
			if _, err := device.CheckDescription(t); err != nil {
				return fmt.Errorf("%s: %q: %v", what, t, err)
			}
		}
		if err := checkPlaces(r.Neighbor, "neighbor", "neighbor_fqdn", "neighbor_port", "neighbor_ip", "protocol", "host", "interface"); err != nil {
			return fmt.Errorf("%s: %q: %v", what, r.Neighbor, err)
		}
		if err := checkPlaces(r.Host, "neighbor", "neighbor_fqdn", "neighbor_ip", "protocol", "host", "interface"); err != nil {
			return fmt.Errorf("%s: %q: %v", what, r.Host, err)
		}
	}
	return nil
}

// Empty says that nothing was ever set.
func (c *IfDescConfig) Empty() bool {
	return c == nil || !c.Enabled && c.Minutes == 0 && len(c.Devices) == 0 && len(c.Rules) == 0 && c.OfflineDays == nil && !c.Save
}
