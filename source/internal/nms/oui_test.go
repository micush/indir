package nms

import "testing"

func TestLookupOUI(t *testing.T) {
	for _, in := range []string{"10:e9:92:00:00:01", "10-E9-92-00-00-01", "10e9.9200.0001", "10E992"} {
		i, ok := LookupOUI(in)
		if !ok || i.Vendor != "INGRAM MICRO SERVICES" || i.Random {
			t.Errorf("%s: %+v %v", in, i, ok)
		}
	}
	if i, _ := LookupOUI("10e9.9200.0001"); i.MAC != "10:e9:92:00:00:01" {
		t.Errorf("mac written %q", i.MAC)
	}
	if i, ok := LookupOUI("da:a1:19:00:00:01"); !ok || !i.Random || i.Vendor != "" {
		t.Errorf("locally administered: %+v", i)
	}
	if i, _ := LookupOUI("01:00:5e:00:00:01"); !i.Multicast {
		t.Error("multicast not seen")
	}
	for _, in := range []string{"", "zz:zz:zz", "10:e9", "192.168.0.1x"} {
		if _, ok := LookupOUI(in); ok {
			t.Errorf("%q accepted", in)
		}
	}
}
