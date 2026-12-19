package device

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
)

// The access VLAN of a port, for the platforms whose own write path can be asked what a port is now: Aruba AOS-CX, Arista EOS and
// Cisco NX-OS.  Only a port that is an access port is changed: a trunk, a routed port or anything that is not a switchport is refused,
// with nothing sent.  What is done:
//
//	read    the port's mode and VLAN (AOS-CX: the interface's configuration; EOS: show interfaces PORT switchport; NX-OS: show
//	        interface PORT switchport)
//	check   the port is an access port, and the VLAN is one the device has
//	change  through the platform's own raw change (AOS-CX: a PATCH of the interface, put back if it fails; EOS: a configuration
//	        session committed with a timer and confirmed; NX-OS: lines after a checkpoint)
//	verify  read the port again; if it does not hold the VLAN, the old VLAN is set again
//
// Nothing here was run against a real device: the shapes of the answers are from the platforms' documentation and the Aruba
// pyaoscx and Ansible sources, and the tests use answers written from them.

// AccessVLANer is a driver that can put an access port in another VLAN.
type AccessVLANer interface {
	SetAccessVLAN(ctx context.Context, port string, vlan int, dry bool) (ChangeResult, error)
}

// vlanPort is what a port holds now: its mode ("access" for an access port; anything else, or "" for no switchport) and its VLAN.
type vlanPort struct {
	Mode   string
	VLAN   int
	StrRef bool // AOS-CX: the port holds its VLAN as one reference string (an old API), not as a map
}

type vlanBackend interface {
	nameOK(port string) error
	read(ctx context.Context, port string) (vlanPort, error)
	has(ctx context.Context, vlan int) (bool, error)
	raw(port string, vlan int, cur vlanPort) (Raw, error)
	RawChange(ctx context.Context, r Raw, dry bool) (RawResult, error)
}

func runAccessVLAN(ctx context.Context, b vlanBackend, port string, vlan int, dry bool) (ChangeResult, error) {
	res := ChangeResult{DryRun: dry, Changes: []PortChange{}}
	if vlan < 1 || vlan > 4094 {
		return res, fmt.Errorf("VLAN %d: 1 to 4094", vlan)
	}
	if err := b.nameOK(port); err != nil {
		return res, err
	}
	cur, err := b.read(ctx, port)
	if err != nil {
		return res, fmt.Errorf("reading port %s before the change: %w", port, err)
	}
	if cur.Mode != "access" {
		what := cur.Mode
		if what == "" {
			what = "not a switchport"
		}
		return res, fmt.Errorf("port %s is %s, not an access port: nothing was changed", port, what)
	}
	ok, err := b.has(ctx, vlan)
	if err != nil {
		return res, fmt.Errorf("could not check that VLAN %d exists, so nothing was changed: %w", vlan, err)
	}
	if !ok {
		return res, fmt.Errorf("VLAN %d is not on the device: nothing was changed", vlan)
	}
	if cur.VLAN == vlan {
		res.Unchanged = []string{port}
		return res, nil
	}
	res.Changes = append(res.Changes, PortChange{Port: port, Field: "vlan", Before: strconv.Itoa(cur.VLAN), After: strconv.Itoa(vlan)})
	if dry {
		return res, nil
	}
	r, err := b.raw(port, vlan, cur)
	if err != nil {
		return res, err
	}
	if _, err := b.RawChange(ctx, r, false); err != nil {
		return res, err
	}
	after, err := b.read(ctx, port)
	if err == nil && after.Mode == "access" && after.VLAN == vlan {
		res.Applied = true
		return res, nil
	}
	// it did not take (or the port cannot be read): the old VLAN is set again
	rctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), rollbackTimeout)
	defer cancel()
	if back, e := b.raw(port, cur.VLAN, cur); e == nil {
		if _, e = b.RawChange(rctx, back, false); e == nil {
			res.RolledBack = true
			return res, fmt.Errorf("port %s did not read back in VLAN %d: VLAN %d was set again", port, vlan, cur.VLAN)
		}
	}
	return res, fmt.Errorf("port %s did not read back in VLAN %d, and VLAN %d could not be set again: check the port", port, vlan, cur.VLAN)
}

// ---- Aruba AOS-CX ----

type cxVLAN struct{ *aoscx }

func (cxVLAN) nameOK(p string) error {
	if !cxNameRE.MatchString(p) {
		return fmt.Errorf("%q is not a port name", p)
	}
	return nil
}

func (c cxVLAN) portPath(port string) string {
	return c.path("/system/interfaces/" + url.PathEscape(port))
}

// cxVLANPort reads the mode and VLAN out of an interface's configuration: vlan_mode access, or a layer-2 port (routing false) that has
// no mode written, is an access port; a routed port or a trunk (native-untagged, native-tagged) is not.
func cxVLANPort(cfg map[string]any) vlanPort {
	routed := false
	routingSet := false
	if v, ok := cfg["routing"].(bool); ok {
		routingSet, routed = true, v
	}
	mode := str(cfg["vlan_mode"])
	switch {
	case routed:
		mode = "routed"
	case mode == "" && routingSet:
		mode = "access"
	case mode == "":
		mode = "" // routing not said: not known to be a switchport
	}
	v := 1
	if ids := cxRefs(cfg["vlan_tag"]); len(ids) > 0 {
		if n := int(num(ids[0])); n > 0 {
			v = n
		}
	}
	_, isStr := cfg["vlan_tag"].(string)
	return vlanPort{Mode: mode, VLAN: v, StrRef: isStr}
}

