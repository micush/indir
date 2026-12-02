package nms

import (
	"fmt"
	"strings"

	"indir/device"
)

// Wireless changes: a managed access point or switch that went away or came back, restarted, got another firmware, or whose
// radio moved to another channel.  The controller's answer is read as it is (device.Wireless: aps and switches are lists of
// objects), so a field a release does not send is just not compared.

func wrows(w *device.Wireless, part string) map[string]map[string]any {
	out := map[string]map[string]any{}
	if w == nil {
		return out
	}
	l, _ := w.Protocols[part].([]any)
	for _, x := range l {
		m, ok := x.(map[string]any)
		if !ok {
			continue
		}
		k := wstr(m["vdom"]) + "|" + wstr(firstAny(m["wtp_id"], m["switch-id"], m["serial"], m["name"]))
		if k != "|" {
			out[k] = m
		}
	}
	return out
}

func firstAny(v ...any) any {
	for _, x := range v {
		if wstr(x) != "" {
			return x
		}
	}
	return nil
}

func wstr(v any) string {
	switch t := v.(type) {
	case nil:
		return ""
	case string:
		return t
	case float64:
		return fmt.Sprint(int64(t))
	}
	return fmt.Sprint(v)
}

func wnum(v any) int64 {
	f, _ := v.(float64)
	return int64(f)
}

func wstate(m map[string]any) string {
	return strings.ToLower(strings.TrimSpace(wstr(firstAny(m["connection_state"], m["status"], m["state"]))))
}

func wname(m map[string]any) string {
	return wstr(firstAny(m["name"], m["wtp_id"], m["switch-id"], m["serial"]))
}

func wirelessChanges(old, nu *Snapshot) []Event {
	var out []Event
	ev := func(subj, from, to, sev, text string) {
		out = append(out, Event{T: nu.At, Device: nu.Device, Node: nu.Node, Kind: "wireless", Subject: subj, From: from, To: to, Severity: sev, Text: text})
	}
	for _, part := range []struct{ key, what string }{{"aps", "Access point"}, {"switches", "Switch"}} {
		was, now := wrows(old.Wireless, part.key), wrows(nu.Wireless, part.key)
		for _, k := range sortedMapKeys(now) {
			c, o := now[k], was[k]
			if o == nil {
				continue // a new one is an inventory event already
			}
			name := wname(c)
			if a, b := wstate(o), wstate(c); a != b && a != "" && b != "" {
				if b == "connected" || b == "up" || b == "online" {
					ev(name, a, b, "ok", part.what+" "+name+" is back ("+b+")")
				} else {
					ev(name, a, b, "bad", part.what+" "+name+" is "+b+" (was "+a+")")
				}
			}
			if a, b := wnum(o["last_reboot_time_raw"]), wnum(c["last_reboot_time_raw"]); a > 0 && b > a+60 { // the boot time is worked out by the controller from the AP's uptime, so it wobbles by seconds between polls (and moves when the controller loses the AP for a moment): only a jump of a minute or more is a restart
				ev(name, "", "", "warn", part.what+" "+name+" restarted")
			}
			if a, b := wstr(o["os_version"]), wstr(c["os_version"]); a != "" && b != "" && a != b {
				ev(name, a, b, "info", part.what+" "+name+" firmware "+a+" → "+b)
			}
			ro, rc := radios(o), radios(c)
			for id, r := range rc {
				if p, ok := ro[id]; ok && p != r && p != "" && r != "" {
					ev(name, p, r, "info", part.what+" "+name+" radio "+id+" moved from channel "+p+" to "+r)
				}
			}
		}
	}
	return out
}

// radios maps a radio's number to the channel it is on.
func radios(m map[string]any) map[string]string {
	out := map[string]string{}
	l, _ := m["radio"].([]any)
	for _, x := range l {
		if r, ok := x.(map[string]any); ok && wnum(r["oper_chan"]) > 0 {
			out[wstr(r["radio_id"])] = wstr(r["oper_chan"])
		}
	}
	return out
}
