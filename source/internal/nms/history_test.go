package nms

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

// a day of one poll a minute: an interface at a steady 8 kbit/s, CPU 10 then 30 %, one failed poll and a port shut half the day
func histDay(t *testing.T, s *Store, dev string, day time.Time) {
	t.Helper()
	for m := 0; m < 1440; m++ {
		at := day.Add(time.Duration(m) * time.Minute).Unix()
		cpu, port := 10.0, 5.0
		if m%60 >= 30 {
			cpu = 30
		}
		if m >= 720 {
			port = -1
		}
		ok := 2
		if m == 0 {
			ok = 0
		}
		smp := Sample{T: at, Node: "n1", CPU: &cpu, If: IfCounters{"e0": {at * 1000, at * 1000, 0, 0, 0, 0, 0, 0, 1, 1000}},
			Port: map[string]float64{"22": port}, Poll: &PollSample{MS: 100, OK: ok}}
		if err := s.Append(dev, smp); err != nil {
			t.Fatal(err)
		}
	}
}

func TestHourlyHistory(t *testing.T) {
	now := time.Date(2026, 12, 14, 12, 0, 0, 0, time.UTC)
	dir := t.TempDir()
	s, err := NewStore(dir)
	if err != nil {
		t.Fatal(err)
	}
	s.now = func() time.Time { return now }
	old := time.Date(2026, 10, 1, 0, 0, 0, 0, time.UTC)    // past Keep (30), within the history
	ancient := time.Date(2025, 1, 1, 0, 0, 0, 0, time.UTC) // past both
	recent := time.Date(2026, 12, 13, 0, 0, 0, 0, time.UTC)
	for _, d := range []time.Time{ancient, old, recent} {
		histDay(t, s, "sw1", d)
	}
	if err := s.Summarize(); err != nil {
		t.Fatal(err)
	}
	if err := s.Tidy(30, 400, map[string]bool{"sw1": true}); err != nil {
		t.Fatal(err)
	}
	has := func(name string) bool {
		_, err := os.Stat(filepath.Join(dir, "series", "sw1", name))
		return err == nil
	}
	for name, want := range map[string]bool{
		"2025-01-01.hour.gz": false, "2025-01-01.jsonl.gz": false,
		"2026-10-01.hour.gz": true, "2026-10-01.jsonl.gz": false,
		"2026-12-13.hour.gz": true, "2026-12-13.jsonl.gz": true,
	} {
		if has(name) != want {
			t.Errorf("%s there: %v, want %v", name, !want, want)
		}
	}

	// the day of which only the hours are left, asked for alone
	got := s.Samples("sw1", old.Unix(), old.Add(24*time.Hour-time.Second).Unix())
	if len(got) != 24 {
		t.Fatalf("%d samples of the old day, want 24", len(got))
	}
	if *got[1].CPU != 20 || got[1].Port["22"] != 5 || got[13].Port["22"] != -1 {
		t.Errorf("cpu %v port %v/%v", *got[1].CPU, got[1].Port["22"], got[13].Port["22"])
	}
	r := IfSeries(got, "e0", 2*3600+600)
	if v := r.Values["in_bps"][5]; v == nil || *v != 8000 {
		t.Errorf("rate from hour to hour: %v", v)
	}
	st := StatsOfPolls(got)
	if st.Polls != 1440 || st.Failed != 1 || st.MaxMS != 100 || st.AvgMS != 100 {
		t.Errorf("polls %+v", st)
	}
	// summarizing hours again says the same
	again := hourly(got)
	if len(again) != 24 || again[0].Poll.N != 60 || again[0].Poll.Failed != 1 {
		t.Errorf("twice: %d %+v", len(again), again[0].Poll)
	}
	// a long range reads hours, today's samples included; a short one of a recent day reads every poll
	if n := len(s.SamplesGap("sw1", old.Unix(), now.Unix(), 0, false)); n != 48 {
		t.Errorf("%d samples over the long range, want 48", n)
	}
	if n := len(s.Samples("sw1", recent.Unix(), recent.Add(time.Hour-time.Second).Unix())); n != 60 {
		t.Errorf("%d samples of a recent hour, want 60", n)
	}
}
