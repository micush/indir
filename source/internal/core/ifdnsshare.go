package core

import (
	"crypto/sha256"
	"encoding/binary"
	"fmt"
	"strings"
	"sync"
	"time"
)

// The names are shared out among the nodes: each name (a reverse one is a name too) belongs to one node of a run, picked from the name
// and the nodes that take part, so that all nodes come to the same answer.  When a node leaves, only its own names move.
// A node that cannot reach the server of a zone, or that the server refuses, takes no names in that zone.

// IfDNSShare is a run as one node sees it.
type IfDNSShare struct {
	Self  string
	Nodes []IfDNSNode
}

// IfDNSNode is a node that takes part.  Cant are the zones (a domain, or the /24 or /64 of a reverse zone) it can do nothing in; None is
// a node that reaches none of the domains.
type IfDNSNode struct {
	Node string   `json:"node"`
	Cant []string `json:"cant,omitempty"`
	None bool     `json:"none,omitempty"`
}

// IfDNSResult is what a node did: for each name it had, what is registered there now, and the zones it could do nothing in.
type IfDNSResult struct {
	Done    map[string][]IfDNSRec
	Trouble []IfDNSTrouble
}

// IfDNSTrouble is a zone this node could not work in.
type IfDNSTrouble struct {
	At      string `json:"at"`
	Server  string `json:"server,omitempty"`
	Refused bool   `json:"refused,omitempty"` // it answers, and takes no update from here; else it does not answer
}

// Key names the place of a record in DNS.
func (r IfDNSRec) Key() string { return r.Name + "/" + r.Type }

// Owner is the node a name belongs to.  Where no node can work in the zone, all share it: the failure is to be seen.
func (s *IfDNSShare) Owner(name, at string) string {
	pick := func(ok func(IfDNSNode) bool) string {
		best, top := "", uint64(0)
		for _, n := range s.Nodes {
			if !ok(n) {
				continue
			}
			h := sha256.Sum256([]byte(n.Node + "\x00" + name))
			if v := binary.BigEndian.Uint64(h[:]); best == "" || v > top || v == top && n.Node < best {
				best, top = n.Node, v
			}
		}
		return best
	}
	for _, ok := range []func(IfDNSNode) bool{
		func(n IfDNSNode) bool { return !n.None && !ContainsStr(n.Cant, at) },
		func(n IfDNSNode) bool { return !n.None },
		func(IfDNSNode) bool { return true },
	} {
		if n := pick(ok); n != "" {
			return n
		}
	}
	return s.Self
}

// workers is how many names are done at a time: the server is to have no more to do for many nodes than for one.
func (s *IfDNSShare) workers() int {
	if s == nil || len(s.Nodes) < 2 {
		return ifDNSWorkers
	}
	return max(2, 2*ifDNSWorkers/len(s.Nodes))
}

// trouble are the zones that did not answer, or took nothing.
func (s *ifDNSZones) trouble() []IfDNSTrouble {
	var out []IfDNSTrouble
	for at, z := range s.z {
		switch {
		case z.took.Load() || z.err != nil:
		case z.refused.Load() > 0:
			out = append(out, IfDNSTrouble{At: at, Server: z.z.Host, Refused: true})
		case z.cut.Load() || z.silent.Load() > 0 && !z.heard.Load():
			out = append(out, IfDNSTrouble{At: at, Server: z.z.Host})
		}
	}
	return out
}

// IfDNSRunShare does this node's share: it brings its names in DNS in line with the devices.  dry only looks.  remove takes out what is
// registered.
func IfDNSRunShare(cfg *IfDNSConfig, devs []IfDNSDev, have []IfDNSRec, dry, remove bool, share *IfDNSShare) (IfDNSReport, IfDNSResult) {
	return ifDNSShareRun(&dnsReg{port: DnsRegistrar.port, resolvPath: DnsRegistrar.resolvPath}, cfg, devs, have, dry, remove, share)
}

// IfDNSProbe says which domains, and which of the zones given, this node cannot reach the primary server of (over UDP to ask and TCP to
// update), and whether it reaches none of the domains.  It takes no longer than wait.
func IfDNSProbe(cfg *IfDNSConfig, more []string, wait time.Duration) (cant []string, none bool) {
	return ifDNSProbe(&dnsReg{port: DnsRegistrar.port, resolvPath: DnsRegistrar.resolvPath}, cfg, more, wait)
}

func ifDNSProbe(r *dnsReg, cfg *IfDNSConfig, more []string, wait time.Duration) (cant []string, none bool) {
	zones := newIfDNSZones(r, cfg)
	var sets []*rrset
	for _, d := range cfg.Domains {
		if !isReverseZone(d.Domain) {
			sets = append(sets, &rrset{name: d.Domain, domain: d.Domain, typ: dnsTypeA})
		}
	}
	domains := len(sets)
	for _, at := range more {
		switch {
		case strings.HasSuffix(at, ".in-addr.arpa"):
			sets = append(sets, &rrset{name: "0." + at, typ: dnsTypePTR})
		case strings.HasSuffix(at, ".ip6.arpa"):
			sets = append(sets, &rrset{name: strings.Repeat("0.", 16) + at, typ: dnsTypePTR})
		}
	}
	var mu sync.Mutex
	good := map[string]bool{}
	done := make(chan struct{})
	var wg sync.WaitGroup
	for _, x := range sets {
		wg.Add(1)
		go func() {
			defer wg.Done()
			z := zones.find(x)
			if x.typ == dnsTypePTR && z.none { // nothing to be done there from any node
				mu.Lock()
				good[x.at()] = true
				mu.Unlock()
				return
			}
			if z.err != nil { // not found from here, or its key cannot be read here
				return
			}
			if _, err := r.current(z.z, x.name, x.typ); err != nil {
				return
			}
			id, q, err := dnsBuildQuery(z.z.Zone, dnsTypeSOA)
			if err == nil {
				_, err = dnsExchange(z.z.Host, z.z.Port, true, id, q)
			}
			if err == nil {
				mu.Lock()
				good[x.at()] = true
				mu.Unlock()
			}
		}()
	}
	go func() { wg.Wait(); close(done) }()
	select {
	case <-done:
	case <-time.After(wait):
	}
	mu.Lock()
	defer mu.Unlock()
	none = domains > 0
	for i, x := range sets {
		if !good[x.at()] {
			cant = append(cant, x.at())
		} else if i < domains {
			none = false
		}
	}
	return cant, none
}

// String is the trouble in words.
func (t IfDNSTrouble) String() string {
	if t.Refused {
		return fmt.Sprintf("%s refuses its updates of %s", t.Server, t.At)
	}
	return fmt.Sprintf("it does not reach %s for %s", t.Server, t.At)
}
