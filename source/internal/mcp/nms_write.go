package mcp

import (
	"encoding/json"
	"fmt"
	"strings"

	"indir/device"
	"indir/internal/core"
)

// The device inventory over MCP: nms_inventory reads it (every caller), and nms_device_add, nms_device_change, nms_device_move
// and nms_device_remove change it one device at a time (rw callers only; each takes dry_run).  They go through
// POST /api/nms/inventory (internal/web/nms_inventory.go), which saves like the Configure pages do: validated, recorded in the
// configuration history under the caller's name, copied to every node.  The logins (user names, passwords, tokens) are not
// readable or changeable here: a device names one of the logins made in the GUI.

const mcpInventoryPath = "/api/nms/inventory"

var invDeviceProps = []core.McpProp{
	{Name: "platform", Typ: "string", Desc: "The driver: ios is SNMP for any vendor (v2c, or v3 with the options snmp_version, auth, priv); eos, nxos, iosxe, junos, aoscx, fortios, panos ... use the device's API; ping only says whether it answers (no login, no port); dns asks the server at the address a question (options question, type, expect; no login); tcp connects to the ports in tcp_ports (no ping, no login). nms_inventory lists them."},
	{Name: "address", Typ: "string", Desc: "Management address or host name."},
	{Name: "port", Typ: "integer", Desc: "Port; 0 is the platform's default (SNMP 161, APIs 443)."},
	{Name: "credential", Typ: "string", Desc: "The login, by name (nms_inventory lists the logins; they are made in the GUI). For SNMP v2c its token is the community. Needed by every platform but ping, dns, http and tcp."},
	{Name: "tcp_ports", Typ: "array", Desc: "TCP port numbers to connect to on the device's address every poll (the TCP tab); replaces the list. A tcp device needs at least one."},
	{Name: "tags", Typ: "array", Desc: "Tags such as site=dc1, role=core."},
	{Name: "options", Typ: "object", Desc: "Platform options, e.g. {\"snmp_version\":\"3\",\"auth\":\"sha256\",\"priv\":\"aes\"}; null removes one (change)."},
	{Name: "insecure", Typ: "boolean", Desc: "Skip checking the API's certificate."},
	{Name: "disabled", Typ: "boolean", Desc: "Keep it in the inventory but do not poll it."},
	{Name: "poll_node", Typ: "string", Desc: "Pin it to one node of its site (host name or node ID); empty: the site's nodes share it."},
	{Name: "poll_s", Typ: "integer", Desc: "How often its counters, health and probes are read, 30 to 3600 seconds; 0 (or left out) is the cluster's poll interval."},
}

var invDryRun = core.McpProp{Name: "dry_run", Typ: "boolean", Desc: "Check the change and show the result without saving it."}

func nmsWriteTools() []mcpTool {
	gw := core.McpProp{Name: "gateways", Typ: "array", Desc: "The gateways (sites), by number or name, whose nodes poll the device (nms_inventory lists them)."}
	add := append([]core.McpProp{{Name: "name", Typ: "string", Desc: "A new, unique name: letters, digits, '.', '-' and '_'.", Required: true}}, invDeviceProps...)
	add = append(add, gw, invDryRun)
	for i := range add {
		if add[i].Name == "platform" || add[i].Name == "address" { // the login is checked by the inventory: every platform but ping and tools needs one
			add[i].Required = true
		}
	}
	chg := append([]core.McpProp{{Name: "device", Typ: "string", Desc: "The device's current name.", Required: true},
		{Name: "new_name", Typ: "string", Desc: "Rename it (its history stays under the old name)."}}, invDeviceProps...)
	chg = append(chg, core.McpProp{Name: "add_tags", Typ: "array", Desc: "Tags to add."}, core.McpProp{Name: "remove_tags", Typ: "array", Desc: "Tags to remove."},
		core.McpProp{Name: "ca_pem", Typ: "string", Desc: "The CA certificate (PEM) the API's certificate must be signed by; empty removes it."}, invDryRun)
	return []mcpTool{
		{name: "nms_inventory", title: "Device inventory (settings)", noNode: true,
			desc: "The device inventory as configured: each device's platform, address, port, login name, tags, options, disabled, poll_node (pin), poll_s (its own poll interval, when it has one) and gateways; " +
				"the gateways (sites) a device can be put on, the logins by name (their secrets are never shown), the platforms and the cluster's nodes. Use it before adding, changing or moving a device.",
			props: []core.McpProp{{Name: "filter", Typ: "string", Desc: "Only devices whose name, address, platform or tags contain all these words."}},
			run:   nmsInventoryRun},
		{name: "nms_device_add", title: "Add a device", noNode: true, write: true,
			desc:  "Adds a device to the inventory and puts it on gateways; the nodes of those sites start polling it within a poll interval. Saved for the whole cluster and recorded in the configuration history under this caller.",
			props: add, run: nmsAddRun},
		{name: "nms_device_change", title: "Change a device", noNode: true, write: true,
			desc:  "Changes a device's settings: only the fields given change (options are merged; null removes one). Use nms_device_move for its gateways.",
			props: chg, run: nmsChangeRun},
		{name: "nms_device_move", title: "Move a device", noNode: true, write: true,
			desc: "Moves a device to other gateways (sites), replacing the list, and/or pins it to a node (poll_node; empty unpins). A device on no gateway is kept but not polled.",
			props: []core.McpProp{{Name: "device", Typ: "string", Desc: "The device's name.", Required: true}, gw,
				{Name: "poll_node", Typ: "string", Desc: "A node's host name or ID to poll it from; empty: the site's nodes share it."}, invDryRun},
			run: nmsMoveRun},
		{name: "nms_device_remove", title: "Remove a device", noNode: true, write: true,
			desc:  "Removes a device from the inventory and its gateways; it is no longer polled. What was already polled stays on disk until it ages out. Ask the user before removing.",
			props: []core.McpProp{{Name: "device", Typ: "string", Desc: "The device's name.", Required: true}, invDryRun},
			run:   nmsRemoveRun},
	}
}

