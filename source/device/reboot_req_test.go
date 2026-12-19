package device

import (
	"regexp"
	"testing"
)

// Every request RebootRaw builds is one the restart matchers accept, so it is sent as a restart and not refused as a change.
func TestRebootRawIsARestart(t *testing.T) {
	for _, p := range []string{"iosxe", "fortios", "bigip", "panos", "panorama", "eos", "nxos", "linux", "windows"} {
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
		case "linux", "windows":
			re := map[string]*regexp.Regexp{"linux": linuxRebootRE, "windows": winRebootRE}[p]
			if len(r.Lines) != 1 || !re.MatchString(r.Lines[0]) || r.Method != "" || r.Path != "" || r.Body != "" {
				t.Errorf("%s: %+v is not a restart", p, r)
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
	for _, p := range []string{"ios", "junos", "meraki", ""} {
		if _, ok := RebootRaw(nil, p); ok || CanReboot(p) {
			t.Errorf("%s: no restart is built", p)
		}
	}
}

// With the guards on, the one restart line of a Linux or Windows host still gets through its deny list; a longer script that
// restarts, or any other line the list holds back, does not.
func TestRestartLineGetsPastTheDenyList(t *testing.T) {
	defer SetGuards(GuardsOn())
	SetGuards(true)
	for _, c := range []struct {
		re, deny *regexp.Regexp
		lines    []string
		ok       bool
	}{
		{linuxRebootRE, linuxRawDeny, []string{"reboot"}, true},
		{linuxRebootRE, linuxRawDeny, []string{" sudo  reboot "}, true},
		{linuxRebootRE, linuxRawDeny, []string{"reboot", "ls"}, false},
		{linuxRebootRE, linuxRawDeny, []string{"poweroff"}, false},
		{linuxRebootRE, linuxRawDeny, []string{"reboot; poweroff"}, false},
		{winRebootRE, winRawDeny, []string{"Restart-Computer -Force"}, true},
		{winRebootRE, winRawDeny, []string{"restart-computer"}, true},
		{winRebootRE, winRawDeny, []string{"Restart-Computer -Force", "Get-Date"}, false},
		{winRebootRE, winRawDeny, []string{"Stop-Computer -Force"}, false},
	} {
		_, err := checkLines(Raw{Lines: c.lines}, restartDeny(c.re, c.deny, c.lines))
		if (err == nil) != c.ok {
			t.Errorf("%v: err %v, want ok=%v", c.lines, err, c.ok)
		}
	}
}
