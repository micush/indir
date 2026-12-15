package nms

// Long history.  A device's samples are kept at full detail for nms_keep_days.  Each day before today is also summarized to one
// sample an hour, series/<device>/<day>.hour.gz, which is what a chart of a long range reads, and all that is left of a day older
// than nms_keep_days; those are kept for nms_history_days.

import (
	"compress/gzip"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

const (
	coarseSpan = 31 * 86400 // a wider range is read an hour at a time
	hourExt    = ".hour.gz"
)

// Coarse says whether from..to is answered with a sample an hour: it is long, or it starts before what is kept at full detail.
func (s *Service) Coarse(from, to int64) bool {
	_, _, keep := s.settings()
	return to-from > coarseSpan || from < s.now().Unix()-int64(keep)*86400
}

// hourly makes one sample of each hour's (smp oldest first).  The interface counters are those of the first poll of the hour
// that has them (they only count up, so the rate from one hour to the next is that hour's average); readings are averaged; a
// port is -1 (not answering) when it did not accept in most of the hour's polls, else its average connect time; the uptime is
// the last one; how the polls went is counted.
func hourly(smp []Sample) []Sample {
	var out []Sample
	for i := 0; i < len(smp); {
		j := i + 1
		for j < len(smp) && smp[j].T/3600 == smp[i].T/3600 {
			j++
		}
		out = append(out, summarize(smp[i:j]))
		i = j
	}
	return out
}

type mean struct {
	sum float64
	n   int
}

func (m *mean) add(v float64) { m.sum, m.n = m.sum+v, m.n+1 }
func (m mean) ptr() *float64 {
	if m.n == 0 {
		return nil
	}
	v := m.sum / float64(m.n)
	return &v
}

func meanPtr(l []Sample, pick func(Sample) *float64) *float64 {
	var m mean
	for _, x := range l {
		if v := pick(x); v != nil {
			m.add(*v)
		}
	}
	return m.ptr()
}

func meanMap(l []Sample, pick func(Sample) map[string]float64) map[string]float64 {
	sums := map[string]*mean{}
	for _, x := range l {
		for k, v := range pick(x) {
			if sums[k] == nil {
				sums[k] = &mean{}
			}
			sums[k].add(v)
		}
	}
	if len(sums) == 0 {
		return nil
	}
	out := make(map[string]float64, len(sums))
	for k, m := range sums {
		out[k] = *m.ptr()
	}
	return out
}

func summarize(l []Sample) Sample {
	s := Sample{T: l[0].T, Node: l[0].Node}
	for _, x := range l {
		if x.If != nil {
			s.T, s.Node, s.If = x.T, x.Node, x.If
			break
		}
	}
	s.CPU = meanPtr(l, func(x Sample) *float64 { return x.CPU })
	s.Mem = meanPtr(l, func(x Sample) *float64 { return x.Mem })
	s.Sens = meanMap(l, func(x Sample) map[string]float64 { return x.Sens })
	s.MemP = meanMap(l, func(x Sample) map[string]float64 { return x.MemP })
	s.Disk = meanMap(l, func(x Sample) map[string]float64 { return x.Disk })
	s.Svc = meanMap(l, func(x Sample) map[string]float64 { return x.Svc })

	type port struct {
		open mean
		shut int
	}
	ports := map[string]*port{}
	probes := map[string][]ProbeSample{}
	for _, x := range l {
		if x.Up != nil {
			s.Up = x.Up
		}
		for k, v := range x.Port {
			if ports[k] == nil {
				ports[k] = &port{}
			}
			if v < 0 {
				ports[k].shut++
			} else {
				ports[k].open.add(v)
			}
		}
		for k, v := range x.Probe {
			probes[k] = append(probes[k], v)
		}
	}
	if len(ports) > 0 {
		s.Port = map[string]float64{}
		for k, p := range ports {
			if p.shut > p.open.n {
				s.Port[k] = -1
			} else if v := p.open.ptr(); v != nil {
				s.Port[k] = *v
			}
		}
	}
	for k, pl := range probes {
		var rtt, loss, jit, mos mean
		bad, state, badState := 0, "", ""
		for _, p := range pl {
			for _, f := range []struct {
				v *float64
				m *mean
			}{{p.RTT, &rtt}, {p.Loss, &loss}, {p.Jit, &jit}, {p.MOS, &mos}} {
				if f.v != nil {
					f.m.add(*f.v)
				}
			}
			if p.State != "" && p.State != "ok" {
				bad, badState = bad+1, p.State
			} else {
				state = p.State
			}
		}
		if bad*2 > len(pl) {
			state = badState
		}
		if s.Probe == nil {
			s.Probe = map[string]ProbeSample{}
		}
		s.Probe[k] = ProbeSample{RTT: rtt.ptr(), Loss: loss.ptr(), Jit: jit.ptr(), MOS: mos.ptr(), State: state}
	}

	var p PollSample
	var ms int64
	for _, x := range l {
		q := x.Poll
		if q == nil {
			continue
		}
		n, failed, part, late, most := 1, 0, 0, 0, q.MS
		switch {
		case q.N > 0: // already a summary
			n, failed, part, late, most = q.N, q.Failed, q.Part, q.LateN, max(q.MaxMS, q.MS)
		default:
			if q.OK == 0 {
				failed = 1
			}
			if q.OK == 1 {
				part = 1
			}
			if q.Late > 0 {
				late = 1
			}
		}
		p.N, p.Failed, p.Part, p.LateN, p.MaxMS = p.N+n, p.Failed+failed, p.Part+part, p.LateN+late, max(p.MaxMS, most)
		ms += q.MS * int64(n)
	}
	if p.N > 0 {
		p.MS, p.OK = ms/int64(p.N), 2
		s.Poll = &p
	}
	return s
}

// thinSamples keeps samples at least minGap seconds apart, as readSamples does with a day's file.
func thinSamples(l []Sample, from, to, minGap int64, noIf bool) []Sample {
	var out []Sample
	var kept int64
	have := false
	for _, x := range l {
		if x.T < from || x.T > to || minGap > 0 && have && x.T >= kept && x.T < kept+minGap {
			continue
		}
		if x.If != nil {
			kept, have = x.T, true
		}
		if noIf {
			x.If = nil
		}
		out = append(out, x)
	}
	return out
}

const allTime = int64(1) << 62

func modTime(p string) time.Time {
	if st, err := os.Stat(p); err == nil {
		return st.ModTime()
	}
	return time.Time{}
}

// daySamples reads one day of a device (base is series/<device>/<day>) at full detail, or an hour at a time when coarse.  A day
// that has only one of the two kinds is answered with that one.
func daySamples(base string, from, to, minGap int64, noIf, coarse bool) []Sample {
	raw, rawGz, hour := base+".jsonl", base+".jsonl.gz", base+hourExt
	newest := modTime(raw)
	if t := modTime(rawGz); t.After(newest) {
		newest = t
	}
	hourAt := modTime(hour)
	switch {
	case !hourAt.IsZero() && (newest.IsZero() || coarse && !newest.After(hourAt)):
		return readSamples(hour, from, to, minGap, noIf)
	case coarse: // today, or a day not summarized yet: made now
		all := append(readSamples(rawGz, 0, allTime, 0, false), readSamples(raw, 0, allTime, 0, false)...)
		sort.SliceStable(all, func(i, j int) bool { return all[i].T < all[j].T })
		return thinSamples(hourly(all), from, to, minGap, noIf)
	}
	return append(readSamples(raw, from, to, minGap, noIf), readSamples(rawGz, from, to, minGap, noIf)...)
}

func writeHour(path string, smp []Sample) error {
	tmp := path + ".tmp"
	f, err := os.OpenFile(tmp, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o640)
	if err != nil {
		return err
	}
	gz := gzip.NewWriter(f)
	enc := json.NewEncoder(gz)
	for _, x := range smp {
		if err = enc.Encode(x); err != nil {
			break
		}
	}
	err = errors.Join(err, gz.Close(), f.Close())
	if err != nil {
		os.Remove(tmp)
		return err
	}
	return os.Rename(tmp, path)
}

// Summarize writes the hourly file of every day before today that has none, or has gained samples since.  It takes no lock:
// nothing writes to those days but a late append just after midnight, which the next run picks up.  It must not run at the
// same time as Tidy (which compresses and removes the files it reads).
func (s *Store) Summarize() error {
	today := s.now().UTC().Format("2006-01-02")
	files, err := filepath.Glob(filepath.Join(s.dir, "series", "*", "*.jsonl*"))
	if err != nil {
		return err
	}
	done := map[string]bool{}
	var errs []error
	for _, p := range files {
		name := filepath.Base(p)
		day := strings.TrimSuffix(strings.TrimSuffix(name, ".gz"), ".jsonl")
		base := filepath.Join(filepath.Dir(p), day)
		if day >= today || done[base] {
			continue
		}
		done[base] = true
		newest := modTime(base + ".jsonl")
		if t := modTime(base + ".jsonl.gz"); t.After(newest) {
			newest = t
		}
		if at := modTime(base + hourExt); !at.IsZero() && !newest.After(at) {
			continue
		}
		all := append(readSamples(base+".jsonl.gz", 0, allTime, 0, false), readSamples(base+".jsonl", 0, allTime, 0, false)...)
		sort.SliceStable(all, func(i, j int) bool { return all[i].T < all[j].T })
		if len(all) > 0 {
			errs = append(errs, writeHour(base+hourExt, hourly(all)))
		}
	}
	return errors.Join(errs...)
}
