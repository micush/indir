package web

import (
	"context"
	"net/http"
	"strings"
	"time"

	"indir/device"
	"indir/internal/core"
	"indir/internal/nms"
)

// What the monitor's pages change on a device itself: a port's admin state, description and counters, and a restart.  A read-only account never gets here
// (authedCT refuses every POST of one); the poller node does the work with the device's own login (nms/devwrite.go).

// handleNMSWrites says which platforms the pages may shut a port down on, or restart.
func (w *WebServer) handleNMSWrites(rw http.ResponseWriter, r *http.Request, s *Session) {
	core.WriteJSON(rw, http.StatusOK, map[string]any{"ok": true, "data": map[string]any{"shutdown": device.ShutdownPlatforms(), "reboot": device.RebootPlatforms(), "description": device.DescriptionPlatforms(), "clear": device.ClearPlatforms(), "vlan": device.VLANPlatforms(), "peer": device.PeerAdminPlatforms()}})
}

type portChangeReq struct {
	Name   string   `json:"name"`
	Action string   `json:"action"`
	Ports  []string `json:"ports"`
	Value  string   `json:"value"` // description: the text
}

// inBackground runs a change on a device that can take a minute to answer, without keeping the page waiting: a failure is kept as
// a warning event of the device (a change that worked is kept by the node that did it).  port is empty for a whole device.
func inBackground(dev, port, what, who string, run func(ctx context.Context) error) {
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 170*time.Second)
		defer cancel()
		if err := run(ctx); err != nil {
			nms.Svc.ChangeFailed(dev, port, what, err, who)
			return
		}
		nms.Svc.Recheck(ctx, dev)
	}()
}

// handleNMSPortChange shuts down or brings up ports of a device, or sets or removes their description (name, action
// shutdown|no_shutdown|description|clear_description|clear_counters, ports, value for a description).  All but clear_counters
// answer at once (202) and run in the background.
func (w *WebServer) handleNMSPortChange(rw http.ResponseWriter, r *http.Request, s *Session) {
	if !w.nmsGate(rw) {
		return
	}
	var q portChangeReq
	if !core.ReadJSON(rw, r, 64<<10, &q) {
		return
	}
	if q.Name == "" || len(q.Ports) == 0 {
		core.JsonError(rw, http.StatusBadRequest, "name is the device and ports the ports")
		return
	}
	switch q.Action {
	case device.ActShutdown, device.ActNoShutdown, device.ActDescription, device.ActClearDescription, device.ActClearCounters:
		// a switch can take a minute to answer: the page is not kept waiting.  The result is an event of the device (a change that
		// worked is kept by the node that did it, one that failed here), and the page reads the ports again a little later.
		inBackground(q.Name, strings.Join(q.Ports, ", "), strings.ReplaceAll(q.Action, "_", " "), s.User, func(ctx context.Context) error {
			_, err := nms.Svc.ChangePorts(ctx, q.Name, q.Action, q.Ports, q.Value, s.User)
			return err
		})
		core.WriteJSON(rw, http.StatusAccepted, map[string]any{"ok": true, "queued": true})
		return
	}
	core.JsonError(rw, http.StatusBadRequest, "action: shutdown, no_shutdown, description, clear_description or clear_counters")
}

type rebootReq struct {
	Name    string `json:"name"`
	Confirm string `json:"confirm"` // the device's name again: a restart is asked for twice
}

// handleNMSReboot restarts a device (name, and confirm: the name again).
func (w *WebServer) handleNMSReboot(rw http.ResponseWriter, r *http.Request, s *Session) {
	if !w.nmsGate(rw) {
		return
	}
	var q rebootReq
	if !core.ReadJSON(rw, r, 4<<10, &q) {
		return
	}
	if q.Name == "" || !strings.EqualFold(strings.TrimSpace(q.Confirm), q.Name) {
		core.JsonError(rw, http.StatusBadRequest, "confirm must be the device's name")
		return
	}
	who := s.User
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 170*time.Second)
		defer cancel()
		if _, err := nms.Svc.Reboot(ctx, q.Name, who); err != nil {
			nms.Svc.ChangeFailed(q.Name, "", "restart", err, who)
		}
	}()
	core.WriteJSON(rw, http.StatusAccepted, map[string]any{"ok": true, "queued": true})
}

type portVLANReq struct {
	Name string `json:"name"`
	Port string `json:"port"`
	VLAN int    `json:"vlan"`
}

// handleNMSPortVLAN puts an access port in another VLAN (name, port, vlan).  A port that is not an access port is refused.
func (w *WebServer) handleNMSPortVLAN(rw http.ResponseWriter, r *http.Request, s *Session) {
	if !w.nmsGate(rw) {
		return
	}
	var q portVLANReq
	if !core.ReadJSON(rw, r, 4<<10, &q) {
		return
	}
	if q.Name == "" || q.Port == "" || q.VLAN < 1 || q.VLAN > 4094 {
		core.JsonError(rw, http.StatusBadRequest, "name is the device, port the port and vlan 1 to 4094")
		return
	}
	inBackground(q.Name, q.Port, "VLAN change", s.User, func(ctx context.Context) error {
		_, err := nms.Svc.SetAccessVLAN(ctx, q.Name, q.Port, q.VLAN, s.User)
		return err
	})
	core.WriteJSON(rw, http.StatusAccepted, map[string]any{"ok": true, "queued": true})
}

type peerAdminReq struct {
	Name    string `json:"name"`
	Address string `json:"address"`
	VRF     string `json:"vrf"`
	Action  string `json:"action"` // shutdown | no_shutdown
}

// handleNMSPeerAdmin shuts a BGP neighbor down or brings it back (name, address, vrf, action).  It answers at once; the result is an
// event of the device, as for a port.
func (w *WebServer) handleNMSPeerAdmin(rw http.ResponseWriter, r *http.Request, s *Session) {
	if !w.nmsGate(rw) {
		return
	}
	var q peerAdminReq
	if !core.ReadJSON(rw, r, 4<<10, &q) {
		return
	}
	if q.Name == "" || q.Address == "" || (q.Action != device.ActShutdown && q.Action != device.ActNoShutdown) {
		core.JsonError(rw, http.StatusBadRequest, "name is the device, address the neighbor and action shutdown or no_shutdown")
		return
	}
	inBackground(q.Name, "", "BGP neighbor "+q.Address+" "+strings.ReplaceAll(q.Action, "_", " "), s.User, func(ctx context.Context) error {
		_, err := nms.Svc.SetPeerAdmin(ctx, q.Name, q.Address, q.VRF, q.Action, s.User)
		return err
	})
	core.WriteJSON(rw, http.StatusAccepted, map[string]any{"ok": true, "queued": true})
}
