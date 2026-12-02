package device

import (
	"context"
	"fmt"
	"regexp"
	"sort"
	"strings"
)

// Service is one watched service of a host (Linux: a systemd unit; Windows: a Windows service).
type Service struct {
	Name    string `json:"name"`
	Display string `json:"display,omitempty"`
	State   string `json:"state"`           // running, or what it is instead: stopped, failed, starting, not found ...
	Start   string `json:"start,omitempty"` // how it starts: enabled, disabled, static ... (Linux), Automatic, Manual, Disabled (Windows)
	Up      bool   `json:"up"`              // it is running
}

// Servicer is implemented by a driver that can say whether named services run (the Linux and Windows drivers).  The names are the
// device's option "services"; the answer has one entry for each, a service the host does not know as "not found".
type Servicer interface {
	Services(ctx context.Context, names []string) ([]Service, error)
	// AllServices lists every service the host has, to choose the ones to watch from.
	AllServices(ctx context.Context) ([]Service, error)
}

// serviceNameRE is what a service name may hold (systemd unit names, Windows service names such as MSSQL$SQLEXPRESS).
var serviceNameRE = regexp.MustCompile(`^[A-Za-z0-9_][A-Za-z0-9_.@$:-]{0,127}$`)

// ParseServices reads the option "services": names separated by commas or spaces, without repeats.
func ParseServices(s string) ([]string, error) {
	var out []string
	seen := map[string]bool{}
	for _, n := range strings.FieldsFunc(s, func(r rune) bool { return r == ',' || r == ' ' || r == ';' || r == '\t' || r == '\n' }) {
		if !serviceNameRE.MatchString(n) {
			return nil, fmt.Errorf("service name %q: letters, digits and _ . @ $ : - only", n)
		}
		if !seen[n] {
			seen[n] = true
			out = append(out, n)
		}
	}
	if len(out) > 100 {
		return nil, fmt.Errorf("at most 100 services")
	}
	return out, nil
}

// WatchedServices is the list of a device's option "services" (nil when none or when it does not parse: Validate refuses that).
func WatchedServices(d Device) []string {
	l, _ := ParseServices(d.Options["services"])
	return l
}

func (l *linux) Services(ctx context.Context, names []string) ([]Service, error) {
	if len(names) == 0 {
		return nil, nil
	}
	out, err := l.run(ctx, "services", "systemctl show --no-pager -p Id,Description,LoadState,ActiveState,SubState,UnitFileState -- "+strings.Join(names, " ")+" 2>&1; true", false)
	if err != nil {
		return nil, err
	}
	return parseSystemctlShow(out, names), nil
}

// parseSystemctlShow reads "systemctl show": one block of Key=Value lines for each unit, blocks separated by an empty line.
func parseSystemctlShow(out string, names []string) []Service {
	var res []Service
	for _, blk := range strings.Split(strings.ReplaceAll(out, "\r", ""), "\n\n") {
		m := kvLines(blk)
		id := strings.TrimSuffix(m["Id"], ".service")
		if id == "" {
			continue
		}
		s := Service{Name: id, Display: m["Description"], Start: m["UnitFileState"]}
		switch {
		case m["LoadState"] == "not-found":
			s.State = "not found"
		case m["ActiveState"] == "active" && (m["SubState"] == "running" || m["SubState"] == "exited" || m["SubState"] == "listening" || m["SubState"] == ""):
			s.State, s.Up = "running", true
		case m["ActiveState"] == "active":
			s.State = m["SubState"]
		default:
			s.State = m["ActiveState"]
		}
		res = append(res, s)
	}
	return orderServices(res, names)
}

// orderServices returns one entry for each wanted name, in that order; a name the host did not answer for is "not found".
func orderServices(got []Service, names []string) []Service {
	by := map[string]Service{}
	for _, s := range got {
		by[strings.ToLower(s.Name)] = s
	}
	out := make([]Service, 0, len(names))
	for _, n := range names {
		s, ok := by[strings.ToLower(strings.TrimSuffix(n, ".service"))]
		if !ok {
			s = Service{Name: n, State: "not found"}
		}
		out = append(out, s)
	}
	return out
}

func (w *windows) Services(ctx context.Context, names []string) ([]Service, error) {
	if len(names) == 0 {
		return nil, nil
	}
	q := make([]string, len(names))
	for i, n := range names {
		q[i] = psQuote(n)
	}
	out, err := w.run(ctx, "services", "@(Get-Service -Name "+strings.Join(q, ",")+" -ErrorAction SilentlyContinue | ForEach-Object { [pscustomobject]@{name=$_.Name; display=$_.DisplayName; status=[string]$_.Status; start=[string]$_.StartType} }) | ConvertTo-Json -Compress")
	if err != nil {
		return nil, err
	}
	var m []map[string]any
	if err := psJSON(out, &m); err != nil {
		return nil, fmt.Errorf("services: the host's answer is not JSON: %v", err)
	}
	var got []Service
	for _, r := range m {
		st := strings.ToLower(str(r["status"]))
		s := Service{Name: str(r["name"]), Display: str(r["display"]), State: st, Start: str(r["start"]), Up: st == "running"}
		got = append(got, s)
	}
	return orderServices(got, names), nil
}

func (l *linux) AllServices(ctx context.Context) ([]Service, error) {
	out, err := l.run(ctx, "services", "systemctl list-units --type=service --all --no-pager --no-legend --plain 2>&1; true", false)
	if err != nil {
		return nil, err
	}
	return parseUnitList(out), nil
}

// parseUnitList reads "systemctl list-units --no-legend --plain": UNIT LOAD ACTIVE SUB DESCRIPTION, one unit to a line.
func parseUnitList(out string) []Service {
	var res []Service
	for _, ln := range strings.Split(out, "\n") {
		f := strings.Fields(ln)
		if len(f) < 4 || !strings.HasSuffix(f[0], ".service") || f[1] == "not-found" {
			continue
		}
		s := Service{Name: strings.TrimSuffix(f[0], ".service"), Display: strings.Join(f[4:], " ")}
		if f[2] == "active" {
			s.State, s.Up = "running", f[3] == "running" || f[3] == "exited" || f[3] == "listening"
			if !s.Up {
				s.State = f[3]
			}
		} else {
			s.State = f[2]
		}
		res = append(res, s)
	}
	sort.Slice(res, func(i, j int) bool { return res[i].Name < res[j].Name })
	return res
}

func (w *windows) AllServices(ctx context.Context) ([]Service, error) {
	out, err := w.run(ctx, "services", "@(Get-Service | ForEach-Object { [pscustomobject]@{name=$_.Name; display=$_.DisplayName; status=[string]$_.Status; start=[string]$_.StartType} }) | ConvertTo-Json -Compress")
	if err != nil {
		return nil, err
	}
	var m []map[string]any
	if err := psJSON(out, &m); err != nil {
		return nil, fmt.Errorf("services: the host's answer is not JSON: %v", err)
	}
	var res []Service
	for _, r := range m {
		st := strings.ToLower(str(r["status"]))
		res = append(res, Service{Name: str(r["name"]), Display: str(r["display"]), State: st, Start: str(r["start"]), Up: st == "running"})
	}
	sort.Slice(res, func(i, j int) bool { return strings.ToLower(res[i].Name) < strings.ToLower(res[j].Name) })
	return res, nil
}
