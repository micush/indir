package device

import (
	"context"
	"errors"
	"math/rand/v2"
	"net"
	"net/netip"
	"strings"
	"sync"
	"time"
)

// The names of the devices polled are looked up once an hour (settings.dns_cache_min), not at every poll, so that a poller does
// not load the DNS servers.  A device that stops answering has its name asked again sooner (RecheckName), and while DNS itself
// fails the last answer is used for up to a day more.  settings.dns_cache false switches it off, as INDIR_DEVICE_CACHE=0 does
// with the other caches.  The network tools do not use it: what a person asks for is looked up there and then.
const (
	DefaultNameLife = time.Hour
	nameRetry       = 5 * time.Minute // how soon a failure, or a device that stopped answering, makes the name be asked again
	nameStale       = 24 * time.Hour  // how long past its time the last answer is used while DNS fails
	nameMax         = 5000
)

// SetNameCache switches the cache of device names on or off and says how long an answer is used (0 is DefaultNameLife).  A
// change forgets what was kept.
func SetNameCache(on bool, life time.Duration) {
	if life <= 0 {
		life = DefaultNameLife
	}
	names.Lock()
	defer names.Unlock()
	if names.off != !on || names.life != life {
		names.off, names.life = !on, life
		clear(names.m)
	}
}

func nameCacheOn() bool {
	names.Lock()
	defer names.Unlock()
	return CacheOn && !names.off
}

type nameEntry struct {
	ips     []netip.Addr
	got     time.Time // when ips were answered
	due     time.Time // ask again from then on
	failing bool      // the last time it was asked, DNS did not answer
	err     error     // why, when there is no answer to use
}

var names = struct {
	sync.Mutex
	off  bool
	life time.Duration
	m    map[string]nameEntry
	now  func() time.Time
	ask  func(context.Context, string) ([]netip.Addr, error)
}{life: DefaultNameLife, m: map[string]nameEntry{}, now: time.Now, ask: func(ctx context.Context, host string) ([]netip.Addr, error) {
	return net.DefaultResolver.LookupNetIP(ctx, "ip", host)
}}

func nameKey(host string) string { return strings.ToLower(strings.TrimSpace(host)) }

// LookupName gives the addresses of a host name (or the address itself when it is one).
func LookupName(ctx context.Context, host string) ([]netip.Addr, error) {
	if a, err := netip.ParseAddr(strings.Trim(host, "[]")); err == nil {
		return []netip.Addr{a}, nil
	}
	if !nameCacheOn() {
		return names.ask(ctx, host)
	}
	k := nameKey(host)
	names.Lock()
	e, ok := names.m[k]
	now := names.now()
	names.Unlock()
	if ok && now.Before(e.due) {
		if len(e.ips) == 0 {
			return nil, e.err
		}
		return e.ips, nil
	}
	actx := ctx
	if len(e.ips) > 0 { // there is an answer to fall back on: a DNS server that is slow must not use up the poll's time
		var cancel context.CancelFunc
		actx, cancel = context.WithTimeout(ctx, 3*time.Second)
		defer cancel()
	}
	ips, err := names.ask(actx, host)
	if err == nil && len(ips) == 0 {
		err = &net.DNSError{Err: "no address", Name: host, IsNotFound: true}
	}
	if err != nil && ctx.Err() != nil && len(e.ips) == 0 {
		return nil, err // the caller gave up: this says nothing about DNS
	}
	names.Lock()
	defer names.Unlock()
	if len(names.m) >= nameMax {
		clear(names.m)
	}
	var de *net.DNSError
	switch {
	case err == nil:
		for i := range ips {
			ips[i] = ips[i].Unmap()
		}
		names.m[k] = nameEntry{ips: ips, got: now, due: now.Add(names.life - names.life/12 + rand.N(names.life/6))} // spread, so they are not all asked at once
		return ips, nil
	case len(e.ips) > 0 && now.Sub(e.got) < names.life+nameStale && !(errors.As(err, &de) && de.IsNotFound):
		// DNS does not answer (a name that is gone is believed, and not kept)
		e.failing, e.due = true, now.Add(min(nameRetry, names.life))
		names.m[k] = e
		return e.ips, nil
	}
	names.m[k] = nameEntry{due: now.Add(min(nameRetry, names.life)), err: err, failing: true}
	return nil, err
}

