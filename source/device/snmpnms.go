package device

import (
	"context"
	"net"
	"regexp"
	"sort"
	"strconv"
	"strings"
)

// What the SNMP driver reads for the poller beyond the interfaces and neighbors: the device's health (CPU, memory, storage and the
// environment), its components with their serial numbers, and the results of the probes the device runs itself (Cisco IP SLA,
// and any agent with the standard DISMAN-PING-MIB, such as Juniper RPM).  Every read is a walk of a few columns; a table the agent
// does not have is not an error, it is named in Unavailable (or the list is empty).
//
// The OIDs follow the MIB definitions; they have not all been tried against a real device.  See the CHANGELOG.

// Inventorier is a driver that lists the device's physical components (chassis, modules, power supplies, fans, optics).
type Inventorier interface {
	Inventory(ctx context.Context) ([]Component, error)
}

// LiveInventory is an Inventorier whose list is cheap to read and changes by the minute (which VMs are running): it is read on
// every poll, not only with the facts.
type LiveInventory interface {
	Inventorier
	LiveInventory()
}

// Component is one entry of the device's physical inventory (ENTITY-MIB entPhysicalTable).
type Component struct {
	Index    string `json:"index"`
	Parent   string `json:"parent,omitempty"`
	Class    string `json:"class,omitempty"`
	Name     string `json:"name,omitempty"`
	Descr    string `json:"descr,omitempty"`
	Model    string `json:"model,omitempty"`
	Serial   string `json:"serial,omitempty"`
	Vendor   string `json:"vendor,omitempty"`
	Hardware string `json:"hw_rev,omitempty"`
	Firmware string `json:"fw_rev,omitempty"`
	Software string `json:"sw_rev,omitempty"`
	// where a listed member of an organization (Meraki) is, and what it is reached by; Descr holds the same in one line
	Site     string `json:"site,omitempty"`
	Status   string `json:"status,omitempty"`
	IP       string `json:"ip,omitempty"`
	PublicIP string `json:"public_ip,omitempty"`
	MAC      string `json:"mac,omitempty"`
	Tags     string `json:"tags,omitempty"`
	Role     string `json:"role,omitempty"` // a server of a cluster (Technitium): Primary, Secondary
	// a node, VM or container of a virtualization cluster (Proxmox): the node it is on and what it is given
	Host string `json:"host,omitempty"`
	CPUs int64  `json:"cpus,omitempty"`
	Mem  int64  `json:"mem,omitempty"`  // bytes
	Disk int64  `json:"disk,omitempty"` // bytes
	// what a backup server (PBS) holds: when a snapshot was taken (a group: its newest), how many snapshots a group has, who owns
	// it, and a datastore's size (Disk is what of it is used)
	Time  int64  `json:"time,omitempty"`
	Count int64  `json:"count,omitempty"`
	Owner string `json:"owner,omitempty"`
	Total int64  `json:"total,omitempty"` // bytes
}

// SLAer is a driver that reads the probes the device runs (IP SLA, RPM, DISMAN-PING).
type SLAer interface {
	SLA(ctx context.Context) ([]Probe, error)
}

// Probe is one probe the device runs and its latest result.  A figure the device did not report is nil.  State is the device's
// verdict of the last run in words: ok, timeout, over threshold, unreachable, error, ... ("" when the device gives none).
type Probe struct {
	ID       string   `json:"id"`
	Source   string   `json:"source"` // "ipsla" or "ping-mib"
	Tag      string   `json:"tag,omitempty"`
	Type     string   `json:"type,omitempty"`
	Target   string   `json:"target,omitempty"`
	FreqSec  int64    `json:"freq_s,omitempty"`
	State    string   `json:"state,omitempty"`
	RTTms    *float64 `json:"rtt_ms,omitempty"`
	MinMs    *float64 `json:"min_ms,omitempty"`
	MaxMs    *float64 `json:"max_ms,omitempty"`
	JitterMs *float64 `json:"jitter_ms,omitempty"`
	LossPct  *float64 `json:"loss_pct,omitempty"`
	MOS      *float64 `json:"mos,omitempty"`
	Sent     int64    `json:"sent,omitempty"`
	Received int64    `json:"received,omitempty"`
}

