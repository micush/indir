package device

import "testing"

// A router numbers the transceivers of a slot: "subslot 0/0 transceiver 1 Tx Power Sensor".  The number is what tells the
// ports apart; without it every port of the slot had the same sensor names.
func TestSNMPOpticNamesKeepTheTransceiverNumber(t *testing.T) {
	for in, want := range map[string]string{
		"subslot 0/0 transceiver 0 Tx Power Sensor":    "subslot 0/0 transceiver 0 Tx power",
		"subslot 0/0 transceiver 1 Rx Power Sensor":    "subslot 0/0 transceiver 1 Rx power",
		"subslot 0/0 transceiver 1 Temperature Sensor": "subslot 0/0 transceiver 1 temperature",
		"subslot 2/0 transceiver 4 Rx Power":           "subslot 2/0 transceiver 4 Rx power",
	} {
		if got, ok := opticSensorName(in, true); !ok || got != want {
			t.Errorf("%q: %q %v (want %q)", in, got, ok, want)
		}
	}
}
