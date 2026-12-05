package device

import (
	"context"
	"fmt"
)

// A UPS over SNMP: the standard UPS-MIB (RFC 1628, what most makers answer) first, and APC's PowerNet-MIB for an APC that does not.
// The readings are sensors of the device's Health tab; "on battery" and a low or depleted battery are states, so the part-failed alert
// (and the events and the Dashboard count) tell of them like of a failed power supply.
const (
	oUpsBattStatus = "1.3.6.1.2.1.33.1.2.1.0" // unknown, batteryNormal, batteryLow, batteryDepleted
	oUpsOnBattSec  = "1.3.6.1.2.1.33.1.2.2.0"
	oUpsMinutes    = "1.3.6.1.2.1.33.1.2.3.0"
	oUpsCharge     = "1.3.6.1.2.1.33.1.2.4.0"
	oUpsBattVolt   = "1.3.6.1.2.1.33.1.2.5.0"   // 0.1 V DC
	oUpsBattTemp   = "1.3.6.1.2.1.33.1.2.7.0"   // °C
	oUpsInFreq     = "1.3.6.1.2.1.33.1.3.3.1.2" // by line, 0.1 Hz
	oUpsInVolt     = "1.3.6.1.2.1.33.1.3.3.1.3" // by line, V
	oUpsOutSource  = "1.3.6.1.2.1.33.1.4.1.0"   // other, none, normal, bypass, battery, booster, reducer
	oUpsOutVolt    = "1.3.6.1.2.1.33.1.4.4.1.2" // by line, V
	oUpsOutLoad    = "1.3.6.1.2.1.33.1.4.4.1.5" // by line, % (0..200)

	// APC PowerNet-MIB
	oApcBattStatus = "1.3.6.1.4.1.318.1.1.1.2.1.1.0" // unknown, batteryNormal, batteryLow, batteryInFaultCondition, noBatteryPresent
	oApcCapacity   = "1.3.6.1.4.1.318.1.1.1.2.2.1.0" // %
	oApcBattTemp   = "1.3.6.1.4.1.318.1.1.1.2.2.2.0" // °C
	oApcRuntime    = "1.3.6.1.4.1.318.1.1.1.2.2.3.0" // TimeTicks (1/100 s)
	oApcReplace    = "1.3.6.1.4.1.318.1.1.1.2.2.4.0" // 1 no, 2 the battery needs replacing
	oApcInVolt     = "1.3.6.1.4.1.318.1.1.1.3.2.1.0"
	oApcOutVolt    = "1.3.6.1.4.1.318.1.1.1.4.2.1.0"
	oApcOutLoad    = "1.3.6.1.4.1.318.1.1.1.4.2.3.0" // %
	oApcOutStatus  = "1.3.6.1.4.1.318.1.1.1.4.1.1.0" // upsBasicOutputStatus: 2 onLine, 3 onBattery, then the modes
)

var upsBattState = map[int64]string{1: "", 2: "ok", 3: "warning", 4: "critical"}
var upsSource = map[int64]string{1: "warning", 2: "failed", 3: "ok", 4: "warning", 5: "critical", 6: "warning", 7: "warning"}
var upsSourceName = map[int64]string{1: "other", 2: "none", 3: "online", 4: "on bypass", 5: "on battery", 6: "boosting", 7: "reducing"}
var apcBattState = map[int64]string{1: "", 2: "ok", 3: "warning", 4: "critical", 5: "failed"}

// apcOutput is upsBasicOutputStatus as a state and a word: on line is fine, on battery (a test too) is the one to be told of, the rest
// are modes of a UPS that is working or has been switched to bypass.
func apcOutput(v int64) (string, string) {
	switch v {
	case 2, 13, 14, 18, 20:
		return "ok", "online"
	case 3, 15:
		return "critical", "on battery"
	case 4, 12:
		return "ok", map[int64]string{4: "boosting", 12: "trimming"}[v]
	case 7, 10:
		return "failed", map[int64]string{7: "off", 10: "hardware failure, on bypass"}[v]
	case 1:
		return "", "unknown"
	}
	return "warning", fmt.Sprintf("mode %d", v)
}

