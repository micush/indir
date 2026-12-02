package core

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// A backup made by mondir (before v37: another magic, product and file names) restores, renamed.
func TestBackupFromMondirRestores(t *testing.T) {
	var plain bytes.Buffer
	gz := gzip.NewWriter(&plain)
	tw := tar.NewWriter(gz)
	man, _ := json.Marshal(backupManifest{Format: 1, Product: "mondir", Version: "36", Node: "n1", Conf: "mondir.conf"})
	now := time.Now()
	conf := `{"web":{"group":"mondir,mondir-users","read_group":"mondir-ro","pam_service":"mondir","title":"mondir lab"}}`
	for _, f := range []struct{ name, data string }{{backupManifestName, string(man)}, {"mondir.conf", conf}, {"mondir-web.crt", "CERT"}, {"versions/1.json", "V1"}} {
		if err := tarAdd(tw, f.name, 0o600, []byte(f.data), now); err != nil {
			t.Fatal(err)
		}
	}
	tw.Close()
	gz.Close()
	var enc bytes.Buffer
	sw, err := newSealWriter(&enc, "pw-12345678")
	if err != nil {
		t.Fatal(err)
	}
	sw.Write(plain.Bytes())
	sw.Close()
	old := append([]byte(backupMagicOld), bytes.TrimPrefix(enc.Bytes(), []byte(backupMagic))...)
	base := t.TempDir()
	state := filepath.Join(base, "state")
	writeTree(t, state, map[string]string{"indir.conf": "OLD"})
	file := filepath.Join(base, "x"+backupExt)
	os.WriteFile(file, old, 0o600)
	m, _, err := restoreBackup(file, "pw-12345678", state, filepath.Join(state, "indir.conf"))
	if err != nil {
		t.Fatal(err)
	}
	got, _ := os.ReadFile(filepath.Join(state, "indir.conf"))
	if want := `{"web":{"group":"indir,indir-users","read_group":"indir-ro","pam_service":"indir","title":"mondir lab"}}`; string(got) != want {
		t.Fatalf("conf %s", got)
	}
	if b, _ := os.ReadFile(filepath.Join(state, "indir-web.crt")); string(b) != "CERT" {
		t.Fatal("the certificate was not renamed")
	}
	if _, err := os.Stat(filepath.Join(state, "mondir.conf")); err == nil || m.Conf != "indir.conf" {
		t.Fatalf("an old name is left: %+v", m)
	}
	if b, _ := os.ReadFile(filepath.Join(state, "versions/1.json")); string(b) != "V1" {
		t.Fatal("versions")
	}
	// anything else is still refused
	os.WriteFile(file, append([]byte("XBAK1\n"), enc.Bytes()[len(backupMagic):]...), 0o600)
	if _, _, err := restoreBackup(file, "pw-12345678", state, filepath.Join(state, "indir.conf")); err == nil || !strings.Contains(err.Error(), "not an indir backup") {
		t.Fatalf("%v", err)
	}
}
