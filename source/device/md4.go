package device

import "encoding/binary"

// md4Sum is MD4 (RFC 1320), which the standard library does not have; NTLM's password hash is MD4 of the UTF-16 password.  It is
// used for nothing else.
func md4Sum(msg []byte) [16]byte {
	a, b, c, d := uint32(0x67452301), uint32(0xefcdab89), uint32(0x98badcfe), uint32(0x10325476)
	l := uint64(len(msg)) * 8
	msg = append(append([]byte(nil), msg...), 0x80)
	for len(msg)%64 != 56 {
		msg = append(msg, 0)
	}
	var n [8]byte
	binary.LittleEndian.PutUint64(n[:], l)
	msg = append(msg, n[:]...)
	rotl := func(x uint32, s uint) uint32 { return x<<s | x>>(32-s) }
	f := func(x, y, z uint32) uint32 { return x&y | ^x&z }
	g := func(x, y, z uint32) uint32 { return x&y | x&z | y&z }
	hh := func(x, y, z uint32) uint32 { return x ^ y ^ z }
	for i := 0; i < len(msg); i += 64 {
		var x [16]uint32
		for j := range x {
			x[j] = binary.LittleEndian.Uint32(msg[i+4*j:])
		}
		aa, bb, cc, dd := a, b, c, d
		for _, k := range []int{0, 4, 8, 12} {
			a = rotl(a+f(b, c, d)+x[k], 3)
			d = rotl(d+f(a, b, c)+x[k+1], 7)
			c = rotl(c+f(d, a, b)+x[k+2], 11)
			b = rotl(b+f(c, d, a)+x[k+3], 19)
		}
		for _, k := range []int{0, 1, 2, 3} {
			a = rotl(a+g(b, c, d)+x[k]+0x5a827999, 3)
			d = rotl(d+g(a, b, c)+x[k+4]+0x5a827999, 5)
			c = rotl(c+g(d, a, b)+x[k+8]+0x5a827999, 9)
			b = rotl(b+g(c, d, a)+x[k+12]+0x5a827999, 13)
		}
		for _, k := range []int{0, 2, 1, 3} {
			a = rotl(a+hh(b, c, d)+x[k]+0x6ed9eba1, 3)
			d = rotl(d+hh(a, b, c)+x[k+8]+0x6ed9eba1, 9)
			c = rotl(c+hh(d, a, b)+x[k+4]+0x6ed9eba1, 11)
			b = rotl(b+hh(c, d, a)+x[k+12]+0x6ed9eba1, 15)
		}
		a, b, c, d = a+aa, b+bb, c+cc, d+dd
	}
	var out [16]byte
	binary.LittleEndian.PutUint32(out[0:], a)
	binary.LittleEndian.PutUint32(out[4:], b)
	binary.LittleEndian.PutUint32(out[8:], c)
	binary.LittleEndian.PutUint32(out[12:], d)
	return out
}
