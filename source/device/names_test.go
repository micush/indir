package device

import (
	"context"
	"errors"
	"net"
	"net/netip"
	"strings"
	"testing"
	"time"
)

func fakeNames(t *testing.T) (clock *time.Time, asked *int, answer *string, fail *error) {
	t.Helper()
	now, n, ip := time.Date(2026, 12, 8, 12, 0, 0, 0, time.UTC), 0, "192.0.2.1"
	var ferr error
	oldNow, oldAsk := names.now, names.ask
	SetNameCache(false, 0)
	SetNameCache(true, time.Hour)
	names.now = func() time.Time { return now }
	names.ask = func(context.Context, string) ([]netip.Addr, error) {
		n++
		if ferr != nil {
			return nil, ferr
		}
		return []netip.Addr{netip.MustParseAddr(ip)}, nil
	}
	t.Cleanup(func() {
		names.now, names.ask = oldNow, oldAsk
		SetNameCache(false, 0)
		SetNameCache(true, 0)
	})
	return &now, &n, &ip, &ferr
}

func TestNameCache(t *testing.T) {
	now, asked, answer, fail := fakeNames(t)
	get := func() string {
		ips, err := LookupName(context.Background(), "Sw1.example")
		if err != nil {
			return "error"
		}
		return ips[0].String()
	}
	for range 40 { // 40 polls a minute apart: one lookup
		get()
		*now = now.Add(time.Minute)
	}
	if *asked != 1 {
		t.Fatalf("asked %d times", *asked)
	}
	*answer = "192.0.2.2"
	RecheckName("sw1.example") // the device stopped answering
	if get() != "192.0.2.2" || *asked != 2 {
		t.Fatalf("recheck: asked %d", *asked)
	}
	RecheckName("sw1.example") // and again at once: too soon
	if get(); *asked != 2 {
		t.Fatalf("asked again at once: %d", *asked)
	}
	*now = now.Add(2 * time.Hour)
	*fail = errors.New("server misbehaving")
	if get() != "192.0.2.2" {
		t.Fatal("DNS failing: the last answer is not used")
	}
	if ip, since := NameState("sw1.example"); ip != "192.0.2.2" || since == 0 {
		t.Fatalf("state %q %d", ip, since)
	}
	n := *asked
	if get(); *asked != n {
		t.Fatal("a failing DNS server is asked at every poll")
	}
	*now = now.Add(26 * time.Hour)
	if get() != "error" {
		t.Fatal("an answer more than a day past its time is still used")
	}
	*fail = nil
	*now = now.Add(10 * time.Minute)
	get()
	*now = now.Add(2 * time.Hour)
	*fail = &net.DNSError{Err: "no such host", IsNotFound: true}
	if get() != "error" {
		t.Fatal("a name that is gone is still used")
	}
	*fail = nil
	SetNameCache(false, 0)
	n = *asked
	get()
	get()
	if *asked != n+2 {
		t.Fatal("switched off, it still keeps answers")
	}
}

func TestDialNameAsksOnce(t *testing.T) {
	_, asked, answer, _ := fakeNames(t)
	*answer = "127.0.0.1"
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	go func() {
		for {
			c, err := l.Accept()
			if err != nil {
				return
			}
			c.Close()
		}
	}()
	_, port, _ := net.SplitHostPort(l.Addr().String())
	for _, network := range []string{"tcp", "tcp", "udp", "udp"} {
		c, err := DialName(context.Background(), &net.Dialer{Timeout: 5 * time.Second}, network, "sw1.example:"+port)
		if err != nil {
			t.Fatal(err)
		}
		c.Close()
	}
	if a := strings.Join(sshAt(context.Background(), "sw1.example", 2222), " "); a != "-o HostName=127.0.0.1 -o HostKeyAlias=[sw1.example]:2222" {
		t.Errorf("ssh: %s", a)
	}
	if *asked != 1 {
		t.Fatalf("asked %d times", *asked)
	}
}
