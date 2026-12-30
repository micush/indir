package mcp

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"

	"indir/internal/core"
)

// A BGP session of edge1 drops after a change on core1, its neighbor.  The fake answers what the API answers, for the window asked.
type tshootFake struct {
	mu     sync.Mutex
	asked  []*url.URL
	answer map[string]func(q url.Values) (string, error)
}

func tshootSetup(t *testing.T, t0 int64) *tshootFake {
	f := &tshootFake{}
	oldG, oldP, oldA := nmsGet, alertPeers, alertsOf
	t.Cleanup(func() { nmsGet, alertPeers, alertsOf = oldG, oldP, oldA })
	nmsGet = func(c *mcpCtx, path string) (json.RawMessage, error) {
		u, err := url.Parse(path)
		if err != nil {
			t.Errorf("path %q: %v", path, err)
			return nil, err
		}
		f.mu.Lock()
		f.asked = append(f.asked, u)
		h := f.answer[u.Path]
		f.mu.Unlock()
		if h == nil {
			return nil, fmt.Errorf("no answer for %s", u.Path)
		}
		s, err := h(u.Query())
		return json.RawMessage(s), err
	}
	alertPeers = func(*mcpCtx) []core.PeerView { return []core.PeerView{{Hostname: "n1", Self: true}} }
	alertsOf = func(*mcpCtx, string) (json.RawMessage, error) {
		return json.RawMessage(fmt.Sprintf(`{"now":%d,"alerts":[
			{"id":"a1","rule":"device_session_down","title":"Routing session down","subject":"edge1 bgp 10.0.0.1","message":"BGP to core1 is idle","severity":"critical","opened":%d},
			{"id":"a2","rule":"device_down","title":"Device down","subject":"edge10","message":"no answer","severity":"critical","opened":%d},
			{"id":"a3","rule":"cpu_high","title":"CPU busy","subject":"","message":"95%%","severity":"warning","opened":%d},
			{"id":"a4","rule":"device_cpu_high","title":"Device CPU busy","subject":"edge1","message":"old","severity":"warning","opened":%d,"closed":%d}]}`,
			t0+1000, t0+60, t0+70, t0, t0-90000, t0-80000)), nil
	}
	f.answer = map[string]func(url.Values) (string, error){
		"/api/nms/devices": func(url.Values) (string, error) {
			return `{"nodes":{"p1":"n1"},"devices":[{"name":"edge1","platform":"iosxe","address":"10.0.0.2","poller":"p1","snap":{"status":"warn"}},
				{"name":"core1.example.com","platform":"nxos","address":"10.9.0.1","poller":"p1","snap":{"status":"ok"}},
				{"name":"edge10","platform":"iosxe","address":"10.9.0.10","poller":"p1","snap":{"status":"bad"}},{"name":"far1","platform":"eos","address":"10.9.0.11","poller":"p1","snap":{"status":"ok"}}]}`, nil
		},
		"/api/nms/device": func(url.Values) (string, error) {
			return fmt.Sprintf(`{"notes":"uplink moved in June","snap":{"at":%d,"status":"warn","detail":"1 session down","neighbors":[{"protocol":"lldp","local_port":"Te1/0/1","remote_name":"core1","remote_port":"Eth1/1"},{"protocol":"cdp","local_port":"Gi1/0/9","remote_name":"phone77"}],
				"peers":{"peers":[{"protocol":"bgp","address":"10.0.0.1","state":"idle","up":false,"remote_as":65001},{"protocol":"bgp","address":"10.0.0.9","state":"idle","admin_down":true}]}}}`, t0+900), nil
		},
		"/api/nms/fleet": func(url.Values) (string, error) {
			return `{"rows":[{"device":"core1.example.com","address":"10.0.0.1","interface":"Eth1/1"},{"device":"far1","address":"10.7.7.7"},{"device":"edge10","address":"10.7.7.7"}]}`, nil
		},
		"/api/nms/events": func(q url.Values) (string, error) {
			own := fmt.Sprintf(`{"t":%d,"device":"edge1","kind":"bgp","subject":"10.0.0.1","severity":"bad","text":"BGP 10.0.0.1 went from established to idle"}`, t0+55)
			if q.Get("device") == "edge1" {
				return `{"events":[` + own + `]}`, nil
			}
			return fmt.Sprintf(`{"events":[%s,{"t":%d,"device":"core1.example.com","kind":"interface","subject":"Eth1/1","severity":"info","text":"Eth1/1 description changed"},
				{"t":%d,"device":"edge10","kind":"device","severity":"bad","text":"stopped answering"},{"t":%d,"device":"far1","kind":"inventory","severity":"info","text":"Added a fan"}]}`, own, t0+50, t0+58, t0+59), nil
		},
		"/api/nms/logs": func(q url.Values) (string, error) {
			ms := t0 * 1000
			msg := func(at int64, dev, sev, text string) string {
				b, _ := json.Marshal(map[string]any{"t": ms + at*1000, "device": dev, "severity": sev, "program": "p", "message": text})
				return string(b)
			}
			var l []string
			switch {
			case q.Get("device") == "":
				l = []string{msg(10, "core1.example.com", "warning", "route-map OUT changed"), msg(11, "far1", "err", "not connected to it")}
			case q.Get("severity") != "":
				l = []string{msg(20, "", "err", "%BGP-3-NOTIFICATION: sent to neighbor 10.0.0.1"), msg(30, "", "warning", "retry 1 of 9"), msg(31, "", "warning", "retry 2 of 9"), msg(45, "", "warning", "retry 3 of 9")}
			default:
				l = []string{msg(20, "", "err", "%BGP-3-NOTIFICATION: sent to neighbor 10.0.0.1"), msg(5, "", "notice", "%SYS-5-CONFIG_I: Configured from console by bob"), msg(6, "", "info", "session of user from download server")}
			}
			return `{"parts":[{"collector":"log1","data":{"messages":{"messages":[` + strings.Join(l, ",") + `]}}}]}`, nil
		},
		"/api/nms/configs": func(q url.Values) (string, error) {
			if q.Get("device") == "core1.example.com" {
				return fmt.Sprintf(`{"parts":[{"collector":"cfg1","backup":"core1.example.com","data":{"versions":[{"id":"v0","at":%d},{"id":"v1","at":%d},{"id":"v2","at":%d}]}}]}`, t0-900000, t0-90000, t0+7200), nil
			}
			return fmt.Sprintf(`{"parts":[{"collector":"cfg1","backup":"edge1","data":{"versions":[{"id":"v7","at":%d},{"id":"v8","at":%d}]}}]}`, t0-900000, t0-800000), nil
		},
		"/api/nms/configs/diff": func(q url.Values) (string, error) {
			if q.Get("from") != "v1" || q.Get("to") != "v2" || q.Get("backup") != "core1.example.com" || q.Get("collector") != "cfg1" {
				t.Errorf("diff asked for %v", q)
			}
			return `{"diff":{"hunks":[{"lines":[{"t":" ","s":"route-map OUT"},{"t":"-","s":" permit 10"},{"t":"+","s":" deny 10"}]}]}}`, nil
		},
		"/api/nms/flows": func(q url.Values) (string, error) {
			b, row := 7500, `{"group":{"src":"10.1.1.1","dst":"10.2.2.2"},"bytes":7500}`
			if q.Get("to") == fmt.Sprint(t0+60-3600) {
				b, row = 75000, `{"group":{"src":"10.1.1.1","dst":"10.2.2.2"},"bytes":75000}`
			}
			return fmt.Sprintf(`{"parts":[{"collector":"flow1","data":{"conversations":{"from":1000,"to":1600,"total":{"bytes":%d},"rows":[%s]}}}]}`, b, row), nil
		},
		"/api/nms/series": func(q url.Values) (string, error) {
			return fmt.Sprintf(`{"series":{"t":[%d,%d,%d,%d],"values":{"cpu":[10,20,null,90]}}}`, t0-5000, t0-4900, t0, t0+10), nil
		},
	}
	return f
}

