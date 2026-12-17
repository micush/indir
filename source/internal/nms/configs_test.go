package nms

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"

	"indir/device"
	"indir/internal/core"
)

type fakeCfg struct {
	fakeCollector
	calls *[]string
	args  *[]map[string]any
}

func (f fakeCfg) Read(_ context.Context, tool string, args map[string]any) (any, error) {
	*f.calls = append(*f.calls, tool)
	*f.args = append(*f.args, args)
	switch tool {
	case "backup_devices":
		return map[string]any{"devices": []any{
			map[string]any{"name": "sw_1", "address": "10.0.0.1"},
			map[string]any{"name": "core-fw", "address": "fw1.example"},
		}}, nil
	case "backup_versions":
		if args["device"] == "boom" {
			return nil, errors.New("locked")
		}
		return map[string]any{"device": args["device"], "versions": []any{map[string]any{"id": "1700000000-aaaaaaaaaaaa", "at": 1700000000.0}}}, nil
	case "backup_diff":
		return map[string]any{"diff": map[string]any{"added": 1.0}}, nil
	case "list_nodes":
		return []any{map[string]any{"addr": "cfg1.example:11162", "primary": true, "reachable": true}}, nil
	case "backup_get":
		return map[string]any{"text": "hostname x", "more": false}, nil
	}
	return nil, errors.New("unknown tool " + tool)
}

