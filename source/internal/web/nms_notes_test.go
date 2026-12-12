package web

import (
	"encoding/json"
	"strings"
	"testing"

	"indir/device"
	"indir/internal/core"
)

// the notes of a device are set, replaced and cleared by a change; other changes leave them; too long a text is refused
func TestInvChangeNotes(t *testing.T) {
	dc := &core.DaemonConfig{}
	dc.Settings.Devices = []device.Device{{Name: "sw1", Platform: "linux", Address: "sw1"}}
	do := func(set string) error {
		_, _, err := ApplyInvChange(dc, InvChange{Op: "change", Name: "sw1", Set: json.RawMessage(set)})
		return err
	}
	if err := do(`{"notes":"Rack 4\nline \"two\" ü"}`); err != nil || dc.Settings.Devices[0].Notes != "Rack 4\nline \"two\" ü" {
		t.Fatalf("set: %v %q", err, dc.Settings.Devices[0].Notes)
	}
	if err := do(`{"tags":["a"]}`); err != nil || dc.Settings.Devices[0].Notes == "" {
		t.Errorf("another change dropped the notes: %v %q", err, dc.Settings.Devices[0].Notes)
	}
	big, _ := json.Marshal(map[string]string{"notes": strings.Repeat("x", device.MaxNotes+1)})
	if err := do(string(big)); err == nil || dc.Settings.Devices[0].Notes == "" {
		t.Errorf("too long: %v", err)
	}
	if err := do(`{"notes":""}`); err != nil || dc.Settings.Devices[0].Notes != "" {
		t.Errorf("clear: %v %q", err, dc.Settings.Devices[0].Notes)
	}
}
