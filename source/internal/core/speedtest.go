package core

import (
	"fmt"
	"net/netip"
	"strings"
	"sync"
	"time"
)

// SpeedTestConfig is Configure ▸ Settings ▸ Speed Test: a page at /speedtest on the gateways' addresses that measures the way from a
// browser to the node that answers it (internal/web/speedtest.go).  There is no login; Allow is who may use it.
type SpeedTestConfig struct {
	Enabled     bool     `json:"enabled,omitempty"`
	Allow       []string `json:"allow,omitempty"`       // addresses, networks, host names; empty is everybody
	MaxTests    int      `json:"max_tests,omitempty"`   // clients testing at once on one node, 1 to 50; 0 is 2
	Seconds     int      `json:"seconds,omitempty"`     // each way, 12 to 60; 0 is 12
	Connections int      `json:"connections,omitempty"` // side by side, 1 to 6 (what a browser opens to one address); 0 is 6
}

func (c *SpeedTestConfig) clone() *SpeedTestConfig {
	if c == nil {
		return nil
	}
	o := *c
	o.Allow = nonEmpty(c.Allow)
	return &o
}

func (c *SpeedTestConfig) validate() error {
	if c == nil {
		return nil
	}
	var err error
	if c.Allow, err = normACL("speed test", c.Allow); err != nil {
		return err
	}
	if c.MaxTests != 0 && (c.MaxTests < 1 || c.MaxTests > 50) {
		return fmt.Errorf("settings.speedtest.max_tests: 1 to 50 (empty is 2)")
	}
	if c.Seconds != 0 && (c.Seconds < 12 || c.Seconds > 60) {
		return fmt.Errorf("settings.speedtest.seconds: 12 to 60 (empty is 12)")
	}
	if c.Connections != 0 && (c.Connections < 1 || c.Connections > 6) {
		return fmt.Errorf("settings.speedtest.connections: 1 to 6 (empty is 6)")
	}
	return nil
}

var speedNets struct {
	sync.Mutex
	key  string
	at   time.Time
	nets []netip.Prefix
}

// SpeedTestOn says whether the speed test is switched on.
func (s *Supervisor) SpeedTestOn() bool {
	s.Mu.Lock()
	defer s.Mu.Unlock()
	return s.Dc != nil && s.Dc.Settings.SpeedTest != nil && s.Dc.Settings.SpeedTest.Enabled
}

// SpeedTest returns the settings of the speed test with the defaults filled in, and whether this address may use it.
func (s *Supervisor) SpeedTest(from netip.Addr) (SpeedTestConfig, bool) {
	s.Mu.Lock()
	var c *SpeedTestConfig
	if s.Dc != nil {
		c = s.Dc.Settings.SpeedTest.clone()
	}
	s.Mu.Unlock()
	if c == nil || !c.Enabled {
		return SpeedTestConfig{}, false
	}
	for _, d := range []struct {
		v   *int
		def int
	}{{&c.MaxTests, 2}, {&c.Seconds, 12}, {&c.Connections, 6}} {
		if *d.v == 0 {
			*d.v = d.def
		}
	}
	if len(c.Allow) == 0 {
		return *c, true
	}
	// host names in the list are looked up again after a minute, not for every request
	key := strings.Join(c.Allow, ",")
	speedNets.Lock()
	defer speedNets.Unlock()
	if speedNets.key != key || time.Since(speedNets.at) >= time.Minute {
		speedNets.key, speedNets.at, speedNets.nets = key, time.Now(), expandACL(c.Allow)
	}
	return *c, inNets(speedNets.nets, from.Unmap())
}
