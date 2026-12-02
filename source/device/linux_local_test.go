package device

import (
	"bytes"
	"context"
	"errors"
	"os/exec"
	"testing"
)

// The real scripts, run by the local shell: a script must not fail because its last check found nothing.  A workstation
// with no thermal zone (pve11, an HP Z400) ended Resources on a failed test, exit 1, and lost its load, memory and disks.
func TestLinuxScriptsRunLocally(t *testing.T) {
	if _, err := exec.LookPath("sh"); err != nil {
		t.Skip("no shell")
	}
	old := linuxExec
	t.Cleanup(func() { linuxExec = old })
	linuxExec = func(ctx context.Context, _ linuxTarget, script string, _ bool) (string, string, error) {
		var so, se bytes.Buffer
		c := exec.CommandContext(ctx, "sh", "-c", script)
		c.Stdout, c.Stderr = &so, &se
		err := c.Run()
		return so.String(), se.String(), err
	}
	d, err := newLinux(Device{Name: "here", Platform: "linux", Address: "127.0.0.1"}, Credential{Username: "u", Password: "p"})
	if err != nil {
		t.Fatal(err)
	}
	l := d.(*linux)
	ctx := context.Background()
	r, err := l.Resources(ctx)
	if err != nil {
		t.Fatalf("resources: %v", err)
	}
	if r.CPU == nil || len(r.Memory) == 0 {
		t.Errorf("resources read nothing: %+v", r)
	}
	if _, err := l.Config(ctx); err != nil && !errors.Is(err, ErrUnsupported) {
		t.Errorf("configuration: %v", err)
	}
}
