package web

import (
	"encoding/json"
	"testing"

	"indir/device"
	"indir/internal/core"
)

func TestPauseSeveralDevices(t *testing.T) {
	dc := core.NewDaemonConfig()
	dc.Settings.Devices = []device.Device{{Name: "a", Notes: "keep"}, {Name: "b", Disabled: true}, {Name: "c"}}
	apply := func(ch InvChange) (string, error) {
		_, msg, err := ApplyInvChange(dc, ch)
		return msg, err
	}
	state := func() [3]bool {
		d := dc.Settings.Devices
		return [3]bool{d[0].Disabled, d[1].Disabled, d[2].Disabled}
	}
	on, off := json.RawMessage(`{"disabled":true}`), json.RawMessage(`{"disabled":false}`)
	if msg, err := apply(InvChange{Op: "change", Names: []string{"a", "b"}, Set: on}); err != nil || msg != "paused a" {
		t.Fatalf("pause: %q, %v", msg, err)
	}
	if state() != [3]bool{true, true, false} || dc.Settings.Devices[0].Notes != "keep" {
		t.Fatalf("after pause: %v %q", state(), dc.Settings.Devices[0].Notes)
	}
	if msg, err := apply(InvChange{Op: "change", Names: []string{"a", "b", "a"}, Set: off}); err != nil || msg != "resumed a, b" {
		t.Fatalf("resume: %q, %v", msg, err)
	}
	for name, ch := range map[string]InvChange{
		"unknown name":  {Op: "change", Names: []string{"a", "zz"}, Set: on},
		"other field":   {Op: "change", Names: []string{"a"}, Set: json.RawMessage(`{"disabled":true,"address":"x"}`)},
		"not a change":  {Op: "remove", Names: []string{"a"}, Set: on},
		"name too":      {Op: "change", Name: "c", Names: []string{"a"}, Set: on},
		"no names":      {Op: "change", Names: []string{}, Set: on},
		"nothing to do": {Op: "change", Names: []string{"a"}, Set: off},
	} {
		if _, err := apply(ch); err == nil || state() != [3]bool{} {
			t.Errorf("%s: err %v, state %v", name, err, state())
		}
	}
}
