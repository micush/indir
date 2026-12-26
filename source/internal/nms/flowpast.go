package nms

import (
	"fmt"
	"time"
)

// A FlowDirector keeps the minutes of the last six hours; what is older is there by whole hours only, and an hour that a report covers
// in part is then not in it at all.  A stretch of the past is asked for in whole hours: flowMinutes is how far back the minutes are
// counted on, a little less than FlowDirector's own default.
const flowMinutes = 6*time.Hour - 10*time.Minute

// flowSeriesSpan is the stretch to ask a series for so that from..to is covered: an edge that only hours are left of goes outwards to the
// hour.  What is outside from..to is cut off the answer again (flowSeriesCut).
func flowSeriesSpan(now, from, to int64) (int64, int64) {
	old := now - int64(flowMinutes/time.Second)
	if from < old {
		from = from / 3600 * 3600
	}
	if to < old {
		to = (to + 3599) / 3600 * 3600
	}
	return from, to
}

// flowTopSpan is the stretch to ask totals for: an edge that only hours are left of goes to the nearest hour, so the stretch keeps its
// length as well as it can.  It is never less than an hour then.
func flowTopSpan(now, from, to int64) (int64, int64) {
	old := now - int64(flowMinutes/time.Second)
	f, t := from, to
	if from < old {
		f = (from + 1800) / 3600 * 3600
	}
	if to < old {
		t = (to + 1800) / 3600 * 3600
		if t <= f { // within one hour: that hour
			f = from / 3600 * 3600
			t = f + 3600
		}
	}
	return f, t
}

// flowSeriesCut takes the points outside from..to off a flow_timeseries answer.
func flowSeriesCut(v any, from, to int64) any {
	m, _ := v.(map[string]any)
	if m == nil {
		return v
	}
	step, _ := m["step_sec"].(float64)
	for _, x := range asList(m["series"]) {
		s, _ := x.(map[string]any)
		pts := asList(s["points"])
		if len(pts) == 0 {
			continue
		}
		in := make([]any, 0, len(pts))
		for _, p := range pts {
			pm, _ := p.(map[string]any)
			t, ok := pm["t"].(float64)
			if !ok || int64(t+step) > from && int64(t) < to {
				in = append(in, p)
			}
		}
		s["points"] = in
	}
	return v
}

// flowSeriesArgs puts the stretch to ask flow_timeseries for into args.
func flowSeriesArgs(args map[string]any, from, to int64) map[string]any {
	f, t := flowSeriesSpan(time.Now().Unix(), from, to)
	args["from"], args["to"] = fmt.Sprint(f), fmt.Sprint(t)
	return args
}
