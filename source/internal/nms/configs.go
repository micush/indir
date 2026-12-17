package nms

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"strings"

	"indir/device"
)

// A device's Configs tab (Devices ▸ a device ▸ Configs) shows the backed-up configurations that ConfigDirector (cfgdir) holds: a device
// of platform cfgdir in the inventory, with an MCP key as its credential's token.  It is asked when the page wants it, by the node the page
// is on, and nothing is kept here.  The device is found in cfgdir by its name (made safe for a folder name as cfgdir does) and, failing
// that, by its address.  cfgdir hides the secrets in what it answers; this layer adds nothing and removes nothing.

// ConfigPart is what one ConfigDirector said about the device.
type ConfigPart struct {
	Collector string `json:"collector"`
	Address   string `json:"address,omitempty"`
	GUI       string `json:"gui,omitempty"`    // its web interface, https://HOST[:PORT]: the tab's right-click menu opens it
	Backup    string `json:"backup,omitempty"` // the device's name in cfgdir
	Data      any    `json:"data,omitempty"`   // backup_versions' answer
	Error     string `json:"error,omitempty"`
}

// ConfigsReply is the answer to a device's Configs.
type ConfigsReply struct {
	Device string       `json:"device"`
	Parts  []ConfigPart `json:"parts"`
	None   string       `json:"none,omitempty"`
	Scope  string       `json:"scope,omitempty"` // as for flows and logs: "gateway", "other" or "all"
}

var cfgBadName = regexp.MustCompile(`[^A-Za-z0-9._-]+`)

// backupName is a name as cfgdir makes it for its folder.
func backupName(n string) string {
	n = strings.Trim(cfgBadName.ReplaceAllString(strings.TrimSpace(n), "_"), ".")
	if len(n) > 64 {
		n = n[:64]
	}
	return n
}

func (s *Service) cfgCollectors() ([]device.Device, map[string]device.Credential) {
	return s.collectors("cfg")
}

const noCfgdir = "No ConfigDirector is in the inventory: add it under Configure ▸ Devices (platform cfgdir), with an MCP key made there as its login's token."

// backupOf finds the device in one ConfigDirector's list: by name, then by address.
func (s *Service) backupOf(ctx context.Context, rd device.CollectorReader, name string) (string, error) {
	v, err := rd.Read(ctx, "backup_devices", map[string]any{})
	if err != nil {
		return "", err
	}
	want := backupName(name)
	var addr string
	devs, _, _ := s.inventory()
	for _, d := range devs {
		if d.Name == name && d.Platform != "fortiap" { // whose address is its FortiGate's
			addr = strings.ToLower(strings.TrimSpace(d.Address))
		}
	}
	byAddr := ""
	if m, ok := v.(map[string]any); ok {
		l, _ := m["devices"].([]any)
		for _, x := range l {
			r, _ := x.(map[string]any)
			n := str(r, "name")
			if n == want {
				return n, nil
			}
			if addr != "" && strings.ToLower(str(r, "address")) == addr && byAddr == "" {
				byAddr = n
			}
		}
	}
	if byAddr != "" {
		return byAddr, nil
	}
	return want, nil // not backed up there (yet): the versions call then answers with none
}

// Configs lists the versions of the device's configuration that each ConfigDirector holds.
func (s *Service) Configs(ctx context.Context, name string) (ConfigsReply, error) {
	rep := ConfigsReply{Device: name, Parts: []ConfigPart{}}
	cols, creds := s.cfgCollectors()
	if len(cols) == 0 {
		rep.None = noCfgdir
		return rep, nil
	}
	if _, _, ok := s.deviceIdentity(ctx, name); !ok {
		return rep, fmt.Errorf("no device %q in the inventory", name)
	}
	_, _, groups := s.inventory()
	order, ownSet, same := askOrder(name, cols, groups)
	// One at a time, as for flows and logs: the ConfigDirectors on the device's gateway first, the next only when the one before gave
	// nothing (it is down), or is on another gateway and holds no version of the device.
	for _, d := range order {
		if ctx.Err() != nil {
			break
		}
		part := s.configsOf(ctx, d, creds[d.Credential], name)
		rep.Parts = append(rep.Parts, part)
		if part.Error != "" {
			continue
		}
		if ownSet[d.Name] || hasVersions(part.Data) {
			break
		}
	}
	switch {
	case !same:
		rep.Scope = "all"
	case len(rep.Parts) > 0 && ownSet[rep.Parts[len(rep.Parts)-1].Collector]:
		rep.Scope = "gateway"
	default:
		rep.Scope = "other"
	}
	return rep, nil
}

// hasVersions says that backup_versions' answer lists at least one version.
func hasVersions(data any) bool {
	m, _ := data.(map[string]any)
	l, _ := m["versions"].([]any)
	return len(l) > 0
}

