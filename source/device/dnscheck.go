package device

import (
	"context"
	"crypto/rand"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"net"
	"net/netip"
	"sort"
	"strings"
	"time"
)

// The "dns" platform asks a DNS server one question and compares the answer with what is expected: up or down, and how long
// it took.  The device's address is the server; the options are "question" (the name asked), "type" (the record type, A when
// empty; PTR when the question is an address) and "expect" (what the answer must hold: several separated by commas, every one
// must be there; NXDOMAIN for a name that must not exist; empty for any answer).  It needs no login.

func init() {
	Register("dns", func(d Device, _ Credential) (Driver, error) { return &dnsCheck{d: d}, nil })
}

const (
	dnsTries = 3
	dnsWait  = 2 * time.Second
)

var dnsTypes = map[string]uint16{"A": 1, "NS": 2, "CNAME": 5, "SOA": 6, "PTR": 12, "MX": 15, "TXT": 16, "AAAA": 28, "SRV": 33}

type dnsCheck struct{ d Device }

// dnsQuestion reads the options: the name as it goes on the wire, its type, and the expected answer.
func dnsQuestion(o map[string]string) (name, qtype, expect string, err error) {
	name, qtype, expect = strings.TrimSpace(o["question"]), strings.ToUpper(strings.TrimSpace(o["type"])), strings.TrimSpace(o["expect"])
	if name == "" {
		return "", "", "", errors.New("a DNS check needs a question: the name to ask for (option question)")
	}
	if a, e := netip.ParseAddr(name); e == nil && a.Zone() == "" {
		if qtype == "" {
			qtype = "PTR"
		}
		if qtype == "PTR" {
			name = reverseName(a)
		}
	}
	if qtype == "" {
		qtype = "A"
	}
	if _, ok := dnsTypes[qtype]; !ok {
		return "", "", "", errors.New("option type is A, AAAA, CNAME, MX, NS, PTR, SOA, SRV or TXT")
	}
	name = strings.TrimSuffix(name, ".")
	if len(name) > 253 || strings.ContainsAny(name, " \t\r\n\\") {
		return "", "", "", errors.New("option question is one domain name, such as www.example.com")
	}
	if name != "" {
		for _, l := range strings.Split(name, ".") {
			if l == "" || len(l) > 63 {
				return "", "", "", errors.New("option question: a label of the name is empty or over 63 characters")
			}
		}
	}
	if len(expect) > 500 || strings.ContainsAny(expect, "\r\n\"") {
		return "", "", "", errors.New("option expect is up to 500 characters, without quotes or line breaks")
	}
	return name, qtype, expect, nil
}

func reverseName(a netip.Addr) string {
	a = a.Unmap()
	if a.Is4() {
		b := a.As4()
		return fmt.Sprintf("%d.%d.%d.%d.in-addr.arpa", b[3], b[2], b[1], b[0])
	}
	b := a.As16()
	var s strings.Builder
	for i := 15; i >= 0; i-- {
		fmt.Fprintf(&s, "%x.%x.", b[i]&15, b[i]>>4)
	}
	return s.String() + "ip6.arpa"
}

// ProbeAs is what the latency graph calls this check: its kind and what is asked.
func (c *dnsCheck) ProbeAs() (kind, target string) {
	_, qtype, _, err := dnsQuestion(c.d.Options)
	if err != nil {
		return "dns", c.d.Address
	}
	return "dns " + qtype, strings.TrimSpace(c.d.Options["question"]) + " @ " + c.d.Address
}

// Reach asks the question.  The error says what is wrong: no reply, a refusal, or an answer other than the expected one.  The
// time is that of the reply, and is given with a wrong answer too.
func (c *dnsCheck) Reach(ctx context.Context) (time.Duration, error) {
	name, qtype, expect, err := dnsQuestion(c.d.Options)
	if err != nil {
		return 0, err
	}
	server := hostPort(c.d, 53)
	what := strings.TrimSpace(c.d.Options["question"]) + " " + qtype
	var rtt time.Duration
	var rcode int
	var got []string
	for i := 0; i < dnsTries; i++ {
		rtt, rcode, got, err = dnsAsk(ctx, server, name, dnsTypes[qtype])
		if err == nil || ctx.Err() != nil {
			break
		}
	}
	if err != nil {
		return 0, fmt.Errorf("no DNS reply from %s for %s: %v", c.d.Address, what, err)
	}
	return rtt, dnsJudge(what, qtype, expect, rcode, got)
}

