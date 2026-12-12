package device

import (
	"context"
	"net"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
)

// The answers have the shape of a Backup Server 4.2's.
func pbsStub(t *testing.T) Driver {
	t.Helper()
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "PBSAPIToken=a@pam!b:c" {
			w.WriteHeader(401)
			return
		}
		switch strings.TrimPrefix(r.URL.Path, "/api2/json") + "?" + r.URL.RawQuery {
		case "/admin/datastore?":
			w.Write([]byte(`{"data":[{"store":"main","comment":"","mount-status":"nonremovable"},{"store":"closed"}]}`))
		case "/status/datastore-usage?":
			w.Write([]byte(`{"data":[{"store":"main","total":1000,"used":250,"avail":750}]}`))
		case "/admin/datastore/main/namespace?":
			w.Write([]byte(`{"data":[{"ns":""},{"ns":"site/pve"},{"ns":"site"}]}`))
		case "/admin/datastore/main/snapshots?":
			w.Write([]byte(`{"data":[]}`))
		case "/admin/datastore/main/snapshots?ns=site":
			w.Write([]byte(`{"data":[
				{"backup-type":"vm","backup-id":"1000","backup-time":50,"owner":"root@pam","files":[{"filename":"x.fidx","crypt-mode":"encrypt"}],"protected":true,"size":7},
				{"backup-type":"vm","backup-id":"200","backup-time":100,"comment":"old name","size":10,"verification":{"state":"failed"}},
				{"backup-type":"vm","backup-id":"200","backup-time":300,"comment":"web","size":30,"verification":{"state":"ok"}},
				{"backup-type":"vm","backup-id":"200","backup-time":200,"comment":"web","size":20},
				{"backup-type":"ct","backup-id":"200","backup-time":10,"comment":"dns","size":5}]}`))
		case "/admin/datastore/main/snapshots?ns=site%2Fpve":
			w.Write([]byte(`{"data":[{"backup-type":"host","backup-id":"nas","backup-time":86400}]}`))
		case "/nodes/localhost/status?":
			w.Write([]byte(`{"data":{"cpu":0.5,"memory":{"total":100,"used":40},"swap":{"total":0,"used":0},"root":{"total":200,"used":50}}}`))
		default: // the second datastore is not this login's to read
			w.WriteHeader(403)
		}
	}))
	t.Cleanup(srv.Close)
	host, ps, _ := net.SplitHostPort(srv.Listener.Addr().String())
	port, _ := strconv.Atoi(ps)
	drv, err := newPBS(Device{Name: "pbs1", Platform: "pbs", Address: host, Port: port, Insecure: true}, Credential{Token: "a@pam!b:c"})
	if err != nil {
		t.Fatal(err)
	}
	return drv
}

func pbsTree(t *testing.T, drv Driver) []string {
	t.Helper()
	inv, err := drv.(Inventorier).Inventory(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, c := range inv {
		out = append(out, c.Index+" < "+c.Parent+" "+c.Class+" "+strconv.FormatInt(c.Count, 10)+" "+c.Status+" "+c.Tags)
	}
	return out
}

func TestPBSInventoryTree(t *testing.T) {
	g := "ds/main/ns/site"
	want := []string{
		"ds/closed <  Datastore 0 not read ",
		"ds/main <  Datastore 0  ",
		g + " < ds/main Namespace 0  ",
		g + "/pve < " + g + " Namespace 0  ",
		g + "/ct/200 < " + g + " CT 1  ",
		g + "/ct/200/1970-01-01T00:00:10Z < " + g + "/ct/200 Snapshot 0  ",
		g + "/vm/200 < " + g + " VM 3  ",
		g + "/vm/200/1970-01-01T00:05:00Z < " + g + "/vm/200 Snapshot 0 verified ",
		g + "/vm/200/1970-01-01T00:03:20Z < " + g + "/vm/200 Snapshot 0  ",
		g + "/vm/200/1970-01-01T00:01:40Z < " + g + "/vm/200 Snapshot 0 verify failed ",
		g + "/vm/1000 < " + g + " VM 1  ",
		g + "/vm/1000/1970-01-01T00:00:50Z < " + g + "/vm/1000 Snapshot 0  protected, encrypted",
		g + "/pve/host/nas < " + g + "/pve Host 1  ",
		g + "/pve/host/nas/1970-01-02T00:00:00Z < " + g + "/pve/host/nas Snapshot 0  ",
	}
	got := pbsTree(t, pbsStub(t))
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Errorf("got:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

// Past the limit a group lists its newest snapshots and those that failed verification; its count stays.
func TestPBSInventoryLimit(t *testing.T) {
	old := pbsMaxSnapshots
	pbsMaxSnapshots = 4
	defer func() { pbsMaxSnapshots = old }()
	got := strings.Join(pbsTree(t, pbsStub(t)), "\n")
	for _, s := range []string{"vm/200 VM 3", "00:05:00Z", "00:01:40Z"} {
		if !strings.Contains(strings.ReplaceAll(got, " < ds/main/ns/site", ""), s) {
			t.Errorf("no %q in\n%s", s, got)
		}
	}
	if strings.Contains(got, "00:03:20Z") {
		t.Errorf("an older snapshot is listed:\n%s", got)
	}
}

func TestPBSResources(t *testing.T) {
	r, err := pbsStub(t).(Resourcer).Resources(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if r.CPU == nil || r.CPU.Now != 50 || len(r.Memory) != 1 || r.Memory[0].UsedPercent != 40 || len(r.Storage) != 2 || r.Storage[1].Name != "datastore main" || r.Storage[1].UsedPercent != 25 {
		t.Errorf("%+v %+v", r, r.CPU)
	}
}
