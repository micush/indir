package device

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"math"
	"net/url"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
)

// Transceiver light (digital optical monitoring) of the switches that give it in their own API.  Every platform ends in the same
// sensors, Kind "optic", named "<port> Rx power", "<port> Tx power" and "<port> temperature" (and " lane N" on a multi-lane
// transceiver; "<port> Tx bias" and "<port> voltage" too where the platform gives them), so the Optics table, the chart of the weakest receivers and the alert rule need no platform's words.  The state
// is from the limits the transceiver itself reports (past an alarm limit: critical; past a warning limit: warning); a transceiver
// that reports no limits is "ok" as long as it reports light.

// opticLimits are a reading's own alarm and warning limits; nil is a limit the device did not give.
type opticLimits struct{ LoAl, LoWn, HiWn, HiAl *float64 }

func (l opticLimits) state(v float64) string {
	// a pair of limits that do not span anything (equal, or crossed: IOS-XE gives -40.04 for all four of a transceiver that has none)
	// says nothing
	if l.LoAl != nil && l.HiAl != nil && *l.LoAl >= *l.HiAl {
		l.LoAl, l.HiAl = nil, nil
	}
	if l.LoWn != nil && l.HiWn != nil && *l.LoWn >= *l.HiWn {
		l.LoWn, l.HiWn = nil, nil
	}
	switch {
	case l.LoAl != nil && v <= *l.LoAl, l.HiAl != nil && v >= *l.HiAl:
		return "critical"
	case l.LoWn != nil && v <= *l.LoWn, l.HiWn != nil && v >= *l.HiWn:
		return "warning"
	}
	return "ok"
}

var opticNumRE = regexp.MustCompile(`-?\d+(?:\.\d+)?`)

// opticNum reads a number that a device may write as a number, as "-2.81", as "-2.81 dBm" or as "0.52 mW / -2.81 dBm" (the figure
// before "dBm" then); "N/A", "--", "-inf", "Undefined" and the like are no reading.
func opticNum(v any) (float64, bool) {
	switch t := v.(type) {
	case nil:
		return 0, false
	case float64:
		return t, true
	case int:
		return float64(t), true
	case int64:
		return float64(t), true
	case string:
		s := strings.TrimSpace(t)
		if i := strings.Index(strings.ToLower(s), "dbm"); i > 0 {
			s = strings.TrimSpace(s[:i])
		}
		if i := strings.LastIndex(s, "/"); i >= 0 {
			s = strings.TrimSpace(s[i+1:])
		}
		m := opticNumRE.FindString(s)
		if m == "" || strings.Contains(strings.ToLower(s), "inf") {
			return 0, false
		}
		f, err := strconv.ParseFloat(m, 64)
		return f, err == nil
	}
	return 0, false
}

func optPtr(v any) *float64 {
	if f, ok := opticNum(v); ok {
		return &f
	}
	return nil
}

// opticLane is one transceiver (or one lane of it): its port name, its light and temperature and their limits.
type opticLane struct {
	Name           string
	Rx, Tx, Temp   *float64
	Bias, Volt     *float64 // laser bias current (mA) and supply voltage (V), where the platform gives them
	RxL, TxL, TmpL opticLimits
	BiasL, VoltL   opticLimits
	Flag           string // a state the device itself gave, if it gives one: "critical" or "warning"
}

func (o opticLane) sensors() []Sensor {
	var out []Sensor
	worse := func(a, b string) string {
		if a == "critical" || b == "critical" {
			return "critical"
		}
		if a == "warning" || b == "warning" {
			return "warning"
		}
		return "ok"
	}
	add := func(what, units string, v *float64, l opticLimits) {
		if v != nil {
			name := o.Name
			if what == "temperature" || what == "voltage" { // the transceiver's, not a lane's
				if i := strings.LastIndex(name, " lane "); i > 0 {
					name = name[:i]
				}
			}
			out = append(out, Sensor{Name: name + " " + what, Kind: "optic", Units: units, Reading: v, State: worse(l.state(*v), o.Flag)})
		}
	}
	// -40 dBm and below is the floor of what a transceiver can measure: no light (or no monitoring), not a reading
	rx, tx := o.Rx, o.Tx
	if rx != nil && *rx <= -40 {
		rx = nil
	}
	if tx != nil && *tx <= -40 {
		tx = nil
	}
	temp := o.Temp
	if temp != nil && *temp == 0 && rx == nil && tx == nil { // an empty cage
		temp = nil
	}
	add("Rx power", "dBm", rx, o.RxL)
	add("Tx power", "dBm", tx, o.TxL)
	add("temperature", "°C", temp, o.TmpL)
	// no current and no voltage are a laser switched off and a value not given
	nonZero := func(v *float64) *float64 {
		if v != nil && *v == 0 {
			return nil
		}
		return v
	}
	add("Tx bias", "mA", nonZero(o.Bias), o.BiasL)
	add("voltage", "V", nonZero(o.Volt), o.VoltL)
	return out
}

