package core

import (
	"strings"
	"testing"
	"time"
)

func TestBillingValidate(t *testing.T) {
	c := &BillingConfig{Bills: []Bill{
		{Name: " ACME transit ", Members: []BillMember{{Device: "edge1", Interface: "Te0/0/1"}, {}}},
		{Name: "ACME transit", Kind: "transfer", Members: []BillMember{{Device: "edge2", Interface: "Gi1"}}, PeriodDay: 1},
		{},
	}}
	if err := c.Validate(); err != nil {
		t.Fatal(err)
	}
	if len(c.Bills) != 2 || c.Bills[0].ID != "acme-transit" || c.Bills[1].ID != "acme-transit-2" {
		t.Fatalf("an empty bill is dropped, and two with one name get two IDs: %+v", c.Bills)
	}
	if c.Bills[0].Name != "ACME transit" || len(c.Bills[0].Members) != 1 {
		t.Errorf("trimmed, empty member dropped: %+v", c.Bills[0])
	}
	if c.Bills[1].Method != "sum" || c.Bills[1].PeriodDay != 0 {
		t.Errorf("a transfer bill counts both ways, day 1 is the default: %+v", c.Bills[1])
	}
	// saved again, the IDs stay
	if err := c.Validate(); err != nil || c.Bills[1].ID != "acme-transit-2" {
		t.Errorf("again: %v %+v", err, c.Bills)
	}
	for name, b := range map[string]Bill{
		"no name":      {Members: []BillMember{{Device: "a", Interface: "b"}}},
		"no member":    {Name: "x"},
		"bad device":   {Name: "x", Members: []BillMember{{Device: "../etc", Interface: "b"}}},
		"no interface": {Name: "x", Members: []BillMember{{Device: "a"}}},
		"twice":        {Name: "x", Members: []BillMember{{Device: "a", Interface: "b"}, {Device: "a", Interface: "b"}}},
		"kind":         {Name: "x", Kind: "flat", Members: []BillMember{{Device: "a", Interface: "b"}}},
		"method":       {Name: "x", Method: "min", Members: []BillMember{{Device: "a", Interface: "b"}}},
		"negative":     {Name: "x", Fee: -1, Members: []BillMember{{Device: "a", Interface: "b"}}},
		"day":          {Name: "x", PeriodDay: 29, Members: []BillMember{{Device: "a", Interface: "b"}}},
		"id":           {ID: "Bad ID", Name: "x", Members: []BillMember{{Device: "a", Interface: "b"}}},
	} {
		if err := (&BillingConfig{Bills: []Bill{b}}).Validate(); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
	dup := &BillingConfig{Bills: []Bill{{ID: "a", Name: "x", Members: []BillMember{{Device: "a", Interface: "b"}}}, {ID: "a", Name: "y", Members: []BillMember{{Device: "a", Interface: "b"}}}}}
	if err := dup.Validate(); err == nil || !strings.Contains(err.Error(), "two bills") {
		t.Errorf("the same ID twice: %v", err)
	}
}

func TestBillPeriod(t *testing.T) {
	at := func(s string) time.Time { x, _ := time.Parse("2006-01-02 15:04", s); return x }
	b := Bill{}
	f, e := b.Period(at("2026-12-05 10:00"), 0)
	if !f.Equal(at("2026-12-01 00:00")) || !e.Equal(at("2027-01-01 00:00")) {
		t.Errorf("calendar month: %v %v", f, e)
	}
	f, e = b.Period(at("2026-01-15 10:00"), 1)
	if !f.Equal(at("2025-12-01 00:00")) || !e.Equal(at("2026-01-01 00:00")) {
		t.Errorf("the one before, across a year: %v %v", f, e)
	}
	b.PeriodDay = 15
	f, e = b.Period(at("2026-12-05 10:00"), 0)
	if !f.Equal(at("2026-11-15 00:00")) || !e.Equal(at("2026-12-15 00:00")) {
		t.Errorf("a period that began last month: %v %v", f, e)
	}
	f, e = b.Period(at("2026-12-15 00:00"), 0)
	if !f.Equal(at("2026-12-15 00:00")) || !e.Equal(at("2027-01-15 00:00")) {
		t.Errorf("on the day: %v %v", f, e)
	}
	f, _ = b.Period(at("2026-03-02 00:00"), 3)
	if !f.Equal(at("2025-11-15 00:00")) {
		t.Errorf("three before: %v", f)
	}
}
