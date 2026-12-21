package web

import (
	"net/http/httptest"
	"testing"
	"time"

	"indir/internal/core"
)

func TestSlowStepNotesOnlyTheSlowParts(t *testing.T) {
	ctx, tr := core.NewTrace(httptest.NewRequest("GET", "/api/alerts", nil).Context())
	r := httptest.NewRequest("GET", "/api/alerts", nil).WithContext(ctx)
	slowStep(r, time.Now(), "fast")
	if n := len(tr.Steps()); n != 0 {
		t.Fatalf("a fast part was noted: %v", tr.Steps())
	}
	slowStep(r, time.Now().Add(-300*time.Millisecond), "slow")
	st := tr.Steps()
	if len(st) != 1 || st[0].Name != "slow" || st[0].Took < 300 {
		t.Fatalf("steps = %+v", st)
	}
	slowStep(httptest.NewRequest("GET", "/x", nil), time.Now().Add(-time.Second), "no trace") // a request without a trace: nothing happens
}
