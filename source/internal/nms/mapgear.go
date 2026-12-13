package nms

import (
	"regexp"
	"strings"

	"indir/device"
)

// The maps show the network's own gear and nothing else: firewalls, switches, routers and access points.

// gearPlatforms are the platforms of devices that are such gear.  A device of a platform that cannot say what it is (only
// pinged, or read through another system) is gear when what hears it says so.
var (
	gearPlatforms   = map[string]bool{"ios": true, "iosxe": true, "nxos": true, "eos": true, "junos": true, "aoscx": true, "fortios": true, "fortiap": true, "panos": true, "aci": true, "meraki": true}
	unsurePlatforms = map[string]bool{"ping": true, "observium": true, "": true}
)

var (
	phoneName = regexp.MustCompile(`(?i)^(sep[0-9a-f]{12}|phone)`)
	apName    = regexp.MustCompile(`(?i)^(fortiap|ap[-_0-9])`)
	apDesc    = regexp.MustCompile(`(?i)access[- ]point|air-ap|fortiap`)
	// network operating systems, several of which also say "Linux"
	nosDesc = regexp.MustCompile(`(?i)sonic|cumulus|arista|arubaos|junos|juniper|nx-os|ios software|ios[- ]xe|routeros|mikrotik|openwrt|vyos|pfsense|opnsense`)
	// what runs on computers and what hangs off them
	hostDesc = regexp.MustCompile(`(?i)linux|windows|esxi|vmware|freebsd|darwin|mac ?os|\bucs|cimc|phone|printer|camera`)
	gearDesc = regexp.MustCompile(`(?i)cisco|catalyst|nexus|aruba|procurve|comware|fortiswitch|fortigate|palo alto|pan-os|ubiquiti|unifi|edgeswitch|extreme|brocade|netgear|meraki|huawei|os10|dell.*networking|switch|router|firewall`)
)

const apMark = "[ap]" // added to a neighbor's description where it announced that it is an access point

// gearNeighbor reports whether what was heard of a neighbor says it is network gear.  A neighbor that says nothing of itself
// (a server's network card announces only its MAC address) is not.
func gearNeighbor(nb device.Neighbor) bool {
	name, desc := strings.TrimSpace(nb.RemoteName), strings.ReplaceAll(nb.RemoteDesc, endpointMark, "")
	switch {
	case phoneName.MatchString(name):
		return false
	case apName.MatchString(name), strings.Contains(desc, apMark), apDesc.MatchString(desc), nosDesc.MatchString(desc):
		return true
	case hostDesc.MatchString(desc):
		return false
	}
	return gearDesc.MatchString(desc)
}

func (n MapNode) isGear() bool {
	switch n.Kind {
	case "internet", "external": // a routing neighbor that is not polled is a router
		return true
	case "other":
		return n.gear
	case "device", "foreign":
		return gearPlatforms[n.Platform] || unsurePlatforms[n.Platform] && n.gear
	}
	return false
}

// noMapTag on a device keeps it off the Layer 2 and Layer 3 drawings.
const noMapTag = "nomap"

// untagged takes the devices named in hidden off a drawing, with their lines.
func untagged(rep MapReply, hidden map[string]bool) MapReply {
	if len(hidden) == 0 {
		return rep
	}
	gone := map[string]bool{}
	nodes := []MapNode{}
	for _, n := range rep.Nodes {
		if n.Device != "" && hidden[n.Device] {
			gone[n.ID] = true
		} else {
			nodes = append(nodes, n)
		}
	}
	links := []MapLink{}
	for _, l := range rep.Links {
		if !gone[l.A] && !gone[l.B] {
			links = append(links, l)
		}
	}
	rep.Nodes, rep.Links = nodes, links
	return rep
}

// networkOnly takes everything that is not network gear off a drawing, with its lines.  A subnet stays while two or more of
// the gear are in it, and the Internet while something is below it.
func networkOnly(rep MapReply) MapReply {
	gear := map[string]bool{}
	for _, n := range rep.Nodes {
		gear[n.ID] = n.isGear()
	}
	for _, n := range rep.Nodes {
		if n.Kind != "subnet" {
			continue
		}
		in := map[string]bool{}
		for _, l := range rep.Links {
			if l.A == n.ID && gear[l.B] {
				in[l.B] = true
			}
			if l.B == n.ID && gear[l.A] {
				in[l.A] = true
			}
		}
		gear[n.ID] = len(in) > 1
	}
	links, linked := []MapLink{}, map[string]bool{}
	for _, l := range rep.Links {
		if gear[l.A] && gear[l.B] {
			links = append(links, l)
			linked[l.A], linked[l.B] = true, true
		}
	}
	nodes := []MapNode{}
	for _, n := range rep.Nodes {
		if gear[n.ID] && (linked[n.ID] || n.Kind != "internet") {
			nodes = append(nodes, n)
		}
	}
	rep.Nodes, rep.Links = nodes, links
	return rep
}
