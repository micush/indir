package main

import (
	"crypto/tls"
	"encoding/base64"
	"errors"
	"fmt"
	"html"
	"mime"
	"net"
	"net/mail"
	"net/smtp"
	"os"
	"strings"
	"time"

	"indir/internal/core"
)

// Alert mail: one message for every alert that opens or resolves (and for a repeat), to the addresses of Configure ▸ Alerts, through
// the SMTP server given there.  It is sent by the node that raised the alert, like the webhook.

const alertMailTimeout = 30 * time.Second

// alertMailText is the subject and the plain-text body of the mail for an alert.
func alertMailText(event string, a Alert, node string) (subject string, body mailBody) {
	subject = fmt.Sprintf("[indir] [%s] %s — %s (%s)", a.Severity, a.Title, a.Subject, node)
	switch event {
	case "resolved":
		subject = "RESOLVED " + subject
	case "repeat":
		subject = "STILL OPEN " + subject
	case "test":
		subject = "[indir] Test alert from " + node
	}
	var b strings.Builder
	b.WriteString(a.Message + "\r\n\r\n")
	if len(a.Detail) > 0 {
		for _, d := range a.Detail {
			b.WriteString("  - " + noCRLF(d) + "\r\n")
		}
		b.WriteString("\r\n")
	}
	line := func(k, v string) {
		if v != "" {
			fmt.Fprintf(&b, "%-10s %s\r\n", k+":", v)
		}
	}
	line("Event", event)
	line("Severity", a.Severity)
	line("Node", node)
	line("Rule", a.Rule)
	line("Subject", a.Subject)
	if a.Opened != 0 {
		line("Opened", time.Unix(a.Opened, 0).UTC().Format("2006-01-02 15:04:05 UTC"))
	}
	if a.Count > 1 {
		line("Times", fmt.Sprint(a.Count))
	}
	if a.Closed != 0 {
		line("Closed", time.Unix(a.Closed, 0).UTC().Format("2006-01-02 15:04:05 UTC"))
		line("Lasted", (time.Duration(a.Closed-a.Opened) * time.Second).String())
		line("Resolution", a.Resolution)
	}
	return noCRLF(subject), mailBody{Text: b.String(), HTML: alertMailHTML(event, a, node)}
}

// noCRLF keeps a value out of the header lines that it is put in.
func noCRLF(s string) string {
	return strings.NewReplacer("\r", " ", "\n", " ").Replace(s)
}

// alertMailMessage is the mail as it goes over the wire.
func alertMailMessage(c core.AlertEmail, subject string, body mailBody, now time.Time) []byte {
	host, _ := os.Hostname()
	if host == "" {
		host = "localhost"
	}
	from, _ := mail.ParseAddress(c.From)
	to := make([]string, len(c.To))
	for i, a := range c.To {
		to[i] = (&mail.Address{Address: a}).String()
	}
	var b strings.Builder
	h := func(k, v string) { b.WriteString(k + ": " + noCRLF(v) + "\r\n") }
	h("From", from.String())
	h("To", strings.Join(to, ", "))
	h("Subject", mime.QEncoding.Encode("utf-8", subject))
	h("Date", now.Format(time.RFC1123Z))
	h("Message-ID", fmt.Sprintf("<%d.%d@%s>", now.UnixNano(), os.Getpid(), host))
	h("MIME-Version", "1.0")
	h("Auto-Submitted", "auto-generated")
	text := strings.ReplaceAll(strings.ReplaceAll(body.Text, "\r\n", "\n"), "\n", "\r\n")
	part := func(typ, content string) {
		b.WriteString("Content-Type: " + typ + "; charset=utf-8\r\nContent-Transfer-Encoding: base64\r\n\r\n")
		enc := base64.StdEncoding.EncodeToString([]byte(content))
		for len(enc) > 76 {
			b.WriteString(enc[:76] + "\r\n")
			enc = enc[76:]
		}
		b.WriteString(enc + "\r\n")
	}
	if body.HTML == "" {
		h("Content-Type", "text/plain; charset=utf-8")
		h("Content-Transfer-Encoding", "base64")
		b.WriteString("\r\n")
		enc := base64.StdEncoding.EncodeToString([]byte(text))
		for len(enc) > 76 {
			b.WriteString(enc[:76] + "\r\n")
			enc = enc[76:]
		}
		b.WriteString(enc + "\r\n")
		return []byte(b.String())
	}
	bound := fmt.Sprintf("=_indir_%d", now.UnixNano())
	h("Content-Type", "multipart/alternative; boundary=\""+bound+"\"")
	b.WriteString("\r\n--" + bound + "\r\n")
	part("text/plain", text)
	b.WriteString("--" + bound + "\r\n")
	part("text/html", strings.ReplaceAll(strings.ReplaceAll(body.HTML, "\r\n", "\n"), "\n", "\r\n"))
	b.WriteString("--" + bound + "--\r\n")
	return []byte(b.String())
}