const (
	// HOST-RESOURCES-MIB
	oHrProcLoad  = "1.3.6.1.2.1.25.3.3.1.2"
	oHrStorType  = "1.3.6.1.2.1.25.2.3.1.2"
	oHrStorDescr = "1.3.6.1.2.1.25.2.3.1.3"
	oHrStorUnits = "1.3.6.1.2.1.25.2.3.1.4"
	oHrStorSize  = "1.3.6.1.2.1.25.2.3.1.5"
	oHrStorUsed  = "1.3.6.1.2.1.25.2.3.1.6"
	hrStorRAM    = "1.3.6.1.2.1.25.2.1.2"
	hrStorDisk   = "1.3.6.1.2.1.25.2.1.4"
	hrStorFlash  = "1.3.6.1.2.1.25.2.1.9"
	// CISCO-PROCESS-MIB cpmCPUTotalTable and CISCO-MEMORY-POOL-MIB ciscoMemoryPoolTable
	oCpm5sec      = "1.3.6.1.4.1.9.9.109.1.1.1.1.6"
	oCpm1min      = "1.3.6.1.4.1.9.9.109.1.1.1.1.7"
	oCpm5min      = "1.3.6.1.4.1.9.9.109.1.1.1.1.8"
	oCpmMemUsed   = "1.3.6.1.4.1.9.9.109.1.1.1.1.12" // cpmCPUMemoryUsed, kB: the memory of the CPU's whole system (IOS-XE: Linux)
	oCpmMemFree   = "1.3.6.1.4.1.9.9.109.1.1.1.1.13"
	oCpmMemHCUsed = "1.3.6.1.4.1.9.9.109.1.1.1.1.17" // the same in 64 bits
	oCpmMemHCFree = "1.3.6.1.4.1.9.9.109.1.1.1.1.19"
	oCmpName      = "1.3.6.1.4.1.9.9.48.1.1.1.2"
	oCmpUsed      = "1.3.6.1.4.1.9.9.48.1.1.1.5"
	oCmpFree      = "1.3.6.1.4.1.9.9.48.1.1.1.6"
	oEntDescr     = "1.3.6.1.2.1.47.1.1.1.1.2"
	oEntParent    = "1.3.6.1.2.1.47.1.1.1.1.4"
	oEntName      = "1.3.6.1.2.1.47.1.1.1.1.7"
	oEntHwRev     = "1.3.6.1.2.1.47.1.1.1.1.8"
	oEntFwRev     = "1.3.6.1.2.1.47.1.1.1.1.9"
	oEntSwRev     = "1.3.6.1.2.1.47.1.1.1.1.10"
	oEntMfg       = "1.3.6.1.2.1.47.1.1.1.1.12"
	// ENTITY-SENSOR-MIB entPhySensorTable (indexed by entPhysicalIndex)
	oSensType  = "1.3.6.1.2.1.99.1.1.1.1"
	oSensScale = "1.3.6.1.2.1.99.1.1.1.2"
	oSensPrec  = "1.3.6.1.2.1.99.1.1.1.3"
	oSensValue = "1.3.6.1.2.1.99.1.1.1.4"
	oSensOper  = "1.3.6.1.2.1.99.1.1.1.5"
	// CISCO-ENTITY-SENSOR-MIB entSensorValueTable (indexed by entPhysicalIndex): what IOS and IOS-XE switches give their transceiver
	// light (DOM) in; they leave ENTITY-SENSOR-MIB's entPhySensorTable empty.  Same type, scale and status numbers.
	oCSensType  = "1.3.6.1.4.1.9.9.91.1.1.1.1.1"
	oCSensScale = "1.3.6.1.4.1.9.9.91.1.1.1.1.2"
	oCSensPrec  = "1.3.6.1.4.1.9.9.91.1.1.1.1.3"
	oCSensValue = "1.3.6.1.4.1.9.9.91.1.1.1.1.4"
	oCSensOper  = "1.3.6.1.4.1.9.9.91.1.1.1.1.5"
	// CISCO-ENVMON-MIB
	oEnvTempDescr = "1.3.6.1.4.1.9.9.13.1.3.1.2"
	oEnvTempValue = "1.3.6.1.4.1.9.9.13.1.3.1.3"
	oEnvTempState = "1.3.6.1.4.1.9.9.13.1.3.1.6"
	oEnvFanDescr  = "1.3.6.1.4.1.9.9.13.1.4.1.2"
	oEnvFanState  = "1.3.6.1.4.1.9.9.13.1.4.1.3"
	oEnvPsuDescr  = "1.3.6.1.4.1.9.9.13.1.5.1.2"
	oEnvPsuState  = "1.3.6.1.4.1.9.9.13.1.5.1.3"
	// CISCO-RTTMON-MIB
	oRttTag     = "1.3.6.1.4.1.9.9.42.1.2.1.1.3"
	oRttType    = "1.3.6.1.4.1.9.9.42.1.2.1.1.4"
	oRttFreq    = "1.3.6.1.4.1.9.9.42.1.2.1.1.6"
	oRttTarget  = "1.3.6.1.4.1.9.9.42.1.2.2.1.2"
	oRttLastRTT = "1.3.6.1.4.1.9.9.42.1.2.10.1.1"
	oRttSense   = "1.3.6.1.4.1.9.9.42.1.2.10.1.2"
	oJitNum     = "1.3.6.1.4.1.9.9.42.1.5.2.1.1"
	oJitSum     = "1.3.6.1.4.1.9.9.42.1.5.2.1.2"
	oJitMin     = "1.3.6.1.4.1.9.9.42.1.5.2.1.4"
	oJitMax     = "1.3.6.1.4.1.9.9.42.1.5.2.1.5"
	oJitLossSD  = "1.3.6.1.4.1.9.9.42.1.5.2.1.26"
	oJitLossDS  = "1.3.6.1.4.1.9.9.42.1.5.2.1.27"
	oJitMOS     = "1.3.6.1.4.1.9.9.42.1.5.2.1.42"
	oJitAvgJit  = "1.3.6.1.4.1.9.9.42.1.5.2.1.46"
	// DISMAN-PING-MIB
	oPingTarget = "1.3.6.1.2.1.80.1.2.1.4"
	oPingFreq   = "1.3.6.1.2.1.80.1.2.1.10"
	oPingOper   = "1.3.6.1.2.1.80.1.3.1.1"
	oPingMin    = "1.3.6.1.2.1.80.1.3.1.4"
	oPingMax    = "1.3.6.1.2.1.80.1.3.1.5"
	oPingAvg    = "1.3.6.1.2.1.80.1.3.1.6"
	oPingResp   = "1.3.6.1.2.1.80.1.3.1.7"
	oPingSent   = "1.3.6.1.2.1.80.1.3.1.8"
)