func opticSensors(lanes []opticLane) []Sensor {
	var out []Sensor
	for _, l := range lanes {
		out = append(out, l.sensors()...)
	}
	return out
}

// laneName is the name of lane i of n lanes of a port.
func laneName(port string, i, n int) string {
	if n > 1 {
		return fmt.Sprintf("%s lane %d", port, i+1)
	}
	return port
}

// opticSeries is a value a device gives for one transceiver as one value or, for a transceiver with lanes, as a list or a map of them.
func opticSeries(v any) []*float64 {
	switch t := v.(type) {
	case []any:
		var out []*float64
		for _, x := range t {
			out = append(out, optPtr(x))
		}
		return out
	case map[string]any:
		var out []*float64
		for _, k := range sortedKeys(t) {
			out = append(out, optPtr(t[k]))
		}
		return out
	}
	return []*float64{optPtr(v)}
}

func at(s []*float64, i int) *float64 {
	if i < len(s) {
		return s[i]
	}
	if len(s) == 1 {
		return s[0] // one limit for every lane
	}
	return nil
}

// lanesOf builds the lanes of one port from its light and temperature values, each one value or a series.
func lanesOf(port string, rx, tx, temp any, rl, tl, tml func(i int) opticLimits) []opticLane {
	rs, ts, ms := opticSeries(rx), opticSeries(tx), opticSeries(temp)
	n := len(rs)
	if len(ts) > n {
		n = len(ts)
	}
	var out []opticLane
	for i := 0; i < n; i++ {
		l := opticLane{Name: laneName(port, i, n), Rx: at(rs, i), Tx: at(ts, i)}
		if i == 0 || len(ms) > 1 {
			l.Temp = at(ms, i)
		}
		if rl != nil {
			l.RxL = rl(i)
		}
		if tl != nil {
			l.TxL = tl(i)
		}
		if tml != nil {
			l.TmpL = tml(i)
		}
		if l.Rx == nil && l.Tx == nil && l.Temp == nil {
			continue
		}
		out = append(out, l)
	}
	return out
}

// ---- Arista EOS: "show interfaces transceiver" (the light and temperature) and its thresholds ----

// optics reads the transceivers of an EOS switch.  Any failure is no optics: the rest of the health stays.
func (e *eos) optics(ctx context.Context) []Sensor {
	v, err := e.get(ctx, "show interfaces transceiver")
	m, _ := v.(map[string]any)
	if err != nil || m == nil {
		return nil
	}
	ifs, _ := m["interfaces"].(map[string]any)
	var th map[string]any // the limits, when the switch gives them (a release that does not leaves the states to "ok")
	if tv, err := e.get(ctx, "show interfaces transceiver dom thresholds"); err == nil {
		if tm, ok := tv.(map[string]any); ok {
			th, _ = tm["interfaces"].(map[string]any)
		}
	}
	var lanes []opticLane
	for _, name := range sortedKeys(ifs) {
		r, _ := ifs[name].(map[string]any)
		par := map[string]any{}
		if t, ok := th[name].(map[string]any); ok {
			if p, ok := t["parameters"].(map[string]any); ok {
				par = p
			} else {
				par = t
			}
		}
		lim := func(k string) func(int) opticLimits {
			x, _ := par[k].(map[string]any)
			if x == nil {
				return nil
			}
			l := opticLimits{LoAl: optPtr(x["lowAlarm"]), LoWn: optPtr(x["lowWarn"]), HiWn: optPtr(x["highWarn"]), HiAl: optPtr(x["highAlarm"])}
			return func(int) opticLimits { return l }
		}
		lanes = append(lanes, lanesOf(name, r["rxPower"], r["txPower"], r["temperature"], lim("rxPower"), lim("txPower"), lim("temperature"))...)
	}
	return opticSensors(lanes)
}

