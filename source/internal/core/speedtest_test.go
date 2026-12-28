package core

import (
	"net/netip"
	"testing"
)

func TestSpeedTestSettings(t *testing.T) {
	s := &Supervisor{Dc: &DaemonConfig{}}
	a := netip.MustParseAddr("10.1.0.5")
	if _, ok := s.SpeedTest(a); ok {
		t.Fatal("on without being switched on")
	}
	s.Dc.Settings.SpeedTest = &SpeedTestConfig{Allow: []string{"10.2.0.0/16"}}
	if _, ok := s.SpeedTest(a); ok {
		t.Fatal("on with only a list")
	}
	s.Dc.Settings.SpeedTest = &SpeedTestConfig{Enabled: true}
	c, ok := s.SpeedTest(a)
	if !s.SpeedTestOn() || !ok || c.MaxTests != 2 || c.Seconds != 12 || c.Connections != 6 {
		t.Fatalf("%v %+v", ok, c)
	}
	s.Dc.Settings.SpeedTest = &SpeedTestConfig{Enabled: true, Allow: []string{"10.1.0.0/16"}}
	if _, ok := s.SpeedTest(netip.MustParseAddr("::ffff:10.1.0.5")); !ok {
		t.Fatal("an allowed source is refused")
	}
	if _, ok := s.SpeedTest(netip.MustParseAddr("10.2.0.5")); ok {
		t.Fatal("another source is let in")
	}
	for _, bad := range []SpeedTestConfig{{Allow: []string{"10.0.0.0/99"}}, {MaxTests: 51}, {Seconds: 5}, {Connections: 7}} {
		if bad.validate() == nil {
			t.Errorf("%+v is accepted", bad)
		}
	}
	// a copy shares nothing with the original
	one := &SpeedTestConfig{Allow: []string{"10.0.0.0/8"}}
	two := cloneSettings(Settings{SpeedTest: one}).SpeedTest
	two.Allow[0] = "x"
	if one.Allow[0] != "10.0.0.0/8" {
		t.Fatal("the copy shares the list")
	}
}
