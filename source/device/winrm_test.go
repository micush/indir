package device

import (
	"context"
	"crypto/hmac"
	"crypto/md5"
	"encoding/base64"
	"encoding/binary"
	"encoding/hex"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"regexp"
	"strings"
	"testing"
	"time"
)

func TestMD4AndNTOWFv2(t *testing.T) {
	for in, want := range map[string]string{"": "31d6cfe0d16ae931b73c59d7e0c089c0", "abc": "a448017aaf21d8525fc10ae87aa6729d",
		"message digest": "d9130a8164549fe818874806e1c7014b", strings.Repeat("1234567890", 8): "e33b4ddc9c38f2199c3e7b164fcc0536"} {
		got := md4Sum([]byte(in))
		if hex.EncodeToString(got[:]) != want {
			t.Errorf("MD4(%q) = %x, want %s", in, got, want)
		}
	}
	nt := md4Sum(utf16le("Password"))
	if hex.EncodeToString(nt[:]) != "a4f49c406510bdcab6824ee7c30fd852" { // MS-NLMP 4.2.1
		t.Errorf("NT hash = %x", nt)
	}
	if got := hex.EncodeToString(ntlmOWFv2("User", "Domain", "Password")); got != "0c868a403bfd7a93a3001ef22ef02e3f" { // MS-NLMP 4.2.4.1.1
		t.Errorf("NTOWFv2 = %s", got)
	}
}

// the host's side of NTLM, to check what the client sends: message 2, then message 3 against the password.
func ntlmChallengeMsg() []byte {
	ti := []byte{2, 0, 4, 0, 'D', 0, 'C', 0, 0, 0, 0, 0}
	b := make([]byte, 48, 48+len(ti))
	copy(b, ntlmSig)
	binary.LittleEndian.PutUint32(b[8:], 2)
	binary.LittleEndian.PutUint32(b[20:], ntlmNegotiateFl)
	copy(b[24:], []byte{1, 2, 3, 4, 5, 6, 7, 8})
	binary.LittleEndian.PutUint16(b[40:], uint16(len(ti)))
	binary.LittleEndian.PutUint16(b[42:], uint16(len(ti)))
	binary.LittleEndian.PutUint32(b[44:], 48)
	return append(b, ti...)
}

func checkNTLM3(t *testing.T, msg []byte, user, domain, pass string) {
	t.Helper()
	field := func(i int) []byte {
		n, off := int(binary.LittleEndian.Uint16(msg[12+8*i:])), int(binary.LittleEndian.Uint32(msg[16+8*i:]))
		return msg[off : off+n]
	}
	if string(msg[:8]) != string(ntlmSig) || binary.LittleEndian.Uint32(msg[8:]) != 3 {
		t.Fatal("not message 3")
	}
	if string(field(3)) != string(utf16le(user)) || string(field(2)) != string(utf16le(domain)) {
		t.Errorf("user %q domain %q", field(3), field(2))
	}
	nt := field(1)
	temp := nt[16:]
	m := hmac.New(md5.New, ntlmOWFv2(user, domain, pass))
	m.Write([]byte{1, 2, 3, 4, 5, 6, 7, 8})
	m.Write(temp)
	if string(m.Sum(nil)) != string(nt[:16]) {
		t.Error("the NTLMv2 proof does not match the password")
	}
}

func TestNTLMAuthenticate(t *testing.T) {
	ch, err := parseNTLMChallenge(ntlmChallengeMsg())
	if err != nil {
		t.Fatal(err)
	}
	msg := ntlmAuthenticate(ch, "admin", "CORP", "pw", [8]byte{9, 9, 9, 9, 9, 9, 9, 9}, time.Unix(1700000000, 0))
	checkNTLM3(t, msg, "admin", "CORP", "pw")
	if _, err := parseNTLMChallenge([]byte("short")); err == nil {
		t.Error("a short challenge was accepted")
	}
}

// a WinRM host: TLS, the NTLM or Basic login, and the shell protocol with a script run by hook.
type fakeWinRM struct {
	t       *testing.T
	basic   bool
	hook    func(stdin string) string
	stdin   map[string]string
	deleted int
	authed  map[string]bool // by connection (remote address)
}