// ---- Cisco NX-OS: "show interface transceiver details" ----

func (x *nxos) optics(ctx context.Context) []Sensor {
	v, err := x.get(ctx, "show interface transceiver details")
	if err != nil || v == nil {
		return nil
	}
	var lanes []opticLane
	for _, r := range nxRows(v, "TABLE_interface") {
		name := str(r["interface"])
		details := nxRows(r, "TABLE_detail")
		if name == "" || len(details) == 0 {
			continue
		}
		for i, d := range details {
			lim := func(base string) opticLimits {
				return opticLimits{LoAl: optPtr(d[base+"_alrm_lo"]), LoWn: optPtr(d[base+"_warn_lo"]), HiWn: optPtr(d[base+"_warn_hi"]), HiAl: optPtr(d[base+"_alrm_hi"])}
			}
			l := opticLane{Name: laneName(name, i, len(details)), Rx: optPtr(d["rx_pwr"]), Tx: optPtr(d["tx_pwr"]), Temp: optPtr(d["temperature"]),
				RxL: lim("rx_pwr"), TxL: lim("tx_pwr"), TmpL: lim("temp")}
			if l.Rx != nil || l.Tx != nil || l.Temp != nil {
				lanes = append(lanes, l)
			}
		}
	}
	return opticSensors(lanes)
}

// ---- Aruba AOS-CX: pm_monitor (the readings) and pm_info (the module) of each interface ----

// cxHasMonitor says whether a REST version gives an interface's pm_monitor: v10.11 and later do, v10.09 (the version indir
// otherwise uses) does not.
func cxHasMonitor(ver string) bool {
	if !cxVersionRE.MatchString(ver) {
		return false
	}
	major, minor, _ := strings.Cut(ver[1:], ".")
	ma, _ := strconv.Atoi(major)
	mi, _ := strconv.Atoi(minor)
	return ma > 10 || ma == 10 && mi >= 11
}

// monitorVersion is the REST version to read pm_monitor with: the device's own when it has it, else the newest the switch
// offers; empty when the switch has none that does.
func (a *aoscx) monitorVersion(ctx context.Context) string {
	if cxHasMonitor(a.ver) {
		return a.ver
	}
	v, err := a.getURL(ctx, "/rest", cxTries)
	if err != nil {
		return ""
	}
	m, _ := v.(map[string]any)
	latest, _ := m["latest"].(map[string]any)
	if ver := str(latest["version"]); cxHasMonitor(ver) {
		return ver
	}
	return ""
}

// monitors reads pm_monitor of the ports named (those whose transceiver has monitoring): of the whole collection at once, and
// port by port when that gives none.
func (a *aoscx) monitors(ctx context.Context, names []string) map[string]map[string]any {
	out := map[string]map[string]any{}
	if len(names) == 0 {
		return out
	}
	ver := a.monitorVersion(ctx)
	if ver == "" {
		return out
	}
	base := "/rest/" + ver + "/system/interfaces"
	keep := func(name string, r map[string]any) {
		if m, ok := r["pm_monitor"].(map[string]any); ok && len(m) > 0 {
			out[name] = m
		}
	}
	v, err := a.getURL(ctx, base+"?depth=2&attributes=name,pm_monitor", cxTries)
	if err == nil {
		for _, r := range cxItems(v) {
			keep(str(r["name"]), r)
		}
	} else if !isDeviceRefusal(err) {
		return out
	}
	if len(out) > 0 {
		return out
	}
	for _, name := range names {
		v, err := a.getURL(ctx, base+"/"+url.PathEscape(name)+"?attributes=pm_monitor&depth=2", cxTries)
		if err != nil {
			if !isDeviceRefusal(err) {
				break
			}
			continue
		}
		if r, ok := v.(map[string]any); ok {
			keep(name, r)
		}
	}
	return out
}

