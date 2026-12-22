package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"time"

	"indir/internal/core"
	"indir/internal/nms"
)

// cntPoint is kept for the engine's per-key counter history.
type cntPoint struct {
	at   time.Time
	q, f uint64
}

// sampleNode reads everything the rules look at, on this node.
func (e *AlertEngine) sampleNode(now time.Time) []alertSample {
	st := e.st
	if st == nil {
		return nil
	}
	var out []alertSample
	type gk struct {
		gid int
		af  string
	}
	active, local, serving, up := map[gk]bool{}, map[gk]bool{}, map[gk]bool{}, map[gk]bool{}
	for _, r := range st.Snapshot() {
		k := gk{r.GroupID, r.AF}
		if r.State == "active" {
			active[k] = true
		}
		if r.Local {
			local[k] = true
			if r.State == "active" || r.State == "forward" {
				serving[k] = true
				up[k] = r.ServiceUp
			}
		}
	}
	for k := range local {
		subj := fmt.Sprintf("group %d %s", k.gid, k.af)
		out = append(out, alertSample{Rule: "no_active_gateway", Subject: subj, Bad: !active[k], Message: "no node is the active gateway of " + subj})
		if serving[k] {
			out = append(out, alertSample{Rule: "listener_down", Subject: subj, Bad: !up[k], Message: "this node serves " + subj + " but its MCP and web listener is not serving"})
		}
	}
	if e.mg != nil && e.mg.certs != nil {
		if lc, err := e.mg.certs.Current(false); err == nil && lc != nil && !lc.Info.NotAfter.IsZero() {
			days := time.Until(lc.Info.NotAfter).Hours() / 24
			out = append(out, alertSample{Rule: "certificate_expiring", Subject: "web", Value: days, Bad: days < e.threshold("certificate_expiring"),
				Message: fmt.Sprintf("the web certificate runs out on %s (%.0f days)", lc.Info.NotAfter.Format("2006-01-02"), days)})
		}
	}
	if e.mg != nil && e.mg.backup != nil {
		if failing, enabled, msg := e.mg.backup.Failing(); enabled {
			out = append(out, alertSample{Rule: "backup_failed", Bad: failing, Message: "the last backup failed: " + msg})
		}
	}
	if h := core.Hoststats.LastNow(); h.At != 0 {
		out = append(out, alertSample{Rule: "cpu_high", Value: h.CPU, Bad: h.CPU > e.threshold("cpu_high"), Message: fmt.Sprintf("CPU is at %.0f%%", h.CPU)})
		out = append(out, alertSample{Rule: "memory_high", Value: h.MemPct, Bad: h.MemPct > e.threshold("memory_high"), Message: fmt.Sprintf("memory is %.0f%% in use", h.MemPct)})
		for _, f := range h.FS {
			out = append(out, alertSample{Rule: "disk_full", Subject: f.Mount, Value: f.Pct, Bad: f.Pct > e.threshold("disk_full"), Message: fmt.Sprintf("%s is %.0f%% full", f.Mount, f.Pct)})
		}
	}
	if nms.Svc != nil { // the devices this node polls
		for _, d := range nms.Svc.AlertStates() {
			smp := alertSample{Rule: d.Rule, Subject: d.Subject, Message: d.Message, Bad: d.Bad, Value: d.Value, Detail: d.Detail, At: d.At}
			if def, ok := core.AlertDefByID(d.Rule); ok && def.Kind == "value" {
				smp.Bad = valueBad(def.Below, d.Value, e.threshold(d.Rule))
			}
			out = append(out, smp)
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Rule < out[j].Rule })
	return out
}

// valueBad says whether a reading is past a value rule's threshold: over it, or for a rule that wants a minimum (Below) under it.
func valueBad(below bool, v, thr float64) bool {
	if below {
		return v < thr
	}
	return v > thr
}

// threshold is the rule's threshold in force.
func (e *AlertEngine) threshold(id string) float64 {
	d, _ := core.AlertDefByID(id)
	return e.cfg().Rule(d).Threshold
}

// ── the Fix menu ─────────────────────────────────────────────────────────────

var alertFixes = map[string]string{}

func (e *AlertEngine) fix(action, actor string) (string, error) {
	if e.st == nil {
		return "", errors.New("not available")
	}
	return "", errors.New("unknown action")
}

// ── the operations behind /api/alerts ────────────────────────────────────────

func (m *Mgmt) alertsOp(cmd string, raw json.RawMessage, actor string) (any, error) {
	e := m.alerts
	if e == nil {
		return nil, errors.New("alerts are not available on this node")
	}
	var a struct {
		ID      string `json:"id"`
		Closed  string `json:"closed"` // alerts.list: "0" leaves the closed ones out
		Ack     bool   `json:"ack"`
		Minutes int    `json:"minutes"`
		Action  string `json:"action"`
		// alerts.test: the mail settings on the page, tried before they are saved
		Email   *core.AlertEmail   `json:"email"`
		Webhook *core.AlertWebhook `json:"webhook"` // the one webhook as on the page
		Target  string             `json:"target"`  // email, webhook or empty (both)
	}
	if len(raw) > 0 {
		if err := json.Unmarshal(raw, &a); err != nil {
			return nil, err
		}
	}
	ok := map[string]any{"ok": true}
	switch cmd {
	case "alerts.list":
		return e.view(a.Closed != "0"), nil
	case "alerts.ack":
		return ok, e.Ack(a.ID, a.Ack, actor)
	case "alerts.silence":
		return ok, e.Silence(a.ID, a.Minutes, actor)
	case "alerts.resolve":
		return ok, e.Resolve(a.ID, actor)
	case "alerts.test":
		sent, err := e.Test(actor, a.Target, a.Email, a.Webhook)
		if err != nil {
			return nil, err
		}
		return map[string]any{"ok": true, "sent": sent}, nil
	case "alerts.fix":
		view := e.View()
		var allowed bool
		for _, al := range view.Alerts {
			if al.ID == a.ID {
				d, _ := core.AlertDefByID(al.Rule)
				allowed = core.ContainsStr(d.Fix, a.Action)
			}
		}
		if !allowed {
			return nil, errors.New("that action does not go with that alert")
		}
		msg, err := e.fix(a.Action, actor)
		if err != nil {
			return nil, err
		}
		core.Warnf("alerts: %q ran %q for an alert", actor, alertFixes[a.Action])
		return map[string]any{"ok": true, "message": msg}, nil
	}
	return nil, fmt.Errorf("unknown command %q", cmd)
}
