package nms

// How full the links of the Layer 2 map are: each node works out the traffic of its devices' ports from its own last two polls, and
// the map puts the two directions of a link on its line.

import (
	"strings"
	"time"
)

// MapRate is a port's traffic between the last two polls that had its counters, in bits per second, and as a share of the link's
// speed (of the rate the provider sells on it, where one is set) when that is known.
type MapRate struct {
	At     int64    `json:"at"`
	In     float64  `json:"in"`
	Out    float64  `json:"out"`
	InPct  *float64 `json:"in_pct,omitempty"`
	OutPct *float64 `json:"out_pct,omitempty"`
}

// LinkUse is the traffic on a line: Down from its end A to its end B, Up the other way.
type LinkUse struct {
	Down    float64  `json:"down"`
	Up      float64  `json:"up"`
	DownPct *float64 `json:"down_pct,omitempty"`
	UpPct   *float64 `json:"up_pct,omitempty"`
}

// ratesHere is each port's traffic from the samples this node has of a device.  A device polled by another node has none here.
func (s *Service) ratesHere(dev string, now int64) map[string]*MapRate {
	back := int64(s.PollEvery()/time.Second) * 3
	all := DataOnly(cachedSamples(s.Store, dev, now-back, now, 0, false))
	var smp []Sample
	for _, x := range all {
		if len(x.If) > 0 {
			smp = append(smp, x)
		}
	}
	if len(smp) < 2 {
		return nil
	}
	a, b := smp[len(smp)-2], smp[len(smp)-1]
	sold := s.LinkRatesOf(dev)
	out := map[string]*MapRate{}
	for name := range b.If {
		if _, ok := a.If[name]; !ok {
			continue
		}
		ser := IfSeriesRates([]Sample{a, b}, name, 0, sold[name])
		if len(ser.T) != 1 {
			continue
		}
		in, o := ser.Values["in_bps"][0], ser.Values["out_bps"][0]
		if in == nil || o == nil { // a counter that started again says nothing
			continue
		}
		out[name] = &MapRate{At: b.T, In: *in, Out: *o, InPct: ser.Values["in_util"][0], OutPct: ser.Values["out_util"][0]}
	}
	return out
}

// addRates puts the traffic on a device's ports, adding the ports the map's data has no other reason to carry.
func (d *MapData) addRates(rates map[string]*MapRate) {
	for i := range d.Ifs {
		if r := rates[d.Ifs[i].Name]; r != nil && (d.Ifs[i].Rate == nil || r.At > d.Ifs[i].Rate.At) {
			d.Ifs[i].Rate = r
		}
	}
	have := map[string]bool{}
	for _, i := range d.Ifs {
		have[i.Name] = true
	}
	for name, r := range rates {
		if !have[name] {
			d.Ifs = append(d.Ifs, MapIf{Name: name, Rate: r})
		}
	}
}

func (d MapData) rates() map[string]*MapRate {
	out := map[string]*MapRate{}
	for _, i := range d.Ifs {
		if i.Rate != nil {
			out[i.Name] = i.Rate
		}
	}
	return out
}

func (x *mapIndex) rateOf(node string, ports []string) *MapRate {
	dev, ok := strings.CutPrefix(node, "d:")
	if !ok || len(ports) == 0 || ports[0] == "" {
		return nil
	}
	k := portKey(ports[0])
	for _, i := range x.data[dev].Ifs {
		if portKey(i.Name) == k {
			return i.Rate
		}
	}
	return nil
}

// use is the traffic on a line as its two ends counted it: the figure of end A, or that of end B where A has none (an access
// point is not polled: the switch port says it all).  The share is the higher of the two, as one end may know the line's real speed.
func (x *mapIndex) use(l MapLink) *LinkUse {
	a, b := x.rateOf(l.A, l.APorts), x.rateOf(l.B, l.BPorts)
	if a == nil && b == nil {
		return nil
	}
	higher := func(p, q *float64) *float64 {
		if p == nil || q != nil && *q > *p {
			return q
		}
		return p
	}
	u := &LinkUse{}
	var downA, downB, upA, upB *float64
	if b != nil { // what B took in came down, what it sent went up
		u.Down, u.Up, downB, upB = b.In, b.Out, b.InPct, b.OutPct
	}
	if a != nil {
		u.Down, u.Up, downA, upA = a.Out, a.In, a.OutPct, a.InPct
	}
	u.DownPct, u.UpPct = higher(downA, downB), higher(upA, upB)
	return u
}
