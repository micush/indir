package core

import (
	"errors"
	"fmt"
	"math"
	"regexp"
	"strings"
	"time"
)

// BillingConfig is the "billing" block of the shared settings: the bills of Configure ▸ Billing.  A bill is one or more interfaces
// whose traffic is added up and charged for, by the 95th percentile of the five-minute averages (the way transit and colocation
// are sold) or by the data moved (a quota).  The report is Monitor ▸ Billing (internal/nms/billing.go).
type BillingConfig struct {
	Bills []Bill `json:"bills,omitempty"`
}

// Bill is one charge.
type Bill struct {
	ID       string       `json:"id"`                 // what the figures are kept under: made from the name when left out, never changed afterwards
	Name     string       `json:"name"`               // "ACME transit", "Rack 14 uplink"
	Customer string       `json:"customer,omitempty"` // who is charged
	Members  []BillMember `json:"members"`            // the interfaces whose traffic is added up
	Tag      string       `json:"tag,omitempty"`      // every interface of any device that carries this tag counts too (Interfaces tab ▸ Tags)
	Kind     string       `json:"kind,omitempty"`     // "95th" (the default) or "transfer"
	// Method says which traffic counts at each five minutes: "max" (the greater of in and out: the usual way), "sum" (in plus out), "in"
	// or "out".  A transfer bill counts the data moved the same way (max is read as sum there).
	Method     string  `json:"method,omitempty"`
	CommitMbps float64 `json:"commit_mbps,omitempty"` // 95th: the rate the fee pays for; only what is above it is charged by PerMbps
	QuotaGB    float64 `json:"quota_gb,omitempty"`    // transfer: the data the fee pays for; only what is above it is charged by PerGB
	Fee        float64 `json:"fee,omitempty"`         // charged every period
	PerMbps    float64 `json:"per_mbps,omitempty"`    // 95th: for each Mb/s above the commit (all of it when there is no commit)
	PerGB      float64 `json:"per_gb,omitempty"`      // transfer: for each GB above the quota
	Currency   string  `json:"currency,omitempty"`    // shown beside the amounts ("USD", "€"); no conversion is done
	PeriodDay  int     `json:"period_day,omitempty"`  // the day of the month (UTC) a period starts on, 1 to 28; 0 is the 1st
}

// BillMember is one interface of one device.
type BillMember struct {
	Device    string `json:"device"`
	Interface string `json:"interface"` // its name as the device calls it (Gi1/0/1)
}

const (
	maxBills       = 500
	maxBillMembers = 64
)

var (
	billIDRE   = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,39}$`)
	billDevRE  = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,63}$`)
	billSlugRE = regexp.MustCompile(`[^a-z0-9]+`)
)

// Validate checks the bills and gives each its ID.  An empty bill (nothing filled in) is dropped.
func (c *BillingConfig) Validate() error {
	var out []Bill
	seen := map[string]bool{}
	for _, b := range c.Bills {
		b.Name, b.Customer, b.Currency = strings.TrimSpace(b.Name), strings.TrimSpace(b.Customer), strings.TrimSpace(b.Currency)
		var ms []BillMember
		for _, m := range b.Members {
			m.Device, m.Interface = strings.TrimSpace(m.Device), strings.TrimSpace(m.Interface)
			if m.Device == "" && m.Interface == "" {
				continue
			}
			ms = append(ms, m)
		}
		b.Members = ms
		b.Tag = strings.TrimSpace(b.Tag)
		if len(b.Tag) > 40 {
			return fmt.Errorf("billing: the tag of %q is too long (40 characters at most)", b.Name)
		}
		if b.Name == "" && len(b.Members) == 0 && b.Customer == "" && b.Tag == "" {
			continue
		}
		if err := b.check(); err != nil {
			return err
		}
		out = append(out, b)
	}
	if len(out) > maxBills {
		return fmt.Errorf("billing: at most %d bills", maxBills)
	}
	for i := range out {
		if out[i].ID == "" {
			out[i].ID = uniqueBillID(out[i].Name, out, seen)
		}
		if !billIDRE.MatchString(out[i].ID) {
			return fmt.Errorf("billing: %q is not a bill ID (lower case letters, digits and dashes)", out[i].ID)
		}
		if seen[out[i].ID] {
			return fmt.Errorf("billing: two bills have the ID %q", out[i].ID)
		}
		seen[out[i].ID] = true
	}
	c.Bills = out
	return nil
}

