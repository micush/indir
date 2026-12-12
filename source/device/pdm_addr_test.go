package device

import "testing"

func TestPDMStaticIPs(t *testing.T) {
	for _, c := range []struct {
		kind, want string
		cfg        map[string]any
	}{
		{"lxc", "10.0.5.24", map[string]any{"net0": "name=eth0,bridge=vmbr0,gw=10.0.5.1,hwaddr=BC:24:11:00:00:01,ip=10.0.5.24/24,ip6=fd00::24/64,type=veth"}},
		{"lxc", "10.0.0.2, 10.0.1.2", map[string]any{"net0": "name=eth0,ip=10.0.0.2/24", "net1": "name=eth1,ip=10.0.1.2/24"}},
		{"lxc", "fd00::7", map[string]any{"net0": "name=eth0,ip=dhcp,ip6=fd00::7/64"}},
		{"lxc", "", map[string]any{"net0": "name=eth0,ip=dhcp,ip6=auto"}},
		{"qemu", "10.0.0.9", map[string]any{"net0": "virtio=BC:24:11:00:00:02,bridge=vmbr0", "ipconfig0": "ip=10.0.0.9/24,gw=10.0.0.1"}},
		{"qemu", "", map[string]any{"net0": "virtio=BC:24:11:00:00:02,bridge=vmbr0,tag=55"}},
	} {
		if got := pdmStaticIPs(c.cfg, c.kind); got != c.want {
			t.Errorf("%s %v: %q, want %q", c.kind, c.cfg, got, c.want)
		}
	}
}