var entClasses = map[int64]string{1: "other", 2: "unknown", 3: "chassis", 4: "backplane", 5: "container", 6: "psu", 7: "fan", 8: "sensor", 9: "module", 10: "port", 11: "stack", 12: "cpu", 13: "energy", 14: "battery", 15: "storage"}

// entPhySensorType: 3 voltsAC 4 voltsDC 5 amperes 6 watts 7 hertz 8 celsius 9 percentRH 10 rpm 11 cmm 12 truthvalue
var sensorUnits = map[int64]string{3: "V AC", 4: "V DC", 5: "A", 6: "W", 7: "Hz", 8: "°C", 9: "%RH", 10: "rpm", 11: "cmm", 14: "dBm"}

// entPhySensorOperStatus 1 ok 2 unavailable 3 nonoperational; CISCO-ENVMON states 1 normal 2 warning 3 critical 4 shutdown 5 notPresent 6 notFunctioning
var sensorOper = map[int64]string{1: "ok", 2: "unavailable", 3: "failed"}
var envmonState = map[int64]string{1: "ok", 2: "warning", 3: "critical", 4: "shutdown", 5: "not present", 6: "failed"}

// rttMonLatestRttOperSense
var rttSense = map[int64]string{0: "other", 1: "ok", 2: "disconnected", 3: "over threshold", 4: "timeout", 5: "busy", 6: "not connected", 7: "dropped",
	8: "sequence error", 9: "verify error", 10: "application error", 11: "dns timeout", 12: "tcp connect timeout", 13: "http timeout", 14: "dns error",
	15: "http error", 16: "error"}

// rttMonCtrlAdminRttType
var rttTypes = map[int64]string{1: "echo", 2: "path-echo", 3: "file-io", 4: "script", 5: "udp-echo", 6: "tcp-connect", 7: "http", 8: "dns", 9: "udp-jitter",
	10: "dlsw", 11: "dhcp", 12: "ftp", 13: "voip", 14: "rtp", 15: "lsp-group", 16: "icmp-jitter", 17: "lsp-ping", 18: "lsp-trace", 19: "ethernet-ping",
	20: "ethernet-jitter", 21: "lsp-ping-pseudowire", 22: "video", 23: "y1731-delay", 24: "y1731-loss", 25: "mcast-jitter", 26: "fabric-path-echo"}

// pingResultsOperStatus 1 enabled 2 disabled 3 completed
var pingOper = map[int64]string{1: "running", 2: "disabled", 3: "completed"}

func f64(v float64) *float64 { return &v }