func (f *fakeWinRM) ServeHTTP(rw http.ResponseWriter, r *http.Request) {
	body, _ := io.ReadAll(r.Body)
	if f.basic {
		if u, p, ok := r.BasicAuth(); !ok || u != "admin" || p != "pw" {
			http.Error(rw, "", http.StatusUnauthorized)
			return
		}
	} else {
		auth := r.Header.Get("Authorization")
		switch {
		case strings.HasPrefix(auth, "Negotiate "):
			raw, _ := base64.StdEncoding.DecodeString(strings.TrimPrefix(auth, "Negotiate "))
			if len(raw) > 12 && binary.LittleEndian.Uint32(raw[8:]) == 1 {
				rw.Header().Set("WWW-Authenticate", "Negotiate "+base64.StdEncoding.EncodeToString(ntlmChallengeMsg()))
				http.Error(rw, "", http.StatusUnauthorized)
				return
			}
			checkNTLM3(f.t, raw, "admin", "CORP", "pw")
			f.authed[r.RemoteAddr] = true
		}
		if !f.authed[r.RemoteAddr] {
			rw.Header().Set("WWW-Authenticate", "Negotiate")
			http.Error(rw, "", http.StatusUnauthorized)
			return
		}
	}
	s := string(body)
	act := regexp.MustCompile(`<a:Action[^>]*>([^<]+)<`).FindStringSubmatch(s)
	if act == nil {
		http.Error(rw, "no action", 400)
		return
	}
	rw.Header().Set("Content-Type", "application/soap+xml;charset=UTF-8")
	switch {
	case strings.HasSuffix(act[1], "/Create"):
		io.WriteString(rw, `<s:Envelope xmlns:s="x" xmlns:w="y" xmlns:rsp="z"><s:Body><rsp:Shell><rsp:ShellId>SHELL-1</rsp:ShellId></rsp:Shell></s:Body></s:Envelope>`)
	case strings.HasSuffix(act[1], "/Command"):
		if !strings.Contains(s, "powershell -NoProfile") {
			f.t.Errorf("the command: %s", s)
		}
		io.WriteString(rw, `<s:Envelope xmlns:s="x" xmlns:rsp="z"><s:Body><rsp:CommandResponse><rsp:CommandId>CMD-1</rsp:CommandId></rsp:CommandResponse></s:Body></s:Envelope>`)
	case strings.HasSuffix(act[1], "/Send"):
		m := regexp.MustCompile(`End="true">([^<]*)<`).FindStringSubmatch(s)
		raw, _ := base64.StdEncoding.DecodeString(m[1])
		f.stdin["CMD-1"] = string(raw)
		io.WriteString(rw, `<s:Envelope xmlns:s="x"><s:Body/></s:Envelope>`)
	case strings.HasSuffix(act[1], "/Receive"):
		out := base64.StdEncoding.EncodeToString([]byte(f.hook(f.stdin["CMD-1"])))
		io.WriteString(rw, `<s:Envelope xmlns:s="x" xmlns:rsp="z"><s:Body><rsp:ReceiveResponse><rsp:Stream Name="stdout" CommandId="CMD-1">`+out+`</rsp:Stream>`+
			`<rsp:Stream Name="stderr" CommandId="CMD-1" End="true"/><rsp:CommandState CommandId="CMD-1" State="http://schemas.microsoft.com/wbem/wsman/1/windows/shell/CommandState/Done"><rsp:ExitCode>0</rsp:ExitCode></rsp:CommandState></rsp:ReceiveResponse></s:Body></s:Envelope>`)
	case strings.HasSuffix(act[1], "/Delete"):
		f.deleted++
		io.WriteString(rw, `<s:Envelope xmlns:s="x"><s:Body/></s:Envelope>`)
	default:
		http.Error(rw, "unknown action "+act[1], 400)
	}
}

