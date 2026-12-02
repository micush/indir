package nms

import (
	"testing"
	"time"

	"indir/device"
)

// A switch whose fast poll takes longer than 80% of the interval (an IOS-XE that needs 50 s at 60 s polling) failed every fast
// poll and passed every slow one, so it flapped down and up every other round.  Its limit now follows what it took.
func TestPollLimit(t *testing.T) {
	for _, c := range []struct {
		every  time.Duration
		slow   bool
		lastMS int64
		want   time.Duration
	}{
		{60 * time.Second, false, 0, 48 * time.Second},
		{60 * time.Second, true, 0, 90 * time.Second},
		{10 * time.Second, false, 0, 20 * time.Second},
		{60 * time.Second, false, 5000, 48 * time.Second},     // a quick device keeps the usual limit
		{60 * time.Second, false, 30000, 60 * time.Second},    // 30 s last time: 60 s now
		{60 * time.Second, false, 48000, 90 * time.Second},    // it timed out last time: as long as a slow poll
		{60 * time.Second, false, 300000, 90 * time.Second},   // never more than that
		{300 * time.Second, false, 200000, 240 * time.Second}, // a long interval keeps its 80%
	} {
		if got := pollLimit(c.every, c.slow, c.lastMS, 0); got != c.want {
			t.Errorf("pollLimit(%v, %v, %d, 0) = %v, want %v", c.every, c.slow, c.lastMS, got, c.want)
		}
	}
}

func TestFirstErrorNamesTheReadOnce(t *testing.T) {
	if got := firstError(map[string]string{"resources": "resources: exit status 1"}); got != "resources: exit status 1" {
		t.Errorf("got %q", got)
	}
	if got := firstError(map[string]string{"ports": "context deadline exceeded"}); got != "ports: context deadline exceeded" {
		t.Errorf("got %q", got)
	}
}

// A device with its own poll interval is polled at it; one without, at the cluster's.
func TestDeviceEvery(t *testing.T) {
	if got := deviceEvery(device.Device{Name: "a"}, time.Minute); got != time.Minute {
		t.Errorf("no interval of its own: %v", got)
	}
	if got := deviceEvery(device.Device{Name: "b", PollSec: 300}, time.Minute); got != 5*time.Minute {
		t.Errorf("its own 300 s: %v", got)
	}
}

// A limit that was set is the limit of a fast poll as it stands, longer or shorter than the automatic one.
func TestPollLimitExplicit(t *testing.T) {
	for _, c := range []struct {
		explicit time.Duration
		slow     bool
		want     time.Duration
	}{{120 * time.Second, false, 120 * time.Second}, {15 * time.Second, false, 15 * time.Second}, {15 * time.Second, true, 90 * time.Second}, {200 * time.Second, true, 200 * time.Second}} {
		if got := pollLimit(60*time.Second, c.slow, 0, c.explicit); got != c.want {
			t.Errorf("pollLimit(60s, %v, 0, %v) = %v, want %v", c.slow, c.explicit, got, c.want)
		}
	}
}

// The polls keep their rhythm: a poll that starts a second late is not followed by one an interval and a second later.
func TestNextDueKeepsTheRhythm(t *testing.T) {
	t0 := time.Date(2026, 12, 2, 5, 0, 0, 0, time.UTC)
	due := t0
	for i := 0; i < 200; i++ {
		start := due.Add(time.Duration(i%3) * time.Second) // the poller comes by every 2 s: up to 2 s late
		due = nextDue(due, start, 60*time.Second)
	}
	if want := t0.Add(200 * 60 * time.Second); !due.Equal(want) {
		t.Errorf("after 200 polls the next is due at %v, want %v", due, want)
	}
	if got := nextDue(time.Time{}, t0, 60*time.Second); !got.Equal(t0.Add(60 * time.Second)) {
		t.Errorf("first poll: %v", got)
	}
	if got := nextDue(t0, t0.Add(50*time.Second), 60*time.Second); !got.Equal(t0.Add(110 * time.Second)) {
		t.Errorf("a poll far behind starts the rhythm again from now: %v", got)
	}
}
