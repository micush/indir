package device

import (
	"context"
	"net"
	"testing"
	"time"
)

// The health check of the Topology page follows the ports: ok, warn, bad.
func TestTCPPortsHealth(t *testing.T) {
	var lns []net.Listener
	d := Device{Name: "svc", Platform: "tcp", Address: "127.0.0.1"}
	for range 2 {
		ln, err := net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			t.Skip(err)
		}
		lns = append(lns, ln)
		d.PortChecks = append(d.PortChecks, PortCheck{Proto: "tcp", Port: ln.Addr().(*net.TCPAddr).Port})
	}
	m := &Monitor{Timeout: 2 * time.Second}
	for i, want := range []string{"ok", "warn", "bad"} {
		if i > 0 {
			lns[i-1].Close()
		}
		if h := m.checkOne(context.Background(), d, Credential{}, Health{}, time.Now()); h.Status != want {
			t.Fatalf("%d closed: %s %q", i, h.Status, h.Detail)
		}
	}
}
