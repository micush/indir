package device

import (
	"crypto/hmac"
	"crypto/md5"
	"crypto/rand"
	"encoding/binary"
	"errors"
	"strings"
	"time"
	"unicode/utf16"
)

// NTLMv2 for a Windows host's WinRM: the three messages of the handshake (MS-NLMP), without signing or sealing (the connection is
// TLS, or the host allows unencrypted WinRM).  Only what the handshake needs.

const (
	ntlmUnicode     = 0x00000001
	ntlmRequestTgt  = 0x00000004
	ntlmNTLM        = 0x00000200
	ntlmAlwaysSign  = 0x00008000
	ntlmExtSession  = 0x00080000
	ntlm128         = 0x20000000
	ntlmNegotiateFl = ntlmUnicode | ntlmRequestTgt | ntlmNTLM | ntlmAlwaysSign | ntlmExtSession | ntlm128
)

var ntlmSig = []byte("NTLMSSP\x00")

func utf16le(s string) []byte {
	u := utf16.Encode([]rune(s))
	b := make([]byte, 2*len(u))
	for i, c := range u {
		binary.LittleEndian.PutUint16(b[2*i:], c)
	}
	return b
}

// ntlmNegotiate is message 1.
func ntlmNegotiate() []byte {
	b := make([]byte, 32)
	copy(b, ntlmSig)
	binary.LittleEndian.PutUint32(b[8:], 1)
	binary.LittleEndian.PutUint32(b[12:], ntlmNegotiateFl)
	return b // empty domain and workstation fields: offsets point at the end of the header
}

// ntlmOWFv2 is NTOWFv2: HMAC-MD5 keyed with MD4 of the password, over the upper-cased user name and the domain.
func ntlmOWFv2(user, domain, pass string) []byte {
	h := md4Sum(utf16le(pass))
	m := hmac.New(md5.New, h[:])
	m.Write(utf16le(strings.ToUpper(user) + domain))
	return m.Sum(nil)
}

// ntlmChallenge is what message 2 holds that message 3 needs.
type ntlmChallenge struct {
	flags      uint32
	server     [8]byte
	targetInfo []byte
}

func parseNTLMChallenge(b []byte) (ntlmChallenge, error) {
	var c ntlmChallenge
	if len(b) < 48 || string(b[:8]) != string(ntlmSig) || binary.LittleEndian.Uint32(b[8:]) != 2 {
		return c, errors.New("the host's NTLM challenge is not one")
	}
	c.flags = binary.LittleEndian.Uint32(b[20:])
	copy(c.server[:], b[24:32])
	n, off := int(binary.LittleEndian.Uint16(b[40:])), int(binary.LittleEndian.Uint32(b[44:]))
	if n > 0 {
		if off < 0 || off+n > len(b) {
			return c, errors.New("the host's NTLM challenge is cut short")
		}
		c.targetInfo = b[off : off+n]
	}
	return c, nil
}

// avTimestamp is the MsvAvTimestamp (id 7) of a target info, if there is one.
func avTimestamp(ti []byte) ([]byte, bool) {
	for len(ti) >= 4 {
		id, n := binary.LittleEndian.Uint16(ti), int(binary.LittleEndian.Uint16(ti[2:]))
		if id == 0 || 4+n > len(ti) {
			return nil, false
		}
		if id == 7 && n == 8 {
			return ti[4:12], true
		}
		ti = ti[4+n:]
	}
	return nil, false
}

// ntlmAuthenticate is message 3 for NTLMv2.  clientChallenge and now are arguments so a test can fix them.
func ntlmAuthenticate(c ntlmChallenge, user, domain, pass string, clientChallenge [8]byte, now time.Time) []byte {
	stamp, haveStamp := avTimestamp(c.targetInfo)
	if !haveStamp {
		ft := make([]byte, 8)
		binary.LittleEndian.PutUint64(ft, uint64(now.UnixNano()/100)+116444736000000000)
		stamp = ft
	}
	temp := []byte{1, 1, 0, 0, 0, 0, 0, 0}
	temp = append(temp, stamp...)
	temp = append(temp, clientChallenge[:]...)
	temp = append(temp, 0, 0, 0, 0)
	temp = append(temp, c.targetInfo...)
	temp = append(temp, 0, 0, 0, 0)
	owf := ntlmOWFv2(user, domain, pass)
	m := hmac.New(md5.New, owf)
	m.Write(c.server[:])
	m.Write(temp)
	nt := append(m.Sum(nil), temp...)
	lm := make([]byte, 24)
	dom, usr, ws := utf16le(domain), utf16le(user), []byte{}
	const hdr = 64
	fields := [][]byte{lm, nt, dom, usr, ws, {}}
	out := make([]byte, hdr)
	copy(out, ntlmSig)
	binary.LittleEndian.PutUint32(out[8:], 3)
	off := hdr
	for i, f := range fields {
		binary.LittleEndian.PutUint16(out[12+8*i:], uint16(len(f)))
		binary.LittleEndian.PutUint16(out[14+8*i:], uint16(len(f)))
		binary.LittleEndian.PutUint32(out[16+8*i:], uint32(off))
		off += len(f)
	}
	// the flags: what was asked, as far as the host agreed, without signing, sealing or key exchange
	binary.LittleEndian.PutUint32(out[60:], (ntlmNegotiateFl|c.flags&ntlmUnicode)&^uint32(0x10|0x20|0x40000000))
	for _, f := range fields {
		out = append(out, f...)
	}
	return out
}

func newClientChallenge() (c [8]byte) {
	rand.Read(c[:])
	return
}
