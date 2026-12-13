package nms

// noMapTag on a device keeps it off the Layer 2 and Layer 3 drawings.
const noMapTag = "nomap"

// untagged takes the boxes whose IDs are in hidden off a drawing, with their lines.  What that alone leaves hanging goes too: a box
// with no line left, and a subnet with only one box left in it.
func untagged(rep MapReply, hidden map[string]bool) MapReply {
	if len(hidden) == 0 {
		return rep
	}
	gone := map[string]bool{}
	for _, n := range rep.Nodes {
		if hidden[n.ID] {
			gone[n.ID] = true
		}
	}
	// the boxes each box has a line to, among those not gone
	peers := func() map[string]map[string]bool {
		p := map[string]map[string]bool{}
		for _, l := range rep.Links {
			if gone[l.A] || gone[l.B] {
				continue
			}
			for _, e := range [][2]string{{l.A, l.B}, {l.B, l.A}} {
				if p[e[0]] == nil {
					p[e[0]] = map[string]bool{}
				}
				p[e[0]][e[1]] = true
			}
		}
		return p
	}
	all := map[string]map[string]bool{}
	for _, l := range rep.Links {
		for _, e := range [][2]string{{l.A, l.B}, {l.B, l.A}} {
			if all[e[0]] == nil {
				all[e[0]] = map[string]bool{}
			}
			all[e[0]][e[1]] = true
		}
	}
	for again := true; again; {
		again = false
		left := peers()
		for _, n := range rep.Nodes {
			was, is := len(all[n.ID]), len(left[n.ID])
			if !gone[n.ID] && was > 0 && (is == 0 || n.Kind == "subnet" && was > 1 && is < 2) {
				gone[n.ID], again = true, true
			}
		}
	}
	nodes, links := []MapNode{}, []MapLink{}
	for _, n := range rep.Nodes {
		if !gone[n.ID] {
			nodes = append(nodes, n)
		}
	}
	for _, l := range rep.Links {
		if !gone[l.A] && !gone[l.B] {
			links = append(links, l)
		}
	}
	rep.Nodes, rep.Links = nodes, links
	return rep
}

// mapHidden are the IDs of the boxes hidden by hand (settings.map_hidden).
func (s *Service) mapHidden() []string {
	if s.sup == nil {
		return nil
	}
	dc := s.sup.Config()
	if dc == nil {
		return nil
	}
	out := make([]string, len(dc.Settings.MapHidden))
	for i, h := range dc.Settings.MapHidden {
		out[i] = h.ID
	}
	return out
}
