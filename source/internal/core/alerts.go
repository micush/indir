package core

import (
	"errors"
	"fmt"
	"math"
	"net"
	"net/mail"
	"net/url"
	"strconv"
	"strings"
)

const AlertHistLen = 100

// AlertsConfig is the "alerts" block of the shared settings.
type AlertsConfig struct {
	Webhook     string               `json:"webhook,omitempty"`      // the one webhook of before the list: moved into Webhooks when saved
	Webhooks    []AlertWebhook       `json:"webhooks,omitempty"`     // each gets a JSON POST for every opened and resolved alert
	Email       *AlertEmail          `json:"email,omitempty"`        // mail sent for every opened and resolved alert (alerts_mail.go)
	RepeatHours int                  `json:"repeat_hours,omitempty"` // tell again this often while an alert stays open and unacknowledged; 0 = never
	Rules       map[string]AlertRule `json:"rules,omitempty"`        // by rule id; a rule that is not here, or a field left out, has its default
}

// AlertWebhook is one place that alerts are posted to.
type AlertWebhook struct {
	Name        string `json:"name,omitempty"`         // what the person calls it (the chat room, the ticket system)
	URL         string `json:"url"`                    // http:// or https://
	MinSeverity string `json:"min_severity,omitempty"` // info (the default: every alert), warning or critical: this severe or worse
	Insecure    bool   `json:"insecure,omitempty"`     // do not check the server's certificate
}

// Hooks are the webhooks to post to: the list, or the single address of before it.
func (c *AlertsConfig) Hooks() []AlertWebhook {
	if c == nil {
		return nil
	}
	if len(c.Webhooks) == 0 && c.Webhook != "" {
		return []AlertWebhook{{Name: "Webhook", URL: c.Webhook}}
	}
	return c.Webhooks
}

// SeverityOK says that an alert of this severity is posted to the webhook.
func (w AlertWebhook) SeverityOK(sev string) bool { return alertSeverityOK(sev, w.MinSeverity) }

// Check tidies the webhook and says whether it can be posted to.
func (w *AlertWebhook) Check() error {
	w.URL, w.Name = strings.TrimSpace(w.URL), strings.TrimSpace(w.Name)
	if w.MinSeverity == "info" {
		w.MinSeverity = ""
	}
	u, err := url.Parse(w.URL)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return errors.New("alerts: a webhook must be an http:// or https:// address")
	}
	if len(w.URL) > 2000 {
		return errors.New("alerts: the webhook address is too long")
	}
	if len(w.Name) > 64 || strings.ContainsAny(w.Name, "\r\n") {
		return errors.New("alerts: a webhook's name is up to 64 characters")
	}
	if w.MinSeverity != "" && !ContainsStr(AlertSeverities, w.MinSeverity) {
		return errors.New("alerts: the webhook severity is info, warning or critical")
	}
	return nil
}

func alertSeverityOK(sev, min string) bool {
	rank := func(s string) int {
		for i, x := range AlertSeverities {
			if x == s {
				return i
			}
		}
		return 0
	}
	return rank(sev) >= rank(min)
}

// AlertEmail is where alert mail goes and how it is sent: an SMTP server, with or without a login.
type AlertEmail struct {
	Server      string   `json:"server"`             // host or host:port (the port is 587 for starttls, 465 for tls, 25 for none)
	Security    string   `json:"security,omitempty"` // starttls (the default), tls (the connection is encrypted from the start) or none
	Username    string   `json:"username,omitempty"` // empty: no login
	Password    string   `json:"password,omitempty"`
	From        string   `json:"from"`
	To          []string `json:"to"`
	MinSeverity string   `json:"min_severity,omitempty"` // info (the default: every alert), warning or critical: this severe or worse
	Insecure    bool     `json:"insecure,omitempty"`     // do not check the server's certificate
}

// AlertRule is one rule's settings.  Fields left out take the rule's default.
type AlertRule struct {
	Enabled   *bool   `json:"enabled,omitempty"`
	Severity  string  `json:"severity,omitempty"`    // info, warning, critical
	Mode      string  `json:"mode,omitempty"`        // up/down rules: in_a_row, minutes or m_of_n
	After     int     `json:"after,omitempty"`       // in_a_row: checks; minutes: minutes; m_of_n: the M
	Of        int     `json:"of,omitempty"`          // m_of_n: the N
	Threshold float64 `json:"threshold,omitempty"`   // value rules
	ForMin    *int    `json:"for_minutes,omitempty"` // value rules: how long past the threshold
	ClearMode string  `json:"clear_mode,omitempty"`  // checks (good checks in a row) or minutes
	Clear     int     `json:"clear,omitempty"`
}

