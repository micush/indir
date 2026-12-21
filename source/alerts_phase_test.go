package main

import (
	"sync"
	"testing"
	"time"

	"indir/internal/core"
)

// A list asked for while a round of checks holds the lock waits for it, and the round says what it was doing; once it is over
// nothing is left behind.
func TestAlertListWaitsForARoundAndThePhaseIsCleared(t *testing.T) {
	e := NewAlertEngine(t.TempDir(), "node1", func() *core.AlertsConfig { return &core.AlertsConfig{} })
	e.sample = func(time.Time) []alertSample { return nil }
	e.mu.Lock()
	e.phase.Store("saving")
	var wg sync.WaitGroup
	wg.Add(1)
	got := make(chan AlertView, 1)
	go func() { defer wg.Done(); got <- e.View() }()
	time.Sleep(50 * time.Millisecond)
	select {
	case <-got:
		t.Fatal("the list did not wait for the lock")
	default:
	}
	e.mu.Unlock()
	wg.Wait()
	if v := <-got; v.Node != "node1" {
		t.Fatalf("view: %+v", v)
	}
	e.Tick()
	if p, _ := e.phase.Load().(string); p != "" {
		t.Fatalf("phase after a round = %q", p)
	}
}
