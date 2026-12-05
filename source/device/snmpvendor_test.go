package device

import (
	"strings"
	"testing"
)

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

func TestVendorJuniperOptics(t *testing.T) {
	r := vendorRes(t, "1.3.6.1.4.1.2636.1.1.1.2.21",
		vStr(oIfName+".5", "et-0/0/1"), vStr(oIfName+".6", "et-0/0/2"), vStr(oIfName+".7", "et-0/0/3"),
		// 1: good light, 2: receive power below the low alarm limit, 3: an empty cage
		vInt(oJdRx+".5.0", -250), vInt(oJdTx+".5.0", -180), vInt(oJdTemp+".5.0", 38), vInt(oJdRxLoAl+".5.0", -1500), vInt(oJdRxLoWn+".5.0", -1200), vInt(oJdRxHiAl+".5.0", 300),
		vInt(oJdRx+".6.0", -1650), vInt(oJdTx+".6.0", -200), vInt(oJdTemp+".6.0", 41), vInt(oJdRxLoAl+".6.0", -1500), vInt(oJdRxLoWn+".6.0", -1200),
		vInt(oJdRx+".7.0", -4000), vInt(oJdTx+".7.0", -4000), vInt(oJdTemp+".7.0", 0))
	s := sensorsByName(r)
	if x := s["et-0/0/1 Rx power"]; x.Kind != "optic" || x.Units != "dBm" || x.Reading == nil || *x.Reading != -2.5 || x.State != "ok" {
		t.Errorf("good light: %+v", x)
	}
	if x := s["et-0/0/2 Rx power"]; x.State != "critical" || *x.Reading != -16.5 {
		t.Errorf("below the low alarm: %+v", x)
	}
	if s["et-0/0/2 Tx power"].State != "ok" || s["et-0/0/1 temperature"].Units != "°C" {
		t.Errorf("tx, temperature: %+v", r.Sensors)
	}
	for n := range s {
		if strings.HasPrefix(n, "et-0/0/3") {
			t.Errorf("an empty cage listed: %s", n)
		}
	}
}

func TestSensorKindOptic(t *testing.T) {
	for name, want := range map[string]string{
		"TenGigabitEthernet1/0/1 Transceiver Receive Power Sensor": "optic", "Ethernet1/1 DOM Rx Power sensor": "optic", "Gi1/0/49 SFP+ temperature": "optic",
		"Switch 1 - Inlet Temperature Sensor": "temperature", "Switch 1 FAN 1": "fan", "Power Supply 1": "psu"} {
		if got := snmpSensorKind(name, 0, 0); got != want {
			t.Errorf("%s: %s, want %s", name, got, want)
		}
	}
	if snmpSensorKind("anything", 14, 0) != "optic" {
		t.Error("a dBm sensor is a transceiver's")
	}
}

func TestUPSStandardMIB(t *testing.T) {
	r := vendorRes(t, "1.3.6.1.4.1.318.1.3.2.3",
		vInt(oUpsOutSource, 5), vInt(oUpsBattStatus, 3), vInt(oUpsCharge, 62), vInt(oUpsMinutes, 14), vInt(oUpsBattVolt, 272), vInt(oUpsBattTemp, 29),
		vInt(oUpsInVolt+".1", 0), vInt(oUpsInFreq+".1", 0), vInt(oUpsOutVolt+".1", 120), vInt(oUpsOutLoad+".1", 38))
	s := sensorsByName(r)
	if x := s["Power source"]; x.Kind != "ups" || x.State != "critical" || x.Raw["source"] != "on battery" {
		t.Errorf("on battery must be the state to be told of: %+v", x)
	}
	if x := s["Battery charge"]; x.State != "warning" || x.Reading == nil || *x.Reading != 62 || x.Units != "%" {
		t.Errorf("charge (low battery): %+v", x)
	}
	if x := s["Battery runtime left"]; x.Reading == nil || *x.Reading != 14 || x.Units != "min" {
		t.Errorf("runtime: %+v", x)
	}
	if x := s["Battery voltage"]; x.Reading == nil || *x.Reading != 27.2 {
		t.Errorf("voltage is in 0.1 V: %+v", x)
	}
	if x := s["Output load"]; x.Kind != "power" || *x.Reading != 38 || s["Output voltage"].Units != "V" {
		t.Errorf("output: %+v", r.Sensors)
	}
	if r.Details.Unavailable != nil {
		t.Errorf("a UPS has no CPU or memory to call missing: %v", r.Details.Unavailable)
	}
}

func TestUPSAPCOwnMIB(t *testing.T) {
	r := vendorRes(t, "1.3.6.1.4.1.318.1.3.27",
		vInt(oApcOutStatus, 2), vInt(oApcBattStatus, 2), vGauge(oApcCapacity, 100), vTicks(oApcRuntime, 180000), vInt(oApcReplace, 2), vGauge(oApcOutLoad, 21), vGauge(oApcInVolt, 122))
	s := sensorsByName(r)
	if x := s["Power source"]; x.State != "ok" || x.Raw["source"] != "online" {
		t.Errorf("online: %+v", x)
	}
	if x := s["Battery runtime left"]; x.Reading == nil || *x.Reading != 30 {
		t.Errorf("runtime is in 1/100 s (180000 = 30 min): %+v", x)
	}
	if x := s["Battery replacement"]; x.State != "warning" {
		t.Errorf("replace indicator: %+v", x)
	}
	if s["Battery charge"].State != "ok" || *s["Input voltage"].Reading != 122 {
		t.Errorf("%+v", r.Sensors)
	}
	// on battery, by APC's own status
	r = vendorRes(t, "1.3.6.1.4.1.318.1.3.27", vInt(oApcOutStatus, 3), vInt(oApcBattStatus, 2), vGauge(oApcCapacity, 80))
	if x := sensorsByName(r)["Power source"]; x.State != "critical" || x.Raw["source"] != "on battery" {
		t.Errorf("on battery: %+v", x)
	}
}

// A device that is not a UPS gets none of it.
func TestNoUPSOnARouter(t *testing.T) {
	r := vendorRes(t, "1.3.6.1.4.1.9.1.1")
	for _, s := range r.Sensors {
		if s.Kind == "ups" || s.Kind == "battery" {
			t.Errorf("a UPS sensor on a router: %+v", s)
		}
	}
}
