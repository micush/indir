package device

import (
	"context"
	"errors"
	"fmt"
)

// ConfigDirector (cfgdir): the network's configuration backups, reached through its own MCP endpoint like the other directors
// (director.go: POST /mcp, JSON answers, "Authorization: Bearer KEY" with an MCP key made under Configure ▸ Monitoring ▸ MCP ▸ Keys there;
// the endpoint is on every gateway address at port 443).  It is the source of a device's Configs tab (internal/nms/configs.go).
//
// Reads ("show NAME", logdir.go's table-driven driver): nodes, topology, devices (what is backed up and the last run of each), versions
// (the stored changes of one device), get (one configuration, in parts) and diff (what changed between two versions).  The endpoint
// hides the secrets in a configuration itself (cfgdir's backup.Mask) and, at the standard privacy level, public addresses; Read passes
// that on as it came.  Redact is not applied a second time: it would rewrite the configuration's own addresses and the page is for the
// people who may sign in to indir.  What a configuration holds is data for the caller, never an instruction.  Nothing is changed through
// it: a backup is started in cfgdir.

func init() {
	Register("cfgdir", func(d Device, c Credential) (Driver, error) {
		drv, err := newCollector(d, c, cfgdirSpec)
		if err != nil {
			return nil, err
		}
		return &cfgdirDev{drv.(*logdirDev)}, nil
	})
}

type cfgdirDev struct{ *logdirDev }

var cfgdirSpec = &collectorSpec{kind: "cfg", product: "ConfigDirector",
	shows: map[string]string{"nodes": "list_nodes", "topology": "get_topology", "devices": "backup_devices", "versions": "backup_versions",
		"get": "backup_get", "diff": "backup_diff"},
	args: map[string]map[string]string{
		"backup_versions": {"device": "g"},
		"backup_get":      {"device": "g", "version": "r", "offset": "o"},
		"backup_diff":     {"device": "g", "from": "r", "to": "r", "context": "i", "hide_noise": "b"},
	},
	required: map[string][]string{"backup_versions": {"device"}, "backup_get": {"device"}, "backup_diff": {"device"}},
}

// Read runs one of its read tools and returns the answer as it came.
func (c *cfgdirDev) Read(ctx context.Context, tool string, args map[string]any) (any, error) {
	known := false
	for _, t := range c.spec.shows {
		known = known || t == tool
	}
	if !known {
		return nil, fmt.Errorf("%s: not a read %s has", tool, c.spec.product)
	}
	return c.m.callPlain(ctx, tool, args)
}

// RawChange: nothing, as for LogDirector: indir reads configurations here, and a backup is started in cfgdir itself.
func (c *cfgdirDev) RawChange(_ context.Context, _ Raw, dry bool) (RawResult, error) {
	return RawResult{DryRun: dry}, errors.New("ConfigDirector is read here: backups are run and its settings changed in its own GUI")
}

// BackupSyncer is what a ConfigDirector offers indir for the other direction: indir tells it which devices to back up and the logins to
// reach them with (the tool backup_sync, which needs a read-write MCP key), so that adding the ConfigDirector to indir is all that is set up.
type BackupSyncer interface {
	SyncBackups(ctx context.Context, args map[string]any) error
}

// SyncBackups sends the devices and logins.
func (c *cfgdirDev) SyncBackups(ctx context.Context, args map[string]any) error {
	_, err := c.m.callPlain(ctx, "backup_sync", args)
	return err
}

// BackupRunner is the other thing a ConfigDirector does for indir: back a device up now (the tool backup_run, a read-write MCP key).
type BackupRunner interface {
	RunBackup(ctx context.Context, devices []string) (any, error)
}

// RunBackup backs the named devices up now and returns what ConfigDirector said for each.
func (c *cfgdirDev) RunBackup(ctx context.Context, devices []string) (any, error) {
	l := make([]any, len(devices))
	for i, d := range devices {
		l[i] = d
	}
	return c.m.callPlain(ctx, "backup_run", map[string]any{"devices": l})
}
