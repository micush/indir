package device

import (
	"context"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"
)

// A real echo to loopback: the raw socket when the test runs as root, the ping program otherwise.
func TestPingLoopback(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	rtt, err := pingHost(ctx, "127.0.0.1")
	if err != nil {
		if os.Geteuid() != 0 {
			t.Skipf("no raw socket and no working ping program here: %v", err)
		}
		t.Fatal(err)
	}
	if rtt <= 0 || rtt > 5*time.Second {
		t.Errorf("rtt %v", rtt)
	}
}

// An address nothing can reach is down after its tries, with a reason a person can read.  Some sandboxes answer every echo
// request themselves, so the address is made unreachable with a blackhole route (TEST-NET-2, removed afterwards).
func TestPingNoReply(t *testing.T) {
	if os.Geteuid() != 0 {
		t.Skip("needs a raw socket and a route")
	}
	const dst = "198.51.100.77"
	if out, err := exec.Command("ip", "route", "add", "blackhole", dst+"/32").CombinedOutput(); err != nil {
		t.Skipf("cannot add a blackhole route: %v %s", err, out)
	}
	t.Cleanup(func() { _ = exec.Command("ip", "route", "del", "blackhole", dst+"/32").Run() })
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	_, err := pingHost(ctx, dst)
	if err == nil || !strings.Contains(err.Error(), "no reply to ping from "+dst+" (3 tries)") {
		t.Fatalf("got %v", err)
	}
}

func TestICMPChecksum(t *testing.T) {
	// an echo request, id 1, seq 1, no payload: 08 00 f7 fd 00 01 00 01
	if c := icmpChecksum([]byte{8, 0, 0, 0, 0, 1, 0, 1}); c != 0xf7fd {
		t.Errorf("checksum %04x", c)
	}
}

// A ping device needs no login and no port: it is valid without them, and still needs an address.
func TestPingDeviceNeedsNoLogin(t *testing.T) {
	ok := []Device{{Name: "printer", Platform: "ping", Address: "10.0.0.9"}}
	if err := Validate(ok, nil); err != nil {
		t.Fatalf("a ping device without a login: %v", err)
	}
	if err := Validate([]Device{{Name: "printer", Platform: "ping"}}, nil); err == nil {
		t.Error("a ping device without an address was accepted")
	}
	if err := Validate([]Device{{Name: "sw", Platform: "iosxe", Address: "10.0.0.2"}}, nil); err == nil {
		t.Error("an IOS-XE device without a login was accepted")
	}
}
