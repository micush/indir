package main

import (
	"context"
	"fmt"
	"html"
	"net"
	"net/url"
	"strings"
	"sync"
	"time"

	"indir/internal/core"
)

// What an alert mail says and how it looks.  It answers, from the top: is it bad (the colour and the word), what is it about (the name, the
// largest thing on the page), what happened (one sentence), how bad and since when, and where to look (the button).
//
// Mail readers know little: tables and inline styles hold everything together.  What only some of them do (the gradient, the round
// corners, the dark colours, the narrow layout) is laid over that, and the mail reads the same without it.

// mailBody is a mail's two forms: the plain text, and the page of the same (a mail reader shows whichever it can).
type mailBody struct{ Text, HTML string }

// mailInfo is what a mail says beside the alert itself.
type mailInfo struct {
	Link  string  // the page to open ("": no button)
	Value bool    // the rule compares a.Value with Limit
	Limit float64 // the rule's threshold
	Unit  string  // of both: "% full", "°C"
	Below bool    // the alert is for less than the limit, not more
}

func (e *AlertEngine) mailInfo(cfg *core.AlertsConfig, a Alert) mailInfo {
	var in mailInfo
	for _, d := range core.AlertDefs {
		if d.ID == a.Rule {
			v := cfg.Rule(d)
			in.Value, in.Limit, in.Unit, in.Below = d.Kind == "value", v.Threshold, d.Unit, d.Below
		}
	}
	if e.gui != nil {
		if base := e.gui(); base != "" {
			in.Link = base + "/#" + mailPage(a)
		}
	}
	return in
}

// mailPage is the GUI's page for an alert (the part of the address after the #, see core.js).
func mailPage(a Alert) string {
	if who, _ := mailAbout(a, ""); strings.HasPrefix(a.Rule, "device_") {
		return "devices/" + url.PathEscape(who)
	}
	return "alerts"
}

var guiName struct {
	sync.Mutex
	name string
	at   time.Time
}

// guiAddress is where a browser finds this node's GUI: the address given for the sign-in providers when there is one (it is the one people
// use), else the node's name, in full when the DNS knows it, and the GUI's port.
func guiAddress(w core.WebConfig, host string) string {
	if w.BaseURL != "" {
		return strings.TrimRight(w.BaseURL, "/")
	}
	bind, port, err := net.SplitHostPort(w.Listen)
	if err != nil || port == "" || host == "" {
		return ""
	}
	if ip := net.ParseIP(bind); ip != nil && ip.IsLoopback() {
		return "" // nobody else can open it
	}
	guiName.Lock()
	defer guiName.Unlock()
	if guiName.name == "" || time.Since(guiName.at) > time.Hour {
		guiName.name, guiName.at = host, time.Now()
		if !strings.Contains(host, ".") {
			ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
			if n, err := net.DefaultResolver.LookupCNAME(ctx, host); err == nil {
				if n = strings.TrimSuffix(n, "."); strings.HasPrefix(strings.ToLower(n), strings.ToLower(host)+".") {
					guiName.name = n
				}
			}
			cancel()
		}
	}
	if port == "443" {
		return "https://" + guiName.name
	}
	return "https://" + net.JoinHostPort(guiName.name, port)
}

// mailAbout is what the alert is about, and the part of it: a device and its interface, a node and its disk, a gateway.
func mailAbout(a Alert, node string) (who, part string) {
	switch {
	case a.Rule == "test":
		return "Test alert", ""
	case strings.HasPrefix(a.Rule, "device_"):
		who, part, _ = strings.Cut(a.Subject, " ")
	case a.Rule == "listener_down", a.Rule == "gateway_down", a.Rule == "no_active_gateway", a.Rule == "node_down":
		who = a.Subject
	default: // what a node says of itself
		who, part = node, a.Subject
	}
	if who == "" {
		who, part = core.FirstNonEmpty(node, a.Title), ""
	}
	return who, part
}

// mailSentence is the message as a sentence (without a "name: " before it: the name stands above), and what the device or the system answered, when the message
// has that behind it.
func mailSentence(a Alert, who string) (what, reason string) {
	m := strings.TrimSpace(noCRLF(a.Message))
	switch a.Rule {
	case "device_down", "device_partial", "backup_failed":
		if x, y, ok := strings.Cut(m, ": "); ok {
			m, reason = x, y
		}
	case "gateway_down": // "gateway X is down …: why; how many devices", and the devices are listed below
		m = strings.TrimPrefix(m, "gateway ")
		if x, y, ok := strings.Cut(m, ": "); ok {
			m, reason = x, y
			if y, _, ok = strings.Cut(y, "; "); ok && len(a.Detail) > 0 {
				reason = y
			}
		}
	}
	m = strings.TrimPrefix(m, who+": ")
	if m == "" {
		return "", reason
	}
	if !strings.HasPrefix(m, who+" ") { // a name stays as it is written
		r := []rune(m)
		m = strings.ToUpper(string(r[:1])) + string(r[1:])
	}
	if !strings.HasSuffix(m, ".") {
		m += "."
	}
	return m, reason
}

