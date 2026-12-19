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
	core.WriteJSON(rw, http.StatusOK, map[string]any{"ok": true, "data": map[string]any{"shutdown": device.ShutdownPlatforms(), "reboot": device.RebootPlatforms(), "description": device.DescriptionPlatforms(), "clear": device.ClearPlatforms(), "vlan": device.VLANPlatforms()}})
}

type portChangeReq struct {
	Name   string   `json:"name"`
	Action string   `json:"action"`
	Ports  []string `json:"ports"`
	Value  string   `json:"value"` // description: the text
}

// handleNMSPortChange shuts down or brings up ports of a device, or sets or removes their description (name, action
// shutdown|no_shutdown|description|clear_description|clear_counters, ports, value for a description).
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
	ctx, cancel := context.WithTimeout(r.Context(), 170*time.Second)
	defer cancel()
	rep, err := nms.Svc.ChangePorts(ctx, q.Name, q.Action, q.Ports, q.Value, s.User)
	if err != nil {
		core.JsonError(rw, http.StatusBadGateway, err.Error())
		return
	}
	nms.Svc.Recheck(ctx, q.Name)
	core.WriteJSON(rw, http.StatusOK, map[string]any{"ok": true, "data": rep})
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
	ctx, cancel := context.WithTimeout(r.Context(), 170*time.Second)
	defer cancel()
	rep, err := nms.Svc.Reboot(ctx, q.Name, s.User)
	if err != nil {
		core.JsonError(rw, http.StatusBadGateway, err.Error())
		return
	}
	core.WriteJSON(rw, http.StatusOK, map[string]any{"ok": true, "data": rep})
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
	ctx, cancel := context.WithTimeout(r.Context(), 170*time.Second)
	defer cancel()
	rep, err := nms.Svc.SetAccessVLAN(ctx, q.Name, q.Port, q.VLAN, s.User)
	if err != nil {
		core.JsonError(rw, http.StatusBadGateway, err.Error())
		return
	}
	nms.Svc.Recheck(ctx, q.Name)
	core.WriteJSON(rw, http.StatusOK, map[string]any{"ok": true, "data": rep})
}
