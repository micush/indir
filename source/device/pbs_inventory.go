package device

import (
	"context"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"time"
)

// The inventory of a Proxmox Backup Server is what it holds, as a tree (each Component names its Parent by Index):
//
//	Datastore → Namespace (nested) → VM, CT or Host (a backup group) → Snapshot
//
// Reads: /admin/datastore, /status/datastore-usage, and for each datastore /admin/datastore/{store}/namespace and, for each
// namespace, /admin/datastore/{store}/snapshots?ns=NS.  A backup group is made from its snapshots.  No component has a serial number, so a new or pruned backup is no inventory event.

// pbsMaxSnapshots bounds the snapshots listed (a variable for the tests): the inventory is kept and copied with every poll.  Past it
// each group lists only its newest ones, and always those that failed verification; a group's Count stays the number there are.
var pbsMaxSnapshots = 10000

type pbsSnap struct {
	time, size          int64
	status, owner, note string
	flags               string
}

type pbsGroup struct {
	parent, kind, id string
	snaps            []pbsSnap // newest first
}

var pbsClass = map[string]string{"vm": "VM", "ct": "CT", "host": "Host"}

func (p *pbs) Inventory(ctx context.Context) ([]Component, error) {
	v, err := p.get(ctx, "/admin/datastore")
	if err != nil {
		return nil, err
	}
	usage := map[string]map[string]any{}
	if u, err := p.get(ctx, "/status/datastore-usage"); err == nil {
		for _, r := range rows(u) {
			usage[str(r["store"])] = r
		}
	}
	stores := rows(v)
	sort.Slice(stores, func(i, j int) bool { return str(stores[i]["store"]) < str(stores[j]["store"]) })

	var out []Component // datastores and namespaces; groups and their snapshots are added last, once the total is known
	var groups []pbsGroup
	read, failed := 0, error(nil)
	for _, s := range stores {
		name := str(s["store"])
		if name == "" {
			continue
		}
		u := usage[name]
		ds := Component{Index: "ds/" + name, Class: "Datastore", Name: name, Descr: RedactText(str(s["comment"])), Total: num(u["total"]), Disk: num(u["used"])}
		if str(s["maintenance"]) != "" {
			ds.Status = "maintenance"
		}
		base := "/admin/datastore/" + url.PathEscape(name)
		// a server from before namespaces (2.2) has no list of them: the datastore itself is the only one
		spaces := []string{""}
		if nv, err := p.get(ctx, base+"/namespace"); err == nil {
			for _, r := range rows(nv) {
				if ns := str(r["ns"]); ns != "" {
					spaces = append(spaces, ns)
				}
			}
		}
		sort.Strings(spaces) // a parent comes before what is below it
		index := map[string]string{"": ds.Index}
		var spaceRows []Component
		for _, ns := range spaces {
			if ns != "" {
				parent := ds.Index
				if i := strings.LastIndex(ns, "/"); i >= 0 && index[ns[:i]] != "" {
					parent = index[ns[:i]]
				}
				index[ns] = ds.Index + "/ns/" + ns
				spaceRows = append(spaceRows, Component{Index: index[ns], Parent: parent, Class: "Namespace", Name: ns})
			}
			path := base + "/snapshots"
			if ns != "" {
				path += "?ns=" + url.QueryEscape(ns)
			}
			sv, err := p.get(ctx, path)
			if err != nil {
				if ctx.Err() != nil { // out of time: keep what was read before rather than half a list
					return nil, ctx.Err()
				}
				failed = err
				// say so on the row it belongs to; a login may see one datastore and not another
				if ns == "" {
					ds.Status = "not read"
				} else {
					spaceRows[len(spaceRows)-1].Status = "not read"
				}
				continue
			}
			read++
			groups = append(groups, pbsGroups(index[ns], rows(sv))...)
		}
		out = append(append(out, ds), spaceRows...)
	}
	if read == 0 && failed != nil {
		return nil, failed
	}
	return append(out, pbsRows(groups, pbsMaxSnapshots)...), nil
}

