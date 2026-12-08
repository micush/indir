package device

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"html"
	"io"
	"net/http"
	"regexp"
	"strings"
	"time"
)

// A Windows host over WinRM (WS-Management on 5986 over TLS, or 5985): the same PowerShell as the SSH driver, run in a remote shell
// (the Windows Remote Shell protocol: Create, Command, Send, Receive, Signal, Delete).  The login is NTLM (the "Negotiate" scheme with an
// NTLM token; a host with only Kerberos is not reached) or Basic (option auth=basic, which the host must allow).  Messages are not sealed
// by this client, so use TLS (the default, port 5986); the plain port (option scheme=http, port 5985) works only on a host whose
// WinRM allows unencrypted traffic.  Options: scheme (https or http), auth (ntlm or basic).

func init() { Register("winrm", newWinRM) }

type winrmClient struct {
	d      Device
	url    string
	user   string
	domain string
	pass   string
	basic  bool
	hc     *http.Client
	authed bool
	auth3  string // NTLM message 3, sent with the first request after the handshake
	now    func() time.Time
}

func newWinRM(d Device, c Credential) (Driver, error) {
	if c.Username == "" {
		return nil, fmt.Errorf("device %s: WinRM needs a user name and a password (a domain user as DOMAIN\\user or user@domain)", d.Name)
	}
	if strings.HasPrefix(d.Address, "-") || strings.ContainsAny(d.Address, " \t\r\n\x00'\"`$;&|<>\\/") || d.Address == "" {
		return nil, fmt.Errorf("device %s: %q is not a host name or an address", d.Name, d.Address)
	}
	if !winUserRE.MatchString(c.Username) {
		return nil, fmt.Errorf("device %s: %q is not a user name", d.Name, c.Username)
	}
	scheme := strings.ToLower(d.Options["scheme"])
	switch scheme {
	case "", "https":
		scheme = "https"
	case "http":
	default:
		return nil, fmt.Errorf("device %s: option scheme is https or http", d.Name)
	}
	var basic bool
	switch strings.ToLower(d.Options["auth"]) {
	case "", "ntlm", "negotiate":
	case "basic":
		basic = true
	default:
		return nil, fmt.Errorf("device %s: option auth is ntlm or basic", d.Name)
	}
	port := d.Port
	if port == 0 {
		port = 5986
		if scheme == "http" {
			port = 5985
		}
	}
	tc := &tls.Config{MinVersion: tls.VersionTLS12}
	switch {
	case d.Insecure:
		tc.InsecureSkipVerify = true
	case d.CAPEM != "":
		pool := x509.NewCertPool()
		if !pool.AppendCertsFromPEM([]byte(d.CAPEM)) {
			return nil, fmt.Errorf("device %s: ca_pem holds no PEM certificate", d.Name)
		}
		tc.RootCAs = pool
	}
	user, domain := c.Username, ""
	if i := strings.Index(user, `\`); i > 0 {
		domain, user = user[:i], user[i+1:]
	}
	tr := &http.Transport{TLSClientConfig: tc, Proxy: nil, DialContext: dialCached, MaxConnsPerHost: 1, MaxIdleConnsPerHost: 1, IdleConnTimeout: 30 * time.Second, TLSHandshakeTimeout: 10 * time.Second}
	rc := &winrmClient{d: d, url: scheme + "://" + hostPort(Device{Address: d.Address, Port: port}, port) + "/wsman", user: user, domain: domain, pass: c.Password, basic: basic, now: time.Now,
		hc: &http.Client{Transport: tr, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}}
	if strings.Contains(c.Username, "@") { // user@domain: the whole is the user name, no domain
		rc.user = c.Username
	}
	return &windows{d: d, rm: rc}, nil
}

// Close ends the connection the shells used.
func (r *winrmClient) Close() {
	if tr, ok := r.hc.Transport.(*http.Transport); ok {
		tr.CloseIdleConnections()
	}
}

const (
	nsShell = "http://schemas.microsoft.com/wbem/wsman/1/windows/shell"
	uriCmd  = nsShell + "/cmd"
)

func uuid4() string {
	b := make([]byte, 16)
	rand.Read(b)
	b[6], b[8] = b[6]&0x0f|0x40, b[8]&0x3f|0x80
	h := hex.EncodeToString(b)
	return strings.ToUpper(h[:8] + "-" + h[8:12] + "-" + h[12:16] + "-" + h[16:20] + "-" + h[20:])
}

// envelope is one WS-Management request.
func (r *winrmClient) envelope(action, shellID, options, body string) string {
	sel := ""
	if shellID != "" {
		sel = `<w:SelectorSet><w:Selector Name="ShellId">` + shellID + `</w:Selector></w:SelectorSet>`
	}
	return `<?xml version="1.0" encoding="UTF-8"?><s:Envelope xmlns:s="http://www.w3.org/2003/05/soap-envelope" xmlns:a="http://schemas.xmlsoap.org/ws/2004/08/addressing" ` +
		`xmlns:w="http://schemas.dmtf.org/wbem/wsman/1/wsman.xsd" xmlns:p="http://schemas.microsoft.com/wbem/wsman/1/wsman.xsd" xmlns:rsp="` + nsShell + `"><s:Header>` +
		`<a:To>` + html.EscapeString(r.url) + `</a:To><w:ResourceURI s:mustUnderstand="true">` + uriCmd + `</w:ResourceURI>` +
		`<a:ReplyTo><a:Address s:mustUnderstand="true">http://schemas.xmlsoap.org/ws/2004/08/addressing/role/anonymous</a:Address></a:ReplyTo>` +
		`<w:MaxEnvelopeSize s:mustUnderstand="true">153600</w:MaxEnvelopeSize><a:MessageID>uuid:` + uuid4() + `</a:MessageID>` +
		`<w:Locale xml:lang="en-US" s:mustUnderstand="false"/><p:DataLocale xml:lang="en-US" s:mustUnderstand="false"/><w:OperationTimeout>PT60S</w:OperationTimeout>` +
		`<a:Action s:mustUnderstand="true">` + action + `</a:Action>` + sel + options + `</s:Header><s:Body>` + body + `</s:Body></s:Envelope>`
}

// post sends one envelope, logging in first when the connection is not (the NTLM handshake is three requests on one connection).
func (r *winrmClient) post(ctx context.Context, env string) (string, error) {
	if !r.authed && !r.basic {
		if err := r.handshake(ctx); err != nil {
			return "", err
		}
	}
	for try := 0; ; try++ {
		code, body, hdr, err := r.send(ctx, env, r.auth3)
		r.auth3 = ""
		if err != nil {
			return "", err
		}
		if code == http.StatusUnauthorized && !r.basic && try == 0 && r.authed { // the connection was dropped: log in again
			r.authed = false
			if err := r.handshake(ctx); err != nil {
				return "", err
			}
			continue
		}
		_ = hdr
		return r.answer(code, body)
	}
}

func (r *winrmClient) send(ctx context.Context, body, auth string) (int, string, http.Header, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, r.url, strings.NewReader(body))
	if err != nil {
		return 0, "", nil, err
	}
	req.Header.Set("Content-Type", "application/soap+xml;charset=UTF-8")
	if r.basic {
		req.SetBasicAuth(r.user, r.pass)
	} else if auth != "" {
		req.Header.Set("Authorization", auth)
	}
	resp, err := r.hc.Do(req)
	if err != nil {
		return 0, "", nil, err
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(io.LimitReader(resp.Body, 16<<20))
	return resp.StatusCode, string(b), resp.Header, nil
}

// handshake is NTLM on the connection: message 1 (an empty request), message 2 from the host, message 3 with the request after it.
func (r *winrmClient) handshake(ctx context.Context) error {
	code, _, hdr, err := r.send(ctx, "", "Negotiate "+base64.StdEncoding.EncodeToString(ntlmNegotiate()))
	if err != nil {
		return err
	}
	var tok string
	for _, v := range hdr.Values("Www-Authenticate") {
		if f := strings.Fields(v); len(f) == 2 && (strings.EqualFold(f[0], "Negotiate") || strings.EqualFold(f[0], "NTLM")) {
			tok = f[1]
		}
	}
	if code != http.StatusUnauthorized || tok == "" {
		if code == http.StatusUnauthorized {
			return errors.New("WinRM does not take NTLM here (it may allow only Kerberos or Basic: try option auth=basic over TLS)")
		}
		return fmt.Errorf("WinRM answered %d to the login", code)
	}
	raw, err := base64.StdEncoding.DecodeString(tok)
	if err != nil {
		return errors.New("the host's NTLM challenge is not base64")
	}
	ch, err := parseNTLMChallenge(raw)
	if err != nil {
		return err
	}
	r.auth3 = "Negotiate " + base64.StdEncoding.EncodeToString(ntlmAuthenticate(ch, r.user, r.domain, r.pass, newClientChallenge(), r.now()))
	// message 3 goes with a real request: the first one of the session is the shell's creation, which post sends next with this header
	r.authed = true
	return nil
}

func (r *winrmClient) answer(code int, body string) (string, error) {
	switch {
	case code == http.StatusUnauthorized:
		return "", errors.New("WinRM refused the login: check the user, the password and the domain (DOMAIN\\user)")
	case code == http.StatusOK:
		return body, nil
	}
	if strings.Contains(body, "2150858793") { // nothing came within the OperationTimeout: not a failure, the receive is asked again
		return "", errWinRMQuiet
	}
	if m := regexp.MustCompile(`(?s)<(?:\w+:)?Text[^>]*>(.*?)</(?:\w+:)?Text>`).FindStringSubmatch(body); m != nil {
		msg := html.UnescapeString(strings.TrimSpace(m[1]))
		if strings.Contains(strings.ToLower(msg), "encrypt") {
			msg += " (this client does not seal messages: use TLS, port 5986)"
		}
		return "", fmt.Errorf("WinRM: %s", msg)
	}
	return "", fmt.Errorf("WinRM answered %d", code)
}

var errWinRMQuiet = errors.New("WinRM: no output yet")

func xmlText(re, s string) string {
	if m := regexp.MustCompile(re).FindStringSubmatch(s); m != nil {
		return html.UnescapeString(m[1])
	}
	return ""
}

// Run runs a script in a new remote shell and returns what it wrote to standard output and error.
func (r *winrmClient) Run(ctx context.Context, script string) (string, string, error) {
	cmdline, stdin := winInvocation(script)
	opt := `<w:OptionSet><w:Option Name="WINRS_NOPROFILE">TRUE</w:Option><w:Option Name="WINRS_CODEPAGE">65001</w:Option></w:OptionSet>`
	resp, err := r.post(ctx, r.envelope("http://schemas.xmlsoap.org/ws/2004/09/transfer/Create", "", opt,
		`<rsp:Shell><rsp:InputStreams>stdin</rsp:InputStreams><rsp:OutputStreams>stdout stderr</rsp:OutputStreams></rsp:Shell>`))
	if err != nil {
		return "", "", err
	}
	shell := xmlText(`(?s)Selector Name="ShellId"[^>]*>([^<]+)<`, resp)
	if shell == "" {
		shell = xmlText(`(?s)<(?:\w+:)?ShellId>([^<]+)<`, resp)
	}
	if shell == "" {
		return "", "", errors.New("WinRM: the host's answer has no shell")
	}
	defer func() { // the shell goes, whatever happened
		dctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		r.post(dctx, r.envelope("http://schemas.xmlsoap.org/ws/2004/09/transfer/Delete", shell, "", ""))
	}()
	resp, err = r.post(ctx, r.envelope(nsShell+"/Command", shell, `<w:OptionSet><w:Option Name="WINRS_CONSOLEMODE_STDIN">TRUE</w:Option><w:Option Name="WINRS_SKIP_CMD_SHELL">FALSE</w:Option></w:OptionSet>`,
		`<rsp:CommandLine><rsp:Command>`+html.EscapeString(cmdline)+`</rsp:Command></rsp:CommandLine>`))
	if err != nil {
		return "", "", err
	}
	cid := xmlText(`<(?:\w+:)?CommandId>([^<]+)<`, resp)
	if cid == "" {
		return "", "", errors.New("WinRM: the host's answer has no command")
	}
	if _, err = r.post(ctx, r.envelope(nsShell+"/Send", shell, "",
		`<rsp:Send><rsp:Stream Name="stdin" CommandId="`+cid+`" End="true">`+base64.StdEncoding.EncodeToString([]byte(stdin))+`</rsp:Stream></rsp:Send>`)); err != nil {
		return "", "", err
	}
	var so, se bytes.Buffer
	streamRE := regexp.MustCompile(`(?s)<(?:\w+:)?Stream\b[^>]*Name="(stdout|stderr)"[^>]*>([^<]*)</(?:\w+:)?Stream>`)
	for {
		resp, err = r.post(ctx, r.envelope(nsShell+"/Receive", shell, "", `<rsp:Receive><rsp:DesiredStream CommandId="`+cid+`">stdout stderr</rsp:DesiredStream></rsp:Receive>`))
		if err != nil {
			if errors.Is(err, errWinRMQuiet) { // nothing came for a while: ask again
				if ctx.Err() != nil {
					return so.String(), se.String(), ctx.Err()
				}
				continue
			}
			return so.String(), se.String(), err
		}
		for _, m := range streamRE.FindAllStringSubmatch(resp, -1) {
			b, _ := base64.StdEncoding.DecodeString(strings.TrimSpace(m[2]))
			if m[1] == "stdout" {
				so.Write(b)
			} else {
				se.Write(b)
			}
		}
		if strings.Contains(resp, "CommandState/Done") {
			break
		}
		if ctx.Err() != nil {
			return so.String(), se.String(), ctx.Err()
		}
	}
	if code := xmlText(`<(?:\w+:)?ExitCode>(\d+)<`, resp); code != "" && code != "0" {
		return so.String(), se.String(), fmt.Errorf("exit status %s", code)
	}
	return so.String(), se.String(), nil
}
