package device

import (
	"encoding/json"
	"reflect"
	"testing"
)

// An IPv6 privacy address is told apart from the lasting ones: DNS does not want it.
func TestLinuxTemporaryAddress(t *testing.T) {
	var a ipAddr
	if err := json.Unmarshal([]byte(`{"ifname":"eth0","addr_info":[{"family":"inet6","local":"2001:db8::abcd","prefixlen":64,"scope":"global","temporary":true,"dynamic":true},
		{"family":"inet6","local":"2001:db8::1","prefixlen":64,"scope":"global","dynamic":true,"mngtmpaddr":true}]}`), &a); err != nil {
		t.Fatal(err)
	}
	i := a.iface(map[string][2]string{})
	if !reflect.DeepEqual(i.Temporary, []string{"2001:db8::abcd/64"}) || len(i.Addresses) != 2 {
		t.Fatalf("%+v", i)
	}
}
