package device

import (
	"context"
	"strconv"
	"strings"
)

// Vendor tables for the SNMP read.  The standard MIBs (CISCO-PROCESS, HOST-RESOURCES, ENTITY-SENSOR) answer on most gear; where one
// leaves CPU, memory or the environment empty, the maker's own MIB is read, chosen by the enterprise number of sysObjectID.  The OIDs
// and the meaning of every value are from the makers' MIB files (CISCO-ENHANCED-MEMPOOL, CISCO-ENTITY-FRU-CONTROL, JUNIPER-MIB,
// FORTINET-FORTIGATE-MIB, F5-BIGIP-SYSTEM-MIB).  Only what the standard read left out is added, never a second figure for the same thing.
const (
	// CISCO-ENHANCED-MEMPOOL-MIB (IOS-XR, NX-OS and others: the pools of every module); the HC columns are 64-bit bytes
	oCempName   = "1.3.6.1.4.1.9.9.221.1.1.1.1.3"
	oCempUsed   = "1.3.6.1.4.1.9.9.221.1.1.1.1.7"
	oCempFree   = "1.3.6.1.4.1.9.9.221.1.1.1.1.8"
	oCempHCUsed = "1.3.6.1.4.1.9.9.221.1.1.1.1.18"
	oCempHCFree = "1.3.6.1.4.1.9.9.221.1.1.1.1.20"
	// CISCO-ENTITY-FRU-CONTROL-MIB, by entPhysicalIndex: power supplies (PowerOperType) and fans (up, down, warning)
	oCefcPower = "1.3.6.1.4.1.9.9.117.1.1.2.1.2"
	oCefcFan   = "1.3.6.1.4.1.9.9.117.1.4.1.1.1"
	// JUNIPER-MIB jnxOperatingTable: one row for each part (FPC, routing engine, power supply, fan tray…)
	oJnxDescr  = "1.3.6.1.4.1.2636.3.1.13.1.5"
	oJnxState  = "1.3.6.1.4.1.2636.3.1.13.1.6"
	oJnxTemp   = "1.3.6.1.4.1.2636.3.1.13.1.7"
	oJnxCPU    = "1.3.6.1.4.1.2636.3.1.13.1.8"
	oJnxBuffer = "1.3.6.1.4.1.2636.3.1.13.1.11"
	// JUNIPER-DOM-MIB jnxDomCurrentTable, by ifIndex (and lane): power in 0.01 dBm, temperature in °C, with the transceiver's own alarm and warning limits
	oJdRx     = "1.3.6.1.4.1.2636.3.60.1.1.1.1.5"
	oJdTx     = "1.3.6.1.4.1.2636.3.60.1.1.1.1.7"
	oJdTemp   = "1.3.6.1.4.1.2636.3.60.1.1.1.1.8"
	oJdRxHiAl = "1.3.6.1.4.1.2636.3.60.1.1.1.1.9"
	oJdRxLoAl = "1.3.6.1.4.1.2636.3.60.1.1.1.1.10"
	oJdRxHiWn = "1.3.6.1.4.1.2636.3.60.1.1.1.1.11"
	oJdRxLoWn = "1.3.6.1.4.1.2636.3.60.1.1.1.1.12"
	oJdTxHiAl = "1.3.6.1.4.1.2636.3.60.1.1.1.1.17"
	oJdTxLoAl = "1.3.6.1.4.1.2636.3.60.1.1.1.1.18"
	oJdTxHiWn = "1.3.6.1.4.1.2636.3.60.1.1.1.1.19"
	oJdTxLoWn = "1.3.6.1.4.1.2636.3.60.1.1.1.1.20"
	// FORTINET-FORTIGATE-MIB: fgSystemInfo (memory in %, KB; disk in MB) and the hardware sensors
	oFgCPU      = "1.3.6.1.4.1.12356.101.4.1.3.0"
	oFgMem      = "1.3.6.1.4.1.12356.101.4.1.4.0"
	oFgMemCap   = "1.3.6.1.4.1.12356.101.4.1.5.0"
	oFgDisk     = "1.3.6.1.4.1.12356.101.4.1.6.0"
	oFgDiskCap  = "1.3.6.1.4.1.12356.101.4.1.7.0"
	oFgSensName = "1.3.6.1.4.1.12356.101.4.3.2.1.2"
	oFgSensVal  = "1.3.6.1.4.1.12356.101.4.3.2.1.3"
	oFgSensAlrm = "1.3.6.1.4.1.12356.101.4.3.2.1.4"
	// F5-BIGIP-SYSTEM-MIB: the host's CPU (5 s %) and memory (bytes), and the chassis fans, power supplies and temperatures
	oF5CPU     = "1.3.6.1.4.1.3375.2.1.1.2.20.21.0"
	oF5MemTot  = "1.3.6.1.4.1.3375.2.1.1.2.1.44.0"
	oF5MemUsed = "1.3.6.1.4.1.3375.2.1.1.2.1.45.0"
	oF5Fan     = "1.3.6.1.4.1.3375.2.1.3.2.1.2.1.2"
	oF5Psu     = "1.3.6.1.4.1.3375.2.1.3.2.2.2.1.2"
	oF5Temp    = "1.3.6.1.4.1.3375.2.1.3.2.3.2.1.2"
)

