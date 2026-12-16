package nms

import (
	"strings"
	"testing"
	"time"

	"indir/device"
)

// A device that answers only in part, and a full disk on it, have alert readings of their own; read-only images do not count.
func TestAlertStatesPartialAndDisk(t *testing.T) {
	s := &Service{devs: map[string]*devState{}, owner: map[string]string{"srv": "n1"}, selfID: "n1"}
	s.devs["srv"] = &devState{last: &Snapshot{Device: "srv", Status: "warn", Detail: "1 of 3 reads failed: routes: timeout", Errors: map[string]string{"routes": "timeout"},
		Resources: &device.Resources{Storage: []device.Storage{{Name: "/", UsedPercent: 97}, {Name: "/snap/core/1", UsedPercent: 100}, {Name: "/data", UsedPercent: 40}}}}}
	var bad, all []string
	for _, a := range s.AlertStates() {
		all = append(all, a.Rule+" "+a.Subject)
		if a.Rule == "device_disk_high" {
			if a.Value > 90 {
				bad = append(bad, a.Rule+" "+a.Subject)
			}
			continue
		}
		if a.Bad {
			bad = append(bad, a.Rule+" "+a.Subject)
		}
	}
	if got := strings.Join(bad, "; "); got != "device_partial srv; device_disk_high srv /" {
		t.Errorf("bad: %s", got)
	}
	if strings.Contains(strings.Join(all, ";"), "/snap/") {
		t.Errorf("a read-only image was reported: %v", all)
	}
}

// Interface errors and use, a hot sensor, a device that has just restarted and a node whose polls start late each have a reading;
// a quiet interface, a sensor that is not there and a device that has been up for days have none.
func TestAlertStatesInterfacesTemperatureRestartLate(t *testing.T) {
	s := &Service{devs: map[string]*devState{}, owner: map[string]string{"sw": "n1", "fw": "n1"}, selfID: "n1"}
	now := time.Now().Unix()
	u := func(v float64) *float64 { return &v }
	f := func(c float64) *float64 { return &c }
	s.devs["sw"] = &devState{ratesAt: now, rates: map[string]IfRate{
		"Gi1": {InErr: 4, OutErr: 3, InUtil: u(10)},
		"Gi2": {InUtil: u(40), OutUtil: u(95)},
		"Gi3": {},
	}, last: &Snapshot{Device: "sw", Status: "ok", LateS: 200, Facts: &device.Facts{UptimeS: 120}, FactsAt: now - 60,
		Resources: &device.Resources{Sensors: []device.Sensor{
			{Name: "inlet", Kind: "temperature", Reading: f(80), Units: "C"},
			{Name: "cpu", Kind: "temperature", Reading: f(167), Units: "F"},
			{Name: "gone", Kind: "temperature", Reading: f(-1), Units: "C"},
		}}}}
	s.devs["fw"] = &devState{last: &Snapshot{Device: "fw", Status: "ok", LateS: 30, Facts: &device.Facts{UptimeS: 86400 * 30}, FactsAt: now - 60}}
	got := map[string]float64{}
	for _, a := range s.AlertStates() {
		got[a.Rule+" "+a.Subject] = a.Value
	}
	want := map[string]float64{
		"device_interface_errors sw Gi1": 7,
		"device_interface_util sw Gi2":   95,
		"device_temp_high sw inlet":      80,
		"node_poll_late ":                200,
	}
	for k, v := range want {
		if g, ok := got[k]; !ok || g != v {
			t.Errorf("%q: got %v (%v), want %v", k, g, ok, v)
		}
	}
	if v, ok := got["device_temp_high sw cpu"]; !ok || v < 74 || v > 76 { // 167 °F
		t.Errorf("Fahrenheit sensor: %v %v", v, ok)
	}
	if v, ok := got["device_rebooted sw"]; !ok || v < 2 || v > 4 { // up 120 s when read a minute ago
		t.Errorf("restart: %v %v", v, ok)
	}
	for _, k := range []string{"device_interface_errors sw Gi2", "device_interface_util sw Gi1", "device_interface_util sw Gi3", "device_temp_high sw gone", "device_rebooted fw"} {
		if _, ok := got[k]; ok {
			t.Errorf("%q should not be reported", k)
		}
	}
}

// What an interface moved between two samples becomes errors a second and the use of the link.
func TestRatesBetweenFeedsTheRules(t *testing.T) {
	a := Sample{T: 100, If: IfCounters{"Gi1": {0, 0, 0, 0, 0, 0, 0, 0, 0, 1000}}}
	b := Sample{T: 160, If: IfCounters{"Gi1": {0, 0, 0, 0, 0, 0, 600, 0, 0, 1000}}}
	r := ratesBetween(a, b, nil)["Gi1"]
	if r.InErr+r.OutErr+r.InDisc+r.OutDisc == 0 {
		t.Errorf("no error rate was worked out: %+v", r)
	}
}