// uniqueBillID makes an ID from a name that none of the bills (with an ID already) or the IDs given out have.
func uniqueBillID(name string, bills []Bill, given map[string]bool) string {
	base := strings.Trim(billSlugRE.ReplaceAllString(strings.ToLower(name), "-"), "-")
	if base == "" {
		base = "bill"
	}
	if len(base) > 32 {
		base = strings.Trim(base[:32], "-")
	}
	used := func(id string) bool {
		if given[id] {
			return true
		}
		for _, b := range bills {
			if b.ID == id {
				return true
			}
		}
		return false
	}
	id := base
	for n := 2; used(id); n++ {
		id = fmt.Sprintf("%s-%d", base, n)
	}
	return id
}

func (b *Bill) check() error {
	if b.Name == "" {
		return errors.New("billing: every bill needs a name")
	}
	if len(b.Name) > 100 || len(b.Customer) > 100 || len(b.Currency) > 8 {
		return fmt.Errorf("billing %q: the name and the customer are 100 characters at most, the currency 8", b.Name)
	}
	if len(b.Members) == 0 {
		return fmt.Errorf("billing %q: it needs at least one interface", b.Name)
	}
	if len(b.Members) > maxBillMembers {
		return fmt.Errorf("billing %q: at most %d interfaces", b.Name, maxBillMembers)
	}
	have := map[BillMember]bool{}
	for _, m := range b.Members {
		if !billDevRE.MatchString(m.Device) || m.Interface == "" || len(m.Interface) > 128 || strings.ContainsAny(m.Interface, "\x00\r\n") {
			return fmt.Errorf("billing %q: %q on %q is not a device and an interface", b.Name, m.Interface, m.Device)
		}
		if have[m] {
			return fmt.Errorf("billing %q: %s %s is listed twice", b.Name, m.Device, m.Interface)
		}
		have[m] = true
	}
	switch b.Kind {
	case "", "95th":
		b.Kind = ""
	case "transfer":
	default:
		return fmt.Errorf("billing %q: kind is 95th or transfer", b.Name)
	}
	switch b.Method {
	case "", "max":
		b.Method = ""
	case "sum", "in", "out":
	default:
		return fmt.Errorf("billing %q: method is max, sum, in or out", b.Name)
	}
	if b.Kind == "transfer" && b.Method == "" {
		b.Method = "sum"
	}
	for _, v := range []float64{b.CommitMbps, b.QuotaGB, b.Fee, b.PerMbps, b.PerGB} {
		if v < 0 || math.IsNaN(v) || math.IsInf(v, 0) || v > 1e12 {
			return fmt.Errorf("billing %q: the amounts are numbers of 0 or more", b.Name)
		}
	}
	if b.PeriodDay < 0 || b.PeriodDay > 28 {
		return fmt.Errorf("billing %q: the period starts on a day from 1 to 28", b.Name)
	}
	if b.PeriodDay == 1 {
		b.PeriodDay = 0
	}
	return nil
}

// StartDay is the day of the month a period starts on.
func (b Bill) StartDay() int {
	if b.PeriodDay < 1 {
		return 1
	}
	return b.PeriodDay
}

// Period is the billing period that began ago periods before the current one (0 is the one that holds now), in UTC: from is its
// first second and to the first second of the next period.
func (b Bill) Period(now time.Time, ago int) (from, to time.Time) {
	now = now.UTC()
	y, m := now.Year(), now.Month()
	if now.Day() < b.StartDay() {
		m--
	}
	m -= time.Month(ago)
	from = time.Date(y, m, b.StartDay(), 0, 0, 0, 0, time.UTC)
	to = time.Date(y, m+1, b.StartDay(), 0, 0, 0, 0, time.UTC)
	return from, to
}