func tshootCall(args map[string]any) (map[string]any, error) {
	r, err := tshootRun(&mcpCtx{ctx: context.Background(), args: args})
	if err != nil {
		return nil, err
	}
	b, _ := json.Marshal(r) // as the caller gets it
	return nmsData(b), nil
}

func TestTshootTool(t *testing.T) {
	t0 := time.Now().Unix() - 20000
	f := tshootSetup(t, t0)
	r, err := tshootCall(map[string]any{"alert": "a1"})
	if err != nil {
		t.Fatal(err)
	}
	if r["device"] != "edge1" || r["window"].(map[string]any)["at"] != tshootUTC(t0+60) || r["window"].(map[string]any)["from"] != tshootUTC(t0+60-3600) || r["window"].(map[string]any)["to"] != tshootUTC(t0+60+900) {
		t.Fatalf("device and window: %v %v", r["device"], r["window"])
	}
	if r["missing"] != nil {
		t.Errorf("everything answered, yet missing: %v", r["missing"])
	}
	var got []string
	last := ""
	for _, x := range r["timeline"].([]any) {
		m := x.(map[string]any)
		if m["time"].(string) < last {
			t.Errorf("not oldest first: %v", m)
		}
		last = m["time"].(string)
		got = append(got, fmt.Sprint(m["source"], " ", m["device"], " ", m["text"]))
	}
	want := []string{"log edge1 %SYS-5-CONFIG_I: Configured from console by bob", "log core1.example.com route-map OUT changed", "log edge1 %BGP-3-NOTIFICATION: sent to neighbor 10.0.0.1", "log edge1 retry 1 of 9",
		"event core1.example.com Eth1/1 description changed", "event edge1 BGP 10.0.0.1 went from established to idle", "alert edge1 Routing session down: BGP to core1 is idle", "config core1.example.com a changed configuration"}
	if len(got) != len(want) {
		t.Fatalf("timeline has %d lines:\n%s", len(got), strings.Join(got, "\n"))
	}
	for i := range want {
		if !strings.HasPrefix(got[i], want[i]) {
			t.Errorf("line %d is %q, want %q", i, got[i], want[i])
		}
	}
	if m := r["timeline"].([]any)[3].(map[string]any); m["count"] != 3.0 || m["until"] != tshootUTC(t0+45) {
		t.Errorf("the repeated message: %v", m)
	}
	rel := r["related"].([]any)
	if len(rel) != 1 || rel[0].(map[string]any)["device"] != "core1.example.com" || len(rel[0].(map[string]any)["how"].([]any)) != 2 {
		t.Errorf("related: %v", rel)
	}
	if e := r["elsewhere"].(map[string]any); e["devices_with_problems"] != 1.0 || fmt.Sprint(e["devices"]) != "[edge10]" {
		t.Errorf("elsewhere: %v", e)
	}
	cc := r["config_changes"].([]any)
	if len(cc) != 1 {
		t.Fatalf("config changes: %v", cc)
	}
	if c := cc[0].(map[string]any); c["device"] != "core1.example.com" || c["related"] != true || c["changes"] != "  route-map OUT\n-  permit 10\n+  deny 10\n" || c["not_before"] != tshootUTC(t0-90000) {
		t.Errorf("config change: %v", c)
	}
	if r["config_last_changed"] != nil {
		t.Errorf("last change of the device given beside a neighbor's: %v", r["config_last_changed"])
	}
	n := r["now"].(map[string]any)
	if n["notes"] != "uplink moved in June" || len(n["sessions_down"].([]any)) != 1 || n["sessions_down"].([]any)[0].(map[string]any)["device"] != "core1.example.com" {
		t.Errorf("now: %v", n)
	}
	if tr := r["traffic"].(map[string]any); tr["bits_per_sec"] != 100.0 || tr["bits_per_sec_before"] == nil {
		t.Errorf("traffic: %v", tr)
	}
	if h := r["health"].(map[string]any)["cpu"].(map[string]any); h["average_before"] != 15.0 || h["peak"] != 90.0 {
		t.Errorf("health: %v", h)
	}
	for _, u := range f.asked {
		if q := u.Query(); q.Get("from") != "" && strings.HasPrefix(u.Path, "/api/nms/") && !strings.HasSuffix(u.Path, "/diff") {
			if q.Get("to") == "" || q.Get("range") != "" {
				t.Errorf("asked %s", u)
			}
		}
	}
}

