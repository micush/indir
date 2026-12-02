package device

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/binary"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"os/exec"
	"strings"
	"sync/atomic"
	"time"
)

// The "ping" platform only asks whether a device answers ICMP echo: up or down, nothing else.  It needs no login and no port.
// It is for what has no API and no SNMP (a printer, a camera, a server someone else runs), or for when up or down is all
// that is wanted.

func init() {
	Register("ping", func(d Device, _ Credential) (Driver, error) { return &pinger{d: d}, nil })
}

// pingTries is how many echo requests a check sends before it calls the device down; one reply is enough.
const (
	pingTries = 3
	pingWait  = time.Second
)

type pinger struct{ d Device }

// Reach pings the device and returns the round trip of the first reply.
func (p *pinger) Reach(ctx context.Context) (time.Duration, error) { return pingHost(ctx, p.d.Address) }

// Facts is the same check: the health check of the Topology page asks for facts, and a reply is all there is to know.
func (p *pinger) Facts(ctx context.Context) (Facts, error) {
	if _, err := p.Reach(ctx); err != nil {
		return Facts{}, err
	}
	return Facts{}, nil
}

func (p *pinger) Interfaces(context.Context) ([]Interface, error) { return nil, ErrUnsupported }
func (p *pinger) Neighbors(context.Context) ([]Neighbor, error)   { return nil, ErrUnsupported }
func (p *pinger) Config(context.Context) (string, error)          { return "", ErrUnsupported }
func (p *pinger) Show(context.Context, string) (string, error)    { return "", ErrUnsupported }
func (p *pinger) Close(context.Context)                           {}

// pingHost resolves host and sends it up to pingTries echo requests, pingWait apart.  It uses a raw ICMP socket (the daemon
// runs as root), and the system's ping program when it may not open one.
var pingHost = func(ctx context.Context, host string) (time.Duration, error) {
	addr, err := pingResolve(ctx, host)
	if err != nil {
		return 0, err
	}
	var last error
	for i := 0; i < pingTries; i++ {
		if ctx.Err() != nil {
			break
		}
		rtt, err := pingRaw(ctx, addr, pingWait)
		if errors.Is(err, errPingNoSocket) {
			rtt, err = pingProgram(ctx, addr, pingWait)
		}
		if err == nil {
			return rtt, nil
		}
		last = err
	}
	if last == nil {
		last = ctx.Err()
	}
	return 0, fmt.Errorf("no reply to ping from %s (%d tries): %v", addr, pingTries, last)
}

func pingResolve(ctx context.Context, host string) (netip.Addr, error) {
	if a, err := netip.ParseAddr(host); err == nil {
		return a.Unmap(), nil
	}
	as, err := net.DefaultResolver.LookupNetIP(ctx, "ip", host)
	if err != nil || len(as) == 0 {
		return netip.Addr{}, fmt.Errorf("%s does not resolve: %v", host, err)
	}
	for _, a := range as { // IPv4 first: what most management networks route
		if a.Unmap().Is4() {
			return a.Unmap(), nil
		}
	}
	return as[0], nil
}

var errPingNoSocket = errors.New("no raw ICMP socket")
var pingSeq atomic.Uint32

// pingRaw sends one echo request and waits up to wait for its reply.  A raw socket sees every ICMP packet the host receives,
// so the reply is matched by identifier, sequence and a random payload.
func pingRaw(ctx context.Context, addr netip.Addr, wait time.Duration) (time.Duration, error) {
	network, laddr, req, rep := "ip4:icmp", "0.0.0.0", byte(8), byte(0)
	if addr.Is6() {
		network, laddr, req, rep = "ip6:ipv6-icmp", "::", 128, 129
	}
	c, err := net.ListenPacket(network, laddr)
	if err != nil {
		return 0, fmt.Errorf("%w: %v", errPingNoSocket, err)
	}
	defer c.Close()
	seq := uint16(pingSeq.Add(1))
	token := make([]byte, 16)
	_, _ = rand.Read(token)
	id := binary.BigEndian.Uint16(token) // the kernel does not own the identifier of a raw socket: a random one
	msg := make([]byte, 8+len(token))
	msg[0] = req
	binary.BigEndian.PutUint16(msg[4:], id)
	binary.BigEndian.PutUint16(msg[6:], seq)
	copy(msg[8:], token)
	if addr.Is4() { // the kernel fills in the ICMPv6 checksum, not the ICMP one
		binary.BigEndian.PutUint16(msg[2:], icmpChecksum(msg))
	}
	deadline := time.Now().Add(wait)
	if d, ok := ctx.Deadline(); ok && d.Before(deadline) {
		deadline = d
	}
	_ = c.SetDeadline(deadline)
	t0 := time.Now()
	if _, err := c.WriteTo(msg, &net.IPAddr{IP: addr.AsSlice(), Zone: addr.Zone()}); err != nil {
		return 0, err
	}
	buf := make([]byte, 1500)
	for {
		n, _, err := c.ReadFrom(buf) // an IPv4 raw socket's reads come without the IP header
		if err != nil {
			if ne, ok := err.(net.Error); ok && ne.Timeout() {
				return 0, errors.New("timed out")
			}
			return 0, err
		}
		b := buf[:n]
		if len(b) >= 8+len(token) && b[0] == rep && binary.BigEndian.Uint16(b[4:]) == id && binary.BigEndian.Uint16(b[6:]) == seq && bytes.Equal(b[8:8+len(token)], token) {
			return time.Since(t0), nil
		}
	}
}

func icmpChecksum(b []byte) uint16 {
	var s uint32
	for i := 0; i+1 < len(b); i += 2 {
		s += uint32(b[i])<<8 | uint32(b[i+1])
	}
	if len(b)%2 == 1 {
		s += uint32(b[len(b)-1]) << 8
	}
	for s>>16 != 0 {
		s = s&0xffff + s>>16
	}
	return ^uint16(s)
}

// pingProgram is the fallback when a raw socket is refused: iputils' ping, one request.
func pingProgram(ctx context.Context, addr netip.Addr, wait time.Duration) (time.Duration, error) {
	secs := int(wait / time.Second)
	if secs < 1 {
		secs = 1
	}
	t0 := time.Now()
	out, err := exec.CommandContext(ctx, "ping", "-n", "-c", "1", "-W", fmt.Sprint(secs), "--", addr.String()).CombinedOutput()
	if err != nil {
		if errors.Is(err, exec.ErrNotFound) {
			return 0, errors.New("no raw ICMP socket, and no ping program (install iputils-ping)")
		}
		line := strings.TrimSpace(string(out))
		if i := strings.LastIndexByte(line, '\n'); i >= 0 {
			line = line[i+1:]
		}
		return 0, fmt.Errorf("no reply (%s)", line)
	}
	if i := strings.Index(string(out), "time="); i >= 0 { // "time=0.042 ms"
		var ms float64
		if _, err := fmt.Sscanf(string(out[i+5:]), "%f", &ms); err == nil {
			return time.Duration(ms * float64(time.Millisecond)), nil
		}
	}
	return time.Since(t0), nil
}

// RawChange refuses: a ping device has nothing to change, and every platform answers it (the project's rule).
func (p *pinger) RawChange(context.Context, Raw, bool) (RawResult, error) {
	return RawResult{}, errors.New("a ping device has nothing to change: it is only pinged")
}