// cxMonitorLanes reads a pm_monitor: the lanes under "1", "2", ..., what is the module's own (temperature, vcc and every
// threshold) under "common"; light and its thresholds are in milliwatts.
func cxMonitorLanes(port string, pm map[string]any) []opticLane {
	common, _ := pm["common"].(map[string]any)
	var nums []int
	for k, v := range pm {
		if n, err := strconv.Atoi(k); err == nil {
			if _, ok := v.(map[string]any); ok {
				nums = append(nums, n)
			}
		}
	}
	sort.Ints(nums)
	lanes := []map[string]any{}
	for _, n := range nums {
		lanes = append(lanes, pm[strconv.Itoa(n)].(map[string]any))
	}
	if len(lanes) == 0 { // no numbered lanes: the readings are with the rest
		lanes = append(lanes, map[string]any{})
	}
	dbm := func(v any) *float64 {
		mw, ok := opticNum(v)
		if !ok || mw <= 0 {
			return nil
		}
		x := math.Round(1000*math.Log10(mw)) / 100
		return &x
	}
	limits := func(what string, conv func(any) *float64) opticLimits {
		g := func(k string) *float64 { return conv(common[what+k]) }
		return opticLimits{LoAl: g("_low_alarm_threshold"), LoWn: g("_low_warning_threshold"), HiWn: g("_high_warning_threshold"), HiAl: g("_high_alarm_threshold")}
	}
	var out []opticLane
	for i, lane := range lanes {
		get := func(k string) any { return firstNonNil(lane[k], common[k], pm[k]) }
		l := opticLane{Name: laneName(port, i, len(lanes)), Rx: dbm(get("rx_power")), Tx: dbm(get("tx_power")), Bias: optPtr(get("tx_bias")),
			RxL: limits("rx_power", dbm), TxL: limits("tx_power", dbm), BiasL: limits("tx_bias", optPtr)}
		if i == 0 {
			l.Temp, l.Volt = optPtr(get("temperature")), optPtr(get("vcc"))
			l.TmpL, l.VoltL = limits("temperature", optPtr), limits("vcc", optPtr)
		}
		out = append(out, l)
	}
	return out
}

func (a *aoscx) optics(ctx context.Context) []Sensor {
	st, err := a.ifaceTable(ctx, "status")
	if err != nil {
		return nil
	}
	names := make([]string, 0, len(st))
	for n := range st {
		names = append(names, n)
	}
	sort.Strings(names)
	var monitored []string
	for _, name := range names {
		if pm, ok := st[name]["pm_info"].(map[string]any); ok && pm["dom_supported"] != false {
			monitored = append(monitored, name)
		}
	}
	mon := a.monitors(ctx, monitored)
	var lanes []opticLane
	for _, name := range names {
		if m := mon[name]; m != nil {
			lanes = append(lanes, cxMonitorLanes(name, m)...)
			continue
		}
		pm, _ := st[name]["pm_info"].(map[string]any)
		if pm == nil {
			continue
		}
		ls := scanOptic(name, pm)
		if !hasLight(ls) {
			noteNoLight("aoscx", name, pm)
		}
		lanes = append(lanes, ls...)
	}
	return opticSensors(lanes)
}

// ---- Juniper (REST): get-interface-optics-diagnostics-information ----

// junOnOff says whether a Junos alarm or warning flag is "on".
func junOnOff(s string) bool { return strings.EqualFold(strings.TrimSpace(s), "on") }

