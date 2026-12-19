package device

import "testing"

// Every request RebootRaw builds is one the restart matchers accept, so it is sent as a restart and not refused as a change.
func TestRebootRawIsARestart(t *testing.T) {
	for _, p := range []string{"iosxe", "fortios", "bigip", "panos", "panorama", "eos", "nxos"} {
		r, ok := RebootRaw(nil, p)
		if !ok || !CanReboot(p) {
			t.Fatalf("%s: no restart", p)
		}
		switch p {
		case "iosxe":
			if !iosxeReboot(r) {
				t.Errorf("%s: %+v is not a restart", p, r)
			}
		case "fortios":
			if !fortiosReboot(r) {
				t.Errorf("%s: %+v is not a restart", p, r)
			}
		case "bigip":
			if !bigipReboot(r) {
				t.Errorf("%s: %+v is not a restart", p, r)
			}
		case "panos", "panorama":
			if r.Method != "reboot" || r.Path != "" || r.Body != "" || len(r.Lines) != 0 || r.Save {
				t.Errorf("%s: %+v", p, r)
			}
		default:
			if _, ok := rebootLine(r.Lines); !ok || r.Method != "" || r.Path != "" || r.Body != "" {
				t.Errorf("%s: %+v is not a restart", p, r)
			}
		}
		if r.Save {
			t.Errorf("%s: a restart must not save the configuration", p)
		}
	}
	a := &aoscx{ver: "v10.10"}
	r, ok := RebootRaw(a, "aoscx")
	if !ok || !aoscxReboot(a.path("/"))(r) {
		t.Errorf("aoscx: %+v", r)
	}
	if _, ok := RebootRaw(nil, "aoscx"); ok {
		t.Error("aoscx without its driver has no root to build the path from")
	}
	for _, p := range []string{"ios", "junos", "meraki", "linux", ""} {
		if _, ok := RebootRaw(nil, p); ok || CanReboot(p) {
			t.Errorf("%s: no restart is built", p)
		}
	}
}
