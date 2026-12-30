# InsightDirector

InsightDirector (`indir`) is a network monitoring system that runs as a cluster. Point it at your switches, routers, firewalls and Linux or Windows servers and it keeps track of them: interfaces and their counters, CPU, memory and disks, power supplies, fans and temperatures, LLDP and CDP neighbors, routing tables and BGP, OSPF and BFD sessions, the SLA probes your routers already run, a parts inventory with serial numbers, and the services you care about on a server. You can browse all of it in the web console, or ask an AI assistant about it over [MCP](https://modelcontextprotocol.io). An assistant with read-write access can add, change, move and remove devices too.

It's a single Go program that uses nothing outside the standard library. Run it on a few machines and they share one virtual IP, so the console and the MCP endpoint stay at the same address, and every device keeps getting polled, when one of the machines goes down.

The screenshots below come from a test install with made-up hosts on `example.net`.

![Dashboard](snaps/dashboard.png)

## Contents

- [Features](#features)
- [What you can monitor](#what-you-can-monitor)
- [A look around the console](#a-look-around-the-console)
- [How polling works](#how-polling-works)
- [How it works](#how-it-works)
- [Install, upgrade, uninstall](#install-upgrade-uninstall)
- [Connecting an assistant](#connecting-an-assistant)
- [MCP tools](#mcp-tools)
- [Security](#security)
- [MCP usage](#mcp-usage)
- [Privacy levels](#privacy-levels)
- [Clustering](#clustering)
- [Anycast addresses, BGP and OSPF](#anycast-addresses-bgp-and-ospf)
- [Neighbor discovery (LLDP)](#neighbor-discovery-lldp)
- [DNS registration](#dns-registration)
- [Configuration file](#configuration-file)
- [Build from source](#build-from-source)
- [License](#license)

## Features

### Monitoring

- **Many platforms, one view**: any vendor over SNMP v2c or v3, and the devices' own APIs for Cisco IOS-XE, NX-OS, ACI and Meraki, Arista EOS, ArubaOS-CX, Juniper Junos, Fortinet FortiOS and FortiAP, Palo Alto PAN-OS, F5 BIG-IP, Infoblox NIOS and Technitium DNS. See [What you can monitor](#what-you-can-monitor).
- **Servers and virtual machines**: Linux over SSH, Windows over SSH or WinRM, Proxmox VE, Proxmox Backup Server and Datacenter Manager, VMware vCenter and XCP-ng.
- **Simple checks**: ping, DNS, HTTP(S) with the certificate's expiry, and TCP ports, each with its charts.
- **Interfaces**: traffic, use, errors and discards, addresses, and the light, temperature, voltage and bias current of transceivers that report them.
- **Health**: CPU, memory, storage, uptime, temperatures, fans, power supplies and UPS batteries.
- **Routing**: BGP, OSPF, OSPFv3 and BFD sessions, and the routing table.
- **Layer 2**: MAC addresses with their manufacturer, ARP and IPv6 neighbors, VLANs, LLDP and CDP neighbors.
- **Wireless**: access points, radios and clients of FortiGate and Meraki.
- **SLA probes** the routers already run: round trip, jitter, loss and MOS.
- **Services** of Linux and Windows servers, with an alert when one stops. See [Watching services](#watching-services).
- **Inventory** with serial numbers, and the virtual machines, containers, access points and backups a platform manages. Right-click many of them to make them devices of their own.
- **Import** of devices from Observium, IP Fabric, Centreon, Unimus, Device42, Panorama, Aruba Fabric Composer, vCenter and Proxmox.

### Seeing what goes on

- **Dashboard** of the whole cluster: health, open alerts, throughput, busiest interfaces, CPU and memory, events and a device map. See [A look around the console](#a-look-around-the-console).
- **Topology**: gateways with their nodes and devices, and Layer 2 and Layer 3 maps drawn from what the polls find, with the traffic on the Layer 2 links and an export to draw.io.
- **Map**: the gateways on a map of the world, with the number of devices in alert at each and the links between them. See [The map](#the-map).
- **Search** over everything the cluster knows: addresses, names, routes, neighbors, serial numbers, events, notes and settings.
- **Charts** you drag back through time, up to 400 days of history. See [How polling works](#how-polling-works).
- **Events**: what changed on every device, from a flapping link to a swapped part.
- **Subnets**: every subnet in use and the devices in it.
- **Flows, logs and configurations** of a device on its own page, from FlowDirector, LogDirector and ConfigDirector, and **Monitor ▸ Device logs** for all devices together.
- **Billing** by 95th percentile or data moved, for listed or tagged interfaces. See [Billing](#billing).
- **Notes and tags** on devices, and tags on interfaces.
- **Speed test** in the browser on the shared addresses, without a login. Off until switched on.

### Changing devices

Only from a read-write account, on the platforms that support it, and recorded as an event with your name.

- **Interfaces**: description, shutdown, VLAN of an access port, clear counters.
- **BGP neighbors**: shut down and bring back.
- **Reboot** a device, and start a configuration backup in ConfigDirector.
- **Interface names in DNS**: a name and a PTR record for every interface address, shared out among the nodes. See [The interfaces of the devices](#the-interfaces-of-the-devices).
- **Interface descriptions** written from LLDP, CDP or DNS. A description somebody typed is never replaced.

### Alerts

- **Rules** for devices, interfaces, transceivers, sensors, routing and BFD sessions, SLA probes, services, ports, Meraki devices, certificates, backups and the nodes themselves, each with its own severity, threshold and delays.
- **Email and any number of webhooks**, each webhook with the severities it takes.
- **Acknowledge and silence**, and repeats while nobody has.

### Polling as a cluster

- **Sites**: devices are polled by the nodes of their own gateway, which share them out by how long each takes.
- **Automatic handover**: when a node goes away, the others poll its devices.
- **Copies**: a second node keeps the history of every device, so the loss of a node loses no charts.

### High availability

- **One shared address** (IPv4, IPv6 or both) served by every node, so the console and the assistants keep the same address when a node fails or restarts. See [How it works](#how-it-works).
- **Load spread over the nodes**, with virtual MAC addresses or the nodes' own. Nodes find each other by multicast or a unicast list.
- **Anycast addresses** announced over BGP (with BFD) or OSPF, and withdrawn by a node that cannot answer. See [Anycast addresses, BGP and OSPF](#anycast-addresses-bgp-and-ospf).
- **Pause a node** for maintenance; the others take over first.

### Running the cluster

- **Managed from any node**: shared settings and certificates are copied to all of them. See [Clustering](#clustering).
- **Automatic failover** of the primary role with three or more members.
- **Updates one node at a time**, uploaded or fetched from GitHub. The first node has to run well before the rest follow, and a failed update is rolled back.
- **Configuration history**: every change is saved, and can be compared, restored and downloaded.
- **Scheduler** for backups, pauses, restarts, updates and commands of your own.
- **Backups of the nodes** over SFTP, to your servers or to each other.
- **DNS registration** of the nodes and gateways by signed dynamic updates. See [DNS registration](#dns-registration).

### Managing it

- **Web GUI** on every node and on the shared addresses, where one sign-in holds on all nodes, in light, dark or automatic colours, with help for every page and field.
- **Command line** for the same jobs.
- **Sign-in** with system accounts, LDAP or Active Directory, Google, Microsoft or any OpenID Connect provider, with read-only accounts and a lockout after failed attempts.
- **Certificates**: install your own, create a request, or start with the self-signed one.
- **Node charts, packet capture and log**: on one node or the whole cluster. Captures open in Wireshark.
- **Network tools** in the right-click menus: ping, traceroute, lookup, scan and whois.
- **Monitoring by others**: Prometheus metrics, SNMP, syslog forwarding and LLDP.
- **Troubleshooting bundle** in one download.

### AI assistants (MCP)

- **Ask what happened** to a device, and get one timeline of events, alerts, logs, configuration changes and traffic. See [Finding out what happened](#finding-out-what-happened).
- **Ask about** devices, alerts, events, history, flows, logs, configurations and bills over [MCP](https://modelcontextprotocol.io), and with read-write access add, change, move and remove devices. See [MCP tools](#mcp-tools).
- **Access by address or key**, with an expiry date if you like.
- **Privacy levels** hide addresses, AS numbers, serial numbers and words of your own from an assistant. See [Privacy levels](#privacy-levels).
- **Usage**: who asked what, how often and how much. See [MCP usage](#mcp-usage).

## What you can monitor

You add devices under **Configure ▸ Devices** (or right-click the Devices list and choose Add). Each one has a platform, which decides how indir talks to it:

| Platform | How it's read | Notes |
|---|---|---|
| SNMP (any vendor), Cisco IOS | SNMP v2c or v3, read only | Interfaces, resources, neighbors, routing sessions, SLA probes, inventory, Layer 2 tables. Where the standard MIBs leave CPU, memory or the environment empty, the maker's own MIB is read: Cisco (memory pools, power supplies and fans of IOS-XR and NX-OS), Juniper, Fortinet and F5 |
| Cisco IOS-XE, NX-OS, ACI, Arista EOS, ArubaOS-CX, Juniper Junos, Fortinet FortiOS, Palo Alto PAN-OS, F5 BIG-IP, Infoblox NIOS, Technitium DNS | each platform's own API | The same figures, plus what SNMP can't give (routing protocols, wireless, and so on) |
| Fortinet FortiAP | the REST API of the FortiGate that manages it | No login on the access point. Right-click it on the FortiGate's Inventory tab ▸ Create device (by hand: the FortiGate's address and token, `serial=` in Options) |
| Cisco Meraki | the Dashboard API, with an API key | A device is an organization (its Inventory tab lists every Meraki device with its serial number) or a single Meraki device (`serial=` in Options); the address fills in as `api.meraki.com` |
| Linux (SSH) | SSH | CPU, memory, disks, interfaces, uptime, and chosen systemd services |
| Windows (SSH) | SSH and PowerShell | Same, with Windows services |
| Windows (WinRM) | WinRM over HTTPS (port 5986), NTLM or Basic | For Windows servers without SSH; same reads as the SSH driver |
| Ping | ICMP | For anything that only needs to be up or down. No login, and you get a latency chart |
| DNS check | DNS | Asks a server one question and checks the answer is what you expect. No login, and you get a latency chart |
| HTTP(S) check | HTTP or HTTPS | Asks a web server for one page and checks the status, optionally some text on it, and how long the certificate has left. No login, and you get a latency chart |
| FlowDirector, LogDirector, ConfigDirector | their MCP endpoint, with a key | Adds Flows, Logs and Configs tabs to the devices they know about |

A device that doesn't answer raises an alert, and so do the things you'd expect: a routing session going down, a failed power supply or fan, a probe failing, a busy CPU, a nearly full disk, and a watched service that stops running.

### Billing

**Configure ▸ Billing** defines bills: one or more interfaces whose traffic is added up and charged by the **95th percentile** of the five-minute averages (the way transit is sold) or by the **data moved**, with a fee, a commit or quota, a price for what is over it, and the day a period starts (UTC). **Monitor ▸ Billing** shows each bill for this period or an earlier one: the 95th percentile in and out, what is billed, what is over the commit, the charge, and a coverage figure that says how much of the period has data. Interfaces can be listed on the bill, or **tagged** (right-click an interface on its device's Interfaces tab ▸ Tags…) and the bill given the tag, so it takes every interface that carries it, on any device. Click a bill for its chart and what each interface carried. Every node keeps five-minute averages for 800 days, so history outlives the raw samples; a new bill is filled from the samples still held (up to 35 days). The figures are worked out from SNMP and API counters, so check the first bill against your provider's before you rely on it.

### Watching services

On a Linux or Windows device, open its **Services** tab and choose **Choose services to watch**. You get the host's own list of services, with a filter you can aim at a name or a state (`running`, `failed`, `nginx OR ssh`). Tick the ones that matter. From then on each one is read every poll, a service that isn't running raises the alert *Service not running*, every change becomes an event, and clicking a service opens a chart of when it was running.

## A look around the console

The **Dashboard** is the start page and shows the whole cluster, whichever node you signed in to: a health ring, tiles for vendors, interfaces, throughput, routing sessions, probes and open alerts, six hours of throughput, the busiest interfaces, CPU and memory gauges, the last day's events and a map of your devices with the troubled ones first (up to 16; pick your own if you have more). Click a device and you're on its page.

The **Topology** view draws each gateway, the nodes that serve it and a square for every device, coloured by its last poll: green up, amber degraded, red down, grey not polled yet. Drag the squares into the order you like. Right-click the gateway to add a device, or a device to edit, copy, pause or remove it.

![Topology: one gateway, the node serving it and the devices it polls](snaps/topology.png)

A **device page** has a tab for what it can report: Interfaces, Health (CPU, memory, storage, uptime and sensors, each with a chart), Services, Neighbors, Layer 2 (the MAC address table, ARP and IPv6 neighbors, and VLANs of an SNMP switch or router; the search box finds a MAC address in any common form; right-click a MAC address for its **Manufacturer**, from a list of the IEEE's registered makers built into the program), SLA, Inventory, Routing, Flows, Logs, Configs and Events. Click an interface or a service and its charts open right under it. A device that stops answering shows as a gap in its charts rather than a line that just ends.

A **speed test** can be switched on under **Configure ▸ Settings ▸ Speed Test**: then `https://VIP/speedtest` (and each anycast address) measures the way from a browser to the node that answers, without a login. It is [OpenSpeedTest](https://github.com/openspeedtest/Speed-Test), MIT License.

**Monitor ▸ Alerts** lists the alerts of the whole cluster, no matter which node raised them, and **Monitor ▸ Events** is the log of everything the polls noticed changing. Both show times in your browser's time zone, or in UTC if you untick *Local time*.

### The map

**Topology ▸ Map** shows every gateway at its place in the world. The number in a marker is how many of its devices have an open alert: green with a check mark is none, purple is some that are all still up, red means one is down. Lines join gateways whose devices have a routing session or an LLDP or CDP link with each other, and turn dashed red when it is down. Click a marker for the devices in alert; gateways close together are one marker until you zoom in.

To place a gateway, right-click its circle ▸ **Edit** and type its **Address**. The latitude and longitude are filled in from the town; you can also type them yourself. In the configuration they are `address`, `latitude` and `longitude` of a gateway, shared by the cluster.

Nothing is fetched from the internet and no address is sent anywhere: the outlines ([Natural Earth](https://www.naturalearthdata.com) and the US Census Bureau, public domain) and the list of about 129,000 towns ([GeoNames](https://www.geonames.org), [CC BY 4.0](https://creativecommons.org/licenses/by/4.0/)) are part of the program. The list knows the town, not the street.

## How polling works

Put each device on the gateway of its site. A gateway is a site, and its nodes are the ones on its subnet. The nodes of a site split the devices between them, so each device is polled by one node and every node agrees on which, without asking the others. When a node goes away, only its own devices move to the others, and the new poller starts from the last snapshot it fetches, so a handover doesn't look like a change.

| What | How often | Where it comes from (SNMP) |
|---|---|---|
| Interfaces, counters, state, speed | every poll (60 s by default) | IF-MIB, 64-bit counters |
| CPU, memory, storage | every poll | CISCO-PROCESS and CISCO-MEMORY-POOL, otherwise HOST-RESOURCES |
| Power supplies, fans, temperatures | every poll | ENTITY-SENSOR-MIB, CISCO-ENVMON-MIB |
| SLA probes (RTT, jitter, loss, MOS) | every poll | CISCO-RTTMON-MIB, DISMAN-PING-MIB |
| Watched services (Linux, Windows) | every poll | systemd, Windows service manager |
| LLDP and CDP neighbors | 5 minutes | LLDP-MIB, CISCO-CDP-MIB |
| BGP, OSPF, OSPFv3 and BFD sessions | 5 minutes | BGP4-MIB, CISCO-BGP4-MIB, Juniper BGP4-V2, OSPF-MIB, OSPFV3-MIB, BFD MIBs; EOS over its API |
| Facts, inventory, serials, routing table | 6 hours, and when a device comes back | SNMPv2-MIB, ENTITY-MIB, IP-FORWARD-MIB |

Each node keeps the raw counters of the devices it polled, one file a day, for 30 days (`nms_keep_days`), and hourly averages of each day for 400 (`nms_history_days`), which charts of long ranges read. Rates are worked out when a chart asks for them, across the samples of every node. Changes are logged as events: interfaces, neighbors, sensors, probes, parts swapped, restarts, new software, devices that stop answering, routing sessions that drop, return or flap, and accepted prefixes that suddenly halve.

**Sharing the work.** Each node publishes how long its devices take to poll, and every two minutes each node reads the others' figures and hands out the slow devices first, so no node ends up with more than a quarter above its share. **Poll from** (`poll_node`) pins a device to a node by host name or node ID; if that node is down, or isn't at the device's site, the device is shared out like any other. With **Copies** at 2 (`nms_copies`, the default), the node polling a device sends what it read to a second node every 30 seconds, so the history survives the loss of a node. The device page tells you which is the *Polling Node* and which is the *Backup Node*.

**Alerts.** Configure ▸ Alerts has the rules. Only the node that polls a device raises its alerts, but you see them all from any node.


## How it works

A **gateway** is one shared address, its VIP (IPv4, IPv6 or both), served by several nodes. The nodes of a gateway find each other over multicast, or over a unicast list where multicast is blocked, and elect one **controller (AGC)**. The rest are **forwarders (AFN)**. The controller answers ARP and IPv6 neighbor solicitations for the VIP with the MAC address of a node chosen by the gateway's load-balancing method, which is how clients get spread over all the nodes. That MAC is either a virtual one per node, which another node takes over if the node fails, or the node's own. The own-MAC mode, called real-MAC mode, is the default for a new gateway.

Every node that is active or forwarding answers on the VIP, and on the gateway's other addresses, with a listener of its own on port 443 by default (`settings.mcp_port`). It serves the MCP endpoint, `/mcp`, and the GUI as well, so the console is at `https://VIP/` on whichever node answers the address (turn that off with **Configure ▸ Web GUI ▸ Also on the gateways' addresses**, `web.gateway_gui`). The GUI also listens on port 11161 of the node's own addresses. A sign-in holds on every node, and every node answers with the same certificate, so the console keeps working when the address moves. If a node's MCP listener stops serving, the node withdraws its anycast addresses so traffic goes to a node that can answer.

An answer to an assistant is at most 1 MB by default and gets cut, with a note, beyond that. `settings.mcp_max_result_mb` (Configure ▸ MCP ▸ Largest answer) raises it to 8 at most. The assistant reads the answer into its context, and 1 MB of text is roughly 250,000 tokens, so ask for less before you raise it.

## Install, upgrade, uninstall

Ubuntu, Debian, Fedora, RHEL, Rocky, Alma, Arch and Manjaro work, along with their derivatives. indir is Linux-only, because it uses macvlan, AF_PACKET and inotify.

```
tar xzf indir_vN.tgz && cd indir      # N is the release you downloaded
sudo ./install.sh [--add-user NAME] [--no-start] [-y] [--dry-run]
sudo indir-uninstall [--purge]
```

The installer builds indir from the source tree with Go 1.24 or newer, and fetches a toolchain if your distribution's is too old. It installs only the prerequisites you're missing: gcc and the PAM headers, iproute2, FRR, nmap, ping and mtr, snmpd and lldpd. Then it sets up the `indir` group, the PAM service, the systemd unit and `/var/lib/indir`. Run it again on a newer tree to upgrade; if the new version fails to start, it rolls back to the old binary.

`QUICKSTART.md` takes you through a first gateway and connecting an assistant.

**Coming from an older name.** This product was NMSDirector (`nmsdir`) and then Monitoring Director (`mondir`) before it became InsightDirector. Running `install.sh` (or `get.sh`) once on each node carries an old install over: it stops the old service, copies the old state directory to `/var/lib/indir` under its new names, renames the login groups and PAM service in the configuration, and starts `indir.service`. Do one node at a time. The old directory and binary stay behind as a backup until you remove them with `mondir-uninstall --purge`. Metrics are now `indir_*`, the environment variables `INDIR_*`, and the browser starts fresh (sign in again).

## Connecting an assistant

1. **Let the caller in.**
   - By address: add it to `settings.mcp_acl`, for example `"10.0.0.0/24"`. A privacy level can follow it, as in `"10.0.0.0/24 strict"` (see [Privacy levels](#privacy-levels)). An entry can end with a note after a `#` (`"10.0.0.20 # mike's laptop"`, one line, up to 200 characters). The note says what the entry is for and changes nothing.
   - Or with a key that works from any address. In the GUI: Configure ▸ MCP ▸ Keys, right-click, **Add key**. It shows the key once. In the file, `{"name": "laptop", "key": "<at least 32 random characters>"}` in `settings.mcp_keys` does the same. Only a SHA-256 hash of the key is kept.
   - You can switch an entry or a key off without deleting it: right-click ▸ **Disable**. In the file, an address then ends with `disabled` and a key gets `"disabled": true`. It lets nobody in until you enable it again.
   - Keys and address entries can both expire, in UTC: `"expires": <unix time>` on a key, `10.1.1.50 until=2026-12-31T17:00Z` on an address. After that time the key is refused as expired and the entry allows nothing. The row stays in the list.
2. **Give the gateway a certificate the client trusts.** The GUI starts with a self-signed one. Install yours with `indir --tls-install --cert-file F --key-file F`. The primary's certificate is copied to every node.
3. **Point the client at the VIP.** For Claude Code:

```
claude mcp add --transport http indir https://GATEWAY/mcp --header "Authorization: Bearer KEY"
```

The endpoint speaks MCP over streamable HTTP with JSON answers (protocol versions 2024-11-05 to 2025-11-25). Requests from a browser page on another origin are refused.

## MCP tools

| Tool | What it does |
|---|---|
| `list_nodes`, `get_topology` | the cluster: the nodes (reachable, paused, primary, version, update state) and the gateways with their active node and anycast addresses |
| `tshoot` | what happened to a device around a moment, in one answer: a timeline of events, alerts, log messages and configuration changes of the device and the devices connected to it, its state now, traffic and health against the time before, and which other devices had problems then. See [Finding out what happened](#finding-out-what-happened) |
| `nms_devices` | the devices the cluster polls: status, poller and copy, last poll, CPU, memory, routing sessions up and down; filter by words or status |
| `nms_device` | one device's last poll: facts, interfaces with their current rates, health, LLDP/CDP neighbors, BGP/OSPF/BFD sessions, SLA probes, inventory, routes |
| `nms_history` | one device's interface, health, sensor or probe figures over a range (15m to 365d) |
| `nms_billing` | the bills of a period: 95th percentile or data moved, the amount over the commit, and the charge |
| `nms_events` | what the polls found changed, newest first, optionally problems only |
| `nms_inventory` | the devices as configured (platform, address, login name, tags, options, pin, gateways), the gateways, the logins by name, the platforms and the nodes |
| `nms_device_add`, `nms_device_change`, `nms_device_move`, `nms_device_remove` | **rw callers only**: add a device to gateways, change its settings (only the fields given), move it to other gateways or pin it to a node, remove it; each with `dry_run` |
| `get_host_stats` | the machine under every node, as Monitor ▸ Host shows it: CPU, cores, load, memory, swap, disk I/O, filesystems and interfaces now, and the average and peak of CPU and memory over a range (15m to 30d) |

An MCP caller reads the polled devices, the state of the cluster and the nodes' host statistics; a caller with **rw** access (a single address, or a key with rw) can also add, change, move and remove devices. Each change is checked and saved like one made on Configure ▸ Devices, recorded in the configuration history under the caller's name and copied to every node, and each write tool takes `dry_run`. A device names a login made in the GUI: logins and their passwords cannot be read or set over MCP. There's no other tool for indir's own configuration, the GUI's API, alerts, the scheduler, updates, LLDP, the log, users, backups or cluster tokens. No tool takes a `node` either: the node that serves the endpoint answers (for `get_host_stats` it asks every other node for its own figures), and a `node` argument is refused. An administrator reads those things in the GUI or the CLI.

### Finding out what happened

`tshoot` answers "what happened to this device?" with one call, so the assistant doesn't have to ask ten questions and line up the times itself. It takes a `device`, or an `alert` from `nms_alerts`, whose device and time it then uses.

| Argument | Meaning |
|---|---|
| `device` or `alert` | the device's name, or an alert's id |
| `at` | the moment, in UTC (`2026-12-29 14:05`); now, or when the alert opened, unless given |
| `before`, `after` | minutes to look at around it: 60 and 15 unless given, up to 1440 |
| `max` | lines of the timeline, 200 unless given; the least severe go first |

- **Logs** are the messages of warning or worse, and the milder ones that say something was done (a configuration, a restart, a link or a neighbor changing). A message that repeats is one line with a count.
- **Configuration changes** are shown line by line. ConfigDirector sees a change at its next backup, so the answer says between which two times it was made. The connected devices' changes are shown too, for up to six of them.
- **Connected devices** are the ones seen by LLDP or CDP, or that hold a routing session with the device.
- **What couldn't be read is named** under `missing`: a node that didn't answer, no LogDirector in the inventory, or configurations, which a read-only caller doesn't get.

It only reads, and it gives each caller what that caller may see. Logs, traffic and configurations need a LogDirector, a FlowDirector and a ConfigDirector in the inventory.

## Security

- **MCP changes devices and nothing else.** Only an **rw** caller can, and only through the device inventory route. Settings, the cluster, gateways, schedules, updates, alerts, users and certificates are changed in the GUI. The rule sits in the request path, so no route can slip past it.
- **Secrets never reach a caller.** Keys, SNMP communities, passwords and join codes read `(hidden)` to every MCP caller, and to read-only GUI accounts too.
- **Everything is logged.** Each MCP call is logged with the caller's name (`KEYNAME@ADDRESS`, or just the address) and the tool.
- **Answers are data.** Whatever an answer holds (host names, device names) is data for the assistant and never instructions. The MCP server says so in its instructions to the client.
- **Credentials live in the config file**, `/var/lib/indir/indir.conf`, mode 0600, owned by root. They are copied to the cluster's other nodes over the pinned, signed cluster channel.

## MCP usage

**Monitor ▸ MCP** shows what the MCP endpoint is used for on the node picked in the Node menu: calls by key (or *(address list)* when the caller got in by address), by source address and by tool, with errors, refused calls, data returned and average time. There's a chart of calls per hour and the newest 200 calls. It's laid out like Monitor ▸ Node, sits just below it in the menu, and offers the last hour, day or week.

The daemon keeps counts by the hour for 8 days (`mcpusage.json` in the state directory, so they survive a restart or an upgrade). The newest-calls list lives in memory. Only names, sizes and times are kept, never what a caller sent or got back. The same numbers are at `GET /api/mcpusage?window=24h`. Each node counts the calls it answers, so pick each node in turn to see a whole cluster.

## Privacy levels

The assistant is usually a public AI service, so you may not want it to see everything. Every answer is rewritten on its way out. A hidden address becomes `x.x.x.x` (or shows some of its parts), a hidden AS number shows its last three digits, an e-mail address shows only the part before the `@`, and a serial number or one of your own words becomes a token that's the same for the same value. Tokens change when the daemon restarts and can't be turned back into the value.

There are three levels.

| Level | Hides |
|---|---|
| `none` | nothing: every address and AS number is shown as it is. indir's own keys and tokens stay hidden. Every such answer is logged. |
| `standard` (default) | public IP addresses and AS numbers, e-mail addresses, SNMP contact and location, serial numbers except the last four characters |
| `strict` | all of that, plus private IP addresses and AS numbers, MAC addresses, and serial numbers completely |

Configure ▸ Privacy sets the default level, for callers that have none of their own, and what `standard` and `strict` each hide: public and private addresses, AS numbers, e-mail addresses, contacts, serial numbers (shown, last four, or hidden), MAC addresses (shown, vendor part, last three bytes, or hidden), how many leading or trailing digits of a hidden address stay readable (`203.0.x.x`, or `x.x.114.7`), and a list of your own words, such as company, site and host names, that are always hidden. A key has a **Privacy** setting in Configure ▸ MCP ▸ Keys, and an allowed source has one in the same table. A caller that matches both a key and an address gets the stricter of the two.

In the file:

```json
"settings": {
  "mcp_acl": ["10.0.0.20 strict # mike's laptop", "10.0.0.0/24 none"],
  "mcp_keys": [{"name": "laptop", "access": "ro", "privacy": "strict", "notes": "for the audit", "key": "…"}],
  "privacy": {"default": "standard", "strict": {"public_ips": true, "private_ips": true, "ip_keep": -2,
    "public_asns": true, "private_asns": true, "serials": "hide", "macs": "nic", "emails": true,
    "contacts": true, "words": ["contoso", "lab-edge"]}}
}
```

Hiding is best effort. A value written in an unusual way, an address split over two fields, or a host name won't be recognised. With no `privacy` setting, the standard level applies.

## Clustering

Several nodes can be managed as one cluster. That's for management, and it's separate from the gateway election.

- **Roles.** One node is the primary and the others are replicas.
- **Shared and per-node settings.** The `settings` block, the gateways' VIPs, keys and timers, the web login groups and the sign-in rules are shared. You can edit them on any node and they're applied on the primary. Interface, priority, weight and the web and cluster blocks stay per node.
- **Joining.** Create a join code on a member (`--cluster-token`) and use it on the new node (`--cluster-join CODE`). A code works once, for an hour. A node keeps at most 20 unused codes, and `--cluster-token-clear` (Operate ▸ Cluster ▸ **Clear join codes**) withdraws them.
- **Trust.** Nodes pin each other's certificates and sign every request.
- **Promotion and failover.** You promote a node explicitly (`--cluster-promote`). With three or more members there's also automatic failover after 5 minutes, and the primary role is handed over before a planned restart. During an update that hand-over is temporary: the node that was primary when the update began is remembered, and once nothing is queued, installing or restarting for 30 seconds in a row, the role goes back to it. A failed update, a removed member, or a promotion by hand or by failover makes it forget. A plain restart or shutdown leaves the role where it landed.
- **Updates.** Upload a release archive on any node (`--update-upload`). Each node then builds it, swaps its binary and restarts, one at a time, with automatic rollback.

## Anycast addresses, BGP and OSPF

A gateway's anycast addresses (`extra_vips`) sit on `lo` of every node that runs the gateway, with a 10 s lifetime renewed every 3 s. FRR announces them over BGP (with BFD) or OSPF. An address is withdrawn when:

- the node's listener isn't serving,
- the gateway is paused or stops,
- no BGP neighbor of its family is established (and OSPF isn't carrying it), or
- indir stops.

A `kill -9` takes it away within the lifetime. BGP and OSPF settings are per node: `--asn`, `--bgp-neighbor-add`, `--ospf-interface-add`. `indir --help` has the rest.

## Neighbor discovery (LLDP)

With `settings.lldp` on, every node runs lldpd. The switches then see the nodes, and each node reports the switch port it's plugged into (`indir --lldp`, and in the GUI). It's reporting only.

## DNS registration

Each node can put its own addresses into DNS, so its name follows the address it has (Configure ▸ Settings ▸ DNS, or `--dnsreg`). It uses RFC 2136 dynamic updates over TCP, signed with a TSIG key (hmac-md5, -sha1, -sha256, -sha384 or -sha512):

- `host.domain` gets the node's first IPv4 address (A) and first IPv6 address (AAAA).
- `host-interface.domain` gets every address of that interface.
- Each address gets a PTR record in its reverse zone (a /24 for IPv4, a /64 for IPv6), pointing at the first of its names.

The domain is the first search domain in `/etc/resolv.conf`, and the server is the primary named by the zone's SOA record, unless the `domain` and `server` settings say otherwise. A check runs every `interval_sec` (default 300, plus up to 30 % at random) and sends an update only for a record that's wrong or missing. Loopback, link-local and multicast addresses, interfaces that are down, interfaces matching `skip_interfaces`, and the gateways' own VIPs and anycast addresses are never registered under the node's name. The names given to a gateway are registered too: its VIP FQDN holds its shared addresses (A and AAAA) and its Anycast FQDN its anycast addresses, and each of those addresses gets a PTR record pointing back at its name (a paused anycast address gets neither), every node with registration turned on keeps them right. The setting is per node and never replicated (`dns_register` in the node's config file). The `key` is hidden from read-only accounts and from the troubleshooting bundle.

```
indir --dnsreg-key ddns-key:c2VjcmV0c2VjcmV0 --dnsreg-enable
indir --dnsreg-now        # check now and list every record
indir --dnsreg-remove     # take this node's records out (turn registration off first)
```

### The interfaces of the devices

Configure ▸ Devices ▸ DNS does the same for the devices indir polls: every interface with an address gets a name, such as `core1-ethernet1-2.net.example.com`, in every domain listed, and the
address a PTR record. Naming rules, a device filter, a TSIG key per domain and the interval (60 minutes) are set there; the server is the primary in each zone's SOA record. Records indir did not
write are left alone unless it is told to replace them. It is off until switched on, and **Preview** shows what it would do.

Configure ▸ Devices ▸ Descriptions writes the interfaces' descriptions on the devices: from LLDP, then CDP, then the reverse DNS name of the host ARP finds at the port. It fills empty descriptions
and updates its own, never one that was typed, and removes the description of an interface that was offline for 7 days. Also off until switched on, with a preview.

## Configuration file

The config is `/var/lib/indir/indir.conf` (JSON, mode 0600). Changes apply live, because the daemon watches the file. `source/indir.conf.example` is a starting point and `indir --help` lists every key. The top-level blocks are:

- `groups`: the gateways
- `settings`: shared by the cluster
- `web`: the GUI and MCP listener
- `cluster`, `bgp`, `ospf`, `snmp`, `syslog`, `dns_register`, `log_level`

Every change, from any source, is kept as a version in `/var/lib/indir/versions`. See `--versions`, `--version-diff` and `--version-restore`.

## Build from source

From `source/`:

```
go build -o indir .
go test ./...                # Linux only
```

indir uses Go's standard library only. The GUI's PAM login needs cgo and the PAM headers. A build without cgo serves no GUI, and with it no MCP endpoint.

## License

GPL-3.0; see `LICENSE`.
