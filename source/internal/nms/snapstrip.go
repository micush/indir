package nms

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"indir/device"
)

// stripPortExtras takes the "properties" and "counters" objects out of the interfaces of a snapshot's JSON (what is under "ports" at
// the top), and "raw" (the route as the device wrote it) out of its routes.  They are nine tenths of a switch's snapshot, and a search does not look in them: reading a snapshot without them is
// ten times quicker.  The JSON is cut where a string, an object or an array ends, by a pass over the bytes; anything that is not
// what Marshal writes (so that the pass cannot follow it) gives the text back as it was.
func stripPortExtras(b []byte) []byte {
	n := len(b)
	out := make([]byte, 0, n/4)
	depth := 0
	inPorts := false // the array under the top-level key "ports"
	var topKey string
	last := 0 // what is copied of b so far
	for i := 0; i < n; i++ {
		switch c := b[i]; c {
		case '"':
			s := i + 1
			j := s
			for j < n && b[j] != '"' {
				if b[j] == '\\' {
					j++
				}
				j++
			}
			if j >= n {
				return b
			}
			key := b[s:j]
			i = j
			// is it a key (a colon follows)?
			k := j + 1
			if k < n && b[k] == ':' {
				if depth == 1 {
					topKey = string(key)
				}
				if depth == 1 && topKey == "packed" || depth == 3 && inPorts && (topKey == "ports" && (string(key) == "properties" || string(key) == "counters") || topKey == "routes" && string(key) == "raw") {
					v := k + 1
					if v >= n || b[v] != '{' {
						return b
					}
					end := matchBrace(b, v)
					if end < 0 {
						return b
					}
					// drop `"key":{...}` and the comma that goes with it
					from, to := s-1, end+1
					trim := false
					if to < n && b[to] == ',' {
						to++
					} else if from > last && b[from-1] == ',' {
						from--
					} else if from == last && len(out) > 0 && out[len(out)-1] == ',' { // the comma before was kept with the one before it
						trim = true
					}
					out = append(out, b[last:from]...)
					if trim {
						out = out[:len(out)-1]
					}
					last = to
					i = to - 1
				}
			}
		case '{', '[':
			depth++
			if c == '[' && depth == 2 && (topKey == "ports" || topKey == "routes") {
				inPorts = true
			}
		case '}', ']':
			if c == ']' && depth == 2 {
				inPorts = false
			}
			depth--
		}
	}
	if last == 0 {
		return b
	}
	return append(out, b[last:]...)
}

// matchBrace is where the object that opens at b[i] closes (-1 when it does not).
func matchBrace(b []byte, i int) int {
	depth := 0
	for ; i < len(b); i++ {
		switch b[i] {
		case '"':
			for i++; i < len(b) && b[i] != '"'; i++ {
				if b[i] == '\\' {
					i++
				}
			}
		case '{':
			depth++
		case '}':
			if depth--; depth == 0 {
				return i
			}
		}
	}
	return -1
}

// A search is typed in several goes, and each asks every snapshot again: the ones read in the last 30 seconds (and not changed since)
// are used again, up to what 8 MB of their text comes to when read.
const (
	searchKeep    = 30 * time.Second
	searchKeepMax = 8 << 20
)

type searchEntry struct {
	mod  time.Time
	size int64
	at   time.Time
	cost int
	sn   *Snapshot
}

var searchCache = struct {
	sync.Mutex
	m    map[*Store]map[string]searchEntry
	cost map[*Store]int
}{m: map[*Store]map[string]searchEntry{}, cost: map[*Store]int{}}

// SnapshotsForSearch is every snapshot this node kept, without the interfaces' properties and counters.  What it returns must not
// be changed.
func (s *Store) SnapshotsForSearch() []*Snapshot {
	ents, _ := os.ReadDir(filepath.Join(s.dir, "snap"))
	now := time.Now()
	searchCache.Lock()
	cache := searchCache.m[s]
	if cache == nil {
		cache = map[string]searchEntry{}
		searchCache.m[s] = cache
	}
	for k, e := range cache { // forget what is old
		if now.Sub(e.at) > searchKeep {
			searchCache.cost[s] -= e.cost
			delete(cache, k)
		}
	}
	searchCache.Unlock()
	var out []*Snapshot
	for _, e := range ents {
		n, ok := strings.CutSuffix(e.Name(), ".json")
		if !ok {
			continue
		}
		dev, ok := devKey(n)
		if !ok {
			continue
		}
		fi, err := e.Info()
		if err != nil {
			continue
		}
		searchCache.Lock()
		c, hit := cache[dev]
		searchCache.Unlock()
		if hit && c.mod.Equal(fi.ModTime()) && c.size == fi.Size() {
			out = append(out, c.sn)
			continue
		}
		b, err := os.ReadFile(filepath.Join(s.dir, "snap", dev+".json"))
		if err != nil {
			continue
		}
		b = stripPortExtras(b)
		var sn Snapshot
		if json.Unmarshal(b, &sn) != nil || sn.Device != dev {
			continue
		}
		out = append(out, &sn)
		searchCache.Lock()
		if old, ok := cache[dev]; ok {
			searchCache.cost[s] -= old.cost
			delete(cache, dev)
		}
		if searchCache.cost[s]+len(b) <= searchKeepMax {
			cache[dev] = searchEntry{mod: fi.ModTime(), size: fi.Size(), at: now, cost: len(b), sn: &sn}
			searchCache.cost[s] += len(b)
		}
		searchCache.Unlock()
	}
	return out
}

// snapView is the part of a snapshot the dashboard and the clean-up of old snapshots look at.  Reading a file into it leaves the
// routes, the routing, the neighbors, the layer 2 tables, the inventory and the rest as bytes that are passed over.
type snapView struct {
	Device    string            `json:"device"`
	Node      string            `json:"node"`
	At        int64             `json:"at"`
	Status    string            `json:"status"`
	Ports     []device.Port     `json:"ports"`
	Probes    []device.Probe    `json:"probes"`
	Resources *device.Resources `json:"resources"`
}

// EachSnapshotView calls fn with a short form of every snapshot this node kept (the fields of snapView, the interfaces without their
// properties and counters), one at a time: the snapshots of the whole node (a switch's is megabytes, a router's with its table
// tens) are not in memory together.  What fn is given is its own.
func (s *Store) EachSnapshotView(fn func(*Snapshot)) {
	ents, _ := os.ReadDir(filepath.Join(s.dir, "snap"))
	for _, e := range ents {
		n, ok := strings.CutSuffix(e.Name(), ".json")
		if !ok {
			continue
		}
		dev, ok := devKey(n)
		if !ok {
			continue
		}
		b, err := os.ReadFile(filepath.Join(s.dir, "snap", dev+".json"))
		if err != nil {
			continue
		}
		var v snapView
		err = json.Unmarshal(stripPortExtras(b), &v)
		b = nil
		if err != nil || v.Device != dev {
			continue
		}
		fn(&Snapshot{Device: v.Device, Node: v.Node, At: v.At, Status: v.Status, Ports: v.Ports, Probes: v.Probes, Resources: v.Resources})
	}
}
