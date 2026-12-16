package device

import (
	"context"
	"sort"
	"testing"
	"time"
)

func vOID(o, val string) snmpVar {
	b, _ := berOID(val)
	return snmpVar{OID: o, Tag: tagOID, Bytes: b[2:]}
}

// a router's health, inventory and probes as the MIBs lay them out
func nmsMIB() []snmpVar {
	m := iosMIB()
	m = append(m,
		// CISCO-PROCESS-MIB and CISCO-MEMORY-POOL-MIB
		vGauge(oCpm5sec+".1", 12), vGauge(oCpm1min+".1", 9), vGauge(oCpm5min+".1", 7),
		vStr(oCmpName+".1", "Processor"), vGauge(oCmpUsed+".1", 300), vGauge(oCmpFree+".1", 700),
		// HOST-RESOURCES: a flash file system (RAM is not taken: the Cisco pools are there)
		vOID(oHrStorType+".1", hrStorRAM), vStr(oHrStorDescr+".1", "Physical memory"), vInt(oHrStorUnits+".1", 1024), vInt(oHrStorSize+".1", 1000), vInt(oHrStorUsed+".1", 500),
		vOID(oHrStorType+".2", hrStorFlash), vStr(oHrStorDescr+".2", "flash:"), vInt(oHrStorUnits+".2", 4096), vInt(oHrStorSize+".2", 1000), vInt(oHrStorUsed+".2", 250),
		// ENTITY-MIB components and ENTITY-SENSOR-MIB on the same index: a power supply and a temperature
		vInt(oEntClass+".2001", 6), vStr(oEntName+".2001", "PS1"), vStr(oEntSerial+".2001", "LIT2233XYZ"), vInt(oEntParent+".2001", 1001),
		vInt(oEntClass+".2002", 8), vStr(oEntName+".2002", "Inlet Temp"),
		vInt(oSensType+".2002", 8), vInt(oSensScale+".2002", 9), vInt(oSensPrec+".2002", 1), vInt(oSensValue+".2002", 315), vInt(oSensOper+".2002", 1),
		// CISCO-ENVMON: a fan that failed
		vStr(oEnvFanDescr+".1", "Fan 1"), vInt(oEnvFanState+".1", 6),
		// IP SLA: an icmp-echo that answers, and a udp-jitter with losses
		vInt(oRttType+".10", 1), vStr(oRttTag+".10", "to-dc2"), vInt(oRttFreq+".10", 60), vBytes(oRttTarget+".10", []byte{10, 2, 0, 1}),
		vGauge(oRttLastRTT+".10", 23), vInt(oRttSense+".10", 1),
		vInt(oRttType+".20", 9), vStr(oRttTag+".20", "voice"), vInt(oRttFreq+".20", 30), vBytes(oRttTarget+".20", []byte{10, 3, 0, 1}),
		vGauge(oRttLastRTT+".20", 40), vInt(oRttSense+".20", 1),
		vGauge(oJitNum+".20", 98), vGauge(oJitSum+".20", 4116), vGauge(oJitMin+".20", 30), vGauge(oJitMax+".20", 80),
		vGauge(oJitLossSD+".20", 1), vGauge(oJitLossDS+".20", 1), vGauge(oJitMOS+".20", 431), vGauge(oJitAvgJit+".20", 3),
		vInt(oRttType+".30", 1), vStr(oRttTag+".30", "dead"), vBytes(oRttTarget+".30", []byte{10, 9, 9, 9}), vGauge(oRttLastRTT+".30", 0), vInt(oRttSense+".30", 4),
		// DISMAN-PING-MIB: owner "ops", test "wan"
		vBytes(oPingTarget+".3.111.112.115.3.119.97.110", []byte{192, 0, 2, 1}), vInt(oPingFreq+".3.111.112.115.3.119.97.110", 60),
		vInt(oPingOper+".3.111.112.115.3.119.97.110", 3), vGauge(oPingMin+".3.111.112.115.3.119.97.110", 5), vGauge(oPingMax+".3.111.112.115.3.119.97.110", 9),
		vGauge(oPingAvg+".3.111.112.115.3.119.97.110", 6), vGauge(oPingResp+".3.111.112.115.3.119.97.110", 4), vGauge(oPingSent+".3.111.112.115.3.119.97.110", 5),
	)
	sort.Slice(m, func(i, j int) bool { return oidLess(m[i].OID, m[j].OID) })
	return m
}

