package nms

import "testing"

// A device that moved from node a to node b: the chart keeps a's buckets before the move and b's after; a stretch both kept
// (the copy) counts once, as the newest node has it.
func TestDashKeepsHistoryAcrossNodes(t *testing.T) {
	a := dashPart{Device: "sw", At: 100, HistT: []int64{0, 300, 600}, HistIn: []float64{1, 2, 3}, HistOut: []float64{4, 5, 6}}
	b := dashPart{Device: "sw", At: 200, HistT: []int64{600, 900}, HistIn: []float64{30, 40}, HistOut: []float64{60, 70}}
	other := dashPart{Device: "fw", At: 150, HistT: []int64{0}, HistIn: []float64{9}, HistOut: []float64{9}}
	got := withHistory(b, []dashPart{a, b, other})
	wantT, wantIn := []int64{0, 300, 600, 900}, []float64{1, 2, 30, 40}
	if len(got.HistT) != len(wantT) {
		t.Fatalf("buckets %v", got.HistT)
	}
	for i := range wantT {
		if got.HistT[i] != wantT[i] || got.HistIn[i] != wantIn[i] {
			t.Fatalf("bucket %d: %d %v, want %d %v", i, got.HistT[i], got.HistIn[i], wantT[i], wantIn[i])
		}
	}
	if got.At != 200 || got.HistOut[3] != 70 {
		t.Fatalf("not the newest part's figures: %+v", got)
	}
}