// Resources reads CPU, memory, storage and the environment.  CPU: the Cisco process MIB, else the average of hrProcessorLoad.
// Memory: the Cisco memory pools, else hrStorage RAM.  Storage: hrStorage disks and flash.  Sensors: ENTITY-SENSOR-MIB and
// CISCO-ENVMON-MIB (temperatures, fans, power supplies).
func (i *ios) Resources(ctx context.Context) (Resources, error) {
	var r Resources
	r.Details.Unavailable = map[string]string{}
	col := func(o string) map[string]snmpVar { m, _ := i.c.column(ctx, o); return m }
	// CPU
	if c5 := col(oCpm5sec); len(c5) > 0 {
		// every CPU of the device (a switch with four has four rows), averaged
		c1, c5m := col(oCpm1min), col(oCpm5min)
		avg := func(m map[string]snmpVar) float64 {
			var s int64
			for _, v := range m {
				s += v.Int
			}
			return float64(s) / float64(len(m))
		}
		r.CPU = &CPU{Now: avg(c5)}
		if len(c1) > 0 {
			r.CPU.OneMin = avg(c1)
		}
		if len(c5m) > 0 {
			r.CPU.FiveMin = avg(c5m)
		}
	} else if hl := col(oHrProcLoad); len(hl) > 0 {
		var sum int64
		for _, v := range hl {
			sum += v.Int
		}
		r.CPU = &CPU{Now: float64(sum) / float64(len(hl))}
	} else {
		r.Details.Unavailable["cpu"] = "the agent has neither CISCO-PROCESS-MIB nor HOST-RESOURCES-MIB processors"
	}
	if err := ctx.Err(); err != nil {
		return r, err
	}
	// memory and storage: the system's memory (CISCO-PROCESS-MIB, what the switch's own page shows), then the IOS pools
	used, free := col(oCpmMemHCUsed), col(oCpmMemHCFree)
	if len(used) == 0 {
		used, free = col(oCpmMemUsed), col(oCpmMemFree)
	}
	for _, k := range snmpKeys(used) {
		u, f := used[k].Int*1024, free[k].Int*1024
		if u+f <= 0 {
			continue
		}
		m := Memory{Name: "System memory", Used: u, Free: f, Total: u + f, UsedPercent: round1(100 * float64(u) / float64(u+f))}
		if len(used) > 1 {
			m.Name += " " + k
		}
		r.Memory = append(r.Memory, m)
	}
	if names := col(oCmpName); len(names) > 0 {
		used, free := col(oCmpUsed), col(oCmpFree)
		for _, k := range snmpKeys(names) {
			u, f := used[k].Int, free[k].Int
			m := Memory{Name: names[k].Text(), Used: u, Free: f, Total: u + f, Pool: true}
			if m.Total > 0 {
				m.UsedPercent = round1(100 * float64(u) / float64(m.Total))
			}
			r.Memory = append(r.Memory, m)
		}
	}
	if types := col(oHrStorType); len(types) > 0 {
		descr, units, size, used := col(oHrStorDescr), col(oHrStorUnits), col(oHrStorSize), col(oHrStorUsed)
		for _, k := range snmpKeys(types) {
			t := strings.Trim(types[k].Str, ".")
			u := units[k].Int
			if u <= 0 {
				u = 1
			}
			sz, us := size[k].Int*u, used[k].Int*u
			pct := 0.0
			if sz > 0 {
				pct = round1(100 * float64(us) / float64(sz))
			}
			switch t {
			case hrStorRAM:
				if len(r.Memory) == 0 || !hasCiscoPools(r.Memory) {
					r.Memory = append(r.Memory, Memory{Name: descr[k].Text(), Total: sz, Used: us, Free: sz - us, UsedPercent: pct})
				}
			case hrStorDisk, hrStorFlash:
				r.Storage = append(r.Storage, Storage{Name: descr[k].Text(), Size: sz, Free: sz - us, UsedPercent: pct})
			}
		}
	}
	if len(r.Memory) == 0 {
		r.Details.Unavailable["memory"] = "the agent has neither CISCO-MEMORY-POOL-MIB nor HOST-RESOURCES-MIB storage"
	}
	if err := ctx.Err(); err != nil {
		return r, err
	}
	// the environment
	r.Sensors = append(r.Sensors, i.entitySensors(ctx)...)
	r.Sensors = append(r.Sensors, i.envmonSensors(ctx)...)
	if len(r.Sensors) == 0 {
		r.Details.Unavailable["sensors"] = "the agent has neither ENTITY-SENSOR-MIB nor CISCO-ENVMON-MIB"
	}
	if ups := i.upsSensors(ctx); len(ups) > 0 { // a UPS: its battery and its power are its health; it has no CPU or memory to name as missing
		r.Sensors = append(r.Sensors, ups...)
		delete(r.Details.Unavailable, "cpu")
		delete(r.Details.Unavailable, "memory")
		delete(r.Details.Unavailable, "sensors")
	}
	i.vendorResources(ctx, &r) // the maker's own MIB for what the standard ones left empty
	if len(r.Details.Unavailable) == 0 {
		r.Details.Unavailable = nil
	}
	return r, nil
}

func hasCiscoPools(m []Memory) bool {
	for _, x := range m {
		if x.Total > 0 && (x.Name == "Processor" || x.Name == "I/O" || strings.Contains(x.Name, "Pool")) {
			return true
		}
	}
	return false
}

