package nms

import "indir/internal/core"

// A device that more than one gateway lists is polled from each of them (ExtraPollers), and what the nodes of one gateway see of it is not
// what another's see.  The pages show the view of the node being looked at: the polls of the nodes at the same gateway as it is, for a
// gateway the device belongs to.  When no node of that site has anything yet, whatever the others have is shown rather than nothing.

// siteFn says whether a node (a peer's address, "" for this node) is at a gateway of the device that this node is at too.  It is false for
// every node when this node is at none of the device's gateways, so that nothing is preferred.
func (s *Service) siteFn() func(dev, node string) bool {
	_, _, groups := s.inventory()
	ms := s.members()
	if len(ms) == 0 {
		return func(string, string) bool { return false }
	}
	self := ms[0]
	byAddr := map[string]Member{}
	for _, m := range ms {
		byAddr[m.Addr] = m
	}
	cache := map[string][]core.GroupConfig{}
	return func(dev, node string) bool {
		gs, ok := cache[dev]
		if !ok {
			for _, g := range groups {
				if core.ContainsStr(g.Devices, dev) && atGateway(self, g) {
					gs = append(gs, g)
				}
			}
			cache[dev] = gs
		}
		m := self
		if node != "" {
			var ok bool
			if m, ok = byAddr[node]; !ok {
				return false
			}
		}
		for _, g := range gs {
			if atGateway(m, g) {
				return true
			}
		}
		return false
	}
}

// siteReps keeps the answers of the nodes at this node's site when any of them has something (has says so), else all of them.
func siteReps(dev string, reps []queryReply, here func(dev, node string) bool, has func(queryReply) bool) []queryReply {
	var mine []queryReply
	for _, r := range reps {
		if here(dev, r.node) && has(r) {
			mine = append(mine, r)
		}
	}
	if len(mine) > 0 {
		return mine
	}
	return reps
}