// pbsGroups sorts one namespace's snapshots into their backup groups: by type, then id (100 before 1000), newest first.
func pbsGroups(parent string, list []map[string]any) []pbsGroup {
	by := map[string]*pbsGroup{}
	for _, r := range list {
		kind, id := str(r["backup-type"]), str(r["backup-id"])
		if kind == "" || id == "" {
			continue
		}
		g := by[kind+"/"+id]
		if g == nil {
			g = &pbsGroup{parent: parent, kind: kind, id: id}
			by[kind+"/"+id] = g
		}
		s := pbsSnap{time: num(r["backup-time"]), size: num(r["size"]), owner: str(r["owner"]), note: RedactText(str(r["comment"]))}
		if v, ok := r["verification"].(map[string]any); ok {
			switch str(v["state"]) {
			case "ok":
				s.status = "verified"
			case "failed":
				s.status = "verify failed"
			}
		}
		var flags []string
		if b, _ := r["protected"].(bool); b {
			flags = append(flags, "protected")
		}
		for _, f := range rows(r["files"]) {
			if str(f["crypt-mode"]) == "encrypt" {
				flags = append(flags, "encrypted")
				break
			}
		}
		s.flags = strings.Join(flags, ", ")
		g.snaps = append(g.snaps, s)
	}
	out := make([]pbsGroup, 0, len(by))
	for _, g := range by {
		sort.Slice(g.snaps, func(i, j int) bool { return g.snaps[i].time > g.snaps[j].time })
		out = append(out, *g)
	}
	sort.Slice(out, func(i, j int) bool {
		a, b := out[i], out[j]
		if a.kind != b.kind {
			return a.kind < b.kind // ct, host, vm: the order PBS lists them in
		}
		x, ex := strconv.Atoi(a.id)
		y, ey := strconv.Atoi(b.id)
		if ex == nil && ey == nil && x != y {
			return x < y
		}
		return a.id < b.id
	})
	return out
}

// pbsRows writes the groups and their snapshots, no more than about max of the snapshots.
func pbsRows(groups []pbsGroup, max int) []Component {
	// the most each group may list so that all of them together stay within max (at least one each)
	lo, hi := 1, 1
	for _, g := range groups {
		if len(g.snaps) > hi {
			hi = len(g.snaps)
		}
	}
	for lo < hi {
		mid, n := (lo+hi+1)/2, 0
		for _, g := range groups {
			n += min(mid, len(g.snaps))
		}
		if n <= max {
			lo = mid
		} else {
			hi = mid - 1
		}
	}
	var out []Component
	for _, g := range groups {
		name := g.kind + "/" + g.id
		newest := g.snaps[0]
		c := Component{Index: g.parent + "/" + name, Parent: g.parent, Class: firstOf(pbsClass[g.kind], g.kind), Name: name,
			Descr: newest.note, Owner: newest.owner, Time: newest.time, Disk: newest.size, Count: int64(len(g.snaps))}
		out = append(out, c)
		for i, s := range g.snaps {
			if i >= lo && s.status != "verify failed" {
				continue
			}
			at := time.Unix(s.time, 0).UTC().Format(time.RFC3339)
			out = append(out, Component{Index: c.Index + "/" + at, Parent: c.Index, Class: "Snapshot", Name: name + "/" + at,
				Time: s.time, Disk: s.size, Status: s.status, Tags: s.flags, Owner: s.owner, Descr: s.note})
		}
	}
	return out
}

// Resources is the machine's CPU, memory and root file system (/nodes/localhost/status) and how full each datastore is.
func (p *pbs) Resources(ctx context.Context) (Resources, error) {
	v, err := p.get(ctx, "/nodes/localhost/status")
	if err != nil {
		return Resources{}, err
	}
	m, _ := v.(map[string]any)
	var out Resources
	if _, ok := m["cpu"]; ok {
		out.CPU = &CPU{Now: flt(m["cpu"]) * 100}
	}
	for _, x := range []struct{ key, name string }{{"memory", "Memory"}, {"swap", "Swap"}} {
		mm, _ := m[x.key].(map[string]any)
		if total := num(mm["total"]); total > 0 {
			used := num(mm["used"])
			out.Memory = append(out.Memory, Memory{Name: x.name, Total: total, Used: used, Free: total - used, UsedPercent: float64(used) * 100 / float64(total)})
		}
	}
	disk := func(name string, total, used int64) {
		if total > 0 {
			out.Storage = append(out.Storage, Storage{Name: name, Size: total, Free: total - used, UsedPercent: float64(used) * 100 / float64(total)})
		}
	}
	root, _ := m["root"].(map[string]any)
	disk("/", num(root["total"]), num(root["used"]))
	if u, err := p.get(ctx, "/status/datastore-usage"); err == nil {
		for _, r := range rows(u) {
			disk("datastore "+str(r["store"]), num(r["total"]), num(r["used"]))
		}
	}
	return out, nil
}
