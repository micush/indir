package nms

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// The device page is told how far back the samples go: the oldest that any node keeps, whichever kind of file it is in.
func TestFirstSample(t *testing.T) {
	st, err := NewStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if got := st.First("sw1"); got != 0 {
		t.Errorf("nothing kept: %d", got)
	}
	d := time.Date(2026, 12, 20, 6, 30, 0, 0, time.UTC).Unix()
	for _, x := range []int64{d, d + 60, d + 86400} {
		if err := st.Append("sw1", Sample{T: x}); err != nil {
			t.Fatal(err)
		}
	}
	if got := st.First("sw1"); got != d {
		t.Errorf("first %d, want %d", got, d)
	}
	dir := filepath.Join(st.dir, "series", "sw1")
	if err := writeHour(filepath.Join(dir, "2026-10-01"+hourExt), []Sample{{T: 1790812800}, {T: 1790816400}}); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "2026-09-01.jsonl"), []byte("not a sample"), 0o600); err != nil {
		t.Fatal(err)
	}
	if got := st.First("sw1"); got != 1790812800 {
		t.Errorf("an hour file before it, and a broken one: %d", got)
	}
}

func TestDeviceSaysHowFarBack(t *testing.T) {
	s, err := NewService(nil, nil, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	s.invFn = nil
	sn := &Snapshot{Device: "sw1", At: 9, Status: "ok"}
	s.fanFn = func(context.Context, queryMsg, time.Duration) ([]queryReply, []NodeError) {
		return []queryReply{{Snap: sn, First: 500}, {First: 200}, {}}, nil
	}
	got, _, _, _ := s.DeviceFor(context.Background(), "sw1", true)
	if got == nil || got.First != 200 || sn.First != 0 {
		t.Errorf("first %+v, and the snapshot kept is not changed (%d)", got, sn.First)
	}
}