// invHidden refuses a value as the privacy level writes it (an address with x for digits, PUBLIC-IP-3fa91c ...): the caller read a
// hidden value and must give the real one.
func invHidden(args map[string]any) error {
	var bad []string
	var walk func(k string, v any)
	walk = func(k string, v any) {
		switch t := v.(type) {
		case string:
			if core.ReToken.MatchString(t) || maskedWithX(t) || t == mcpHidden {
				bad = append(bad, k)
			}
		case []any:
			for _, x := range t {
				walk(k, x)
			}
		case map[string]any:
			for kk, x := range t {
				walk(k+"."+kk, x)
			}
		}
	}
	for k, v := range args {
		walk(k, v)
	}
	if len(bad) > 0 {
		return fmt.Errorf("%s: this is a value as the privacy level hides it, not the real one; give the real value (or leave the field out to keep it)", strings.Join(bad, ", "))
	}
	return nil
}

func invPost(c *mcpCtx, body map[string]any) (any, error) {
	if err := invHidden(c.args); err != nil {
		return nil, err
	}
	if c.args["dry_run"] == true {
		body["dry_run"] = true
	}
	b, err := c.post(mcpInventoryPath, body)
	if err != nil {
		return nil, err
	}
	return asAny(b), nil
}

// invPick copies the given argument keys into a map, as they came.
func invPick(c *mcpCtx, keys ...string) map[string]any {
	m := map[string]any{}
	for _, k := range keys {
		if v, ok := c.args[k]; ok {
			m[k] = v
		}
	}
	return m
}

var invFields = []string{"platform", "address", "port", "credential", "tags", "options", "insecure", "disabled", "poll_node", "poll_s"}

// invPorts turns tcp_ports (port numbers) into the inventory's port_checks.
func invPorts(c *mcpCtx, m map[string]any) error {
	v, ok := c.args["tcp_ports"]
	if !ok {
		return nil
	}
	l, ok := v.([]any)
	if !ok && v != nil {
		return fmt.Errorf("tcp_ports is a list of port numbers")
	}
	out := []device.PortCheck{}
	for _, x := range l {
		n, ok := x.(float64)
		if !ok || n != float64(int(n)) || n < 1 || n > 65535 {
			return fmt.Errorf("tcp_ports: %v is not a port: 1 to 65535", x)
		}
		out = append(out, device.PortCheck{Proto: "tcp", Port: int(n)})
	}
	m["port_checks"] = out
	return nil
}

func nmsAddRun(c *mcpCtx) (any, error) {
	d := invPick(c, invFields...)
	if err := invPorts(c, d); err != nil {
		return nil, err
	}
	d["name"] = c.str("name")
	if o, ok := d["options"].(map[string]any); ok {
		for k, v := range o {
			if v == nil {
				delete(o, k)
			}
		}
	}
	gws, _ := c.args["gateways"].([]any)
	return invPost(c, map[string]any{"op": "add", "device": d, "gateways": gws})
}

func nmsChangeRun(c *mcpCtx) (any, error) {
	set := invPick(c, append(invFields, "new_name", "add_tags", "remove_tags", "ca_pem")...)
	if err := invPorts(c, set); err != nil {
		return nil, err
	}
	if len(set) == 0 {
		return nil, fmt.Errorf("give at least one field to change")
	}
	raw, _ := json.Marshal(set)
	return invPost(c, map[string]any{"op": "change", "name": c.str("device"), "set": json.RawMessage(raw)})
}

func nmsMoveRun(c *mcpCtx) (any, error) {
	body := map[string]any{"op": "move", "name": c.str("device")}
	if g, ok := c.args["gateways"]; ok {
		if g == nil {
			g = []any{}
		}
		body["gateways"] = g
	}
	if _, ok := c.args["poll_node"]; ok {
		body["poll_node"] = c.str("poll_node")
	}
	return invPost(c, body)
}

func nmsRemoveRun(c *mcpCtx) (any, error) {
	return invPost(c, map[string]any{"op": "remove", "name": c.str("device")})
}

func nmsInventoryRun(c *mcpCtx) (any, error) {
	b, err := nmsGet(c, mcpInventoryPath)
	if err != nil {
		return nil, err
	}
	d := nmsData(b)
	words := strings.Fields(strings.ToLower(c.str("filter")))
	if len(words) > 0 {
		var keep []any
		devs, _ := d["devices"].([]any)
		for _, x := range devs {
			r, _ := x.(map[string]any)
			hay := strings.ToLower(fmt.Sprint(r["name"], " ", r["address"], " ", r["platform"], " ", r["tags"]))
			ok := true
			for _, w := range words {
				ok = ok && strings.Contains(hay, w)
			}
			if ok {
				keep = append(keep, x)
			}
		}
		d["devices"] = keep
	}
	return d, nil
}