// sendAlertMail sends one message.  An error says which step the server refused.
func sendAlertMail(c core.AlertEmail, subject string, body mailBody) error {
	host, port, err := net.SplitHostPort(c.Server)
	if err != nil {
		host, port = c.Server, ""
	}
	if port == "" {
		switch c.Security {
		case "tls":
			port = "465"
		case "none":
			port = "25"
		default:
			port = "587"
		}
	}
	addr := net.JoinHostPort(host, port)
	conn, err := (&net.Dialer{Timeout: 10 * time.Second}).Dial("tcp", addr)
	if err != nil {
		return fmt.Errorf("mail server %s: %w", addr, err)
	}
	defer conn.Close()
	conn.SetDeadline(time.Now().Add(alertMailTimeout))
	tc := &tls.Config{ServerName: host, InsecureSkipVerify: c.Insecure, MinVersion: tls.VersionTLS12}
	if c.Security == "tls" {
		t := tls.Client(conn, tc)
		if err := t.Handshake(); err != nil {
			return fmt.Errorf("mail server %s: TLS: %w", addr, err)
		}
		conn = t
	}
	cl, err := smtp.NewClient(conn, host)
	if err != nil {
		return fmt.Errorf("mail server %s: %w", addr, err)
	}
	defer cl.Close()
	if c.Security == "" || c.Security == "starttls" {
		if ok, _ := cl.Extension("STARTTLS"); !ok {
			return fmt.Errorf("mail server %s does not offer STARTTLS (choose another security setting)", addr)
		}
		if err := cl.StartTLS(tc); err != nil {
			return fmt.Errorf("mail server %s: STARTTLS: %w", addr, err)
		}
	}
	if c.Username != "" {
		_, mechs := cl.Extension("AUTH")
		var auth smtp.Auth
		switch {
		case strings.Contains(" "+strings.ToUpper(mechs)+" ", " PLAIN "):
			auth = plainAuth{c.Username, c.Password}
		case strings.Contains(" "+strings.ToUpper(mechs)+" ", " LOGIN "):
			auth = loginAuth{c.Username, c.Password}
		default:
			return fmt.Errorf("mail server %s offers no login this program can use (it offers %q)", addr, mechs)
		}
		if err := cl.Auth(auth); err != nil {
			return fmt.Errorf("mail server %s refused the login: %w", addr, err)
		}
	}
	from, err := mail.ParseAddress(c.From)
	if err != nil {
		return errors.New("the sender address is not valid")
	}
	if err := cl.Mail(from.Address); err != nil {
		return fmt.Errorf("mail server %s refused the sender: %w", addr, err)
	}
	for _, to := range c.To {
		if err := cl.Rcpt(to); err != nil {
			return fmt.Errorf("mail server %s refused %s: %w", addr, to, err)
		}
	}
	w, err := cl.Data()
	if err != nil {
		return fmt.Errorf("mail server %s: %w", addr, err)
	}
	if _, err := w.Write(alertMailMessage(c, subject, body, time.Now())); err != nil {
		return err
	}
	if err := w.Close(); err != nil {
		return fmt.Errorf("mail server %s did not take the message: %w", addr, err)
	}
	cl.Quit()
	return nil
}

// plainAuth and loginAuth are the two logins servers offer: net/smtp's own PlainAuth refuses a connection that is not encrypted, which is
// the choice the person made when they picked "none".
type plainAuth struct{ user, pass string }

func (a plainAuth) Start(*smtp.ServerInfo) (string, []byte, error) {
	return "PLAIN", []byte("\x00" + a.user + "\x00" + a.pass), nil
}
func (a plainAuth) Next(_ []byte, more bool) ([]byte, error) {
	if more {
		return nil, errors.New("unexpected server challenge")
	}
	return nil, nil
}

type loginAuth struct{ user, pass string }

