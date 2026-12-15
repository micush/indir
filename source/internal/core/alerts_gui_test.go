package core

import (
	"os"
	"strings"
	"testing"
)

// Every rule of the catalog has a place on Configure ▸ Alerts ▸ Rules: the page lists the rules by group, and a
// group the page does not know would leave its rules out (the device rules once were).
func TestEveryAlertRuleHasAGroupOnThePage(t *testing.T) {
	b, err := os.ReadFile("../../webui/app/settings.js")
	if err != nil {
		t.Fatal(err)
	}
	js := string(b)
	i := strings.Index(js, "const GROUPS = [")
	if i < 0 {
		t.Fatal("the rules table of the Alerts page was not found")
	}
	line := js[i : i+strings.Index(js[i:], "\n")]
	for _, d := range AlertDefs {
		g := d.Go
		switch g {
		case "":
			g = "host"
		case "cfg_web", "cfg_backup":
			g = "cfg"
		}
		if !strings.Contains(line, `["`+g+`", `) {
			t.Errorf("rule %s (group %q) has no group on the Alerts page", d.ID, g)
		}
	}
}