// dnsJudge compares a reply with what is expected.
func dnsJudge(what, qtype, expect string, rcode int, got []string) error {
	word := map[int]string{1: "FORMERR", 2: "SERVFAIL", 3: "NXDOMAIN", 4: "NOTIMP", 5: "REFUSED"}[rcode]
	if word == "" && rcode != 0 {
		word = fmt.Sprintf("rcode %d", rcode)
	}
	if strings.EqualFold(expect, "NXDOMAIN") {
		if rcode == 3 {
			return nil
		}
		return fmt.Errorf("%s: expected NXDOMAIN, got %s", what, firstOf(word, strings.Join(got, ", "), "no records"))
	}
	if rcode != 0 {
		return fmt.Errorf("%s: the server says %s", what, word)
	}
	if len(got) == 0 {
		return fmt.Errorf("%s: the answer has no %s record", what, qtype)
	}
	if expect == "" {
		return nil
	}
	want := []string{expect}
	if qtype != "TXT" { // a TXT record may itself hold commas
		want = strings.Split(expect, ",")
	}
	for _, w := range want {
		if w = strings.TrimSpace(w); w == "" {
			continue
		}
		found := false
		for _, g := range got {
			if dnsSame(qtype, w, g) {
				found = true
				break
			}
		}
		if !found {
			return fmt.Errorf("%s: expected %s, got %s", what, w, strings.Join(got, ", "))
		}
	}
	return nil
}

// dnsSame compares one expected value with one record: addresses as addresses, names without regard to case or the final dot,
// MX and SRV by the whole record or by the host alone.
func dnsSame(qtype, want, got string) bool {
	switch qtype {
	case "TXT":
		return want == got
	case "A", "AAAA":
		a, e1 := netip.ParseAddr(want)
		b, e2 := netip.ParseAddr(got)
		return e1 == nil && e2 == nil && a == b
	}
	norm := func(s string) string {
		return strings.TrimSuffix(strings.ToLower(strings.Join(strings.Fields(s), " ")), ".")
	}
	f := strings.Fields(got)
	return norm(want) == norm(got) || (len(f) > 1 && norm(want) == norm(f[len(f)-1]))
}

// dnsAsk sends one query over UDP (over TCP when the reply does not fit) and returns the records of the type asked for.
func dnsAsk(ctx context.Context, server, name string, qtype uint16) (time.Duration, int, []string, error) {
	var id [2]byte
	if _, err := rand.Read(id[:]); err != nil {
		return 0, 0, nil, err
	}
	q := []byte{id[0], id[1], 0x01, 0x00, 0, 1, 0, 0, 0, 0, 0, 0} // a standard query, recursion desired, one question
	if name != "" {
		for _, l := range strings.Split(name, ".") {
			q = append(append(q, byte(len(l))), l...)
		}
	}
	q = append(q, 0)
	q = binary.BigEndian.AppendUint16(q, qtype)
	q = binary.BigEndian.AppendUint16(q, 1) // IN
	ctx, cancel := context.WithTimeout(ctx, dnsWait)
	defer cancel()
	t0 := time.Now()
	for _, network := range []string{"udp", "tcp"} {
		conn, err := (&net.Dialer{}).DialContext(ctx, network, server)
		if err != nil {
			return 0, 0, nil, err
		}
		defer conn.Close()
		if dl, ok := ctx.Deadline(); ok {
			_ = conn.SetDeadline(dl)
		}
		out := q
		if network == "tcp" {
			out = append(binary.BigEndian.AppendUint16(nil, uint16(len(q))), q...)
		}
		if _, err := conn.Write(out); err != nil {
			return 0, 0, nil, err
		}
		var msg []byte
		for {
			if network == "tcp" {
				var n [2]byte
				if _, err := io.ReadFull(conn, n[:]); err != nil {
					return 0, 0, nil, err
				}
				msg = make([]byte, binary.BigEndian.Uint16(n[:]))
				if _, err := io.ReadFull(conn, msg); err != nil {
					return 0, 0, nil, err
				}
			} else {
				buf := make([]byte, 4096)
				n, err := conn.Read(buf)
				if err != nil {
					return 0, 0, nil, err
				}
				msg = buf[:n]
			}
			if len(msg) >= 12 && msg[0] == id[0] && msg[1] == id[1] && msg[2]&0x80 != 0 {
				break
			}
			if network == "tcp" {
				return 0, 0, nil, errors.New("the reply is not to this query")
			}
		}
		if network == "udp" && msg[2]&0x02 != 0 { // truncated: ask again over TCP
			continue
		}
		got, err := dnsRecords(msg, qtype)
		return time.Since(t0), int(msg[3] & 0x0f), got, err
	}
	return 0, 0, nil, errors.New("the reply was truncated")
}

