package nms

import (
	"context"
	"testing"
	"time"
)

func TestRecheckQueuesTheOwnersDevice(t *testing.T) {
	s := &Service{devs: map[string]*devState{"fw1": {nextFast: time.Now().Add(time.Hour), nextSlow: time.Now().Add(time.Hour)}}, owner: map[string]string{"fw1": "n1"}, selfID: "n1"}
	s.fanFn = func(ctx context.Context, m queryMsg, to time.Duration) ([]queryReply, []NodeError) {
		return []queryReply{s.answer(m)}, nil
	}
	if !s.Recheck(context.Background(), "fw1") {
		t.Fatal("the polling node did not take it")
	}
	if !s.devs["fw1"].nextFast.IsZero() || !s.devs["fw1"].nextSlow.IsZero() {
		t.Fatal("the next polls were not brought forward")
	}
	if s.Recheck(context.Background(), "nope") {
		t.Fatal("an unknown device was queued")
	}
}
