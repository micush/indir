package nms

// The chart history is kept on two nodes: the one that polls a device and the one ReplicaOf names, which is handed each new sample
// (replica.go).  What was polled before a node was rebuilt, or while it was away for longer than the outbox holds, is on the other one
// only, and gone with it.  So each node looks now and then at what the others hold of the devices it keeps, and fetches the days it
// lacks.
//
// A day is a file of samples, one to a line.  Every node counts the samples of its days (dayIndex: a file is read again only when it
// changed) and tells the counts when asked (the op "days").  A node with fewer of a day than another fetches that day (the op "day")
// and puts the two together by the time and the node of each sample: nothing it has is lost, nothing is there twice, and it is the
// same whichever way it goes and however often.  A day that two other nodes hold already is safe and is not fetched.

import (
	"bufio"
	"bytes"
	"compress/gzip"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
	"syscall"
	"time"

	"indir/internal/cluster"
	"indir/internal/core"
)

const (
	refillFirst  = 3 * time.Minute  // after the start: the polling and the pages come first
	refillNew    = 2 * time.Minute  // the same in the first half hour: the nodes that started together are done counting soon
	refillSoon   = 10 * time.Minute // while something is missing, or a node could not say what it holds
	refillEvery  = time.Hour        // once all is here
	refillPause  = 50 * time.Millisecond
	refillFree   = 1 << 30 // bytes that stay free on the disk
	refillFreePc = 5       // and percent
	dayMaxBytes  = 1 << 30 // a day's samples, unpacked: more than this is not a day of samples
)

// dayCount is how many samples a node has of a day of a device, and whether they are the hourly ones only (a day past full detail).
type dayCount struct {
	N    int  `json:"n"`
	Hour bool `json:"h,omitempty"`
}

type dayEntry struct {
	Sig string `json:"s"` // the files' times and sizes when they were counted
	dayCount
}

// dayIndex is what this node holds, by "device/day".
type dayIndex struct {
	mu    sync.Mutex
	m     map[string]dayEntry
	ready bool // counted once through since the start
}

// CopiesStatus is how the last look at the other nodes went.
type CopiesStatus struct {
	At       int64    `json:"at"`                // when it ended (0: not looked yet)
	Running  bool     `json:"running,omitempty"` // copying now
	Devices  int      `json:"devices"`           // the devices this node keeps the history of
	Missing  int      `json:"missing"`           // days that another node has more of, still to be copied
	Copied   int      `json:"copied"`            // days copied since the start
	Unasked  []string `json:"unasked,omitempty"` // nodes that could not say what they hold
	Problem  string   `json:"problem,omitempty"` // why copying stopped
	OneCopy  bool     `json:"one_copy,omitempty"`
	NoOthers bool     `json:"no_others,omitempty"` // not in a cluster
}

var dayRE = regexp.MustCompile(`^\d{4}-\d{2}-\d{2}$`)

// sampleKey is what makes a line of a day's file one sample: its time, and the node that took it.
type sampleID struct {
	t    int64
	node string
}

func lineID(b []byte) (sampleID, bool) {
	t, ok := lineTime(b)
	if !ok {
		return sampleID{}, false
	}
	i := bytes.IndexAny(b, ",}")
	if rest, has := bytes.CutPrefix(b[i:], []byte(`,"n":"`)); has {
		if e := bytes.IndexByte(rest, '"'); e >= 0 {
			return sampleID{t, string(rest[:e])}, true
		}
	}
	return sampleID{t, ""}, true
}

// eachLine calls fn with every line of r that is a sample (not a copy: it is good until fn returns).
func eachLine(r io.Reader, fn func(id sampleID, line []byte)) error {
	sc := bufio.NewScanner(io.LimitReader(r, dayMaxBytes))
	sc.Buffer(make([]byte, 0, 1<<16), 64<<20)
	for sc.Scan() {
		if id, ok := lineID(sc.Bytes()); ok && sc.Bytes()[len(sc.Bytes())-1] == '}' { // a line cut short by a crash is no sample
			fn(id, sc.Bytes())
		}
	}
	return sc.Err()
}