func (j *junos) optics(ctx context.Context) []Sensor {
	v, err := j.get(ctx, "get-interface-optics-diagnostics-information", url.Values{})
	if err != nil || v == nil {
		return nil
	}
	var lanes []opticLane
	for _, pi := range jrows(jfirst(jtop(v), "interface-information"), "physical-interface") {
		name := jv(pi, "name")
		od := jfirst(pi, "optics-diagnostics")
		if name == "" || len(od) == 0 {
			continue
		}
		lim := func(m map[string]any, what string) opticLimits {
			g := func(k string) *float64 { return optPtr(firstOf(jv(m, k+"-dbm"), jv(m, k))) }
			return opticLimits{LoAl: g("laser-" + what + "-power-low-alarm-threshold"), LoWn: g("laser-" + what + "-power-low-warn-threshold"),
				HiWn: g("laser-" + what + "-power-high-warn-threshold"), HiAl: g("laser-" + what + "-power-high-alarm-threshold")}
		}
		flag := func(m map[string]any) string {
			f := ""
			for _, w := range []string{"rx", "tx"} {
				for _, e := range []string{"high", "low"} {
					if junOnOff(jv(m, "laser-"+w+"-power-"+e+"-alarm")) {
						return "critical"
					}
					if junOnOff(jv(m, "laser-"+w+"-power-"+e+"-warn")) {
						f = "warning"
					}
				}
			}
			return f
		}
		lv := jrows(od, "optics-diagnostics-lane-values")
		if len(lv) == 0 {
			lv = []map[string]any{od}
		}
		for i, ln := range lv {
			rx := firstOf(jv(ln, "rx-signal-avg-optical-power-dbm"), jv(ln, "laser-rx-optical-power-dbm"), jv(ln, "rx-signal-avg-optical-power"), jv(ln, "laser-rx-optical-power"))
			tx := firstOf(jv(ln, "laser-output-power-dbm"), jv(ln, "laser-output-power"))
			l := opticLane{Name: laneName(name, i, len(lv)), Rx: optPtr(rx), Tx: optPtr(tx), RxL: lim(od, "rx"), TxL: lim(od, "tx"), Flag: flag(ln)}
			if i == 0 {
				if t, ok := junCelsius2(od); ok {
					l.Temp = &t
				}
			}
			if l.Rx != nil || l.Tx != nil || l.Temp != nil {
				lanes = append(lanes, l)
			}
		}
	}
	return opticSensors(lanes)
}

// junCelsius2 is the module temperature of an optics block: the junos:celsius attribute, else the first number of the text.
func junCelsius2(m map[string]any) (float64, bool) {
	if c := jattr(m, "module-temperature", "junos:celsius"); c != "" {
		if f, ok := junNum(c); ok {
			return f, true
		}
	}
	return junNum(jv(m, "module-temperature"))
}

// ---- a device that words its transceiver keys its own way: found by the words in them ----

var (
	optHiRE  = regexp.MustCompile(`(^|[^a-z])(high|hi|upper|max)([^a-z]|$)`)
	optLoRE  = regexp.MustCompile(`(^|[^a-z])(low|lo|lower|min)([^a-z]|$)`)
	optNoRE  = regexp.MustCompile(`status|flag|state|bias|volt|vcc|current|supported|type|los|fault`)
	optLimRE = regexp.MustCompile(`alarm|warn|thresh|limit`)
)

// scanOptic reads one transceiver out of an object whose keys name the light: rx_power, tx_power, temperature, with
// rx_power_low_alarm and the like as the limits; one value or a list or map of lanes for each.
func scanOptic(port string, m map[string]any) []opticLane {
	type kind struct {
		val                    []any
		loAl, loWn, hiWn, hiAl any
	}
	ks := map[string]*kind{"rx": {}, "tx": {}, "temp": {}}
	for _, k := range sortedKeys(m) {
		l := strings.ToLower(k)
		if optNoRE.MatchString(l) && !optLimRE.MatchString(l) {
			continue
		}
		base := ""
		switch {
		case strings.Contains(l, "rx") && strings.Contains(l, "pow"):
			base = "rx"
		case strings.Contains(l, "tx") && strings.Contains(l, "pow"):
			base = "tx"
		case strings.Contains(l, "temp"):
			base = "temp"
		default:
			continue
		}
		x := ks[base]
		if !optLimRE.MatchString(l) {
			x.val = append(x.val, m[k])
			continue
		}
		alarm := strings.Contains(l, "alarm")
		switch {
		case optHiRE.MatchString(l) && alarm:
			x.hiAl = m[k]
		case optHiRE.MatchString(l):
			x.hiWn = m[k]
		case optLoRE.MatchString(l) && alarm:
			x.loAl = m[k]
		case optLoRE.MatchString(l):
			x.loWn = m[k]
		}
	}
	val := func(b string) any {
		switch v := ks[b].val; len(v) {
		case 0:
			return nil
		case 1:
			return v[0]
		default:
			return v // several keys (one for each lane): the lanes in key order
		}
	}
	lim := func(b string) func(int) opticLimits {
		x := ks[b]
		if x.loAl == nil && x.loWn == nil && x.hiWn == nil && x.hiAl == nil {
			return nil
		}
		la, lw, hw, ha := opticSeries(x.loAl), opticSeries(x.loWn), opticSeries(x.hiWn), opticSeries(x.hiAl)
		return func(i int) opticLimits {
			return opticLimits{LoAl: at(la, i), LoWn: at(lw, i), HiWn: at(hw, i), HiAl: at(ha, i)}
		}
	}
	return lanesOf(port, val("rx"), val("tx"), val("temp"), lim("rx"), lim("tx"), lim("temp"))
}