// cefcPower is PowerOperType: on, and the ways a part is off or failed.
var cefcPower = map[int64]string{1: "failed", 2: "ok", 3: "off", 4: "failed", 5: "failed", 6: "failed", 7: "failed", 8: "failed", 9: "off", 10: "off", 11: "failed", 12: "off"}
var cefcFan = map[int64]string{1: "unavailable", 2: "ok", 3: "failed", 4: "warning"}

// jnxState is jnxOperatingState: unknown, running, ready, reset, runningAtFullSpeed, down, standby.
var jnxState = map[int64]string{1: "unavailable", 2: "ok", 3: "ok", 4: "failed", 5: "ok", 6: "failed", 7: "ok"}

// vendorResources fills what the standard read of Resources left empty from the maker's MIB.  It returns nothing: whatever it adds is in r.
func (i *ios) vendorResources(ctx context.Context, r *Resources) {
	vs, err := i.c.get(ctx, oSysObjectID)
	if err != nil || len(vs) != 1 {
		return
	}
	oid := strings.TrimPrefix(strings.TrimPrefix(vs[0].Text(), "."), "iso.")
	ent, _, _ := strings.Cut(strings.TrimPrefix(oid, "1.3.6.1.4.1."), ".")
	if !strings.HasPrefix(oid, "1.3.6.1.4.1.") {
		return
	}
	col := func(o string) map[string]snmpVar { m, _ := i.c.column(ctx, o); return m }
	one := func(o string) (snmpVar, bool) {
		v, err := i.c.get(ctx, o)
		if err != nil || len(v) != 1 || v[0].End() {
			return snmpVar{}, false
		}
		return v[0], true
	}
	has := func(kind string) bool {
		for _, s := range r.Sensors {
			if s.Kind == kind {
				return true
			}
		}
		return false
	}
	switch ent {
	case "9": // Cisco: the memory pools of every module, power supplies and fans by their state
		if len(r.Memory) == 0 {
			if names := col(oCempName); len(names) > 0 {
				used, free, hu, hf := col(oCempUsed), col(oCempFree), col(oCempHCUsed), col(oCempHCFree)
				for _, k := range snmpKeys(names) {
					u, f := used[k].Int, free[k].Int
					if hu[k].Int > 0 || hf[k].Int > 0 { // the 64-bit columns when the module has them
						u, f = hu[k].Int, hf[k].Int
					}
					if u+f <= 0 {
						continue
					}
					r.Memory = append(r.Memory, Memory{Name: names[k].Text(), Used: u, Free: f, Total: u + f, Pool: true, UsedPercent: round1(100 * float64(u) / float64(u+f))})
				}
			}
		}
		en := col(oEntName)
		if !has("psu") {
			st := col(oCefcPower)
			for _, k := range snmpKeys(st) {
				r.Sensors = append(r.Sensors, Sensor{Name: firstNonEmpty(en[k].Text(), "power supply "+k), Kind: "psu", State: cefcPower[st[k].Int]})
			}
		}
		if !has("fan") {
			st := col(oCefcFan)
			for _, k := range snmpKeys(st) {
				r.Sensors = append(r.Sensors, Sensor{Name: firstNonEmpty(en[k].Text(), "fan "+k), Kind: "fan", State: cefcFan[st[k].Int]})
			}
		}
	case "2636": // Juniper: the routing engines' CPU and buffer use, the temperature and state of every part
		if !has("optic") {
			r.Sensors = append(r.Sensors, i.juniperOptics(ctx)...)
		}
		descr := col(oJnxDescr)
		if len(descr) == 0 {
			break
		}
		state, temp, cpu, buf := col(oJnxState), col(oJnxTemp), col(oJnxCPU), col(oJnxBuffer)
		var best, memPct float64
		hadPSU, hadFan, hadTemp := has("psu"), has("fan"), has("temperature") // what the standard read gave, not what this loop adds
		for _, k := range snmpKeys(descr) {
			d := descr[k].Text()
			ld := strings.ToLower(d)
			re := strings.Contains(ld, "routing engine")
			if re && cpu[k].Int > 0 && float64(cpu[k].Int) > best {
				best = float64(cpu[k].Int)
			}
			if re && float64(buf[k].Int) > memPct {
				memPct = float64(buf[k].Int)
			}
			kind := ""
			switch {
			case strings.Contains(ld, "power supply") || strings.Contains(ld, "pem") || strings.Contains(ld, "psu"):
				kind = "psu"
			case strings.Contains(ld, "fan"):
				kind = "fan"
			}
			if kind == "psu" && !hadPSU || kind == "fan" && !hadFan {
				r.Sensors = append(r.Sensors, Sensor{Name: d, Kind: kind, State: jnxState[state[k].Int]})
			}
			if t := temp[k].Int; t > 0 && !hadTemp {
				r.Sensors = append(r.Sensors, Sensor{Name: d, Kind: "temperature", Units: "°C", Reading: f64(float64(t)), State: jnxState[state[k].Int]})
			}
		}
		if r.CPU == nil && best > 0 {
			r.CPU = &CPU{Now: best}
		}
		if len(r.Memory) == 0 && memPct > 0 {
			r.Memory = append(r.Memory, Memory{Name: "Routing Engine", UsedPercent: memPct})
		}
	case "12356": // Fortinet
		if r.CPU == nil {
			if v, ok := one(oFgCPU); ok {
				r.CPU = &CPU{Now: float64(v.Int)}
			}
		}
		if len(r.Memory) == 0 {
			if v, ok := one(oFgMem); ok {
				m := Memory{Name: "memory", UsedPercent: float64(v.Int)}
				if c, ok := one(oFgMemCap); ok && c.Int > 0 {
					m.Total = c.Int * 1024
					m.Used = m.Total * v.Int / 100
					m.Free = m.Total - m.Used
				}
				r.Memory = append(r.Memory, m)
			}
		}
		if len(r.Storage) == 0 {
			if c, ok := one(oFgDiskCap); ok && c.Int > 0 {
				if u, ok := one(oFgDisk); ok {
					r.Storage = append(r.Storage, Storage{Name: "disk", Size: c.Int << 20, Free: (c.Int - u.Int) << 20, UsedPercent: round1(100 * float64(u.Int) / float64(c.Int))})
				}
			}
		}
		if names := col(oFgSensName); len(names) > 0 && len(r.Sensors) == 0 {
			vals, alrm := col(oFgSensVal), col(oFgSensAlrm)
			for _, k := range snmpKeys(names) {
				n := names[k].Text()
				s := Sensor{Name: n, Kind: snmpSensorKind(n, 0, 0), State: "ok"}
				if alrm[k].Int == 1 {
					s.State = "critical"
				}
				if f, err := strconv.ParseFloat(strings.TrimSpace(vals[k].Text()), 64); err == nil {
					s.Reading = f64(f)
				}
				r.Sensors = append(r.Sensors, s)
			}
		}
	case "3375": // F5
		if r.CPU == nil {
			if v, ok := one(oF5CPU); ok {
				r.CPU = &CPU{Now: float64(v.Int)}
			}
		}
		if len(r.Memory) == 0 {
			if t, ok := one(oF5MemTot); ok && t.Int > 0 {
				u, _ := one(oF5MemUsed)
				r.Memory = append(r.Memory, Memory{Name: "memory", Total: t.Int, Used: u.Int, Free: t.Int - u.Int, UsedPercent: round1(100 * float64(u.Int) / float64(t.Int))})
			}
		}
		stat := map[int64]string{0: "failed", 1: "ok", 2: "not present"}
		if !has("fan") {
			for _, k := range snmpKeysOf(col(oF5Fan)) {
				r.Sensors = append(r.Sensors, Sensor{Name: "fan " + k, Kind: "fan", State: stat[col(oF5Fan)[k].Int]})
			}
		}
		if !has("psu") {
			for _, k := range snmpKeysOf(col(oF5Psu)) {
				r.Sensors = append(r.Sensors, Sensor{Name: "power supply " + k, Kind: "psu", State: stat[col(oF5Psu)[k].Int]})
			}
		}
		if !has("temperature") {
			t := col(oF5Temp)
			for _, k := range snmpKeysOf(t) {
				r.Sensors = append(r.Sensors, Sensor{Name: "chassis temperature " + k, Kind: "temperature", Units: "°C", Reading: f64(float64(t[k].Int)), State: "ok"})
			}
		}
	}
	if r.Details.Unavailable != nil {
		if r.CPU != nil {
			delete(r.Details.Unavailable, "cpu")
		}
		if len(r.Memory) > 0 {
			delete(r.Details.Unavailable, "memory")
		}
		if len(r.Sensors) > 0 {
			delete(r.Details.Unavailable, "sensors")
		}
		if len(r.Details.Unavailable) == 0 {
			r.Details.Unavailable = nil
		}
	}
}

