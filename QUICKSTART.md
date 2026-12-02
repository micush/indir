# Quick start

From nothing to a polled router in front of an assistant, on one node.

## 1. Install

```
tar xzf indir_v7.tgz && cd indir
sudo ./install.sh --add-user "$USER"
```

## 2. Create the gateway

In the web GUI (`https://NODE:11161`, signed in as the user you added): Topology ▸ **＋ New gateway**. The gateway is one shared address (its VIP) that the assistant uses; its nodes poll the devices you put on it.

Or by hand:

```
sudo cp /usr/local/share/indir/indir.conf.example /var/lib/indir/indir.conf
sudo chmod 600 /var/lib/indir/indir.conf
sudo editor /var/lib/indir/indir.conf
```

Set:

- `groups[0].interface` and `vip4`: an unused address on that interface's subnet
- a long random `key`
- `settings.mcp_acl` to the address of the machine the assistant runs on

The daemon picks the file up by itself. Check:

```
indir --show-gateways
indir --canvas
```

## 3. Add a device

On **Topology**, right-click the gateway's circle ▸ **Add ▸ Device**: a name, the platform, the address and a login (for SNMP, a login whose token is the community). The device is polled within a minute; its square turns green when it answers, and a click opens its page. The **Dashboard** (the start page) then counts it: health, throughput, its busiest interfaces and its events.

Or from the command line, with an MCP caller that has **rw** access: `nms_device_add`.

## 4. Connect an assistant

Install a certificate the client trusts (`indir --tls-install --cert-file F --key-file F`), then, for Claude Code:

```
claude mcp add --transport http indir https://VIP/mcp
```

Ask it which devices are down (`nms_devices`), or for a device's interfaces and neighbors (`nms_device`).

## 5. More nodes

On a second node, install it the same way. Then run `indir --cluster-token` on the first node and `indir --cluster-join CODE` on the second (cluster port 11162). The gateway, the devices and the access lists come across, and both nodes answer on the VIP.
