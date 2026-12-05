package nms

import (
	"bufio"
	"bytes"
	"compress/gzip"
	_ "embed"
	"strings"
	"sync"
)

// The manufacturer of a MAC address, from the first three bytes (the OUI) in the IEEE's registry of 24-bit assignments.  The list is
// built into the program (oui.tsv.gz: "AABBCC<TAB>Name", from the registry as of early 2024), so it needs no network.  Newer
// assignments, and the 28- and 36-bit blocks that share one OUI between several makers, are not in it.

//go:embed oui.tsv.gz
var ouiGz []byte

var (
	ouiOnce sync.Once
	ouiMap  map[string]string
)

func ouiLoad() {
	ouiMap = map[string]string{}
	zr, err := gzip.NewReader(bytes.NewReader(ouiGz))
	if err != nil {
		return
	}
	sc := bufio.NewScanner(zr)
	for sc.Scan() {
		if k, v, ok := strings.Cut(sc.Text(), "\t"); ok {
			ouiMap[k] = v
		}
	}
}

// OUIInfo says who made the interface behind a MAC address (any common way of writing one).  Random is true when the address is
// locally administered (the second-lowest bit of its first byte): phones and laptops make these up per network, and no
// manufacturer is behind them.  Multicast is true for a group address.
type OUIInfo struct {
	MAC       string `json:"mac"` // aa:bb:cc:dd:ee:ff
	Vendor    string `json:"vendor,omitempty"`
	Random    bool   `json:"random,omitempty"`
	Multicast bool   `json:"multicast,omitempty"`
}

// LookupOUI returns ok=false when the text is not a MAC address of at least the first three bytes.
func LookupOUI(text string) (OUIInfo, bool) {
	var db strings.Builder
	for _, c := range strings.ToUpper(strings.TrimSpace(text)) {
		switch {
		case c == ':' || c == '.' || c == '-':
		case (c >= '0' && c <= '9') || (c >= 'A' && c <= 'F'):
			db.WriteRune(c)
		default:
			return OUIInfo{}, false
		}
	}
	d := db.String()
	if len(d) < 6 || len(d) > 12 {
		return OUIInfo{}, false
	}
	var first byte
	for _, c := range d[:2] {
		first = first<<4 | byte(strings.IndexRune("0123456789ABCDEF", c))
	}
	info := OUIInfo{Random: first&2 != 0, Multicast: first&1 != 0}
	var b strings.Builder
	for i := 0; i+1 < len(d); i += 2 {
		if i > 0 {
			b.WriteByte(':')
		}
		b.WriteString(strings.ToLower(d[i : i+2]))
	}
	info.MAC = b.String()
	ouiOnce.Do(ouiLoad)
	if !info.Random {
		info.Vendor = ouiMap[d[:6]]
	}
	return info, true
}
