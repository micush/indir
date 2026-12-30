package main

import (
	"encoding/json"
	"strings"
	"testing"

	"indir/internal/core"
)

func TestGatewayPlace(t *testing.T) {
	f := func(v float64) *float64 { return &v }
	g := core.DefaultGroup()
	g.GroupID, g.VIP4, g.Interface, g.Key = 7, "10.0.0.1/24", "eth0", "0123456789abcdef"
	for _, x := range []struct {
		lat, lon *float64
		err      string
	}{{nil, nil, ""}, {f(0), f(0), ""}, {f(42.7), f(23.32), ""}, {f(-90), f(180), ""}, {f(1), nil, "both"}, {nil, f(1), "both"}, {f(91), f(0), "latitude"}, {f(0), f(-181), "longitude"}} {
		g.Latitude, g.Longitude = x.lat, x.lon
		if err := g.Validate(); (err == nil) != (x.err == "") || err != nil && !strings.Contains(err.Error(), x.err) {
			t.Errorf("%v %v: %v", x.lat, x.lon, err)
		}
	}
	// shared with the cluster, and a gateway without a place keeps the hash it had
	dc := core.NewDaemonConfig()
	g.Latitude, g.Longitude = nil, nil
	dc.Groups = []core.GroupConfig{g}
	b, _ := json.Marshal(core.SharedOf(dc))
	if strings.Contains(string(b), "latitude") {
		t.Errorf("an unset place is written: %s", b)
	}
	before := core.SharedOf(dc).Hash()
	dc.Groups[0].Latitude, dc.Groups[0].Longitude = f(0), f(23.32)
	sh := core.SharedOf(dc)
	if sh.Hash() == before {
		t.Error("the place is not part of the shared settings")
	}
	back := core.DefaultGroup()
	core.ApplySharedGroup(&back, sh.Groups[0])
	if back.Latitude == nil || *back.Latitude != 0 || back.Longitude == nil || *back.Longitude != 23.32 {
		t.Errorf("after the way to another node: %v %v", back.Latitude, back.Longitude)
	}
	// refused while a node would drop it
	cur := core.NewDaemonConfig()
	cur.Groups = []core.GroupConfig{g}
	old := []core.PeerView{{Hostname: "indir8", Version: "448"}}
	if err := gatewayPlacesNeedNewNodes(cur, dc, old); err == nil || !strings.Contains(err.Error(), "indir8") {
		t.Errorf("a node on 448: %v", err)
	}
	if err := gatewayPlacesNeedNewNodes(dc, dc, old); err != nil {
		t.Errorf("nothing changed: %v", err)
	}
	if err := gatewayPlacesNeedNewNodes(cur, dc, []core.PeerView{{Hostname: "indir8", Version: "449"}}); err != nil {
		t.Errorf("a node on 449: %v", err)
	}
}
