package nms

import "testing"

// A part is fine, or its slot empty, however the device spells it; anything else raises the alert.
func TestPartStates(t *testing.T) {
	for _, s := range []string{"Norm", "Normal", "OK", "ok", "NotExist", "Not Present", "not-present", "not present", "Good", "", "Absent"} {
		if !partOK(s) {
			t.Errorf("%q read as failed", s)
		}
	}
	for _, s := range []string{"Fail", "Faulty", "Critical", "Warning", "Shutdown", "failed", "Bad", "NotFunctioning"} {
		if partOK(s) {
			t.Errorf("%q read as fine", s)
		}
	}
}