// entitySensors reads ENTITY-SENSOR-MIB: each sensor's name is the entPhysicalName of the same index.
func (i *ios) entitySensors(ctx context.Context) []Sensor {
	// RFC 3433 first; a Cisco IOS or IOS-XE switch answers nothing there and keeps its sensors (the transceivers' light among them)
	// in CISCO-ENTITY-SENSOR-MIB, whose columns and numbers are the same.
	oType, oScale, oPrec, oValue, oOper := oSensType, oSensScale, oSensPrec, oSensValue, oSensOper
	types, _ := i.c.column(ctx, oType)
	if len(types) == 0 {
		oType, oScale, oPrec, oValue, oOper = oCSensType, oCSensScale, oCSensPrec, oCSensValue, oCSensOper
		types, _ = i.c.column(ctx, oType)
	}
	if len(types) == 0 {
		return nil
	}
	col := func(o string) map[string]snmpVar { m, _ := i.c.column(ctx, o); return m }
	scale, prec, val, oper, names, descr, class := col(oScale), col(oPrec), col(oValue), col(oOper), col(oEntName), col(oEntDescr), col(oEntClass)
	var out []Sensor
	var optic []int // the positions of the transceiver sensors, and their indexes
	var optKeys []string
	for _, k := range snmpKeys(types) {
		t := types[k].Int
		name := names[k].Text()
		if name == "" {
			name = descr[k].Text()
		}
		if name == "" {
			name = "sensor " + k
		}
		s := Sensor{Name: name, Units: sensorUnits[t], State: sensorOper[oper[k].Int]}
		v := float64(val[k].Int) * sensorScale(scale[k].Int)
		for p := prec[k].Int; p > 0; p-- {
			v /= 10
		}
		if t != 12 && t != 1 && t != 2 { // truthvalue, other, unknown: no reading
			s.Reading = f64(round3(v))
		}
		s.Kind = snmpSensorKind(name, t, class[k].Int)
		if s.Kind == "optic" {
			if n, ok := opticSensorName(name, t == 14 || s.Units == "dBm"); ok {
				s.Name = n
			} else if n, ok := opticElectricName(name, s.Units); ok {
				s.Name = n
				switch {
				case strings.HasSuffix(n, " voltage"):
					s.Units = "V"
				case strings.HasSuffix(n, " Tx bias"): // in mA, as the other drivers give it, and rounded only then
					s.Units, s.Reading = "mA", f64(round3(v*1000))
				}
			}
			optic = append(optic, len(out))
			optKeys = append(optKeys, k)
		}
		out = append(out, s)
	}
	i.opticThresholds(ctx, out, optic, optKeys)
	return muteDarkTransceivers(dropAbsentLanes(out))
}

var opticLanePowerRE = regexp.MustCompile(`^(.+) lane \d+ (Rx|Tx) power$`)

// dropAbsentLanes leaves out the lanes a port does not have.  An SFP in a QSFP adapter on a Catalyst has the port's own Tx and Rx power
// and also four lanes of each, all at -40 dBm: where the port has a reading of its own for a direction and no lane of that direction
// shows light, the lanes say nothing and are left out.  Without a reading of the port's own, or with any lane lit, every lane stays.
func dropAbsentLanes(in []Sensor) []Sensor {
	const dark = -40
	whole, lit := map[string]bool{}, map[string]bool{} // by "<port> Rx power": the port has its own reading; a lane of it shows light
	for _, s := range in {
		if s.Kind != "optic" {
			continue
		}
		if m := opticLanePowerRE.FindStringSubmatch(s.Name); m == nil {
			whole[s.Name] = true
		} else if s.Reading != nil && *s.Reading > dark {
			lit[m[1]+" "+m[2]+" power"] = true
		}
	}
	out := in[:0]
	for _, s := range in {
		if m := opticLanePowerRE.FindStringSubmatch(s.Name); m != nil && s.Kind == "optic" {
			if k := m[1] + " " + m[2] + " power"; whole[k] && !lit[k] {
				continue
			}
		}
		out = append(out, s)
	}
	return out
}

// muteDarkTransceivers takes the verdict off a transceiver (or a lane of one) that shows nothing at all: Rx and Tx at -40 dBm
// or below, the floor of what it measures, and no laser current.  Its laser is off; the device counts that as past its limits,
// but it is no measurement of light.  A lane that only receives nothing is still judged.
func muteDarkTransceivers(out []Sensor) []Sensor {
	const dark = -40
	rx, tx, bias := map[string]int{}, map[string]int{}, map[string]int{} // by "<port>[ lane N]": the sensor's place in out
	for n, s := range out {
		if s.Kind != "optic" {
			continue
		}
		for suffix, m := range map[string]map[string]int{" Rx power": rx, " Tx power": tx, " Tx bias": bias} {
			if port, ok := strings.CutSuffix(s.Name, suffix); ok {
				m[port] = n
			}
		}
	}
	off := func(n int, limit float64) bool { return out[n].Reading != nil && *out[n].Reading <= limit }
	for port, r := range rx {
		t, ok := tx[port]
		if !ok || !off(r, dark) || !off(t, dark) {
			continue
		}
		b, hasBias := bias[port]
		if hasBias && !off(b, 0) {
			continue
		}
		out[r].State, out[t].State = "unavailable", "unavailable"
		if hasBias {
			out[b].State = "unavailable"
		}
	}
	return out
}

