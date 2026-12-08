package nms

import (
	"bufio"
	"context"
	"crypto/sha1"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"

	"indir/device"
	"indir/internal/core"
)

// Billing: interfaces charged by the 95th percentile of their five-minute averages, or by the data moved (Configure ▸ Billing, the
// report is Monitor ▸ Billing).
//
// The raw samples of a device are kept for nms_keep_days (30 by default), too short for a bill that has the last period to show.  So
// every node, every five minutes, turns the samples it holds of each billed interface into five-minute averages (a rollup: in and out
// in bits a second) and keeps those in its own files, a file a month, for as long as 800 days.  A report asks every node for the
// rollups of its period and merges them: a five-minute slot that two nodes both have (a handover) counts once, as the average of the
// two.  The slots of the interfaces of a bill are added up, and the percentile is taken of the sums.
//
// The 95th percentile is the usual one: the slots are sorted, the highest 5 % are thrown away and the next is the rate that is billed
// (nearest rank).  A slot nobody has (the device was not polled) is not counted at all, neither as 0 nor as an estimate; the report says
// how much of the period it has.

const (
	rollStep   = 300 // seconds in a slot
	rollEvery  = 5 * time.Minute
	rollKeep   = 800 // days of rollups kept
	rollFirst  = 35  // days looked back for when an interface has no rollup yet
	reportLife = time.Minute
	chartMax   = 400 // points in the chart of a report
)

// RollPoint is one slot: its first second, and the average rates in and out in bits a second.
type RollPoint [3]int64

// ── the files ──

var safeNameRE = regexp.MustCompile(`[^A-Za-z0-9._-]+`)

// memberKey is what the rollups of one interface of one device are kept under.
func memberKey(m core.BillMember) string {
	sum := sha1.Sum([]byte(m.Interface))
	return safeNameRE.ReplaceAllString(m.Device, "_") + "__" + hex.EncodeToString(sum[:5])
}

