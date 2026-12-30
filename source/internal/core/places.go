package core

import (
	"bufio"
	"bytes"
	"compress/gzip"
	_ "embed"
	"math"
	"sort"
	"strconv"
	"strings"
	"unicode"
)

// Where an address is, to the town: the latitude and longitude of a gateway from the address typed for it (Topology ▸ Map).  It is
// looked up in a list the program carries, so no address leaves the network and it works without the internet.  The map cannot show
// more than the town anyway.
//
// places.gz is made from GeoNames (geonames.org, CC BY 4.0): the towns of about 1000 people and more, the regions and the countries.
// It is read when somebody asks and not kept in memory.

//go:embed places.gz
var placesGz []byte

// Place is a town an address may be in.
type Place struct {
	Name    string  `json:"name"`
	Region  string  `json:"region,omitempty"`
	Country string  `json:"country"`
	Lat     float64 `json:"latitude"`
	Lon     float64 `json:"longitude"`
	score   float64
}

// Label is the place in words: "Phoenix, Arizona, United States".
func (p Place) Label() string {
	l := []string{p.Name}
	if p.Region != "" && p.Region != p.Name {
		l = append(l, p.Region)
	}
	return strings.Join(append(l, p.Country), ", ")
}

var placeLetters = func() map[rune]string {
	m := map[rune]string{'ß': "ss", 'æ': "ae", 'œ': "oe", 'þ': "th", 'ð': "d", 'ø': "o", 'ł': "l", 'đ': "d", 'ı': "i", 'ħ': "h"}
	for to, from := range map[string]string{"a": "àáâãäåāăąạảấầẩẫậắằẳẵặ", "c": "çćĉċč", "d": "ď", "e": "èéêëēĕėęěẹẻẽếềểễệ", "g": "ĝğġģ", "h": "ĥḩḥ", "i": "ìíîïĩīĭįỉị", "j": "ĵ", "k": "ķ", "l": "ĺļľ",
		"n": "ñńņňṇ", "o": "òóôõöōŏőơọỏốồổỗộớờởỡợ", "r": "ŕŗř", "s": "śŝşšșṣ", "t": "ţťțṭ", "u": "ùúûüũūŭůűųưụủứừửữự", "w": "ŵ", "y": "ýÿŷỳỵỷỹ", "z": "źżžẕ"} {
		for _, r := range from {
			m[r] = to
		}
	}
	return m
}()

// placeFold is a name as it is compared: small letters without accents, words apart by one space.
func placeFold(s string) string {
	var b strings.Builder
	gap := false
	for _, r := range strings.ToLower(s) {
		t := ""
		switch {
		case r < 128 && (r >= 'a' && r <= 'z' || r >= '0' && r <= '9'):
			t = string(r)
		case r == '\'' || r == '’' || r == '`' || r == '.' || unicode.Is(unicode.Mn, r): // St. John's: st johns
			continue
		default:
			if t = placeLetters[r]; t == "" && unicode.IsLetter(r) {
				t = string(r)
			}
		}
		if t == "" {
			gap = true
			continue
		}
		if gap && b.Len() > 0 {
			b.WriteByte(' ')
		}
		gap = false
		b.WriteString(t)
	}
	return b.String()
}

// what people write → the name in the list
var placeAlso = map[string]string{"new york": "new york city", "nyc": "new york city", "munchen": "munich", "muenchen": "munich", "wien": "vienna", "praha": "prague", "roma": "rome", "milano": "milan", "torino": "turin", "firenze": "florence", "venezia": "venice",
	"napoli": "naples", "genova": "genoa", "lisboa": "lisbon", "moskva": "moscow", "warszawa": "warsaw", "kobenhavn": "copenhagen", "goteborg": "gothenburg", "geneve": "geneva", "genf": "geneva", "zuerich": "zurich", "bruxelles": "brussels", "brussel": "brussels", "antwerpen": "antwerp",
	"den haag": "the hague", "nurnberg": "nuremberg", "nuernberg": "nuremberg", "cologne": "koln", "koeln": "koln", "duesseldorf": "dusseldorf", "athina": "athens", "bucuresti": "bucharest", "beograd": "belgrade", "bangalore": "bengaluru", "bombay": "mumbai", "madras": "chennai", "calcutta": "kolkata", "gurgaon": "gurugram", "kiev": "kyiv", "saigon": "ho chi minh city", "sofiya": "sofia"}