// upsSensors reads a UPS's battery, power source, load and voltages; nothing when the device is not one.
func (i *ios) upsSensors(ctx context.Context) []Sensor {
	one := func(o string) (int64, bool) {
		v, err := i.c.get(ctx, o)
		if err != nil || len(v) != 1 || v[0].End() {
			return 0, false
		}
		return v[0].Int, true
	}
	col := func(o string) map[string]snmpVar { m, _ := i.c.column(ctx, o); return m }
	num := func(v float64) *float64 { return f64(round1(v)) }
	var out []Sensor
	if src, ok := one(oUpsOutSource); ok { // RFC 1628
		out = append(out, Sensor{Name: "Power source", Kind: "ups", State: upsSource[src], Raw: map[string]any{"source": upsSourceName[src]}})
		bst, _ := one(oUpsBattStatus)
		st := upsBattState[bst]
		if v, ok := one(oUpsCharge); ok {
			out = append(out, Sensor{Name: "Battery charge", Kind: "battery", Units: "%", Reading: num(float64(v)), State: st})
		} else if st != "" {
			out = append(out, Sensor{Name: "Battery", Kind: "battery", State: st})
		}
		if v, ok := one(oUpsMinutes); ok {
			out = append(out, Sensor{Name: "Battery runtime left", Kind: "battery", Units: "min", Reading: num(float64(v))})
		}
		if v, ok := one(oUpsBattVolt); ok && v > 0 {
			out = append(out, Sensor{Name: "Battery voltage", Kind: "voltage", Units: "V DC", Reading: num(float64(v) / 10)})
		}
		if v, ok := one(oUpsBattTemp); ok {
			out = append(out, Sensor{Name: "Battery temperature", Kind: "temperature", Units: "°C", Reading: num(float64(v))})
		}
		lines := func(name string, c map[string]snmpVar, kind, units string, scale float64) {
			for _, k := range snmpKeys(c) {
				n := name
				if len(c) > 1 {
					n += " " + k
				}
				out = append(out, Sensor{Name: n, Kind: kind, Units: units, Reading: num(float64(c[k].Int) * scale)})
			}
		}
		lines("Input voltage", col(oUpsInVolt), "voltage", "V", 1)
		lines("Input frequency", col(oUpsInFreq), "other", "Hz", 0.1)
		lines("Output voltage", col(oUpsOutVolt), "voltage", "V", 1)
		lines("Output load", col(oUpsOutLoad), "power", "%", 1)
		return out
	}
	if st, ok := one(oApcOutStatus); ok { // APC without the standard MIB
		state, word := apcOutput(st)
		out = append(out, Sensor{Name: "Power source", Kind: "ups", State: state, Raw: map[string]any{"source": word}})
		bst, _ := one(oApcBattStatus)
		if v, ok := one(oApcCapacity); ok {
			out = append(out, Sensor{Name: "Battery charge", Kind: "battery", Units: "%", Reading: num(float64(v)), State: apcBattState[bst]})
		} else if bst != 0 {
			out = append(out, Sensor{Name: "Battery", Kind: "battery", State: apcBattState[bst]})
		}
		if v, ok := one(oApcRuntime); ok {
			out = append(out, Sensor{Name: "Battery runtime left", Kind: "battery", Units: "min", Reading: num(float64(v) / 6000)})
		}
		if v, ok := one(oApcReplace); ok && v == 2 {
			out = append(out, Sensor{Name: "Battery replacement", Kind: "battery", State: "warning", Raw: map[string]any{"needs replacing": true}})
		}
		if v, ok := one(oApcBattTemp); ok {
			out = append(out, Sensor{Name: "Battery temperature", Kind: "temperature", Units: "°C", Reading: num(float64(v))})
		}
		for _, x := range []struct {
			name, oid, kind, units string
		}{{"Input voltage", oApcInVolt, "voltage", "V"}, {"Output voltage", oApcOutVolt, "voltage", "V"}, {"Output load", oApcOutLoad, "power", "%"}} {
			if v, ok := one(x.oid); ok {
				out = append(out, Sensor{Name: x.name, Kind: x.kind, Units: x.units, Reading: num(float64(v))})
			}
		}
	}
	return out
}
