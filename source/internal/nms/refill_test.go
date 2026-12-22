package nms

import (
	"bytes"
	"compress/gzip"
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"indir/internal/cluster"
)

const refillToday = int64(1_800_000_000) // 2027-01-15

func refillNode(t *testing.T, id string, devs ...string) *Service {
	t.Helper()
	s, err := NewService(nil, nil, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	now := func() time.Time { return time.Unix(refillToday, 0) }
	s.now, s.Store.now = now, now
	s.selfID, s.owner, s.copyOf = id, map[string]string{}, map[string]string{}
	for _, d := range devs {
		s.owner[d], s.copyOf[d] = "n1", "n2"
	}
	return s
}

func fillDay(t *testing.T, s *Service, dev string, daysAgo int64, node string, from, n int) {
	t.Helper()
	d0 := refillToday - refillToday%86400 - daysAgo*86400
	for i := from; i < from+n; i++ {
		x := perfSample(d0+int64(i)*60, 2)
		x.Node = node
		if err := s.Store.Append(dev, x); err != nil {
			t.Fatal(err)
		}
	}
}

func dayStr(daysAgo int64) string { return day(refillToday - daysAgo*86400) }

func peersOf(l ...*Service) ([]cluster.ClusterPeer, func(context.Context, cluster.ClusterPeer, queryMsg) (queryReply, error)) {
	var ps []cluster.ClusterPeer
	by := map[string]*Service{}
	for i, s := range l {
		a := fmt.Sprint("peer", i)
		ps, by[a] = append(ps, cluster.ClusterPeer{Addr: a}), s
	}
	return ps, func(_ context.Context, p cluster.ClusterPeer, m queryMsg) (queryReply, error) {
		return by[p.Addr].answer(m), nil
	}
}

// A node rebuilt from nothing gets the days its devices have on the other node, whole, and nothing it was not asked to keep; once it has
// them there is nothing left to copy either way.
func TestRebuiltNodeGetsItsHistoryBack(t *testing.T) {
	ctx := context.Background()
	old, nu := refillNode(t, "n1", "sw1", "sw2"), refillNode(t, "n2", "sw1", "sw2")
	for _, d := range []string{"sw1", "sw2"} {
		for ago := int64(0); ago < 4; ago++ {
			fillDay(t, old, d, ago, "n1", 0, 100)
		}
	}
	fillDay(t, old, "other", 1, "n1", 0, 50) // a device the new node does not keep
	if err := old.Store.Summarize(); err != nil {
		t.Fatal(err)
	}
	if err := old.Store.Tidy(90, 400, map[string]bool{"sw1": true}); err != nil { // past days are gzipped by now
		t.Fatal(err)
	}
	// a day past full detail: only its hours are left
	hourOnly := filepath.Join(old.Store.dir, "series", "sw1", dayStr(3))
	os.Remove(hourOnly + ".jsonl.gz")
	fillDay(t, nu, "sw1", 0, "n2", 100, 30) // what the new node polled since

	ps, ask := peersOf(old)
	nu.askDay = ask
	if nu.refillOnce(ctx, ps) {
		t.Fatal("the other node had not counted yet: that is not all")
	}
	if st := nu.CopiesStatus(); len(st.Unasked) != 1 || st.At == 0 {
		t.Fatalf("%+v", st)
	}
	if err := old.Store.updateIndex(ctx); err != nil {
		t.Fatal(err)
	}
	if !nu.refillOnce(ctx, ps) {
		t.Fatalf("not complete: %+v", nu.CopiesStatus())
	}
	if st := nu.CopiesStatus(); st.Missing != 0 || st.Copied != 8 || st.Devices != 2 || st.Problem != "" || st.Running {
		t.Fatalf("%+v", st)
	}
	for ago, want := range map[int64]int{0: 130, 1: 100, 2: 100} {
		from := refillToday - refillToday%86400 - ago*86400
		got := nu.Store.Samples("sw1", from, from+86399)
		if len(got) != want {
			t.Errorf("%d days ago: %d samples, want %d", ago, len(got), want)
		}
		ref := old.Store.Samples("sw1", from, from+86399)
		if ago > 0 && !reflect.DeepEqual(got, ref) {
			t.Errorf("%d days ago differs", ago)
		}
	}
	a, _ := os.ReadFile(hourOnly + hourExt)
	if n, _ := countDay(filepath.Join(nu.Store.dir, "series", "sw1", dayStr(3))); !n.Hour || n.N == 0 || len(a) == 0 {
		t.Errorf("the hours of an old day did not come: %+v", n)
	}
	if modTime(filepath.Join(nu.Store.dir, "series", "sw1", dayStr(1)+hourExt)).IsZero() {
		t.Error("the days that came have no hours")
	}
	if _, err := os.Stat(filepath.Join(nu.Store.dir, "series", "other")); err == nil {
		t.Error("a device it does not keep was copied")
	}
	// today goes on being written after the copy
	fillDay(t, nu, "sw1", 0, "n2", 130, 1)
	if got := nu.Store.Samples("sw1", refillToday-refillToday%86400, refillToday+86400); len(got) != 131 {
		t.Errorf("%d samples of today", len(got))
	}
	// again: nothing to do; and the old node now lacks what the new one polled of today
	if !nu.refillOnce(ctx, ps) || nu.CopiesStatus().Copied != 8 {
		t.Error("copied again:", nu.CopiesStatus())
	}
}

// Two nodes that each missed a part end with the same whole day, whichever begins.
func TestTwoHalvesMakeAWhole(t *testing.T) {
	ctx := context.Background()
	a, b := refillNode(t, "n1", "sw1"), refillNode(t, "n2", "sw1")
	fillDay(t, a, "sw1", 1, "n1", 0, 70)
	fillDay(t, b, "sw1", 1, "n1", 50, 60)
	pa, askA := peersOf(a)
	pb, askB := peersOf(b)
	a.askDay, b.askDay = askB, askA
	a.Store.updateIndex(ctx)
	b.Store.updateIndex(ctx)
	for i := 0; i < 3; i++ {
		a.refillOnce(ctx, pb)
		b.refillOnce(ctx, pa)
	}
	base := filepath.Join("series", "sw1", dayStr(1))
	ca, _ := countDay(filepath.Join(a.Store.dir, base))
	cb, _ := countDay(filepath.Join(b.Store.dir, base))
	if ca.N != 110 || cb.N != 110 {
		t.Fatalf("%+v %+v", ca, cb)
	}
}

func TestWantDays(t *testing.T) {
	type m = map[string]map[string]dayCount
	one := func(day string, n int, h bool) m { return m{"sw": {day: {N: n, Hour: h}}} }
	const y, today = "2027-01-14", "2027-01-15"
	for _, c := range []struct {
		name   string
		mine   m
		theirs []m
		want   int
	}{
		{"missing", m{}, []m{one(y, 100, false)}, 1},
		{"one sample short", one(y, 99, false), []m{one(y, 100, false)}, 1},
		{"as many", one(y, 100, false), []m{one(y, 100, false)}, 0},
		{"more here", one(y, 120, false), []m{one(y, 100, false)}, 0},
		{"two others have it", m{}, []m{one(y, 100, false), one(y, 100, false)}, 0},
		{"one has it whole, one in part", m{}, []m{one(y, 40, false), one(y, 100, false)}, 1},
		{"only the hours here", one(y, 24, true), []m{one(y, 20, false)}, 1},
		{"only hours there", one(y, 5, false), []m{one(y, 24, true)}, 0},
		{"hours missing", m{}, []m{one(y, 24, true)}, 1},
		{"today, a batch behind", one(today, 95, false), []m{one(today, 100, false)}, 0},
		{"today, hours behind", one(today, 30, false), []m{one(today, 400, false)}, 1},
		{"a day to come", m{}, []m{one("2027-01-16", 5, false)}, 0},
	} {
		got := wantDays(c.mine, c.theirs, today)
		if len(got) != c.want {
			t.Errorf("%s: %+v", c.name, got)
		}
	}
	if got := wantDays(m{}, []m{one(y, 40, false), one(y, 100, false)}, today); got[0].from != 1 {
		t.Error("not from the one that has it whole")
	}
}

// What comes from another node is checked: other days, lines cut short and paths are not taken, and a damaged copy changes nothing.
func TestMergeDayRefusesWhatIsNotOfTheDay(t *testing.T) {
	s := refillNode(t, "n2", "sw1").Store
	gz := func(text string) []byte {
		var b bytes.Buffer
		w := gzip.NewWriter(&b)
		w.Write([]byte(text))
		w.Close()
		return b.Bytes()
	}
	d0 := refillToday - refillToday%86400 - 86400
	good := fmt.Sprintf(`{"t":%d,"n":"n1","cpu":5}`, d0+60)
	n, err := s.mergeDay("sw1", dayStr(1), gz(good+"\n"+good+"\n"+fmt.Sprintf(`{"t":%d,"n":"n1"}`, d0+90000)+"\n"+fmt.Sprintf(`{"t":%d,"n":"n1","cpu":`, d0+120)+"\nnonsense\n"), false)
	if err != nil || n != 1 {
		t.Fatal(n, err)
	}
	before, _ := os.ReadFile(filepath.Join(s.dir, "series", "sw1", dayStr(1)+".jsonl.gz"))
	bad := gz(good + "\n" + fmt.Sprintf(`{"t":%d,"n":"n1"}`, d0+180) + "\n")
	if _, err := s.mergeDay("sw1", dayStr(1), bad[:len(bad)-6], false); err == nil {
		t.Fatal("a copy cut short was taken")
	}
	if after, _ := os.ReadFile(filepath.Join(s.dir, "series", "sw1", dayStr(1)+".jsonl.gz")); !bytes.Equal(before, after) {
		t.Fatal("the day was changed")
	}
	for _, x := range [][2]string{{"../x", dayStr(1)}, {"sw1", "../../x"}, {"sw1", ""}, {"", dayStr(1)}} {
		if _, err := s.mergeDay(x[0], x[1], gz(good), false); err == nil {
			t.Error("taken:", x)
		}
		if _, _, err := s.dayBlob(x[0], x[1]); err == nil {
			t.Error("given:", x)
		}
	}
}

// A node that goes away in the middle is not asked for each of its days in vain, and the next look goes on.
func TestRefillGoesOnWhenANodeComesBack(t *testing.T) {
	ctx := context.Background()
	old, nu := refillNode(t, "n1", "sw1"), refillNode(t, "n2", "sw1")
	for ago := int64(1); ago < 9; ago++ {
		fillDay(t, old, "sw1", ago, "n1", 0, 5)
	}
	old.Store.updateIndex(ctx)
	ps, ask := peersOf(old)
	asked, away := 0, true
	nu.askDay = func(c context.Context, p cluster.ClusterPeer, m queryMsg) (queryReply, error) {
		if m.Op == "day" {
			if asked++; away && asked > 2 {
				return queryReply{}, errors.New("away")
			}
		}
		return ask(c, p, m)
	}
	if nu.refillOnce(ctx, ps) || asked != 5 || nu.CopiesStatus().Missing != 6 {
		t.Fatalf("asked %d, %+v", asked, nu.CopiesStatus())
	}
	away = false
	if !nu.refillOnce(ctx, ps) || nu.CopiesStatus().Copied != 8 {
		t.Fatalf("%+v", nu.CopiesStatus())
	}
}

// The counts are kept over a restart, and a day whose file changed is counted again.
func TestDayCountsAreKept(t *testing.T) {
	ctx := context.Background()
	s := refillNode(t, "n1", "sw1")
	fillDay(t, s, "sw1", 1, "n1", 0, 5)
	s.Store.updateIndex(ctx)
	s2, _ := NewStore(s.Store.dir)
	if _, ok := s2.daysOf([]string{"sw1"}); ok {
		t.Fatal("ready before it looked")
	}
	fillDay(t, s, "sw1", 1, "n1", 5, 1)
	s2.updateIndex(ctx)
	if d, ok := s2.daysOf([]string{"sw1"}); !ok || d["sw1"][dayStr(1)].N != 6 {
		t.Fatal(d, ok)
	}
	os.RemoveAll(filepath.Join(s2.dir, "series", "sw1"))
	s2.updateIndex(ctx)
	if d, _ := s2.daysOf([]string{"sw1"}); len(d) != 0 {
		t.Fatal(d)
	}
}