// configsOf asks one ConfigDirector for the device's versions.
func (s *Service) configsOf(ctx context.Context, d device.Device, c device.Credential, name string) ConfigPart {
	cctx, cancel := context.WithTimeout(ctx, collectorTimeout)
	defer cancel()
	part := ConfigPart{Collector: d.Name, Address: d.Address}
	rd, done, err := s.openCollector(d, c)
	if err != nil {
		part.Error = err.Error()
		return part
	}
	defer done()
	part.GUI = collectorGUINode(cctx, rd, d) // for the menu item that opens it
	if part.Backup, err = s.backupOf(cctx, rd, name); err == nil {
		part.Data, err = rd.Read(cctx, "backup_versions", map[string]any{"device": part.Backup})
	}
	if err != nil {
		part.Error = err.Error()
	}
	return part
}

// cfgReader opens the named ConfigDirector (collector) of the inventory.
func (s *Service) cfgReader(collector string) (device.CollectorReader, func(), error) {
	cols, creds := s.cfgCollectors()
	for _, d := range cols {
		if d.Name == collector {
			return s.openCollector(d, creds[d.Credential])
		}
	}
	return nil, nil, fmt.Errorf("no ConfigDirector %q in the inventory", collector)
}

var cfgVersionRE = regexp.MustCompile(`^(?:[0-9]{4}-[0-9]{2}-[0-9]{2}-[0-9]{6}|[0-9]{10}-[0-9a-f]{12}|latest|previous)$`)

// ConfigDiff is what changed between two versions of the device's configuration in one ConfigDirector; backup is the name in it that
// Configs gave.
func (s *Service) ConfigDiff(ctx context.Context, collector, backup, from, to string, noise bool, context_ int) (any, error) {
	if !cfgVersionRE.MatchString(from) || !cfgVersionRE.MatchString(to) {
		return nil, fmt.Errorf("from and to are version ids")
	}
	if context_ < 0 || context_ > 20 {
		context_ = 3
	}
	rd, done, err := s.cfgReader(collector)
	if err != nil {
		return nil, err
	}
	defer done()
	cctx, cancel := context.WithTimeout(ctx, collectorTimeout)
	defer cancel()
	return rd.Read(cctx, "backup_diff", map[string]any{"device": backup, "from": from, "to": to, "context": context_, "hide_noise": noise})
}

// ConfigText is one configuration, a part at a time (offset is next_offset of the part before).
func (s *Service) ConfigText(ctx context.Context, collector, backup, version string, offset int) (any, error) {
	if !cfgVersionRE.MatchString(version) || offset < 0 {
		return nil, fmt.Errorf("version is a version id; offset is not negative")
	}
	rd, done, err := s.cfgReader(collector)
	if err != nil {
		return nil, err
	}
	defer done()
	cctx, cancel := context.WithTimeout(ctx, collectorTimeout)
	defer cancel()
	return rd.Read(cctx, "backup_get", map[string]any{"device": backup, "version": version, "offset": offset})
}

// BackupNow has the ConfigDirector that holds the device back it up now: the ones on its gateway first, the next only when one cannot be
// reached.  It returns a line for the page: what was done, or why not.
func (s *Service) BackupNow(ctx context.Context, name string) (string, error) {
	cols, creds := s.cfgCollectors()
	if len(cols) == 0 {
		return "", errors.New(noCfgdir)
	}
	if _, _, ok := s.deviceIdentity(ctx, name); !ok {
		return "", fmt.Errorf("no device %q in the inventory", name)
	}
	_, _, groups := s.inventory()
	order, _, _ := askOrder(name, cols, groups)
	var lastErr error
	for _, c := range order {
		if ctx.Err() != nil {
			break
		}
		rd, done, err := s.openCollector(c, creds[c.Credential])
		if err != nil {
			lastErr = fmt.Errorf("%s: %w", c.Name, err)
			continue
		}
		run, ok := rd.(device.BackupRunner)
		if !ok {
			done()
			continue
		}
		v, err := run.RunBackup(ctx, []string{backupName(name)})
		done()
		if err != nil {
			lastErr = fmt.Errorf("%s: %w", c.Name, err)
			continue
		}
		return backupLine(c.Name, name, v), nil
	}
	if lastErr == nil {
		lastErr = errors.New("no ConfigDirector could be asked")
	}
	return "", lastErr
}

// backupLine words backup_run's answer (a list of {device, ok, changed, err}).
func backupLine(col, name string, v any) string {
	var l []any
	switch x := v.(type) {
	case []any:
		l = x
	case map[string]any:
		l, _ = x["results"].([]any)
	}
	for _, e := range l {
		r, _ := e.(map[string]any)
		if ok, _ := r["ok"].(bool); !ok {
			if msg := str(r, "err"); msg != "" {
				return "Backup of " + name + " failed in " + col + ": " + msg
			}
			continue
		}
		if ch, _ := r["changed"].(bool); ch {
			return "Backed up " + name + ": a new version is stored in " + col + "."
		}
		return "Backed up " + name + ": no change since the last version."
	}
	return col + " has no device " + name + " to back up (tag it backup)."
}
