package nms

import "testing"

func TestFlowPastSpans(t *testing.T) {
	const h = 3600
	now := int64(500000*h + 1200) // 20 minutes past an hour
	for _, c := range []struct{ from, to, sf, st, tf, tt int64 }{
		{now - h, now, now - h, now, now - h, now}, // the minutes are there
		{now - 10*h - 60, now - 9*h - 60, (500000 - 10) * h, (500000 - 8) * h, (500000 - 10) * h, (500000 - 9) * h},              // an hour of the past
		{now - 24*h, now, (500000 - 24) * h, now, (500000 - 24) * h, now},                                                        // only the start is old
		{now - 10*h - 600, now - 10*h - 60, (500000 - 10) * h, (500000 - 9) * h, (500000 - 10) * h, (500000 - 9) * h},            // a part of an hour
		{(500000 - 30) * h, (500000 - 29) * h, (500000 - 30) * h, (500000 - 29) * h, (500000 - 30) * h, (500000 - 29) * h},       // whole hours stay
		{(500000-30)*h + 2000, (500000-30)*h + 2900, (500000 - 30) * h, (500000 - 29) * h, (500000 - 30) * h, (500000 - 29) * h}, // the second half of an hour
	} {
		if f, to := flowSeriesSpan(now, c.from, c.to); f != c.sf || to != c.st {
			t.Errorf("series %d..%d: %d..%d, want %d..%d", c.from, c.to, f, to, c.sf, c.st)
		}
		if f, to := flowTopSpan(now, c.from, c.to); f != c.tf || to != c.tt {
			t.Errorf("top %d..%d: %d..%d, want %d..%d", c.from, c.to, f, to, c.tf, c.tt)
		}
	}
}

func TestFlowSeriesCut(t *testing.T) {
	pt := func(at float64) any { return map[string]any{"t": at, "bytes": 1.0} }
	v := map[string]any{"step_sec": 60.0, "series": []any{map[string]any{"points": []any{pt(0), pt(60), pt(120), pt(180), pt(240)}}}}
	m := flowSeriesCut(v, 90, 240).(map[string]any)
	if p := m["series"].([]any)[0].(map[string]any)["points"].([]any); len(p) != 3 {
		t.Fatalf("%d points: %v", len(p), p)
	}
}