func openNMS(t *testing.T) (Driver, context.Context) {
	a := &testAgent{mib: nmsMIB(), comm: "ro-comm-7q2x"}
	drv, err := Open(iosDevice(startAgent(t, a)), Credential{Name: "x", Token: "ro-comm-7q2x"})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { drv.Close(context.Background()) })
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	t.Cleanup(cancel)
	return drv, ctx
}

func TestSNMPResources(t *testing.T) {
	drv, ctx := openNMS(t)
	r, err := drv.(Resourcer).Resources(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if r.CPU == nil || r.CPU.Now != 12 || r.CPU.OneMin != 9 || r.CPU.FiveMin != 7 {
		t.Errorf("cpu: %+v", r.CPU)
	}
	if len(r.Memory) != 1 || r.Memory[0].Name != "Processor" || !r.Memory[0].Pool || r.Memory[0].Total != 1000 || r.Memory[0].UsedPercent != 30 {
		t.Errorf("memory (the Cisco pool, not hrStorage RAM as well): %+v", r.Memory)
	}
	if len(r.Storage) != 1 || r.Storage[0].Name != "flash:" || r.Storage[0].Size != 4096000 || r.Storage[0].UsedPercent != 25 {
		t.Errorf("storage: %+v", r.Storage)
	}
	byName := map[string]Sensor{}
	for _, s := range r.Sensors {
		byName[s.Name] = s
	}
	if s := byName["Inlet Temp"]; s.Kind != "temperature" || s.Reading == nil || *s.Reading != 31.5 || s.Units != "°C" || s.State != "ok" {
		t.Errorf("temperature: %+v", s)
	}
	if s := byName["Fan 1"]; s.Kind != "fan" || s.State != "failed" {
		t.Errorf("fan: %+v", s)
	}
	if r.Details.Unavailable != nil {
		t.Errorf("nothing should be missing: %v", r.Details.Unavailable)
	}
}

func TestSNMPInventory(t *testing.T) {
	drv, ctx := openNMS(t)
	inv, err := drv.(Inventorier).Inventory(ctx)
	if err != nil {
		t.Fatal(err)
	}
	var chassis, psu *Component
	for i := range inv {
		switch inv[i].Index {
		case "1001":
			chassis = &inv[i]
		case "2001":
			psu = &inv[i]
		}
	}
	if chassis == nil || chassis.Class != "chassis" || chassis.Serial != "FOC1234X0AB" || chassis.Model != "WS-C2960X-48FPD-L" {
		t.Errorf("chassis: %+v", chassis)
	}
	if psu == nil || psu.Class != "psu" || psu.Serial != "LIT2233XYZ" || psu.Parent != "1001" || psu.Name != "PS1" {
		t.Errorf("power supply: %+v", psu)
	}
}

func TestSNMPSLA(t *testing.T) {
	drv, ctx := openNMS(t)
	ps, err := drv.(SLAer).SLA(ctx)
	if err != nil {
		t.Fatal(err)
	}
	by := map[string]Probe{}
	for _, p := range ps {
		by[p.ID] = p
	}
	if p := by["ipsla:10"]; p.Tag != "to-dc2" || p.Type != "echo" || p.Target != "10.2.0.1" || p.FreqSec != 60 || p.State != "ok" || p.RTTms == nil || *p.RTTms != 23 {
		t.Errorf("echo: %+v", p)
	}
	p := by["ipsla:20"]
	if p.Type != "udp-jitter" || p.RTTms == nil || *p.RTTms != 42 || *p.MinMs != 30 || *p.MaxMs != 80 || p.Sent != 100 || p.Received != 98 || *p.LossPct != 2 || *p.MOS != 4.31 || *p.JitterMs != 3 {
		t.Errorf("jitter: %+v", p)
	}
	if p := by["ipsla:30"]; p.State != "timeout" || p.RTTms != nil {
		t.Errorf("a timed-out probe has no RTT: %+v", p)
	}
	if p := by["ping:ops/wan"]; p.Source != "ping-mib" || p.Target != "192.0.2.1" || p.State != "ok" || *p.RTTms != 6 || *p.LossPct != 20 || p.Sent != 5 || p.Received != 4 {
		t.Errorf("ping-mib: %+v", p)
	}
}

// An IOS-XE switch over SNMP: the system's memory from CISCO-PROCESS-MIB (kB, the 64-bit columns) is the device's memory;
// the IOS pools, lsmpi_io always nearly full among them, are listed as pools.
func TestSNMPSystemMemory(t *testing.T) {
	mib := append(nmsMIB(), vGauge(oCpmMemHCUsed+".1", 3792864), vGauge(oCpmMemHCFree+".1", 4140644),
		vStr(oCmpName+".2", "lsmpi_io"), vGauge(oCmpUsed+".2", 6294304), vGauge(oCmpFree+".2", 824))
	sort.Slice(mib, func(i, j int) bool { return oidLess(mib[i].OID, mib[j].OID) }) // the agent walks its MIB in order
	a := &testAgent{mib: mib, comm: "ro-comm-7q2x"}
	drv, err := Open(iosDevice(startAgent(t, a)), Credential{Name: "x", Token: "ro-comm-7q2x"})
	if err != nil {
		t.Fatal(err)
	}
	defer drv.Close(context.Background())
	r, err := drv.(Resourcer).Resources(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(r.Memory) != 3 || r.Memory[0].Name != "System memory" || r.Memory[0].Pool || r.Memory[0].Total != (3792864+4140644)*1024 {
		t.Fatalf("memory %+v", r.Memory)
	}
	if v, _ := MemoryPercent(r.Memory); v < 47.5 || v > 48.5 {
		t.Errorf("device memory %.1f%%, want 48%%", v)
	}
}

// a Catalyst answers nothing in ENTITY-SENSOR-MIB and keeps its transceiver's light in CISCO-ENTITY-SENSOR-MIB
func TestSNMPCiscoEntitySensorOptics(t *testing.T) {
	m := iosMIB()
	m = append(m,
		vInt(oEntClass+".1063", 8), vStr(oEntName+".1063", "GigabitEthernet1/0/49 Module Temperature Sensor"),
		vInt(oEntClass+".1066", 8), vStr(oEntName+".1066", "GigabitEthernet1/0/49 Transmit Power Sensor"),
		vInt(oEntClass+".1067", 8), vStr(oEntName+".1067", "GigabitEthernet1/0/49 Receive Power Sensor"),
		vInt(oCSensType+".1063", 8), vInt(oCSensScale+".1063", 9), vInt(oCSensPrec+".1063", 1), vInt(oCSensValue+".1063", 377), vInt(oCSensOper+".1063", 1),
		vInt(oCSensType+".1066", 14), vInt(oCSensScale+".1066", 9), vInt(oCSensPrec+".1066", 1), vInt(oCSensValue+".1066", -22), vInt(oCSensOper+".1066", 1),
		vInt(oCSensType+".1067", 14), vInt(oCSensScale+".1067", 9), vInt(oCSensPrec+".1067", 1), vInt(oCSensValue+".1067", -20), vInt(oCSensOper+".1067", 1),
	)
	sort.Slice(m, func(i, j int) bool { return oidLess(m[i].OID, m[j].OID) })
	a := &testAgent{mib: m, comm: "ro-comm-7q2x"}
	drv, err := Open(iosDevice(startAgent(t, a)), Credential{Name: "x", Token: "ro-comm-7q2x"})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { drv.Close(context.Background()) })
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	t.Cleanup(cancel)
	r, err := drv.(Resourcer).Resources(ctx)
	if err != nil {
		t.Fatal(err)
	}
	by := map[string]Sensor{}
	for _, s := range r.Sensors {
		by[s.Name] = s
	}
	for name, want := range map[string]float64{"GigabitEthernet1/0/49 Rx power": -2, "GigabitEthernet1/0/49 Tx power": -2.2, "GigabitEthernet1/0/49 temperature": 37.7} {
		if s := by[name]; s.Kind != "optic" || s.Reading == nil || *s.Reading != want {
			t.Errorf("%s: %+v (all: %+v)", name, s, r.Sensors)
		}
	}
}
