package web

import (
	"encoding/json"
	"fmt"
	"testing"

	"indir/internal/nms"
)

// A page that says which list it has is sent the rows that changed; when the devices are others, or the list is not known, all of it.
func TestDeviceListSendsWhatChanged(t *testing.T) {
	var tk devTokens
	rows := func(at ...int64) []nms.DeviceRow {
		var out []nms.DeviceRow
		for i, a := range at {
			out = append(out, nms.DeviceRow{Name: fmt.Sprint("sw", i), Snap: &nms.Snapshot{At: a}})
		}
		return out
	}
	ask := func(l []nms.DeviceRow, have string) map[string]any {
		out := map[string]any{}
		if err := tk.devicesAnswer(out, l, have); err != nil {
			t.Fatal(err)
		}
		return out
	}
	first := ask(rows(1, 2, 3), "")
	if first["devices"] == nil || first["changed"] != nil {
		t.Fatal("the first answer has every row")
	}
	tok := first["tok"].(string)
	d := ask(rows(1, 9, 3), tok)
	ch := d["changed"].([]json.RawMessage)
	var r nms.DeviceRow
	if d["devices"] != nil || d["base"] != tok || len(ch) != 1 || json.Unmarshal(ch[0], &r) != nil || r.Name != "sw1" || r.Snap.At != 9 || d["tok"] == tok {
		t.Fatalf("%v %s", d, ch)
	}
	if d = ask(rows(1, 2, 3), tok); len(d["changed"].([]json.RawMessage)) != 0 || d["tok"] != tok {
		t.Fatal("nothing changed:", d)
	}
	for what, l := range map[string][]nms.DeviceRow{"one more": rows(1, 2, 3, 4), "one less": rows(1, 2)} {
		if ask(l, tok)["devices"] == nil {
			t.Error(what, "is not sent whole")
		}
	}
	if ask(rows(1, 2, 3), "elsewhere")["devices"] == nil {
		t.Error("an unknown list is not sent whole")
	}
	// a list in use is not forgotten, others are
	for i := int64(10); i < 10+3*devTokensKept; i++ {
		ask(rows(i, i, i), "")
		ask(rows(1, 2, 3), tok)
	}
	if tk.get(tok) == nil || len(tk.m) != devTokensKept || len(tk.order) != devTokensKept {
		t.Fatal(len(tk.m), len(tk.order))
	}
}
