package nms

import (
	"bufio"
	"bytes"
	"compress/gzip"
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
	"time"

	"indir/device"
)

// What a node keeps, under <state>/nms:
//
//	snap/<device>.json            the latest snapshot of each device this node polled (what the device said, last time)
//	series/<device>/<day>.jsonl   one Sample a line, for the counters, the health and the probes; days before today are gzipped
//	series/<device>/<day>.hour.gz  the same day, a Sample an hour (history.go)
//	events.jsonl, events.1.jsonl  what changed (Event), newest last; the file is turned over at eventsMaxBytes
//
// Each node keeps only what it polled itself.  A query asks every node and merges (cluster.go), so a device that moved from one
// node to another reads as one history.

// Sample is one round of a device's fast reads.  If is by interface name: [in octets, out octets, in packets, out packets,
// in errors, out errors, in discards, out discards, oper (1 up, 0 down, -1 not known), speed in Mb/s] (counters as the device
// gave them; the rates are worked out when asked).  Mem is the highest used percent of the memory pools.  Sens is the readings
// of the sensors that have one, by name.  Probe is by probe ID.
type Sample struct {
	T     int64                  `json:"t"`
	Node  string                 `json:"n,omitempty"`
	If    IfCounters             `json:"if,omitempty"`
	CPU   *float64               `json:"cpu,omitempty"`
	Mem   *float64               `json:"mem,omitempty"`
	Sens  map[string]float64     `json:"sens,omitempty"`
	MemP  map[string]float64     `json:"memp,omitempty"` // each memory's use (%), by name (v32)
	Disk  map[string]float64     `json:"disk,omitempty"` // each file system's use (%), by name (v32)
	Probe map[string]ProbeSample `json:"probe,omitempty"`
	Up    *float64               `json:"up,omitempty"`   // the device's uptime in seconds as of this round (v79)
	Svc   map[string]float64     `json:"svc,omitempty"`  // each watched service: 1 running, 0 not (v78)
	Port  map[string]float64     `json:"port,omitempty"` // each port tested (by number): the connect time in ms, -1 when it did not accept
	Poll  *PollSample            `json:"poll,omitempty"` // how the poll went, kept for failed polls too (pollmetrics.go)
}

// ProbeSample is a probe's result in one round.
type ProbeSample struct {
	RTT   *float64 `json:"r,omitempty"`
	Loss  *float64 `json:"l,omitempty"`
	Jit   *float64 `json:"j,omitempty"`
	MOS   *float64 `json:"m,omitempty"`
	State string   `json:"s,omitempty"`
}