func (s *Store) rollDir(bill, member string) (string, bool) {
	if !regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,39}$`).MatchString(bill) || member == "" || member != filepath.Base(member) {
		return "", false
	}
	return filepath.Join(s.dir, "billing", bill, member), true
}

func month(t int64) string { return time.Unix(t, 0).UTC().Format("2006-01") }

// AppendRoll adds slots (oldest first) to an interface's rollup.
func (s *Store) AppendRoll(bill, member string, pts []RollPoint) error {
	d, ok := s.rollDir(bill, member)
	if !ok {
		return fmt.Errorf("%q %q is not a bill", bill, member)
	}
	if len(pts) == 0 {
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := os.MkdirAll(d, 0o750); err != nil {
		return err
	}
	var cur *os.File
	var curMonth string
	defer func() {
		if cur != nil {
			cur.Close()
		}
	}()
	for _, p := range pts {
		if m := month(p[0]); m != curMonth {
			if cur != nil {
				cur.Close()
			}
			f, err := os.OpenFile(filepath.Join(d, m+".jsonl"), os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o640)
			if err != nil {
				cur = nil
				return err
			}
			cur, curMonth = f, m
		}
		b, _ := json.Marshal(p)
		if _, err := cur.Write(append(b, '\n')); err != nil {
			return err
		}
	}
	return nil
}

// Roll reads an interface's slots from..to (the first seconds of the slots, from included, to not), oldest first.
func (s *Store) Roll(bill, member string, from, to int64) []RollPoint {
	d, ok := s.rollDir(bill, member)
	if !ok || to <= from {
		return nil
	}
	var out []RollPoint
	f := time.Unix(from, 0).UTC()
	for m := time.Date(f.Year(), f.Month(), 1, 0, 0, 0, 0, time.UTC); m.Unix() < to; m = m.AddDate(0, 1, 0) {
		out = append(out, readRoll(filepath.Join(d, m.Format("2006-01")+".jsonl"), from, to)...)
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i][0] < out[j][0] })
	return out
}

func readRoll(path string, from, to int64) []RollPoint {
	f, err := os.Open(path)
	if err != nil {
		return nil
	}
	defer f.Close()
	var out []RollPoint
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		var p RollPoint
		if json.Unmarshal(sc.Bytes(), &p) != nil || p[0] < from || p[0] >= to {
			continue // a line cut short by a crash is skipped
		}
		out = append(out, p)
	}
	return out
}

// lastRoll is the first second of the newest slot an interface has (0 when it has none).
func (s *Store) lastRoll(bill, member string, now int64) int64 {
	pts := s.Roll(bill, member, now-int64(rollFirst)*86400, now+rollStep)
	if len(pts) == 0 {
		return 0
	}
	return pts[len(pts)-1][0]
}

// tidyRoll deletes the month files older than rollKeep days.
func (s *Store) tidyRoll(now time.Time) {
	oldest := now.AddDate(0, 0, -rollKeep).Format("2006-01")
	root := filepath.Join(s.dir, "billing")
	bills, _ := os.ReadDir(root)
	for _, b := range bills {
		mems, _ := os.ReadDir(filepath.Join(root, b.Name()))
		for _, m := range mems {
			files, _ := os.ReadDir(filepath.Join(root, b.Name(), m.Name()))
			for _, f := range files {
				if n := strings.TrimSuffix(f.Name(), ".jsonl"); len(n) == 7 && n < oldest {
					os.Remove(filepath.Join(root, b.Name(), m.Name(), f.Name()))
				}
			}
		}
	}
}

// ── rollups from samples ──

// rollBuckets turns an interface's samples into whole five-minute slots in from..to (aligned; to not included).
func rollBuckets(smp []Sample, ifname string, from, to, gapAfter int64) []RollPoint {
	ser := IfSeries(smp, ifname, gapAfter)
	type acc struct {
		in, out float64
		n       int
	}
	slots := map[int64]*acc{}
	for i, t := range ser.T {
		b := t - t%rollStep
		if t%rollStep == 0 { // a sample on the boundary closes the slot before
			b -= rollStep
		}
		if b < from || b >= to {
			continue
		}
		in, out := ser.Values["in_bps"][i], ser.Values["out_bps"][i]
		if in == nil && out == nil {
			continue
		}
		a := slots[b]
		if a == nil {
			a = &acc{}
			slots[b] = a
		}
		a.n++
		if in != nil {
			a.in += *in
		}
		if out != nil {
			a.out += *out
		}
	}
	keys := make([]int64, 0, len(slots))
	for b := range slots {
		keys = append(keys, b)
	}
	sort.Slice(keys, func(i, j int) bool { return keys[i] < keys[j] })
	out := make([]RollPoint, 0, len(keys))
	for _, b := range keys {
		a := slots[b]
		out = append(out, RollPoint{b, int64(math.Round(a.in / float64(a.n))), int64(math.Round(a.out / float64(a.n)))})
	}
	return out
}

// bills are the bills of the shared settings.
func (s *Service) bills() []core.Bill {
	var bills []core.Bill
	if s.billsFn != nil {
		bills = s.billsFn()
	} else if s.sup != nil {
		if dc := s.sup.Config(); dc != nil && dc.Settings.Billing != nil {
			bills = dc.Settings.Billing.Bills
		}
	}
	return s.withTagged(bills)
}

// withTagged adds to every bill that has a tag the interfaces that carry it (on any device), after the ones listed by hand; an
// interface named both ways counts once.  The bills it returns are copies; the settings are not changed.
func (s *Service) withTagged(bills []core.Bill) []core.Bill {
	var devs []device.Device
	out := make([]core.Bill, len(bills))
	for i, b := range bills {
		out[i] = b
		if b.Tag == "" {
			continue
		}
		if devs == nil {
			devs, _, _ = s.inventory()
		}
		have := map[string]bool{}
		out[i].Members = append([]core.BillMember(nil), b.Members...)
		for _, m := range b.Members {
			have[memberKey(m)] = true
		}
		var add []core.BillMember
		for _, d := range devs {
			for ifn, tags := range d.IfTags {
				if core.ContainsStr(tags, b.Tag) {
					if m := (core.BillMember{Device: d.Name, Interface: ifn}); !have[memberKey(m)] {
						have[memberKey(m)] = true
						add = append(add, m)
					}
				}
			}
		}
		sort.Slice(add, func(a, c int) bool {
			if add[a].Device != add[c].Device {
				return add[a].Device < add[c].Device
			}
			return add[a].Interface < add[c].Interface
		})
		out[i].Members = append(out[i].Members, add...)
	}
	return out
}

// rollBilling brings the rollups of this node up to date: every complete slot since the last one it wrote, from the samples it holds.
func (s *Service) rollBilling(now time.Time) {
	bills := s.bills()
	if len(bills) == 0 {
		return
	}
	end := now.Unix() - now.Unix()%rollStep // slots before this one are complete
	if now.Unix()-end < 60 {
		end -= rollStep // the last poll of a slot may not be stored yet
	}
	type want struct {
		bill string
		m    core.BillMember
		from int64
	}
	byDev := map[string][]want{}
	for _, b := range bills {
		for _, m := range b.Members {
			key := memberKey(m)
			from := s.Store.lastRoll(b.ID, key, now.Unix())
			if from == 0 {
				from = now.Unix() - int64(rollFirst)*86400
				from -= from % rollStep
			} else {
				from += rollStep
			}
			if from < end {
				byDev[m.Device] = append(byDev[m.Device], want{b.ID, m, from})
			}
		}
	}
	pollEvery, _, _ := s.settings()
	gap := int64(pollEvery/time.Second) * 5
	if gap < 600 {
		gap = 600
	}
	for dev, ws := range byDev {
		lo := ws[0].from
		for _, w := range ws {
			lo = min(lo, w.from)
		}
		smp := DataOnly(s.Store.Samples(dev, lo-2*rollStep, end+rollStep))
		if len(smp) == 0 {
			continue
		}
		for _, w := range ws {
			pts := rollBuckets(smp, w.m.Interface, w.from, end, gap)
			if err := s.Store.AppendRoll(w.bill, memberKey(w.m), pts); err != nil {
				core.Warnf("nms: billing rollup of %s %s: %v", w.m.Device, w.m.Interface, err)
			}
		}
	}
}

// rollMaybe starts rollBilling when it is due and not running.
func (s *Service) rollMaybe() {
	now := s.now()
	s.rollMu.Lock()
	if s.rolling || now.Sub(s.rollAt) < rollEvery {
		s.rollMu.Unlock()
		return
	}
	s.rolling, s.rollAt = true, now
	s.rollMu.Unlock()
	s.wg.Add(1)
	go func() {
		defer s.wg.Done()
		defer func() { s.rollMu.Lock(); s.rolling = false; s.rollMu.Unlock() }()
		s.rollBilling(now)
		if now.Sub(s.rollTidy) >= 24*time.Hour {
			s.rollTidy = now
			s.Store.tidyRoll(now)
		}
	}()
}

type rollState struct {
	rollMu   sync.Mutex
	rolling  bool
	rollAt   time.Time
	rollTidy time.Time
	billsFn  func() []core.Bill // tests
	repMu    sync.Mutex
	repAt    map[int]time.Time
	repCache map[int]*BillingReply
}

// answerBilling is this node's part of a report: the rollups of every interface of the bills, for the period.
func (s *Service) answerBilling(m queryMsg) map[string][]RollPoint {
	out := map[string][]RollPoint{}
	for _, b := range s.bills() {
		if m.Bill != "" && b.ID != m.Bill {
			continue
		}
		for _, mem := range b.Members {
			if pts := s.Store.Roll(b.ID, memberKey(mem), m.From, m.To); len(pts) > 0 {
				out[b.ID+"|"+memberKey(mem)] = pts
			}
		}
	}
	return out
}

// ── the report ──

// MemberFig is what one interface of a bill carried in the period.
type MemberFig struct {
	Device    string  `json:"device"`
	Interface string  `json:"interface"`
	Slots     int     `json:"slots"`
	AvgInBPS  float64 `json:"avg_in_bps"`
	AvgOutBPS float64 `json:"avg_out_bps"`
	In95BPS   float64 `json:"in95_bps"`
	Out95BPS  float64 `json:"out95_bps"`
	InBytes   float64 `json:"in_bytes"`
	OutBytes  float64 `json:"out_bytes"`
}

// BillReport is one bill for one period.
type BillReport struct {
	ID       string  `json:"id"`
	Name     string  `json:"name"`
	Customer string  `json:"customer,omitempty"`
	Kind     string  `json:"kind"`   // 95th or transfer
	Method   string  `json:"method"` // max, sum, in or out
	Currency string  `json:"currency,omitempty"`
	From     int64   `json:"from"` // the period: its first second, and the first second after it
	To       int64   `json:"to"`
	Open     bool    `json:"open"`     // the period has not ended
	Expected int     `json:"expected"` // the slots the period has had so far
	Slots    int     `json:"slots"`    // the slots anything is known of
	Coverage float64 `json:"coverage"` // percent
	// the traffic of all the interfaces together
	In95BPS   float64 `json:"in95_bps"`
	Out95BPS  float64 `json:"out95_bps"`
	PeakBPS   float64 `json:"peak_bps"` // the highest slot, by the bill's method
	AvgBPS    float64 `json:"avg_bps"`
	InBytes   float64 `json:"in_bytes"`
	OutBytes  float64 `json:"out_bytes"`
	TotalByte float64 `json:"total_bytes"` // by the bill's method
	// what is charged
	Billable95BPS float64     `json:"billable_bps"` // 95th: the percentile of the slots by the method
	CommitMbps    float64     `json:"commit_mbps,omitempty"`
	QuotaGB       float64     `json:"quota_gb,omitempty"`
	Fee           float64     `json:"fee,omitempty"`
	PerMbps       float64     `json:"per_mbps,omitempty"`
	PerGB         float64     `json:"per_gb,omitempty"`
	Used          float64     `json:"used"`   // Mb/s (95th) or GB (transfer) counted
	Over          float64     `json:"over"`   // of that, above the commit or the quota
	Charge        float64     `json:"charge"` // the fee and the overage
	Members       []MemberFig `json:"members"`
	Chart         []RollPoint `json:"chart,omitempty"`      // thinned, the highest of each stretch; in and out in bits a second
	ChartStep     int64       `json:"chart_step,omitempty"` // seconds one point stands for
}

// percentile95 is the nearest-rank 95th percentile: sorted, the value the 5 % highest are not counted above.
func percentile95(v []float64) float64 {
	if len(v) == 0 {
		return 0
	}
	s := append([]float64(nil), v...)
	sort.Float64s(s)
	i := int(math.Ceil(0.95*float64(len(s)))) - 1
	if i < 0 {
		i = 0
	}
	return s[i]
}

// mergeRolls joins what several nodes have of one interface: a slot more than one has is the average of theirs.
func mergeRolls(parts [][]RollPoint) []RollPoint {
	type acc struct{ in, out, n int64 }
	by := map[int64]*acc{}
	for _, p := range parts {
		for _, x := range p {
			a := by[x[0]]
			if a == nil {
				a = &acc{}
				by[x[0]] = a
			}
			a.in, a.out, a.n = a.in+x[1], a.out+x[2], a.n+1
		}
	}
	out := make([]RollPoint, 0, len(by))
	for t, a := range by {
		out = append(out, RollPoint{t, a.in / a.n, a.out / a.n})
	}
	sort.Slice(out, func(i, j int) bool { return out[i][0] < out[j][0] })
	return out
}

// ComputeBill works out a bill for a period from what the interfaces' rollups hold (by member key).  now is the time of the report: a
// period that has not ended is counted to it.
func ComputeBill(b core.Bill, from, to, now int64, per map[string][]RollPoint, withChart bool) BillReport {
	r := BillReport{ID: b.ID, Name: b.Name, Customer: b.Customer, Kind: b.Kind, Method: b.Method, Currency: b.Currency,
		From: from, To: to, Open: now < to, CommitMbps: b.CommitMbps, QuotaGB: b.QuotaGB, Fee: b.Fee, PerMbps: b.PerMbps, PerGB: b.PerGB}
	if r.Kind == "" {
		r.Kind = "95th"
	}
	if r.Method == "" {
		r.Method = "max"
	}
	upTo := min(now, to)
	if upTo > from {
		r.Expected = int((upTo - from) / rollStep)
	}
	type slot struct{ in, out float64 }
	slots := map[int64]*slot{}
	for _, m := range b.Members {
		f := MemberFig{Device: m.Device, Interface: m.Interface}
		var ins, outs []float64
		for _, p := range per[memberKey(m)] {
			if p[0] < from || p[0] >= to {
				continue
			}
			in, out := float64(p[1]), float64(p[2])
			ins, outs = append(ins, in), append(outs, out)
			f.AvgInBPS += in
			f.AvgOutBPS += out
			f.InBytes += in * rollStep / 8
			f.OutBytes += out * rollStep / 8
			a := slots[p[0]]
			if a == nil {
				a = &slot{}
				slots[p[0]] = a
			}
			a.in += in
			a.out += out
		}
		f.Slots = len(ins)
		if f.Slots > 0 {
			f.AvgInBPS /= float64(f.Slots)
			f.AvgOutBPS /= float64(f.Slots)
		}
		f.In95BPS, f.Out95BPS = percentile95(ins), percentile95(outs)
		r.Members = append(r.Members, f)
	}
	ts := make([]int64, 0, len(slots))
	for t := range slots {
		ts = append(ts, t)
	}
	sort.Slice(ts, func(i, j int) bool { return ts[i] < ts[j] })
	r.Slots = len(ts)
	if r.Expected > 0 {
		r.Coverage = math.Min(100, 100*float64(r.Slots)/float64(r.Expected))
	}
	count := func(a *slot) float64 {
		switch r.Method {
		case "in":
			return a.in
		case "out":
			return a.out
		case "sum":
			return a.in + a.out
		}
		return math.Max(a.in, a.out)
	}
	var ins, outs, billed []float64
	var sum float64
	for _, t := range ts {
		a := slots[t]
		ins, outs = append(ins, a.in), append(outs, a.out)
		c := count(a)
		billed = append(billed, c)
		sum += c
		r.PeakBPS = math.Max(r.PeakBPS, c)
		r.InBytes += a.in * rollStep / 8
		r.OutBytes += a.out * rollStep / 8
	}
	r.In95BPS, r.Out95BPS = percentile95(ins), percentile95(outs)
	r.Billable95BPS = percentile95(billed)
	if len(ts) > 0 {
		r.AvgBPS = sum / float64(len(ts))
	}
	r.TotalByte = sum * rollStep / 8
	r.Charge = b.Fee
	if r.Kind == "transfer" {
		r.Used = r.TotalByte / 1e9
		r.Over = math.Max(0, r.Used-b.QuotaGB)
		r.Charge += r.Over * b.PerGB
	} else {
		r.Used = r.Billable95BPS / 1e6
		r.Over = math.Max(0, r.Used-b.CommitMbps)
		r.Charge += r.Over * b.PerMbps
	}
	r.Charge = math.Round(r.Charge*100) / 100
	if withChart {
		var w int
		r.Chart, w = thinRoll(slots2points(ts, func(t int64) (float64, float64) { return slots[t].in, slots[t].out }), chartMax)
		r.ChartStep = int64(w) * rollStep
	}
	return r
}

func slots2points(ts []int64, get func(int64) (float64, float64)) []RollPoint {
	out := make([]RollPoint, len(ts))
	for i, t := range ts {
		in, o := get(t)
		out[i] = RollPoint{t, int64(in), int64(o)}
	}
	return out
}

// thinRoll keeps at most max points: the highest in and out of each stretch (a chart of a bill is about the peaks).
func thinRoll(pts []RollPoint, max int) ([]RollPoint, int) {
	if len(pts) <= max || max < 2 {
		return pts, 1
	}
	w := (len(pts) + max - 1) / max
	var out []RollPoint
	for i := 0; i < len(pts); i += w {
		e := min(i+w, len(pts))
		p := RollPoint{pts[i][0], 0, 0}
		for _, x := range pts[i:e] {
			p[1], p[2] = max64(p[1], x[1]), max64(p[2], x[2])
		}
		out = append(out, p)
	}
	return out, w
}

func max64(a, b int64) int64 {
	if a > b {
		return a
	}
	return b
}

// BillingReply is the answer to a report: every bill (or the one asked for) for the period that began ago periods back.
type BillingReply struct {
	Now    int64        `json:"now"`
	Ago    int          `json:"ago"`
	Bills  []BillReport `json:"bills"`
	Errors []NodeError  `json:"node_errors,omitempty"`
}

// Billing reports the bills (one, when bill is not empty) for the period ago periods before the current one, from every node's rollups.
// A list (no bill named) is kept for a minute; one bill, drawn with its chart, is asked for every time.
func (s *Service) Billing(ctx context.Context, bill string, ago int) BillingReply {
	if ago < 0 || ago > 60 {
		ago = 0
	}
	now := s.now()
	s.repMu.Lock()
	if bill == "" && s.repCache != nil {
		if c := s.repCache[ago]; c != nil && now.Sub(s.repAt[ago]) < reportLife {
			s.repMu.Unlock()
			return *c
		}
	}
	s.repMu.Unlock()
	bills := s.bills()
	var want []core.Bill
	for _, b := range bills {
		if bill == "" || b.ID == bill {
			want = append(want, b)
		}
	}
	rep := BillingReply{Now: now.Unix(), Ago: ago, Bills: []BillReport{}}
	if len(want) == 0 {
		return rep
	}
	// every bill has its own period (its start day), so the nodes are asked for the widest range that covers them all
	lo, hi := int64(math.MaxInt64), int64(0)
	periods := map[string][2]int64{}
	for _, b := range want {
		f, t := b.Period(now, ago)
		periods[b.ID] = [2]int64{f.Unix(), t.Unix()}
		lo, hi = min(lo, f.Unix()), max64(hi, t.Unix())
	}
	reps, errs := s.fan(ctx, queryMsg{Op: "billing", Bill: bill, From: lo, To: hi}, 3*queryTimeout)
	rep.Errors = errs
	parts := map[string][][]RollPoint{}
	for _, r := range reps {
		for k, pts := range r.Roll {
			parts[k] = append(parts[k], pts)
		}
	}
	for _, b := range want {
		per := map[string][]RollPoint{}
		for _, m := range b.Members {
			k := memberKey(m)
			per[k] = mergeRolls(parts[b.ID+"|"+k])
		}
		p := periods[b.ID]
		rep.Bills = append(rep.Bills, ComputeBill(b, p[0], p[1], now.Unix(), per, bill != ""))
	}
	if bill == "" && len(errs) == 0 {
		s.repMu.Lock()
		if s.repCache == nil {
			s.repCache, s.repAt = map[int]*BillingReply{}, map[int]time.Time{}
		}
		c := rep
		s.repCache[ago], s.repAt[ago] = &c, now
		s.repMu.Unlock()
	}
	return rep
}