func eachLineOf(path string, fn func(id sampleID, line []byte)) error {
	f, err := os.Open(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	defer f.Close()
	if !strings.HasSuffix(path, ".gz") {
		return eachLine(f, fn)
	}
	gz, err := gzip.NewReader(f)
	if err != nil {
		return err
	}
	defer gz.Close()
	return eachLine(gz, fn)
}

func fileSig(paths ...string) string {
	var b strings.Builder
	for _, p := range paths {
		if fi, err := os.Stat(p); err == nil {
			fmt.Fprintf(&b, "%d:%d;", fi.ModTime().UnixNano(), fi.Size())
		} else {
			b.WriteString("-;")
		}
	}
	return b.String()
}

func (s *Store) dayBase(dev, day string) (string, bool) {
	dev, ok := devKey(dev)
	if !ok || !dayRE.MatchString(day) {
		return "", false
	}
	return filepath.Join(s.dir, "series", dev, day), true
}

// countDay counts the samples of a day (each once).
func countDay(base string) (dayCount, error) {
	seen := map[sampleID]bool{}
	for _, x := range []string{".jsonl.gz", ".jsonl"} {
		if err := eachLineOf(base+x, func(id sampleID, _ []byte) { seen[id] = true }); err != nil {
			return dayCount{}, err
		}
	}
	if len(seen) > 0 {
		return dayCount{N: len(seen)}, nil
	}
	n := 0
	err := eachLineOf(base+hourExt, func(sampleID, []byte) { n++ })
	return dayCount{N: n, Hour: true}, err
}

// updateIndex counts the days whose files changed since they were counted.
func (s *Store) updateIndex(ctx context.Context) error {
	s.days.mu.Lock()
	if s.days.m == nil {
		s.days.m = map[string]dayEntry{}
		if b, err := os.ReadFile(filepath.Join(s.dir, "daycounts.json")); err == nil {
			if json.Unmarshal(b, &s.days.m) != nil || s.days.m == nil {
				s.days.m = map[string]dayEntry{}
			}
		}
	}
	s.days.mu.Unlock()
	devs, err := os.ReadDir(filepath.Join(s.dir, "series"))
	if err != nil {
		return err
	}
	here, changed := map[string]bool{}, false
	for _, d := range devs {
		if !d.IsDir() {
			continue
		}
		files, _ := os.ReadDir(filepath.Join(s.dir, "series", d.Name()))
		for _, f := range files {
			day, _, _ := strings.Cut(f.Name(), ".")
			key := d.Name() + "/" + day
			if here[key] || !dayRE.MatchString(day) {
				continue
			}
			here[key] = true
			if ctx.Err() != nil {
				return ctx.Err()
			}
			base := filepath.Join(s.dir, "series", d.Name(), day)
			sig := fileSig(base+".jsonl", base+".jsonl.gz", base+hourExt)
			s.days.mu.Lock()
			old, ok := s.days.m[key]
			s.days.mu.Unlock()
			if ok && old.Sig == sig {
				continue
			}
			c, err := countDay(base)
			if err != nil { // a damaged file: what could be read of it does not count, and another node's copy mends it
				core.Warnf("nms: chart history: %s of %s could not be read: %v", day, d.Name(), err)
				c = dayCount{}
			}
			s.days.mu.Lock()
			s.days.m[key] = dayEntry{Sig: sig, dayCount: c}
			s.days.mu.Unlock()
			changed = true
		}
	}
	s.days.mu.Lock()
	defer s.days.mu.Unlock()
	for k := range s.days.m {
		if !here[k] {
			delete(s.days.m, k)
			changed = true
		}
	}
	s.days.ready = true
	if changed {
		if b, err := json.Marshal(s.days.m); err == nil {
			_ = core.WriteAtomic(filepath.Join(s.dir, "daycounts.json"), b, 0o640)
		}
	}
	return nil
}

// daysOf is what is counted of these devices, by device and day; ok is false until all was counted once.
func (s *Store) daysOf(devs []string) (out map[string]map[string]dayCount, ok bool) {
	want := make(map[string]bool, len(devs))
	for _, d := range devs {
		want[d] = true
	}
	out = map[string]map[string]dayCount{}
	s.days.mu.Lock()
	defer s.days.mu.Unlock()
	for k, e := range s.days.m {
		dev, day, _ := strings.Cut(k, "/")
		if !want[dev] || e.N == 0 {
			continue
		}
		if out[dev] == nil {
			out[dev] = map[string]dayCount{}
		}
		out[dev][day] = e.dayCount
	}
	return out, s.days.ready
}

// dayBlob is a day's file for another node, gzipped: the samples, or the hourly ones when they are all that is left.
func (s *Store) dayBlob(dev, day string) ([]byte, bool, error) {
	base, ok := s.dayBase(dev, day)
	if !ok {
		return nil, false, errors.New("no such day")
	}
	var out bytes.Buffer
	zw := gzip.NewWriter(&out)
	n := 0
	put := func(_ sampleID, line []byte) { zw.Write(line); zw.Write([]byte{'\n'}); n++ }
	for _, x := range []string{".jsonl.gz", ".jsonl"} {
		if err := eachLineOf(base+x, put); err != nil {
			return nil, false, err
		}
	}
	hour := n == 0
	if hour {
		if err := eachLineOf(base+hourExt, put); err != nil {
			return nil, false, err
		}
	}
	if err := zw.Close(); err != nil {
		return nil, false, err
	}
	if n == 0 {
		return nil, false, errors.New("nothing of that day")
	}
	return out.Bytes(), hour, nil
}

// mergeDay adds another node's samples of a day to this node's.  What is here stays; the file is written whole beside the old one and
// put in its place, so a crash leaves the one or the other.  It returns how many samples were new.
func (s *Store) mergeDay(dev, day string, blob []byte, hour bool) (int, error) {
	base, ok := s.dayBase(dev, day)
	if !ok {
		return 0, errors.New("no such day")
	}
	start, err := time.Parse("2006-01-02", day)
	if err != nil {
		return 0, err
	}
	zr, err := gzip.NewReader(bytes.NewReader(blob))
	if err != nil {
		return 0, err
	}
	type rec struct {
		id   sampleID
		line []byte
	}
	var recs []rec
	seen := map[sampleID]bool{}
	take := func(id sampleID, line []byte) {
		if !seen[id] {
			seen[id] = true
			recs = append(recs, rec{id, bytes.Clone(line)})
		}
	}
	var got []rec // of the other node: only what is of that day and whole
	if err := eachLine(zr, func(id sampleID, line []byte) {
		if id.t >= start.Unix() && id.t < start.Unix()+86400 && json.Valid(line) {
			got = append(got, rec{id, bytes.Clone(line)})
		}
	}); err != nil {
		return 0, fmt.Errorf("the other node's copy is damaged: %v", err)
	}
	today := day >= s.now().UTC().Format("2006-01-02")
	s.mu.Lock() // Append may be writing this very day
	defer s.mu.Unlock()
	if hour {
		for _, x := range []string{".jsonl.gz", ".jsonl", hourExt} {
			if _, err := os.Stat(base + x); err == nil {
				return 0, nil // something of that day is here: hours are not mixed into it
			}
		}
	} else {
		for _, x := range []string{".jsonl.gz", ".jsonl"} {
			if err := eachLineOf(base+x, take); err != nil && x == ".jsonl" {
				return 0, err // (a damaged .gz gives what could be read of it: the other node's copy makes it whole)
			}
		}
	}
	mine := len(recs)
	for _, r := range got {
		take(r.id, r.line)
	}
	added := len(recs) - mine
	if added == 0 {
		return 0, nil
	}
	sort.SliceStable(recs, func(i, j int) bool { return recs[i].id.t < recs[j].id.t })
	if err := os.MkdirAll(filepath.Dir(base), 0o750); err != nil {
		return 0, err
	}
	tmp := filepath.Join(s.dir, "refill.tmp")
	f, err := os.OpenFile(tmp, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o640)
	if err != nil {
		return 0, err
	}
	bw := bufio.NewWriterSize(f, 1<<16)
	var w io.Writer = bw
	var zw *gzip.Writer
	if !today {
		zw = gzip.NewWriter(bw)
		w = zw
	}
	for _, r := range recs {
		if _, err = w.Write(append(r.line, '\n')); err != nil {
			break
		}
	}
	if zw != nil {
		err = errors.Join(err, zw.Close())
	}
	err = errors.Join(err, bw.Flush(), f.Sync(), f.Close())
	if err != nil {
		os.Remove(tmp)
		return 0, err
	}
	switch {
	case hour:
		return added, os.Rename(tmp, base+hourExt)
	case today: // still written to, as text
		if err := os.Rename(tmp, base+".jsonl"); err != nil {
			return 0, err
		}
		_ = os.Remove(base + ".jsonl.gz") // its samples are in the other now
	default:
		if err := os.Rename(tmp, base+".jsonl.gz"); err != nil {
			return 0, err
		}
		_ = os.Remove(base + ".jsonl")
	}
	return added, nil
}

// dayWant is a day to fetch, and from which node.
type dayWant struct {
	dev, day string
	from     int // the index of the node among those that answered
	short    int // how many samples more it has
}

// wantDays compares what this node holds with what the others do.
func wantDays(mine map[string]map[string]dayCount, theirs []map[string]map[string]dayCount, today string) []dayWant {
	var out []dayWant
	type dd struct{ dev, day string }
	seen := map[dd]bool{}
	for _, t := range theirs {
		for dev, days := range t {
			for day := range days {
				k := dd{dev, day}
				if seen[k] || day > today {
					continue
				}
				seen[k] = true
				// the best copy among the others: full detail before hours, then the most samples; and how many have as much
				best, at, holders := dayCount{}, -1, 0
				for i, o := range theirs {
					c, ok := o[dev][day]
					switch {
					case !ok:
					case at < 0 || best.Hour && !c.Hour || best.Hour == c.Hour && c.N > best.N:
						best, at, holders = c, i, 1
					case c == best:
						holders++
					}
				}
				have := mine[dev][day]
				short := best.N - have.N
				switch {
				case at < 0 || holders >= 2: // two others have it: it is safe
					continue
				case best.Hour && have.N > 0: // hours only, and something of that day is here
					continue
				case have.Hour && !best.Hour: // only the hours are here
					if have.N > 0 {
						short = best.N
					}
				}
				if short <= 0 || day == today && short <= max(10, best.N/20) { // today's are on their way in small batches
					continue
				}
				out = append(out, dayWant{dev, day, at, short})
			}
		}
	}
	// the newest days first, those are looked at most
	sort.Slice(out, func(i, j int) bool {
		if out[i].day != out[j].day {
			return out[i].day > out[j].day
		}
		return out[i].dev < out[j].dev
	})
	return out
}

// roomFor says whether the disk under dir can take more history.
func roomFor(dir string) (bool, string) {
	var st syscall.Statfs_t
	if err := syscall.Statfs(dir, &st); err != nil || st.Blocks == 0 {
		return true, ""
	}
	avail := st.Bavail * uint64(st.Bsize)
	total := (st.Blocks-st.Bfree)*uint64(st.Bsize) + avail
	if avail < refillFree || avail*100 < total*refillFreePc {
		return false, fmt.Sprintf("the disk is nearly full (%.1f GB free)", float64(avail)/(1<<30))
	}
	return true, ""
}

// keeps are the devices this node keeps the history of: it polls them, or it is their second node.
func (s *Service) keeps() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []string
	for d, o := range s.owner {
		if s.selfID != "" && (o == s.selfID || s.copyOf[d] == s.selfID) {
			out = append(out, d)
		}
	}
	sort.Strings(out)
	return out
}

