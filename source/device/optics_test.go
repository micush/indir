package device

import (
	"context"
	"net/http"
	"strings"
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

// Without a pm_monitor the readings come from pm_info, and they are milliwatts there too.  The answers are those of a real
// switch (8360, 10.10, REST v10.09): a 100G BiDi, two lanes in a module that is listed with four, and a single-lane SFP.
func TestAOSCXOptics(t *testing.T) {
	ans := cxAnswers()
	st := ans["/system/interfaces?depth=2&selector=status"].(J)
	bidi := J{"dom_supported": true, "temperature": 49.4766, "vcc": 3.2834, "xcvr_desc": "100G-BiDi", "rx_los_state": "asserted",
		"rx_power_high_alarm_threshold": 3.1622, "rx_power_high_warning_threshold": 2.5118, "rx_power_low_alarm_threshold": 0.1202, "rx_power_low_warning_threshold": 0.1513,
		"tx_power_high_alarm_threshold": 3.1622, "tx_power_high_warning_threshold": 2.5118, "tx_power_low_alarm_threshold": 0.1905, "tx_power_low_warning_threshold": 0.2398,
		"tx_bias_high_alarm_threshold": 12, "tx_bias_high_warning_threshold": 10, "tx_bias_low_alarm_threshold": 0, "tx_bias_low_warning_threshold": 0}
	for n, v := range map[string][3]float64{"1": {1.0876, 1.2174, 8.612}, "2": {0.6135, 0.8862, 7.614}, "3": {}, "4": {}} {
		bidi["rx"+n+"_power"], bidi["tx"+n+"_power"], bidi["tx"+n+"_bias"] = v[0], v[1], v[2]
		bidi["rx"+n+"_power_low_alarm"], bidi["rx"+n+"_los_state"] = "Off", "deasserted"
	}
	st["1%2F1%2F1"].(J)["pm_info"] = bidi
	st["1%2F1%2F2"].(J)["pm_info"] = J{"rx_power": 0.05, "tx_power": 0.56, "tx_bias": 6.0, "temperature": 34.0,
		"rx_power_low_alarm_threshold": 0.0646, "rx_power_low_warning_threshold": 0.1622}
	d, _ := cxStub(t, ans)
	drv, err := Open(d, cxCred)
	if err != nil {
		t.Fatal(err)
	}
	o := opticsByName(drv.(*aoscx).optics(context.Background()))
	wantOptic(t, o, "1/1/1 lane 1 Rx power", "ok", 0.36)
	wantOptic(t, o, "1/1/1 lane 2 Rx power", "ok", -2.12)
	wantOptic(t, o, "1/1/1 lane 2 Tx power", "ok", -0.52)
	wantOptic(t, o, "1/1/1 lane 2 Tx bias", "ok", 7.614)
	wantOptic(t, o, "1/1/2 Rx power", "critical", -13.01)
	for name := range o {
		if strings.Contains(name, "lane 3") || strings.Contains(name, "lane 4") {
			t.Errorf("a lane the module does not have: %s", name)
		}
	}
	// two lanes of light, Tx and bias, temperature and voltage; the SFP's three readings and temperature
	if len(o) != 2*3+2+4 {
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

// The answer of a real C9300L (17.18) is the model: the light of a transceiver that has none is -40.04 with limits of -40.04.
func TestIOSXEOptics(t *testing.T) {
	const none = `"input-power":{"avg":"-40.04","instant":"-40.04"},"output-power":{"avg":"-40.04","instant":"-40.04"},"ip-thold":{"high-alarm":"-40.04","high-warn":"-40.04","low-alarm":"-40.04","low-warn":"-40.04"},"op-thold":{"high-alarm":"-40.04","high-warn":"-40.04","low-alarm":"-40.04","low-warn":"-40.04"}`
	d, _ := stub(t, func(r *http.Request) bool { return true }, map[string]string{
		"/restconf/data/Cisco-IOS-XE-transceiver-oper:transceiver-oper-data/transceiver": `{"Cisco-IOS-XE-transceiver-oper:transceiver":[
		 {"name":"TenGigabitEthernet1/1/1","present":true,"internal-temp":"6.0","int-temp-thold":{"high-alarm":"75.0","high-warn":"70.0","low-alarm":"-5.0","low-warn":"0.0"},` + none + `},
		 {"name":"TenGigabitEthernet1/1/2","present":true,"internal-temp":"34.5","int-temp-thold":{"high-alarm":"75.0","high-warn":"70.0","low-alarm":"-5.0","low-warn":"0.0"},
		  "input-power":{"avg":"-13.5","instant":"-13.2"},"output-power":{"avg":"-2.1","instant":"-2.0"},
		  "ip-thold":{"high-alarm":"1.0","high-warn":"-1.0","low-alarm":"-15.9","low-warn":"-13.0"},"op-thold":{"high-alarm":"0.5","high-warn":"-1.3","low-alarm":"-7.3","low-warn":"-5.0"}},
		 {"name":"HundredGigE1/0/1","present":true,"internal-temp":"40","xcvr-physical-channel":[
		  {"index":1,"input-power":{"instant":"-2.5"},"output-power":{"instant":"-1.5"}},{"index":2,"input-power":{"instant":"-3.5"},"output-power":{"instant":"-1.6"}}]},
		 {"name":"TenGigabitEthernet1/1/4","present":false}]}`,
	})
	d.Platform = "iosxe"
	drv := open(t, d, Credential{Username: "admin", Password: "s3cret"})
	r, err := drv.(Resourcer).Resources(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	o := opticsByName(r.Sensors)
	wantOptic(t, o, "TenGigabitEthernet1/1/2 Rx power", "warning", -13.2) // under its low warning limit
	wantOptic(t, o, "TenGigabitEthernet1/1/2 Tx power", "ok", -2)
	wantOptic(t, o, "TenGigabitEthernet1/1/2 temperature", "ok", 34.5)
	wantOptic(t, o, "TenGigabitEthernet1/1/1 temperature", "ok", 6) // no light to report, and limits that mean nothing do not raise anything
	wantOptic(t, o, "HundredGigE1/0/1 lane 2 Rx power", "ok", -3.5)
	wantOptic(t, o, "HundredGigE1/0/1 temperature", "ok", 40)
	for n := range o {
		if strings.HasPrefix(n, "TenGigabitEthernet1/1/1 ") && n != "TenGigabitEthernet1/1/1 temperature" || strings.HasPrefix(n, "TenGigabitEthernet1/1/4") {
			t.Errorf("a reading of nothing: %s", n)
		}
	}
}

func TestSensorKindOfOptics(t *testing.T) {
	if got := sensorKind("Te1/1/1 Transceiver Receive Power Sensor", "dBm"); got != "optic" {
		t.Errorf("an optic is a %s", got)
	}
	if got := sensorKind("Power Supply A", "watts"); got != "psu" {
		t.Errorf("a power supply is a %s", got)
	}
}

func TestSNMPOpticNames(t *testing.T) {
	for in, want := range map[string]string{
		"TenGigabitEthernet1/1/1 Receive Power Sensor":          "TenGigabitEthernet1/1/1 Rx power",
		"TenGigabitEthernet1/1/1 Transmit Power Sensor":         "TenGigabitEthernet1/1/1 Tx power",
		"TenGigabitEthernet1/1/1 Module Temperature Sensor":     "TenGigabitEthernet1/1/1 temperature",
		"Ethernet1/49 Lane 2 Transceiver Receive Power Sensor":  "Ethernet1/49 lane 2 Rx power",
		"Ethernet1/49 Lane 3 Transceiver Transmit Power Sensor": "Ethernet1/49 lane 3 Tx power",
		"Te1/1/2 Tx Power": "Te1/1/2 Tx power",
	} {
		if got, ok := opticSensorName(in, true); !ok || got != want {
			t.Errorf("%q: %q %v (want %q)", in, got, ok, want)
		}
	}
	for _, in := range []string{"TenGigabitEthernet1/1/1 Supply Voltage Sensor", "Transceiver Receive Power", "Switch 1 Module Temperature Sensor"} {
		if got, ok := opticSensorName(in, true); ok && in != "Switch 1 Module Temperature Sensor" {
			t.Errorf("%q was renamed to %q", in, got)
		}
	}
	if snmpSensorKind("Switch 1 Module Temperature Sensor", 8, 8) == "optic" || snmpSensorKind("TenGigabitEthernet1/1/1 Module Temperature Sensor", 8, 8) != "optic" ||
		snmpSensorKind("TenGigabitEthernet1/1/1 Bias Current Sensor", 5, 8) != "optic" {
		t.Error("the chassis' temperature is not a transceiver's")
	}
}
