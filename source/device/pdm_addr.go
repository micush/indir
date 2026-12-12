package device

import (
	"context"
	"fmt"
	"net/netip"
	"net/url"
	"strings"
	"sync"
	"time"
)

// The addresses in the PDM inventory.  /resources/list has none and Datacenter Manager has no call for what a guest is using (no guest
// agent, no container interface list), so these are the ones written in a guest's configuration: a container's static net0, net1, ...
// (ip=, ip6=) and a virtual machine's cloud-init ipconfig0, ipconfig1, ....  An address from DHCP or set inside a VM is not there.
// Configurations change seldom and there is one read per guest, so an answer is kept for pdmAddrTTL (the inventory is read every poll).

var pdmAddrTTL = 10 * time.Minute

type pdmAddr struct {
	ip string
	at time.Time
}

var (
	pdmAddrMu   sync.Mutex
	pdmAddrKept = map[string]pdmAddr{}
)

// pdmStaticIPs are the static addresses of a configuration: the IPv4 ones, or the IPv6 ones when there is no IPv4.
func pdmStaticIPs(cfg map[string]any, kind string) string {
	prefix := "net"
	if kind == "qemu" {
		prefix = "ipconfig"
	}
	var v4, v6 []string
	for i := 0; i < 32; i++ {
		for _, part := range strings.Split(str(cfg[fmt.Sprintf("%s%d", prefix, i)]), ",") {
			k, v, _ := strings.Cut(part, "=")
			if k != "ip" && k != "ip6" {
				continue
			}
			pf, err := netip.ParsePrefix(v) // "dhcp", "auto" and "manual" are not addresses
			if err != nil {
				continue
			}
			if pf.Addr().Is4() {
				v4 = append(v4, pf.Addr().String())
			} else {
				v6 = append(v6, pf.Addr().String())
			}
		}
	}
	if len(v4) == 0 {
		v4 = v6
	}
	return strings.Join(v4, ", ")
}

// addresses fills in the IP of the VMs and containers of an inventory, a few configurations at a time.
func (p *pdm) addresses(ctx context.Context, list []Component) {
	var wg sync.WaitGroup
	sem := make(chan struct{}, 6)
	for i := range list {
		c := &list[i]
		seg := strings.Split(c.Index, "/") // qemu/REMOTE/VMID
		if len(seg) != 3 || (seg[0] != "qemu" && seg[0] != "lxc") {
			continue
		}
		kind, remote, vmid := seg[0], seg[1], seg[2]
		key := fmt.Sprintf("%s|%s|%d|%s", p.d.Name, p.d.Address, p.d.Port, c.Index)
		pdmAddrMu.Lock()
		kept, ok := pdmAddrKept[key]
		pdmAddrMu.Unlock()
		if ok && time.Since(kept.at) < pdmAddrTTL {
			c.IP = kept.ip
			continue
		}
		c.IP = kept.ip // what was known before, should this read fail
		q := "?state=active"
		if _, node, ok := strings.Cut(c.Host, "/"); ok && pveNodeRE.MatchString(node) {
			q += "&node=" + url.QueryEscape(node)
		}
		wg.Add(1)
		sem <- struct{}{}
		go func() {
			defer wg.Done()
			defer func() { <-sem }()
			v, err := p.get(ctx, "/pve/remotes/"+url.PathEscape(remote)+"/"+kind+"/"+url.PathEscape(vmid)+"/config"+q)
			if ctx.Err() != nil {
				return
			}
			if err == nil {
				cfg, _ := v.(map[string]any)
				c.IP = pdmStaticIPs(cfg, kind)
			}
			// a refusal is kept too, so a login that may not read configurations is not asked for each guest every poll
			pdmAddrMu.Lock()
			pdmAddrKept[key] = pdmAddr{c.IP, time.Now()}
			pdmAddrMu.Unlock()
		}()
	}
	wg.Wait()
}