// Snapshot is the latest state of a device as the node that polls it knows it.  Each part has the time it was read (unix
// seconds); a part that has not been read yet is empty.  Errors are the reads that failed in the latest round, by read.
type Snapshot struct {
	Device       string               `json:"device"`
	Node         string               `json:"node"`
	At           int64                `json:"at"`
	Status       string               `json:"status"` // ok, warn (some reads failed), bad (none answered)
	Detail       string               `json:"detail,omitempty"`
	DurationMS   int64                `json:"duration_ms,omitempty"`
	Packed       *Packed              `json:"packed,omitempty"`   // the interfaces' properties and the routes' raw entries, gzipped (see pack.go)
	Light        bool                 `json:"light,omitempty"`    // a copy that went without its long tables (too big for one message)
	LateS        int64                `json:"late_s,omitempty"`   // how long after it was due the poll started (0: on time)
	LateOwn      bool                 `json:"late_own,omitempty"` // late because the poll before it was still running, not for want of a slot
	Facts        *device.Facts        `json:"facts,omitempty"`
	FactsAt      int64                `json:"facts_at,omitempty"`
	Ports        []device.Port        `json:"ports,omitempty"`
	PortsAt      int64                `json:"ports_at,omitempty"`
	Resources    *device.Resources    `json:"resources,omitempty"`
	ResAt        int64                `json:"resources_at,omitempty"`
	Services     []device.Service     `json:"services,omitempty"`
	ServicesAt   int64                `json:"services_at,omitempty"`
	Members      []device.MemberState `json:"members,omitempty"` // a cloud organization's devices, up or not (Meraki)
	MembersAt    int64                `json:"members_at,omitempty"`
	PortChecks   []device.PortResult  `json:"port_checks,omitempty"` // the ports the device is tested on (TCP tab), tried on every poll
	PortChecksAt int64                `json:"port_checks_at,omitempty"`
	PortsOnly    bool                 `json:"ports_only,omitempty"` // a TCP ports device: its ports are all of it, so their alerts stay while it is bad
	Probes       []device.Probe       `json:"probes,omitempty"`
	ProbesAt     int64                `json:"probes_at,omitempty"`
	Neighbors    []device.Neighbor    `json:"neighbors,omitempty"`
	NeighAt      int64                `json:"neighbors_at,omitempty"`
	Routing      *device.Routing      `json:"routing,omitempty"`
	Peers        *device.PeerReport   `json:"peers,omitempty"` // BGP, OSPF, OSPFv3 and BFD neighbors in one shape
	PeersAt      int64                `json:"peers_at,omitempty"`
	PeersUp      int                  `json:"peers_up,omitempty"`   // the list carries these counts instead of the peers
	PeersDown    int                  `json:"peers_down,omitempty"` // down and not switched off on the device
	RoutingAt    int64                `json:"routing_at,omitempty"`
	Wireless     *device.Wireless     `json:"wireless,omitempty"` // the managed access points, wireless clients and switches of a controller
	WirelessAt   int64                `json:"wireless_at,omitempty"`
	Routes       []device.Route       `json:"routes,omitempty"`
	RouteCount   int                  `json:"route_count,omitempty"`
	RoutesAt     int64                `json:"routes_at,omitempty"`
	RoutesMore   bool                 `json:"routes_more,omitempty"` // some routes still lack their next hops: read again at the next medium poll
	RoutesErr    string               `json:"routes_err,omitempty"`  // why the last read of the routes failed (kept until one succeeds)
	L2           *device.L2           `json:"l2,omitempty"`          // the MAC, ARP and VLAN tables
	L2At         int64                `json:"l2_at,omitempty"`
	L2Tried      int64                `json:"l2_tried,omitempty"` // when the device last said it has no layer-2 MIBs
	L2Err        string               `json:"l2_err,omitempty"`   // why the last read of them failed (kept until one succeeds)
	Inventory    []device.Component   `json:"inventory,omitempty"`
	InventoryAt  int64                `json:"inventory_at,omitempty"`
	First        int64                `json:"first,omitempty"` // for the page: the oldest sample any node keeps of the device (DeviceFor; not saved)
	Errors       map[string]string    `json:"errors,omitempty"`
	TookOver     int64                `json:"took_over,omitempty"`   // when a passive HA unit last became the active one
	IP           string               `json:"ip,omitempty"`          // the address a device given by name was polled at
	IPOld        int64                `json:"ip_old,omitempty"`      // while DNS fails: when that address was answered
	Reads        map[string]ReadStat  `json:"reads,omitempty"`       // what each read took, the last time it ran
	Unsupported  map[string]bool      `json:"unsupported,omitempty"` // reads the platform has no driver for: not asked again
}

// Event is one change a poll found.  Kind: device, interface, neighbor, sensor, probe, inventory, resource, wireless.  Severity: ok
// (something came back), info, warn, bad.
type Event struct {
	T        int64  `json:"t"`
	Device   string `json:"device"`
	Node     string `json:"node,omitempty"`
	Kind     string `json:"kind"`
	Subject  string `json:"subject,omitempty"`
	From     string `json:"from,omitempty"`
	To       string `json:"to,omitempty"`
	Severity string `json:"severity"`
	Text     string `json:"text"`
}

const (
	eventsMaxBytes = 32 << 20
	maxRoutesKept  = 5000 // the routes kept in a snapshot (the count is always the whole table's)
	maxL2Kept      = 5000 // the MAC and the ARP entries kept in a snapshot (each count is always the whole table's)
)

// Store keeps one node's samples, snapshots and events on disk.
type Store struct {
	dir string
	mu  sync.Mutex // the files: one writer at a time
	now func() time.Time

	evMu    sync.Mutex // the events a search reads (recentEvents)
	evCache []Event
	evSig   string
	evAt    time.Time

	days dayIndex // refill.go: how many samples there are of each day

	lightMu   sync.Mutex // the short form of each snapshot, so that listing the devices reads none of them: kept when one is saved
	light     map[string]lightEntry
	lightLoad sync.Mutex // one reader of the files that have no short form yet (after a start); lightMu is not held meanwhile
}