// mailDur is a time span as it is said: "45 seconds", "12 minutes", "6 h 9 min", "3 days 4 h".
func mailDur(sec int64) string {
	n := func(v int64, one string) string {
		if v == 1 {
			return "1 " + one
		}
		return fmt.Sprintf("%d %ss", v, one)
	}
	switch {
	case sec < 60:
		return n(max(sec, 0), "second")
	case sec < 3600:
		return n(sec/60, "minute")
	case sec < 86400:
		if m := sec % 3600 / 60; m > 0 {
			return fmt.Sprintf("%d h %d min", sec/3600, m)
		}
		return n(sec/3600, "hour")
	}
	if h := sec % 86400 / 3600; h > 0 {
		return fmt.Sprintf("%s %d h", n(sec/86400, "day"), h)
	}
	return n(sec/86400, "day")
}

func mailNum(v float64) string {
	if v == float64(int64(v)) || v >= 100 {
		return fmt.Sprintf("%.0f", v)
	}
	return fmt.Sprintf("%.1f", v)
}

// mailLook is the colours and the words of an event.
type mailLook struct{ dark, light, icon, dot, badge, word string }

func lookOf(event string, a Alert) mailLook {
	l := mailLook{"#1557b0", "#1a73e8", "i", "🔵", "INFO", "Info"}
	switch a.Severity {
	case "critical":
		l = mailLook{"#a50e0e", "#d93025", "!", "🔴", "CRITICAL", "Critical"}
	case "warning":
		l = mailLook{"#a63d00", "#c75300", "!", "🟠", "WARNING", "Warning"}
	}
	switch event {
	case "resolved":
		l = mailLook{"#0d652d", "#188038", "✓", "🟢", "RESOLVED", "Resolved"}
	case "repeat":
		l.badge, l.word = l.badge+" · STILL OPEN", "Still open"
	case "test":
		l.badge, l.word, l.icon, l.dot = "TEST", "Test", "✓", "🔵"
	}
	return l
}

// alertMail is an alert put into the words of a mail: the subject, the text and the page are three forms of it.
type alertMail struct {
	mailLook
	event, node    string
	who, title     string
	head           string // the title as it stands under the name
	what, reason   string
	facts          [][3]string // label, value, a smaller second line
	now, limit     string      // of a rule that compares a value: "93%", "Alerts above 90%"
	pct, limitPct  int         // the same as parts of a bar (-1: no bar)
	listTitle      string
	list           []string
	more           int
	link, linkText string
	rule           string
}

const mailListMax = 25 // lines of a list on the page: the text part has them all