// RecheckName has a name asked again at its next use, unless it was asked a moment ago: for a device that stopped answering,
// whose address may have changed.
func RecheckName(host string) {
	names.Lock()
	defer names.Unlock()
	k := nameKey(host)
	if e, ok := names.m[k]; ok && len(e.ips) > 0 && !e.failing && names.now().Sub(e.got) >= nameRetry {
		e.due = names.now()
		names.m[k] = e
	}
}

// NameState is the address a name is polled at, and, while DNS fails, since when that answer has been in use.  Empty for an
// address and for a name that was not looked up.
func NameState(host string) (ip string, oldSince int64) {
	names.Lock()
	defer names.Unlock()
	e, ok := names.m[nameKey(host)]
	if !ok || len(e.ips) == 0 {
		return "", 0
	}
	if e.failing {
		oldSince = e.got.Unix()
	}
	return preferV4(e.ips).String(), oldSince
}

func preferV4(ips []netip.Addr) netip.Addr {
	for _, a := range ips {
		if a.Is4() {
			return a
		}
	}
	return ips[0]
}

// DialName is dialer.DialContext with the name taken from the cache.  When none of the addresses can be connected to, the name
// is asked again and, if the answer changed, those are tried (a cloud service moves).
func DialName(ctx context.Context, dialer *net.Dialer, network, addr string) (net.Conn, error) {
	host, port, err := net.SplitHostPort(addr)
	if err != nil {
		return dialer.DialContext(ctx, network, addr)
	}
	if _, err := netip.ParseAddr(host); err == nil || host == "" || !nameCacheOn() {
		return dialer.DialContext(ctx, network, addr)
	}
	if dialer.Timeout > 0 {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, dialer.Timeout)
		defer cancel()
	}
	ips, err := LookupName(ctx, host)
	if err != nil {
		return nil, &net.OpError{Op: "dial", Net: network, Err: err}
	}
	try := func(ips []netip.Addr) (net.Conn, error) {
		if strings.HasPrefix(network, "udp") { // nothing is sent by a UDP dial: one address, IPv4 first, as net does
			ips = []netip.Addr{preferV4(ips)}
		}
		var first error
		for i, ip := range ips {
			dctx, cancel := ctx, context.CancelFunc(func() {})
			if dl, ok := ctx.Deadline(); ok && i < len(ips)-1 { // each address has its share of the time left
				dctx, cancel = context.WithTimeout(ctx, time.Until(dl)/time.Duration(len(ips)-i))
			}
			c, err := dialer.DialContext(dctx, network, net.JoinHostPort(ip.String(), port))
			cancel()
			if err == nil {
				return c, nil
			}
			if first == nil {
				first = err
			}
		}
		return nil, first
	}
	c, err := try(ips)
	if err != nil && ctx.Err() == nil {
		RecheckName(host)
		if again, lerr := LookupName(ctx, host); lerr == nil && !slicesEqualAddr(ips, again) {
			return try(again)
		}
	}
	return c, err
}

func slicesEqualAddr(a, b []netip.Addr) bool {
	if len(a) != len(b) {
		return false
	}
	have := map[netip.Addr]bool{}
	for _, x := range a {
		have[x] = true
	}
	for _, x := range b {
		if !have[x] {
			return false
		}
	}
	return true
}

// dialCached is the DialContext of the HTTP clients that talk to devices.
func dialCached(ctx context.Context, network, addr string) (net.Conn, error) {
	return DialName(ctx, &net.Dialer{Timeout: 30 * time.Second, KeepAlive: 30 * time.Second}, network, addr)
}