func TestTshootArguments(t *testing.T) {
	t0 := time.Now().Unix() - 20000
	tshootSetup(t, t0)
	for _, x := range []struct {
		args map[string]any
		err  string
	}{
		{map[string]any{}, "give device"}, {map[string]any{"device": "edge"}, "there is edge1, edge10"}, {map[string]any{"device": "zz"}, "no device"},
		{map[string]any{"alert": "zz"}, "there is no alert"}, {map[string]any{"alert": "a3"}, "is not about a device"},
		{map[string]any{"device": "edge1", "at": "yesterday"}, "at is a time"}, {map[string]any{"device": "edge1", "at": "2099-01-01 10:00"}, "future"},
	} {
		if _, err := tshootCall(x.args); err == nil || !strings.Contains(err.Error(), x.err) {
			t.Errorf("%v: %v", x.args, err)
		}
	}
	// a name without its domain, in any case; the longest name wins in a subject; the window ends now at the latest
	r, err := tshootCall(map[string]any{"device": "CORE1"})
	if err != nil || r["device"] != "core1.example.com" || r["window"].(map[string]any)["to"].(string) > tshootUTC(time.Now().Unix()) {
		t.Errorf("%v %v", err, r["window"])
	}
	if r, err := tshootCall(map[string]any{"alert": "a2"}); err != nil || r["device"] != "edge10" {
		t.Errorf("edge10's alert: %v %v", err, r["device"])
	}
	for _, s := range []string{"1798550000", "2026-12-29T13:13:20Z", "2026-12-29 13:13:20"} {
		if v, err := tshootAt(s); err != nil || v != 1798550000 {
			t.Errorf("%s: %d %v", s, v, err)
		}
	}
}