// askPeer is one question to one node (a test answers in its place).
func (s *Service) askPeer(ctx context.Context, p cluster.ClusterPeer, m queryMsg, to time.Duration) (queryReply, error) {
	if s.askDay != nil {
		return s.askDay(ctx, p, m)
	}
	var r queryReply
	err := s.cl.CallRetry(ctx, p, "POST", "/cluster/nms/query", m, &r, to)
	return r, err
}

// CopiesStatus is how the history's second copies stand on this node.
func (s *Service) CopiesStatus() CopiesStatus {
	s.refillMu.Lock()
	defer s.refillMu.Unlock()
	return s.refill
}

func (s *Service) setCopies(fn func(*CopiesStatus)) {
	s.refillMu.Lock()
	fn(&s.refill)
	s.refillMu.Unlock()
}

// refillLoop looks at the other nodes' history from time to time.
func (s *Service) refillLoop(ctx context.Context) {
	t := time.NewTimer(refillFirst)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
		next := refillEvery
		if !s.refillOnce(ctx, s.otherPeers()) {
			next = refillSoon
			if s.now().Sub(s.started) < 30*time.Minute {
				next = refillNew
			}
		}
		t.Reset(next)
	}
}

// refillOnce is one look: it counts, asks, and fetches what is missing.  It says whether all is here now.
func (s *Service) refillOnce(ctx context.Context, peers []cluster.ClusterPeer) bool {
	s.histMu.Lock()
	err := s.Store.updateIndex(ctx)
	s.histMu.Unlock()
	if err != nil {
		if ctx.Err() == nil {
			core.Warnf("nms: chart history: counting what is here: %v", err)
		}
		return false
	}
	devs := s.keeps()
	st := CopiesStatus{Devices: len(devs), OneCopy: s.copies() < 2, NoOthers: len(peers) == 0}
	end := func() {
		st.At = s.now().Unix()
		s.setCopies(func(c *CopiesStatus) { st.Copied = c.Copied; *c = st })
	}
	if st.OneCopy || st.NoOthers || len(devs) == 0 {
		end()
		return !(len(devs) == 0 && !st.NoOthers) // the assignment is not made yet: look again soon
	}
	var from []cluster.ClusterPeer
	var theirs []map[string]map[string]dayCount
	for _, p := range peers {
		r, err := s.askPeer(ctx, p, queryMsg{Op: "days", Devs: devs}, 30*time.Second)
		if err != nil || !r.Done { // it does not answer, is still counting, or runs an older version
			st.Unasked = append(st.Unasked, core.FirstNonEmpty(p.Addr, p.NodeID))
			continue
		}
		from, theirs = append(from, p), append(theirs, r.Days)
	}
	if ctx.Err() != nil {
		return false
	}
	mine, _ := s.Store.daysOf(devs)
	want := wantDays(mine, theirs, s.now().UTC().Format("2006-01-02"))
	st.Missing = len(want)
	if len(want) > 0 {
		n := map[string]bool{}
		for _, w := range want {
			n[w.dev] = true
		}
		core.Infof("nms: chart history: %d day(s) of %d device(s) are more complete on another node: copying them here", len(want), len(n))
	}
	bad := map[int]int{}
	copied, samples := 0, 0
	for i, w := range want {
		if i == 0 || i%20 == 0 {
			left := len(want) - copied
			s.setCopies(func(c *CopiesStatus) {
				c.Running, c.Missing, c.Devices, c.Problem, c.Unasked = true, left, st.Devices, "", st.Unasked
			})
			if ok, why := roomFor(s.Store.dir); !ok {
				st.Problem = why
				core.Warnf("nms: chart history: copying stopped, %s; %d day(s) are still on one node only", why, left)
				break
			}
		}
		if bad[w.from] >= 3 { // it went away: the rest of its days wait for the next look
			continue
		}
		r, err := s.askPeer(ctx, from[w.from], queryMsg{Op: "day", Device: w.dev, Day: w.day}, time.Minute)
		if ctx.Err() != nil {
			return false
		}
		if err == nil && r.Err != "" {
			err = errors.New(r.Err)
		} else if err != nil {
			bad[w.from]++
		}
		added := 0
		if err == nil {
			s.histMu.Lock() // not while the days are summarized and tidied
			added, err = s.Store.mergeDay(w.dev, w.day, r.Blob, r.Hour)
			s.histMu.Unlock()
		}
		if err != nil {
			core.Warnf("nms: chart history: %s of %s from %s: %v", w.day, w.dev, from[w.from].Addr, err)
			st.Problem = err.Error()
			continue
		}
		copied++
		samples += added
		s.setCopies(func(c *CopiesStatus) { c.Copied++ })
		select {
		case <-ctx.Done():
			return false
		case <-time.After(refillPause):
		}
	}
	st.Missing = len(want) - copied
	if copied > 0 {
		s.histMu.Lock()
		if err := s.Store.Summarize(); err != nil { // the hours of the days that came
			core.Warnf("nms: summarizing the history: %v", err)
		}
		err := s.Store.updateIndex(ctx)
		s.histMu.Unlock()
		if err != nil {
			return false
		}
		core.Infof("nms: chart history: %d day(s) copied (%d samples)%s", copied, samples,
			map[bool]string{true: "; all that the other nodes have of this node's devices is here now", false: ""}[st.Missing == 0 && len(st.Unasked) == 0])
	}
	end()
	return st.Missing == 0 && len(st.Unasked) == 0
}