var errDNSShort = errors.New("a malformed DNS reply")

// dnsName reads a (possibly compressed) name at off and returns it with the offset just past it.
func dnsName(m []byte, off int) (string, int, error) {
	var labels []string
	end, jumps := 0, 0
	for {
		if off >= len(m) {
			return "", 0, errDNSShort
		}
		n := int(m[off])
		switch {
		case n == 0:
			if end == 0 {
				end = off + 1
			}
			return strings.Join(labels, "."), end, nil
		case n&0xc0 == 0xc0:
			if off+1 >= len(m) || jumps > 32 {
				return "", 0, errDNSShort
			}
			if end == 0 {
				end = off + 2
			}
			off, jumps = (n&0x3f)<<8|int(m[off+1]), jumps+1
		case n > 63 || off+1+n > len(m) || len(labels) > 127:
			return "", 0, errDNSShort
		default:
			labels = append(labels, string(m[off+1:off+1+n]))
			off += 1 + n
		}
	}
}

// dnsRecords are the answer records of one type, as text, sorted.
func dnsRecords(m []byte, qtype uint16) ([]string, error) {
	qd, an := int(binary.BigEndian.Uint16(m[4:])), int(binary.BigEndian.Uint16(m[6:]))
	off := 12
	for i := 0; i < qd; i++ {
		_, n, err := dnsName(m, off)
		if err != nil {
			return nil, err
		}
		off = n + 4
	}
	var out []string
	for i := 0; i < an; i++ {
		_, n, err := dnsName(m, off)
		if err != nil || n+10 > len(m) {
			return nil, errDNSShort
		}
		typ, l := binary.BigEndian.Uint16(m[n:]), int(binary.BigEndian.Uint16(m[n+8:]))
		rd := n + 10
		if off = rd + l; off > len(m) {
			return nil, errDNSShort
		}
		if typ != qtype {
			continue
		}
		name := func(at int) string { s, _, _ := dnsName(m, at); return s }
		switch {
		case typ == 1 && l == 4:
			out = append(out, netip.AddrFrom4([4]byte(m[rd:off])).String())
		case typ == 28 && l == 16:
			out = append(out, netip.AddrFrom16([16]byte(m[rd:off])).String())
		case typ == 2 || typ == 5 || typ == 12 || typ == 6: // NS, CNAME, PTR, and the primary server of an SOA
			out = append(out, name(rd))
		case typ == 15 && l > 2:
			out = append(out, fmt.Sprintf("%d %s", binary.BigEndian.Uint16(m[rd:]), name(rd+2)))
		case typ == 33 && l > 6:
			out = append(out, fmt.Sprintf("%d %d %d %s", binary.BigEndian.Uint16(m[rd:]), binary.BigEndian.Uint16(m[rd+2:]), binary.BigEndian.Uint16(m[rd+4:]), name(rd+6)))
		case typ == 16:
			var t strings.Builder
			for at := rd; at < off; {
				k := int(m[at])
				if at+1+k > off {
					return nil, errDNSShort
				}
				t.Write(m[at+1 : at+1+k])
				at += 1 + k
			}
			out = append(out, t.String())
		}
	}
	sort.Strings(out)
	return out, nil
}

// Facts is the same check, as the health check of the Topology page asks for it.
func (c *dnsCheck) Facts(ctx context.Context) (Facts, error) {
	if _, err := c.Reach(ctx); err != nil {
		return Facts{}, err
	}
	return Facts{}, nil
}

func (c *dnsCheck) Interfaces(context.Context) ([]Interface, error) { return nil, ErrUnsupported }
func (c *dnsCheck) Neighbors(context.Context) ([]Neighbor, error)   { return nil, ErrUnsupported }
func (c *dnsCheck) Config(context.Context) (string, error)          { return "", ErrUnsupported }
func (c *dnsCheck) Show(context.Context, string) (string, error)    { return "", ErrUnsupported }
func (c *dnsCheck) Close(context.Context)                           {}

// RawChange refuses: a DNS check has nothing to change.
func (c *dnsCheck) RawChange(context.Context, Raw, bool) (RawResult, error) {
	return RawResult{}, errors.New("a DNS check has nothing to change: it only asks its question")
}
