package core

import "testing"

func TestFindPlaces(t *testing.T) {
	for _, x := range [][2]string{
		{"Phoenix", "Phoenix, Arizona, United States"},
		{"615 N 48th St, Phoenix, AZ 85008", "Phoenix, Arizona, United States"},
		{"615 N 48th St Phoenix AZ 85008", "Phoenix, Arizona, United States"},
		{"21715 Filigree Court, Ashburn, VA 20147, USA", "Ashburn, Virginia, United States"},
		{"101 Herbert Drive\nBoydton, VA", "Boydton, Virginia, United States"},
		{"Portland", "Portland, Oregon, United States"},
		{"Portland, Maine", "Portland, Maine, United States"},
		{"Portland, ME 04101", "Portland, Maine, United States"},
		{"Dublin 24, Ireland", "Dublin, Leinster, Ireland"},
		{"12 Paris Street, Dublin, IE", "Dublin, Leinster, Ireland"},
		{"Paris, Texas", "Paris, Texas, United States"},
		{"114 Rue Ambroise Croizat, 93200 Saint-Denis, France", "Saint-Denis, Île-de-France, France"},
		{"1784 Sofia, Bulgaria", "Sofia, Sofia-Capital, Bulgaria"},
		{"80331 München, Deutschland", "Munich, Bavaria, Germany"},
		{"60 Hudson Street, New York, NY 10013", "New York City, New York, United States"},
		{"Sector 62, Noida, Uttar Pradesh 201309, India", "Noida, Uttar Pradesh, India"},
		{"New Delhi, India", "New Delhi, Delhi, India"},
		{"151 Front St W, Toronto, ON M5J 2N1", "Toronto, Ontario, Canada"},
		{"Sydney NSW 2000", "Sydney, New South Wales, Australia"},
		{"London", "London, England, United Kingdom"},
		{"athlone", "Athlone, Leinster, Ireland"},
	} {
		l := FindPlaces(x[0], 3)
		if len(l) == 0 {
			t.Errorf("%q: nothing", x[0])
		} else if l[0].Label() != x[1] {
			t.Errorf("%q: %s, want %s", x[0], l[0].Label(), x[1])
		}
	}
	for _, s := range []string{"", "12345", "Rack 4, room 2", "zzqqx", "12 Paris Street"} {
		if l := FindPlaces(s, 3); len(l) != 0 {
			t.Errorf("%q: %s", s, l[0].Label())
		}
	}
	if p := FindPlaces("Sofia, Bulgaria", 1)[0]; p.Lat != 42.7 || p.Lon != 23.32 {
		t.Errorf("%v", p)
	}
}

func TestPlaceGateways(t *testing.T) {
	f := func(v float64) *float64 { return &v }
	conf := func(addr string, lat, lon *float64) *DaemonConfig {
		dc := NewDaemonConfig()
		g := DefaultGroup()
		g.GroupID, g.Address, g.Latitude, g.Longitude = 9, addr, lat, lon
		dc.Groups = []GroupConfig{g}
		return dc
	}
	at := func(dc *DaemonConfig) float64 {
		if dc.Groups[0].Latitude == nil {
			return 999
		}
		return *dc.Groups[0].Latitude
	}
	for i, x := range []struct {
		cur, dc *DaemonConfig
		want    float64
	}{
		{nil, conf("Sofia, Bulgaria", nil, nil), 42.7},                                                // new
		{nil, conf("Sofia, Bulgaria", f(1), f(2)), 1},                                                 // typed by hand
		{conf("Sofia, Bulgaria", f(42.7), f(23.32)), conf("Paris, France", f(42.7), f(23.32)), 48.85}, // moved
		{conf("Sofia, Bulgaria", f(42.7), f(23.32)), conf("Sofia, Bulgaria", f(5), f(6)), 5},          // corrected by hand
		{conf("", f(5), f(6)), conf("Sofia, Bulgaria", f(5), f(6)), 5},                                // an address for coordinates that were typed
		{nil, conf("Rack 4", nil, nil), 999},                                                          // not found
		{conf("Sofia, Bulgaria", f(42.7), f(23.32)), conf("", f(42.7), f(23.32)), 42.7},               // the address taken away
	} {
		PlaceGateways(x.cur, x.dc)
		if v := at(x.dc); v < x.want-0.011 || v > x.want+0.011 {
			t.Errorf("%d: %v, want %v", i, v, x.want)
		}
	}
}

func BenchmarkFindPlaces(b *testing.B) {
	for i := 0; i < b.N; i++ {
		FindPlaces("615 N 48th St, Phoenix, AZ 85008", 3)
	}
}