// alertDef is a rule of the catalog.
type alertDef struct {
	ID       string   `json:"id"`
	Title    string   `json:"title"`
	Subject  string   `json:"subject"` // what one alert is about: "upstream server", "certificate", ...
	Kind     string   `json:"kind"`    // updown or value
	Sev      string   `json:"severity"`
	On       bool     `json:"on"`              // enabled by default
	Unit     string   `json:"unit"`            // value rules: the unit of the threshold
	Below    bool     `json:"below,omitempty"` // value rules: bad when under the threshold
	Thresh   float64  `json:"threshold,omitempty"`
	ForMin   int      `json:"for_minutes,omitempty"`
	DefMode  string   `json:"-"`             // up/down rules: the counting the rule starts with (default in_a_row)
	DefAfter int      `json:"-"`             // and its number (default 3)
	Fix      []string `json:"fix,omitempty"` // the actions of the Fix menu
	Go       string   `json:"go,omitempty"`  // the page "Go to" opens
}

// ruleView is a rule with every default filled in, for the form and for the checks.
type RuleView struct {
	alertDef
	Enabled   bool    `json:"enabled"`
	Severity  string  `json:"severity_now"`
	Mode      string  `json:"mode"`
	After     int     `json:"after"`
	Of        int     `json:"of"`
	Threshold float64 `json:"threshold_now"`
	ForMinNow int     `json:"for_minutes_now"`
	ClearMode string  `json:"clear_mode"`
	Clear     int     `json:"clear"`
}

var AlertSeverities = []string{"info", "warning", "critical"}

func (c *AlertsConfig) Rule(d alertDef) RuleView {
	r := AlertRule{}
	if c != nil {
		r = c.Rules[d.ID]
	}
	v := RuleView{alertDef: d, Enabled: d.On, Severity: d.Sev, Threshold: d.Thresh, ForMinNow: d.ForMin}
	if r.Enabled != nil {
		v.Enabled = *r.Enabled
	}
	if r.Severity != "" {
		v.Severity = r.Severity
	}
	if d.Kind == "updown" {
		v.Mode, v.After, v.Of = "in_a_row", 3, 5
		if d.DefMode != "" {
			v.Mode, v.After = d.DefMode, d.DefAfter
		}
		if r.Mode != "" {
			v.Mode = r.Mode
		}
		if r.After > 0 {
			v.After = r.After
		}
		if r.Of > 0 {
			v.Of = r.Of
		}
		v.ClearMode, v.Clear = "checks", 2
	} else {
		if r.Threshold != 0 {
			v.Threshold = r.Threshold
		}
		if r.ForMin != nil {
			v.ForMinNow = *r.ForMin
		}
		v.ClearMode, v.Clear = "minutes", 5
	}
	if r.ClearMode != "" {
		v.ClearMode = r.ClearMode
	}
	if r.Clear > 0 {
		v.Clear = r.Clear
	}
	return v
}

// Validate checks the block and tidies it.
func (c *AlertsConfig) Validate() error {
	c.Webhook = strings.TrimSpace(c.Webhook)
	if c.Webhook != "" && len(c.Webhooks) == 0 { // the one address of before the list becomes its first entry
		c.Webhooks = []AlertWebhook{{Name: "Webhook", URL: c.Webhook}}
	}
	c.Webhook = ""
	var hooks []AlertWebhook
	for _, w := range c.Webhooks {
		if strings.TrimSpace(w.URL) == "" && strings.TrimSpace(w.Name) == "" {
			continue
		}
		if err := w.Check(); err != nil {
			return err
		}
		hooks = append(hooks, w)
	}
	if len(hooks) > 20 {
		return errors.New("alerts: at most 20 webhooks")
	}
	c.Webhooks = hooks
	if c.Email != nil {
		if err := c.Email.validate(); err != nil {
			return err
		}
		if c.Email.empty() {
			c.Email = nil
		}
	}
	if c.RepeatHours < 0 || c.RepeatHours > 24*30 {
		return errors.New("alerts: repeat_hours is 0 (never) to 720")
	}
	for id, r := range c.Rules {
		def, ok := AlertDefByID(id)
		if !ok {
			return fmt.Errorf("alerts: there is no rule %q", id)
		}
		if r.Severity != "" && !ContainsStr(AlertSeverities, r.Severity) {
			return fmt.Errorf("alerts: %s: severity is info, warning or critical", id)
		}
		if r.Mode != "" && r.Mode != "in_a_row" && r.Mode != "minutes" && r.Mode != "m_of_n" {
			return fmt.Errorf("alerts: %s: mode is in_a_row, minutes or m_of_n", id)
		}
		if r.ClearMode != "" && r.ClearMode != "checks" && r.ClearMode != "minutes" {
			return fmt.Errorf("alerts: %s: clear_mode is checks or minutes", id)
		}
		if r.After < 0 || r.After > 100000 || r.Of < 0 || r.Of > AlertHistLen || r.Clear < 0 || r.Clear > 100000 {
			return fmt.Errorf("alerts: %s: a count is out of range (of is at most %d)", id, AlertHistLen)
		}
		if r.Mode == "m_of_n" {
			v := c.Rule(def)
			if v.After > v.Of {
				return fmt.Errorf("alerts: %s: %d failures out of the last %d checks is not possible", id, v.After, v.Of)
			}
		}
		if math.IsNaN(r.Threshold) || math.IsInf(r.Threshold, 0) || r.Threshold < 0 {
			return fmt.Errorf("alerts: %s: the threshold is a number of 0 or more", id)
		}
		if r.ForMin != nil && (*r.ForMin < 0 || *r.ForMin > 10080) {
			return fmt.Errorf("alerts: %s: for_minutes is 0 to 10080", id)
		}
	}
	if len(c.Rules) == 0 {
		c.Rules = nil
	}
	return nil
}

