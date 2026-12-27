package web

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"time"

	"indir/internal/core"
	"indir/internal/nms"
)

// GET /api/search?q=  the box at the top of every page: everything the cluster knows that matches, the best first.
//
//	the devices (nms.Search): what every node polled of them, their routes, neighbors, inventory, events …
//	the inventory: every device as configured, polled yet or not (name, platform, address, tags)
//	the gateways: name, addresses, FQDNs, interfaces, anycast addresses, BGP neighbors
//	the nodes of the cluster: host name and addresses
//	the rest of the configuration: every value, secrets left out, with the Configure page it is on
//
// Each hit says where it was found (a device's tab, a gateway, a page), so a click takes the person there.

func (w *WebServer) handleSearch(rw http.ResponseWriter, r *http.Request, s *Session) {
	raw := strings.TrimSpace(r.URL.Query().Get("q"))
	if len(raw) > 200 {
		raw = raw[:200]
	}
	q := nms.ParseQuery(raw)
	if q.Empty() {
		core.WriteJSON(rw, http.StatusOK, map[string]any{"ok": true, "data": map[string]any{"hits": []nms.Hit{}, "query": raw}})
		return
	}
	var hits []nms.Hit
	var errs []nms.NodeError
	if nms.Svc != nil {
		ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
		hits, errs = nms.Svc.Search(ctx, raw)
		cancel()
	}
	if dc, _, err := w.Mg.LiveConfig(); err == nil {
		hits = append(hits, searchConfig(dc, q)...)
	}
	hits = append(hits, w.searchNodes(q)...)
	nms.SortHits(hits)
	more := len(hits) > nms.SearchMax
	if more {
		hits = hits[:nms.SearchMax]
	}
	if hits == nil {
		hits = []nms.Hit{}
	}
	core.WriteJSON(rw, http.StatusOK, map[string]any{"ok": true, "data": map[string]any{"hits": hits, "query": raw, "more": more, "node_errors": errs}})
}

// searchNodes: the cluster's nodes by host name and address (Monitor ▸ Cluster).
func (w *WebServer) searchNodes(q nms.Query) []nms.Hit {
	if w.Mg == nil || w.Mg.Cluster() == nil || !w.Mg.Cluster().Enabled() {
		return nil
	}
	var out []nms.Hit
	for _, p := range w.Mg.Cluster().View().Peers {
		name := core.FirstNonEmpty(p.Hostname, p.Addr)
		sc := nms.ScoreFields(q, append([]string{p.Hostname, p.Addr}, p.IPs...)...)
		for _, a := range append(append([]string{}, p.IPs...), p.GwIPs...) {
			if s := nms.AddrScore(q, a); s > sc {
				sc = s
			}
		}
		if sc > 0 {
			out = append(out, nms.Hit{Kind: "node", Title: name, Text: strings.Join(p.IPs, ", ") + " · version " + p.Version, Page: "nodes", Find: name, Score: sc})
		}
	}
	return out
}

// configPage is the Configure page a setting is on, by the start of its path.
func configPage(path string) string {
	top, rest, _ := strings.Cut(path, " › ")
	key, _, _ := strings.Cut(rest, " › ")
	switch top {
	case "cluster":
		return "cfg_general"
	case "web":
		return "cfg_web"
	case "settings":
		switch {
		case strings.HasPrefix(key, "device") || strings.HasPrefix(key, "nms_") || strings.HasPrefix(key, "interface_") || key == "poll_s":
			return "cfg_devices"
		case strings.HasPrefix(key, "mcp"):
			return "cfg_mcp"
		case strings.HasPrefix(key, "privacy"):
			return "cfg_privacy"
		case strings.HasPrefix(key, "alert"):
			return "cfg_alerts"
		case strings.HasPrefix(key, "billing"):
			return "cfg_billing"
		case strings.HasPrefix(key, "backup"):
			return "cfg_backup"
		case strings.HasPrefix(key, "snmp") || strings.HasPrefix(key, "lldp") || strings.HasPrefix(key, "syslog") || strings.HasPrefix(key, "metrics"):
			return "cfg_monitoring"
		case strings.HasPrefix(key, "anycast") || strings.HasPrefix(key, "bgp") || strings.HasPrefix(key, "ospf"):
			return "anycast"
		}
	}
	return "cfg_general"
}

// searchConfig: the inventory, the gateways and every other value of the configuration (secrets never).
func searchConfig(dc *core.DaemonConfig, q nms.Query) []nms.Hit {
	var out []nms.Hit
	// the inventory: a device as configured (it may not be polled yet); its page is where it is
	for _, d := range dc.Settings.Devices {
		sc := nms.ScoreFields(q, append([]string{d.Name, d.Platform, d.Address, d.PollNode}, d.Tags...)...)
		if s := nms.AddrScore(q, d.Address); s > sc {
			sc = s
		}
		if sc > 0 {
			out = append(out, nms.Hit{Kind: "device", Device: d.Name, Title: d.Name, Text: strings.Join(nonEmpty(d.Platform, d.Address, strings.Join(d.Tags, " ")), " · "), Score: sc + 5})
		}
	}
	// the gateways: shown on Topology
	for _, g := range dc.Groups {
		name := g.Name
		if name == "" {
			name = core.FirstNonEmpty(core.FirstNonEmpty(strings.Split(g.VIP4, "/")[0], strings.Split(g.VIP6, "/")[0]), fmt.Sprint("gateway ", g.GroupID))
		}
		var gm map[string]any
		if b, err := json.Marshal(g); err == nil && json.Unmarshal(b, &gm) == nil {
			delete(gm, "devices") // a device is found as itself
			n := 0
			nms.WalkValues(gm, "", func(path, v string) bool {
				sc := nms.ScoreFields(q, v)
				if s := nms.AddrScore(q, v); s > sc {
					sc = s
				}
				if sc > 0 {
					out = append(out, nms.Hit{Kind: "gateway", Title: name, Text: path + ": " + v, Gateway: g.GroupID, Page: "topology", Find: v, Score: sc + 2})
					n++
				}
				return n < 10
			})
		}
	}
	// everything else, by its path: "web › ldap_servers: ldap.example.com"
	var all map[string]any
	if b, err := json.Marshal(dc); err == nil && json.Unmarshal(b, &all) == nil {
		delete(all, "groups")
		if st, ok := all["settings"].(map[string]any); ok {
			delete(st, "devices")
		}
		n := 0
		nms.WalkValues(all, "", func(path, v string) bool {
			sc := nms.ScoreFields(q, path, v)
			if s := nms.AddrScore(q, v); s > sc {
				sc = s
			}
			if sc > 0 {
				out = append(out, nms.Hit{Kind: "setting", Title: path, Text: v, Page: configPage(path), Find: v, Score: sc - 5})
				n++
			}
			return n < 40
		})
	}
	return out
}

func nonEmpty(ss ...string) []string {
	var out []string
	for _, s := range ss {
		if strings.TrimSpace(s) != "" {
			out = append(out, s)
		}
	}
	return out
}