func hasLight(ls []opticLane) bool {
	for _, l := range ls {
		if l.Rx != nil || l.Tx != nil {
			return true
		}
	}
	return false
}

var (
	noLightMu   sync.Mutex
	noLightSeen = map[string]bool{}
)

// noteNoLight says once in the log that a transceiver object has no light reading we could find, with the names of its keys (and
// the values of the ones about light and temperature, not the serial number and the like), so the names can be taught.
func noteNoLight(driver, port string, m map[string]any) {
	noLightMu.Lock()
	defer noLightMu.Unlock()
	if noLightSeen[driver] {
		return
	}
	noLightSeen[driver] = true
	var parts []string
	for _, k := range sortedKeys(m) {
		l := strings.ToLower(k)
		if strings.Contains(l, "pow") || strings.Contains(l, "temp") || strings.Contains(l, "rx") || strings.Contains(l, "tx") || strings.Contains(l, "lane") || strings.Contains(l, "dom") || strings.Contains(l, "diag") {
			b, _ := json.Marshal(m[k])
			if len(b) > 120 {
				b = append(b[:120], "..."...)
			}
			parts = append(parts, k+"="+string(b))
		} else {
			parts = append(parts, k)
		}
	}
	slog.Warn(fmt.Sprintf("%s: port %s has a transceiver but no light reading was found in its keys: %s", driver, port, strings.Join(parts, ", ")))
}

// ---- Cisco IOS-XE: Cisco-IOS-XE-transceiver-oper ----

func (x *iosxe) optics(ctx context.Context) []Sensor {
	v, err := x.get(ctx, "Cisco-IOS-XE-transceiver-oper:transceiver-oper-data/transceiver")
	if err != nil || v == nil {
		return nil
	}
	pair := func(m any) any { // {"instant": "-3.1", "avg": "-3.2", ...}
		r, _ := m.(map[string]any)
		return firstNonNil(r["instant"], r["avg"])
	}
	thold := func(m any) opticLimits {
		r, _ := m.(map[string]any)
		return opticLimits{LoAl: optPtr(r["low-alarm"]), LoWn: optPtr(r["low-warn"]), HiWn: optPtr(r["high-warn"]), HiAl: optPtr(r["high-alarm"])}
	}
	var lanes []opticLane
	for _, r := range rows(v) {
		name := str(r["name"])
		if p, ok := r["present"].(bool); name == "" || ok && !p {
			continue
		}
		rl, tl, ml := thold(r["ip-thold"]), thold(r["op-thold"]), thold(r["int-temp-thold"])
		// a transceiver with lanes gives its light for each channel; one without gives it on the transceiver itself
		var chans []opticLane
		for _, c := range rows(r["xcvr-physical-channel"]) {
			rx, tx := optPtr(pair(c["input-power"])), optPtr(pair(c["output-power"]))
			if rx != nil || tx != nil {
				chans = append(chans, opticLane{Rx: rx, Tx: tx, RxL: rl, TxL: tl})
			}
		}
		if len(chans) > 1 {
			for i := range chans {
				chans[i].Name = laneName(name, i, len(chans))
			}
			chans[0].Temp, chans[0].TmpL = optPtr(r["internal-temp"]), ml
			lanes = append(lanes, chans...)
			continue
		}
		lanes = append(lanes, opticLane{Name: name, Rx: optPtr(pair(r["input-power"])), Tx: optPtr(pair(r["output-power"])), Temp: optPtr(r["internal-temp"]),
			RxL: rl, TxL: tl, TmpL: ml})
	}
	return opticSensors(lanes)
}

func firstNonNil(v ...any) any {
	for _, x := range v {
		if x != nil {
			return x
		}
	}
	return nil
}
