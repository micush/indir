package web

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"indir/device"
	"indir/internal/core"
)

// The device inventory, one change at a time: GET /api/nms/inventory reads it without the logins' secrets, and
// POST /api/nms/inventory adds, changes, moves or removes one device.  The change is made on the configuration as it is saved
// now and saved through the same path as the Configure pages (validated, recorded in the configuration history, copied to the
// other nodes), with the configuration it was made on as the base, so a save in between is never overwritten.  The MCP device
// tools use these routes; a read-only session is refused by authedCT like any other change.

// InvDevice is a device as the inventory routes show it: its saved settings and the gateways whose nodes poll it.
type InvDevice struct {
	device.Device
	Gateways []int `json:"gateways"`
}

// InvGateway is a gateway a device can be put on.
type InvGateway struct {
	ID   int    `json:"id"`
	Name string `json:"name,omitempty"`
}

// InvChange is one change.  Op is add, change, move or remove.
type InvChange struct {
	Op   string `json:"op"`
	Name string `json:"name"` // the device changed, moved or removed
	// change: several devices at once, instead of name.  set may then hold only disabled (pause, resume).
	Names  []string        `json:"names,omitempty"`
	Device *device.Device  `json:"device,omitempty"` // add: the new device
	Set    json.RawMessage `json:"set,omitempty"`    // change: the fields to set (see invSet)
	// add and move: the gateways (number or name) whose nodes poll it; move replaces the list.  nil keeps it (move).
	Gateways []any `json:"gateways,omitempty"`
	// move: the node to pin it to (host name or node ID), "" to unpin; nil leaves it.
	PollNode *string `json:"poll_node,omitempty"`
	DryRun   bool    `json:"dry_run,omitempty"`
	// add and change: a new login (Configure ▸ Devices ▸ Logins) made with the change, which the device (device.credential, or set.credential)
	// then names.  Only the GUI sends it: the MCP device tools build their own bodies, and logins are made in the GUI.
	Login *device.Credential `json:"login,omitempty"`
}

// invSet are the fields a change may set.  A field left out is kept; options are merged (a null value removes that option).
type invSet struct {
	NewName    *string            `json:"new_name"`
	Platform   *string            `json:"platform"`
	Address    *string            `json:"address"`
	Port       *int               `json:"port"`
	Credential *string            `json:"credential"`
	Tags       *[]string          `json:"tags"`
	AddTags    []string           `json:"add_tags"`
	RemoveTags []string           `json:"remove_tags"`
	Options    map[string]*string `json:"options"`
	// the watched services are added to and removed from the list the device has now (not replaced by a list the caller read earlier)
	// LinkRates sets or clears (null) the rate the provider sells on an interface: {"wan1": {"in_mbps": 300, "out_mbps": 100}}
	LinkRates map[string]*device.LinkRate `json:"link_rates"`
	// IfTags sets (a list) or clears (null or empty) the tags of interfaces: {"Te0/0/1": ["transit", "acme"]}
	IfTags map[string][]string `json:"if_tags"`
	// Notes replaces the device's free-text notes (an empty string clears them)
	Notes *string `json:"notes"`
	// PortChecks replaces the list of ports tested (an empty list clears it)
	PortChecks *[]device.PortCheck `json:"port_checks"`
	// ReplaceServices says that options.services is meant to replace the list (the Edit dialog, a script).  Without it a list that
	// drops names is refused: a page from before the add_services/remove_services calls replaced the whole list with what it knew.
	ReplaceServices bool     `json:"replace_services"`
	AddServices     []string `json:"add_services"`
	RemoveServices  []string `json:"remove_services"`
	Insecure        *bool    `json:"insecure"`
	CAPEM           *string  `json:"ca_pem"`
	Disabled        *bool    `json:"disabled"`
	PollNode        *string  `json:"poll_node"`
	PollSec         *int     `json:"poll_s"` // 0: the cluster's poll interval
}

