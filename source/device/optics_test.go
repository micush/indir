package device

import (
	"context"
	"testing"
)

func opticsByName(ss []Sensor) map[string]Sensor {
	m := map[string]Sensor{}
	for _, s := range ss {
		if s.Kind != "optic" {
			continue
		}
		m[s.Name] = s
	}
	return m
}

func wantOptic(t *testing.T, got map[string]Sensor, name, state string, reading float64) {
	t.Helper()
	s, ok := got[name]
	if !ok || s.Reading == nil || *s.Reading != reading || s.State != state || s.Kind != "optic" {
		t.Errorf("%s: %+v (want %.2f, %s)", name, s, reading, state)
	}
}

func TestOpticNumbers(t *testing.T) {
	for in, want := range map[string]float64{"-2.81": -2.81, "-2.81 dBm": -2.81, "0.52 mW / -2.81 dBm": -2.81, "35.5C": 35.5} {
		if f, ok := opticNum(in); !ok || f != want {
			t.Errorf("%q: %v %v", in, f, ok)
		}
	}
	for _, in := range []string{"", "N/A", "--", "-inf", "Undefined"} {
		if _, ok := opticNum(in); ok {
			t.Errorf("%q is a reading", in)
		}
	}
	lo, hi := -14.0, 1.0
	lw := -12.0
	l := opticLimits{LoAl: &lo, LoWn: &lw, HiAl: &hi}
	if l.state(-3) != "ok" || l.state(-13) != "warning" || l.state(-14) != "critical" || l.state(2) != "critical" || (opticLimits{}).state(-40) != "ok" {
		t.Error("limits")
	}
}

func TestEOSOptics(t *testing.T) {
	js := map[string]any{
		"show version": J{"memTotal": 1000, "memFree": 500}, "show processes top once": J{}, "show environment cooling": J{},
		"show environment temperature": J{}, "show environment power": J{},
		"show interfaces transceiver": J{"interfaces": J{
			"Ethernet1": J{"rxPower": -3.4, "txPower": -2.1, "temperature": 38.5},
			"Ethernet2": J{"rxPower": -22.0, "txPower": "N/A", "temperature": 30},
			"Ethernet3": J{"rxPower": nil},
		}},
		"show interfaces transceiver dom thresholds": J{"interfaces": J{
			"Ethernet2": J{"parameters": J{"rxPower": J{"lowAlarm": -18.0, "lowWarn": -15.0, "highWarn": 0.5, "highAlarm": 2.0}}},
		}},
	}
	d, _ := eosStub(t, js, nil)
	r, err := open(t, d, eosCred).(Resourcer).Resources(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	o := opticsByName(r.Sensors)
	wantOptic(t, o, "Ethernet1 Rx power", "ok", -3.4)
	wantOptic(t, o, "Ethernet1 Tx power", "ok", -2.1)
	wantOptic(t, o, "Ethernet1 temperature", "ok", 38.5)
	wantOptic(t, o, "Ethernet2 Rx power", "critical", -22)
	if _, ok := o["Ethernet2 Tx power"]; ok || len(o) != 5 {
		t.Errorf("a missing reading or an empty cage was listed: %v", o)
	}
}

func TestNXOSOptics(t *testing.T) {
	cli := nxCLI()
	cli["cli_show show interface transceiver details"] = `{"TABLE_interface":{"ROW_interface":[
	 {"interface":"Ethernet1/1","sfp":"present","TABLE_calibration":{"ROW_calibration":{"TABLE_detail":{"ROW_detail":{"temperature":"31.43","temp_alrm_hi":"75.00","temp_alrm_lo":"-5.00","temp_warn_hi":"70.00","temp_warn_lo":"0.00",
	   "tx_pwr":"-2.15","tx_pwr_alrm_hi":"1.99","tx_pwr_alrm_lo":"-11.40","tx_pwr_warn_hi":"-1.00","tx_pwr_warn_lo":"-9.40",
	   "rx_pwr":"-15.00","rx_pwr_alrm_hi":"1.99","rx_pwr_alrm_lo":"-18.70","rx_pwr_warn_hi":"-1.00","rx_pwr_warn_lo":"-14.00"}}}}},
	 {"interface":"Ethernet1/2","sfp":"not present"}]}}`
	d, _ := nxStub(t, cli, nil)
	drv, err := Open(d, nxCred)
	if err != nil {
		t.Fatal(err)
	}
	r, err := drv.(Resourcer).Resources(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	o := opticsByName(r.Sensors)
	wantOptic(t, o, "Ethernet1/1 Rx power", "warning", -15) // under its low warning limit (-14), over its low alarm limit (-18.7)
	wantOptic(t, o, "Ethernet1/1 Tx power", "ok", -2.15)
	wantOptic(t, o, "Ethernet1/1 temperature", "ok", 31.43)
	if len(o) != 3 {
		t.Errorf("optics: %v", o)
	}
}

func TestAOSCXOptics(t *testing.T) {
	ans := cxAnswers()
	st := ans["/system/interfaces?depth=2&selector=status"].(J)
	st["1%2F1%2F1"].(J)["pm_info"] = J{"rx_power": "-3.10", "tx_power": "-2.40", "temperature": "34.0",
		"rx_power_low_alarm": "-14.0", "rx_power_low_warning": "-11.0"}
	st["1%2F1%2F2"].(J)["pm_info"] = J{"rx_power": []any{"-2.0", "-12.5", "-1.0", "-2.0"}, "rx_power_low_alarm": "-14.0", "rx_power_low_warning": "-11.0"}
	d, _ := cxStub(t, ans)
	drv, err := Open(d, cxCred)
	if err != nil {
		t.Fatal(err)
	}
	a := drv.(*aoscx)
	o := opticsByName(a.optics(context.Background()))
	wantOptic(t, o, "1/1/1 Rx power", "ok", -3.1)
	wantOptic(t, o, "1/1/1 temperature", "ok", 34)
	wantOptic(t, o, "1/1/2 lane 2 Rx power", "warning", -12.5)
	if len(o) != 3+4 {
		t.Errorf("optics: %d %v", len(o), o)
	}
}

func TestJunosOptics(t *testing.T) {
	o := opticsByName(junOpen(t, &junState{}).(*junos).optics(context.Background()))
	wantOptic(t, o, "xe-0/0/0 Rx power", "ok", -3.4)
	wantOptic(t, o, "xe-0/0/0 Tx power", "ok", -2.1)
	wantOptic(t, o, "xe-0/0/0 temperature", "ok", 38)
	wantOptic(t, o, "et-0/0/1 lane 2 Rx power", "critical", -30) // the lane's own alarm flag is on
	wantOptic(t, o, "et-0/0/1 lane 1 Rx power", "ok", -2)
	if _, ok := o["ge-0/0/9 Rx power"]; ok {
		t.Error("a port with no transceiver has light")
	}
}
