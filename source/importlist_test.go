package main

import (
	"os"
	"strings"
	"testing"

	"indir/device"
)

// A server devices are imported from has to be one the GUI can add, or there is nothing to right-click.
func TestImportSourcesAreInThePlatformList(t *testing.T) {
	b, err := os.ReadFile("webui/app/core.js")
	if err != nil {
		t.Fatal(err)
	}
	js := string(b)
	labels := js[strings.Index(js, "const PLATFORM_LABEL = {"):]
	labels = labels[:strings.Index(labels, "};")]
	from := js[strings.Index(js, "const IMPORT_FROM"):]
	from = from[:strings.Index(from, ";")]
	for p := range device.ImportSources {
		if !strings.Contains(labels, " "+p+": \"") {
			t.Errorf("%s is not in PLATFORM_LABEL", p)
		}
		if !strings.Contains(from, "\""+p+"\"") {
			t.Errorf("%s is not in IMPORT_FROM", p)
		}
	}
}

// The backup server and the datacenter manager have drivers that are of no use unless the GUI offers them.
func TestProxmoxPlatformsAreInThePlatformList(t *testing.T) {
	b, err := os.ReadFile("webui/app/core.js")
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{"proxmox", "pbs", "pdm"} {
		if !strings.Contains(string(b), " "+p+": \"") {
			t.Errorf("%s is not in PLATFORM_LABEL", p)
		}
	}
}
