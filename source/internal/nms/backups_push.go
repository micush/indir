package nms

import (
	"context"
	"encoding/json"
	"sort"
	"strings"
	"sync"
	"time"

	"indir/device"
)

// Devices with a backup tag (the setting backup_tags, "backup" when empty) are backed up by every ConfigDirector (an enabled device of platform cfgdir) in the inventory, with no setting
// in ConfigDirector: indir tells it which devices they are and the logins to reach them with (its tool backup_sync, a read-write MCP key),
// and sends again when something changed and now and then otherwise.  The logins go over the same TLS connection as the key, and
// ConfigDirector keeps them sealed with the backups.  The node that polls the ConfigDirector does it, so a cluster sends once.

const (
	backupTag       = "backup"
	backupPushEvery = 10 * time.Minute // how often what is to be sent is looked at
	backupPushAgain = time.Hour        // sent again after this long even when it has not changed
)

type bkPushState struct {
	body string // what was sent (it holds the logins: kept in memory only, never logged), to see whether it has changed
	at   time.Time
	err  string
}

type bkPush struct {
	mu      sync.Mutex
	last    map[string]bkPushState
	checked time.Time
	busy    bool
}

// backupPlatforms are the platforms ConfigDirector backs up over a CLI or an API: the ones an SNMP device may name in its option backup_platform.
var backupPlatforms = map[string]bool{"iosxe": true, "ios": true, "nxos": true, "eos": true, "aoscx": true, "junos": true, "fortios": true, "panos": true, "bigip": true}

// backupAs says how a device is backed up: its own platform and login, or, for an SNMP device (platform ios here, whose login is a
// community), the platform and login that its options backup_platform and backup_login name.  ok is false when it cannot be.
func backupAs(d device.Device) (platform, cred string, ok bool) {
	if !strings.EqualFold(d.Platform, "ios") {
		return d.Platform, d.Credential, true
	}
	p := strings.ToLower(strings.TrimSpace(d.Options["backup_platform"]))
	return p, strings.TrimSpace(d.Options["backup_login"]), backupPlatforms[p]
}

// backupPayload is what is sent: the devices that have the tag, and the logins they use.
func backupPayload(devs []device.Device, creds map[string]device.Credential, tags []string) map[string]any {
	if len(tags) == 0 {
		tags = []string{backupTag}
	}
	var out []map[string]any
	used := map[string]bool{}
	for _, d := range devs {
		// "ios" here is the SNMP driver (any vendor), whose login is a community: not something to log in to over SSH.  It is backed up when
		// it says how (the options backup_platform and backup_login: another platform and login for the same address).
		plat, cred, ok := backupAs(d)
		if d.Disabled || strings.HasSuffix(strings.ToLower(d.Platform), "dir") || !ok || d.Address == "" {
			continue
		}
		port := d.Port
		if strings.EqualFold(d.Platform, "ios") {
			port = 0 // d.Port is the SNMP port
		}
		tagged := false
		for _, t := range d.Tags {
			for _, w := range tags {
				tagged = tagged || strings.EqualFold(strings.TrimSpace(t), strings.TrimSpace(w))
			}
		}
		if !tagged {
			continue
		}
		out = append(out, map[string]any{"name": d.Name, "platform": plat, "address": d.Address, "port": port, "credential": cred, "insecure": d.Insecure})
		if cred != "" {
			used[cred] = true
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i]["name"].(string) < out[j]["name"].(string) })
	var cl []map[string]any
	for n := range used {
		if c, ok := creds[n]; ok && (c.Username != "" || c.Password != "" || c.Token != "") {
			cl = append(cl, map[string]any{"name": n, "username": c.Username, "password": c.Password, "token": c.Token})
		}
	}
	sort.Slice(cl, func(i, j int) bool { return cl[i]["name"].(string) < cl[j]["name"].(string) })
	if out == nil {
		out = []map[string]any{}
	}
	if cl == nil {
		cl = []map[string]any{}
	}
	return map[string]any{"devices": out, "credentials": cl}
}

// pushBackups tells each ConfigDirector that this node polls what to back up.  It returns at once when nothing is due.
func (s *Service) pushBackups(ctx context.Context) {
	s.bk.mu.Lock()
	if s.bk.busy || s.now().Sub(s.bk.checked) < backupPushEvery && !s.bk.checked.IsZero() {
		s.bk.mu.Unlock()
		return
	}
	s.bk.busy, s.bk.checked = true, s.now()
	s.bk.mu.Unlock()
	defer func() { s.bk.mu.Lock(); s.bk.busy = false; s.bk.mu.Unlock() }()
	s.pushBackupsNow(ctx)
}

func (s *Service) pushBackupsNow(ctx context.Context) {
	cols, creds := s.collectors("cfg")
	if len(cols) == 0 {
		return
	}
	devs, _, _ := s.inventory()
	var tags []string
	if s.sup != nil {
		if dc := s.sup.Config(); dc != nil {
			tags = dc.Settings.BackupTags
		}
	}
	payload := backupPayload(devs, creds, tags)
	b, _ := json.Marshal(payload)
	body := string(b)
	for _, c := range cols {
		if node, here := s.Owner(c.Name); node != "" && !here {
			continue // another node polls it and sends
		}
		s.bk.mu.Lock()
		st, ok := s.bk.last[c.Name]
		s.bk.mu.Unlock()
		if ok && st.err == "" && st.body == body && s.now().Sub(st.at) < backupPushAgain {
			continue
		}
		next := bkPushState{body: body, at: s.now()}
		cctx, cancel := context.WithTimeout(ctx, collectorTimeout)
		rd, done, err := s.openCollector(c, creds[c.Credential])
		if err == nil {
			if sy, ok := rd.(device.BackupSyncer); ok {
				err = sy.SyncBackups(cctx, payload)
			}
			done()
		}
		cancel()
		if err != nil {
			next.err = err.Error()
		}
		s.bk.mu.Lock()
		if s.bk.last == nil {
			s.bk.last = map[string]bkPushState{}
		}
		s.bk.last[c.Name] = next
		s.bk.mu.Unlock()
	}
}