// What a device's poll gives carries the time of that poll, so that a rule counts the poll once; a node's own readings carry none.
func TestAlertStatesCarryThePollTime(t *testing.T) {
	s := &Service{devs: map[string]*devState{}, owner: map[string]string{"a": "n1", "b": "n1"}, selfID: "n1"}
	s.devs["a"] = &devState{last: &Snapshot{Device: "a", Status: "bad", Detail: "timeout", At: 1111}}
	s.devs["b"] = &devState{last: &Snapshot{Device: "b", Status: "ok", At: 2222, LateS: 130}}
	for _, a := range s.AlertStates() {
		switch {
		case a.Rule == "node_poll_late":
			if a.At != 0 {
				t.Errorf("%s has a poll time", a.Rule)
			}
		case strings.HasSuffix(a.Subject, "a") && a.Subject == "a", a.Subject == "b":
			want := int64(1111)
			if a.Subject == "b" {
				want = 2222
			}
			if a.At != want {
				t.Errorf("%s %s: At %d, want %d", a.Rule, a.Subject, a.At, want)
			}
		}
	}
}

// A part that a poll does not read again keeps the time of its own reading: the rule counts it once.
func TestAlertStatesCarryTheTimeOfTheirOwnReading(t *testing.T) {
	s := &Service{devs: map[string]*devState{}, owner: map[string]string{"r": "n1"}, selfID: "n1"}
	s.devs["r"] = &devState{last: &Snapshot{Device: "r", Status: "ok", At: 9000,
		Peers: &device.PeerReport{Peers: []device.Peer{{Protocol: "bgp", Address: "10.0.0.1", State: "Idle"}}}, PeersAt: 8700,
		Probes: []device.Probe{{ID: "p1", State: "fail"}}, ProbesAt: 9000}}
	got := map[string]int64{}
	for _, a := range s.AlertStates() {
		got[a.Rule] = a.At
	}
	if got["device_session_down"] != 8700 || got["device_probe_failing"] != 9000 || got["device_down"] != 9000 {
		t.Errorf("poll times: %v", got)
	}
}

// A transceiver past a limit of its own is reported by its own rule, not as a failed part; a port that is down has no light to report.
func TestAlertStatesTransceiverLight(t *testing.T) {
	s := &Service{devs: map[string]*devState{}, owner: map[string]string{"sw": "n1"}, selfID: "n1"}
	up, down := true, false
	r := func(v float64) *float64 { return &v }
	s.devs["sw"] = &devState{last: &Snapshot{Device: "sw", Status: "ok", At: 5000, ResAt: 4900,
		Ports: []device.Port{{Interface: device.Interface{Name: "Ethernet1", AdminUp: &up, OperUp: &up}}, {Interface: device.Interface{Name: "Ethernet2", AdminUp: &up, OperUp: &down}},
			{Interface: device.Interface{Name: "1/1/3", AdminUp: &up, OperUp: &up}}},
		Resources: &device.Resources{Sensors: []device.Sensor{
			{Name: "Ethernet1 Rx power", Kind: "optic", Units: "dBm", Reading: r(-22), State: "critical"},
			{Name: "Ethernet1 Tx power", Kind: "optic", Units: "dBm", Reading: r(-2), State: "ok"},
			{Name: "Ethernet2 Rx power", Kind: "optic", Units: "dBm", Reading: r(-40), State: "critical"},
			{Name: "1/1/3 lane 2 Rx power", Kind: "optic", Units: "dBm", Reading: r(-12), State: "warning"},
		}}}}
	bad := map[string]bool{}
	for _, a := range s.AlertStates() {
		if a.Rule == "device_part_failed" {
			t.Errorf("an optic was reported as a failed part: %+v", a)
		}
		if a.Rule == "device_optic" {
			bad[a.Subject] = a.Bad
			if a.At != 4900 {
				t.Errorf("the reading time is %d", a.At)
			}
		}
	}
	if len(bad) != 3 || !bad["sw Ethernet1 Rx power"] || bad["sw Ethernet1 Tx power"] || !bad["sw 1/1/3 lane 2 Rx power"] {
		t.Errorf("states: %v", bad)
	}
	if _, ok := bad["sw Ethernet2 Rx power"]; ok {
		t.Error("a port that is down was reported")
	}
}

func TestIfKeySpellings(t *testing.T) {
	for _, p := range [][2]string{{"TenGigabitEthernet1/1/1", "Te1/1/1"}, {"GigabitEthernet1/0/2", "Gi1/0/2"}, {"HundredGigE1/0/1", "Hu1/0/1"}, {"Ethernet1/1", "Eth1/1"}, {"xe-0/0/0", "xe-0/0/0"}} {
		if ifKey(p[0]) != ifKey(p[1]) {
			t.Errorf("%s and %s are one port: %q %q", p[0], p[1], ifKey(p[0]), ifKey(p[1]))
		}
	}
	if ifKey("Gi1/0/1") == ifKey("Te1/0/1") {
		t.Error("two ports")
	}
}