func snmpKeysOf(m map[string]snmpVar) []string { return snmpKeys(m) }

func firstNonEmpty(a, b string) string {
	if a != "" {
		return a
	}
	return b
}

// juniperOptics reads JUNIPER-DOM-MIB: for each transceiver (and lane) its receive and transmit power and its temperature, each with a
// state from the limits the transceiver itself reports (below the low alarm or above the high alarm: critical; past a warning limit:
// warning).  A row with no light and no temperature is an empty cage.
func (i *ios) juniperOptics(ctx context.Context) []Sensor {
	col := func(o string) map[string]snmpVar { m, _ := i.c.column(ctx, o); return m }
	rx, tx, temp := col(oJdRx), col(oJdTx), col(oJdTemp)
	if len(rx)+len(tx)+len(temp) == 0 {
		return nil
	}
	rxHA, rxLA, rxHW, rxLW := col(oJdRxHiAl), col(oJdRxLoAl), col(oJdRxHiWn), col(oJdRxLoWn)
	txHA, txLA, txHW, txLW := col(oJdTxHiAl), col(oJdTxLoAl), col(oJdTxHiWn), col(oJdTxLoWn)
	labels := i.ifLabels(ctx)
	state := func(v int64, ha, la, hw, lw map[string]snmpVar, k string) string {
		switch {
		case la[k].Int != 0 && v <= la[k].Int || ha[k].Int != 0 && v >= ha[k].Int:
			return "critical"
		case lw[k].Int != 0 && v <= lw[k].Int || hw[k].Int != 0 && v >= hw[k].Int:
			return "warning"
		}
		return "ok"
	}
	var out []Sensor
	for _, k := range snmpKeys(rx) {
		if rx[k].Int <= -4000 && tx[k].Int <= -4000 && temp[k].Int == 0 { // no transceiver in the cage
			continue
		}
		ifx, lane, _ := strings.Cut(k, ".")
		name := firstNonEmpty(labels[ifx], "interface "+ifx)
		if lane != "" && lane != "0" {
			name += " lane " + lane
		}
		out = append(out,
			Sensor{Name: name + " Rx power", Kind: "optic", Units: "dBm", Reading: f64(float64(rx[k].Int) / 100), State: state(rx[k].Int, rxHA, rxLA, rxHW, rxLW, k)},
			Sensor{Name: name + " Tx power", Kind: "optic", Units: "dBm", Reading: f64(float64(tx[k].Int) / 100), State: state(tx[k].Int, txHA, txLA, txHW, txLW, k)})
		if t := temp[k].Int; t != 0 {
			out = append(out, Sensor{Name: name + " temperature", Kind: "optic", Units: "°C", Reading: f64(float64(t)), State: "ok"})
		}
	}
	return out
}
