package device

import (
	"context"
	"encoding/json"
	"errors"
	"regexp"
	"strconv"
	"strings"
)

// Health of a Junos device over the REST API: the routing engines (get-route-engine-information, "show chassis routing-engine"), the
// environment (get-environment-information: power entry modules, fans and temperatures) and the file systems (get-system-storage).
// Each RPC is read on its own; one the platform does not have is named in Details.Unavailable and the others still answer.

var junNumRE = regexp.MustCompile(`-?[0-9]+(?:\.[0-9]+)?`)

// junNum is the first number in a Junos value ("43", "2048 MB", "40 degrees C / 104 degrees F").
func junNum(s string) (float64, bool) {
	m := junNumRE.FindString(s)
	if m == "" {
		return 0, false
	}
	f, err := strconv.ParseFloat(m, 64)
	return f, err == nil
}

// junCelsius is the temperature of an environment item: the junos:celsius attribute, else the first number of the text.
func junCelsius(m map[string]any) (float64, bool) {
	if c := jattr(m, "temperature", "junos:celsius"); c != "" {
		if f, ok := junNum(c); ok {
			return f, true
		}
	}
	return junNum(jv(m, "temperature"))
}

// junHealthState says what a status such as "OK", "Check", "Absent" or "Spinning at normal speed" means.
func junHealthState(s string) string {
	l := strings.ToLower(strings.TrimSpace(s))
	switch {
	case l == "":
		return ""
	case l == "ok" || strings.HasPrefix(l, "online") || strings.HasPrefix(l, "present") || strings.HasPrefix(l, "spinning") || l == "normal" || l == "running" || l == "good":
		return "ok"
	case strings.HasPrefix(l, "absent") || strings.HasPrefix(l, "empty") || l == "not present":
		return "not present"
	case strings.HasPrefix(l, "check") || strings.HasPrefix(l, "fail") || strings.HasPrefix(l, "offline") || l == "bad" || strings.Contains(l, "stopped") || strings.Contains(l, "not spinning"):
		return "failed"
	case strings.HasPrefix(l, "warn") || strings.Contains(l, "high") || strings.Contains(l, "low"):
		return "warning"
	}
	return l
}

func junEnvKind(class, name string) string {
	c, n := strings.ToLower(class), strings.ToLower(name)
	switch {
	case strings.HasPrefix(c, "temp"):
		return "temperature"
	case strings.HasPrefix(c, "fan"):
		return "fan"
	case strings.HasPrefix(c, "power") || strings.Contains(n, "pem") || strings.Contains(n, "power supply") || strings.Contains(n, "psu"):
		return "psu"
	case strings.Contains(n, "fan"):
		return "fan"
	case strings.Contains(n, "temp"):
		return "temperature"
	}
	return "other"
}

func (j *junos) Resources(ctx context.Context) (Resources, error) {
	var r Resources
	r.Details.Unavailable = map[string]string{}
	var firstErr error
	note := func(part string, err error) {
		r.Details.Unavailable[part] = err.Error()
		if firstErr == nil {
			firstErr = err
		}
	}
	// the routing engines: the master's CPU (100 less idle) and memory (buffer use), else the busiest
	if v, err := j.get(ctx, "get-route-engine-information", nil); err != nil {
		note("cpu", err)
		note("memory", err)
	} else {
		var best, masterCPU *CPU
		var mem, masterMem *Memory
		for _, re := range jrows(jfirst(jtop(v), "route-engine-information"), "route-engine") {
			idle, ok := junNum(jv(re, "cpu-idle"))
			if !ok {
				continue
			}
			master := strings.EqualFold(jv(re, "mastership-state"), "master")
			c := &CPU{Now: round1(100 - idle)}
			if l, ok := junNum(jv(re, "load-average-one")); ok {
				c.OneMin = l
			}
			if best == nil || c.Now > best.Now {
				best = c
			}
			if master {
				masterCPU = c
			}
			if b, ok := junNum(jv(re, "memory-buffer-utilization")); ok {
				m := &Memory{Name: "Routing Engine " + jv(re, "slot"), UsedPercent: b}
				if size, ok := junNum(jv(re, "memory-dram-size")); ok {
					m.Total = int64(size) << 20
					m.Used = int64(float64(m.Total) * b / 100)
					m.Free = m.Total - m.Used
				}
				if mem == nil || b > mem.UsedPercent {
					mem = m
				}
				if master {
					masterMem = m
				}
			}
		}
		if masterCPU != nil { // the master does the work; with no master named, the busiest engine
			best = masterCPU
		}
		if masterMem != nil {
			mem = masterMem
		}
		if best != nil {
			r.CPU = best
		} else {
			r.Details.Unavailable["cpu"] = "the routing engine answer has no cpu-idle"
		}
		if mem != nil {
			r.Memory = append(r.Memory, *mem)
		} else {
			r.Details.Unavailable["memory"] = "the routing engine answer has no memory-buffer-utilization"
		}
	}
	// power supplies, fans and temperatures
	if v, err := j.get(ctx, "get-environment-information", nil); err != nil {
		note("sensors", err)
	} else {
		top := jfirst(jtop(v), "environment-information")
		items := append(jrows(top, "environment-item"), jrows(top, "environment-component-item")...)
		for _, it := range items {
			name := jv(it, "name")
			kind := junEnvKind(jv(it, "class"), name)
			s := Sensor{Name: name, Kind: kind, State: junHealthState(firstOf(jv(it, "status"), jv(it, "state")))}
			if t, ok := junCelsius(it); ok && kind == "temperature" {
				s.Units, s.Reading = "°C", f64(t)
			}
			if name != "" {
				r.Sensors = append(r.Sensors, s)
			}
		}
		if len(r.Sensors) == 0 {
			r.Details.Unavailable["sensors"] = "the device lists no environment items"
		}
	}
	// file systems (disks and flash): the real ones, not devfs, tmpfs and the like
	if v, err := j.get(ctx, "get-system-storage", nil); err == nil {
		for _, fs := range jrows(jfirst(jtop(v), "system-storage-information"), "filesystem") {
			name, mount := jv(fs, "filesystem-name"), jv(fs, "mounted-on")
			pct, ok := junNum(jv(fs, "used-percent"))
			if !ok || mount == "" || !strings.HasPrefix(mount, "/") || strings.HasPrefix(name, "devfs") || strings.HasPrefix(name, "tmpfs") || strings.HasPrefix(name, "procfs") || strings.HasPrefix(name, "fdescfs") {
				continue
			}
			r.Storage = append(r.Storage, Storage{Name: mount, UsedPercent: pct})
		}
	}
	r.Sensors = append(r.Sensors, j.optics(ctx)...)
	if len(r.Details.Unavailable) == 0 {
		r.Details.Unavailable = nil
	}
	if r.CPU == nil && len(r.Memory) == 0 && len(r.Sensors) == 0 && firstErr != nil {
		return r, errors.New("junos health: " + firstErr.Error())
	}
	return r, nil
}

// RawGet shows one RPC of the device as it answered, for the troubleshooting bundle (secrets hidden).
func (j *junos) RawGet(ctx context.Context, rpc string) (string, error) {
	v, err := j.get(ctx, strings.TrimPrefix(rpc, "/rpc/"), nil)
	if err != nil {
		return "", err
	}
	b, _ := json.Marshal(Redact(v))
	if len(b) > 12000 {
		b = append(b[:12000], []byte("… (cut)")...)
	}
	return string(b), nil
}
