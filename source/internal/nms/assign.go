// Package nms is the network management system: it polls the managed devices (indir/device) on a schedule, keeps what they
// answer (interface counters, health, sensors, probes as a time series; neighbors, inventory and the rest as the latest state
// and as events when they change) and answers queries about them, for this node and, over the cluster, for all of them.
//
// Who polls which device.  A device belongs to the gateways that list it (GroupConfig.Devices), and a gateway is a site: the
// nodes on its subnet.  The nodes of a device's gateways that answer share its devices by weighted rendezvous hashing (assign.go):
// each node computes the same owner for every device from the same view of the cluster, with no coordinator, and when a node goes
// away only its own devices move (spread over the others); when it comes back the same devices return to it.  Two nodes that
// briefly disagree both poll a device for a round; the queries merge what both stored (a read is harmless to the device).
package nms

import (
	"crypto/sha256"
	"encoding/binary"
	"math"
	"sort"
	"strings"

	"indir/device"
	"indir/internal/core"
)

// Member is a node that may poll: its ID, its cluster address ("" for this node when there is no cluster), whether it answers,
// the gateways it is not at (not on their subnet), and its weight (1 when 0: a node of weight 2 gets about twice the devices).
type Member struct {
	NodeID string
	Addr   string
	Self   bool
	Up     bool
	// Checking: not heard from since this node started (Up is false): it may be polling its share already.
	Checking bool
	Offnet   map[int]bool
	Weight   float64
	Name     string // the node's host name, when the cluster knows it (a pin may name the node by it)
}

// MembersFrom turns the cluster's view (this node first) into members.  A node that has not reported its gateways yet (an
// older one, or one just started) is taken to be at every site.
func MembersFrom(pgs []core.PeerGateways) []Member {
	out := make([]Member, 0, len(pgs))
	for i, p := range pgs {
		m := Member{NodeID: p.NodeID, Addr: p.Addr, Self: i == 0, Up: !p.Down, Checking: p.Checking, Offnet: map[int]bool{}}
		if p.Known {
			for g, off := range p.Offnet {
				if off {
					m.Offnet[g] = true
				}
			}
		}
		if m.NodeID == "" {
			m.NodeID = p.Addr
		}
		out = append(out, m)
	}
	return out
}

// score is the rendezvous weight of a node for a device: -w/ln(u), u uniform in (0,1) from a hash of both.  The highest score wins.
func score(dev, node string, w float64) float64 {
	h := sha256.Sum256([]byte(dev + "\x00" + node))
	u := (float64(binary.BigEndian.Uint64(h[:8])>>11) + 0.5) / float64(uint64(1)<<53)
	if w <= 0 {
		w = 1
	}
	return -w / math.Log(u)
}

// Candidates are the members that may poll the device: up, and at the site of at least one of its gateways (on the gateway's
// subnet, and not removed from it).  Sorted best first.
func Candidates(dev string, groups []core.GroupConfig, members []Member) []Member {
	var gs []*core.GroupConfig
	for i := range groups {
		if core.ContainsStr(groups[i].Devices, dev) {
			gs = append(gs, &groups[i])
		}
	}
	var out []Member
	for _, m := range members {
		if !m.Up {
			continue
		}
		for _, g := range gs {
			if !m.Offnet[g.GroupID] && !core.ContainsStr(g.ExcludedNodes, m.NodeID) {
				out = append(out, m)
				break
			}
		}
	}
	sort.SliceStable(out, func(i, j int) bool {
		si, sj := score(dev, out[i].NodeID, out[i].Weight), score(dev, out[j].NodeID, out[j].Weight)
		if si != sj {
			return si > sj
		}
		return out[i].NodeID < out[j].NodeID
	})
	return out
}

// Assign says which member polls each device that is polled: device name -> node ID.  A disabled device (or one on no gateway)
// is not in the map, and neither is one whose site has no member that answers.  It is AssignBalanced with no costs.
func Assign(devs []device.Device, groups []core.GroupConfig, members []Member) map[string]string {
	return AssignBalanced(devs, groups, members, nil)
}

// balanceSlack is how far over its fair share of the polling a node may be loaded before a device goes to its next candidate.
const balanceSlack = 0.25

// pinned is the candidate a device is pinned to (Device.PollNode, by node ID or host name), or nil when it is not pinned or
// that node cannot poll it now (down, or not at the device's site): then the device is placed as if it were not pinned.
func pinned(d device.Device, cands []Member) *Member {
	if d.PollNode == "" {
		return nil
	}
	for i := range cands {
		if cands[i].NodeID == d.PollNode || (cands[i].Name != "" && strings.EqualFold(cands[i].Name, d.PollNode)) {
			return &cands[i]
		}
	}
	return nil
}

