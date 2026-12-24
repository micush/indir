package main

import (
	"crypto/tls"
	"encoding/base64"
	"errors"
	"fmt"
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
