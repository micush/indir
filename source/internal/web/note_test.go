package web

import (
	"strings"
	"testing"
	"time"
)

func TestNoteLimits(t *testing.T) {
	now := time.Now()
	if !noteAllowed("limits-a", now) || noteAllowed("limits-a", now.Add(time.Minute)) || !noteAllowed("limits-a", now.Add(noteRepeat+time.Second)) {
		t.Error("the same note is written once in ten minutes")
	}
	later, n := now.Add(time.Hour), 0
	for i := 0; i < 3*notePerMinute; i++ {
		if noteAllowed("limits-"+strings.Repeat("x", i+1), later) {
			n++
		}
	}
	if n != notePerMinute {
		t.Errorf("%d in one minute", n)
	}
	if got := noteText("a\nlevel=ERROR\x00 b\t"+strings.Repeat("é", 40), 20); strings.ContainsAny(got, "\n\x00\t") || len([]rune(got)) != 21 || !strings.HasPrefix(got, "a level=ERROR b ") {
		t.Errorf("%q", got)
	}
}