// CISCO-ENTITY-SENSOR-MIB entSensorThresholdTable, indexed by sensor and threshold: how serious the threshold is (10 minor, 20 major,
// 30 critical) and whether the reading is past it now.
const (
	oThrSeverity   = "1.3.6.1.4.1.9.9.91.1.2.1.1.2"
	oThrEvaluation = "1.3.6.1.4.1.9.9.91.1.2.1.1.5"
)

// opticThresholds gives a transceiver sensor its state from the thresholds the device itself holds for it: past a critical or
// major one: critical; past a minor one: warning.  A device without the table leaves the state as the sensor's own status.
func (i *ios) opticThresholds(ctx context.Context, out []Sensor, optic []int, keys []string) {
	if len(optic) == 0 {
		return
	}
	sev, _ := i.c.column(ctx, oThrSeverity)
	eval, _ := i.c.column(ctx, oThrEvaluation)
	if len(sev) == 0 || len(eval) == 0 {
		return
	}
	for n, p := range optic {
		worst := int64(0)
		for tk, e := range eval {
			if e.Int == 1 && strings.HasPrefix(tk, keys[n]+".") && sev[tk].Int > worst {
				worst = sev[tk].Int
			}
		}
		switch {
		case worst >= 20:
			out[p].State = "critical"
		case worst >= 10:
			out[p].State = "warning"
		}
	}
}

var (
	optPortCut = regexp.MustCompile(`(?i)\s+(lane\b|module\b|transceiver\b|receive\b|received\b|transmit\b|transmitted\b|rx\b|tx\b|supply\b|bias\b|temperature\b|optical\b|laser\b|input\b|output\b|dom\b|sfp\b|qsfp\b)`)
	optLaneRE  = regexp.MustCompile(`(?i)\blane\s*(\d+)`)
	optNumRE   = regexp.MustCompile(`(?i)^\s*transceiver\s+(\d+)\b`)
	optRxRE    = regexp.MustCompile(`(?i)\b(rx|receive|received|input)\b`)
	optTxRE    = regexp.MustCompile(`(?i)\b(tx|transmit|transmitted|output)\b`)
)

// opticSensorName names a transceiver sensor as the other drivers do: "<port> Rx power", "<port> lane 2 Tx power", "<port> temperature".
// IOS-XE says "TenGigabitEthernet1/1/1 Receive Power Sensor", NX-OS "Ethernet1/1 Lane 1 Transceiver Receive Power Sensor".  A name with no
// port in front of the words (or a sensor that is neither light nor temperature: voltage, bias current) is left as it is.
func opticSensorName(name string, dbm bool) (string, bool) {
	loc := optPortCut.FindStringIndex(name)
	if loc == nil {
		return name, false
	}
	port := strings.TrimSpace(name[:loc[0]])
	if port == "" || !strings.ContainsAny(port, "0123456789") {
		return name, false
	}
	rest := name[loc[0]:]
	// "subslot 0/0 transceiver 1": a slot's transceivers are told apart by their number
	if m := optNumRE.FindStringSubmatch(rest); m != nil {
		port += " transceiver " + m[1]
	}
	lane := ""
	if m := optLaneRE.FindStringSubmatch(rest); m != nil {
		lane = " lane " + m[1]
	}
	l := strings.ToLower(rest)
	switch {
	case strings.Contains(l, "volt") || strings.Contains(l, "bias") || strings.Contains(l, "current"):
		return name, false
	case strings.Contains(l, "temp"):
		return port + " temperature", true
	case strings.Contains(l, "pow") || dbm:
		if optRxRE.MatchString(rest) {
			return port + lane + " Rx power", true
		}
		if optTxRE.MatchString(rest) {
			return port + lane + " Tx power", true
		}
	}
	return name, false
}

// opticElectricName names a transceiver's supply voltage and laser bias current "<port> voltage" and "<port> Tx bias", as the other
// drivers do, so that they are charted with the port.
func opticElectricName(name, units string) (string, bool) {
	loc := optPortCut.FindStringIndex(name)
	if loc == nil {
		return name, false
	}
	port := strings.TrimSpace(name[:loc[0]])
	if port == "" || !strings.ContainsAny(port, "0123456789") {
		return name, false
	}
	rest := name[loc[0]:]
	if m := optNumRE.FindStringSubmatch(rest); m != nil {
		port += " transceiver " + m[1]
	}
	l := strings.ToLower(rest)
	switch {
	case strings.HasPrefix(units, "V") && strings.Contains(l, "volt"):
		return port + " voltage", true
	case units == "A" && strings.Contains(l, "bias"):
		if m := optLaneRE.FindStringSubmatch(rest); m != nil {
			port += " lane " + m[1]
		}
		return port + " Tx bias", true
	}
	return name, false
}