// What does not answer is named, and the rest is given.
func TestTshootMissing(t *testing.T) {
	t0 := time.Now().Unix() - 20000
	f := tshootSetup(t, t0)
	f.answer["/api/nms/configs"] = func(url.Values) (string, error) {
		return "", errors.New("configurations are not available to a read-only account")
	}
	f.answer["/api/nms/logs"] = func(url.Values) (string, error) {
		return `{"none":"No LogDirector is in the inventory"}`, nil
	}
	f.answer["/api/nms/flows"] = func(url.Values) (string, error) {
		return `{"parts":[{"collector":"flow1","error":"timeout"}]}`, nil
	}
	delete(f.answer, "/api/nms/device")
	r, err := tshootCall(map[string]any{"device": "edge1", "at": fmt.Sprint(t0 + 60)})
	if err != nil {
		t.Fatal(err)
	}
	m := r["missing"].(map[string]any)
	for k, v := range map[string]string{"configurations": "read-only", "logs": "No LogDirector", "traffic from flow1": "timeout", "the device's last poll": "no answer"} {
		if s, _ := m[k].(string); !strings.Contains(s, v) {
			t.Errorf("missing %q: %v", k, m)
		}
	}
	if len(r["timeline"].([]any)) != 2 || r["traffic"] != nil {
		t.Errorf("the event and the alert are still there: %v", r["timeline"])
	}
}

func TestTshootTimelineCut(t *testing.T) {
	var l []tshootItem
	for i := int64(0); i < 50; i++ {
		l = append(l, tshootNew(1000+i, map[string]any{"source": "event", "severity": "info", "text": "x"}, false))
	}
	l = append(l, tshootNew(5, map[string]any{"source": "event", "severity": "bad", "text": "far but bad"}, false))
	out, cut := tshootTimeline(l, 1049, 10)
	if len(out) != 10 || cut != 41 || out[0]["text"] != "far but bad" || out[9]["time"] != tshootUTC(1049) {
		t.Errorf("%d %d %v", len(out), cut, out)
	}
	text, n := tshootDiff(nmsData(json.RawMessage(`{"diff":{"hunks":[{"lines":[` + strings.TrimSuffix(strings.Repeat(`{"t":"+","s":"x"},`, 400), ",") + `]}]}}`)))
	if n != 400 || strings.Count(text, "\n") != tshootDiffLines {
		t.Errorf("a long diff: %d of %d", strings.Count(text, "\n"), n)
	}
}