func (c *AlertsConfig) clone() *AlertsConfig {
	if c == nil {
		return nil
	}
	n := *c
	n.Webhooks = append([]AlertWebhook(nil), c.Webhooks...)
	if c.Email != nil {
		e := *c.Email
		e.To = append([]string(nil), e.To...)
		n.Email = &e
	}
	if c.Rules != nil {
		n.Rules = make(map[string]AlertRule, len(c.Rules))
		for k, v := range c.Rules {
			n.Rules[k] = v
		}
	}
	return &n
}

// empty says that nothing of the mail settings is filled in (the block is dropped).
func (m *AlertEmail) empty() bool {
	return m.Server == "" && m.From == "" && len(m.To) == 0 && m.Username == "" && m.Password == ""
}

// Check tidies the settings and says whether they can be used to send mail.
func (m *AlertEmail) Check() error {
	if m.empty() {
		return errors.New("there are no mail settings to try")
	}
	return m.validate()
}

// Ready says that mail can be sent: a server, a sender and somebody to send it to.
func (m *AlertEmail) Ready() bool { return m != nil && m.Server != "" && m.From != "" && len(m.To) > 0 }

// SeverityOK says that an alert of this severity is mailed.
func (m *AlertEmail) SeverityOK(sev string) bool { return alertSeverityOK(sev, m.MinSeverity) }

func (m *AlertEmail) validate() error {
	m.Server = strings.TrimSpace(m.Server)
	m.Username = strings.TrimSpace(m.Username)
	m.From = strings.TrimSpace(m.From)
	if m.Security == "" {
		m.Security = "starttls"
	}
	if m.Security != "starttls" && m.Security != "tls" && m.Security != "none" {
		return errors.New("alerts: email security is starttls, tls or none")
	}
	if m.MinSeverity == "info" {
		m.MinSeverity = ""
	}
	if m.MinSeverity != "" && !ContainsStr(AlertSeverities, m.MinSeverity) {
		return errors.New("alerts: the email severity is info, warning or critical")
	}
	if m.empty() {
		return nil
	}
	if m.Server == "" || len(m.Server) > 255 || strings.ContainsAny(m.Server, " \t/\\@") || strings.Contains(m.Server, "://") {
		return errors.New("alerts: the mail server is a host name or address, with a port if it is not the usual one (mail.example.com or mail.example.com:2525)")
	}
	if h, p, err := net.SplitHostPort(m.Server); err == nil {
		if n, err := strconv.Atoi(p); err != nil || n < 1 || n > 65535 || h == "" {
			return errors.New("alerts: the mail server's port is 1 to 65535")
		}
	}
	if strings.ContainsAny(m.Username+m.Password, "\r\n") || len(m.Username) > 255 || len(m.Password) > 1000 {
		return errors.New("alerts: the mail login can't be used")
	}
	if _, err := mail.ParseAddress(m.From); err != nil || strings.ContainsAny(m.From, "\r\n") {
		return errors.New("alerts: the mail sender (From) must be an address like indir@example.com")
	}
	if len(m.To) == 0 {
		return errors.New("alerts: give at least one address to send mail to")
	}
	if len(m.To) > 50 {
		return errors.New("alerts: at most 50 mail addresses")
	}
	for i, a := range m.To {
		a = strings.TrimSpace(a)
		p, err := mail.ParseAddress(a)
		if err != nil || strings.ContainsAny(a, "\r\n") {
			return fmt.Errorf("alerts: %q is not a mail address", a)
		}
		m.To[i] = p.Address
	}
	return nil
}

// label is what the webhook is called in messages: its name, or the host it posts to.
func (w AlertWebhook) Label() string {
	if w.Name != "" {
		return w.Name
	}
	if u, err := url.Parse(w.URL); err == nil && u.Host != "" {
		return u.Host
	}
	return w.URL
}