// envmonSensors reads CISCO-ENVMON-MIB: temperatures (with readings), fans and power supplies (states).
func (i *ios) envmonSensors(ctx context.Context) []Sensor {
	var out []Sensor
	col := func(o string) map[string]snmpVar { m, _ := i.c.column(ctx, o); return m }
	if d := col(oEnvTempDescr); len(d) > 0 {
		v, st := col(oEnvTempValue), col(oEnvTempState)
		for _, k := range snmpKeys(d) {
			s := Sensor{Name: d[k].Text(), Kind: "temperature", Units: "°C", State: envmonState[st[k].Int]}
			if x, ok := v[k]; ok {
				s.Reading = f64(float64(x.Int))
			}
			out = append(out, s)
		}
	}
	if d := col(oEnvFanDescr); len(d) > 0 {
		st := col(oEnvFanState)
		for _, k := range snmpKeys(d) {
			out = append(out, Sensor{Name: d[k].Text(), Kind: "fan", State: envmonState[st[k].Int]})
		}
	}
	if d := col(oEnvPsuDescr); len(d) > 0 {
		st := col(oEnvPsuState)
		for _, k := range snmpKeys(d) {
			out = append(out, Sensor{Name: d[k].Text(), Kind: "psu", State: envmonState[st[k].Int]})
		}
	}
	return out
}

// sensorScale is entPhySensorScale as a factor: 1 yocto … 9 units … 17 yotta.
func sensorScale(s int64) float64 {
	if s < 1 || s > 17 {
		return 1
	}
	f := 1.0
	for e := s - 9; e > 0; e-- {
		f *= 1000
	}
	for e := s - 9; e < 0; e++ {
		f /= 1000
	}
	return f
}

var opticNameRE = regexp.MustCompile(`(?i)transceiver|optic|\b(?:sfp|xfp|qsfp|osfp|cfp|dom)\b|sfp\+|qsfp|\blane\b|rx power|tx power|receive power|transmit power|laser`)

// a name that starts with an interface (Te1/1/1, Ethernet1/1, xe-0/0/0) and goes on to its module's temperature or bias current: the
// transceiver's own sensors, not the chassis'
var (
	optIfNameRE = regexp.MustCompile(`^[A-Za-z][A-Za-z-]*\d+(/\d+)+\b`)
	optSelfRE   = regexp.MustCompile(`(?i)module temperature|bias current|supply voltage`)
)

func snmpSensorKind(name string, t, class int64) string {
	n := strings.ToLower(name)
	switch {
	case t != 12 && optIfNameRE.MatchString(name) && optSelfRE.MatchString(name):
		return "optic"
	case t != 12 && (t == 14 || opticNameRE.MatchString(name)): // the light of a transceiver and its own temperature and current: the Optics list, not the chassis temperatures
		return "optic"
	case t == 8 || strings.Contains(n, "temp"):
		return "temperature"
	case t == 10 || class == 7 || strings.Contains(n, "fan"):
		return "fan"
	case class == 6 || strings.Contains(n, "power") || strings.Contains(n, "psu"):
		return "psu"
	case t == 3 || t == 4:
		return "voltage"
	case t == 5:
		return "current"
	case t == 6:
		return "power"
	}
	return "other"
}

// Inventory reads ENTITY-MIB's entPhysicalTable.
func (i *ios) Inventory(ctx context.Context) ([]Component, error) {
	class, err := i.c.column(ctx, oEntClass)
	if err != nil && len(class) == 0 {
		return nil, err
	}
	col := func(o string) map[string]snmpVar { m, _ := i.c.column(ctx, o); return m }
	parent, name, descr, model, serial, mfg, hw, fw, sw := col(oEntParent), col(oEntName), col(oEntDescr), col(oEntModel), col(oEntSerial), col(oEntMfg), col(oEntHwRev), col(oEntFwRev), col(oEntSwRev)
	out := make([]Component, 0, len(class))
	for _, k := range snmpKeys(class) {
		c := Component{Index: k, Class: entClasses[class[k].Int], Name: name[k].Text(), Descr: descr[k].Text(), Model: strings.TrimSpace(model[k].Text()),
			Serial: strings.TrimSpace(serial[k].Text()), Vendor: mfg[k].Text(), Hardware: hw[k].Text(), Firmware: fw[k].Text(), Software: sw[k].Text()}
		if p := parent[k].Int; p != 0 {
			c.Parent = strconv.FormatInt(p, 10)
		}
		out = append(out, c)
	}
	return out, nil
}