var placeCountryAlso = map[string]string{"usa": "US", "us": "US", "united states of america": "US", "america": "US", "uk": "GB", "great britain": "GB", "britain": "GB", "deutschland": "DE", "osterreich": "AT", "schweiz": "CH", "suisse": "CH", "italia": "IT", "espana": "ES", "nederland": "NL", "holland": "NL", "the netherlands": "NL",
	"belgie": "BE", "belgique": "BE", "brasil": "BR", "polska": "PL", "danmark": "DK", "sverige": "SE", "norge": "NO", "suomi": "FI", "eire": "IE", "czech republic": "CZ", "turkey": "TR", "uae": "AE", "south korea": "KR", "korea": "KR", "hong kong": "HK", "republic of ireland": "IE"}

// the short names of regions GeoNames numbers (those of the USA are its own)
var placeRegionAlso = map[string]string{"on": "CA\t08", "qc": "CA\t10", "bc": "CA\t02", "ab": "CA\t01", "mb": "CA\t03", "sk": "CA\t11", "ns": "CA\t07", "nb": "CA\t04", "nl": "CA\t05", "pe": "CA\t09",
	"nsw": "AU\t02", "vic": "AU\t07", "qld": "AU\t04", "wa": "AU\t08", "sa": "AU\t05", "tas": "AU\t06", "act": "AU\t01", "nt": "AU\t03"}

func placeWords(s string) map[string]bool {
	m := map[string]bool{}
	for _, w := range strings.Fields(s) {
		m[w] = true
	}
	return m
}

var (
	streetAfter  = placeWords("st street rd road ave avenue av blvd boulevard ln lane dr drive way hwy highway pkwy parkway ct court pl place sq square ter terrace cres crescent row quay close strasse str weg platz allee straat laan plein gade vej gatan bulevardi")
	streetBefore = placeWords("rue via calle avenida av avenue rua ulica ul boulevard bd strada piazza place bul")
)

