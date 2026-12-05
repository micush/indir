package nms

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"sort"
	"strings"
	"sync"
	"time"

	"indir/device"
)

// Devices tagged "backup" are backed up by every ConfigDirector (an enabled device of platform cfgdir) in the inventory, with no setting
// in ConfigDirector: indir tells it which devices they are and the logins to reach them with (its tool backup_sync, a read-write MCP key),
// and sends again when something changed and now and then otherwise.  The logins go over the same TLS connection as the key, and
// ConfigDirector keeps them sealed with the backups.  The node that polls the ConfigDirector does it, so a cluster sends once.

const (
	backupTag       = "backup"
	backupPushEvery = 10 * time.Minute // how often what is to be sent is looked at
	backupPushAgain = time.Hour        // sent again after this long even when it has not changed
)

type bkPushState struct {
	hash string
	at   time.Time
	err  string
}

type bkPush struct {
	mu      sync.Mutex
	last    map[string]bkPushState
	checked time.Time
	busy    bool
}

// backupPayload is what is sent: the devices that have the tag, and the logins they use.
func backupPayload(devs []device.Device, creds map[string]device.Credential) map[string]any {
	var out []map[string]any
	used := map[string]bool{}
	for _, d := range devs {
		// "ios" here is the SNMP driver (any vendor), whose login is a community: not something to log in to over SSH
		if d.Disabled || strings.HasSuffix(strings.ToLower(d.Platform), "dir") || strings.EqualFold(d.Platform, "ios") || d.Address == "" {
			continue
		}
		tagged := false
		for _, t := range d.Tags {
			tagged = tagged || strings.EqualFold(strings.TrimSpace(t), backupTag)
		}
		if !tagged {
			continue
		}
		out = append(out, map[string]any{"name": d.Name, "platform": d.Platform, "address": d.Address, "port": d.Port, "credential": d.Credential, "insecure": d.Insecure})
		if d.Credential != "" {
			used[d.Credential] = true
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
	payload := backupPayload(devs, creds)
	b, _ := json.Marshal(payload)
	sum := sha256.Sum256(b)
	hash := hex.EncodeToString(sum[:])
	for _, c := range cols {
		if node, here := s.Owner(c.Name); node != "" && !here {
			continue // another node polls it and sends
		}
		s.bk.mu.Lock()
		st, ok := s.bk.last[c.Name]
		s.bk.mu.Unlock()
		if ok && st.err == "" && st.hash == hash && s.now().Sub(st.at) < backupPushAgain {
			continue
		}
		next := bkPushState{hash: hash, at: s.now()}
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