func cfgService(t *testing.T, devs []device.Device) (*Service, *[]string, *[]map[string]any) {
	s, err := NewService(nil, nil, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	var mu sync.Mutex
	var calls []string
	var args []map[string]any
	s.invFn = func() ([]device.Device, map[string]device.Credential, []core.GroupConfig) {
		return devs, map[string]device.Credential{"k": {Name: "k", Token: "t"}}, nil
	}
	s.open = func(d device.Device, c device.Credential) (device.Driver, error) {
		return fakeCfg{fakeCollector: fakeCollector{kind: "cfg", mu: &mu, calls: &calls, args: &args}, calls: &calls, args: &args}, nil
	}
	return s, &calls, &args
}

func TestConfigsFindsTheDeviceByNameThenAddress(t *testing.T) {
	devs := []device.Device{
		{Name: "sw 1", Platform: "iosxe", Address: "10.0.0.1", Credential: "x"},     // cfgdir calls it sw_1
		{Name: "fw1", Platform: "fortios", Address: "FW1.example", Credential: "x"}, // named differently there: found by address
		{Name: "new", Platform: "eos", Address: "10.9.9.9", Credential: "x"},
		{Name: "cfg1", Platform: "cfgdir", Address: "10.7.0.1", Credential: "k"},
		{Name: "cfg2", Platform: "cfgdir", Address: "10.7.0.2", Credential: "k", Disabled: true},
	}
	s, _, args := cfgService(t, devs)
	for _, c := range [][2]string{{"sw 1", "sw_1"}, {"fw1", "core-fw"}, {"new", "new"}} { // in order: the last one asked is checked below
		name, want := c[0], c[1]
		rep, err := s.Configs(context.Background(), name)
		if err != nil || len(rep.Parts) != 1 || rep.Parts[0].Collector != "cfg1" || rep.Parts[0].Backup != want || rep.Parts[0].Error != "" {
			t.Fatalf("%s: %+v %v", name, rep, err)
		}
	}
	last := (*args)[len(*args)-1]
	if last["device"] != "new" {
		t.Fatalf("asked for %v", last)
	}
	if _, err := s.Configs(context.Background(), "nobody"); err == nil {
		t.Fatal("a device that is not in the inventory")
	}
}

func TestConfigsNoCollectorSaysWhy(t *testing.T) {
	s, _, _ := cfgService(t, []device.Device{{Name: "sw1", Platform: "iosxe", Address: "10.0.0.1"}})
	rep, err := s.Configs(context.Background(), "sw1")
	if err != nil || rep.None == "" || !strings.Contains(rep.None, "cfgdir") {
		t.Fatalf("%+v %v", rep, err)
	}
}

func TestConfigDiffAndTextCheckTheirArguments(t *testing.T) {
	devs := []device.Device{{Name: "sw1", Platform: "iosxe", Address: "10.0.0.1"}, {Name: "cfg1", Platform: "cfgdir", Address: "10.7.0.1", Credential: "k"}}
	s, _, args := cfgService(t, devs)
	ctx := context.Background()
	if _, err := s.ConfigDiff(ctx, "cfg1", "sw1", "1700000000-aaaaaaaaaaaa", "latest", true, 3); err != nil {
		t.Fatal(err)
	}
	a := (*args)[len(*args)-1]
	if a["from"] != "1700000000-aaaaaaaaaaaa" || a["to"] != "latest" || a["hide_noise"] != true || a["context"] != 3 {
		t.Fatalf("%v", a)
	}
	if _, err := s.ConfigDiff(ctx, "cfg1", "sw1", "2026-12-05-163857", "latest", true, 3); err != nil {
		t.Fatalf("a version named by date and time: %v", err)
	}
	for _, bad := range []string{"../x", "x", "1700000000-AAAA", "latest;rm"} {
		if _, err := s.ConfigDiff(ctx, "cfg1", "sw1", bad, "latest", true, 3); err == nil {
			t.Fatalf("version %q was taken", bad)
		}
		if _, err := s.ConfigText(ctx, "cfg1", "sw1", bad, 0); err == nil {
			t.Fatalf("version %q was taken for text", bad)
		}
	}
	if _, err := s.ConfigText(ctx, "nope", "sw1", "latest", 0); err == nil {
		t.Fatal("a collector that is not in the inventory")
	}
	if _, err := s.ConfigText(ctx, "cfg1", "sw1", "latest", -1); err == nil {
		t.Fatal("negative offset")
	}
}

func TestBackupName(t *testing.T) {
	for in, want := range map[string]string{"sw 1": "sw_1", "a/b": "a_b", ".x.": "x", "ok-1.2": "ok-1.2"} {
		if got := backupName(in); got != want {
			t.Errorf("%q: %q want %q", in, got, want)
		}
	}
}

// The Flows, Logs and Configs tabs exist only where a FlowDirector, LogDirector or ConfigDirector is in the inventory.
func TestCollectorKindsFollowTheInventory(t *testing.T) {
	s, _, _ := cfgService(t, []device.Device{{Name: "sw1", Platform: "iosxe"}})
	if k := s.CollectorKinds(); k["flow"] || k["log"] || k["cfg"] {
		t.Fatalf("no collector configured: %v", k)
	}
	s, _, _ = cfgService(t, []device.Device{{Name: "c1", Platform: "cfgdir"}, {Name: "l1", Platform: "logdir"}, {Name: "f1", Platform: "flowdir", Disabled: true}})
	if k := s.CollectorKinds(); !k["cfg"] || !k["log"] || k["flow"] {
		t.Fatalf("cfgdir and logdir configured, flowdir disabled: %v", k)
	}
}

// A device's Configs come from the ConfigDirector on its own gateway; when that one is down the next is asked, one at a time.
func TestConfigsGatewayFirstThenNext(t *testing.T) {
	devs := []device.Device{
		{Name: "sw1", Platform: "iosxe", Address: "10.0.0.1", Credential: "x"},
		{Name: "cfgA", Platform: "cfgdir", Address: "10.7.0.1", Credential: "k"},
		{Name: "cfgB", Platform: "cfgdir", Address: "10.7.0.2", Credential: "k"},
	}
	s, _, _ := cfgService(t, devs)
	groups := []core.GroupConfig{{GroupID: 1, Devices: []string{"sw1", "cfgB"}}, {GroupID: 2, Devices: []string{"cfgA"}}}
	s.invFn = func() ([]device.Device, map[string]device.Credential, []core.GroupConfig) {
		return devs, map[string]device.Credential{"k": {Name: "k", Token: "t"}}, groups
	}
	var opened []string
	down := map[string]bool{}
	inner := s.open
	s.open = func(d device.Device, c device.Credential) (device.Driver, error) {
		opened = append(opened, d.Name)
		if down[d.Name] {
			return nil, errors.New("connection refused")
		}
		return inner(d, c)
	}
	rep, err := s.Configs(context.Background(), "sw1")
	if err != nil || rep.Scope != "gateway" || len(rep.Parts) != 1 || rep.Parts[0].Collector != "cfgB" || strings.Join(opened, ",") != "cfgB" {
		t.Fatalf("its gateway's ConfigDirector only: %v opened %v %+v", err, opened, rep)
	}
	opened = nil
	down["cfgB"] = true
	rep, err = s.Configs(context.Background(), "sw1")
	if err != nil || rep.Scope != "other" || len(rep.Parts) != 2 || rep.Parts[0].Error == "" || rep.Parts[1].Collector != "cfgA" || strings.Join(opened, ",") != "cfgB,cfgA" {
		t.Fatalf("the next when the first is down: %v opened %v %+v", err, opened, rep)
	}
}

// The Configs tab's right-click menu opens ConfigDirector's own web page: its address is one port below the cluster port of its node.
func TestConfigsSaysWhereTheWebPageIs(t *testing.T) {
	lookup, answers := guiLookup, guiAnswers
	t.Cleanup(func() { guiLookup, guiAnswers = lookup, answers })
	guiAnswers = func(_ context.Context, hp string) bool { return hp == "10.7.0.9:11161" }
	s, _, _ := cfgService(t, []device.Device{{Name: "sw9", Platform: "eos", Address: "10.0.0.9"}, {Name: "cfg-web", Platform: "cfgdir", Address: "10.7.0.9", Credential: "k"}})
	rep, err := s.Configs(context.Background(), "sw9")
	if err != nil || len(rep.Parts) != 1 || rep.Parts[0].GUI != "https://10.7.0.9:11161" {
		t.Fatalf("%+v %v", rep, err)
	}
}