func (c cxVLAN) read(ctx context.Context, port string) (vlanPort, error) {
	if err := c.login(ctx); err != nil {
		return vlanPort{}, err
	}
	var cfg map[string]any
	if err := c.api.getJSON(ctx, c.portPath(port)+"?selector=configuration", &cfg); err != nil {
		return vlanPort{}, err
	}
	return cxVLANPort(cfg), nil
}

func (c cxVLAN) has(ctx context.Context, vlan int) (bool, error) {
	if err := c.login(ctx); err != nil {
		return false, err
	}
	var v map[string]any
	err := c.api.getJSON(ctx, c.path("/system/vlans/"+strconv.Itoa(vlan)), &v)
	var se *statusError
	if errors.As(err, &se) && se.Code == http.StatusNotFound {
		return false, nil
	}
	return err == nil, err
}

// raw is one PATCH of the interface's vlan_tag, in the form the port holds it in (a reference string on an old API, a map of VLAN
// number to reference on a newer one; a map when it holds none).
func (c cxVLAN) raw(port string, vlan int, cur vlanPort) (Raw, error) {
	ref := c.path("/system/vlans/" + strconv.Itoa(vlan))
	var tag any = map[string]any{strconv.Itoa(vlan): ref}
	if cur.StrRef {
		tag = ref
	}
	b, err := json.Marshal(map[string]any{"vlan_tag": tag})
	return Raw{Method: http.MethodPatch, Path: c.portPath(port), Body: string(b)}, err
}

// SetAccessVLAN implements AccessVLANer.
func (a *aoscx) SetAccessVLAN(ctx context.Context, port string, vlan int, dry bool) (ChangeResult, error) {
	return runAccessVLAN(ctx, cxVLAN{a}, port, vlan, dry)
}

// ---- Arista EOS ----

type eosVLAN struct{ *eos }

func (eosVLAN) nameOK(p string) error { return ifaceNameOK(p) }

// eosVLANPort reads show interfaces PORT switchport: the one port it answers.
func eosVLANPort(m map[string]any) vlanPort {
	sw, _ := m["switchports"].(map[string]any)
	for _, v := range sw {
		r, _ := v.(map[string]any)
		if en, ok := r["enabled"].(bool); ok && !en {
			return vlanPort{Mode: "routed"}
		}
		info, _ := r["switchportInfo"].(map[string]any)
		return vlanPort{Mode: str(info["mode"]), VLAN: int(num(info["accessVlanId"]))}
	}
	return vlanPort{}
}

func (e eosVLAN) read(ctx context.Context, port string) (vlanPort, error) {
	m, err := e.obj(ctx, "show interfaces "+port+" switchport")
	if err != nil {
		return vlanPort{}, err
	}
	return eosVLANPort(m), nil
}

func (e eosVLAN) has(ctx context.Context, vlan int) (bool, error) {
	l, err := e.VLANs(ctx)
	return hasVLANID(l, vlan), err
}

func (eosVLAN) raw(port string, vlan int, _ vlanPort) (Raw, error) {
	return Raw{Lines: []string{"interface " + port, "switchport access vlan " + strconv.Itoa(vlan)}}, nil
}

// SetAccessVLAN implements AccessVLANer.
func (e *eos) SetAccessVLAN(ctx context.Context, port string, vlan int, dry bool) (ChangeResult, error) {
	return runAccessVLAN(ctx, eosVLAN{e}, port, vlan, dry)
}

// ---- Cisco NX-OS ----

type nxVLAN struct{ *nxos }

func (nxVLAN) nameOK(p string) error { return ifaceNameOK(p) }

// nxVLANPort reads show interface PORT switchport: oper_mode and access_vlan of its one row.
func nxVLANPort(v any) vlanPort {
	rows := nxRows(v, "TABLE_interface")
	if len(rows) == 0 {
		return vlanPort{}
	}
	r := rows[0]
	return vlanPort{Mode: str(r["oper_mode"]), VLAN: int(num(r["access_vlan"]))}
}

func (x nxVLAN) read(ctx context.Context, port string) (vlanPort, error) {
	v, err := x.get(ctx, "show interface "+port+" switchport")
	if err != nil {
		return vlanPort{}, err
	}
	return nxVLANPort(v), nil
}

func (x nxVLAN) has(ctx context.Context, vlan int) (bool, error) {
	l, err := x.VLANs(ctx)
	return hasVLANID(l, vlan), err
}

func (nxVLAN) raw(port string, vlan int, _ vlanPort) (Raw, error) {
	return Raw{Lines: []string{"interface " + port, "switchport access vlan " + strconv.Itoa(vlan)}}, nil
}

// SetAccessVLAN implements AccessVLANer.
func (x *nxos) SetAccessVLAN(ctx context.Context, port string, vlan int, dry bool) (ChangeResult, error) {
	return runAccessVLAN(ctx, nxVLAN{x}, port, vlan, dry)
}

func hasVLANID(l []VLAN, id int) bool {
	for _, v := range l {
		if v.ID == int64(id) {
			return true
		}
	}
	return false
}
