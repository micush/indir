package nms

import (
	"context"
	"strings"
	"sync"
	"testing"

	"indir/device"
	"indir/internal/core"
)

type fakeSync struct {
	fakeCfg
	got *[]map[string]any
}

func (f fakeSync) SyncBackups(_ context.Context, args map[string]any) error {
	*f.got = append(*f.got, args)
	return nil
}

func TestBackupsPushedToConfigDirector(t *testing.T) {
	devs := []device.Device{
		{Name: "sw1", Platform: "iosxe", Address: "10.0.0.1", Credential: "ssh", Tags: []string{"site=a", "Backup"}},
		{Name: "fw1", Platform: "panos", Address: "10.0.0.2", Credential: "pan", Tags: []string{"backup"}, Insecure: true},
		{Name: "snmp1", Platform: "ios", Address: "10.0.0.5", Credential: "ssh", Tags: []string{"backup"}}, // SNMP, not Cisco IOS over SSH
		{Name: "sw2", Platform: "eos", Address: "10.0.0.3", Credential: "ssh"},                             // no tag
		{Name: "off", Platform: "eos", Address: "10.0.0.4", Credential: "ssh", Tags: []string{"backup"}, Disabled: true},
		{Name: "cfg1", Platform: "cfgdir", Address: "10.7.0.1", Credential: "k", Tags: []string{"backup"}}, // a director is never backed up
	}
	creds := map[string]device.Credential{"ssh": {Name: "ssh", Username: "admin", Password: "pw"}, "pan": {Name: "pan", Token: "KEY"}, "k": {Name: "k", Token: "mcp"}}
	s, err := NewService(nil, nil, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	s.invFn = func() ([]device.Device, map[string]device.Credential, []core.GroupConfig) { return devs, creds, nil }
	var got []map[string]any
	var mu sync.Mutex
	var calls []string
	var args []map[string]any
	s.open = func(d device.Device, c device.Credential) (device.Driver, error) {
		return fakeSync{fakeCfg: fakeCfg{fakeCollector: fakeCollector{kind: "cfg", mu: &mu, calls: &calls, args: &args}, calls: &calls, args: &args}, got: &got}, nil
	}
	ctx := context.Background()
	s.pushBackupsNow(ctx)
	if len(got) != 1 {
		t.Fatalf("pushes: %d", len(got))
	}
	ds := got[0]["devices"].([]map[string]any)
	cs := got[0]["credentials"].([]map[string]any)
	if len(ds) != 2 || ds[0]["name"] != "fw1" || ds[1]["name"] != "sw1" || ds[0]["insecure"] != true {
		t.Fatalf("devices: %v", ds)
	}
	if len(cs) != 2 || cs[0]["name"] != "pan" || cs[0]["token"] != "KEY" || cs[1]["username"] != "admin" {
		t.Fatalf("credentials: %v", cs)
	}
	s.pushBackupsNow(ctx) // nothing changed: not sent again
	if len(got) != 1 {
		t.Fatalf("sent again: %d", len(got))
	}
	creds["ssh"] = device.Credential{Name: "ssh", Username: "admin", Password: "new"}
	s.pushBackupsNow(ctx) // a password changed: sent
	if len(got) != 2 {
		t.Fatalf("not sent after a change: %d", len(got))
	}
}

// backup_run's answer, as a line for the page.
func TestBackupLine(t *testing.T) {
	row := func(ok, ch bool, err string) any {
		return []any{map[string]any{"device": "fw1", "ok": ok, "changed": ch, "err": err}}
	}
	for _, c := range []struct {
		v    any
		want string
	}{
		{row(true, true, ""), "a new version"},
		{row(true, false, ""), "no change"},
		{row(false, false, "dial tcp: lookup fw1.cush.local: no such host"), "no such host"},
		{[]any{}, "tag it backup"},
	} {
		if got := backupLine("cfg1", "fw1", c.v); !strings.Contains(got, c.want) {
			t.Errorf("%v: %q lacks %q", c.v, got, c.want)
		}
	}
}

// An SNMP device (platform ios here) is backed up when it names another platform and login; its SNMP login and port are never sent.
func TestBackupPayloadForSNMPDevice(t *testing.T) {
	devs := []device.Device{
		{Name: "old1", Platform: "ios", Address: "10.0.0.5", Port: 161, Credential: "snmp-ro", Tags: []string{"backup"},
			Options: map[string]string{"backup_platform": "iosxe", "backup_login": "ssh-admin"}},
		{Name: "old2", Platform: "ios", Address: "10.0.0.6", Credential: "snmp-ro", Tags: []string{"backup"}},                                                        // says nothing: left out
		{Name: "old3", Platform: "ios", Address: "10.0.0.7", Credential: "snmp-ro", Tags: []string{"backup"}, Options: map[string]string{"backup_platform": "snmp"}}, // not a platform it can use
		{Name: "old4", Platform: "ios", Address: "10.0.0.8", Credential: "snmp-ro", Options: map[string]string{"backup_platform": "iosxe"}},                          // no tag
	}
	creds := map[string]device.Credential{"snmp-ro": {Token: "community"}, "ssh-admin": {Username: "admin", Password: "pw"}}
	p := backupPayload(devs, creds, nil)
	ds := p["devices"].([]map[string]any)
	if len(ds) != 1 || ds[0]["name"] != "old1" || ds[0]["platform"] != "iosxe" || ds[0]["credential"] != "ssh-admin" || ds[0]["port"] != 0 {
		t.Fatalf("%v", ds)
	}
	cs := p["credentials"].([]map[string]any)
	if len(cs) != 1 || cs[0]["name"] != "ssh-admin" {
		t.Fatalf("only the login to back up with is sent: %v", cs)
	}
}

func TestBackupTagsAreConfigurable(t *testing.T) {
	devs := []device.Device{
		{Name: "a", Platform: "eos", Address: "10.0.0.1", Tags: []string{"nightly"}},
		{Name: "b", Platform: "eos", Address: "10.0.0.2", Tags: []string{"backup"}},
		{Name: "c", Platform: "eos", Address: "10.0.0.3", Tags: []string{"other"}},
	}
	names := func(tags []string) string {
		var out []string
		for _, d := range backupPayload(devs, nil, tags)["devices"].([]map[string]any) {
			out = append(out, d["name"].(string))
		}
		return strings.Join(out, ",")
	}
	if got := names(nil); got != "b" {
		t.Errorf("no setting: %s", got)
	}
	if got := names([]string{"Nightly", "backup"}); got != "a,b" {
		t.Errorf("two tags: %s", got)
	}
}