func winrmDevice(t *testing.T, f *fakeWinRM, opts map[string]string, user string) *windows {
	t.Helper()
	srv := httptest.NewTLSServer(f)
	t.Cleanup(srv.Close)
	u, _ := url.Parse(srv.URL)
	o := map[string]string{}
	for k, v := range opts {
		o[k] = v
	}
	port := 0
	for _, c := range u.Port() {
		port = port*10 + int(c-'0')
	}
	d, err := newWinRM(Device{Name: "w", Platform: "winrm", Address: u.Hostname(), Port: port, Insecure: true, Options: o}, Credential{Username: user, Password: "pw"})
	if err != nil {
		t.Fatal(err)
	}
	return d.(*windows)
}

func TestWinRMNTLMAndBasic(t *testing.T) {
	for _, c := range []struct {
		name  string
		basic bool
		opts  map[string]string
		user  string
	}{{"ntlm", false, nil, `CORP\admin`}, {"basic", true, map[string]string{"auth": "basic"}, "admin"}} {
		t.Run(c.name, func(t *testing.T) {
			f := &fakeWinRM{t: t, basic: c.basic, stdin: map[string]string{}, authed: map[string]bool{}, hook: func(stdin string) string {
				b64 := regexp.MustCompile(`FromBase64String\('([^']+)'`).FindStringSubmatch(stdin)
				script, _ := base64.StdEncoding.DecodeString(b64[1])
				if !strings.Contains(string(script), "Get-Service") {
					t.Errorf("stdin: %q", stdin)
				}
				return `[{"name":"Spooler","display":"Print Spooler","status":"Running","start":"Automatic"},{"name":"W32Time","display":"Windows Time","status":"Stopped","start":"Manual"}]`
			}}
			w := winrmDevice(t, f, c.opts, c.user)
			ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			defer cancel()
			got, err := w.Services(ctx, []string{"Spooler", "W32Time", "Nope"})
			if err != nil {
				t.Fatal(err)
			}
			if len(got) != 3 || !got[0].Up || got[1].Up || got[1].State != "stopped" || got[2].State != "not found" {
				t.Fatalf("%+v", got)
			}
			w.Close(ctx)
			if f.deleted == 0 {
				t.Error("the shell was not deleted")
			}
		})
	}
}

func TestWinRMWrongPassword(t *testing.T) {
	f := &fakeWinRM{t: t, basic: true, stdin: map[string]string{}, authed: map[string]bool{}, hook: func(string) string { return "" }}
	srv := httptest.NewTLSServer(f)
	defer srv.Close()
	u, _ := url.Parse(srv.URL)
	port := 0
	for _, c := range u.Port() {
		port = port*10 + int(c-'0')
	}
	d, _ := newWinRM(Device{Name: "w", Address: u.Hostname(), Port: port, Insecure: true, Options: map[string]string{"auth": "basic"}}, Credential{Username: "admin", Password: "wrong"})
	_, err := d.(*windows).Services(context.Background(), []string{"x"})
	if err == nil || !strings.Contains(err.Error(), "refused the login") {
		t.Fatalf("%v", err)
	}
}

func TestNewWinRMChecks(t *testing.T) {
	ok := Credential{Username: "admin", Password: "x"}
	for _, d := range []Device{{Address: "-oX"}, {Address: ""}, {Address: "a b"}, {Address: "h/x"}, {Address: "h", Options: map[string]string{"scheme": "ftp"}}, {Address: "h", Options: map[string]string{"auth": "kerberos"}}} {
		if _, err := newWinRM(d, ok); err == nil {
			t.Errorf("%+v accepted", d)
		}
	}
	if _, err := newWinRM(Device{Address: "h"}, Credential{}); err == nil {
		t.Error("no user accepted")
	}
	d, err := newWinRM(Device{Address: "h", Options: map[string]string{"scheme": "http"}}, ok)
	if err != nil || !strings.HasPrefix(d.(*windows).rm.url, "http://h:5985/wsman") {
		t.Errorf("%v %v", d, err)
	}
	d, _ = newWinRM(Device{Address: "h"}, ok)
	if !strings.HasPrefix(d.(*windows).rm.url, "https://h:5986/wsman") {
		t.Errorf("%v", d.(*windows).rm.url)
	}
}