func newAlertMail(event string, a Alert, node string, in mailInfo, now time.Time) alertMail {
	m := alertMail{mailLook: lookOf(event, a), event: event, node: node, title: a.Title, rule: a.Rule, pct: -1, link: in.Link}
	var part string
	m.who, part = mailAbout(a, node)
	m.who = noCRLF(m.who)
	m.what, m.reason = mailSentence(a, m.who)
	switch {
	case event == "test":
		m.title = "Mail from InsightDirector works"
	case event == "resolved":
		m.what = "Back to normal after " + mailDur(a.Closed-a.Opened) + "."
		m.reason = ""
		if a.Resolution == "manual" {
			m.what = "Marked as resolved" + map[bool]string{true: " by " + a.ResolvedBy}[a.ResolvedBy != ""] + " after " + mailDur(a.Closed-a.Opened) + "."
		} else if a.Resolution != "" && a.Resolution != "cleared" {
			m.what = "Closed after " + mailDur(a.Closed-a.Opened) + " (" + a.Resolution + ")."
		}
	}
	at := func(label string, t int64) {
		if t != 0 {
			x := time.Unix(t, 0).In(now.Location())
			m.facts = append(m.facts, [3]string{label, x.Format("15:04 MST"), x.Format("Mon 2 Jan 2006")})
		}
	}
	at(map[bool]string{true: "Sent", false: "Started"}[event == "test"], a.Opened)
	switch event {
	case "resolved":
		at("Ended", a.Closed)
		m.facts = append(m.facts, [3]string{"Lasted", mailDur(a.Closed - a.Opened), ""})
	case "repeat":
		m.facts = append(m.facts, [3]string{"Open for", mailDur(now.Unix() - a.Opened), "not acknowledged"})
	}
	if event != "resolved" {
		second := ""
		if a.Count > 1 {
			second = fmt.Sprintf("opened %d times", a.Count)
		}
		m.facts = append(m.facts, [3]string{"Reported by", node, second})
	}
	if in.Value && event != "resolved" {
		unit, gap := in.Unit, " "
		if strings.HasPrefix(unit, "%") {
			unit, gap = "%", ""
		}
		m.now = mailNum(a.Value) + gap + unit
		if gap == "" {
			m.now = fmt.Sprintf("%.0f%%", a.Value)
			m.pct, m.limitPct = min(max(int(a.Value+0.5), 0), 100), min(max(int(in.Limit+0.5), 0), 100)
		}
		switch a.Rule {
		case "certificate_expiring", "device_rebooted", "node_poll_late": // these say more than the number
		default:
			m.what = ""
		}
		m.limit = map[bool]string{true: "Alerts below ", false: "Alerts above "}[in.Below] + mailNum(in.Limit) + gap + unit
	}
	m.list = a.Detail
	if len(m.list) > 0 {
		m.listTitle = fmt.Sprintf("Affected (%d)", len(m.list))
		if a.Rule == "gateway_down" { // every line ends in the same words: say them once
			const tail = " is unreachable from here"
			m.listTitle = fmt.Sprintf("Unreachable devices (%d)", len(m.list))
			l := make([]string, len(m.list))
			for i, d := range m.list {
				l[i] = strings.TrimSuffix(d, tail)
			}
			m.list = l
		}
		m.more = max(len(m.list)-mailListMax, 0)
	}
	m.linkText = "Open the alerts"
	if strings.HasPrefix(a.Rule, "device_") {
		m.linkText = "Open " + m.who
	}
	if part != "" && !strings.Contains(m.what, part) {
		m.title += " · " + noCRLF(part)
	}
	m.head = m.title
	if event == "resolved" {
		m.head = "Resolved: " + m.title
	}
	return m
}

// alertMailText is the subject and the body of the mail for an alert.
func alertMailText(event string, a Alert, node string, in mailInfo) (subject string, body mailBody) {
	m := newAlertMail(event, a, node, in, time.Now())
	return m.subject(a), mailBody{Text: m.text(), HTML: m.html()}
}

// subject: the colour, the word, the name and what happened, so that a list of mails reads without opening one.
func (m alertMail) subject(a Alert) string {
	s := fmt.Sprintf("%s %s: %s", m.dot, m.word, m.who)
	switch m.event {
	case "test":
		return noCRLF(fmt.Sprintf("%s Test alert from %s [indir]", m.dot, m.node))
	case "resolved":
		return noCRLF(s + " – " + m.title + ", after " + mailDur(a.Closed-a.Opened) + " [indir]")
	}
	return noCRLF(s + " – " + m.title + " [indir]")
}

func (m alertMail) text() string {
	var b strings.Builder
	p := func(f string, a ...any) { fmt.Fprintf(&b, f+"\r\n", a...) }
	p("%s: %s", m.badge, m.who)
	p("%s", m.head)
	p("")
	if m.what != "" {
		p("%s", m.what)
	}
	if m.now != "" {
		p("Now %s. %s.", m.now, m.limit)
	}
	if m.reason != "" {
		p("Reason: %s", noCRLF(m.reason))
	}
	p("")
	for _, f := range m.facts {
		v := f[1]
		if f[2] != "" {
			v += ", " + f[2]
		}
		p("%-12s %s", f[0]+":", v)
	}
	if len(m.list) > 0 {
		p("")
		p("%s:", m.listTitle)
		for _, d := range m.list {
			p("  - %s", noCRLF(d))
		}
	}
	if m.link != "" {
		p("")
		p("%s: %s", m.linkText, m.link)
	}
	p("")
	p("Sent by InsightDirector on %s, rule %s. Settings: Configure > Alerts", m.node, m.rule)
	return b.String()
}

const mailFont = "font-family:-apple-system,BlinkMacSystemFont,'Segoe UI',Roboto,Helvetica,Arial,sans-serif;"