// AssignBalanced is Assign with the polling cost of each device.  The nodes measure the seconds a poll takes; a device weighs
// 1 plus a little for a slow one (deviceWeight: 1 to 2), because a poll mostly waits on the device and a node polls many at
// once, so what loads a node is chiefly how many devices it has.  A device with no measure weighs 1.  Pinned devices go to their node.  The others go to their best rendezvous candidate unless that node is
// already more than balanceSlack over its fair share (each device's cost spread over its candidates by weight), in which case
// the next candidate that has room takes it; the devices are placed biggest first.  Every node computes the same answer from
// the same inputs.  With no costs every device costs 1, which evens the counts out; it moves a few more devices when a node
// joins or leaves than plain rendezvous hashing would.
func AssignBalanced(devs []device.Device, groups []core.GroupConfig, members []Member, costs map[string]float64) map[string]string {
	type item struct {
		d     device.Device
		cands []Member
		cost  float64
	}
	var items []item
	share := map[string]float64{}
	weight := func(m Member) float64 {
		if m.Weight <= 0 {
			return 1
		}
		return m.Weight
	}
	for _, d := range devs {
		if d.Disabled {
			continue
		}
		c := Candidates(d.Name, groups, members)
		if len(c) == 0 {
			continue
		}
		cost := deviceWeight(costs[d.Name])
		items = append(items, item{d, c, cost})
		var sw float64
		for _, m := range c {
			sw += weight(m)
		}
		for _, m := range c {
			share[m.NodeID] += cost * weight(m) / sw
		}
	}
	out := make(map[string]string, len(items))
	load := map[string]float64{}
	var rest []item
	for _, it := range items {
		if p := pinned(it.d, it.cands); p != nil {
			out[it.d.Name] = p.NodeID
			load[p.NodeID] += it.cost
			continue
		}
		rest = append(rest, it)
	}
	sort.SliceStable(rest, func(i, j int) bool {
		if rest[i].cost != rest[j].cost {
			return rest[i].cost > rest[j].cost
		}
		return rest[i].d.Name < rest[j].d.Name
	})
	for _, it := range rest {
		pick := it.cands[0]
		if len(it.cands) > 1 {
			found := false
			for _, m := range it.cands {
				limit := share[m.NodeID]*(1+balanceSlack) + 0.01 // a hair for rounding
				if load[m.NodeID]+it.cost <= limit {
					pick, found = m, true
					break
				}
			}
			if !found { // every candidate is full: the least loaded for its share
				best := math.Inf(1)
				for _, m := range it.cands {
					if r := (load[m.NodeID] + it.cost) / (share[m.NodeID] + 1); r < best {
						best, pick = r, m
					}
				}
			}
		}
		out[it.d.Name] = pick.NodeID
		load[pick.NodeID] += it.cost
	}
	return out
}

// ReplicaOf is the node that keeps a copy of what the owner polls of a device: its best candidate other than the owner ("" when
// the device's site has no other node that answers).  It is the node plain rendezvous hashing would hand the device to if the
// owner went away, so the history is usually already where the polling moves.
func ReplicaOf(dev string, owner string, groups []core.GroupConfig, members []Member) string {
	for _, m := range Candidates(dev, groups, members) {
		if m.NodeID != owner {
			return m.NodeID
		}
	}
	return ""
}

// deviceWeight is what a device weighs in the balance: 1, and up to 1 more for a poll that takes up to slowPoll seconds.
func deviceWeight(secs float64) float64 {
	if secs <= 0 {
		return 1
	}
	// in quarter steps: a poll that takes a little more or less from one minute to the next does not move the device
	return 1 + math.Round(math.Min(secs, slowPoll)/slowPoll*4)/4
}

const slowPoll = 60.0 // seconds: a poll this long or longer weighs a device twice

// atGateway says that a node serves a gateway: on its subnet, and not excluded from it.
func atGateway(m Member, g core.GroupConfig) bool {
	return !m.Offnet[g.GroupID] && !core.ContainsStr(g.ExcludedNodes, m.NodeID)
}

// ExtraPollers are the nodes that poll a device besides the one Assign chose, so that every gateway the device belongs to polls it
// by itself (a device that more than one gateway lists is seen from each of them: what one site sees of it is not what another does).
// For each gateway not served by a node that already polls the device, the best node of that gateway by rendezvous hashing is added.
// Device name -> node IDs (only the added ones).
func ExtraPollers(devs []device.Device, groups []core.GroupConfig, members []Member, assign map[string]string) map[string][]string {
	byID := map[string]Member{}
	for _, m := range members {
		byID[m.NodeID] = m
	}
	out := map[string][]string{}
	for _, d := range devs {
		owner, ok := assign[d.Name]
		if !ok {
			continue
		}
		var gs []core.GroupConfig
		for _, g := range groups {
			if core.ContainsStr(g.Devices, d.Name) {
				gs = append(gs, g)
			}
		}
		if len(gs) < 2 {
			continue
		}
		pollers := []Member{byID[owner]}
		for _, g := range gs {
			covered := false
			for _, p := range pollers {
				if atGateway(p, g) {
					covered = true
					break
				}
			}
			if covered {
				continue
			}
			var best *Member
			var bs float64
			for i := range members {
				m := members[i]
				if !m.Up || !atGateway(m, g) {
					continue
				}
				if sc := score(d.Name, m.NodeID, m.Weight); best == nil || sc > bs || sc == bs && m.NodeID < best.NodeID {
					best, bs = &members[i], sc
				}
			}
			if best != nil {
				pollers = append(pollers, *best)
				out[d.Name] = append(out[d.Name], best.NodeID)
			}
		}
	}
	return out
}
