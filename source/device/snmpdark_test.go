package device

import "testing"

// A transceiver with its laser off (-40 dBm both ways, 0 mA) is not judged; one that only receives nothing still is.
func TestDarkTransceiversHaveNoVerdict(t *testing.T) {
	f := func(v float64) *float64 { return &v }
	s := func(name string, v float64) Sensor {
		return Sensor{Name: name, Kind: "optic", Reading: f(v), State: "critical"}
	}
	const off, deaf = "subslot 0/0 transceiver 4", "subslot 0/0 transceiver 5"
	got := muteDarkTransceivers([]Sensor{
		s(off+" Rx power", -40), s(off+" Tx power", -40), s(off+" Tx bias", 0), s(off+" voltage", 0),
		s(deaf+" Rx power", -40), s(deaf+" Tx power", -2), s(deaf+" Tx bias", 6),
		s("Te1/1/1 lane 2 Rx power", -40.04), s("Te1/1/1 lane 2 Tx power", -40.04),
		s("Te1/1/2 Rx power", -40), s("Te1/1/2 Tx power", -40), s("Te1/1/2 Tx bias", 6),
	})
	muted := map[string]bool{off + " Rx power": true, off + " Tx power": true, off + " Tx bias": true, "Te1/1/1 lane 2 Rx power": true, "Te1/1/1 lane 2 Tx power": true}
	for _, x := range got {
		if (x.State == "unavailable") != muted[x.Name] {
			t.Errorf("%s: %s", x.Name, x.State)
		}
	}
}
