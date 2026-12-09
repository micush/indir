package nms

import (
	"bytes"
	"encoding/json"
)

// IfCounters is a sample's interface counters, by interface name: ten numbers each.  It reads its own JSON, which is most of what
// a day's file holds (every interface of a switch in every line) and what a chart of a week spends its time on; encoding/json
// takes ten times as long for it.  Anything the plain reader does not expect (an escaped name, a number with a fraction) goes to
// encoding/json, so what is read is the same.
type IfCounters map[string][10]int64

func (m *IfCounters) UnmarshalJSON(b []byte) error {
	if out, end, ok := fastIf(b, nil); ok && len(bytes.TrimSpace(b[end:])) == 0 {
		*m = out
		return nil
	}
	var plain map[string][10]int64
	if err := json.Unmarshal(b, &plain); err != nil {
		return err
	}
	*m = plain
	return nil
}

// fastIf reads the object at the start of b (after blanks) and says where it ends.
func fastIf(b []byte, in *ifIntern) (IfCounters, int, bool) {
	i, n := 0, len(b)
	skip := func() {
		for i < n && (b[i] == ' ' || b[i] == '\n' || b[i] == '\t' || b[i] == '\r') {
			i++
		}
	}
	skip()
	if i >= n || b[i] != '{' {
		return nil, 0, false // null and the like: the plain reader
	}
	i++
	var out IfCounters
	if !in.skipping() {
		out = make(IfCounters, in.size())
	}
	skip()
	if i < n && b[i] == '}' {
		return out, i + 1, true
	}
	for {
		skip()
		if i >= n || b[i] != '"' {
			return nil, 0, false
		}
		i++
		s := i
		for i < n && b[i] != '"' {
			if b[i] == '\\' || b[i] < 0x20 {
				return nil, 0, false
			}
			i++
		}
		if i >= n {
			return nil, 0, false
		}
		var key string
		if !in.skipping() {
			key = in.key(b[s:i])
		}
		i++
		skip()
		if i >= n || b[i] != ':' {
			return nil, 0, false
		}
		i++
		skip()
		if i >= n || b[i] != '[' {
			return nil, 0, false
		}
		i++
		var v [10]int64
		for k := 0; k < 10; k++ {
			skip()
			neg := false
			if i < n && b[i] == '-' {
				neg = true
				i++
			}
			s := i
			var x int64
			for i < n && b[i] >= '0' && b[i] <= '9' {
				if i-s > 17 {
					return nil, 0, false
				}
				x = x*10 + int64(b[i]-'0')
				i++
			}
			if i == s {
				return nil, 0, false
			}
			if neg {
				x = -x
			}
			v[k] = x
			skip()
			if i >= n {
				return nil, 0, false
			}
			if k < 9 {
				if b[i] != ',' {
					return nil, 0, false // fewer than ten, or a fraction or exponent: the plain reader
				}
				i++
			}
		}
		if b[i] != ']' {
			return nil, 0, false
		}
		i++
		if !in.skipping() {
			out[key] = v
			if in != nil && len(out) > in.n {
				in.n = len(out)
			}
		}
		skip()
		if i >= n {
			return nil, 0, false
		}
		if b[i] == ',' {
			i++
			continue
		}
		if b[i] == '}' {
			return out, i + 1, true
		}
		return nil, 0, false
	}
}

// splitIf takes the interface counters out of a sample's line as Append wrote it ({"t":N,"n":"node","if":{...},...): the counters
// are read by fastIf and the rest of the line (short) is left for encoding/json, which would otherwise read the whole line twice.
// It says false for any line that does not begin that way.
func splitIf(line []byte, in *ifIntern) (rest []byte, m IfCounters, ok bool) {
	i := 5 // {"t":
	if !bytes.HasPrefix(line, []byte(`{"t":`)) {
		return nil, nil, false
	}
	for i < len(line) && (line[i] >= '0' && line[i] <= '9' || line[i] == '-') {
		i++
	}
	if bytes.HasPrefix(line[i:], []byte(`,"n":"`)) {
		i += 6
		for i < len(line) && line[i] != '"' {
			if line[i] == '\\' {
				return nil, nil, false
			}
			i++
		}
		i++
	}
	const tag = `,"if":`
	if !bytes.HasPrefix(line[i:], []byte(tag)) {
		return nil, nil, false
	}
	start := i
	m, end, ok := fastIf(line[i+len(tag):], in)
	if !ok {
		return nil, nil, false
	}
	end += i + len(tag)
	rest = make([]byte, 0, len(line)-(end-start))
	rest = append(append(rest, line[:start]...), line[end:]...)
	return rest, m, true
}

// ifIntern gives the same string for the same interface name across the lines of a file (a week of one device is 10 000 lines of
// the same fifty names) and remembers how many names a line had.  A nil one reads without.
type ifIntern struct {
	names map[string]string
	n     int
	skip  bool // the counters are passed over, not kept (what is returned is empty)
}

func (in *ifIntern) key(b []byte) string {
	if in == nil {
		return string(b)
	}
	if s, ok := in.names[string(b)]; ok {
		return s
	}
	if in.names == nil {
		in.names = map[string]string{}
	}
	s := string(b)
	if len(in.names) < 4096 {
		in.names[s] = s
	}
	return s
}

func (in *ifIntern) size() int {
	if in == nil {
		return 0
	}
	return in.n
}

func (in *ifIntern) skipping() bool { return in != nil && in.skip }
