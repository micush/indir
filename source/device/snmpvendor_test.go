package device

import "testing"

func vendorRes(t *testing.T, sysOID string, extra ...snmpVar) Resources {
	t.Helper()
	m := append([]snmpVar{
		vStr("1.3.6.1.2.1.1.1.0", "test"), vStr("1.3.6.1.2.1.1.5.0", "dev1"), vOID(oSysObjectID, sysOID),
		vStr(oIfDescr+".1", "e0"), vInt(oIfType+".1", 6), vInt(oIfAdmin+".1", 1), vInt(oIfOper+".1", 1), vStr(oIfName+".1", "e0"),
	}, extra...)
	drv, ctx := openMIB(t, m)
	r, err := drv.(Resourcer).Resources(ctx)
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func sensorsByName(r Resources) map[string]Sensor {
	m := map[string]Sensor{}
	for _, s := range r.Sensors {
		m[s.Name] = s
	}
	return m
}

func TestVendorJuniper(t *testing.T) {
	r := vendorRes(t, "1.3.6.1.4.1.2636.1.1.1.2.21",
		vStr(oJnxDescr+".7.1.0.0", "Routing Engine 0"), vInt(oJnxState+".7.1.0.0", 2), vGauge(oJnxCPU+".7.1.0.0", 14), vGauge(oJnxBuffer+".7.1.0.0", 61), vInt(oJnxTemp+".7.1.0.0", 42),
		vStr(oJnxDescr+".7.2.0.0", "Routing Engine 1"), vInt(oJnxState+".7.2.0.0", 7), vGauge(oJnxCPU+".7.2.0.0", 3), vGauge(oJnxBuffer+".7.2.0.0", 20),
		vStr(oJnxDescr+".2.1.0.0", "PEM 0"), vInt(oJnxState+".2.1.0.0", 2),
		vStr(oJnxDescr+".2.2.0.0", "PEM 1"), vInt(oJnxState+".2.2.0.0", 6),
		vStr(oJnxDescr+".4.1.0.0", "Top Fan Tray"), vInt(oJnxState+".4.1.0.0", 5))
	if r.CPU == nil || r.CPU.Now != 14 {
		t.Errorf("cpu (the busiest routing engine): %+v", r.CPU)
	}
	if len(r.Memory) != 1 || r.Memory[0].UsedPercent != 61 {
		t.Errorf("memory: %+v", r.Memory)
	}
	s := sensorsByName(r)
	if s["PEM 0"].Kind != "psu" || s["PEM 0"].State != "ok" || s["PEM 1"].State != "failed" || s["Top Fan Tray"].Kind != "fan" || s["Top Fan Tray"].State != "ok" {
		t.Errorf("parts: %+v", r.Sensors)
	}
	if x := s["Routing Engine 0"]; x.Kind != "temperature" || x.Reading == nil || *x.Reading != 42 {
		t.Errorf("temperature: %+v", x)
	}
	if r.Details.Unavailable != nil {
		t.Errorf("unavailable still says: %v", r.Details.Unavailable)
	}
}

func TestVendorFortinet(t *testing.T) {
	r := vendorRes(t, "1.3.6.1.4.1.12356.101.1.80",
		vGauge(oFgCPU, 23), vGauge(oFgMem, 50), vGauge(oFgMemCap, 8*1024*1024), vGauge(oFgDisk, 2048), vGauge(oFgDiskCap, 8192),
		vStr(oFgSensName+".1", "PSU1 Voltage"), vStr(oFgSensVal+".1", "12.1"), vInt(oFgSensAlrm+".1", 0),
		vStr(oFgSensName+".2", "CPU Temperature"), vStr(oFgSensVal+".2", "91"), vInt(oFgSensAlrm+".2", 1))
	if r.CPU == nil || r.CPU.Now != 23 {
		t.Errorf("cpu: %+v", r.CPU)
	}
	if len(r.Memory) != 1 || r.Memory[0].UsedPercent != 50 || r.Memory[0].Total != 8*1024*1024*1024 {
		t.Errorf("memory (capacity is in KB): %+v", r.Memory)
	}
	if len(r.Storage) != 1 || r.Storage[0].UsedPercent != 25 || r.Storage[0].Size != 8192<<20 {
		t.Errorf("disk (MB): %+v", r.Storage)
	}
	s := sensorsByName(r)
	if x := s["CPU Temperature"]; x.State != "critical" || x.Reading == nil || *x.Reading != 91 || x.Kind != "temperature" {
		t.Errorf("alarm: %+v", x)
	}
	if x := s["PSU1 Voltage"]; x.State != "ok" || x.Reading == nil || *x.Reading != 12.1 {
		t.Errorf("sensor: %+v", x)
	}
}

func TestVendorF5(t *testing.T) {
	r := vendorRes(t, "1.3.6.1.4.1.3375.2.1.3.4.43",
		vGauge(oF5CPU, 9), vCtr(oF5MemTot, 16<<30), vCtr(oF5MemUsed, 4<<30),
		vInt(oF5Fan+".1", 1), vInt(oF5Fan+".2", 0), vInt(oF5Psu+".1", 1), vInt(oF5Psu+".2", 2), vInt(oF5Temp+".1", 35))
	if r.CPU == nil || r.CPU.Now != 9 || len(r.Memory) != 1 || r.Memory[0].UsedPercent != 25 {
		t.Errorf("cpu or memory: %+v %+v", r.CPU, r.Memory)
	}
	s := sensorsByName(r)
	if s["fan 1"].State != "ok" || s["fan 2"].State != "failed" || s["power supply 2"].State != "not present" || s["chassis temperature 1"].Reading == nil {
		t.Errorf("chassis: %+v", r.Sensors)
	}
}

func TestVendorCiscoXR(t *testing.T) {
	r := vendorRes(t, "1.3.6.1.4.1.9.1.1234",
		vStr(oCempName+".1.1", "Processor"), vGauge(oCempUsed+".1.1", 100), vGauge(oCempFree+".1.1", 300),
		vStr(oCempName+".2.1", "module 0/1"), vCtr(oCempHCUsed+".2.1", 3<<30), vCtr(oCempHCFree+".2.1", 1<<30),
		vStr(oEntName+".11", "0/PT0-PM0"), vInt(oCefcPower+".11", 2), vStr(oEntName+".12", "0/PT0-PM1"), vInt(oCefcPower+".12", 8),
		vStr(oEntName+".21", "0/FT0"), vInt(oCefcFan+".21", 2), vStr(oEntName+".22", "0/FT1"), vInt(oCefcFan+".22", 4))
	if len(r.Memory) != 2 || r.Memory[0].UsedPercent != 25 || r.Memory[1].UsedPercent != 75 || r.Memory[1].Total != 4<<30 {
		t.Errorf("pools: %+v", r.Memory)
	}
	s := sensorsByName(r)
	if s["0/PT0-PM0"].State != "ok" || s["0/PT0-PM1"].State != "failed" || s["0/FT0"].State != "ok" || s["0/FT1"].State != "warning" {
		t.Errorf("fru: %+v", r.Sensors)
	}
}

// What the standard MIBs already gave is not asked for again, and an unknown maker changes nothing.
func TestVendorLeavesStandardAnswers(t *testing.T) {
	r := vendorRes(t, "1.3.6.1.4.1.99999.1", vGauge(oFgCPU, 77))
	if r.CPU != nil || r.Details.Unavailable["cpu"] == "" {
		t.Errorf("an unknown maker's device got a Fortinet figure: %+v %v", r.CPU, r.Details.Unavailable)
	}
}