func (m alertMail) html() string {
	e := html.EscapeString
	var b strings.Builder
	p := func(f string, a ...any) { fmt.Fprintf(&b, f+"\n", a...) }
	p(`<!DOCTYPE html><html lang="en"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1"><meta name="color-scheme" content="light dark"><meta name="supported-color-schemes" content="light dark"><title>%s</title>`, e(m.who))
	p(`<style>
@media (max-width:480px){.px{padding-left:20px!important;padding-right:20px!important}.fact{display:block!important;width:auto!important;padding:0 0 14px 0!important}.who{font-size:25px!important}.btn a{display:block!important;text-align:center!important}}
@media (prefers-color-scheme:dark){.bg{background:#16191d!important}.card{background:#22262b!important}.t1{color:#f1f3f4!important}.t2{color:#aab0b6!important}.box{background:#2c3137!important}.rule{border-color:#3a4047!important}.track{background:#3a4047!important}}
</style></head>`)
	p(`<body class="bg" style="margin:0;padding:0;background:#eef0f3">`)
	p(`<div style="display:none;max-height:0;overflow:hidden;opacity:0">%s</div>`, e(strings.TrimSpace(m.what+" "+m.now+" "+m.limit)))
	p(`<table role="presentation" class="bg" width="100%%" cellpadding="0" cellspacing="0" border="0" bgcolor="#eef0f3" style="background:#eef0f3"><tr><td align="center" style="padding:28px 12px">`)
	p(`<table role="presentation" class="card" width="600" cellpadding="0" cellspacing="0" border="0" bgcolor="#ffffff" style="width:100%%;max-width:600px;background:#ffffff;border-radius:16px;overflow:hidden;%s">`, mailFont)
	// the band: how bad, and what it is about
	p(`<tr><td class="px" bgcolor="%s" style="background:%s;background:linear-gradient(135deg,%s 0%%,%s 100%%);padding:22px 32px 28px 32px">`, m.light, m.light, m.dark, m.light)
	p(`<table role="presentation" width="100%%" cellpadding="0" cellspacing="0" border="0"><tr><td style="%scolor:#ffffff;font-size:13px">InsightDirector</td>`, mailFont)
	p(`<td align="right"><span style="%sdisplay:inline-block;background:#ffffff;color:%s;font-size:11px;font-weight:700;letter-spacing:1px;padding:5px 12px;border-radius:20px;white-space:nowrap">%s</span></td></tr></table>`, mailFont, m.dark, e(m.badge))
	p(`<table role="presentation" cellpadding="0" cellspacing="0" border="0" style="margin-top:22px"><tr>`)
	p(`<td width="52" valign="middle"><table role="presentation" cellpadding="0" cellspacing="0" border="0"><tr><td width="52" height="52" align="center" valign="middle" bgcolor="#ffffff" style="%swidth:52px;height:52px;background:#ffffff;border-radius:26px;color:%s;font-size:28px;font-weight:700;line-height:52px">%s</td></tr></table></td>`, mailFont, m.light, e(m.icon))
	p(`<td valign="middle" style="padding-left:16px"><div class="who" style="%scolor:#ffffff;font-size:29px;font-weight:700;line-height:1.2;word-break:break-word">%s</div><div style="%scolor:#ffffff;font-size:16px;line-height:1.4;margin-top:3px">%s</div></td></tr></table></td></tr>`, mailFont, e(m.who), mailFont, e(m.head))
	// what happened
	if m.what != "" {
		p(`<tr><td class="px t1" style="%spadding:28px 32px 0 32px;color:#202124;font-size:19px;line-height:1.5">%s</td></tr>`, mailFont, e(m.what))
	}
	if m.now != "" {
		top := 28
		if m.what != "" {
			top = 18
		}
		p(`<tr><td class="px" style="padding:%dpx 32px 0 32px"><table role="presentation" width="100%%" cellpadding="0" cellspacing="0" border="0"><tr><td class="t1" style="%scolor:#202124;font-size:40px;font-weight:700;line-height:1">%s</td><td class="t2" align="right" valign="bottom" style="%scolor:#5f6368;font-size:14px">%s</td></tr></table>`, top, mailFont, e(m.now), mailFont, e(m.limit))
		if m.pct >= 0 {
			p(`%s</td></tr>`, m.bar())
		} else {
			p(`</td></tr>`)
		}
	}
	if m.reason != "" {
		p(`<tr><td class="px" style="padding:18px 32px 0 32px"><table role="presentation" width="100%%" cellpadding="0" cellspacing="0" border="0"><tr><td class="box" bgcolor="#f5f6f8" style="%sbackground:#f5f6f8;border-left:4px solid %s;padding:13px 16px"><div class="t2" style="color:#5f6368;font-size:13px">Reason</div><div class="t1" style="color:#202124;font-size:15px;line-height:1.5;margin-top:2px;word-break:break-word">%s</div></td></tr></table></td></tr>`, mailFont, m.light, e(m.reason))
	}
	// since when, and who says so
	if len(m.facts) > 0 {
		p(`<tr><td class="px" style="padding:24px 32px 0 32px"><table role="presentation" width="100%%" cellpadding="0" cellspacing="0" border="0"><tr>`)
		for _, f := range m.facts {
			second := ""
			if f[2] != "" {
				second = `<div class="t2" style="color:#5f6368;font-size:13px;margin-top:2px">` + e(f[2]) + `</div>`
			}
			p(`<td class="fact" width="%d%%" valign="top" style="%spadding:0 12px 0 0"><div class="t2" style="color:#5f6368;font-size:13px">%s</div><div class="t1" style="color:#202124;font-size:17px;font-weight:600;margin-top:3px;word-break:break-word">%s</div>%s</td>`, 100/len(m.facts), mailFont, e(f[0]), e(f[1]), second)
		}
		p(`</tr></table></td></tr>`)
	}
	if len(m.list) > 0 {
		p(`<tr><td class="px" style="padding:24px 32px 0 32px"><div class="t1" style="%scolor:#202124;font-size:15px;font-weight:600;padding-bottom:6px">%s</div><table role="presentation" width="100%%" cellpadding="0" cellspacing="0" border="0">`, mailFont, e(m.listTitle))
		for _, d := range m.list[:len(m.list)-m.more] {
			name, rest := d, ""
			if x, y, ok := strings.Cut(d, " ("); ok && strings.HasSuffix(y, ")") {
				name, rest = x, strings.TrimSuffix(y, ")")
			}
			p(`<tr><td class="t1 rule" style="%sborder-top:1px solid #e4e7eb;padding:9px 0;color:#202124;font-size:15px">%s</td><td class="t2 rule" align="right" style="%sborder-top:1px solid #e4e7eb;padding:9px 0;color:#5f6368;font-size:14px">%s</td></tr>`, mailFont, e(name), mailFont, e(rest))
		}
		if m.more > 0 {
			p(`<tr><td colspan="2" class="t2 rule" style="%sborder-top:1px solid #e4e7eb;padding:9px 0;color:#5f6368;font-size:14px">and %d more</td></tr>`, mailFont, m.more)
		}
		p(`</table></td></tr>`)
	}
	if m.link != "" {
		p(`<tr><td class="px" style="padding:28px 32px 0 32px"><table role="presentation" cellpadding="0" cellspacing="0" border="0"><tr><td class="btn" bgcolor="%s" style="background:%s;border-radius:8px"><a href="%s" style="%sdisplay:inline-block;padding:13px 26px;color:#ffffff;font-size:16px;font-weight:600;text-decoration:none">%s</a></td></tr></table></td></tr>`, m.light, m.light, e(m.link), mailFont, e(m.linkText))
	}
	p(`<tr><td class="px" style="padding:28px 32px 24px 32px"><div class="t2 rule" style="%sborder-top:1px solid #e4e7eb;padding-top:16px;color:#5f6368;font-size:12px;line-height:1.6">Sent by %s · rule %s · settings: Configure ▸ Alerts</div></td></tr>`, mailFont, e(m.node), e(m.rule))
	p(`</table></td></tr></table></body></html>`)
	return b.String()
}

// bar is the value as a bar; what is past the limit is darker.
func (m alertMail) bar() string {
	cell := func(w int, color, class string) string {
		if w <= 0 {
			return ""
		}
		return fmt.Sprintf(`<td%s width="%d%%" height="12" bgcolor="%s" style="height:12px;background:%s;font-size:1px;line-height:1px">&nbsp;</td>`, class, w, color, color)
	}
	const track = "#e4e7eb"
	to := m.limitPct
	below, above := min(m.pct, to), max(m.pct-to, 0)
	return `<table role="presentation" width="100%" cellpadding="0" cellspacing="0" border="0" style="margin-top:14px;border-radius:6px;overflow:hidden"><tr>` +
		cell(below, m.light, "") + cell(to-below, track, ` class="track"`) + cell(above, m.dark, "") + cell(100-to-above, track, ` class="track"`) + `</tr></table>`
}