// FindPlaces gives the towns an address may be in, the likeliest first, at most max.
func FindPlaces(address string, most int) []Place {
	type mention struct {
		whole bool // the words stand alone between commas, but for a postal code, a region or a country
		words int
	}
	names := map[string]mention{} // every run of words of the address that may be a name
	short := map[string]bool{}    // two and three capitals: AZ, IE, NSW
	parts := strings.FieldsFunc(address, func(r rune) bool { return r == ',' || r == ';' || r == '\n' || r == '|' })
	var split [][]string
	for _, p := range parts {
		for _, w := range strings.Fields(p) {
			if t := strings.Trim(w, ".()"); len(t) >= 2 && len(t) <= 3 && t == strings.ToUpper(t) && strings.ToLower(t) != t && !strings.ContainsAny(t, "0123456789") {
				short[strings.ToLower(t)] = true
			}
		}
		var words []string
		for _, w := range strings.Fields(placeFold(p)) {
			words = append(words, w)
		}
		split = append(split, words)
	}
	add := func(s string, whole bool, n int) {
		if also := placeAlso[s]; also != "" {
			s = also
		}
		o := names[s]
		names[s] = mention{whole: whole || o.whole, words: max(n, o.words)}
	}
	for _, words := range split {
		for i := range words {
			for j := i + 1; j <= len(words) && j <= i+5; j++ {
				if strings.ContainsAny(words[j-1], "0123456789") {
					break
				}
				if j-i == 1 && streetAfter[words[i]] || j < len(words) && streetAfter[words[j]] || i > 0 && streetBefore[words[i-1]] {
					continue // Paris Street, rue de…
				}
				rest := 0 // the other words of the part that are not a number or a short name
				for k, w := range words {
					if (k < i || k >= j) && !strings.ContainsAny(w, "0123456789") && !short[w] {
						rest++
					}
				}
				add(strings.Join(words[i:j], " "), rest == 0, j-i)
			}
		}
	}
	if len(names) == 0 {
		return nil
	}

	zr, err := gzip.NewReader(bytes.NewReader(placesGz))
	if err != nil {
		return nil
	}
	countries, regions := map[string]string{}, map[string]string{}
	inCountry, inRegion := map[string]bool{}, map[string]bool{} // the ones the address names
	named := func(s string) bool { _, ok := names[s]; return ok }
	for s, c := range placeCountryAlso {
		if named(s) || short[s] {
			inCountry[c] = true
		}
	}
	for s, r := range placeRegionAlso {
		if short[s] {
			inRegion[r] = true
		}
	}
	var found []Place
	where := byte(0)
	sc := bufio.NewScanner(zr)
	for sc.Scan() {
		line := sc.Text()
		if len(line) == 1 {
			where = line[0]
			continue
		}
		f := strings.Split(line, "\t")
		switch where {
		case 'C': // code, name
			countries[f[0]] = f[1]
			if named(placeFold(f[1])) || short[strings.ToLower(f[0])] {
				inCountry[f[0]] = true
			}
		case 'R': // country, code, name
			k := f[0] + "\t" + f[1]
			regions[k] = f[2]
			if named(placeFold(f[2])) || f[0] == "US" && short[strings.ToLower(f[1])] {
				inRegion[k] = true
			}
		case 'P': // name, country, region code, latitude and longitude in hundredths, people
			m, ok := names[placeFold(f[0])]
			if !ok || len(f) != 6 {
				continue
			}
			la, _ := strconv.Atoi(f[3])
			lo, _ := strconv.Atoi(f[4])
			n, _ := strconv.Atoi(f[5])
			k := f[1] + "\t" + f[2]
			score := math.Log10(float64(n)+10) + float64(m.words)
			if m.whole {
				score += 4
			}
			r, c := inRegion[k], inCountry[f[1]]
			if r {
				score += 8
			}
			if c {
				score += 6
			}
			if !r && !c && len(inRegion)+len(inCountry) > 0 {
				score -= 8 // the address says it is somewhere else
			}
			found = append(found, Place{Name: f[0], Region: regions[k], Country: countries[f[1]], Lat: float64(la) / 100, Lon: float64(lo) / 100, score: score})
		}
	}
	sort.SliceStable(found, func(i, j int) bool { return found[i].score > found[j].score })
	out := []Place{}
	for _, p := range found {
		if p.score < 4 || len(out) == most {
			break
		}
		out = append(out, p)
	}
	return out
}

// PlaceGateways fills in the coordinates of the gateways that have an address: when there are none yet, and when the address was
// changed and the coordinates were not.  Coordinates somebody typed stay.  An address whose town is not in the list changes nothing.
func PlaceGateways(cur, dc *DaemonConfig) {
	was := map[int]GroupConfig{}
	if cur != nil {
		for _, g := range cur.Groups {
			was[g.GroupID] = g
		}
	}
	same := func(a, b *float64) bool { return a == nil && b == nil || a != nil && b != nil && *a == *b }
	for i := range dc.Groups {
		g := &dc.Groups[i]
		if g.Address == "" {
			continue
		}
		old, had := was[g.GroupID]
		moved := had && old.Address != "" && old.Address != g.Address && same(old.Latitude, g.Latitude) && same(old.Longitude, g.Longitude)
		if g.Latitude != nil && g.Longitude != nil && !moved {
			continue
		}
		if l := FindPlaces(g.Address, 1); len(l) > 0 {
			g.Latitude, g.Longitude = copyFloat(&l[0].Lat), copyFloat(&l[0].Lon)
		}
	}
}
