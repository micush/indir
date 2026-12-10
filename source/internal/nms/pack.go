package nms

import (
	"bytes"
	"compress/gzip"
	"encoding/json"
	"io"

	"indir/device"
)

// What a switch holds for each of its interfaces (every attribute, as maps of maps of values) and for each of its routes (the entry as
// it was reported) is nine tenths of its snapshot: 10 MB of text, 100 MB or so as maps in memory, for a snapshot that a page shows a
// hundredth of.  A node keeps them packed (gzipped JSON, a tenth of the text) beside the rest, in memory, in the file and in the copy
// for the other node, and unpacks them for the reader that wants them (the MCP tools).
//
// The packed lists go with the interfaces and the routes by position, and with the time they were read: a snapshot that carries its
// interfaces over a poll that did not read them carries the packed list with them, and a poll that read them makes a new one.
type Packed struct {
	PortsAt  int64  `json:"ports_at,omitempty"`
	NPorts   int    `json:"n_ports,omitempty"`
	Ports    []byte `json:"ports,omitempty"` // gzip of [{"p":properties,"a":counters.all}, ...]
	RoutesAt int64  `json:"routes_at,omitempty"`
	NRoutes  int    `json:"n_routes,omitempty"`
	Routes   []byte `json:"routes,omitempty"` // gzip of [raw, ...]
}

type portExtra struct {
	P map[string]any `json:"p,omitempty"`
	A map[string]any `json:"a,omitempty"`
}

func gz(v any) []byte {
	var buf bytes.Buffer
	w, _ := gzip.NewWriterLevel(&buf, gzip.BestSpeed)
	if json.NewEncoder(w).Encode(v) != nil || w.Close() != nil {
		return nil
	}
	return buf.Bytes()
}

func gunzip(b []byte, v any) bool {
	r, err := gzip.NewReader(bytes.NewReader(b))
	if err != nil {
		return false
	}
	defer r.Close()
	dec, err := io.ReadAll(r)
	return err == nil && json.Unmarshal(dec, v) == nil
}

// packed is the snapshot with what a poll read of the interfaces' properties and the routes' raw entries packed (the one it is made
// from is not changed).  Of what was not read by this poll, the packed lists it carries stay if they still go with the lists.
func packed(sn *Snapshot) *Snapshot {
	cp := *sn
	var pk Packed
	if sn.Packed != nil {
		pk = *sn.Packed
	}
	// the interfaces
	var ex []portExtra
	any1 := false
	for _, p := range sn.Ports {
		e := portExtra{P: p.Properties, A: p.Counters.All}
		if len(e.P) > 0 || len(e.A) > 0 {
			any1 = true
		}
		ex = append(ex, e)
	}
	if any1 {
		if b := gz(ex); b != nil {
			pk.Ports, pk.NPorts, pk.PortsAt = b, len(sn.Ports), sn.PortsAt
			cp.Ports = make([]device.Port, len(sn.Ports))
			for i, p := range sn.Ports {
				p.Properties, p.Counters.All = nil, nil
				cp.Ports[i] = p
			}
		}
	} else if pk.Ports != nil && (pk.NPorts != len(sn.Ports) || pk.PortsAt != sn.PortsAt) {
		pk.Ports, pk.NPorts, pk.PortsAt = nil, 0, 0
	}
	// the routes
	var raws []map[string]any
	any2 := false
	for _, r := range sn.Routes {
		if len(r.Raw) > 0 {
			any2 = true
		}
		raws = append(raws, r.Raw)
	}
	if any2 {
		if b := gz(raws); b != nil {
			pk.Routes, pk.NRoutes, pk.RoutesAt = b, len(sn.Routes), sn.RoutesAt
			cp.Routes = make([]device.Route, len(sn.Routes))
			for i, r := range sn.Routes {
				r.Raw = nil
				cp.Routes[i] = r
			}
		}
	} else if pk.Routes != nil && (pk.NRoutes != len(sn.Routes) || pk.RoutesAt != sn.RoutesAt) {
		pk.Routes, pk.NRoutes, pk.RoutesAt = nil, 0, 0
	}
	if pk.Ports != nil || pk.Routes != nil {
		cp.Packed = &pk
	} else {
		cp.Packed = nil
	}
	return &cp
}

// unpacked is the snapshot with its interfaces' properties and its routes' raw entries back (the same one when nothing was packed).
func unpacked(sn *Snapshot) *Snapshot {
	if sn == nil || sn.Packed == nil {
		return sn
	}
	cp := *sn
	pk := sn.Packed
	cp.Packed = nil
	if pk.Ports != nil && pk.NPorts == len(sn.Ports) {
		var ex []portExtra
		if gunzip(pk.Ports, &ex) && len(ex) == len(sn.Ports) {
			cp.Ports = make([]device.Port, len(sn.Ports))
			for i, p := range sn.Ports {
				p.Properties, p.Counters.All = ex[i].P, ex[i].A
				cp.Ports[i] = p
			}
		}
	}
	if pk.Routes != nil && pk.NRoutes == len(sn.Routes) {
		var raws []map[string]any
		if gunzip(pk.Routes, &raws) && len(raws) == len(sn.Routes) {
			cp.Routes = make([]device.Route, len(sn.Routes))
			for i, r := range sn.Routes {
				r.Raw = raws[i]
				cp.Routes[i] = r
			}
		}
	}
	return &cp
}
