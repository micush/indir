package web

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"sync"

	"indir/internal/nms"
)

// The device list is asked for every ten seconds, and in that time a few of its devices were polled: a page that says which list it
// has (have=TOKEN) is sent only the rows that are not in it.  The token stands for the rows' content; what each recent one was made of
// is kept here, and a page with a token that is not (another node, a restart) is sent the whole list.
const devTokensKept = 32

type devList struct {
	names []string
	rows  map[string][8]byte // each device's row, as a sum of it
}

type devTokens struct {
	mu    sync.Mutex
	m     map[string]*devList
	order []string // oldest first
}

func (t *devTokens) get(tok string) *devList {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.m[tok]
}

func (t *devTokens) put(tok string, l *devList) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.m == nil {
		t.m = map[string]*devList{}
	}
	if t.m[tok] != nil { // in use: the last to be forgotten
		for i, x := range t.order {
			if x == tok {
				t.order = append(t.order[:i:i], t.order[i+1:]...)
				break
			}
		}
	}
	t.m[tok] = l
	t.order = append(t.order, tok)
	for len(t.order) > devTokensKept {
		delete(t.m, t.order[0])
		t.order = t.order[1:]
	}
}

// devicesAnswer adds the devices to the answer: the token of the list, and either every row ("devices") or, to a page whose list is known
// here and holds the same devices in the same order, the rows that changed ("base", the token it has, and "changed").
func (t *devTokens) devicesAnswer(out map[string]any, devs []nms.DeviceRow, have string) error {
	l := &devList{names: make([]string, len(devs)), rows: make(map[string][8]byte, len(devs))}
	raw := make([]json.RawMessage, len(devs))
	all := sha256.New()
	for i, d := range devs {
		b, err := json.Marshal(d)
		if err != nil {
			return err
		}
		sum := sha256.Sum256(b)
		raw[i], l.names[i] = b, d.Name
		l.rows[d.Name] = [8]byte(sum[:8])
		all.Write(sum[:])
	}
	tok := hex.EncodeToString(all.Sum(nil)[:12])
	base := t.get(have)
	t.put(tok, l)
	out["tok"] = tok
	if base == nil || !sameNames(base.names, l.names) {
		out["devices"] = raw
		return nil
	}
	changed := []json.RawMessage{}
	for i, n := range l.names {
		if base.rows[n] != l.rows[n] {
			changed = append(changed, raw[i])
		}
	}
	out["base"], out["changed"] = have, changed
	return nil
}

func sameNames(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}
