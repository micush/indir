package nms

import (
	"context"
	"sort"
	"time"

	"indir/device"
)

// Debug is what the troubleshooting bundle keeps of the devices this node knows: what each snapshot holds and what failed, and for
// the platforms that can show it (ArubaOS-CX) a few of the device's own answers as they came, which is what to look at when a table
// is empty and the driver is not reading it the way the device writes it.
func (s *Service) Debug(ctx context.Context) map[string]any {
	type sum struct {
		Device      string            `json:"device"`
		Status      string            `json:"status"`
		Detail      string            `json:"detail,omitempty"`
		At          int64             `json:"at"`
		Errors      map[string]string `json:"errors,omitempty"`
		Unsupported map[string]bool   `json:"unsupported,omitempty"`
		Ports       int               `json:"ports"`
		Routes      int               `json:"routes_kept"`
		RouteCount  int               `json:"route_count"`
		RoutesAt    int64             `json:"routes_at"`
		RoutesErr   string            `json:"routes_err,omitempty"`
		DurationMS  int64             `json:"duration_ms"`
		FactsAt     int64             `json:"facts_at"`
		Peers       int               `json:"peers"`
		PeersAt     int64             `json:"peers_at"`
	}
	var sums []sum
	s.Store.eachSnapshot(func(sn *Snapshot) {
		x := sum{Device: sn.Device, Status: sn.Status, Detail: sn.Detail, At: sn.At, Errors: sn.Errors, Unsupported: sn.Unsupported, Ports: len(sn.Ports), Routes: len(sn.Routes), RouteCount: sn.RouteCount, RoutesAt: sn.RoutesAt, RoutesErr: sn.RoutesErr, DurationMS: sn.DurationMS, FactsAt: sn.FactsAt, PeersAt: sn.PeersAt}
		if sn.Peers != nil {
			x.Peers = len(sn.Peers.Peers)
		}
		sums = append(sums, x)
	})
	sort.Slice(sums, func(i, j int) bool { return sums[i].Device < sums[j].Device })
	out := map[string]any{"nms-snapshots": sums}
	raw := map[string]map[string]string{}
	devs, creds, _ := s.inventory()
	for _, d := range devs {
		if (d.Platform != "aoscx" && d.Platform != "junos") || d.Disabled {
			continue
		}
		cctx, cancel := context.WithTimeout(ctx, 40*time.Second)
		answers := map[string]string{}
		drv, err := s.open(d, creds[d.Credential])
		if err != nil {
			answers["open"] = err.Error()
		} else if rg, ok := drv.(device.RawGetter); !ok {
			answers["raw"] = "this driver cannot show raw answers"
			drv.Close(context.Background())
		} else {
			paths := []string{"/system/vrfs?depth=1", "/system/vrfs/default/routes?depth=1", "/system/vrfs/default/bfd_sessions?depth=2", "/system/vrfs/default/bgp_routers?depth=4", "/system/vlans?depth=2", "/system/vlans/1/macs?depth=2", "/system/vrfs/default/neighbors?depth=2"}
			if d.Platform == "junos" { // the RPCs of its Health tab
				paths = []string{"get-route-engine-information", "get-environment-information", "get-system-storage"}
			}
			for _, p := range paths {
				if v, err := rg.RawGet(cctx, p); err != nil {
					answers[p] = "error: " + err.Error()
				} else {
					answers[p] = v
				}
			}
			drv.Close(context.Background())
		}
		cancel()
		raw[d.Name] = answers
	}
	if len(raw) > 0 {
		out["raw-device-answers"] = raw
	}
	return out
}