type lightEntry struct {
	mod  time.Time
	size int64
	sn   *Snapshot
}

// NewStore opens (makes) the store under dir.
func NewStore(dir string) (*Store, error) {
	for _, d := range []string{dir, filepath.Join(dir, "snap"), filepath.Join(dir, "series")} {
		if err := os.MkdirAll(d, 0o750); err != nil {
			return nil, err
		}
	}
	return &Store{dir: dir, now: time.Now}, nil
}

// devNameRE is what a device name looks like (the inventory refuses any other): a file name of the store is made from it, so a name
// that is not one is never used for a path.
var devNameRE = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,63}$`)

// devKey is the device name as a safe file name (and false when it is not one).
func devKey(dev string) (string, bool) {
	if !devNameRE.MatchString(dev) || dev != filepath.Base(dev) {
		return "", false
	}
	return dev, true
}

func day(t int64) string { return time.Unix(t, 0).UTC().Format("2006-01-02") }

// Append adds a sample of a device.
func (s *Store) Append(dev string, smp Sample) error {
	name, ok := devKey(dev)
	if !ok {
		return fmt.Errorf("%q is not a device name", dev)
	}
	dev = name
	b, err := json.Marshal(smp)
	if err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	d := filepath.Join(s.dir, "series", dev)
	if err := os.MkdirAll(d, 0o750); err != nil {
		return err
	}
	f, err := os.OpenFile(filepath.Join(d, day(smp.T)+".jsonl"), os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o640)
	if err != nil {
		return err
	}
	_, err = f.Write(append(b, '\n'))
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	return err
}

// Samples reads a device's samples from..to (unix seconds, both included), oldest first, at full detail where it is kept.
func (s *Store) Samples(dev string, from, to int64) []Sample {
	return s.samples(dev, from, to, 0, false, false)
}

// SamplesGap is Samples with the samples at least minGap seconds apart (the first of each stretch is kept, the lines of the others
// are not read): a chart of 90 days has no use for 130 000 samples.  0 keeps every one.  Only a sample that has interface counters
// starts a stretch, so that a poll that has none (a failed one) does not take the place of one that has.  noIf leaves the interface
// counters out (a chart of the CPU does not need them, and they are most of a line).
// A long range is read a sample an hour; so is a day of which only the hours are left.
func (s *Store) SamplesGap(dev string, from, to, minGap int64, noIf bool) []Sample {
	return s.samples(dev, from, to, minGap, noIf, to-from > coarseSpan)
}

func (s *Store) samples(dev string, from, to, minGap int64, noIf, coarse bool) []Sample {
	var out []Sample
	dev, ok := devKey(dev)
	if !ok {
		return nil
	}
	if to-from > 3660*86400 { // nothing is kept longer than 3650 days: a wider range would only open files that are not there
		from = to - 3660*86400
	}
	for t := from - from%86400; t <= to; t += 86400 {
		out = append(out, daySamples(filepath.Join(s.dir, "series", dev, day(t)), from, to, minGap, noIf, coarse)...)
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].T < out[j].T })
	return out
}

// First is when the oldest sample kept of the device was taken (0: none).
func (s *Store) First(dev string) int64 {
	dev, ok := devKey(dev)
	if !ok {
		return 0
	}
	dir := filepath.Join(s.dir, "series", dev)
	ents, _ := os.ReadDir(dir) // by name, so by day
	for _, e := range ents {
		if t := firstOf(filepath.Join(dir, e.Name())); t > 0 {
			return t
		}
	}
	return 0
}

// firstOf is the time of the first sample of a file; only that one is read.
func firstOf(path string) int64 {
	if !strings.Contains(path, ".jsonl") && !strings.HasSuffix(path, hourExt) || strings.HasSuffix(path, ".tmp") {
		return 0
	}
	f, err := os.Open(path)
	if err != nil {
		return 0
	}
	defer f.Close()
	var r io.Reader = f
	if strings.HasSuffix(path, ".gz") {
		gz, err := gzip.NewReader(f)
		if err != nil {
			return 0
		}
		defer gz.Close()
		r = gz
	}
	var x struct {
		T int64 `json:"t"`
	}
	if json.NewDecoder(r).Decode(&x) != nil {
		return 0
	}
	return x.T
}

func readSamples(path string, from, to, minGap int64, noIf bool) []Sample {
	f, err := os.Open(path)
	if err != nil {
		return nil
	}
	defer f.Close()
	var r io.Reader = f
	if strings.HasSuffix(path, ".gz") {
		gz, err := gzip.NewReader(f)
		if err != nil {
			return nil
		}
		defer gz.Close()
		r = gz
	}
	var out []Sample
	var kept int64 // the time of the sample kept last (when minGap is set)
	have := false
	in := &ifIntern{skip: noIf}
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 0, 1<<20), 64<<20)
	for sc.Scan() {
		// a day's file is long: a line outside the time asked for is passed over by the time it begins with, without reading it all
		t, ok := lineTime(sc.Bytes())
		if ok && (t < from || t > to || minGap > 0 && have && t >= kept && t < kept+minGap) {
			continue
		}
		var x Sample
		if rest, m, ok := splitIf(sc.Bytes(), in); ok {
			if json.Unmarshal(rest, &x) != nil || x.T < from || x.T > to {
				continue
			}
			x.If = m
		} else if json.Unmarshal(sc.Bytes(), &x) != nil || x.T < from || x.T > to {
			continue // a line cut short by a crash is skipped
		}
		out = append(out, x)
		if len(x.If) > 0 {
			kept, have = x.T, true
		}
	}
	return out
}

// lineTime is the time at the start of a sample's line ({"t":123,…).
func lineTime(b []byte) (int64, bool) {
	if !bytes.HasPrefix(b, []byte(`{"t":`)) {
		return 0, false
	}
	var t int64
	i := 5
	for ; i < len(b) && b[i] >= '0' && b[i] <= '9'; i++ {
		t = t*10 + int64(b[i]-'0')
	}
	return t, i > 5 && i < len(b) && (b[i] == ',' || b[i] == '}')
}

// SaveSnapshot keeps the latest snapshot of a device (written whole, then renamed into place).
func (s *Store) SaveSnapshot(sn *Snapshot) error {
	b, err := json.Marshal(sn)
	if err != nil {
		return err
	}
	dev, ok := devKey(sn.Device)
	if !ok {
		return fmt.Errorf("%q is not a device name", sn.Device)
	}
	p := filepath.Join(s.dir, "snap", dev+".json")
	tmp := p + ".tmp"
	if err := os.WriteFile(tmp, b, 0o640); err != nil {
		return err
	}
	short := light(sn)
	s.lightMu.Lock() // the rename and the note of it together: the short form always goes with the file that is there
	defer s.lightMu.Unlock()
	if err := os.Rename(tmp, p); err != nil {
		return err
	}
	if fi, err := os.Stat(p); err == nil {
		if s.light == nil {
			s.light = map[string]lightEntry{}
		}
		s.light[dev] = lightEntry{mod: fi.ModTime(), size: fi.Size(), sn: short}
	}
	return nil
}

// LoadSnapshot reads the snapshot this node kept of a device (nil when there is none).
func (s *Store) LoadSnapshot(dev string) *Snapshot {
	dev, ok := devKey(dev)
	if !ok {
		return nil
	}
	b, err := os.ReadFile(filepath.Join(s.dir, "snap", dev+".json"))
	if err != nil {
		return nil
	}
	var sn Snapshot
	if json.Unmarshal(b, &sn) != nil || sn.Device != dev {
		return nil
	}
	return &sn
}

// Snapshots reads every snapshot this node kept.
func (s *Store) Snapshots() []*Snapshot {
	ents, _ := os.ReadDir(filepath.Join(s.dir, "snap"))
	var out []*Snapshot
	for _, e := range ents {
		if n, ok := strings.CutSuffix(e.Name(), ".json"); ok {
			if sn := s.LoadSnapshot(n); sn != nil {
				out = append(out, sn)
			}
		}
	}
	return out
}

// lightOf is the short form kept of a device, when it goes with the file as it is now.
func (s *Store) lightOf(dev string, fi os.FileInfo) *Snapshot {
	s.lightMu.Lock()
	defer s.lightMu.Unlock()
	if c, ok := s.light[dev]; ok && c.mod.Equal(fi.ModTime()) && c.size == fi.Size() {
		return c.sn
	}
	return nil
}

// loadLight reads a snapshot whose short form is not kept (the first list after a start, or a file something else wrote).
func (s *Store) loadLight(dev string) *Snapshot {
	s.lightLoad.Lock()
	defer s.lightLoad.Unlock()
	fi, err := os.Stat(filepath.Join(s.dir, "snap", dev+".json"))
	if err != nil {
		return nil
	}
	if c := s.lightOf(dev, fi); c != nil { // another list read it while this one waited
		return c
	}
	sn := s.LoadSnapshot(dev)
	if sn == nil {
		return nil
	}
	short := light(sn)
	s.lightMu.Lock()
	defer s.lightMu.Unlock()
	if now, err := os.Stat(filepath.Join(s.dir, "snap", dev+".json")); err == nil && now.ModTime().Equal(fi.ModTime()) && now.Size() == fi.Size() { // not saved again meanwhile
		if s.light == nil {
			s.light = map[string]lightEntry{}
		}
		s.light[dev] = lightEntry{mod: fi.ModTime(), size: fi.Size(), sn: short}
	}
	return short
}

// LightSnapshots is every snapshot this node kept, in the short form the lists and the other nodes are given (light).  The short
// form is kept when a snapshot is saved, so no file is read for it but after a start.
func (s *Store) LightSnapshots() []*Snapshot {
	ents, _ := os.ReadDir(filepath.Join(s.dir, "snap"))
	here := make(map[string]bool, len(ents))
	out := make([]*Snapshot, 0, len(ents))
	for _, e := range ents {
		n, ok := strings.CutSuffix(e.Name(), ".json")
		if !ok {
			continue
		}
		fi, err := e.Info()
		if err != nil {
			continue
		}
		here[n] = true
		sn := s.lightOf(n, fi)
		if sn == nil {
			sn = s.loadLight(n)
		}
		if sn != nil {
			cp := *sn
			out = append(out, &cp)
		}
	}
	s.lightMu.Lock()
	defer s.lightMu.Unlock()
	for n := range s.light { // what was taken away (one saved since the folder was read is still there)
		if !here[n] {
			if _, err := os.Stat(filepath.Join(s.dir, "snap", n+".json")); err != nil {
				delete(s.light, n)
			}
		}
	}
	return out
}

// AddEvents appends events to the log, turning it over when it is full.
func (s *Store) AddEvents(evs []Event) error {
	if len(evs) == 0 {
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	p := filepath.Join(s.dir, "events.jsonl")
	if st, err := os.Stat(p); err == nil && st.Size() > eventsMaxBytes {
		_ = os.Rename(p, filepath.Join(s.dir, "events.1.jsonl"))
	}
	f, err := os.OpenFile(p, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o640)
	if err != nil {
		return err
	}
	defer f.Close()
	w := bufio.NewWriter(f)
	for _, e := range evs {
		b, _ := json.Marshal(e)
		w.Write(append(b, '\n'))
	}
	return w.Flush()
}

// Events reads the events from..to of one device ("" for all), newest first, at most max.
func (s *Store) Events(dev string, from, to int64, max int) []Event {
	var out []Event
	var want []byte
	if dev != "" {
		if j, err := json.Marshal(dev); err == nil {
			want = append([]byte(`"device":`), j...)
		}
	}
	for _, n := range []string{"events.1.jsonl", "events.jsonl"} {
		f, err := os.Open(filepath.Join(s.dir, n))
		if err != nil {
			continue
		}
		sc := bufio.NewScanner(f)
		sc.Buffer(make([]byte, 0, 1<<16), 1<<20)
		for sc.Scan() {
			if want != nil && !bytes.Contains(sc.Bytes(), want) { // another device's line is not read (a line says its device as Marshal writes it)
				continue
			}
			var e Event
			if json.Unmarshal(sc.Bytes(), &e) != nil || e.T < from || e.T > to || (dev != "" && e.Device != dev) {
				continue
			}
			out = append(out, e)
		}
		f.Close()
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].T > out[j].T })
	if max > 0 && len(out) > max {
		out = out[:max]
	}
	return out
}

// Tidy gzips the day files before today and deletes the ones older than keepDays, and the snapshots of devices no longer in
// the inventory that were not written for as long.
func (s *Store) Tidy(keepDays, historyDays int, inventory map[string]bool) error {
	now := s.now().UTC()
	today := now.Format("2006-01-02")
	oldest := now.AddDate(0, 0, -keepDays).Format("2006-01-02")
	oldestHour := now.AddDate(0, 0, -max(historyDays, keepDays)).Format("2006-01-02")
	s.mu.Lock() // Append may be writing yesterday's file (a round that began before midnight)
	defer s.mu.Unlock()
	devDirs, err := os.ReadDir(filepath.Join(s.dir, "series"))
	if err != nil {
		return err
	}
	var errs []error
	for _, dd := range devDirs {
		if !dd.IsDir() {
			continue
		}
		dp := filepath.Join(s.dir, "series", dd.Name())
		files, _ := os.ReadDir(dp)
		left := 0
		for _, f := range files {
			name := f.Name()
			dayName := strings.TrimSuffix(strings.TrimSuffix(strings.TrimSuffix(name, ".gz"), ".jsonl"), ".hour")
			p := filepath.Join(dp, name)
			hourAt := modTime(filepath.Join(dp, dayName+hourExt))
			switch {
			case dayName < oldestHour:
				errs = append(errs, os.Remove(p))
				continue
			case dayName < oldest && !strings.HasSuffix(name, hourExt) && !hourAt.IsZero() && !modTime(p).After(hourAt):
				errs = append(errs, os.Remove(p)) // past full detail, and its hours are written
				continue
			case strings.HasSuffix(name, ".jsonl") && dayName < today:
				errs = append(errs, gzipFile(p))
			}
			left++
		}
		if left == 0 {
			_ = os.Remove(dp)
		}
	}
	s.EachSnapshotView(func(sn *Snapshot) {
		if !inventory[sn.Device] && now.Sub(time.Unix(sn.At, 0)) > time.Duration(keepDays)*24*time.Hour {
			errs = append(errs, os.Remove(filepath.Join(s.dir, "snap", sn.Device+".json")))
		}
	})
	return errors.Join(errs...)
}

// gzipFile replaces p with p.gz (appending to a .gz that is there already, as a second member).
func gzipFile(p string) error {
	in, err := os.Open(p)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.OpenFile(p+".gz", os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o640)
	if err != nil {
		return err
	}
	gz := gzip.NewWriter(out)
	if _, err := io.Copy(gz, in); err != nil {
		out.Close()
		return err
	}
	if err := gz.Close(); err != nil {
		out.Close()
		return err
	}
	if err := out.Close(); err != nil {
		return err
	}
	return os.Remove(p)
}

// eachSnapshot calls fn with every snapshot this node kept, whole, one at a time (Snapshots holds them all at once).
func (s *Store) eachSnapshot(fn func(*Snapshot)) {
	ents, _ := os.ReadDir(filepath.Join(s.dir, "snap"))
	for _, e := range ents {
		if n, ok := strings.CutSuffix(e.Name(), ".json"); ok {
			if sn := s.LoadSnapshot(n); sn != nil {
				fn(sn)
			}
		}
	}
}

// LoadSnapshotLean is LoadSnapshot without the interfaces' properties and counters and the routes as the device wrote them (see
// stripPortExtras): for what is read to carry on from, which the next poll reads again.
func (s *Store) LoadSnapshotLean(dev string) *Snapshot {
	dev, ok := devKey(dev)
	if !ok {
		return nil
	}
	b, err := os.ReadFile(filepath.Join(s.dir, "snap", dev+".json"))
	if err != nil {
		return nil
	}
	var sn Snapshot
	if json.Unmarshal(stripPortExtras(b), &sn) != nil || sn.Device != dev {
		return nil
	}
	return &sn
}

// SnapshotAt is the time of the snapshot this node kept of a device (0 when there is none).  The file is read and passed over, not
// decoded: a copy that arrives every poll of every device was decoded whole to find this out.  When the short form of it is kept
// (it is, once this node saved it) the file is not read at all.
func (s *Store) SnapshotAt(dev string) int64 {
	dev, ok := devKey(dev)
	if !ok {
		return 0
	}
	if fi, err := os.Stat(filepath.Join(s.dir, "snap", dev+".json")); err != nil {
		return 0
	} else if c := s.lightOf(dev, fi); c != nil {
		return c.At
	}
	b, err := os.ReadFile(filepath.Join(s.dir, "snap", dev+".json"))
	if err != nil {
		return 0
	}
	var v struct {
		Device string `json:"device"`
		At     int64  `json:"at"`
	}
	if json.Unmarshal(b, &v) != nil || v.Device != dev {
		return 0
	}
	return v.At
}
