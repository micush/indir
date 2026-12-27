package web

import (
	"context"
	"net/http"
	"time"

	"indir/internal/core"
	"indir/internal/nms"
)

// Configure ▸ Devices ▸ DNS and ▸ Descriptions: what the last run did, and starting one (internal/nms/ifauto.go).

const ifAutoWait = 40 * time.Second

type ifAutoReq struct {
	Action string `json:"action"` // preview, run or (DNS) remove
}

// GET /api/nms/ifdns: the registration of the interfaces in DNS, and the last preview of it.
func (w *WebServer) handleIfDNS(rw http.ResponseWriter, r *http.Request, _ *Session) {
	if !w.nmsGate(rw) {
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), ifAutoWait)
	defer cancel()
	core.WriteJSON(rw, http.StatusOK, map[string]any{"ok": true, "data": nms.Svc.IfDNSStatus(ctx), "nodes": w.nmsNodeNames()})
}

// POST /api/nms/ifdns {action}: preview, run, or remove (everything that was registered is taken out).  It runs in the background.
func (w *WebServer) handleIfDNSRun(rw http.ResponseWriter, r *http.Request, s *Session) {
	if !w.nmsGate(rw) {
		return
	}
	var q ifAutoReq
	if !core.ReadJSON(rw, r, 4<<10, &q) {
		return
	}
	if q.Action != "preview" && q.Action != "run" && q.Action != "remove" {
		core.JsonError(rw, http.StatusBadRequest, "action: preview, run or remove")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), ifAutoWait)
	defer cancel()
	if err := nms.Svc.RunIfDNS(ctx, q.Action == "preview", q.Action == "remove", s.User); err != nil {
		core.JsonError(rw, http.StatusConflict, err.Error())
		return
	}
	core.WriteJSON(rw, http.StatusAccepted, map[string]any{"ok": true, "started": true})
}

// GET /api/nms/ifdesc: the interface descriptions, and the last preview of them.
func (w *WebServer) handleIfDesc(rw http.ResponseWriter, r *http.Request, _ *Session) {
	if !w.nmsGate(rw) {
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), ifAutoWait)
	defer cancel()
	core.WriteJSON(rw, http.StatusOK, map[string]any{"ok": true, "data": nms.Svc.IfDescStatus(ctx), "nodes": w.nmsNodeNames()})
}

// POST /api/nms/ifdesc {action}: preview or run, on every node for the devices it polls.  It runs in the background.
func (w *WebServer) handleIfDescRun(rw http.ResponseWriter, r *http.Request, s *Session) {
	if !w.nmsGate(rw) {
		return
	}
	var q ifAutoReq
	if !core.ReadJSON(rw, r, 4<<10, &q) {
		return
	}
	if q.Action != "preview" && q.Action != "run" {
		core.JsonError(rw, http.StatusBadRequest, "action: preview or run")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), ifAutoWait)
	defer cancel()
	if err := nms.Svc.RunIfDesc(ctx, q.Action == "preview", s.User); err != nil {
		core.JsonError(rw, http.StatusConflict, err.Error())
		return
	}
	core.WriteJSON(rw, http.StatusAccepted, map[string]any{"ok": true, "started": true})
}
