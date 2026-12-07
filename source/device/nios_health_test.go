package device

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"testing"
)

// The CPU, memory, disk and temperature figures are in the descriptions of a node's status entries.
func TestNIOSHealthReadings(t *testing.T) {
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.HasSuffix(r.URL.Path, "/member") {
			w.Write([]byte("[]"))
			return
		}
		w.Write([]byte(`[{"host_name":"gm","node_info":[{"service_status":[
			{"service":"CPU_USAGE","status":"WORKING","description":"CPU Usage: 7%"},
			{"service":"MEMORY","status":"WORKING","description":"34% - System memory usage is OK."},
			{"service":"DISK_USAGE","status":"WORKING","description":"12% - Primary drive usage is OK."},
			{"service":"CPU1_TEMP","status":"WORKING","description":"CPU Temperature: +36.00 C"},
			{"service":"FAN1","status":"WORKING","description":"FAN 1: 6000 RPM"},
			{"service":"DNS","status":"WORKING","description":"DNS Service is working"}]}]}]`))
	}))
	defer srv.Close()
	u, _ := url.Parse(srv.URL)
	port, _ := strconv.Atoi(u.Port())
	drv, err := newNIOS(Device{Name: "gm", Platform: "nios", Address: u.Hostname(), Port: port, Insecure: true}, Credential{Username: "a", Password: "b"})
	if err != nil {
		t.Fatal(err)
	}
	r, err := drv.(Resourcer).Resources(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if r.CPU == nil || r.CPU.Now != 7 || len(r.Memory) != 1 || r.Memory[0].UsedPercent != 34 || r.Memory[0].Name != "memory" ||
		len(r.Storage) != 1 || r.Storage[0].UsedPercent != 12 || r.Storage[0].Name != "disk" {
		t.Fatalf("%+v %+v %+v", r.CPU, r.Memory, r.Storage)
	}
	got := map[string]float64{}
	for _, s := range r.Sensors {
		if s.Reading != nil {
			got[s.Name] = *s.Reading
		}
	}
	if got["CPU1_TEMP"] != 36 || got["FAN1"] != 6000 || len(got) != 5 {
		t.Fatalf("%v", got)
	}
}
