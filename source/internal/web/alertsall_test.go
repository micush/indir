package web

import (
	"encoding/json"
	"testing"
)

// A node on an older version sends its closed alerts whatever it is asked: they are left out here.
func TestClosedAlertsOfAnOlderNodeAreLeftOut(t *testing.T) {
	var l alertList
	if err := json.Unmarshal([]byte(`{"node":"n2","now":5,"alerts":[{"id":"a","opened":1},{"id":"b","opened":1,"closed":4},{"id":"c","opened":2,"closed":0}],"silences":[]}`), &l); err != nil {
		t.Fatal(err)
	}
	l.openOnly()
	if len(l.Alerts) != 2 || string(l.Alerts[0]) != `{"id":"a","opened":1}` || string(l.Alerts[1]) != `{"id":"c","opened":2,"closed":0}` {
		t.Fatalf("%s", l.Alerts)
	}
}
