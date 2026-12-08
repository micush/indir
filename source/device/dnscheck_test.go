package device

import (
	"context"
	"encoding/binary"
	"net"
	"strings"
	"testing"
)

// dnsStub answers A questions for www.example.com with 10.0.0.5 and 10.0.0.6, MX with one record, TXT with one, and says
// NXDOMAIN for every other name.
func dnsStub(t *testing.T) (host string, port int) {
	t.Helper()
	pc, err := net.ListenPacket("udp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { pc.Close() })
	go func() {
		buf := make([]byte, 512)
		for {
			n, from, err := pc.ReadFrom(buf)
			if err != nil {
				return
			}
			q := append([]byte(nil), buf[:n]...)
			name, end, err := dnsName(q, 12)
			if err != nil {
				continue
			}
			typ := binary.BigEndian.Uint16(q[end:])
			var rds [][]byte
			if name == "www.example.com" {
				switch typ {
				case 1:
					rds = [][]byte{{10, 0, 0, 6}, {10, 0, 0, 5}}
				case 15:
					rds = [][]byte{append([]byte{0, 10, 4}, "mail\xc0\x10"...)} // a compressed name: mail.example.com
				case 16:
					rds = [][]byte{append([]byte{11}, "v=spf1 -all"...)}
				}
			}
			r := q[:end+4]
			r[2], r[3] = 0x81, 0x80
			if name != "www.example.com" {
				r[3] |= 3
			}
			binary.BigEndian.PutUint16(r[6:], uint16(len(rds)))
			for _, rd := range rds {
				r = append(r, 0xc0, 12)
				r = binary.BigEndian.AppendUint16(r, typ)
				r = append(r, 0, 1, 0, 0, 0, 60)
				r = binary.BigEndian.AppendUint16(r, uint16(len(rd)))
				r = append(r, rd...)
			}
			_, _ = pc.WriteTo(r, from)
		}
	}()
	a := pc.LocalAddr().(*net.UDPAddr)
	return "127.0.0.1", a.Port
}

func TestDNSCheck(t *testing.T) {
	host, port := dnsStub(t)
	for _, c := range []struct {
		question, typ, expect, wantErr string
	}{
		{"www.example.com", "", "10.0.0.5", ""},
		{"www.example.com.", "a", "10.0.0.5, 10.0.0.6", ""},
		{"www.example.com", "", "", ""},
		{"www.example.com", "", "10.0.0.9", "expected 10.0.0.9, got 10.0.0.5, 10.0.0.6"},
		{"www.example.com", "MX", "mail.example.com", ""},
		{"www.example.com", "MX", "10 MAIL.example.com.", ""},
		{"www.example.com", "TXT", "v=spf1 -all", ""},
		{"www.example.com", "AAAA", "", "no AAAA record"},
		{"gone.example.com", "", "10.0.0.5", "NXDOMAIN"},
		{"gone.example.com", "", "nxdomain", ""},
		{"www.example.com", "", "NXDOMAIN", "expected NXDOMAIN"},
	} {
		d := Device{Name: "ns", Platform: "dns", Address: host, Port: port, Options: map[string]string{"question": c.question, "type": c.typ, "expect": c.expect}}
		drv := &dnsCheck{d: d}
		rtt, err := drv.Reach(context.Background())
		if c.wantErr == "" && (err != nil || rtt <= 0) {
			t.Errorf("%+v: %v %v", c, rtt, err)
		}
		if c.wantErr != "" && (err == nil || !strings.Contains(err.Error(), c.wantErr)) {
			t.Errorf("%+v: %v", c, err)
		}
	}
}

func TestDNSCheckOptions(t *testing.T) {
	if name, typ, _, err := dnsQuestion(map[string]string{"question": "10.1.2.3"}); err != nil || name != "3.2.1.10.in-addr.arpa" || typ != "PTR" {
		t.Errorf("reverse: %q %q %v", name, typ, err)
	}
	for _, o := range []map[string]string{{}, {"question": "a b"}, {"question": "a..b"}, {"question": "x.com", "type": "AXFR"}} {
		if _, _, _, err := dnsQuestion(o); err == nil {
			t.Errorf("%v was taken", o)
		}
	}
	// a reply cut anywhere, or with a name that points at itself, is refused and not a crash
	m := []byte{0, 0, 0x81, 0x80, 0, 0, 0, 1, 0, 0, 0, 0, 0xc0, 12}
	for i := 12; i <= len(m); i++ {
		if _, err := dnsRecords(m[:i], 1); err == nil {
			t.Errorf("%d bytes were taken", i)
		}
	}
}
