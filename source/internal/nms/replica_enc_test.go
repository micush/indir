package nms

import (
	"context"
	"encoding/json"
	"errors"
	"reflect"
	"testing"

	"indir/device"
)

func encBatch() *replBatch {
	b := &replBatch{From: `n"1`, Samples: map[string][]Sample{}, Snaps: map[string]*Snapshot{}}
	for _, d := range []string{"a", "b", "c"} {
		sn := perfSnap(3, 5000)
		sn.Device = d
		b.Snaps[d] = sn
		for k := 0; k < 9; k++ {
			b.Samples[d] = append(b.Samples[d], perfSample(int64(k), 3))
		}
	}
	for i := 0; i < 1100; i++ {
		b.Events = append(b.Events, Event{T: int64(i), Device: "a", Text: "<&>"})
	}
	return b
}

// What was encoded to measure a message is what is sent, and it reads as the same message encoded the usual way.
func TestPartsAreSentAsMeasured(t *testing.T) {
	for _, max := range []int{4 << 10, 40 << 10, 10 << 20} {
		for i, p := range splitBatch(encBatch(), max) {
			got, err := json.Marshal(p)
			if err != nil {
				t.Fatal(err)
			}
			p.enc = nil
			want, _ := json.Marshal(p)
			var g, w replBatch
			if json.Unmarshal(got, &g) != nil || json.Unmarshal(want, &w) != nil || !reflect.DeepEqual(g, w) {
				t.Fatalf("max %d, message %d differs:\n%.300s\n%.300s", max, i, got, want)
			}
		}
	}
	if b, _ := json.Marshal(splitBatch(&replBatch{From: "n1"}, 100)[0]); string(b) != `{"from":"n1"}` {
		t.Fatalf("empty: %s", b)
	}
}

// What a node did not take, from the first message it refused on, waits for the next flush whole.
func TestFlushKeepsWhatWasNotTaken(t *testing.T) {
	s, err := NewService(nil, nil, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	b := encBatch()
	pad := &Snapshot{Device: "z", Ports: make([]device.Port, 0)}
	b.Snaps["z"] = pad
	s.outbox["n2"] = b
	s.replSend = func(context.Context, string, *replBatch) error { return errors.New("away") }
	s.flushReplicas(context.Background())
	s.wg.Wait()
	q := s.outbox["n2"]
	if q == nil || len(q.Snaps) != 4 || len(q.Samples["a"]) != 9 || len(q.Events) != 1100 || q.enc != nil {
		t.Fatalf("lost: %+v", q)
	}
	var took *replBatch
	s.replSend = func(_ context.Context, _ string, p *replBatch) error { took = p; return nil }
	s.flushReplicas(context.Background())
	s.wg.Wait()
	if took == nil || len(took.Snaps) != 4 || len(s.outbox) != 0 {
		t.Fatal("not handed over the second time")
	}
}

func BenchmarkReplicaMessage(b *testing.B) {
	bt := encBatch()
	b.ReportAllocs()
	for i := 0; i < b.N; i++ {
		for _, p := range splitBatch(bt, replMaxBytes) {
			json.Marshal(p)
		}
	}
}
