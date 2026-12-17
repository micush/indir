package device

import (
	"context"
	"sort"
	"strconv"
	"testing"
	"time"
)

// ciscoOptic is one row of CISCO-ENTITY-SENSOR-MIB: the entity's name, its SensorDataType, scale and value, all to one decimal.
type ciscoOptic struct {
	name              string
	typ, scale, value int64
}

func ciscoOptics(t *testing.T, rows []ciscoOptic) map[string]Sensor {
	t.Helper()
	m := iosMIB()
	for n, r := range rows {
		k := "." + strconv.Itoa(1224+n)
		m = append(m, vInt(oEntClass+k, 8), vStr(oEntName+k, r.name), vInt(oCSensType+k, r.typ), vInt(oCSensScale+k, r.scale),
			vInt(oCSensPrec+k, 1), vInt(oCSensValue+k, r.value), vInt(oCSensOper+k, 1))
	}
	sort.Slice(m, func(i, j int) bool { return oidLess(m[i].OID, m[j].OID) })
	drv, err := Open(iosDevice(startAgent(t, &testAgent{mib: m, comm: "ro-comm-7q2x"})), Credential{Name: "x", Token: "ro-comm-7q2x"})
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
	return by
}

// A Catalyst 9500 with an SFP in a QSFP adapter publishes the port's own light and also four lanes that do not exist, all at -40 dBm.
func TestSNMPCiscoOpticInQSA(t *testing.T) {
	rows := []ciscoOptic{
		{"Hu1/0/1 Module Temperature Sensor", 8, 9, 321},
		{"Hu1/0/1 Supply Voltage Sensor", 4, 9, 32},
		{"Hu1/0/1 Bias Current Sensor", 5, 8, 88},
		{"Hu1/0/1 Transmit Power Sensor", 14, 9, -25},
		{"Hu1/0/1 Receive Power Sensor", 14, 9, -26},
	}
	for _, d := range []string{"Tx", "Rx"} {
		for l := 1; l <= 4; l++ {
			rows = append(rows, ciscoOptic{"Hu1/0/1 " + d + " Lane " + strconv.Itoa(l) + " Power Sensor", 14, 9, -400})
		}
	}
	by := ciscoOptics(t, rows)
	for name, want := range map[string]struct {
		v     float64
		units string
	}{"Hu1/0/1 temperature": {32.1, "°C"}, "Hu1/0/1 voltage": {3.2, "V"}, "Hu1/0/1 Tx bias": {8.8, "mA"}, "Hu1/0/1 Tx power": {-2.5, "dBm"}, "Hu1/0/1 Rx power": {-2.6, "dBm"}} {
		if s := by[name]; s.Kind != "optic" || s.Reading == nil || *s.Reading != want.v || s.Units != want.units {
			t.Errorf("%s: %+v", name, s)
		}
	}
	if len(by) != 5 {
		t.Errorf("the lanes that are not there are still listed: %d sensors: %v", len(by), by)
	}
}

// Lanes that carry light, or a dark lane beside lit ones, are real and stay.
func TestSNMPCiscoOpticRealLanes(t *testing.T) {
	by := ciscoOptics(t, []ciscoOptic{
		{"Hu1/0/2 Receive Power Sensor", 14, 9, -20},
		{"Hu1/0/2 Rx Lane 1 Power Sensor", 14, 9, -21},
		{"Hu1/0/2 Rx Lane 2 Power Sensor", 14, 9, -400},
		{"Hu1/0/3 Tx Lane 1 Power Sensor", 14, 9, -400},
		{"Hu1/0/3 Tx Lane 2 Power Sensor", 14, 9, -400},
	})
	for _, n := range []string{"Hu1/0/2 Rx power", "Hu1/0/2 lane 1 Rx power", "Hu1/0/2 lane 2 Rx power", "Hu1/0/3 lane 1 Tx power", "Hu1/0/3 lane 2 Tx power"} {
		if _, ok := by[n]; !ok {
			t.Errorf("%s is gone: %v", n, by)
		}
	}
}