func invGateways(dc *core.DaemonConfig) []InvGateway {
	var out []InvGateway
	for _, g := range dc.Groups {
		out = append(out, InvGateway{ID: g.GroupID, Name: g.Name})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out
}

func invDevices(dc *core.DaemonConfig) []InvDevice {
	var out []InvDevice
	for _, d := range dc.Settings.Devices {
		out = append(out, InvDevice{Device: d, Gateways: invGatewaysOf(dc, d.Name)})
	}
	return out
}

func invGatewaysOf(dc *core.DaemonConfig, name string) []int {
	gws := []int{}
	for _, g := range dc.Groups {
		if core.ContainsStr(g.Devices, name) {
			gws = append(gws, g.GroupID)
		}
	}
	return gws
}

// invResolve turns gateway numbers or names into group IDs.
func invResolve(dc *core.DaemonConfig, refs []any) ([]int, error) {
	var ids []int
	for _, r := range refs {
		var s string
		switch v := r.(type) {
		case float64:
			s = strconv.Itoa(int(v))
		case string:
			s = strings.TrimSpace(v)
		default:
			return nil, fmt.Errorf("gateway %v: a number or a name", r)
		}
		found := 0
		for _, g := range dc.Groups {
			if strconv.Itoa(g.GroupID) == s || (g.Name != "" && strings.EqualFold(g.Name, s)) {
				found = g.GroupID
				break
			}
		}
		if found == 0 {
			var names []string
			for _, g := range invGateways(dc) {
				names = append(names, strings.TrimSpace(fmt.Sprintf("%d %s", g.ID, g.Name)))
			}
			return nil, fmt.Errorf("no gateway %q (the gateways: %s)", s, strings.Join(names, ", "))
		}
		if !containsInt(ids, found) {
			ids = append(ids, found)
		}
	}
	return ids, nil
}

func containsInt(a []int, v int) bool {
	for _, x := range a {
		if x == v {
			return true
		}
	}
	return false
}

// invPlace puts the device on exactly the gateways ids (and takes it off the others).
func invPlace(dc *core.DaemonConfig, name string, ids []int) {
	for i := range dc.Groups {
		g := &dc.Groups[i]
		var keep []string
		for _, n := range g.Devices {
			if n != name {
				keep = append(keep, n)
			}
		}
		if containsInt(ids, g.GroupID) {
			keep = append(keep, name)
		}
		g.Devices = keep
	}
}

func invFind(dc *core.DaemonConfig, name string) int {
	for i, d := range dc.Settings.Devices {
		if strings.EqualFold(d.Name, name) {
			return i
		}
	}
	return -1
}

// ApplyInvChange makes ch on dc and says what it did.  dc is validated afterwards by the caller.
func ApplyInvChange(dc *core.DaemonConfig, ch InvChange) (string, string, error) {
	if ch.Names != nil {
		msg, err := applyInvPause(dc, ch)
		return "", msg, err
	}
	made := ""
	if ch.Login != nil && (ch.Op == "add" || ch.Op == "change") {
		l := *ch.Login
		l.Name = strings.TrimSpace(l.Name)
		if !invLoginName.MatchString(l.Name) {
			return "", "", fmt.Errorf("the login name %q can't be used: up to 64 letters, digits, '.', '-' or '_', starting with a letter or digit", l.Name)
		}
		for _, c := range dc.Settings.DeviceCredentials {
			if strings.EqualFold(c.Name, l.Name) {
				return "", "", fmt.Errorf("there is a login called %s already: pick it from the list, or give the new one another name", c.Name)
			}
		}
		if l.Password == "" && l.Token == "" {
			return "", "", errors.New("a new login needs a password or a token (for SNMP v2c, the community in Token)")
		}
		dc.Settings.DeviceCredentials = append(dc.Settings.DeviceCredentials, l)
		made = " and a new login " + l.Name
	}
	name, msg, err := applyInvChange(dc, ch)
	if err == nil {
		msg += made
	}
	return name, msg, err
}

// applyInvPause pauses or resumes every device of ch.Names in one change, or none of them when a name is unknown.
func applyInvPause(dc *core.DaemonConfig, ch InvChange) (string, error) {
	var set map[string]*bool
	if ch.Op != "change" || ch.Name != "" || ch.Login != nil || json.Unmarshal(ch.Set, &set) != nil || len(set) != 1 || set["disabled"] == nil {
		return "", errors.New(`names: only with op change and set {"disabled": true or false}, without name or login`)
	}
	off := *set["disabled"]
	var idx []int
	for _, n := range ch.Names {
		i := invFind(dc, n)
		if i < 0 {
			return "", fmt.Errorf("no device %q: nothing was changed", n)
		}
		if dc.Settings.Devices[i].Disabled != off && !containsInt(idx, i) {
			idx = append(idx, i)
		}
	}
	if len(idx) == 0 {
		return "", errors.New("change: nothing to change")
	}
	var done []string
	for _, i := range idx {
		dc.Settings.Devices[i].Disabled = off
		done = append(done, dc.Settings.Devices[i].Name)
	}
	verb := "resumed "
	if off {
		verb = "paused "
	}
	return verb + strings.Join(done, ", "), nil
}

var invLoginName = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,63}$`)

func applyInvChange(dc *core.DaemonConfig, ch InvChange) (string, string, error) {
	switch ch.Op {
	case "add":
		if ch.Device == nil || ch.Device.Name == "" {
			return "", "", errors.New("add: device with at least name, platform, address and (but for ping) credential")
		}
		d := *ch.Device
		d.Unattached = false
		if invFind(dc, d.Name) >= 0 {
			return "", "", fmt.Errorf("there is already a device %s (change or move it instead)", d.Name)
		}
		ids, err := invResolve(dc, ch.Gateways)
		if err != nil {
			return "", "", err
		}
		dc.Settings.Devices = append(dc.Settings.Devices, d)
		invPlace(dc, d.Name, ids)
		msg := "added " + d.Name
		if len(ids) == 0 {
			msg += " (on no gateway: it is kept but not polled until it is moved onto one)"
		}
		return d.Name, msg, nil
	case "change", "move", "remove":
	default:
		return "", "", fmt.Errorf("op %q: add, change, move or remove", ch.Op)
	}
	i := invFind(dc, ch.Name)
	if i < 0 {
		return "", "", fmt.Errorf("no device %q", ch.Name)
	}
	d := &dc.Settings.Devices[i]
	name := d.Name
	switch ch.Op {
	case "remove":
		dc.Settings.Devices = append(dc.Settings.Devices[:i:i], dc.Settings.Devices[i+1:]...)
		invPlace(dc, name, nil)
		return name, "removed " + name + " (what was polled stays on disk until it ages out)", nil
	case "move":
		var did []string
		if ch.Gateways != nil {
			ids, err := invResolve(dc, ch.Gateways)
			if err != nil {
				return "", "", err
			}
			invPlace(dc, name, ids)
			did = append(did, fmt.Sprintf("gateways %v", ids))
		}
		if ch.PollNode != nil {
			d.PollNode = strings.TrimSpace(*ch.PollNode)
			did = append(did, "poll from "+core.FirstNonEmpty(d.PollNode, "any node"))
		}
		if len(did) == 0 {
			return "", "", errors.New("move: give gateways, poll_node or both")
		}
		return name, "moved " + name + ": " + strings.Join(did, ", "), nil
	}
	// change
	var s invSet
	dec := json.NewDecoder(strings.NewReader(string(ch.Set)))
	dec.DisallowUnknownFields()
	if len(ch.Set) == 0 || dec.Decode(&s) != nil {
		var probe map[string]any
		if err := json.Unmarshal(ch.Set, &probe); err != nil || len(probe) == 0 {
			return "", "", errors.New("change: set holds the fields to change")
		}
		return "", "", errors.New("change: set takes new_name, platform, address, port, credential, tags, add_tags, remove_tags, options, add_services, remove_services, insecure, ca_pem, disabled, poll_node, poll_s, notes")
	}
	var did []string
	str := func(field string, dst *string, v *string) {
		if v != nil {
			*dst = strings.TrimSpace(*v)
			did = append(did, field)
		}
	}
	str("platform", &d.Platform, s.Platform)
	str("address", &d.Address, s.Address)
	str("credential", &d.Credential, s.Credential)
	str("ca_pem", &d.CAPEM, s.CAPEM)
	str("poll_node", &d.PollNode, s.PollNode)
	if s.Port != nil {
		d.Port, did = *s.Port, append(did, "port")
	}
	if s.PollSec != nil {
		d.PollSec, did = *s.PollSec, append(did, "poll_s")
	}
	if s.Insecure != nil {
		d.Insecure, did = *s.Insecure, append(did, "insecure")
	}
	if s.Disabled != nil {
		d.Disabled, did = *s.Disabled, append(did, "disabled")
	}
	if s.Tags != nil {
		d.Tags, did = append([]string(nil), *s.Tags...), append(did, "tags")
	}
	for _, t := range s.AddTags {
		if t = strings.TrimSpace(t); t != "" && !core.ContainsStr(d.Tags, t) {
			d.Tags = append(d.Tags, t)
		}
	}
	if len(s.RemoveTags) > 0 {
		var keep []string
		for _, t := range d.Tags {
			if !core.ContainsStr(s.RemoveTags, t) {
				keep = append(keep, t)
			}
		}
		d.Tags = keep
	}
	if len(s.AddTags)+len(s.RemoveTags) > 0 && s.Tags == nil {
		did = append(did, "tags")
	}
	if v, ok := s.Options["services"]; ok && !s.ReplaceServices && len(s.AddServices)+len(s.RemoveServices) == 0 {
		have, _ := device.ParseServices(d.Options["services"])
		var want []string
		if v != nil {
			want, _ = device.ParseServices(*v)
		}
		var lost []string
		for _, n := range have {
			if !core.ContainsStr(want, n) {
				lost = append(lost, n)
			}
		}
		if len(lost) > 0 {
			return "", "", fmt.Errorf("change: this would drop %d watched service(s) of %s (%s). The page is older than the daemon: reload it (Ctrl+F5) and choose the services again. To replace the list on purpose send replace_services: true. Nothing was changed", len(lost), name, strings.Join(lost, ", "))
		}
	}
	if len(s.AddServices)+len(s.RemoveServices) > 0 {
		cur, _ := device.ParseServices(d.Options["services"])
		for _, n := range s.AddServices {
			if !core.ContainsStr(cur, n) {
				cur = append(cur, n)
			}
		}
		var keep []string
		for _, n := range cur {
			if !core.ContainsStr(s.RemoveServices, n) {
				keep = append(keep, n)
			}
		}
		if s.Options == nil {
			s.Options = map[string]*string{}
		}
		was, _ := device.ParseServices(d.Options["services"])
		did = append(did, "services "+strings.Join(was, ",")+" → "+strings.Join(keep, ",")) // the history says what the list was and became
		if len(keep) == 0 {
			s.Options["services"] = nil
		} else {
			v := strings.Join(keep, ",")
			s.Options["services"] = &v
		}
	}
	if s.Notes != nil {
		if len(*s.Notes) > device.MaxNotes {
			return "", "", fmt.Errorf("notes: up to %d bytes", device.MaxNotes)
		}
		d.Notes = *s.Notes
		did = append(did, "notes")
	}
	if s.PortChecks != nil {
		d.PortChecks = append([]device.PortCheck(nil), (*s.PortChecks)...)
		did = append(did, "port checks")
	}
	if len(s.LinkRates) > 0 {
		if d.LinkRates == nil {
			d.LinkRates = map[string]device.LinkRate{}
		}
		for k, v := range s.LinkRates {
			if v == nil {
				delete(d.LinkRates, k)
			} else {
				d.LinkRates[k] = *v
			}
		}
		if len(d.LinkRates) == 0 {
			d.LinkRates = nil
		}
		did = append(did, "link rates")
	}
	if len(s.IfTags) > 0 {
		it := map[string][]string{}
		for k, v := range d.IfTags {
			it[k] = v
		}
		for k, v := range s.IfTags {
			var clean []string
			for _, t := range v {
				if t = strings.TrimSpace(t); t != "" && len(t) <= 40 && !core.ContainsStr(clean, t) {
					clean = append(clean, t)
				}
			}
			if len(clean) == 0 {
				delete(it, k)
			} else {
				it[k] = clean
			}
		}
		d.IfTags = it
		if len(it) == 0 {
			d.IfTags = nil
		}
		did = append(did, "interface tags")
	}
	if len(s.Options) > 0 {
		if d.Options == nil {
			d.Options = map[string]string{}
		}
		for k, v := range s.Options {
			if v == nil {
				delete(d.Options, k)
			} else {
				d.Options[k] = *v
			}
		}
		if len(d.Options) == 0 {
			d.Options = nil
		}
		did = append(did, "options")
	}
	if s.NewName != nil && *s.NewName != name {
		nn := strings.TrimSpace(*s.NewName)
		if j := invFind(dc, nn); j >= 0 && j != i {
			return "", "", fmt.Errorf("there is already a device %s", nn)
		}
		d.Name = nn
		for gi := range dc.Groups {
			for k, n := range dc.Groups[gi].Devices {
				if n == name {
					dc.Groups[gi].Devices[k] = nn
				}
			}
		}
		did = append(did, "name (was "+name+"; its history stays under the old name)")
		name = nn
	}
	if len(did) == 0 {
		return "", "", errors.New("change: nothing to change")
	}
	return name, "changed " + name + ": " + strings.Join(did, ", "), nil
}

func (w *WebServer) handleNMSInventory(rw http.ResponseWriter, r *http.Request, s *Session) {
	dc, _, err := w.Mg.LiveConfig()
	if err != nil {
		core.JsonError(rw, http.StatusInternalServerError, err.Error())
		return
	}
	var logins []string
	for _, c := range dc.Settings.DeviceCredentials {
		logins = append(logins, c.Name)
	}
	core.WriteJSON(rw, http.StatusOK, map[string]any{"ok": true, "data": map[string]any{"devices": invDevices(dc), "gateways": invGateways(dc),
		"logins": logins, "platforms": device.Platforms(), "nodes": w.nmsNodeNames()}})
}

func (w *WebServer) handleNMSInventoryChange(rw http.ResponseWriter, r *http.Request, s *Session) {
	var ch InvChange
	if !core.ReadJSON(rw, r, maxBody, &ch) {
		return
	}
	for try := 0; ; try++ {
		cur, _, err := w.Mg.LiveConfig()
		if err != nil {
			core.JsonError(rw, http.StatusInternalServerError, err.Error())
			return
		}
		base := core.ConfigBase(cur)
		b, _ := json.Marshal(cur)
		dc := core.NewDaemonConfig()
		if err := json.Unmarshal(b, dc); err != nil {
			core.JsonError(rw, http.StatusInternalServerError, err.Error())
			return
		}
		name, msg, err := ApplyInvChange(dc, ch)
		if err == nil {
			err = dc.Validate()
		}
		if err != nil {
			core.JsonError(rw, http.StatusUnprocessableEntity, err.Error())
			return
		}
		out := map[string]any{"ok": true, "data": map[string]any{"done": msg, "dry_run": ch.DryRun}}
		if i := invFind(dc, name); i >= 0 {
			out["data"].(map[string]any)["device"] = InvDevice{Device: dc.Settings.Devices[i], Gateways: invGatewaysOf(dc, name)}
		}
		if ch.DryRun {
			core.WriteJSON(rw, http.StatusOK, out)
			return
		}
		if err := w.Mg.PutConfigBase(dc, s.User, msg, base); err != nil {
			if errors.Is(err, core.ErrConfigChanged) && try < 2 {
				continue // saved in between: make the change again on what is saved now
			}
			core.JsonError(rw, http.StatusConflict, err.Error())
			return
		}
		core.Infof("web: %q %s (from %s)", s.User, msg, core.ClientIP(r))
		core.WriteJSON(rw, http.StatusOK, out)
		return
	}
}
