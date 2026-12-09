package device

import (
	"context"
	"fmt"
	"strings"
	"testing"
)

func TestPANOSInventory(t *testing.T) {
	ans := panFirewall()
	ok := func(s string) string { return `<response status="success"><result>` + s + `</result></response>` }
	ans["<show><high-availability><state></state></high-availability></show>"] = ok(`<enabled>yes</enabled><group><local-info><state>passive</state><serial-num>0001</serial-num></local-info><peer-info><state>active</state><serial-num>0002</serial-num><mgmt-ip>10.1.1.2/24</mgmt-ip></peer-info></group>`)
	ans["<show><system><environmentals><power-supply></power-supply></environmentals></system></show>"] = ok(`<power-supply><Slot1><entry><slot>1</slot><description>Power Supply #1 (left)</description><alarm>False</alarm><Inserted>True</Inserted></entry><entry><slot>1</slot><description>Power Supply #2 (right)</description><alarm>True</alarm><Inserted>False</Inserted></entry></Slot1></power-supply>`)
	ans["<show><system><state><filter-pretty>sys.s*.p*.phy</filter-pretty></state></system></show>"] = ok(`<![CDATA[
sys.s1.p10.phy: {
  media: SFP-Plus-Fiber,
  sfp: {
    transceiver: 10GBASE-SR,
    vendor-name: FINISAR CORP.   ,
    vendor-part-number: FTLX8574D3BCL   ,
    vendor-serial-number: ABC123,
  },
}
sys.s1.p2.phy: {
  media: CAT5,
  type: Ethernet,
}
]]>`)
	d, _ := panStub(t, ans)
	inv, err := open(t, d, panCred).(Inventorier).Inventory(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, c := range inv {
		got = append(got, fmt.Sprintf("%s|%s|%s|%s|%s", c.Class, c.Name, c.Descr, c.Model, c.Serial))
	}
	all := strings.Join(got, "\n")
	for _, want := range []string{"Cluster member|", "|passive (this unit)|", "Cluster member|10.1.1.2|active|", "|0002", "Power supply|Power Supply #1 (left)|ok||", "Power supply|Power Supply #2 (right)|not inserted||",
		"Fan|Fan #1|ok||", "Transceiver|ethernet1/10|10GBASE-SR|FTLX8574D3BCL|ABC123"} {
		if !strings.Contains(all, want) {
			t.Errorf("no %q in\n%s", want, all)
		}
	}
	if strings.Contains(all, "ethernet1/2|") {
		t.Errorf("a copper port is listed:\n%s", all)
	}
}
