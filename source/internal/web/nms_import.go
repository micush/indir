package web

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"time"

	"indir/device"
	"indir/internal/core"
)

// POST /api/nms/import adds the devices a server (device.ImportSources: Observium, IP Fabric, ...) knows to the inventory, with no tags.  Without a
// login each is added paused and with none (device/import.go).  With one, the SNMP devices get it and are polled; the rest stay
// paused.  gateways puts what is added on those gateways.  only, when given, names the devices to add (what the filter box left).  dry_run only lists.  GUI only: there is no MCP tool.

type invImport struct {
	Device   string   `json:"device"`
	Login    string   `json:"login"`
	Gateways []any    `json:"gateways"`
	Only     []string `json:"only"`
	DryRun   bool     `json:"dry_run"`
}

const invSNMP = "ios" // the platform "SNMP (any vendor)"

// applyImport adds found to dc, less what is in dc already (it may have been saved since the server was asked).
func applyImport(dc *core.DaemonConfig, in invImport, found []device.Device) ([]device.Device, error) {
	if in.Login != "" && !slices.ContainsFunc(dc.Settings.DeviceCredentials, func(c device.Credential) bool { return c.Name == in.Login }) {
		return nil, fmt.Errorf("there is no login %q", in.Login)
	}
	ids, err := invResolve(dc, in.Gateways)
	if err != nil {
		return nil, err
	}
	added := []device.Device{}
	for _, d := range found {
		if invFind(dc, d.Name) >= 0 || in.Only != nil && !slices.Contains(in.Only, d.Name) {
			continue
		}
		if in.Login != "" && d.Platform == invSNMP {
			d.Credential, d.Disabled = in.Login, false
		}
		added = append(added, d) // the preview keeps site= and os= for its filter
		if !in.DryRun {
			d.Tags = nil // what is saved has no tags
			added[len(added)-1] = d
		}
		dc.Settings.Devices = append(dc.Settings.Devices, d)
		invPlace(dc, d.Name, ids)
	}
	return added, nil
}

func (w *WebServer) handleNMSImport(rw http.ResponseWriter, r *http.Request, s *Session) {
	var in invImport
	if !core.ReadJSON(rw, r, maxBody, &in) {
		return
	}
	fail := func(code int, err error) { core.JsonError(rw, code, err.Error()) }
	cur, _, err := w.Mg.LiveConfig()
	if err != nil {
		fail(http.StatusInternalServerError, err)
		return
	}
	i := invFind(cur, in.Device)
	if i < 0 {
		fail(http.StatusUnprocessableEntity, fmt.Errorf("no device %q", in.Device))
		return
	}
	src := cur.Settings.Devices[i]
	if !device.ImportSources[src.Platform] {
		fail(http.StatusUnprocessableEntity, fmt.Errorf("%s is not a server devices can be imported from", src.Name))
		return
	}
	var cred *device.Credential
	for j := range cur.Settings.DeviceCredentials {
		if cur.Settings.DeviceCredentials[j].Name == src.Credential {
			cred = &cur.Settings.DeviceCredentials[j]
		}
	}
	if cred == nil || src.Disabled {
		fail(http.StatusUnprocessableEntity, fmt.Errorf("%s: give it a login and resume it first", src.Name))
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 120*time.Second)
	defer cancel()
	found, skipped, err := device.ImportDevices(ctx, src, *cred, cur.Settings.Devices)
	if err != nil {
		fail(http.StatusUnprocessableEntity, err)
		return
	}
	if skipped == nil {
		skipped = []device.Skipped{}
	}
	for try := 0; ; try++ {
		cur, _, err = w.Mg.LiveConfig()
		if err != nil {
			fail(http.StatusInternalServerError, err)
			return
		}
		base := core.ConfigBase(cur)
		b, _ := json.Marshal(cur)
		dc := core.NewDaemonConfig()
		if err := json.Unmarshal(b, dc); err != nil {
			fail(http.StatusInternalServerError, err)
			return
		}
		added, err := applyImport(dc, in, found)
		if err == nil {
			err = dc.Validate()
		}
		if err != nil {
			fail(http.StatusUnprocessableEntity, err)
			return
		}
		out := map[string]any{"ok": true, "data": map[string]any{"added": added, "skipped": skipped, "dry_run": in.DryRun}}
		if in.DryRun || len(added) == 0 {
			core.WriteJSON(rw, http.StatusOK, out)
			return
		}
		msg := fmt.Sprintf("imported %d devices from %s", len(added), src.Name)
		if err := w.Mg.PutConfigBase(dc, s.User, msg, base); err != nil {
			if errors.Is(err, core.ErrConfigChanged) && try < 2 {
				continue
			}
			fail(http.StatusConflict, err)
			return
		}
		names := make([]string, len(added))
		for k, d := range added {
			names[k] = d.Name
		}
		core.Infof("web: %q %s: %s (from %s)", s.User, msg, strings.Join(names, " "), core.ClientIP(r))
		core.WriteJSON(rw, http.StatusOK, out)
		return
	}
}
