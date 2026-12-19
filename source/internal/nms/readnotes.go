package nms

import (
	"sort"
	"strings"
)

// What a device could not be read for is not shown between the cards of the Monitor pages: it goes to the log, once, when it
// appears or changes (readNotes lists it, readNoteChanges says what is new since the last poll).

func readNotes(sn *Snapshot) map[string]string {
	out := map[string]string{}
	if sn == nil {
		return out
	}
	if sn.Peers != nil {
		for proto, why := range sn.Peers.Unavailable {
			if why = strings.TrimSpace(why); why != "" {
				out["peers "+proto] = strings.ToUpper(proto) + " not read: " + why
			}
		}
	}
	if sn.RoutesErr != "" {
		out["routes"] = "routing table not read: " + sn.RoutesErr
	} else if e := sn.Errors["routes"]; e != "" {
		out["routes"] = "routing table not read: " + e
	}
	if sn.L2Err != "" {
		out["l2"] = "MAC, ARP and VLAN tables not read: " + sn.L2Err
	}
	return out
}

// readNoteChanges lists the notes of nu that old did not have, or had with other words.
func readNoteChanges(old, nu *Snapshot) []string {
	was, now := readNotes(old), readNotes(nu)
	var out []string
	for k, v := range now {
		if was[k] != v {
			out = append(out, v)
		}
	}
	sort.Strings(out)
	return out
}
