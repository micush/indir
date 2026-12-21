package nms

import (
	"indir/device"
	"maps"
	"slices"
	"time"
)

// Polling metrics: every poll keeps how long it took and how it went (Sample.Poll), failed polls too, and the snapshot keeps what
// each read took the last time it ran (Snapshot.Reads).  The device page's Polling tab draws them.

// PollSample is how one poll went.  OK is 2 when every read answered, 1 when some failed, 0 when the device did not answer.
type PollSample struct {
	MS   int64 `json:"ms"`
	OK   int   `json:"ok"`
	Late int64 `json:"late,omitempty"` // seconds after it was due
	// a summary of an hour's polls (history.go): how many, and how many failed, were partial or late
	N      int   `json:"n,omitempty"`
	Failed int   `json:"f,omitempty"`
	Part   int   `json:"p,omitempty"`
	LateN  int   `json:"ln,omitempty"`
	MaxMS  int64 `json:"mx,omitempty"`
}

// ReadStat is one read of a device, the last time it ran.
type ReadStat struct {
	MS int64 `json:"ms"`
	At int64 `json:"at"`
	// A line below a slow read: the requests to one path of the device that the read sent (N of them, Bytes of answer,
	// Bad that failed or were cut off), MS being all of them added and Max the slowest.  Read is the read it belongs to.
	Read  string `json:"read,omitempty"`
	N     int    `json:"n,omitempty"`
	Max   int64  `json:"max,omitempty"`
	Bytes int64  `json:"bytes,omitempty"`
	Bad   int    `json:"bad,omitempty"`
}

const (
	slowRead   = 3000 // ms: a read that took this long or more is broken down into the requests it sent
	slowShown  = 6    // how many requests (paths) are listed under one slow read
	callPrefix = " › "
)

// noteCalls puts, under each read of this poll that was slow, the paths it spent its time on (Snapshot.Reads, key "read › path").
// The lines a read had from its last run go away when it runs again (a read that is fast now has none); a read that did not run
// in this poll keeps its lines, as it keeps its own time.
func noteCalls(nu *Snapshot, ct *device.CallTimes) {
	ran := map[string]bool{}
	for k, r := range nu.Reads {
		if r.Read == "" && r.At == nu.At {
			ran[k] = true
		}
	}
	for k, r := range nu.Reads {
		if r.Read != "" && ran[r.Read] {
			delete(nu.Reads, k)
		}
	}
	add := map[string]ReadStat{}
	for k := range ran {
		if nu.Reads[k].MS < slowRead {
			continue
		}
		for _, c := range ct.Top(k, slowShown) {
			add[k+callPrefix+c.Path] = ReadStat{MS: c.MS, At: nu.At, Read: k, N: c.Calls, Max: c.MaxMS, Bytes: c.Bytes, Bad: c.Bad}
		}
	}
	maps.Copy(nu.Reads, add)
}

func pollOf(sn *Snapshot) *PollSample {
	ok := 2
	switch sn.Status {
	case "bad":
		ok = 0
	case "warn":
		if len(sn.Errors) > 0 { // amber for a stopped service alone is a complete poll
			ok = 1
		}
	}
	return &PollSample{MS: sn.DurationMS, OK: ok, Late: sn.LateS}
}

// hasData says whether a sample holds readings, and not only how the poll went.
func (x Sample) hasData() bool {
	return x.If != nil || x.CPU != nil || x.Mem != nil || x.Sens != nil || x.MemP != nil || x.Disk != nil || x.Probe != nil || x.Svc != nil || x.Port != nil
}

// DataOnly drops the samples that hold only how a poll went (a failed poll): the rates, gauges and billing are worked out from
// readings, as before those were kept.
func DataOnly(smp []Sample) []Sample {
	return slices.DeleteFunc(slices.Clone(smp), func(x Sample) bool { return !x.hasData() })
}

// PollSeries is the polls over time: seconds each took, and 100 or 0 for answered and for every read answered (averaged when the
// series is thinned, that is the percentage).
func PollSeries(smp []Sample) Series {
	out := Series{Values: map[string][]*float64{"seconds": {}, "answered": {}, "complete": {}}}
	pct := func(b bool) *float64 {
		v := 0.0
		if b {
			v = 100
		}
		return &v
	}
	for _, x := range smp {
		if x.Poll == nil {
			continue
		}
		sec := float64(x.Poll.MS) / 1000
		answered, complete := pct(x.Poll.OK > 0), pct(x.Poll.OK == 2)
		if n := float64(x.Poll.N); n > 0 { // an hour's polls
			*answered, *complete = 100*(n-float64(x.Poll.Failed))/n, 100*(n-float64(x.Poll.Failed+x.Poll.Part))/n
		}
		out.T = append(out.T, x.T)
		out.Values["seconds"] = append(out.Values["seconds"], &sec)
		out.Values["answered"] = append(out.Values["answered"], answered)
		out.Values["complete"] = append(out.Values["complete"], complete)
	}
	return out
}

// PollStats sums up the polls of a range.
type PollStats struct {
	Polls  int   `json:"polls"`
	Failed int   `json:"failed"` // no answer
	Part   int   `json:"part"`   // some reads failed
	Late   int   `json:"late"`
	AvgMS  int64 `json:"avg_ms"`
	P95MS  int64 `json:"p95_ms"`
	MaxMS  int64 `json:"max_ms"`
}

func StatsOfPolls(smp []Sample) PollStats {
	var st PollStats
	var ms []int64
	var sum, top int64
	for _, x := range smp {
		p := x.Poll
		if p == nil {
			continue
		}
		if p.N > 0 { // an hour's polls: the percentile is then of the hourly averages
			st.Polls, st.Failed, st.Part, st.Late = st.Polls+p.N, st.Failed+p.Failed, st.Part+p.Part, st.Late+p.LateN
			ms = append(ms, p.MS)
			sum += p.MS * int64(p.N)
			top = max(top, p.MaxMS)
			continue
		}
		st.Polls++
		switch p.OK {
		case 0:
			st.Failed++
		case 1:
			st.Part++
		}
		if p.Late > 0 {
			st.Late++
		}
		ms = append(ms, p.MS)
		sum += p.MS
	}
	if len(ms) > 0 {
		slices.Sort(ms)
		st.AvgMS, st.MaxMS = sum/int64(st.Polls), max(top, ms[len(ms)-1])
		st.P95MS = ms[(len(ms)*95+99)/100-1]
	}
	return st
}

// readTimer times the reads of one poll: start ends the read before it, stop the last one.
func readTimer(nu *Snapshot) (start func(string), stop func()) {
	reads := make(map[string]ReadStat, len(nu.Reads)+8) // a new map: the one carried over belongs to the snapshot before
	for k, v := range nu.Reads {
		reads[k] = v
	}
	nu.Reads = reads
	cur, t0 := "", time.Time{}
	stop = func() {
		if cur != "" {
			reads[cur] = ReadStat{MS: time.Since(t0).Milliseconds(), At: nu.At}
			cur = ""
		}
	}
	start = func(what string) {
		stop()
		cur, t0 = what, time.Now()
	}
	return start, stop
}