// SLA reads the IP SLA operations (CISCO-RTTMON-MIB) and the DISMAN-PING-MIB tests.
func (i *ios) SLA(ctx context.Context) ([]Probe, error) {
	var out []Probe
	col := func(o string) map[string]snmpVar { m, _ := i.c.column(ctx, o); return m }
	if types := col(oRttType); len(types) > 0 {
		tag, freq, target, last, sense := col(oRttTag), col(oRttFreq), col(oRttTarget), col(oRttLastRTT), col(oRttSense)
		jn, js, jmin, jmax, lsd, lds, mos, jit := col(oJitNum), col(oJitSum), col(oJitMin), col(oJitMax), col(oJitLossSD), col(oJitLossDS), col(oJitMOS), col(oJitAvgJit)
		for _, k := range snmpKeys(types) {
			p := Probe{ID: "ipsla:" + k, Source: "ipsla", Tag: tag[k].Text(), Type: rttTypes[types[k].Int], FreqSec: freq[k].Int}
			if p.Type == "" {
				p.Type = "type-" + strconv.FormatInt(types[k].Int, 10)
			}
			if t, ok := target[k]; ok {
				p.Target = addrText(t)
			}
			if s, ok := sense[k]; ok {
				p.State = rttSense[s.Int]
				if p.State == "ok" || p.State == "over threshold" {
					if v, ok := last[k]; ok {
						p.RTTms = f64(float64(v.Int))
					}
				}
			}
			if n, ok := jn[k]; ok && n.Int > 0 { // a jitter operation: its own figures for the last run
				p.RTTms = f64(round3(float64(js[k].Int) / float64(n.Int)))
				p.MinMs, p.MaxMs = f64(float64(jmin[k].Int)), f64(float64(jmax[k].Int))
				lost := lsd[k].Int + lds[k].Int
				p.Sent, p.Received = n.Int+lost, n.Int
				p.LossPct = f64(round3(100 * float64(lost) / float64(n.Int+lost)))
				if v, ok := jit[k]; ok {
					p.JitterMs = f64(float64(v.Int))
				}
				if v, ok := mos[k]; ok && v.Int > 0 {
					p.MOS = f64(float64(v.Int) / 100)
				}
			}
			out = append(out, p)
		}
	}
	if err := ctx.Err(); err != nil {
		return out, err
	}
	if oper := col(oPingOper); len(oper) > 0 {
		target, freq, mn, mx, avg, resp, sent := col(oPingTarget), col(oPingFreq), col(oPingMin), col(oPingMax), col(oPingAvg), col(oPingResp), col(oPingSent)
		for _, k := range snmpKeys(oper) {
			p := Probe{ID: "ping:" + pingIndexName(k), Source: "ping-mib", Type: "ping", Tag: pingIndexName(k), FreqSec: freq[k].Int, State: pingOper[oper[k].Int]}
			if t, ok := target[k]; ok {
				p.Target = addrText(t)
			}
			p.Sent, p.Received = sent[k].Int, resp[k].Int
			if p.Received > 0 {
				p.RTTms, p.MinMs, p.MaxMs = f64(float64(avg[k].Int)), f64(float64(mn[k].Int)), f64(float64(mx[k].Int))
			}
			if p.Sent > 0 {
				p.LossPct = f64(round3(100 * float64(p.Sent-p.Received) / float64(p.Sent)))
				if p.Received == 0 {
					p.State = "timeout"
				} else if p.State == "completed" || p.State == "running" {
					p.State = "ok"
				}
			}
			out = append(out, p)
		}
	}
	return out, nil
}

// pingIndexName turns the index of a DISMAN-PING-MIB row (the owner and the test name, each as a length and its bytes) into
// "owner/test".
func pingIndexName(k string) string {
	parts := strings.Split(k, ".")
	var words []string
	for len(parts) > 0 {
		n, err := strconv.Atoi(parts[0])
		if err != nil || n < 0 || n > len(parts)-1 {
			return k
		}
		b := make([]byte, 0, n)
		for _, x := range parts[1 : n+1] {
			c, err := strconv.Atoi(x)
			if err != nil || c < 0 || c > 255 {
				return k
			}
			b = append(b, byte(c))
		}
		words = append(words, string(b))
		parts = parts[n+1:]
	}
	return strings.Join(words, "/")
}

// addrText shows an address the agent gave as an octet string (4 or 16 bytes) as an IP address, anything else as text.
func addrText(v snmpVar) string {
	if len(v.Bytes) == 4 || len(v.Bytes) == 16 {
		return net.IP(v.Bytes).String()
	}
	return v.Text()
}

func snmpKeys(m map[string]snmpVar) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Slice(keys, func(a, b int) bool { return numLess(keys[a], keys[b]) })
	return keys
}

func snmpFirstKey(m map[string]snmpVar) string {
	k := snmpKeys(m)
	if len(k) == 0 {
		return ""
	}
	return k[0]
}

func round1(v float64) float64 { return float64(int64(v*10+0.5)) / 10 }
func round3(v float64) float64 {
	if v < 0 {
		return -float64(int64(-v*1000+0.5)) / 1000
	}
	return float64(int64(v*1000+0.5)) / 1000
}
