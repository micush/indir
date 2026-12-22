package nms

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"indir/internal/cluster"
)

func viewPeers(names ...string) []cluster.ClusterPeer {
	var out []cluster.ClusterPeer
	for _, n := range names {
		out = append(out, cluster.ClusterPeer{Addr: n})
	}
	return out
}

// Only a node there is nothing to show of is waited for; what is old is shown and asked for behind the page, and a node that has just
// failed to answer is not waited for again.
func TestViewPlan(t *testing.T) {
	now := time.Now()
	s := &Service{pv: map[string]peerView{
		"fresh":  {at: now.Add(-5 * time.Second)},
		"old":    {at: now.Add(-40 * time.Second)},
		"gone":   {at: now.Add(-10 * time.Minute)},
		"failed": {at: now.Add(-10 * time.Minute), failed: now.Add(-10 * time.Second)},
		"never":  {failed: now.Add(-10 * time.Second)},
		"again":  {failed: now.Add(-2 * time.Minute)},
	}}
	for _, c := range []struct {
		peer         string
		wait, behind bool
	}{{"fresh", false, false}, {"old", false, true}, {"gone", true, false}, {"failed", false, true}, {"never", false, true}, {"again", true, false}, {"new", true, false}} {
		ask, behind := s.viewPlan(viewPeers(c.peer), now)
		if (len(ask) == 1) != c.wait || behind != c.behind {
			t.Errorf("%s: waited for %v, behind %v", c.peer, len(ask) == 1, behind)
		}
	}
}

// Something that asks every five minutes finds the nodes' answers fresh: they are asked slowly for a quarter of an hour.
func TestViewDue(t *testing.T) {
	for _, c := range []struct {
		idle, last time.Duration
		want       bool
	}{{time.Minute, viewEvery, true}, {5 * time.Minute, viewEvery, false}, {5 * time.Minute, viewSlow, true}, {14 * time.Minute, viewSlow, true}, {16 * time.Minute, time.Hour, false}} {
		if got := viewDue(c.idle, c.last); got != c.want {
			t.Errorf("idle %s, asked %s ago: %v", c.idle, c.last, got)
		}
	}
	if viewSlow+liveTimeout+viewEvery > viewExpire {
		t.Error("asked too slowly: what is kept would be too old to show")
	}
}

// Pages that ask for the same node at once share one question, and a page that is closed does not take the answer away from the others.
func TestRefreshPeerSharesOneQuestion(t *testing.T) {
	calls, start, let := make(chan int, 10), make(chan bool), make(chan bool)
	s := &Service{askFn: func(ctx context.Context, p cluster.ClusterPeer) (queryReply, error) {
		calls <- 1
		close(start)
		<-let
		if ctx.Err() != nil {
			return queryReply{}, ctx.Err()
		}
		return queryReply{Snaps: []*Snapshot{{Device: "sw1"}}}, nil
	}}
	p := viewPeers("share-n2")[0]
	ctx, cancel := context.WithCancel(context.Background())
	first, second := make(chan bool), make(chan bool)
	go func() { s.refreshPeer(ctx, p); close(first) }()
	<-start
	go func() { s.refreshPeer(context.Background(), p); close(second) }()
	cancel() // the first page is closed
	time.Sleep(20 * time.Millisecond)
	close(let)
	<-first
	<-second
	if len(calls) != 1 {
		t.Fatalf("asked %d times", len(calls))
	}
	if v := s.pv[p.Addr]; len(v.snaps) != 1 || !v.failed.IsZero() {
		t.Fatalf("%+v", v)
	}
	// a failure keeps what the node last said, and is noted
	s.askFn = func(context.Context, cluster.ClusterPeer) (queryReply, error) { return queryReply{}, errors.New("no") }
	s.refreshPeer(context.Background(), p)
	if v := s.pv[p.Addr]; len(v.snaps) != 1 || v.failed.IsZero() || v.at.IsZero() {
		t.Fatalf("after a failure: %+v", v)
	}
}

// The short form is kept when a snapshot is saved: the list and the time of a copy need no file read.
func TestLightKeptAtSave(t *testing.T) {
	st, err := NewStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	sn := perfSnap(4, 1000)
	if err := st.SaveSnapshot(sn); err != nil {
		t.Fatal(err)
	}
	p := filepath.Join(st.dir, "snap", "sw1.json")
	fi, _ := os.Stat(p)
	// the file is spoiled without its size or time changing: whoever read it would find nothing
	if err := os.WriteFile(p, make([]byte, fi.Size()), 0o640); err != nil {
		t.Fatal(err)
	}
	os.Chtimes(p, fi.ModTime(), fi.ModTime())
	l := st.LightSnapshots()
	if len(l) != 1 || l[0].At != 1000 || l[0].Ports != nil || !l[0].Light || st.SnapshotAt("sw1") != 1000 {
		t.Fatalf("the file was read: %+v, at %d", l, st.SnapshotAt("sw1"))
	}
	if sn.Ports == nil {
		t.Fatal("the snapshot itself lost its interfaces")
	}
	// a file that something else wrote is read, and one that is gone leaves the list
	st2, _ := NewStore(st.dir)
	st2.SaveSnapshot(perfSnap(2, 2000))
	if l = st.LightSnapshots(); len(l) != 1 || l[0].At != 2000 || st.SnapshotAt("sw1") != 2000 {
		t.Fatalf("%+v", l)
	}
	os.Remove(p)
	if l = st.LightSnapshots(); len(l) != 0 || len(st.light) != 0 || st.SnapshotAt("sw1") != 0 {
		t.Fatal(l, len(st.light))
	}
}