func (a loginAuth) Start(*smtp.ServerInfo) (string, []byte, error) { return "LOGIN", nil, nil }
func (a loginAuth) Next(from []byte, more bool) ([]byte, error) {
	if !more {
		return nil, nil
	}
	switch strings.ToLower(strings.TrimSpace(string(from))) {
	case "username:":
		return []byte(a.user), nil
	case "password:":
		return []byte(a.pass), nil
	}
	return nil, errors.New("unexpected server challenge")
}

// mailBody is a mail's two forms: the plain text, and the page of the same (a mail reader shows whichever it can).
type mailBody struct{ Text, HTML string }

// alertMailHTML is the mail as a small page: a coloured band that says what happened (the severity, or RESOLVED), the title and what it
// is about, the message, and the details in a table.  Tables and inline styles only: mail readers take no more than that.
func alertMailHTML(event string, a Alert, node string) string {
	e := html.EscapeString
	color, badge := "#1a73e8", strings.ToUpper(a.Severity)
	switch a.Severity {
	case "critical":
		color = "#d93025"
	case "warning":
		color = "#e37400"
	}
	switch event {
	case "resolved":
		color, badge = "#188038", "RESOLVED"
	case "repeat":
		badge += " · STILL OPEN"
	case "test":
		badge = "TEST"
	}
	var rows strings.Builder
	row := func(k, v string) {
		if v != "" {
			fmt.Fprintf(&rows, `<tr><td style="padding:6px 16px 6px 0;width:110px;color:#5f6368;font-size:13px;white-space:nowrap;vertical-align:top">%s</td><td style="padding:6px 0;color:#202124;font-size:13px">%s</td></tr>`, e(k), e(v))
		}
	}
	row("Node", node)
	row("Rule", a.Rule)
	row("Severity", a.Severity)
	if a.Opened != 0 {
		row("Opened", time.Unix(a.Opened, 0).UTC().Format("2006-01-02 15:04:05 UTC"))
	}
	if a.Count > 1 {
		row("Times opened", fmt.Sprint(a.Count))
	}
	if a.Closed != 0 {
		row("Closed", time.Unix(a.Closed, 0).UTC().Format("2006-01-02 15:04:05 UTC"))
		row("Lasted", (time.Duration(a.Closed-a.Opened) * time.Second).String())
		row("Resolution", a.Resolution)
	}
	list := ""
	if len(a.Detail) > 0 {
		var l strings.Builder
		l.WriteString(`<ul style="margin:10px 0 0 0;padding-left:20px;font-size:14px">`)
		for _, d := range a.Detail {
			l.WriteString("<li>" + e(d) + "</li>")
		}
		l.WriteString("</ul>")
		list = l.String()
	}
	sub := ""
	if a.Subject != "" {
		sub = fmt.Sprintf(`<div style="font-size:15px;color:#5f6368;margin-top:4px">%s</div>`, e(a.Subject))
	}
	return fmt.Sprintf(`<!DOCTYPE html>
<html><head><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1"><meta name="color-scheme" content="light"></head>
<body style="margin:0;padding:0;background:#f1f3f4">
<div style="display:none;max-height:0;overflow:hidden;opacity:0">%s</div>
<table role="presentation" width="100%%" cellpadding="0" cellspacing="0" style="background:#f1f3f4"><tr><td align="center" style="padding:24px 12px">
<table role="presentation" width="560" cellpadding="0" cellspacing="0" style="width:100%%;max-width:560px;background:#ffffff;border-radius:8px;overflow:hidden;font-family:-apple-system,'Segoe UI',Roboto,Helvetica,Arial,sans-serif">
<tr><td style="background:%s;padding:10px 24px;color:#ffffff;font-size:12px;font-weight:700;letter-spacing:1.5px">%s</td></tr>
<tr><td style="padding:24px 24px 8px 24px"><div style="font-size:22px;font-weight:600;color:#202124;line-height:1.3">%s</div>%s</td></tr>
<tr><td style="padding:8px 24px 16px 24px;font-size:15px;color:#202124;line-height:1.5">%s%s</td></tr>
<tr><td style="padding:0 24px 16px 24px"><table role="presentation" cellpadding="0" cellspacing="0" style="border-top:1px solid #e8eaed;width:100%%;padding-top:8px">%s</table></td></tr>
<tr><td style="padding:12px 24px;background:#f8f9fa;color:#80868b;font-size:12px">Sent by InsightDirector on %s.</td></tr>
</table></td></tr></table></body></html>
`, e(a.Message), color, e(badge), e(a.Title), sub, e(a.Message), list, rows.String(), e(node))
}
