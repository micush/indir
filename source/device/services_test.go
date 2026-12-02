package device

import (
	"reflect"
	"testing"
)

func TestParseServices(t *testing.T) {
	got, err := ParseServices("sshd, nginx;sshd MSSQL$SQLEXPRESS")
	if want := []string{"sshd", "nginx", "MSSQL$SQLEXPRESS"}; err != nil || !reflect.DeepEqual(got, want) {
		t.Fatalf("got %v %v", got, err)
	}
	for _, bad := range []string{"a;rm -rf /", "x'y", "$(id)", "a`b"} {
		if _, err := ParseServices(bad); err == nil {
			t.Errorf("%q was accepted", bad)
		}
	}
}

func TestParseSystemctlShow(t *testing.T) {
	out := "Id=sshd.service\nDescription=OpenSSH server\nLoadState=loaded\nActiveState=active\nSubState=running\nUnitFileState=enabled\n\n" +
		"Id=nginx.service\nDescription=nginx\nLoadState=loaded\nActiveState=failed\nSubState=failed\nUnitFileState=enabled\n\n" +
		"Id=ghost.service\nDescription=ghost.service\nLoadState=not-found\nActiveState=inactive\nSubState=dead\nUnitFileState=\n"
	got := parseSystemctlShow(out, []string{"nginx", "sshd", "ghost", "missing"})
	want := []struct {
		name, state string
		up          bool
	}{{"nginx", "failed", false}, {"sshd", "running", true}, {"ghost", "not found", false}, {"missing", "not found", false}}
	if len(got) != len(want) {
		t.Fatalf("%+v", got)
	}
	for i, w := range want {
		if got[i].Name != w.name || got[i].State != w.state || got[i].Up != w.up {
			t.Errorf("%d: %+v, want %+v", i, got[i], w)
		}
	}
	if got[1].Display != "OpenSSH server" || got[1].Start != "enabled" {
		t.Errorf("%+v", got[1])
	}
}

func TestServicesOptionIsChecked(t *testing.T) {
	d := Device{Name: "h", Platform: "linux", Address: "10.0.0.1", Credential: "c", Options: map[string]string{"services": "sshd;$(x)"}}
	if err := Validate([]Device{d}, []Credential{{Name: "c", Username: "u", Password: "p"}}); err == nil {
		t.Fatal("a bad service name was accepted")
	}
}

func TestParseUnitList(t *testing.T) {
	out := "sshd.service loaded active running OpenSSH server\nnginx.service loaded failed failed A high performance web server\nghost.service not-found inactive dead ghost.service\ncron.service loaded active exited Regular jobs\nnot-a-unit loaded active running x\n"
	got := parseUnitList(out)
	if len(got) != 3 || got[0].Name != "cron" || !got[0].Up || got[1].Name != "nginx" || got[1].State != "failed" || got[1].Up || got[2].Name != "sshd" || got[2].Display != "OpenSSH server" {
		t.Fatalf("%+v", got)
	}
}
