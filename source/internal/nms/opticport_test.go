package nms

import (
	"testing"
	"time"

	"indir/device"
)

// A router's "subslot 0/0 transceiver 4" is the interface numbered 0/0/4: a port that is down does not alert.
func TestOpticOfASubslotFollowsItsInterface(t *testing.T) {
	up, down := true, false
	v := -40.0
	sensor := func(name string) device.Sensor {
		return device.Sensor{Name: name, Kind: "optic", Reading: &v, State: "critical", Units: "dBm"}
	}
	s := &Service{devs: map[string]*devState{}, owner: map[string]string{"r": "n1"}, selfID: "n1"}
	s.devs["r"] = &devState{last: &Snapshot{Device: "r", Status: "ok", At: time.Now().Unix(),
		Ports: []device.Port{
			{Interface: device.Interface{Name: "TenGigabitEthernet0/0/4", AdminUp: &up, OperUp: &down}},
			{Interface: device.Interface{Name: "Te0/0/5", AdminUp: &up, OperUp: &up}},
			{Interface: device.Interface{Name: "Te0/0/14", AdminUp: &down, OperUp: &down}},
		},
		Resources: &device.Resources{Sensors: []device.Sensor{
			sensor("subslot 0/0 transceiver 4 Rx power"), sensor("subslot 0/0 transceiver 4 Tx bias"),
			sensor("subslot 0/0 transceiver 5 Rx power"), sensor("subslot 0/1 transceiver 4 Rx power"),
		}}}}
	got := map[string]bool{}
	for _, a := range s.AlertStates() {
		if a.Rule == "device_optic" {
			got[a.Subject] = a.Bad
		}
	}
	if len(got) != 2 || !got["r subslot 0/0 transceiver 5 Rx power"] || !got["r subslot 0/1 transceiver 4 Rx power"] {
		t.Errorf("reported: %v", got)
	}
}
