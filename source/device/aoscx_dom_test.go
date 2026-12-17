package device

import (
	"context"
	"strings"
	"testing"
)

// The answers are those of a real switch (REST v10.13, a 100G-BiDi in 1/1/30): v10.09 answers pm_monitor with null;
// the readings are in pm_monitor from v10.10, the light in milliwatts.
func cxMonitor() J {
	lane := func(rx, tx float64) J { return J{"rx_power": rx, "tx_power": tx, "tx_bias": 7.5} }
	return J{"1": lane(1.0076, 1.0493), "2": lane(1.0076, 1.0493), "3": lane(1.0501, 1.2217), "4": lane(0.05, 1.2217),
		"common": J{"temperature": 44.2344, "vcc": 3.2603, "refresh_interval": 28,
			"rx_power_high_alarm_threshold": 3.16, "rx_power_high_warning_threshold": 2.5119, "rx_power_low_alarm_threshold": 0.0646, "rx_power_low_warning_threshold": 0.1622,
			"tx_power_high_alarm_threshold": 5.0119, "tx_power_high_warning_threshold": 2.5119, "tx_power_low_alarm_threshold": 0.1, "tx_power_low_warning_threshold": 0.2512,
			"temperature_high_alarm_threshold": 75, "temperature_high_warning_threshold": 70, "temperature_low_alarm_threshold": 5, "temperature_low_warning_threshold": 10,
			"tx_bias_high_alarm_threshold": 10, "tx_bias_high_warning_threshold": 9.5, "tx_bias_low_alarm_threshold": 0.5, "tx_bias_low_warning_threshold": 1,
			"vcc_high_alarm_threshold": 3.63, "vcc_high_warning_threshold": 3.465, "vcc_low_alarm_threshold": 2.97, "vcc_low_warning_threshold": 3.135}}
}

func TestAOSCXMonitor(t *testing.T) {
	for _, c := range []struct {
		name, ver string
		bulk      bool // the switch answers pm_monitor for the whole collection
	}{{"collection", "", true}, {"port by port", "", false}, {"configured version", "v10.13", true}, {"a switch whose newest is v10.10", "", true}} {
		t.Run(c.name, func(t *testing.T) {
			ans := cxAnswers()
			st := ans["/system/interfaces?depth=2&selector=status"].(J)
			st["1%2F1%2F1"].(J)["pm_info"] = J{"dom_supported": true, "pm_max_power": 3500, "rx_power": nil, "rx1_los_state": "asserted"}
			st["1%2F1%2F2"].(J)["pm_info"] = J{"dom_supported": false, "connector": "DAC"}
			newest := "v10.13"
			if strings.Contains(c.name, "v10.10") {
				newest = "v10.10"
			}
			ans["/rest"] = J{"latest": J{"version": newest, "prefix": "/rest/" + newest}}
			if c.bulk {
				ans["/system/interfaces?depth=2&attributes=name,pm_monitor"] = J{"1%2F1%2F1": J{"name": "1/1/1", "pm_monitor": cxMonitor()}, "1%2F1%2F2": J{"name": "1/1/2"}}
			} else {
				ans["/system/interfaces/1%2F1%2F1?attributes=pm_monitor&depth=2"] = J{"pm_monitor": cxMonitor()}
			}
			d, state := cxStub(t, ans)
			if c.ver != "" {
				d.Options = map[string]string{"api_version": c.ver}
			}
			drv, err := Open(d, cxCred)
			if err != nil {
				t.Fatal(err)
			}
			o := opticsByName(drv.(*aoscx).optics(context.Background()))
			wantOptic(t, o, "1/1/1 lane 1 Rx power", "ok", 0.03)
			wantOptic(t, o, "1/1/1 lane 3 Tx power", "ok", 0.87)
			wantOptic(t, o, "1/1/1 lane 4 Rx power", "critical", -13.01) // 0.05 mW is under the low alarm
			wantOptic(t, o, "1/1/1 lane 4 Tx bias", "ok", 7.5)
			wantOptic(t, o, "1/1/1 temperature", "ok", 44.2344)
			wantOptic(t, o, "1/1/1 voltage", "ok", 3.2603)
			if len(o) != 4*3+2 {
				t.Errorf("optics: %d %v", len(o), o)
			}
			versions := strings.Join(state.reqs, " ")
			if c.ver != "" && strings.Contains(versions, "GET /rest ") {
				t.Errorf("the versions were asked for although the configured one has the readings: %s", versions)
			}
			if state.version != newest {
				t.Errorf("read with %s", state.version)
			}
		})
	}
}

func TestAOSCXVersionAtLeast(t *testing.T) {
	for v, want := range map[string]bool{"v10.04": false, "v10.09": false, "v10.10": true, "v10.11": true, "v10.13": true, "v11": true, "latest": false, "": false} {
		if got := cxHasMonitor(v); got != want {
			t.Errorf("%q: %v", v, got)
		}
	}
}
