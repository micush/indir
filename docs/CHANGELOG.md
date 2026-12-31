# Changelog

## [v454] - 2026-12-31 — Info alerts no longer need attention

### Changed
- An Info alert, such as "Device restarted", is a notice. It stays listed, under Info, but no longer counts as needing attention: not in the ring and count of Monitor ▸ Alerts, the Dashboard's health and device map, the Devices page's health, statuses and alert counts, or the red triangle in the sidebar. Topology and the Map already left info alerts out. A device's own Alerts tab still lists them.
- This replaces v453's amber ring for info alerts.

### Verified
- `gofmt`, `go vet`, `go test -race -count=1 ./...`, `node --check`, and builds for linux amd64, arm64, arm, 386 and riscv64. `internal/web` failed once because the scratch daemon had left the `indir-ro` group on the test machine; it passed with the group removed.
- Chromium, light and dark, with sample alerts: with info only the ring is green, "Nothing needs attention" and no red triangle; with a critical and a warning added the ring is red and counts 2.
- The PAM sign-in check was run for v453; no sign-in code changed.

### Not verified
- The Devices page and the Dashboard's health with a real polled device that has only an info alert.

## [v453] - 2026-12-31 — Alerts ring no longer green with alerts waiting

### Fixed
- Monitor ▸ Alerts drew its ring green when every alert needing attention was at Info severity, such as "Device restarted". It is now amber, and red when one is critical.
- Info alerts were labelled "warning" on each device's row, with an amber dot, while the Warnings count stayed 0. They are now labelled and coloured as info, with their own "Info" filter. "Warning" lists only warnings.
- The Dashboard's Open alerts tile said "warnings only" when the alerts were all info.

### Verified
- `gofmt`, `go vet`, `go test -race -count=1 ./...`, `node --check`, and builds for linux amd64, arm64, arm, 386 and riscv64.
- Real PAM sign-in: a group member got in; a wrong password, a user outside the group and root were refused.
- Chromium, light and dark, against a running daemon with sample alerts: the ring is amber for info only, red with a critical one, green with none.

### Not verified
- On a cluster with real device alerts.

## [v452] - 2026-12-31 — No Flows chart for the interfaces of an IOS-XE switch

### Fixed
- The ifIndex of a Cisco IOS-XE interface, which RESTCONF calls `if-index`, was not read. The interface was then looked for by the name the switch gives it in its flow records, so without `option interface-table` on the flow exporter it had no Flows chart.

### Verified
- A test case for `if-index`; `gofmt`, `go vet`, `go test -race ./...`, the same without cgo, builds for linux/amd64, arm64, arm, 386 and riscv64.
- On a Catalyst 9300L (17.18.4), RESTCONF's `if-index` of a port is the ifIndex its NetFlow records give it.

### Not verified
- v452 running against that switch and FlowDirector.

## [v451] - 2026-12-30 — v450 did not build over a v449 tree

### Fixed
- A v450 tree unpacked over a v449 one (a folder or a repository) kept v449's `internal/nms/sitemap.go` and failed to build with "s.mapInput undefined". The file is back, empty, so it replaces the old one.

### Verified
- Built and tested both from the archive alone and unpacked over v449 and v450.

## [v450] - 2026-12-30 — Topology: the map without lines and total

### Removed
- The lines between the gateways on **Topology ▸ Map**, their part of the marker's card, and `GET /api/nms/sitemap`. The nodes are no longer asked for them.
- The total of devices in alert in the corner of the map.

### Verified
- A running daemon with gateways at several places, in Chrome: markers, card, list, no line and no request for lines, no script error.

### Not verified
- Firefox.

## [v449] - 2026-12-30 — Topology: a map of the gateways

### Added
- **Topology ▸ Map**: every gateway on a map of the world, with the number of its devices in alert (green none, purple all still up, red one is down) and lines for the routing sessions and LLDP or CDP links between them. Point for details, click for the devices in alert, wheel and drag to look around; gateways close together are one marker. The outlines are part of the program.
- A gateway has an **Address**, a **Latitude** and a **Longitude** (all optional, shared by the cluster; Edit gateway and Configure ▸ Gateways). The coordinates are filled in from the town of the address, looked up in a list the program carries (GeoNames, CC BY 4.0): no address leaves the network. Changing them does not restart the gateway.
- API: `GET /api/nms/sitemap` (the lines) and `GET /api/places?q=` (the towns an address may be in).
- The filter of the Devices page finds devices by the name of their gateway.

### Changed
- An address or coordinates can be saved once every node of the cluster runs this version: an older node would drop them.
- The program is about 2 MB larger.

### Verified
- Tests: the lines (both ends of a session, one end gone, partly down, one address on several devices, hidden devices), the coordinates (limits, 0 is a place, shared with the cluster, older nodes), 21 postal addresses from 9 countries.
- A running daemon with 8 gateways and devices that do not answer, in Chrome, dark and light: numbers, card, list, splitting, dragging, zoom, filter, and placing a gateway by its address.

### Not verified
- Lines from real routing sessions of devices (made up in the browser test, from fixtures in the tests), a cluster of several nodes, hundreds of devices, and Firefox.

## [v448] - 2026-12-29 — MCP: tshoot, what happened to a device

### Added
- MCP tool `tshoot` (read-only and read-write callers): give a device, or an alert, and get one timeline around that moment: events, alerts, log messages of warning or worse and those that say something was done, and configuration changes, of the device and of the devices connected to it (LLDP, CDP, routing sessions). With it: the device's state and notes, routing sessions down, the configuration changes line by line, traffic and health against the same time before, and the other devices with problems in the window. What could not be read is named under `missing`.
- README ▸ Finding out what happened; help on Configure ▸ MCP.

### Verified
- Tests: the timeline and its order, repeated messages, the connected devices, configuration changes of a neighbor, an alert's device and time, wrong arguments, parts that do not answer, a timeline and a diff that are too long.
- A running indir with a running LogDirector and ConfigDirector: a configuration change, 300 lines of noise, a session dropping and the device going down came back in one answer in under 0.1 s; a read-only strict key got no configurations and no addresses; public addresses and secrets are hidden as in nms_logs and nms_configs.

### Not verified
- With a running FlowDirector (its answers are made up in the tests), with LLDP neighbors of a real device, and on a cluster of several nodes and hundreds of devices.

## [v447] - 2026-12-29 — Contents first in the README

### Changed
- README: the table of contents comes right after the introduction, before **Features**, and lists every section.

### Verified
- The order and the links of the table of contents, and the build for linux/amd64. No code changed.

## [v446] - 2026-12-29 — A list of the features in the README

### Added
- README: a **Features** section near the top, with everything InsightDirector does in short lines, grouped, with links to the details.

### Verified
- The features against the program's menus, settings, alert rules, MCP tools and help; every link inside the README; `gofmt`, `go vet`, `go test ./...` and the builds for linux/amd64 and arm64. No code changed.

## [v445] - 2026-12-28 — The sign-in box shakes everywhere

### Fixed
- The sign-in box did not shake after a wrong password in a browser that asks for less motion, as it does when the animations of the desktop are off. It shakes there too.

### Verified
- `gofmt`, `go vet`, the tests of the main package and of the web server, builds for linux/amd64, arm64, arm, 386 and riscv64, `node --check`, and the sign-in page in Chrome, with and
  without less motion asked for.

### Not verified
- Firefox.

## [v444] - 2026-12-28 — Where the sign-in page says it failed

### Changed
- *Login failed*, and what else the sign-in page has to say, is under the box and not in it. The box does not move when it comes.

### Verified
- `gofmt`, `go vet`, the tests of the main package and of the web server, builds for linux/amd64, arm64, arm, 386 and riscv64, `node --check`, and the sign-in page in Chrome.

## [v443] - 2026-12-28 — Login failed

### Changed
- A refused sign-in says **Login failed** and no more. The reason is in the log, as before.

### Verified
- `gofmt`, `go vet`, the tests of the main package and of the web server, builds for linux/amd64, arm64, arm, 386 and riscv64.

## [v442] - 2026-12-28 — Product names, the short ones

### Changed
- The short names of DNSDirector, NTPDirector and NetworkDirector, and those written with a space, are gone too: every text says the one name. The facts of a device of the platform dnsdir say *DNSDirector*, *DNS gateway cluster*; of the platform ntpdir *NTPDirector*.

### Added
- The sign-in window shakes when the name or the password is wrong, but not where the system asks for less motion.

### Verified
- `gofmt`, `go vet`, `go test ./...`, builds for linux/amd64, arm64, arm, 386 and riscv64, `node --check`, and the sign-in page in Chrome.

## [v441] - 2026-12-28 — Product names

### Changed
- The products are called **DNSDirector**, **NTPDirector** and **NetworkDirector** everywhere, not by their longer names, older entries here included.

### Removed
- The line *Sign in with your system account* on the sign-in page.

### Verified
- `gofmt`, `go vet`, `go test ./...`, builds for linux/amd64, arm64, arm, 386 and riscv64, `node --check`, and the sign-in page in Chrome.

## [v440] - 2026-12-28 — Cut letters on the speed test page

### Fixed
- Speed test: with a system font wider than Roboto the last letter of DOWNLOAD and UPLOAD was cut off, and a long result would have been. No text on the page is cut at the edge of its box now.

### Verified
- `gofmt`, `go vet`, `go test ./...`, builds for linux/amd64, arm64, arm, 386 and riscv64, ESLint, and the page in Chrome with two other fonts and results of five digits.

### Not verified
- Firefox. The results on a narrow screen.

## [v439] - 2026-12-27 — Up to date

### Changed
- Configure ▸ Devices ▸ DNS and ▸ Descriptions: a preview or a run with nothing to list says **Up to date**. It said *Nothing to show*.

### Verified
- `gofmt`, `go vet`, `go test ./...`, builds for linux/amd64, arm64, arm, 386 and riscv64, ESLint.

### Not verified
- In a browser.

## [v438] - 2026-12-27 — Operate ▸ Speed Test

### Added
- **Operate ▸ Speed Test**, in the menu while the speed test is on: the gateways with a link to the test on each one's address and anycast address. It comes and goes a few seconds after the
  switch under Configure ▸ Settings ▸ Speed Test is changed, in every open console. A read-only account has it too.

### Verified
- `gofmt`, `go vet`, `go test ./...`, builds for linux/amd64, arm64, arm, 386 and riscv64, ESLint, and the menu and the page in Chrome with a running daemon.

## [v437] - 2026-12-27 — The node's name on the speed test page

### Added
- The speed test page says the host name of the node that answers, centred under the logo, as large as the *Mbps* labels.

### Verified
- `gofmt`, `go vet`, `go test ./...`, builds for linux/amd64, arm64, arm, 386 and riscv64, ESLint, and the page in Chrome, wide and narrow, light and dark, with a running daemon.

## [v436] - 2026-12-27 — Speed test without the options icon

### Removed
- The icon above **Start** on the speed test page, which only showed the visitor's address. The page is not told the address any more.

### Changed
- The speed test page follows the browser's light or dark mode also while it is open. The sun or moon still switches it; switched back, it follows the browser again.

### Verified
- `gofmt`, `go vet`, `go test ./...`, builds for linux/amd64, arm64, arm, 386 and riscv64, ESLint, and a whole test in Chrome, wide and narrow, with a running daemon; the light and dark modes in Chrome.

## [v435] - 2026-12-27 — Speed test links

### Fixed
- Configure ▸ Settings ▸ Speed Test: a link to a gateway's **Anycast FQDN** was shown although the gateway has no anycast address, or only paused ones: the name is not in DNS then. It is shown
  only with an anycast address that is in use, and a gateway paused on all nodes has no links.

### Verified
- `gofmt`, `go vet`, `go test ./...`, builds for linux/amd64, arm64, arm, 386 and riscv64, ESLint, and the choice of the links with made-up gateways.

## [v434] - 2026-12-27 — Speed test

### Added
- A speed test at `/speedtest` on the gateways' addresses (VIPs and anycast), without a login: ping, jitter, download and upload between a browser and the node that answers.
  It is OpenSpeedTest 2.5.4 (MIT License), in `source/webui/speedtest`; its README lists what was changed. No link or request of it goes to another site.
- **Configure ▸ Settings ▸ Speed Test** (`settings.speedtest`, shared by the cluster): on or off (off by default), test time, connections, tests at once, allowed sources.
  Off, or for a source not on the list, the address answers 404. A client over the number of tests waits for its turn.
- While it is on, the gateways' addresses speak HTTP/1.1, not HTTP/2, to the sources that may use it: over HTTP/2 all the connections of a test are one.

### Verified
- `gofmt`, `go vet`, `go test -race ./...`, builds for linux/amd64, arm64, arm, 386 and riscv64, ESLint. In Chrome against a running daemon with a gateway: over a link shaped to
  200 Mb/s it says 198.6 down and 199.3 up; unshaped about 5 Gb/s down and 4.5 up, with no change of the gateway's state; a second client waits and then starts.

### Not verified
- An anycast address, IPv6, other browsers, a gateway with several nodes under load.

## [v433] - 2026-12-27 — The order of the device cards

### Changed
- Devices, Cards: the same order as the table, the devices with an open alert first, then the others, each by name. They were ordered by status before the name.

### Verified
- `gofmt`, `go vet`, `go test ./...`, builds for linux/amd64, arm64, arm, 386 and riscv64, ESLint, and the cards in a browser with a running daemon and made-up devices.

## [v432] - 2026-12-27 — The order of the device table

### Changed
- Devices, Table: the devices with an open alert come first, then the others, each by name (sw2 before sw10), over all pages. They were in the order of the inventory. The cards are as they were.

### Verified
- `gofmt`, `go vet`, `go test ./...`, builds for linux/amd64, arm64, arm, 386 and riscv64, ESLint, and the table in a browser with a running daemon and made-up devices.

## [v431] - 2026-12-27 — A header for the kind of an event

### Fixed
- The column of the pills in the Events table (Monitor ▸ Events, and a device's Events tab) had no header. It is **Kind**, as in the CSV file, and the table can be sorted by it.

### Verified
- `gofmt`, `go vet`, `go test ./...`, builds for linux/amd64, arm64, arm, 386 and riscv64, ESLint.

### Not verified
- In a browser.

## [v430] - 2026-12-27 — Up and Down

### Changed
- The status of a device is **Up** (was Answering), **Degraded** (Partly), **Down** (Not answering), **No poller**, **Not polled yet** or **Disabled** (Off, or Paused on the Dashboard): in the
  table, the cards, the tiles, the Dashboard, the Topology and the CSV file.
- A device that is up and has an open alert says **Alert**, in amber. It said Answering, in the same words as a healthy one.
- **No poller** is red in the table too.
- The events say *Down: …* and *Up again*, and the alerts *Device down* and *Device degraded*, in mail and webhooks as well. Events recorded before keep their words.
- The Devices filter takes `is:up`, `is:degraded` and `is:disabled`; `is:answering` and `is:partly` still work.
- The API and the MCP tools give the same values as before (`ok`, `warn`, `bad`, `none`, `off`, `orphan`).

### Verified
- `gofmt`, `go vet`, `go test ./...`, builds for linux/amd64, arm64, arm, 386 and riscv64, ESLint, and the Devices page in a browser with a running daemon and made-up devices.

## [v429] - 2026-12-27 — The controls of Events and Device logs in their tables' bars

### Changed
- Monitor ▸ Events: the time range, the filter, the choice of events and *Local time* are in the bar of the Events table, as the filter of Device logs is, and no longer two rows above the tiles.
- Monitor ▸ Device logs: the time range is in the bar of the Messages, before the filter. The bar is there while LogDirector is asked and when it has nothing. *Refresh* is gone; Enter in the
  filter asks again.

### Verified
- `gofmt`, `go vet`, `go test ./...`, builds for linux/amd64, arm64, arm, 386 and riscv64, ESLint, and both pages in a browser with a running daemon and made-up events and messages.

## [v428] - 2026-12-27 — Reverse zones that were not found

### Fixed
- Configure ▸ Devices ▸ DNS: PTR records were left out as **no zone** although the reverse zone is there, seen with an IPv6 zone for a /16 (`5.f.d.f.ip6.arpa`). The zone was looked
  up by the name of a single address, and an answer without an SOA record ended the search. It is looked up by the /24 or /64 now, as the node's own registration does; then the
  zones above it are tried, then the primary servers of the domains. An answer from a resolver that speaks for the private ranges itself (SOA `localhost`) is not taken for a zone.
- The reason beside **no zone** says which server was asked and what it answered.

### Verified
- `gofmt`, `go vet`, `go test -race ./...`, `CGO_ENABLED=0` vet; builds for linux/amd64, arm64, arm, 386 and riscv64. The search in unit tests with DNS servers of their own.

### Not verified
- Technitium DNS Server, where this was seen.

## [v427] - 2026-12-27 — The summaries of the DNS and Descriptions runs are in the log

### Changed
- Configure ▸ Devices ▸ DNS and ▸ Descriptions: the text above the table (numbers, zones, nodes, devices passed over, next run) is gone. Each node writes its part to its
  own log after every run and every preview, also when nothing changed. The table of the last run or the preview stays, and is not there while it has no rows.

### Verified
- `gofmt`, `go vet`, `go test -race ./...`, `CGO_ENABLED=0` vet; builds for linux/amd64, arm64, arm, 386 and riscv64; `node --check`, ESLint `no-undef`. Both pages in Chromium.

## [v426] - 2026-12-27 — No updates to the DNS servers of others

### Changed
- Configure ▸ Devices ▸ DNS: what a node could not do (a server it does not reach, or that refuses it) is in that node's log, no longer on the page.

### Fixed
- The PTR record of a public address was sent to whoever serves its reverse zone, such as the internet provider, and failed at every run. The reverse zone of a public address is
  left alone now unless it is on the server of one of the domains, or has a row of its own under Domains. The address is listed as **no zone**, with the reason.

### Verified
- `gofmt`, `go vet`, `go test -race ./...`, `CGO_ENABLED=0` vet; builds for linux/amd64, arm64, arm, 386 and riscv64; `node --check`, ESLint `no-undef`.

## [v425] - 2026-12-27 — Long names are cut in the DNS and Descriptions tables

### Changed
- Configure ▸ Devices ▸ DNS and ▸ Descriptions: the table of the last run and the preview is never wider than the page. A value too long for its column is cut with "…", and
  the whole of it is in the tooltip. The filter and the CSV file work on the whole value, as before.

### Verified
- `gofmt`, `go vet`, `go test -race ./...`, `CGO_ENABLED=0` vet; builds for linux/amd64, arm64, arm, 386 and riscv64; `node --check`, ESLint `no-undef`. Both tables in Chromium
  with made-up long names.

## [v424] - 2026-12-27 — The interface names in DNS are shared out among the nodes

### Changed
- Configure ▸ Devices ▸ DNS: all the nodes register, not one. Each name, and each reverse name, belongs to one node of a run, worked out from the name and the nodes that take
  part, so an address several devices have is still written by one node. When a node goes, the others do its names at the next run; the rest stay where they are.
- Any node starts a run that is due; the next one does if the first does not. In a run on schedule the nodes start 3 seconds apart.
- Before a run every node says whether it reaches the DNS servers (UDP and TCP). One that does not, or that a server refuses, leaves the names of those zones to the others;
  when that shows only during the run, the run is repeated without it there. A refusal is remembered for a day, or until the domains or keys change.
- Every node has to be allowed to update: with a TSIG key it is, with a list of addresses put all the nodes on it.
- What is registered is remembered name by name, with the newest word on a name counting, and is the same on every node (`nms/ifdnsnames.json`). What v419 to v423 kept
  (`nms/ifdns.json`) is taken over. While a cluster is being updated, a node of before goes on doing all the names, and the new ones take over what it did.
- The page shows the run of all the nodes put together, how many names each had, and which could not do their part. `GET /api/nms/ifdns` has `last` and `preview`, each with
  `at`, `action`, `report` and `nodes`, in place of `report`, `preview`, `at`, `action`, `node` and `previewed_at`.

### Verified
- `gofmt`, `go vet`, `go test -race ./...`, `CGO_ENABLED=0` vet; builds for linux/amd64, arm64, arm, 386 and riscv64; `node --check`, ESLint `no-undef`. Unit tests with 8 nodes: each
  name done once, a node away and back, a restart, removal, nodes without the server.
- A real cluster of four nodes in network namespaces, BIND 9.18 and 30 made-up switches with 900 names: preview, run, removal; a node without DNS and one the server refused;
  a node killed, and the schedule carried on by the others with every address changed; a node of v423 among those of v424, before and after it was updated.

### Not verified
- Nodes in different datacenters. More than four real nodes.

## [v423] - 2026-12-27 — Find a platform by typing; PTR records that are right stay

### Added
- The Platform field of a device is a box to type in: the list under it keeps the platforms that hold every word typed, in the name shown (`cisco xe`) or the stored one
  (`nxos`). Enter, Tab or a click takes one, Esc puts the former back, a click opens the whole list. In the device form of the topology and the table of
  Configure ▸ Devices.

### Changed
- Configure ▸ Devices ▸ DNS: with **Replace records indir did not write** on, a PTR record is no longer replaced when its name has the address (`files.example.com` for the address of
  files.example.com). It is listed as **not ours**, with the reason. When the name cannot be looked up, the record stays too.
- The temporary (privacy) IPv6 addresses of a Linux host are not registered. The next run takes out the ones that were. A host read over SNMP does not tell them apart.

### Verified
- `gofmt`, `go vet`, `go test -race ./...`, `CGO_ENABLED=0` vet; builds for linux/amd64, arm64, arm, 386 and riscv64. `node --check` and ESLint `no-undef`.
- The DNS changes in unit tests against a DNS server of their own. The Platform field in Chromium with the daemon running and a PAM sign-in.

## [v422] - 2026-12-27 — Interface names in DNS as the device writes them

### Changed
- Configure ▸ Devices ▸ DNS: `{interface}` no longer puts a dash between the type and the number of an interface: `eth0` is `eth0` (it was `eth-0`), `Ethernet1/2` is
  `ethernet1-2`, `vlan10` is `vlan10`. A dash stands only where the device has something a DNS name cannot hold. `{type}` and `{port}` are as they were, so
  `{host}-{type}-{port}` gives the old names. The next run takes out the names indir registered before and registers the new ones, PTR records too.

### Verified
- `gofmt`, `go vet`, `go test -race ./...`, `CGO_ENABLED=0` vet; builds for linux/amd64, arm64, arm, 386 and riscv64; `node --check`. The change of the names in a
  unit test against a DNS server of its own.

## [v421] - 2026-12-27 — Interfaces with several neighbors

### Fixed
- Configure ▸ Devices ▸ Descriptions: an interface with several LLDP or CDP neighbors could get the reverse DNS name of just one of them from ARP. It is left alone now.

### Added
- Such an interface is listed in the preview and the last run as **several neighbors**, with their names, unless its description was typed.
- When exactly one of the neighbors announces itself as a switch or a router, and every other as a phone, an access point or a host, the interface is named
  by that one. A neighbor that announces nothing leaves it undecided.

### Verified
- `gofmt`, `go vet`, `go test -race ./...`, `CGO_ENABLED=0` vet; builds for linux/amd64, arm64, arm, 386 and riscv64; `node --check`, ESLint `no-undef`.
  The capabilities in the shapes expected of AOS-CX, EOS, NX-OS, IOS-XE, Junos and lldpctl, in unit tests; the list in Chromium with made-up answers.

### Not verified
- Real switches with several neighbors at a port, and so the exact form in which each make reports the capabilities.

## [v420] - 2026-12-27 — No secrets in the change summaries

### Fixed
- The one-line summary of a configuration change (Operate ▸ History, and the log): a webhook address is shown as its host alone, since the token is
  often in the rest of it. v419 hid the passwords and keys, not this.

### Verified
- `gofmt`, `go vet`, `go test -race ./...`, `CGO_ENABLED=0` vet; builds for linux/amd64, arm64, arm, 386 and riscv64. The summary itself in a unit test.

## [v419] - 2026-12-27 — Interface names in DNS and interface descriptions

### Added
- Configure ▸ Devices ▸ DNS: the interfaces of the devices are registered in DNS by dynamic update, every 60 minutes unless changed. Every matching
  device goes into every domain listed; the server is the primary of the zone's SOA record; a TSIG key per domain is optional, and a row with a
  reverse zone gives that zone's key. Naming rules by interface wildcard with `{host}`, `{interface}`, `{type}` and `{port}` (default
  `{host}-{interface}`: `core1-ethernet-1-2`), a device filter with wildcards (`!` leaves out), PTR records, TTL. A record that holds something else and
  was not written by indir is left alone unless **Replace records indir did not write** is on. Records are taken out when the interface, its address or
  the device goes; a device nothing is known of keeps its records. A name that is right already is not written again, and one indir did not write
  is never taken out.
- Configure ▸ Devices ▸ Descriptions: the descriptions of the interfaces are written on the devices from LLDP, then CDP, then the reverse DNS name of the one
  host ARP finds at the port, every 60 minutes unless changed. Empty descriptions are filled and indir's own kept up to date; a typed one is never
  changed, and one that says the same already (`Gi1/0/1` for `GigabitEthernet1/0/1` too) is not written again. Any description of an interface that was offline for 7 days (0: never) is removed. Rules by interface wildcard, the same device filter,
  and an option to save the device's configuration afterwards.
- Both are off until switched on, and both have **Preview** (nothing is changed) and a run on demand. `GET` and `POST /api/nms/ifdns`, `/api/nms/ifdesc`.
- DNS is registered by one node (the lowest node ID that is up), descriptions are written by the node that polls the device. What was registered and
  written is copied to every node after a run (`nms/ifdns.json`, `nms/ifdesc.json`).

### Fixed
- Linux devices: an interface's description (its alias) was never read, and setting one from the Device page failed and was undone: `ip -j addr` leaves the
  alias out unless asked for details.
- The one-line summary of a configuration change, in Operate ▸ History and in the log, could show a secret or the start of one: the mail or webhook
  password in the alert settings, the LDAP bind password, a single sign-on client secret. It now says only that it changed. Summaries kept from before
  are not rewritten.

### Verified
- `gofmt`, `go vet`, `go test -race ./...`, `CGO_ENABLED=0` vet; builds for linux/amd64, arm64, arm, 386 and riscv64. `node --check` and ESLint
  `no-undef` over the scripts.
- One running node against BIND 9.18 (one zone with a TSIG key, one without, a reverse zone), three Linux hosts in network namespaces with real lldpd, and a
  made-up EOS switch: preview, run, the schedule, a changed address, a filter and rules added later, another's records, a CNAME at the name, removal;
  descriptions from LLDP and from ARP with BIND's reverse names, a typed one left alone, removal of one offline for 7 days (its start date moved
  back), save. Two nodes, one taking over from the other: in the unit tests only.

### Not verified
- A real switch of any make. CDP as the source outside the unit tests. DNS servers other than BIND (Windows DNS with secure updates only takes GSS-TSIG,
  which is not supported). A real cluster of several nodes.
- Linux hosts are described from LLDP alone: their ARP table is not read.

## [v418] - 2026-12-26 — Device flows further back than six hours

### Fixed
- Device ▸ Flows, and the flows chart of an interface, were empty once dragged back more than about six hours. A FlowDirector keeps minutes for
  six hours and whole hours after that, and leaves an hour that a request covers only in part out of its answer. The past is now asked for in
  whole hours: the chart is cut to the stretch shown, the totals and lists are of the nearest whole hours (at least one). Ranges up to now that
  reach back further than six hours were missing their first, partial hour for the same reason.
- An interface's flows chart could show the stretch before the last drag for up to half a minute: the kept answer was found by the width of the
  range alone.
- A drag that began on a chart's tooltip, which lies under the pointer, did nothing.

### Added
- The charts of Monitor ▸ MCP can be dragged back in time. `GET /api/mcpusage?window=…&to=UNIX` is a window that ends then; the answer has `oldest`.

### Verified
- `gofmt`, `go vet`, `go test -race ./...`, `CGO_ENABLED=0` vet; builds for linux/amd64, arm64, arm, 386 and riscv64. `node --check` and ESLint
  `no-undef` over the scripts.
- Against a running FlowDirector v91 with 20 hours of made-up flows: 1, 6 and 12 hours wide and a quarter of an hour, ending now, 2 and 7 hours
  ago, before and after the change. In Chromium: Monitor ▸ MCP and Node.

### Not verified
- A FlowDirector whose `minute_hours` is set below 6: between that age and six hours a part of an hour is still missing. The Device page itself
  against that FlowDirector.

## [v417] - 2026-12-26 — Monitor ▸ Node and Device logs: drag the charts

### Added
- Monitor ▸ Node and Monitor ▸ Device logs: the charts are dragged through time as on a device's page: right for earlier, left to come forward, the
  range keeps its length, the dates and a link **Now** beside it. On Node the figures at the top and the tables stay those of now. Custom dates
  move the same way.
- Node stops at the oldest minute the node keeps (30 days at most; `oldest` in `GET /api/host`, for the cluster as one that of the node with the
  oldest). How long a LogDirector keeps its messages is not known here: past them the chart is empty, and can still be dragged. The same on a
  device's Logs tab, where a stretch without a message had no chart to drag.

### Changed
- Monitor ▸ Node: two charts side by side at most, on a wide screen too (it was three, and the fourth alone below).

### Verified
- gofmt, go vet, tests with the race detector, CGO_ENABLED=0 vet, builds for amd64, arm64, arm, 386 and riscv64; ESLint no-undef.
- In Chromium with a running daemon and made-up answers for the history: both pages, both ends, the refresh while in the past, every range, custom
  dates, Now.

### Not verified
- A real LogDirector; the cluster shown as one node; touch screens.

## [v416] - 2026-12-26 — the Dashboard's Throughput chart can be dragged

### Added
- Dashboard ▸ Throughput: drag to the right for earlier traffic, to the left to come forward, six hours in view. The dates stand in the card's
  title with a link **Now**. The rest of the Dashboard stays at the present and keeps refreshing. It stops at now and at the oldest sample
  kept in full detail (the days kept under Configure; past that there is one sample an hour, too few for this chart).
- `GET /api/nms/throughput?to=UNIX`: the six hours up to then, summed over every node with a new cluster query (`dashpast`). Two samples of each
  five minutes are read. A node that is away or runs an older version is counted as missing, and the title says how many are.

### Verified
- gofmt, go vet, tests with the race detector, CGO_ENABLED=0 vet, builds for amd64, arm64, arm, 386 and riscv64; ESLint no-undef. New tests: the
  figures of an earlier stretch, an hour without polls in it, a node that does not know the question.
- In Chromium with a running daemon, two devices and two days of samples: both ends, the refresh while in the past, Now, the tooltip.

### Not verified
- A cluster of several nodes; how long it takes with hundreds of devices; touch screens.

## [v415] - 2026-12-26 — drag a chart through time

### Added
- A device's page: drag any chart to the right to see what came before, to the left to come forward again. The range chosen at the top keeps
  its length; every chart of the tab moves along, and the new stretch is read when the chart is let go. Every tab with a range (Events,
  Flows and Logs too) then shows the same stretch. The dates stand beside the list of ranges, with a link **Now** back to the present.
  Custom dates move the same way: the two date fields follow.
- It stops at now, and at the oldest sample any node keeps of the device (the page is told: `first` in the snapshot; a node of an older
  version does not say, and does not count). The large chart of an interface can be dragged as well and stays open.
- A press that moves less than 5 pixels is a click, as before.

### Verified
- gofmt, go vet, tests with the race detector, CGO_ENABLED=0 vet, builds for amd64, arm64, arm, 386 and riscv64; ESLint no-undef.
- In Chromium with a running daemon and nine days of samples: Latency, Polling, Health and Interfaces, the large chart, the 30-second refresh
  while in the past, both ends, custom dates, light and dark.

### Not verified
- Touch screens; the Flows and Logs tabs (the same charts, no collector at hand); a cluster of several nodes.

## [v414] - 2026-12-26 — an outage is on the latency charts

### Fixed
- Latency tab of a ping, DNS or HTTP device: a check that failed was left out of the charts, so Loss stayed at 0% through an outage. Every
  failed check now counts as 100% loss, and Round trip has no value for it. That a check failed was always kept, so past outages show too,
  on every range. (A DNS or HTTP check that got a wrong answer is a failed check, as it is for the device's state.)
- While such a device does not answer, its line under SLA probes said "ok" with the round trip of its last answer; it says "no answer" and
  100%. The same for the round trip of a node that gets no answer, under Every polling node.

A chart's point is the average of its stretch of time: 18 minutes are about 30% of the hour that a point of Last Month stands for.

### Verified
- gofmt, go vet, tests with the race detector, CGO_ENABLED=0 vet, builds for amd64, arm64, arm, 386 and riscv64; ESLint no-undef.
- In Chromium with a running daemon: a week of one-minute samples as v413 keeps them, with 18 minutes of failed polls two days ago (Last Week,
  Last Month), and a device that stops answering (Last Hour).

### Not verified
- DNS and HTTP devices in the browser; a cluster of several nodes.

## [v413] - 2026-12-24 — Ctrl-click a chevron: all of them

### Added
- Ctrl-click (⌘-click on a Mac) on a chevron opens or closes all of them: the headings of the sidebar, the devices under Monitor ▸ Alerts (on every page of the list), the tree of a backup server's Inventory tab, and the cards and lines that fold (Certificate, Protocols, the scheduler's runs …). The one clicked says which way.
- The sidebar then keeps all headings open while you go from page to page, until a heading is clicked without Ctrl.

### Verified
- gofmt, go vet, tests, builds for amd64 and arm64; ESLint no-undef over the scripts. In Chromium with a running daemon: the sidebar, the alerts of six devices (also after the page refreshed itself), the folding cards of the Web GUI page, and a backup server's tree with made-up contents.

### Not verified
- ⌘-click on a Mac; the folding lines of the scheduler and of Protocols (the same code as the Web GUI page's).

## [v412] - 2026-12-24 — a green circle for a resolved alert

### Changed
- The subject of the mail for a resolved alert starts with a green circle (🟢), like the red, orange and blue ones of the others. It was a check box.

### Verified
- gofmt, go vet, tests, builds for amd64 and arm64.

## [v411] - 2026-12-24 — the Flows chart of a server's interfaces

### Added
- Devices ▸ a Linux or Windows server ▸ Interfaces ▸ an interface: the Flows chart, for a server that does not export flows itself. It shows what the network's exporters saw to (In) and from (Out) the interface's addresses; FlowDirector counts a flow that several of them saw once. A click on the large chart opens FlowDirector on those addresses. Not for the loopback interface, nor for one without a global address. No chart when FlowDirector saw nothing.

### Fixed
- A Linux host that does export flows had no Flows chart: the driver did not keep the ifIndex that `ip -j addr` gives.
- The Flows chart of an interface could draw In or Out of another interface: FlowDirector's answer also has the interfaces at the other end of the same flows, and the first of a direction was taken. Any platform.
- A minute without flows was left out and moved the rest of the chart; it is drawn as 0.

### Verified
- gofmt, go vet, tests with the race detector, CGO_ENABLED=0 vet, builds for amd64, arm64, arm, 386 and riscv64.
- Live: indir polling a Linux host over SSH, a real FlowDirector v89, NetFlow v5 sent to it; the chart in Chromium with the flows of a router about the host, and with the host's own flows beside a larger interface's.

### Not verified
- A Windows server; IPv6 flows; a FlowDirector key that hides addresses.

## [v410] - 2026-12-24 — alert mails that are read at a glance

### Changed
- The alert mail has a new look (`alerts_mailpage.go`): the name of the device, gateway or node is the largest thing on it, on a band in the colour of the severity; under it one sentence, the reason in a box, and when it started. A repeat says how long the alert has been open; a resolved one says how long it lasted.
- A rule with a limit shows the value in large, the limit, and (for a percentage) a bar.
- The devices behind a gateway that is down are a table of names and addresses, 25 at most on the page; the text part has them all.
- The subject starts with a coloured mark, the severity and the name: `🔴 Critical: sw1 – Device not answering [indir]`. It was `[indir] [critical] Device not answering — sw1 (node)`: a mail filter on the old words (`[critical]`, `RESOLVED [indir]`, `STILL OPEN`) has to be changed. `[indir]` is still in every subject.
- Times are in the time zone of the node that sends the mail, and the zone is written with them (was: always UTC).
- The mail fits a phone and follows the dark setting of a mail reader that has one. The text part has the same words in the same order.

### Added
- A button that opens the device in the GUI (the alerts page for an alert that is not about a device). Its address is `sso_base_url` when that is set, else the name of the node that sends the mail and the GUI's port; no button when the GUI listens on loopback only.

Webhooks are as they were.

### Verified
- gofmt, go vet, tests with the race detector, CGO_ENABLED=0 vet, builds for amd64, arm64, arm, 386 and riscv64. New tests: every rule makes a mail, escaping, long lists, the words, the address of the button. The mail over a test SMTP server (STARTTLS, TLS, none).
- Looked at in Chromium at desktop and phone width, light and dark.

### Not verified
- Outlook, Gmail and Apple Mail themselves. Outlook for Windows shows square corners and a plain colour in place of the gradient.
- The button's address in a real network.

## [v409] - 2026-12-22 — One memory chart on a device's Health tab

### Changed
- The memory was drawn twice on Devices ▸ a device ▸ Health: in "CPU and memory" and in "Memory use" beside the Memory table. The first is
  now **CPU** alone; "Memory use" has every memory of the device, the swap included. A device that reports only an overall figure, with
  nothing for "Memory use" to draw, still has its line with the CPU. Looked at in Chromium.

## [v408] - 2026-12-22 — A rebuilt node gets its chart history back

### Added
- The chart history is kept on two nodes of a device's site, but the second copy began with each new poll: a node that was rebuilt, or away
  for more than four hours, never got what was polled before, and it was on one node only from then on. Each node now looks at what the
  others hold of the devices it keeps (a few minutes after the start, then hourly) and copies the days, or parts of days, it lacks. What it
  has itself stays; samples are put together by their time and node, so nothing is there twice.
- `indir --chart-copies` says whether a node has all that the others have: **look on one node of a site before the other is rebuilt**.
  The Log says when copying starts and ends.
- Copying stops while less than 1 GB or 5% of the disk is free, and says so. Not done with `nms_copies` 1, and a day that two other nodes
  hold already is not copied to a third.

### Good to know
- Both copies are on nodes of the same site: a whole site lost is lost, unless the chart history is in the backups. The events are not
  copied back (they are in every backup). Nodes on a version before this one are not asked; copying needs both nodes on it.

### Verified
- Race tests: a rebuilt node, two halves, damaged and foreign data, a node that goes away in the middle, a restart. Two clustered daemons:
  12 days of 40 devices, all deleted on one node, came back in 77 seconds, every file the same as on the other.

### Not verified
- 90 days of hundreds of devices, and the load that makes on a WAN between nodes of one site.

## [v407] - 2026-12-22 — Backups without the chart history, for who wants that

### Added
- Configure ▸ Backup ▸ **Exclude chart history** (`settings.backup.exclude_charts`, shared, off by default): from each node's next backup on,
  the history behind the device charts (`nms/series`) is left out of the archives. Everything else stays in: settings, keys, events,
  billing records, each device's latest state. Command line: `indir --backup-charts exclude|include`.
- Such an archive has `-nocharts` in its name, is marked **no chart history** under its server and in the Restore list, and the restore's
  question says so. Restoring one leaves the chart history that is on the node where it is. **Keep** counts both kinds alike.

### Changed
- Versions before this one do not list or remove archives named `-nocharts`, and refuse a configuration file that has `exclude_charts`:
  upgrade every node before ticking the box, and untick it before going back.

### Verified
- Race tests, vet; two clustered daemons with real PAM and a real sshd: ticked in Chromium (dark and light), the setting reached both
  nodes, a backup with and one without the history were made and listed, and one without was restored from the command line with the
  node's chart history kept.

### Not verified
- How much smaller the archives of a large site become; the restore through the page up to the restart.

## [v406] - 2026-12-22 — Keeping fewer backups holds on every node at once

### Fixed
- Configure ▸ Backup ▸ **Keep** made smaller only took effect for a node's backups after that node's next backup: each node removes its own
  archives, and did so only after an upload. Every node now removes its extra ones from every server within a minute of the change (and
  once after this upgrade); a server that does not answer is tried again.
- A backup makes room before it uploads: a node's archives beyond the number to keep, and its uploads that were cut short (`.part`), are
  removed first. On a full server the upload failed, and since the old ones were only removed after an upload the server stayed full.

### Verified
- Unit tests, and the SFTP test against a real sshd (another node's files stay). Not run on a cluster.

## [v405] - 2026-12-22 — A node's own alerts are listed under the node

### Fixed
- Monitor ▸ Alerts listed the alerts a node raises about itself under the first word of their subject: the full disks of four nodes were
  four equal rows under "/", with no node named, and a gateway's alerts were under "group". They are now under the node, and a gateway's
  under the gateway ("group 10 v4"). The Dashboard, the device list and the device page's Alerts tab go by the same name.
- A node that is also in the inventory showed a full disk, a busy CPU or a full memory twice (its own alert, and the one of the node that
  polls it as a device). That is one row now, and acknowledging or silencing it does so for both. The messages sent (webhooks, mail) are
  still two: the alerts are raised on different nodes.

### Verified
- The grouping and merging with the alerts of the report, run in Node.js; no undefined names in the scripts. Not looked at in a browser.

## [v404] - 2026-12-22 — Less waiting and less traffic

### Changed
- **The device list and the Dashboard answer at once.** The nodes used to stop asking each other three minutes after the last page;
  the next question (an MCP client that asks every five minutes, say) then waited for every node. They now go on asking every 30
  seconds for a quarter of an hour. What is 20 to 90 seconds old is shown as it is and asked for behind the page; a node that has just
  failed to answer is not waited for again. Several pages that need the same node share one question. A slow request says in the Log
  which node took how long.
- **The list needs no file read.** The short form of a device's snapshot is kept when the snapshot is saved; the files of all polled
  devices were read and decoded again for each list. The same goes for the time of a copy when another node hands one over.
- **Alerts of the cluster in one answer.** `GET /api/alerts/all` (new): the node the page is on asks the others, shares an answer for
  three seconds between the open tabs, and says only "the same" when nothing changed. Closed alerts are sent only to the lists that
  show them. `GET /api/alerts` takes `closed=0`; without it the answer is as before.
- **The device list sends what changed.** `GET /api/nms/devices?have=TOKEN` answers with the rows that are not in the list the page
  has. Without `have` the answer is as before (MCP, scripts).
- **The scripts and styles are kept by the browser,** each under a name made from its content, so an upgrade fetches what it changed.
  The page itself is never kept. The help (a fifth of the GUI) is loaded when it is first opened.
- The alerts file is written when the alerts changed, not every 15 seconds, and the lists do not wait for the disk.
- Copies for the second node are encoded once, not twice.
- The interfaces' ifIndexes are kept ten minutes: the Flows chart asked every node for the device's whole snapshot each time.

### Verified
- gofmt, vet, race tests, vet and tests with cgo off, cross-builds for amd64, arm64, arm, 386, riscv64, `node --check`, and a search for
  undefined names in the GUI's scripts.
- Two daemons with real PAM and 41 ping devices, the second behind a path with 0.8 s round trip: the list after 310 idle seconds took
  0.82 s with v403 and 0.018 s with this version, with data as recent. A page reload fetched 1 kB of files instead of 306 kB.
  Chromium: Dashboard, Devices, Topology, Alerts (with and without closed ones), Events, the settings, the help; an acknowledgement
  showed at once; the list put together from changes was the full list each of 14 times.

### Not verified
- A cluster of eight nodes with hundreds of devices, and a rolling update from v403 with nodes on both versions (a node on an older
  version sends its closed alerts whatever it is asked, and the asking node leaves them out: a unit test only).

## [v403] - 2026-12-21 — The Flows chart of a FortiGate interface

### Fixed
- A FortiGate interface got no Flows chart: its exporter sends ifIndex numbers only, and the ifIndex was not looked for in what the
  FortiGate gives. It is the interface's `snmp-index` (in its configuration), which is now used, as is the AOS-CX `ifindex`.

## [v402] - 2026-12-21 — No words under an interface's charts

### Changed
- An interface that has no Flows chart shows nothing about it: the lines that said why (v398, v401) are gone. The chart is there when
  FlowDirector has flows on the interface, and not otherwise.

## [v401] - 2026-12-21 — The Flows chart of an interface survives the refresh

### Fixed
- The Flows chart was drawn at the first opening and left out at every refresh. A refresh draws the tab aside and puts it on the page
  when it is done, and the chart was only added to charts that were already on the page. It is now added to the drawing it belongs to
  (the refresh waits for it at most 1.5 seconds; a slower answer is drawn when it comes), and when FlowDirector does not answer a
  line says so.

## [v400] - 2026-12-21 — Click a chart for the large one, the large Flows chart for the flows

### Changed
- On an interface's charts a click on a small chart shows the large one (pointing at it still does). A click on the large **Flows**
  chart opens FlowDirector's page on that interface; the small one no longer opens it.

### Fixed
- The Flows chart did not show on a port with transceiver charts: it was asked for only after the other charts, which wait for the
  transceiver's readings. It is now asked for at once, beside them, and when it cannot be drawn a line says why (also when FlowDirector
  has too few points on it, or the drawing failed).

## [v399] - 2026-12-21 — The interface's Flows chart stays, and opens FlowDirector

### Fixed
- The Flows chart of an interface was drawn once and gone at the next refresh: the page draws its charts again at every refresh, and
  the answer of the FlowDirector (which takes longer than the other charts) arrived for a drawing that was already replaced. The
  chart is now drawn on whatever drawing is there when the answer arrives, the last answer is kept in the page and drawn at once
  by the next refresh (asked again after 45 seconds), and the server keeps its answer for 30 seconds.

### Added
- Clicking the Flows chart opens FlowDirector's own Flow page in a new tab, on just that interface (its exporter and ifIndex) and the
  range shown here, grouped by host, as the Flows tab's tiles and rows do.

## [v398] - 2026-12-21 — The interface's Flows chart says why it is missing; AOS-CX ifIndex

### Added
- When an interface has no Flows chart although a FlowDirector is in the inventory, a line under its charts says why: no exporter of
  the device is known to the FlowDirector, the device gave no ifIndex and the exporter names no interface that way (with the names
  it does give, or "it sends ifIndex numbers only"), or there are no flows on that ifIndex in the range.
- The ifIndex of a port is also read from an AOS-CX interface's status or configuration (`ifindex`), when the switch reports it.

## [v397] - 2026-12-21 — The interface's Flows chart for ports whose exporter names them in full

### Fixed
- The Flows chart of an interface (v396) showed nothing for a port such as `Hu1/0/21`: the exporter names it `HundredGigE1/0/21`.
  The names are now compared with the type written either way (Te/TenGigabitEthernet, Hu/HundredGigE, …), as the rest of the page does.
- A port whose device gives its ifIndex (the IOS and other SNMP drivers) is asked for by that ifIndex, with no name needed.
  An interface with no flows in the range is no longer returned as an empty series.

## [v396] - 2026-12-21 — The flows of an interface, among its charts

### Added
- Clicking an interface (Devices ▸ a device ▸ Interfaces) adds a **Flows** chart to its charts, with In and Out, when the inventory
  has a FlowDirector that knows the interface. It is drawn after the others, so they do not wait for it. FlowDirector is asked
  for the ifIndex by the interface's **name**: the device does not give its ifIndex, so the interface is found as the name its exporter
  gives the ifIndex (option templates). An exporter that sends no interface names, or names the port differently from the device, shows
  no chart. The names are kept five minutes. New: `GET /api/nms/flows/interface?device=&interface=&range=`.

### Not verified
- Against a live FlowDirector (a stub is tested), and what the Aruba 8360 exporter calls its ports.

## [v395] - 2026-12-21 — A backup started from the Configs menu shows in the list

### Fixed
- Right-click ▸ **Backup** on the Configs tab stored the version, but the list did not show it until the tab was left and
  opened again: the ConfigDirector that answers the list may not have the version yet (it was stored on one node and spreads to the
  others). The list is now asked again, up to four more times over about 18 seconds, until its newest version is another one, and then
  drawn again. When the backup finds no change it is not asked again.

### Not verified
- Against a live ConfigDirector; the cause (a node that does not have the version yet) is read from how it behaves, not seen.

## [v394] - 2026-12-21 — Backup in the right-click menu of the Configs tab

### Added
- Device ▸ Configs: right-click a version, and the menu has **Backup** between **View** (or **Diff**) and **ConfigDirector**. It has the
  ConfigDirector that holds the device back it up now (the same as Backup in the Topology menu), says in a message what happened
  (a new version stored, no change, or why not), and draws the list again, so a new version shows at once. A read-only account
  cannot start a backup, as before.

### Not verified
- Against a live ConfigDirector. The menu item and the request it sends are the ones the Topology menu already uses.

## [v393] - 2026-12-21 — The Flows, Logs and Configs links open the collector at its configured address

### Fixed
- The chart tiles and rows of a device's Flows and Logs tabs, and the menu on its Configs tab, opened the collector's web page on
  the primary node of its cluster (the first node of its node list that answered), wherever you were. They now open the
  address the collector is configured at (`https://address`, the port of its API) when its web interface answers there, so the
  gateway you are on answers with its own node. A collector that does not serve the page on that address (an older one, or
  "Also on the gateways' addresses" off) is linked to as before, by node. This covers FlowDirector, LogDirector and ConfigDirector;
  it needs the collector to serve its page on the gateways' addresses (FlowDirector v89, LogDirector v84; ConfigDirector not checked).

### Not verified
- On a real cluster. The test answers a page on the configured address and a 404 on another; the gateways were not tried.

## [v392] - 2026-12-21 — ArubaOS-CX: the BFD sessions are read one by one, with no wait for the collection

### Changed
- The `routing` read of an ArubaOS-CX switch lists the BFD sessions of a VRF (cheap) and reads each one, instead of asking for the
  whole collection (`bfd_sessions?depth=3`) first. v390 did this only after the collection had had its 15 seconds; on a switch
  that never answers for the collection (nptxcoreswi03's default VRF) that wait, and a request that failed, were in every
  `routing` read. A VRF with more than 500 sessions is still read as one collection. A session the switch refuses is left out;
  one that gets no answer in 5 seconds ends the read, as any part that is late.

### Not verified
- On a real switch. The tests answer the sessions one by one and leave the collection unanswered; that nptxcoreswi03 answers each
  session as quickly as the 0.5 s v390 spent on all of them is read from the Reads table, not tried.

## [v391] - 2026-12-21 — The Log says where a slow page request spent its time

### Added
- The slow-request line in the Log (`web: slow request GET /api/alerts took 4.2s … steps: …`) now lists, for the requests that
  take 100 ms or more of it: waiting for the web lock, asking the other nodes for a sign-in, checking the sign-in group, and
  running the command itself. Before, `/api/alerts` showed `steps:` empty.
- Alerts: a round of checks that takes a second or more says where it went (reading the state, the rules and saving), saving the
  alerts file when it takes 500 ms or more, and a list that waited 500 ms or more for the alerts lock says what the round was doing.

### Not verified
- That any of this is the cause. On the reporting cluster one node (the one the GUI is used from) answers `/api/alerts`, `/api/config` and
  the relays to the other nodes in 3 to 9 s in bursts, with the host at 8 % CPU. These lines are to show which part waits.

## [v390] - 2026-12-21 — An Aruba switch that does not answer for one part no longer holds up the whole routing read

### Fixed
- ArubaOS-CX: the `routing` read of a switch whose default VRF never answered the BFD sessions request (`bfd_sessions?depth=3`) waited
  for it until the poll ran out (45 to 60 s), lost the VRFs, route maps and prefix lists behind it, and marked the poll "not every
  read ok" every 5 minutes. A part that is one request (BFD sessions, static routes, route maps, prefix lists) now has 15 seconds; the
  BFD sessions of a VRF that gets no answer in that time are read one by one (the list, then each session with 5 seconds), and
  the parts after it are read. The BGP and OSPF routers keep the poll's own limit.

### Not verified
- On a real switch. The stub in the tests hangs the collection and answers the sessions one by one; whether `nptxcoreswi03`
  answers a list at depth 1 and a single session is not known. If it does not, the part is marked late (as before) after 15 s
  plus the time the listing takes, and the Reads table shows which request it was.

## [v389] - 2026-12-21 — The device page shows which request makes a slow read slow

### Added
- Device ▸ Polling ▸ Reads: a read that took 3 seconds or more is followed by the requests it sent to the device, the slowest
  first (up to 6 paths): how many, how long all together and the slowest one, how much came back, and how many failed or were
  cut off by the poll's time limit. For an Aruba AOS-CX switch whose `routing` read takes 45 s this names the VRF and protocol
  that takes the time. The lines of a read go when it runs again fast; a read that did not run in a poll keeps its lines.
  Every driver that talks REST is covered (the timing is in the request code); drivers that run commands over SSH show the
  read's time only.

### Not verified
- On a real switch. The request timing is tested against a local server; what the AOS-CX routing read spends its 45 s on is not known yet.

## [v388] - 2026-12-21 — Alert counts hold still when a node is slow to answer

### Fixed
- Monitor ▸ Alerts and the Dashboard ask every node for its alerts and left out any node that did not answer within 4 seconds,
  so the counts jumped (12, 24, 12). A silent node's last answer is now kept for 2 minutes; the Log still names the node.

### Not verified
- On the reporting cluster. Why a node answers late or not at all is not known.

### Changed
- `TestSessionHoldsOnEveryNode` no longer fails at random on the timing of a session push (test only).

## [v387] - 2026-12-20 — Alerts: a device alert is one row, not one per node

### Fixed
- Alerts: a device on several gateways is polled by a node of each, and each node opened its own alert for what it found (a Meraki
  access point offline showed twice). The copies of one device alert are now one row; its tooltip names the nodes. Acknowledge,
  silence and resolve on it go to every node that holds a copy. Alerts of a node itself (its polls late, a node down) stay one to
  a node. Where the copies differ, the row is acknowledged only when all are, silenced only when all are (until the earliest
  ends), and opened at the earliest time.

### Verified
- The Alerts page drawn in Chromium with two nodes' alerts: the duplicates are one row; one Acknowledge sent a request to each
  node. The release checks of CLAUDE.md.

### Not verified
- Not run against a real cluster.

## [v386] - 2026-12-20 — Subnets: no family selector, no Refresh

### Changed
- Monitor ▸ Subnets: the IPv4/IPv6 selector and the Refresh button are gone. The filter does the same (`!.` leaves out IPv4,
  `!:` leaves out IPv6); the page reads again by itself every minute.

### Fixed
- Monitor ▸ Subnets: a start of an address in the filter (`10.129`) found nothing, because it was taken for a whole address. Only a
  whole address or prefix (`10.129.4.7`, `10.129.0.0/16`) looks for the subnets that hold it; anything else is plain text, so
  `10.129` lists every subnet that has it.

### Verified
- The page drawn in Chromium with made-up rows (`10.255`, `192.168.5`, `192.168.5.20`, `!.`); the release checks of CLAUDE.md.

### Not verified
- Not run against a real cluster.

## [v385] - 2026-12-20 — Subnets: equal columns

### Changed
- Monitor ▸ Subnets: the three columns (Subnet, Devices, Gateways) are of equal width, across the card; the dialog of a subnet
  likewise. A long gateway list is cut with "…" and shown whole when pointed at.

### Verified
- The page drawn in Chromium with made-up rows; the release checks of CLAUDE.md.

### Not verified
- Not run against a real cluster.

## [v384] - 2026-12-20 — Subnets: the dialog

### Fixed
- The dialog of a subnet: the CSV button no longer falls off the filter bar (it sits beside Close), and devices sort with numbers as
  numbers (dev2 before dev10).

### Verified
- The page and the dialog drawn in Chromium with made-up rows; the release checks of CLAUDE.md.

### Not verified
- Not run against a real cluster.

## [v383] - 2026-12-20 — Subnets: spacing

### Changed
- Monitor ▸ Subnets sits below Anycast in the menu.

### Fixed
- Monitor ▸ Subnets: the columns were spread over the whole width of the card, far apart. They now sit side by side, next to
  their text, in the table and in the dialog of a subnet.

### Verified
- The release checks of CLAUDE.md; `node --check`.

### Not verified
- Not looked at in a browser.

## [v382] - 2026-12-20 — Subnets: a subnet opens its devices

### Changed
- Monitor ▸ Subnets: the Where column is gone (with thousands of devices in a subnet it made the table unmanageably wide). A row
  opens the subnet: its devices, interfaces, addresses and gateways, in a list with a filter, pages and a CSV download of its own. A device there opens its Interfaces tab with that interface open.

### Verified
- The release checks of CLAUDE.md; `node --check`.

### Not verified
- Not run in a browser.

## [v381] - 2026-12-20 — Monitor ▸ Subnets

### Added
- **Monitor ▸ Subnets**: every subnet an interface of any device is in, one row each: the subnet, how many devices, the gateways of
  those devices, and which device and interface (the first three; the rest open from "+ N more"). Filter (prefix, device, interface, gateway; and, or,
  not), pages and a CSV download. An address in the filter (10.20.1.7) finds the subnets that hold it, the narrowest first; a prefix
  finds those that overlap it; **IPv4 and IPv6** narrows to one family. Loopback and link-local addresses are left out.
- `nms_fleet` (MCP) and `GET /api/nms/fleet?what=subnets` give the same rows.

### Verified
- Go tests for the rows (state per interface, bare and link-local addresses skipped, the subnet of each address) and the gateway names; the release checks of CLAUDE.md; `node --check`.

### Not verified
- Not run in a browser.

## [v379] - 2026-12-19 — Flows and Logs charts leave out the minute still being filled

### Fixed
- The traffic, packets and messages charts of a device's Flows and Logs tabs fell to the floor at the right edge: the last
  bucket is still being filled, and was drawn as if it were complete. It is left out while it is open, as FlowDirector's own
  charts do.

### Verified
- The release checks of CLAUDE.md; `node --check`.

### Not verified
- Not run in a browser against a real FlowDirector or LogDirector.

## [v378] - 2026-12-19 — Flows and Logs tabs drew nothing

### Fixed
- The Flows and Logs tabs of a device stayed empty whenever a FlowDirector or LogDirector had data for the device: the page
  stopped with "err is not defined" (a leftover name in `collectorView`, in since v367 or earlier). The collectors answered
  with 200; the page failed while drawing the answer.

### Verified
- All page scripts checked together for undefined names (eslint no-undef): none left besides browser globals.
- The release checks of CLAUDE.md.

### Not verified
- Not run in a browser against a real FlowDirector or LogDirector.

## [v377] - 2026-12-19 — BGP neighbor shutdown on FortiOS

### Fixed
- FortiOS: Shutdown / No shutdown of a BGP neighbor answered HTTP 404 for an IPv6 neighbor (fdf5:168:4::4 on v7.6.3). The
  neighbor is now looked up in the FortiGate's own `router/bgp/neighbor` list and addressed by the key it lists, with the
  colons escaped (`%3A`). A neighbor that is not listed there (held by a neighbor range or group) is refused with a clear text.

### Verified
- Go tests for the lookup and the escaping; the release checks of CLAUDE.md.
- Real device so far: IOS-XE (shutdown and no shutdown, from the user's log).

### Not verified
- FortiOS, AOS-CX, EOS, NX-OS, Junos and FRR neighbor changes were not run on a real device. The FortiOS setting
  (`set shutdown enable|disable`) and the AOS-CX `shutdown` attribute are in the vendors' documentation.

## [v376] - 2026-12-19 — No status text between the cards of the Monitor tabs

### Changed
- The lines of status and explanation under the cards of the Monitor tabs are gone: "Read every 5 minutes, last N ago", "Not read: …"
  (Routing), the routing table and L2 read errors, "Nothing in: …", the click-an-interface / port / service tips, the notes under
  Neighbors, Probes, Inventory, Wireless and Backups. What a device could not be read for (a protocol it does not answer, the
  routing table, the MAC/ARP/VLAN tables) is written to the log, once each time it changes ("nms: switch1: BFD not read: …").
  The flow-totals lines under the Flow cards stay: they are data.

### Not verified
- Not run in a browser; only `node --check` and the unit test of the log lines.

## [v375] - 2026-12-19 — IOS-XE: No shutdown of a BGP neighbor

### Fixed
- **No shutdown did nothing on IOS-XE.** The neighbor list of an IOS-XE switch never says a neighbor is switched off, so the
  change found the neighbor "already up" and sent nothing (the shutdown itself worked since v374). On IOS-XE the change is now
  always sent, and the neighbor list also reads the configuration (`native/router/bgp`, default VRF) and marks the neighbors that
  carry `shutdown` as switched off: the row says "off: …" and the alerts skip it. A configuration that cannot be read leaves the
  list as it was.

### Not verified
- The switch's answer to the DELETE of `neighbor/shutdown` (the way a shutdown is taken off) has not been seen; one that holds no
  `shutdown` answers 404, which is treated as done. The `shutdown` leaf of a neighbor in the configuration is assumed to be listed
  under `neighbor` with the key `shutdown`, as the PATCH writes it.

## [v374] - 2026-12-19 — A BGP shutdown that leaves the session up is reported

### Fixed
- A neighbor shut down from the page that was still established on the device was shown as "off: shutdown". Now, three seconds
  after a shutdown has been sent, the device's neighbors are read again; a neighbor that is still established is a warning event
  of the device ("the request was accepted, but the session with A is still established 3 seconds later") and no "shut down"
  event is kept. (v373 already shows the device's own state once its neighbors are read again.)

- IOS-XE: the BGP neighbor request was answered HTTP 400 "malformed-message" by a Catalyst, so no shutdown was ever written (the
  troubleshooting bundle showed the answer). The body is now named `Cisco-IOS-XE-bgp:neighbor` (the node belongs to the BGP
  model, not to `native`) and the path says `Cisco-IOS-XE-bgp:bgp=AS`. The `[null]` / `{}` forms of `shutdown` are still tried in
  turn.
- A failed neighbor change is called "BGP neighbor A shutdown failed", not "port A …".

### Not verified
- The corrected IOS-XE request has not been seen to work on a switch: the `shutdown` value form (`[null]` or `{}`) and the
  model-qualified names are from the YANG model and the error, not from a success.

## [v373] - 2026-12-19 — A BGP neighbor changed from the page shows the device's own state once it is read again

### Fixed
- After Shutdown / No shutdown of a BGP neighbor the row showed the asked-for state ("off: shutdown") for up to three minutes on
  a platform that does not report a neighbor as switched off (IOS-XE), over the device's own, newer reading (state, BFD,
  prefixes). The asked-for state now stands only until the device's neighbors have been read after the request; then the row is
  what the device said.

### Not verified
- Not run in a browser or against a device.

## [v372] - 2026-12-19 — BGP neighbor shutdown on Junos

### Added
- **Junos: right-click a BGP neighbor ▸ Shutdown / No shutdown** deactivates or activates the neighbor's statement
  (`deactivate|activate [routing-instances I] protocols bgp group G neighbor A`), through the Junos change path (candidate
  diff, commit check, commit confirmed for three minutes, then confirmed). The group and routing instance are read from the
  committed configuration; a neighbor that appears in two groups is refused.
- A neighbor that is deactivated in the configuration has no session and is not in the device's own list. The Junos driver now
  also reads `protocols bgp` and the routing instances' (one more RPC a poll) and lists the inactive neighbors it finds as
  switched off ("inactive"), so they are not alerted as failures and can be brought back from the page. If that read fails the
  list is what it was.

### Not verified
- Not run on a Junos device. The shape of the configuration reply (every element a list of objects, the `inactive` attribute on
  the element) follows what this driver already reads of other RPCs; a release that writes it differently would show no inactive
  neighbors and the change would say the configuration holds no such statement. A change is refused while the candidate
  configuration holds uncommitted changes (the Junos change path's own check). Neighbors configured with `disable` and not
  deactivated are not listed as switched off.

## [v371] - 2026-12-19 — Shutdown and No shutdown of a BGP neighbor from the Monitor pages

### Added
- **Right-click a BGP neighbor ▸ Shutdown / No shutdown** on the Routing tab (a read/write account only). Offered for Aruba AOS-CX,
  Arista EOS, Cisco IOS-XE and NX-OS, FortiGate, and Linux hosts running FRR. Like the port changes it answers at once, shows the
  new state on the page right away (dimmed, until the device is polled; the page reads the device again every four seconds, three
  minutes at most), and keeps an event with the account that asked; a failure is a warning event of the device. The neighbor is
  found in what the device itself lists (address and VRF) before anything is sent, and one that already is as asked is left alone.
  - EOS: `router bgp AS` (`vrf V`) `neighbor A shutdown`, through the confirmed session (three-minute timer).
  - NX-OS: `router bgp AS` (`vrf V`) `neighbor A` `shutdown`, behind a checkpoint that is rolled back on failure.
  - AOS-CX: PATCH of `shutdown` on the neighbor of the VRF's one BGP router.
  - FortiGate: PUT of `shutdown` enable or disable on `router/bgp/neighbor/ADDRESS`.
  - IOS-XE: RESTCONF `native/router/bgp=AS/neighbor=ADDRESS/shutdown` (PATCH `[null]`, then `{}` if the switch calls the first
    malformed; DELETE to bring it up), default VRF only.
  - Linux (FRR): `vtysh -c 'router bgp AS [vrf V]' -c 'neighbor A shutdown'`, as root; kept in FRR's running configuration only.
- NX-OS neighbors that the switch lists as "Shut (Admin)" are now marked switched off, so they are not alerted as failures.
- Neighbors that the platform's driver does not mark switched off (IOS-XE) cannot be told from the list, so the menu offers both
  Shutdown and No shutdown on every BGP row.

### Not offered
- Junos: a deactivated neighbor leaves the device's own list, so it could not be brought back from here. PAN-OS: the peer sits
  under a virtual router and a peer group, and the change needs a commit.

### Verified
- Unit tests of the common part (neighbor found by address and VRF, IPv6 spellings, OSPF rows and unknown neighbors refused,
  already-as-asked, send failure, a state the device does not list yet) and of the lines each platform gets. A read-only account
  is refused.

### Not verified
- Not run against any device or in a browser. Every platform's request is new code: EOS and NX-OS lines are the documented
  commands; the AOS-CX and FortiGate attribute names (`shutdown`) and the IOS-XE model path and value form are from the
  vendors' documentation and may not match a given release. The "Shut (Admin)" NX-OS state word is as documented, not seen.
  Try it on one spare neighbor first; the event of the device says what the device answered.

## [v370] - 2026-12-19 — Port and device changes no longer keep the dialog waiting

### Changed
- Shutdown, No shutdown, Description (set or remove), Clear counters, VLAN and Reboot answer at once and run in the background: the dialog closes, the page
  reads the ports again after five seconds. A switch that takes a minute to answer (IOS-XE over RESTCONF reads its whole
  interface list several times for one change) no longer keeps the dialog on screen.
- What was asked for shows on the page at once (the new description, or admin down / up), dimmed for a description until the
  device is polled; the page reads the device again every four seconds until the poll agrees, for three minutes at most. The
  dialogs show the asked-for state meanwhile, so the same change is not tried twice.
- A change that worked is kept as an event of the device as before. One that failed is kept as a warning event of the device
  ("port X shutdown failed: …"), since nobody is waiting for the answer. The Reboot dialog closes when you confirm, like the others (no second dialog saying it was asked); a request the daemon cannot send shows nothing either. A refusal (the daemon's own management port, an
  unsupported platform) shows the same way.
- Clear counters, VLAN and Reboot do the same: the request answers at once and the work runs in the background; a failure is a warning event of the device.

### Verified
- Release checks pass. TestSessionHoldsOnEveryNode (cgo off) failed once under load and passed alone ×15 and on rerun of the package, as noted in v368.

### Not verified
- Not run in a browser or against a real switch; the slowness itself is not reproduced here, so this hides the wait and does
  not make the switch faster.

## [v369] - 2026-12-19 — Clear counters and VLAN from the Monitor pages

### Added
- **Right-click an interface ▸ Clear counters…** zeroes its counters on the device (a read/write account only; Arista EOS,
  Cisco IOS-XE, Junos and Palo Alto). The charts show no rate for that one interval (a counter that went back already gave
  none). Kept as an event with the account that asked.
- **Right-click an interface ▸ VLAN…** puts an access port in another VLAN (a read/write account only; Aruba AOS-CX, Arista
  EOS and Cisco NX-OS). Only an access port is changed: a trunk, a routed port or a port that is no switchport is refused with
  nothing sent, and so is a VLAN the device does not have. The port is read again afterwards and, if it does not hold the new
  VLAN, the old one is set again. Kept as an event with the account that asked.
- **Right-click a device ▸ Reboot…** is also offered for Linux and Windows hosts (SSH/WinRM): `reboot` as root, or
  `Restart-Computer -Force`. These are the only lines let past the platform's deny list; any longer script that restarts is
  still held back.

### Verified
- Unit tests for both, and for AOS-CX the whole VLAN change against a stub of its REST API (read, VLAN check, PATCH in the
  form the port holds its VLAN, read back, put back, refusal of trunk and routed ports). A read-only account is refused.

### Not verified
- Not run against a real device. The VLAN change is new code for each platform: the AOS-CX request follows the Aruba pyaoscx
  and Ansible sources and the shapes the driver already reads; the EOS and NX-OS answers (`show interfaces PORT switchport`,
  `show interface PORT switchport`) are as the platforms document them and are tested only with answers written from that.
  Try it first on a spare access port. No IOS-XE or Junos port VLAN change: those are not offered.
- The Linux and Windows restart is tested with fake SSH/PowerShell runners, not a real host. The page itself (menu entry, dialog) was not run in a browser for these two; the dialogs are built like the ones of v368,
  which were.

## [v368] - 2026-12-19 — Shutdown, Description and Reboot from the Monitor pages

### Added
- **Right-click an interface on a device's Interfaces tab ▸ Shutdown or No shutdown** (a read/write account only). It works on
  Aruba AOS-CX, Arista EOS, Cisco IOS-XE and NX-OS, Junos, FortiGate, F5 BIG-IP, and Linux and Windows hosts, through the
  driver's own change (checkpoint, read back, the old state put back if it did not take). The port that holds the address indir
  reaches the device on is refused (the drivers' own check of it is off by default). Shutdown asks first; No shutdown does not.
- **Right-click an interface ▸ Description…** sets its description, or removes it when the box is emptied (a read/write
  account only; AOS-CX, EOS, IOS-XE, NX-OS, Junos, FortiGate, BIG-IP and Linux hosts), through the same driver change.
- **Right-click a device in the Devices list ▸ Reboot…** (a read/write account only): AOS-CX, EOS, IOS-XE, NX-OS, FortiGate,
  BIG-IP and Palo Alto. The device's name is typed to confirm. The configuration is not saved first, so what the device has not
  saved is lost.
- Both are done by the node that polls the device, with the device's own login, and keep an event on the device's Events tab
  with the account that asked. A read-only account cannot ask for either.

### Verified
- All release checks pass (race tests, cross-compiles, cgo off, node --check). `TestSessionHoldsOnEveryNode` failed once in
  the cgo-off run while the machine was busy and passed on a rerun of the whole suite and in 15 repeats alone.
- Unit tests: the restart request built for each platform is the one the restart matchers accept; shutdown and description
  go to the driver and keep an event; the management port is refused; unsupported platforms and actions are refused; a
  read-only account is refused.
- Live: the real daemon with PAM login and Chromium (dark and light) against a fake FortiGate. A read/write account saw
  Description, Shutdown or No shutdown on an interface and Reboot on a device; a read-only account saw none of them. A
  description set and removed, a port shut down and brought up, and a restart each reached the FortiGate as the expected
  request (PUT cmdb/system/interface, POST monitor/system/os/reboot); the port with the device's own address was refused
  and nothing was sent; the Interfaces tab showed the new state a few seconds later.

### Not verified
- Not run against a real device: no shutdown, description or restart was sent to any switch, router or firewall, and only
  the FortiGate driver was exercised live (through a fake). The other drivers' changes were already in the product (used by
  the MCP tools); the restart request for each platform is checked against its matcher, not against a device.

## [v367] - 2026-12-17 — IOS-XE transceivers that are off

### Fixed
- **Ports that are down alerted "Transceiver light out of range" on IOS-XE routers over SNMP.** Their transceivers are named
  "subslot 0/0 transceiver 4", which was not matched to the interface there (0/0/4), so the rule that leaves a down port alone
  never applied.
- A transceiver with its laser off (Rx and Tx at -40 dBm, no bias current) is no longer judged against its limits. A port
  that transmits and receives nothing still alerts.

### Verified
- gofmt, build, vet, race tests, vet and tests with cgo off, five cross-compiles.
- Tests with the sensor names and readings from the report.

### Not verified
- On the router itself; the state of its port 0/0/4 was not seen.

## [v366] - 2026-12-17 — AOS-CX transceiver light

### Fixed
- **AOS-CX on firmware 10.10 showed wrong light and raised false "Transceiver light out of range" alerts.** indir asked for
  the live readings only from 10.11, though 10.10 has them, and read the fallback's milliwatts as dBm (0 mW became "0.0 dBm",
  under a low alarm of "0.12"). The live readings are now read from 10.10, and the fallback (10.09 and earlier) converts
  milliwatts.
- A lane a module does not have (lanes 3 and 4 of a 2-lane 100G BiDi, which the switch lists with zeros) is no longer shown.
- The command-line help said BGP's BFD is always on.

### Verified
- gofmt, build, vet, race tests, vet and tests with cgo off, five cross-compiles.
- A real 8360's answers (10.10.1090) for two 100G BiDi ports: two lanes each, every reading in range, the same by both reads.

### Not verified
- On the switches themselves, running this version.
- The fallback with a single-lane transceiver on real 10.09 hardware.

## [v365] - 2026-12-17 — OSPF BFD by protocol

### Changed
- **Configure ▸ Anycast ▸ OSPF has a BFD list too: IPv4 (OSPFv2), IPv6 (OSPFv3), Both or None.** BFD was always on; Both is
  the default, so nothing changes until you pick. New `--ospf-bfd` takes the same words. A config with a choice other than
  Both is refused by older versions: set Both before going back.

### Fixed
- `--bgp` and `--ospf` commands that put a setting back to its default (`--bfd both`, `--ospf-bfd both`, a `-` value)
  saved it but printed the old value.

### Verified
- gofmt, build, vet, race tests, vet and tests with cgo off, five cross-compiles, `node --check`.
- Chromium on a live daemon with real PAM and FRR 8.4.4: each choice left just those BFD lines in FRR's running
  configuration.

### Not verified
- With an OSPF neighbor: no BFD session was seen.

## [v364] - 2026-12-17 — BFD by address family

### Changed
- **The BFD list on Configure ▸ Anycast ▸ BGP is IPv4, IPv6, Both or None** (was Yes or No): it picks which neighbors, by
  their address, get BFD. `--bfd` takes the same words; `yes` and `no` still work. A node set to No stays None, one set to
  Yes stays Both. New setting `bfd_family`, written only for IPv4 or IPv6: an older version refuses a config that has it, so
  set Both or None before going back. OSPF's BFD is as before.

### Verified
- gofmt, build, vet, race tests, vet and tests with cgo off, five cross-compiles, `node --check`.
- Chromium on a live daemon with real PAM and FRR 8.4.4, started on a config that had BFD set to No: the list showed None,
  and each choice put BFD sessions in `bfdd` for just those neighbors.

### Not verified
- A BFD session coming up with a peer router.

## [v363] - 2026-12-17 — Page warnings and errors go to the log, not between cards

### Changed
- **No page draws a warning or an error between its cards.** They are written to the node's log (Monitor ▸ Log) as
  `web <page> page (<user>): …`, warnings as warnings, the same message once in ten minutes. This covers failed loads and
  actions, form checks made on the page itself, unreachable nodes, collector errors, cluster conflicts and sync failures,
  the missing Go toolchain and the expired certificate. **A button that fails now shows nothing on the page.**
- Errors in a dialog, inside a card or beside a control, and the pop-up notices on the device pages, are as before.

### Added
- `POST /api/log/note`, which the pages use (signed in, CSRF token; read-only accounts may; at most 60 lines a minute).

### Verified
- gofmt, build, vet, race tests, vet and tests with cgo off, five cross-compiles, `node --check`.
- Tests of the new call: refused without a session or the token, one clean line in the log, repeats and floods held back.
- Chromium on a live daemon with real PAM: all 32 pages as they are and with every API call failing; nothing drawn
  between cards, and the failures in the log.

### Not verified
- With a real cluster (conflicts, unreachable nodes) or real collectors failing.

## [v362] - 2026-12-17 — Alerts list ports in numerical order

### Fixed
- **A device's alerts put Ethernet1/10 before Ethernet1/2.** Under each device on the Alerts page they are now in order of
  open before closed, severity, alert, then message with numbers read as numbers (before: newest first, ties as written).
  A device's Alerts tab stays newest first, with alerts raised together in the same numerical order.

### Verified
- gofmt, build, vet, race tests, vet and tests with cgo off, five cross-compiles, `node --check`.
- Chromium on a live daemon with real PAM and the alerts answer faked: the order on the Alerts page.

### Not verified
- The device's Alerts tab in the browser.

## [v361] - 2026-12-16 — The device filter asks for the polling node by name

### Changed
- **A plain word in the device filter no longer looks at Polling Node**: the node's host name (`lphxindir01`) matched
  words meant for the devices, such as `phx*dir`. **`pollingnode=NAME`** filters by it, with `*`, `!` and OR as other words.

### Verified
- gofmt, build, vet, race tests, vet and tests with cgo off, five cross-compiles, `node --check`.
- Chromium on a live daemon with real PAM and 368 devices, one of them polled: plain words, `pollingnode=` whole, in part, with `*` and
  negated, in Table and Cards.

### Not verified
- With devices spread over two polling nodes.

## [v360] - 2026-12-16 — `*` works in the filter boxes

### Fixed
- **A `*` in a filter box was looked for as written**, so `phx*dir` found nothing. It now stands for any characters short
  of a space, in every list filter (devices, events, alerts, tables, the map, the pickers). The log search, which the
  collector does, is as before.

### Verified
- gofmt, build, vet, race tests, vet and tests with cgo off, five cross-compiles, `node --check`.
  `TestSessionHoldsOnEveryNode` failed once with cgo off, then passed in three full runs and twenty of its own.
- The matching function against a table of cases; Chromium, light and dark, on a live daemon with real PAM: the device
  filter with and without `*`.

### Not verified
- Each of the other filter boxes by hand: they call the same function.

## [v359] - 2026-12-16 — The configuration comparison stays; ConfigDirector in its menu; collector links by IP address

### Fixed
- **Device ▸ Configs lost the comparison (or the configuration) you had open** at the 30-second refresh, and one that took
  longer than that never appeared. The refresh now leaves that tab as it is (it is read again when you open it again). The
  result is also scrolled into view.
- **Links to FlowDirector and LogDirector used the node's host name**, which need not resolve. They now use an IP address:
  the address the collector has here if it serves the web pages, else a node's (from `list_nodes`, then from the gateway
  members of `get_topology`). indir finds out which by a TLS handshake on the web port; nothing is sent.

### Added
- **ConfigDirector** in the right-click menu of a Configs row opens that device there. Opening the device needs
  ConfigDirector v63; an older one opens its file browser.

### Verified
- gofmt, build, vet, race tests, vet and tests with cgo off, five cross-compiles, `node --check`.
- Chromium, light and dark, with the API's answers faked: the comparison survives refreshes, a slow one arrives, the menu
  opens `https://…/#backups/<device>`. Real PAM: member signs in; wrong password, a user outside the group and root are refused.
- Tests of the address choice, and of the probe against a TLS and a plain listener.

### Not verified
- Against your FlowDirector, LogDirector and ConfigDirector: the address indir picks is one that answers indir's server,
  which need not be what your browser can reach.

## [v358] - 2026-12-16 — Cisco over SNMP: transceiver voltage and bias are charted, empty lanes dropped

### Fixed
- An SFP in a QSFP adapter on a Catalyst 9500 publishes its own Tx and Rx power and four lanes of each at -40 dBm. The
  lanes filled the eight lines of the optical power chart, which cut off the real Tx and Rx. Lanes with no light are now
  left out when the port has a reading of its own for that direction.
- Transceiver supply voltage and bias current from Cisco entity sensors kept the sensor's long name and were not charted.
  They are now "<port> voltage" and "<port> Tx bias" (in mA; before, rounded to a thousandth of an ampere).
- A transceiver reading that matches no interface was shown nowhere on the device's page. The Health tab now lists it.

### Verified
New test from a Catalyst 9500-32C's SNMP walk, failing on v357. A daemon polling a fake switch built from that walk, in
Chromium light and dark: all eight charts for Hu1/0/1 and the unmatched reading on the Health tab. PAM login check.
`gofmt -l .` clean, `go vet ./...` and tests (`-race`, and again with `CGO_ENABLED=0`), the five cross-compiles.

### Not verified
On the real switch. The walk had no scale or precision columns, so the fake switch used the usual ones; the values then
agreed with the switch's `show interfaces transceiver` to within rounding.

## [v357] - 2026-12-16 — Aruba AOS-CX: next hops are read in short batches

### Fixed
- When the next hops of one VRF ran out of time, a VRF read after it marked the table complete, so the rest were not
  fetched until the next six-hourly read.
- A next hop being read when the time ran out was kept as "none", and not asked for again while the route was the same.

### Changed
- One read of the routes now gives the next hops 20 seconds for all VRFs together (it was 100 seconds for each). What is
  left is fetched with the following medium polls, so for a while after a restart some routes show no next hop.
- A route whose age alone differs from the last read keeps showing its next hops and is re-read after the routes that are
  new or changed, oldest first.

### Verified
New tests, both failing on v356. `gofmt -l .` clean, `go vet ./...` and tests (`-race`, and again with `CGO_ENABLED=0`),
the five cross-compiles.

### Not verified
On a real switch. That the next hops are what made its routes read take 100 s is an inference from the time matching the
old limit; reading the route table itself was not timed, and this does not shorten it.

## [v356] - 2026-12-16 — Aruba AOS-CX: the routing read asks only for the neighbors

### Fixed
- On an AOS-CX switch the OSPF read could run past its time limit, and took the rest of the routing read with it. It
  asked for the OSPF routers at `depth=4`, which has the switch expand the routes and link-state advertisements under
  them. The routers are now read at `depth=2`, and only the links down to the neighbors are followed. BGP is read the
  same way (routers, then their neighbors).
- A routing part that gets no answer in time now costs only that part. The others are kept, the neighbors last known of
  the late protocol stay (none is reported as gone), and the poll still says the routing read failed.
- An AOS-CX neighbor's interface is shown as `1/1/1`, not `1%2F1%2F1`.

### Changed
- The routing answer kept for an AOS-CX switch now holds what is under a BGP or OSPF router only as far as its
  neighbors: the OSPF routes and advertisements (and anything else below) are links, not contents.

### Verified
From a real switch: `ospf_routers` answers in 0.9 s at `depth=2`, 68 s at `depth=3`, and `depth=4` did not come back.
New tests, the OSPF one failing on v355. `gofmt -l .` clean, `go vet ./...` and tests (`-race`, and again with
`CGO_ENABLED=0`), the five cross-compiles.

### Not verified
On a real switch: the reads of the areas, interfaces and neighbors have only been answered by the test stub, so neither
their shape nor their time is known. The `depth=4` BGP read was not timed. OSPFv3 is assumed to link its areas,
interfaces and neighbors as OSPF does.

## [v355] - 2026-12-16 — Aruba AOS-CX: transceiver light, bias current and voltage

### Fixed
- AOS-CX ports had no transceiver charts. The readings are in an interface's `pm_monitor`, which REST v10.11 and later
  give; indir reads with v10.09, where only `pm_info` (the module's identity) comes back. The optics are now read with the
  newest version the switch offers (or `api_version`, if that is v10.11 or later): the whole interface collection, and port
  by port if that gives none. Everything else is read as before. The light is given in milliwatts and is shown in dBm.

### Added
- On AOS-CX, Tx bias current (per lane) and supply voltage, with their own charts under the interface. They are checked
  against the module's limits, like the light and temperature, by the alert **Transceiver light out of range**. A port with
  all the charts shows them in two rows.

### Verified
The field names, units and versions are from a real switch's answers (a 100G-BiDi, REST v10.09, v10.11 and v10.13). New
tests with those values, which failed before the fix. `gofmt -l .` clean, `go vet ./...` and tests (`-race`, and again
with `CGO_ENABLED=0`), the five cross-compiles, `node --check`. A daemon polling a fake switch showed the charts in
Chromium, light and dark; real PAM sign-in (a member gets in; a wrong password, a non-member and root are refused).

### Not verified
This build against a real switch. The read of the whole collection with `attributes=name,pm_monitor` was only answered by
the fake one (the port-by-port read is the form the real switch answered, there without the readings' version). A
single-lane SFP's `pm_monitor`, and a split port's, have not been seen. A four-lane port now keeps 14 readings per poll.

## [v354] - 2026-12-16 — Transceiver sensors of a router no longer share names, or repeat "critical → ok"

### Fixed
- A device polled over SNMP that numbers a slot's transceivers ("subslot 0/0 transceiver 1 Tx Power Sensor", as IOS-XE routers
  do) had the number cut off, so every port of the slot was "subslot 0/0 Tx power". The sensors are now
  "subslot 0/0 transceiver 1 Tx power". Their charts and alerts start again under the new names.
- With two sensors of one name, one of them bad, "critical → ok" was recorded at every poll. Sensors that share a name now
  count as one, in the worst of their states.

### Verified
New tests for both (each failed before the fix). `gofmt -l .` clean, `go vet ./...` and tests (`-race`, and again with
`CGO_ENABLED=0`), the five cross-compiles.

### Not verified
On a real router: the sensor names are those Cisco devices are reported to use. The new names match no interface name, so
their light is not charted with the interface, and the alert does not skip a port that is down (neither did the old names).

## [v353] - 2026-12-16 — Fewer false events: address order, and a BIG-IP's HA state "ok"

### Fixed
- An interface whose addresses came back in another order was reported as changed. The addresses are now compared (and shown)
  in one order.
- A BIG-IP could report "HA state: ok → active". The driver took any `status` in the failover answer as the state; it now takes
  only active, standby, offline and forced offline. A change from or to the "ok" already kept in a snapshot is not an event.

Events recorded before this release stay in the list until they age out.

### Verified
New tests for both (each failed before the fix). `gofmt -l .` clean, `go vet ./...` and tests (`-race`, and again with
`CGO_ENABLED=0`), the five cross-compiles, `node --check`.

### Not verified
On a real BIG-IP: where its answer says "ok" was not seen; the test uses a made-up answer.

## [v352] - 2026-12-16 — Operate ▸ History: a right-click menu instead of the row of buttons

### Changed
- The eight buttons above the History list are gone. Right-click a version: View, Diff vs live, Diff vs previous, Compare ticked
  (when two are ticked), Download, Restore, Snapshot now, Upload. Right-click elsewhere in the list: Compare ticked, Snapshot now,
  Upload. The help page says so.

### Verified
`gofmt -l .` clean, `go vet ./...` and `go test -race -count=1 ./...`, both again with `CGO_ENABLED=0` (vet and tests), the five
cross-compiles, `node --check`. One real daemon in headless Chromium, dark and light: the menu on a version, the header, an empty
filter result and the oldest version; View, both Diffs, Compare ticked, Download, Snapshot now, Upload (a changed file applied
and was recorded), Restore (accepted by the server); the menu from the keyboard; the filter box keeps the browser's own menu.

### Not verified
That Restore of a different configuration changes it (the restored versions equalled the live one). Touch screens. A multi-node
cluster. The PAM refusals were not repeated (no sign-in code changed).

## [v351] - 2026-12-16 — Operate ▸ History has a filter and pages

### Changed
- Operate ▸ History has the same filter box, page buttons and page size (50 by default) as the other long lists. The filter looks
  at the time, who, what changed and the note. Ticked versions stay ticked across pages and filters, so two far apart can
  still be compared. A highlighted version that the filter or a page change hides is no longer highlighted, so View, Diff, Restore
  and Download never act on a version that is not on the screen.

### Verified
`gofmt -l .` clean, `go build`, `go vet ./...`, `go test -race -count=1 ./...`, the five cross-compiles, `CGO_ENABLED=0 go vet`,
`node --check` on the scripts, `CGO_ENABLED=0 go test ./...`. One real daemon with over 130 versions in headless Chromium, dark and light: paging, page size,
filter, no match, ticks across pages, Compare ticked, Snapshot now. Real PAM: a group member signs in; a wrong password and a
user outside the group are refused with the same message.

### Not verified
The root refusal in the PAM check (the attempt was throttled after the two failures before it). Restore,
Download, Upload, View and the two Diff buttons were not clicked. A multi-node cluster.

## [v350] - 2026-12-16 — Real FortiGate CPU, and transceiver light from CISCO-ENTITY-SENSOR-MIB

### Fixed
- **FortiGate CPU read about 40 points low.** `Resources()` (`source/device/fortios.go`) took the CPU from `monitor/system/resource/usage`, which on `nptxinetutm01` (FG100F, FortiOS 7.4.11) said 56-64% while the FortiGate's own GUI and Observium (SNMP) said 96%. The device's raw per-core counters (`monitor/system/performance/status`) showed every core 2-5% idle (user 75, system 21), so the GUI and Observium were right. The CPU is now 100 minus the overall idle of `performance/status` (or the cores' average when no overall figure is given); `resource/usage` is still the answer on a release that has no `performance/status`, which then shows under `details.unavailable`. Memory and disk still come from `resource/usage`. `CPU.Level()`, which the graphs and alert rules use, builds on this figure, so a FortiGate's numbers and alerts will rise to the real load.
- **Transceiver light missing on Cisco IOS and IOS-XE devices read over SNMP.** The poller read only ENTITY-SENSOR-MIB (`1.3.6.1.2.1.99`), which these switches leave empty; they keep their sensors, the transceivers' light among them, in CISCO-ENTITY-SENSOR-MIB `entSensorValueTable` (`1.3.6.1.4.1.9.9.91.1.1.1.1`, same type, scale, precision and status numbers). `entitySensors` (`snmpnms.go`) now falls back to that table when the standard one answers nothing, and the v349 naming and threshold code applies to what it finds. AOS-CX and RESTCONF IOS-XE were not affected: they read the switch's own API.

### Verified
- Read-only, against live devices (not through this code): `nptxinetutm01`'s `performance/status` (per-core idle 2-5%) and `resource/usage` (56-64%) side by side with the FortiGate's GUI, which shows 96%; and on `nptxoobswi108` (WS-C2960XR, platform ios, SNMP) a walk of `1.3.6.1.2.1.99.1.1.1.1` (empty) and of `1.3.6.1.4.1.9.9.91.1.1.1.1.1` and `.4` (five sensors: type 8, 4, 5, 14, 14, with values 377, 328, 58, -22, -20: an SFP's temperature, voltage, current, Tx and Rx power).
- New tests: `TestFortiOSCPUFromPerformanceStatus` (overall idle, cores' average, no `performance/status`) and `TestSNMPCiscoEntitySensorOptics` (an agent that has only the Cisco table: Rx, Tx and temperature come out as optic sensors).

### Not verified
- **The Go checks were not run for this release.** The session had no Go toolchain and no network, so `gofmt -l .`, `go build`, `go vet ./...`, `go test -race -count=1 ./...`, `CGO_ENABLED=0 go vet` and `go test`, and the cross-compiles for linux/amd64, arm64, arm, 386 and riscv64 were not run, and neither were the two new tests. Run them before deploying.
- Not polled through indir on a real FortiGate or switch yet: the live reads above were made with the netdir tools, not with this build. Whether the 2960S units answer CISCO-ENTITY-SENSOR-MIB the same way as the 2960XR was not checked, nor a transceiver in alarm.
- Why `resource/usage` runs so far below the real load is not known.

## [v349] - 2026-12-16 — Transceiver light for devices read over SNMP

### Fixed
- A device polled over SNMP (platform ios: IOS-XE, IOS, NX-OS and Arista by SNMP, any vendor with the entity sensor MIB) had no optical power chart, because its transceiver sensors are named in the device's own words ("TenGigabitEthernet1/1/1 Receive Power Sensor", "Ethernet1/49 Lane 2 Transceiver Transmit Power Sensor") and the interface charts looked for "<port> Rx power". They are now named like those of the other drivers: "<port> Rx power", "<port> Tx power", "<port> temperature" and a lane where there is one. A transceiver's module temperature and bias current, named for its interface, are its own sensors and no longer the chassis'.
- The chart finds the port whatever its spelling: "Te1/1/1" and "TenGigabitEthernet1/1/1", "Gi", "Fo", "Hu", "Eth" and the like are one port. The same goes for the alert's rule that a port that is down is not reported.
- The state of an SNMP transceiver comes from the thresholds the device holds for it (CISCO-ENTITY-SENSOR-MIB: past a critical or major one: critical, past a minor one: warning), and no longer only from the sensor's own status.
- **Transceiver light out of range** no longer opens for a sensor whose status is "unavailable" (nothing to say), only for critical, warning or failed.

### Verified
- Tests for the naming of the sensors, the classification, and the spellings of an interface.

### Not verified
- **Not run on a real IOS-XE switch over SNMP.** The names are those IOS-XE and NX-OS are known to use; a device that words them differently is left unchanged (no chart for it). The threshold table is Cisco's; other vendors keep the sensor's status.

## [v348] - 2026-12-16 — Optical power moves to the interface charts

### Changed
- The **Optics** table and the "Receive power, the weakest" chart are gone from the Health tab. A transceiver's light is now charted with its interface: click an interface on the Interfaces tab and its charts (traffic, link use, errors, discards) gain **Optical power** (Rx and Tx in dBm over the time range, a line for each lane of a multi-lane transceiver) and **Transceiver temperature**, when the port's transceiver reports them. The readings, the history behind the charts and the alert **Transceiver light out of range** are as they were.

### Verified
- `node --check`; the Go checks are unchanged by this release.

### Not verified
- Not seen in a browser. A transceiver whose sensor name does not start with its port's name (Juniper over SNMP names it by the interface label) has no chart.

## [v347] - 2026-12-16 — Transceiver light on IOS-XE, and AOS-CX found by the words in its keys

### Added
- **Cisco IOS-XE**: the Optics table is read from `Cisco-IOS-XE-transceiver-oper` over RESTCONF: Rx and Tx power, the temperature and the limits the transceiver reports, for each present transceiver, one set per channel for a transceiver with lanes. Written against the real answer of a C9300L-48UXG-4X on 17.18.4.

### Fixed
- IOS-XE gave nothing in Optics because a transceiver's light is not in the environment sensors, and a sensor whose name says "power" was taken for a power supply. A sensor in dBm, or named for a transceiver, an SFP, a QSFP or an optic, is now an optic whatever else its name says.
- AOS-CX showed only temperatures, and 0 °C for empty cages. The light is now found by the words in the keys of the module's `pm_info` (`rx`/`tx` with `power`, `temperature`, with `low`/`high` and `alarm`/`warn` for the limits; a list or one key for each lane), not by two exact names. If a port has a module but no light reading is found, **one line goes to the log (Monitor ▸ Log)** with the key names of that module (and the values of the ones about light and temperature, not its serial number), so the names can be taught if they are still not found.
- A reading of -40 dBm or below (the floor of what a transceiver measures: no light, or no monitoring) is no reading; a temperature of 0 with no light is an empty cage. Limits that span nothing (equal or crossed, as IOS-XE gives -40.04 for all four) are ignored, so they raise nothing.
- A transceiver's temperature is named for the transceiver, not for its first lane.

### Verified
- IOS-XE: a test with the shape of the real answer (a copper SFP with no light, one with light and limits, a QSFP with two channels, an empty cage). The two RESTCONF reads of that switch were made with GET only.

### Not verified
- AOS-CX is still unseen: the key-word read may still not find the light on your switch; the log line will say what the module calls it.

## [v346] - 2026-12-16 — Transceiver light from EOS, NX-OS, AOS-CX and Junos

### Added
- **Optics** (Health tab): the light of the transceivers, Rx and Tx power in dBm and the module temperature, with a state from the limits the transceiver itself reports (past an alarm limit: critical; past a warning limit: warning), now read from the devices' own APIs, not only from SNMP:
  - **Arista EOS**: `show interfaces transceiver` and, for the limits, `show interfaces transceiver dom thresholds`.
  - **Cisco NX-OS**: `show interface transceiver details`.
  - **Aruba AOS-CX**: the `pm_info` of each interface.
  - **Juniper (REST)**: `get-interface-optics-diagnostics-information`, with the lane values of a multi-lane transceiver and the alarm flags.
  The Optics table and the chart of the weakest receivers were there already (for SNMP: Cisco and Arista entity sensors, Juniper DOM); these drivers now fill them. A transceiver with lanes gives one set per lane ("Ethernet1 lane 2 Rx power"). A read that fails or that the device does not know leaves the rest of the health as it was.
- **Transceiver light out of range** (a warning; Configure ▸ Alerts ▸ Rules, group Devices; on; opens after 5 minutes by default): a transceiver reading past a limit of the transceiver itself. A port that is down or switched off is not reported (it has no light), so the alert closes when the link drops; the link-down rules cover that. A transceiver that gives no limits never raises it. Optic readings are no longer reported by **Power supply, fan or sensor failed** (the Juniper SNMP ones were).

### Verified
- Tests for each driver against a stand-in answer, for the number parsing and the limits, and for the alert readings.

### Not verified
- **None of the four reads has been run on a real switch.** They are written to the documented output of each platform (names of the fields and the commands), and tolerate a missing field, a value as text or with its unit, and a list of lanes. If a release words an answer differently the table stays empty for it, and the Details of the device (the raw answers) show what it said: tell me and I fix the names.
- The AOS-CX limit names (`rx_power_low_alarm`, `rx_power_low_warning` and the like) are the least certain; without them the state is "ok" and the light is still shown.

## [v345] - 2026-12-16 — A node that did not answer goes in the log, not on the page

### Changed
- The yellow "Not every node answered (…)" banners on Configure ▸ Devices, the device charts and the figures page are gone. The same fact is now a line in the node's log (Monitor ▸ Log): "nms: node <address> did not answer (<reason>): what it polled is missing from …", once for each node and reason, and again every 10 minutes while it goes on (the pages ask every few seconds). The charts still leave out the stretches that node polled.
- The search page and the network map still show their short note in their own bar.

### Verified
- `node --check` on every script; Go tests.

### Not verified
- Not seen in a running cluster.

## [v344] - 2026-12-15 — Each device rule counts its own readings

### Fixed
- v343 counted a device's polls, but several parts of a device are read less often than it is polled (the routing sessions, the resources behind fans, power supplies, temperatures, disk, CPU and memory, the interfaces, the services, the members of a cloud organization, the port checks). A poll that carried an older reading along counted it again. Every rule about a device now counts its own reading once, by the time that reading was taken (the SLA probes, the device answering and answering only in part are read on every poll). So "3 in a row" is three readings that came back bad one after another, and "2 good" is two that came back good.
- The rules that take no reading from a device (the node, the cluster, the gateways, the host) still count each look the alert engine takes, every 15 seconds.

### Verified
- Tests: a session read at one time and carried along by a later poll reports the time of its own reading; the SLA probe and the device itself report the poll's.

### Not verified
- Not run against a live device.

## [v343] - 2026-12-15 — Alert rules count polls, not looks

### Fixed
- A device rule set to "checks in a row" or "checks of the last N" (Device not answering and every other rule about a device that opens that way) counted every look the alert engine takes, every 15 seconds, not every poll. A device polled once a minute that failed one poll was seen as bad four times before the next poll, so "3 in a row" opened after 45 seconds, from one failed poll, and the same for "M of N" and for how many good checks close an alert. A poll is now counted once, however many times the engine sees it, for every rule about a device. "Minutes" modes were already in wall time. Rules of the node and the cluster (no poll behind them) count each look as before.

### Verified
- Tests: three polls each seen four times open a "3 in a row" rule only on the third and close it on the second good poll; a device's readings carry the time of its poll.

### Not verified
- Not run against a live device: with the default of 2 minutes down the rule was never affected, only the "in a row" and "M of N" modes.

## [v342] - 2026-12-15 — Middle-click on the busiest interfaces

### Added
- Dashboard ▸ **Busiest interfaces**: a middle click on an item opens its device, on the Interfaces tab with that interface open, in a new browser tab. A link of the form `#devices/<device>/<tab>/<interface>` now opens a device on that tab and interface (`#devices/<device>` works as before).

### Verified
- `node --check` on every script.

### Not verified
- Not clicked in a browser: the new-tab path reuses the one the Devices list has used since an earlier release.

## [v341] - 2026-12-16 — One alert when a whole gateway is down

### Added
- **Gateway down or cut off** (critical; Configure ▸ Alerts ▸ Rules, group Gateways). It opens, after 1 minute by default, when no node answers for a gateway that has devices: every node of its site is down or has left the site, so the devices behind it are not polled from here. From the other nodes a gateway that is down and one that is only cut off from the network look the same, so the alert says "down or cut off"; a gateway that is only cut off keeps polling its own devices and its nodes alert for them as usual, if they can reach the mail server or webhook. It is one alert, raised by one node (the first that answers), and its mail, webhook message and log line name the gateway and its nodes and list every device that is unreachable from here because of it, with its address. A device that is on another gateway that works is not listed. It resolves, with the same list, when a node of the site is back.
- An alert can now carry lines about what it is about (`detail`): they are in the mail (a list, plain text and HTML), in the webhook (`detail`, and appended to `text`), in the alert's tooltip on the Alerts page and in what the header filter searches. The lists are cut at 200 names with a count of the rest.

### Changed
- While a gateway is down, the **Cluster node not answering** alerts for the nodes that explain it (every gateway such a node is on is down) are not raised, so one outage is one message instead of one per node and then one per device. A node that is also on a gateway that works still alerts for itself.
- A node that sees none of the other nodes of a cluster of three or more is more likely cut off itself than the whole rest of the cluster down: it raises no gateway alerts for the others (the "node not answering" alerts still come, one by one).
- A node not yet heard from since this one started is taken to be up, so a restart of one node does not raise it. A gateway with devices but no node at all on its subnet is reported as down too ("no node is configured for its site"); switch the rule off for a gateway you keep for later.

### Verified
- Tests for the outage logic (a gateway with all nodes down, devices that have another gateway, disabled devices, a node not heard from yet, a node of two gateways, a gateway with no node, the list cut) and for the detail lines in the alert, the webhook and the mail.
- On two real nodes of a scratch cluster, one of them serving a gateway with three devices: stopping it gave one "Gateway down" alert on the other node after about a minute, with the three devices listed in the webhook message and no "node not answering" alert; starting it again resolved the alert.

### Not verified
- Mail: the text and HTML are tested as built, but no mail server was used.
- A gateway with several nodes where only some are lost, a cluster of three or more (so the rule for a node that is itself cut off is by reading only), and the Alerts page in a browser with the new tooltip.

## [v340] - 2026-12-16 — SNMP walk in the Devices menu

### Added
- Right-click a device of the platform SNMP (any vendor) on the Devices page, under Whois: **SNMP walk**. It opens a box with an OID (numbers separated by dots, starting at 1.3.6.1.2.1.1) and reads the variables under it, 500 at most, with a note when there are more. The read is done with the device's own login (v2c community or v3 user) by the node that polls the device, so it works from wherever you are signed in. The same limits as the SNMP platform's other readings apply: SNMP users, communities and the configuration-copy MIBs are not read, and values are redacted as elsewhere. Names of MIB objects are not looked up; numbers only. Copy puts the output on the clipboard.
- New read-only route `GET /api/nms/snmpwalk?name=&oid=`.

### Verified
- In a real browser against a scratch daemon and a scratch snmpd: the entry shows for an SNMP device and not for a ping device; the system group, the interface names, a refused OID (the SNMP user MIBs) and a name instead of numbers each gave the right output or message.

### Not verified
- SNMP v3 devices, and a walk on a device that another node of the cluster polls (the query goes by the same route the Services list uses, but only one node was run).

## [v339] - 2026-12-16 — The port follows the platform

### Fixed
- Changing a device's platform (to SNMP, say) left the old port in the box, in Configure ▸ Devices and in the Edit device dialog of the Devices page. The port now follows the platform (SNMP 161, Linux 22, WinRM 5986 and so on) while it is empty or still the default of the platform before, or the 443 an empty cell shows; a port you typed stays. The Add device dialog and the topology dialog already behaved this way, and the Edit dialog now does too.

### Verified
- In a real browser against a scratch daemon: the Configure ▸ Devices table (ping to Linux 22, to SNMP 161, a typed 1161 kept across a platform change, WinRM 5986) and the Edit device dialog (ping, Linux 22, SNMP 161, typed port kept).

## [v338] - 2026-12-15 — Alert rules for interface errors and use, temperature, restarts and late polling

### Added
- **Interface errors**: errors a second on an interface (in and out together), a warning at 10 for 15 minutes. One alert per interface.
- **Interface busy**: the link used 90% or more, in either direction, for 15 minutes. Needs the link speed (the same one the Interfaces tab uses for its percentages). One alert per interface. Quiet interfaces are not reported at all, so the number of devices and ports does not grow the engine's work.
- **Device temperature high**: a temperature sensor of the device over 75 °C for 10 minutes. Readings in Fahrenheit are converted; a sensor that reads 0, a negative number or over 200 is taken as not there.
- **Device restarted**: an information alert while the device's reported uptime is under 15 minutes. The uptime is read when a device comes back from being down, so a restart that made it unreachable shows at once; a restart quicker than one poll is seen when the uptime is next read.
- **Polling running late** (a rule of the node, under Host): the polls on this node start more than 2 minutes after they were due, for 10 minutes. It means the node has more devices than it keeps up with.
- All five are on by default and are set on Configure ▸ Alerts ▸ Rules (Devices and Host groups).

### Changed
- A value rule can now be one that wants a minimum (alerts when the reading is under the threshold); until now only the certificate rule did, with its own check.
- The poller works out each interface's rates when it polls (the same calculation the Interfaces tab uses) and keeps the latest for the rules.

### Verified
- Tests for each reading (errors, use, Fahrenheit and missing sensors, a recent and an old uptime, late polling, a quiet interface left out), for the direction of the rules and for the rates; vet, race tests, cross-builds, syntax check of the page scripts.

### Not verified
- Against real devices: the interface counters, sensors and uptime of the test devices were not made to cross the thresholds, so the rules are tested on readings built in the tests, not on a live poll.
- In a browser (the new rows are in the table that is already drawn).

## [v337] - 2026-12-15 — Alerts settings say they are shared

### Fixed
- Configure ▸ Alerts did not say that its settings are shared by the cluster. The Rules, Email and Webhooks tabs now carry the "shared" mark and, on a cluster, a line saying that every node uses them and that each node mails or posts the alerts it raised (so every node must reach the mail server).

### Verified
- Syntax check of the page script, help and page tests.

### Not verified
- In a browser on a cluster (the mark only shows when the cluster is on).

## [v336] - 2026-12-15 — Alert rules missing from the Alerts page, and two missing rules

### Fixed
- Configure ▸ Alerts ▸ Rules listed only the gateway, certificate, backup and host rules. The rules for devices (device not answering, routing session down such as BGP, BFD session down, power supply, fan or sensor failed, port not answering, SLA probe failing, service not running, named interface down, device CPU and memory, Meraki) and for the cluster (node not answering) were running with their defaults but could not be changed. They now have a Devices and a Cluster group, where severity, threshold, count and clearing can be set and each rule switched off.
- A device that answered only in part (the header says Partly: some reads fail, others answer) raised no alert. New rule **Device answering only in part** (warning, 3 checks in a row), on by default.
- A full disk on a device had no rule. New rule **Device disk nearly full** (warning, 90% for 10 minutes, one alert per file system; read-only images such as /snap/… and kernel file systems are left out), on by default.
- The help for Configure ▸ Alerts lists the groups and the new rules.
- A rule whose group the page does not know is now shown under its own name instead of being left out; a test checks that every rule of the catalog has a group on the page.

### Verified
- A test per new reading (partial device, disk, read-only image left out) and a test that every rule has a group on the page; syntax check of the page scripts, vet, race tests, cross-builds.

### Not verified
- In a browser (the change adds two groups to a table the page already draws).

## [v335] - 2026-12-15 — Neighbors in port order

### Fixed
- The Neighbors tab listed the ports as text (1/1/1, 1/1/10, 1/1/11 … 1/1/2). They are now in port order (1/1/2 before 1/1/10), then by neighbor name; the download follows the same order.

### Verified
- The comparison in node with the ports from the report; syntax check of the page script, vet, race tests, cross-builds.

### Not verified
- In a browser against a device with LLDP neighbors (the test devices have none).
- The MAC address table, ARP list and VLAN list keep the order the device gave them (click a heading to sort).

## [v334] - 2026-12-15 — Alert triangle beside a gateway in the Topology list

### Added
- A gateway in the sidebar's Topology list gets the red warning triangle (the one on Monitor ▸ Alerts) while one of its devices has an alert that is open, not acknowledged and not silenced. A device on more than one gateway marks each of them. It goes when the alert is acknowledged, silenced or closed.

### Verified
- Browser, with two gateways and a TCP-port device that was not answering on one: its alert came up and only that gateway showed the triangle, the other had none.

### Not verified
- The triangle going away after Acknowledge or Silence (it uses the same test as the Monitor ▸ Alerts mark).
- Alerts of the gateway itself or its nodes: only device alerts mark a gateway.

## [v333] - 2026-12-15 — Pasting a device makes a copy for that gateway

### Changed
- Topology: right-click a device ▸ **Copy**, then a gateway ▸ **Paste** (or **Copy ▸ All devices** and **Paste devices**) now makes an independent copy of each device on the gateway pasted into, and only that gateway polls it. Before, the same device was added to the second gateway's list and polled from both.
- The copy is named like the original with **-2** (or the next free number) and has its settings and login. It has no **Poll from** node, since that node is at the gateway it came from. It starts a history of its own.
- To poll one device from two gateways, use **Add ▸ Device ▸ Devices from inventory** on the second gateway, as before.

### Verified
- Browser, with two gateways: copy a device on one, paste on the other. The first gateway's list is unchanged, the second holds `dev02-2`, and the inventory has both devices.

### Not verified
- That the copy is then polled by a node of the pasted-into gateway only (the code that does this is unchanged: a device on one gateway is polled there).
- Pasting several devices at once, and a device with a pinned node.

## [v332] - 2026-12-14 — Longer time ranges and long history

### Added
- **90 Days**, **6 Months**, **1 Year** and **Custom Dates** on device pages, Events and Device logs.
- Each node keeps hourly averages of every device's samples (`series/<device>/<day>.hour.gz`), which the long ranges read.
- Setting **Keep History** (`nms_history_days`, Configure ▸ Devices ▸ Checks): how long the hourly averages are kept, 400 days by default. **Keep** is unchanged: how long every poll is kept (30 days by default).
- The series, events, flows and logs APIs take `range=180d` and `365d`, or `from=` and `to=`; the MCP tools take `180d` and `365d`.

### Changed
- The row of time range buttons is a dropdown list.
- A range longer than 31 days, or starting before what **Keep** holds, is drawn from hourly averages, so short peaks are flattened in it. The Polling tab's "95% within" is then over hourly averages.
- Chart axes spanning more than 45 days are labelled with dates and years; fewer labels on dated axes, so they no longer overlap.
- The hourly tidy runs beside the polling, not in its loop.

### Verified
- Go tests of the summaries (averages, counter rates, ports, poll counts, what is removed when), race detector, vet, cross-builds.
- Browser, against a year of generated history: the dropdown, each long range, custom dates (kept across a page refresh), Latency and Polling charts, the Events page.

### Not verified
- Interface traffic charts over a long range in the browser (the rates are covered by a Go test only).
- Flows and Logs over long ranges against a real FlowDirector or LogDirector, and the links into their pages with dates.
- A cluster of more than one node.

## [v331] - 2026-12-14 — Late polls say why, and the longest overdue goes first

### Fixed

- A poll that started late because the device's own previous poll ran past the interval was reported as "its node had no
  free poll slot". It now says "its previous poll was still running".
- With more devices due than a node can poll at once (64), the waiting ones were taken in name order, so names late in the
  alphabet could wait again and again. The longest overdue now goes first.

### Verified

- Go tests for both reasons and for the order with a single poll slot.

### Not verified

- A node with more than 64 devices due, and the new note in a browser.

## [v330] - 2026-12-14 — Dates read year first

### Changed

- Dates in the web GUI are written **2026/12/09**, and with a time **2026/12/09 1:55:45 PM** (the time as before), in lists,
  tables, device pages, billing, logs and tooltips. Chart axes that showed "Dec 9" show **12/09**.
- An MCP key's or source's **Expires (UTC)** is shown that way too, and accepts `2026/12/31` as well as `2026-12-31`.
- Unchanged: CSV downloads and file names (2026-12-09), the browser's own date boxes, and dates inside log and message text
  written by the server.

### Fixed

- A TCP ports device (v329) wrote no **Port closed** event when the last open port closed, only that the device was not
  answering. Each port now gets its event.

### Verified

- Go tests, including the port events.
- `node --check`, and a real daemon in a browser: the pages opened without script errors.

### Not verified

- Every individual page that shows a date: several need data this setup does not have.

## [v329] - 2026-12-14 — TCP ports check

### Added

- Platform **TCP ports (no ping)**: the listed ports of an address are connected to on every poll; nothing is pinged and no
  login is needed. All accept: answering. Some: partly answering. None: not answering. Ports are given in the Add and Edit
  dialogs, in the Port column of Configure ▸ Devices, on the device's TCP tab, or as `tcp_ports` over MCP.
- Port history and the **Port not answering** alert work as on the TCP tab. For this platform both are kept while every port is
  closed, so such a device raises **Device not answering** and one port alert for each closed port.

### Fixed

- A poll that took under a millisecond showed "NaN s" beside Last poll on the device page.

### Verified

- Go tests for status (all, some, none open), kept port history, port alerts and validation.
- A real daemon polling local listeners: the three states, the alerts, the device page, adding from Devices, editing ports in
  Configure ▸ Devices and on the Topology page.

### Not verified

- Ports on another host, including ones a firewall silently drops (shown as timeout).
- A cluster of more than one node, and adding a TCP ports device over MCP.

## [v328] - 2026-12-14 — Filter and pages on Monitor ▸ Alerts

### Added
- **Monitor ▸ Alerts**: a filter, page buttons and a page size in the title bar of the list. The filter takes single alerts (device, title, message, node, state, **!word**); the pages count devices, 50 to start with. **Acknowledge all**, **Silence all** and **Mark all resolved** on a device act on the alerts shown.

### Verified
- `gofmt`, `go vet` and `go test -race`, vet and test with cgo off, cross-builds for amd64, arm64, arm, 386 and riscv64, and `node --check` on all scripts.
- A live daemon with real PAM, in Chromium, with a stand-in alerts answer of 189 alerts on 70 devices: paging, page size, the filter with and without **!word** and with the Critical chip, typing kept across a refresh with new data, leaving the page and coming back, and widths of 1600, 1100 and 800.

### Not verified
- Alerts raised by real devices, a clustered node, and browsers other than Chromium.

## [v327] - 2026-12-14 — Pause or resume several devices from Devices

### Added
- **Devices**, cards and table: **Ctrl**-click (**⌘** on a Mac) devices or **Shift**-click for a range, then right-click one of them ▸ **Pause N devices** or **Resume N devices**. A plain click still opens the device. The selection clears once Pause or Resume is applied (paused cards move to the end of the list). Read-only accounts have no selection.
- `POST /api/nms/inventory` `{"op":"change","names":[...],"set":{"disabled":true}}`: several devices in one save and one history entry. Only `disabled` can be set this way, and an unknown name changes nothing.

### Verified
- `gofmt`, `go vet` and `go test -race`, vet and test with cgo off, cross-builds for amd64, arm64, arm, 386 and riscv64, and `node --check` on all scripts.
- A live daemon with real PAM and 60 devices, in Chromium, cards and table, dark and light: Ctrl-click, Shift-click, Esc, pause and resume of several, the selection across a page refresh, right-click outside it, the filter, and a plain click. A read-only account got no Pause and its POST was refused.

### Not verified
- The ⌘-click path on a Mac, browsers other than Chromium, and a multi-node cluster. No real device was polled.

## [v326] - 2026-12-14 — Pause or resume several devices at once

### Added
- **Configure ▸ Devices**: click a row, then **Ctrl**-click (**⌘** on a Mac) others or **Shift**-click for a range. Right-click one of them ▸ **Pause N devices** or **Resume N devices**. It is saved once. A selection can run across pages; typing in the filter clears it.

### Verified
- `gofmt`, `go vet` and `go test -race`, vet and test with cgo off, cross-builds for amd64, arm64, arm, 386 and riscv64, and `node --check` on the changed scripts.
- A live daemon with real PAM and 60 devices, in Chromium (dark and light): Ctrl-click and Shift-click, a mixed selection, pause and resume of several, a selection across two pages, Ctrl-click on a drop-down and a tag, right-click outside the selection, Esc, and clearing on filter.

### Not verified
- The ⌘-click path on a Mac, and browsers other than Chromium.

## [v325] - 2026-12-14 — Saving Configure ▸ Devices keeps what the table does not show

### Fixed
- Any save from **Configure ▸ Devices** erased the notes, TCP port checks, link rates and interface tags of every device. Each row now keeps its whole saved device and only the columns are changed.
- The same save turned certificate checking off on a device that was checked against the system's authorities (no pinned certificate): the Certificate column showed it as **skip check** and saved that. It now shows **check**.
- Renaming a device there dropped its pinned certificate.
- Ping, DNS, HTTP and tools devices were outlined as incomplete for having no login, which they do not need.

Settings already lost or changed are not restored by this release. Operate ▸ History has the earlier versions of the configuration.

### Verified
- `gofmt`, `go vet` and `go test -race`, vet and test with cgo off, cross-builds for amd64, arm64, arm, 386 and riscv64, and `node --check` on all scripts.
- A live daemon with real PAM, in Chromium: the losses reproduced on v324, and on v325 the same steps kept every field. Also: skip check and back to check, options set and cleared, a device that needs a login and has none still outlined, and pause, rename, reload and resume in dark and light.

### Not verified
- No real device was polled, so the pinned certificate was checked in the saved configuration, not against a device presenting it.

## [v324] - 2026-12-14 — Pause and Resume in Configure ▸ Devices

### Added
- Right-click a row in **Configure ▸ Devices** ▸ **Pause** (**Resume** on a paused one). A paused row is dimmed. It is the same setting as Pause on the Devices page and on the Topology map.

### Fixed
- Renaming a paused device in that table resumed it. The paused state now stays with the row.

### Verified
- `gofmt`, `go vet` and `go test -race`, vet and test with cgo off, cross-builds for amd64, arm64, arm, 386 and riscv64, and `node --check` on all scripts.
- A live daemon with real PAM, in Chromium (dark and light): pause a row, rename it (still paused), reload, resume it. A member of the group gets in; a wrong password and a user outside the group are refused with the same message; a root attempt after those was throttled.

### Not verified
- No real device was polled: the test devices were ping entries, checked through the saved configuration.

## [v323] - 2026-12-13 — v322 did not build from an overlaid checkout

### Fixed
- `source/internal/nms/mapgear.go`, removed in v321, stayed behind where a release was unpacked over an older checkout, and the build failed with "redeclared" errors. It is back as an empty file, which overwrites the old one.

### Verified
- v323 unpacked over a copy of the repository at tag v322: `gofmt`, `go vet` and `go test -race`, vet and test with cgo off, and cross-builds for amd64, arm64, arm, 386 and riscv64.

## [v322] - 2026-12-13 — Hide any box from the maps

### Added
- On **Layer 2** and **Layer 3**, right-click a box ▸ **Hide from map**. It works on every box, including neighbors and subnets that have no tags. Whatever hung only on it goes too.
- Right-click the drawing or any box ▸ **Show hidden** brings one back, or all.
- The list is saved with the configuration (`settings.map_hidden`), so all users and nodes see the same map. Read-only users cannot change it. `nomap` works as before.

### Verified
- `gofmt`, `go vet` and `go test -race`, vet and test with cgo off, cross-builds for amd64, arm64, arm, 386 and riscv64, and `node --check` on all scripts.
- A live daemon with real PAM, in Chromium (dark and light): hide a box, save the settings page, hide another, show them again. A member of the group gets in; a wrong password, a user outside the group and root are refused with the same message.

### Not verified
- Not run against real devices or a cluster of several nodes. In a cluster, every node must run this version before a box is hidden.

## [v321] - 2026-12-13 — The maps show everything again

### Changed
- **Layer 2** and **Layer 3** draw every linked device and neighbor again, as before v318: servers, virtual machines, phones and neighbors that announce only a MAC address included.
- The `nomap` tag still leaves a device off, with its lines. A box that this leaves with no line goes too, and so does a subnet it leaves with one box.
- A neighbor that is not a device of the inventory has no tags, so `nomap` cannot take it off.

### Verified
- `gofmt`, `go vet` and `go test -race`, vet and test with cgo off, cross-builds for amd64, arm64, arm, 386 and riscv64, and `node --check` on all scripts.
- A live daemon with real PAM: a member of the group gets in; a wrong password, a user outside the group and root are refused with the same message.

### Not verified
- Not run against real devices or a cluster of several nodes. In a cluster, the node that draws the map must run this version.

## [v320] - 2026-12-13 — FortiAP access points

### Added
- A **Fortinet FortiAP** platform: an access point that a FortiGate manages is a device of its own, read through the FortiGate's REST API with its token. No login is made to the access point. On the FortiGate's **Inventory** tab, right-click a FortiAP and choose **Create device** (one still named by its serial number is named after its location).
- It shows the facts, the wired ports, the radios with their traffic, the neighbor on its wired port, CPU, memory, temperature (where the model has a sensor), its wireless stations and its entry and profile on the controller. It is down when the FortiGate loses it.
- **Layer 2** draws it, matched to the switch port by its MAC address, so two access points that announce the same name stay apart.
- The FortiGate's **Inventory** tab shows each FortiAP's location and profile.
- A raw change on a FortiAP device writes only that access point's own entry on the controller (PUT), also with the guards switched off.

### Not added
- The FortiGate reports no traffic counters for an access point's wired port, only for its radios.
- An access point's own reading of its stations is not searched or counted a second time, and raises no wireless events: the FortiGate's does that.

### Verified
- `gofmt`, `go vet` and `go test -race`, vet and test with cgo off, cross-builds for amd64, arm64, arm, 386 and riscv64, and `node --check` on all scripts.
- Tests against a stand-in FortiGate with access points in a second VDOM, and a map in which the switch names only the model.
- A live daemon against a stand-in FortiGate, in Chromium (dark and light): Create device from the Inventory tab, then the new device's tabs, with no script errors.
- A live daemon with real PAM: a member of the group gets in; a wrong password, a user outside the group and root are refused with the same message.

### Not verified
- Not run against a real FortiGate by this build. The field names are those a FortiOS 7.6.3 FortiGate answered with for four FortiAPs (U421EV and U431F).

## [v319] - 2026-12-12 — The `nomap` tag

### Added
- A device tagged `nomap` is not drawn on **Layer 2** or **Layer 3**, and neither are its lines. A subnet that this leaves with one device goes too. The tag is read in either case, and on any inventory name of the same device. **Insight** still shows the device.

### Verified
- `gofmt`, `go vet` and `go test -race`, vet and test with cgo off, cross-builds for amd64, arm64, arm, 386 and riscv64, and `node --check` on all scripts.
- A live daemon with real PAM: with the firewall tagged `nomap`, both maps came without it and its lines; a member of the group gets in; a wrong password, a user outside the group and root are refused with the same message.

### Not verified
- Not run against real devices or a cluster of several nodes. In a cluster, the node that draws the map must run this version.

## [v318] - 2026-12-12 — The maps show network gear only

### Changed
- **Layer 2** and **Layer 3** show only firewalls, switches, routers and access points. Servers, virtual machines, phones and neighbors that announce only a MAC address are left off, with their lines.
- A device of the inventory counts by its platform (IOS, IOS-XE, NX-OS, EOS, Junos, AOS-CX, FortiOS, PAN-OS, ACI, Meraki). Anything else counts by what its neighbors hear of it: an access point by its name or LLDP capability, a switch or router by its system description. A routing neighbor that is not polled counts as a router. A subnet stays while two or more of these are in it.
- A Linux host that routes is left off: nothing tells it apart from a server.

### Verified
- `gofmt`, `go vet` and `go test -race`, vet and test with cgo off, cross-builds for amd64, arm64, arm, 386 and riscv64, and `node --check` on all scripts.
- Chromium on a test network wired like the home network's LLDP tables: the internet, the firewall, the switch and four access points, and nothing else.
- A live daemon with real PAM: the Layer 2 map had the firewall and switch and none of the servers; a member of the group gets in; a wrong password, a user outside the group and root are refused with the same message.

### Not verified
- Not run against real devices or a cluster of several nodes. Gear that is not in the inventory and announces no description is left off.
- In a cluster, every node needs this version for access points known only by their LLDP capability.

## [v317] - 2026-12-12 — Large maps can be read

### Changed
- A large **Layer 2** or **Layer 3** map (more than 60 lines) opens as an **overview** of its switches, routers, firewalls and the subnets they share, in rows of at most eight. Every link between them is a line, coloured by use, without text; each box says how many more are on it; pointing at a box leaves its own lines bright.
- A click on a box shows **that one with everything linked to it**, one row a link: switches and firewalls on the left, the rest on the right, with both port names and the traffic (**out / in** from the device in the middle). A click on a neighbor with more behind it moves there, **‹ All** goes back, a click on the middle box opens its page.
- The filter box lights the boxes of the overview that have a match on them. **SVG** and **draw.io** save the view that is shown.
- Smaller maps are drawn as before.

### Verified
- `gofmt`, `go vet` and `go test -race`, vet and test with cgo off, cross-builds for amd64, arm64, arm, 386 and riscv64, and `node --check` on all scripts.
- Chromium, dark and light, on made-up networks of 136 (Layer 2) and 154 (Layer 3) boxes: overview, pointing, one device's view and back, dragging, filter, both exports. The two smaller test networks are drawn without crossings as before.
- A live daemon with real PAM: a member of the group gets in; a wrong password, a user outside the group and root are refused with the same message.

### Not verified
- Not run against real devices or a cluster of several nodes, and not against a real large network.
- The draw.io files were not opened in draw.io or any other diagram program.

## [v316] - 2026-12-12 — The line colour key moves below the map

### Changed
- On **Layer 2**, the key to the line colours is below the map at the right, level with the key to the boxes' states, and no longer in the row of buttons.

### Verified
- `gofmt`, `go vet` and `go test -race`, vet and test with cgo off, cross-builds for amd64, arm64, arm, 386 and riscv64, and `node --check` on all scripts.
- Chromium, dark and light, on made-up traffic: the key on Layer 2, none on Layer 3 and Insight, and it wraps under the other key in a narrow window.
- A live daemon with real PAM: a member of the group gets in; a wrong password, a user outside the group and root are refused with the same message.

### Not verified
- Not run against real devices or a cluster of several nodes.

## [v315] - 2026-12-12 — Layer 2: traffic and use on every line

### Added
- On **Layer 2**, each line with a polled port at an end says its traffic as **down / up** (as drawn) in bits per second, and is coloured by how full the busier direction is: of the port's speed, or of the link rate set for it. Grey under 1%, then blue, cyan, purple, and pink over 70%, with a key above the map. A line that is down or warns keeps its state's colour.
- The line to the internet shows the WAN port's traffic. The tooltip gives each direction and its share, and the draw.io export carries the figures and colours.

### Changed
- **The lines on the maps no longer cross** where one box hangs on another: a switch or firewall box is as wide as what hangs on it, so each line drops straight to its box, and several links between two boxes run side by side. In a mesh (every switch to two cores, say) some lines still have to cross.

### Verified
- `gofmt`, `go vet` and `go test -race`, vet and test with cgo off, cross-builds for amd64, arm64, arm, 386 and riscv64, and `node --check` on all scripts.
- Chromium, dark and light, the web app on made-up traffic. On a test map wired like the home network's LLDP tables: 5 crossings on v314, none now.
- A live daemon with real PAM: the Layer 2 map carried rates worked out from test sample files; a member of the group gets in; a wrong password, a user outside the group and root are refused with the same message.

### Not verified
- Not run against real devices or a cluster of several nodes.
- The rates are from the last two polls, not live. A node on an older version sends none.
- The draw.io files were not opened in draw.io or any other diagram program.

## [v314] - 2026-12-12 — Maps: the draw.io button is spelled draw.io

### Changed
- The map button **DrawIO** is now **draw.io**, in the help too.

### Verified
- `gofmt`, `go vet` and `go test -race`, vet and test with cgo off, cross-builds for amd64, arm64, arm, 386 and riscv64, and `node --check` on all scripts.
- A live daemon with real PAM: a member of the group gets in; a wrong password, a user outside the group and root are refused with the same message.

### Not verified
- The button was not looked at in a browser; only its label changed.
- The draw.io files were not opened in draw.io or any other diagram program.

## [v313] - 2026-12-12 — Maps: DrawIO export

### Added
- **DrawIO** on Layer 2 and Layer 3 saves the map as a draw.io (diagrams.net) file to edit: every device by name with groups opened, lines joined to their boxes, interface names on the lines.

### Changed
- The map buttons are **Fit**, **Reset**, **SVG** and **DrawIO**.

### Verified
- `gofmt`, `go vet` and `go test -race`, vet and test with cgo off, cross-builds for amd64, arm64, arm, 386 and riscv64, and `node --check` on all scripts.
- Chromium, the web app on made-up data: the buttons; both DrawIO files download, parse as XML, have unique ids and every line has both of its boxes.

### Not verified
- The DrawIO files were not opened in draw.io or any other diagram program.
- Not run against real devices.

## [v312] - 2026-12-12 — Maps: every link is its own line

### Changed
- On **Layer 2** and **Layer 3** every link is drawn as its own line with its interface at each end; there are no more "+N" labels. Layer 3 draws each subnet between two devices separately (IPv4 and IPv6 on the same interfaces are one line), each with its own routing state. Every internet connection of a device is a line. Boxes widen to hold their lines.
- On **Layer 2**, everything cabled to a switch, router or firewall, including access points and phones that are not in the inventory, has its own box and line. Above 16 on one box they are grouped. Guests under a host are still grouped.
- Devices linked to nothing are no longer shown on the maps.

### Fixed
- A routing session between two devices' loopback addresses was drawn as an outside neighbor.

### Verified
- `gofmt`, `go vet` and `go test -race` pass, vet and test also with cgo off; cross-builds for amd64, arm64, arm, 386 and riscv64; `node --check` on all scripts.
- Chromium, the web app on made-up data: seven cables and six routed links between a firewall and a switch, access points with their ports, drag and reload, filter, clicks, export, a 71-node network.
- A live daemon with real PAM: a member of the group gets in; a wrong password, a user outside the group and root are refused with the same message.

### Not verified
- Not run against real devices.

## [v311] - 2026-12-12 — Layer 2 and Layer 3 maps on the Topology page

### Added
- **Layer 2** and **Layer 3** tabs beside **Insight** on a gateway's drawing, laid out from what the polls found and refreshed while open. Layer 2 is cabling from LLDP and CDP; Layer 3 is shared subnets and routing sessions.
- **Internet** is at the top, with the devices directly connected to it right below.
- The interface name at both ends of each line, where the polls know it.
- Status colours, grouping of many devices on one box, the device filter, click a box or a line to open it, drag to rearrange (kept per browser), Fit, Reset layout, Export SVG.
- `GET /api/nms/map?gateway=N&layer=2|3`.

### Fixed
- Fleet-wide interface, neighbor, peer, VLAN and route results could include devices that had been removed from the inventory.

### Verified
- `gofmt`, `go vet` and `go test -race` pass, vet and test also with cgo off; cross-builds for amd64, arm64, arm, 386 and riscv64; `node --check` on all scripts.
- Chromium, dark and light, the web app on made-up data: tabs, drag, reset, export, filter, clicks, a 71-node network with two core switches.
- A live daemon: the map is refused without sign-in; a member of the group gets in; a wrong password, a user outside the group and root are refused with the same message; both maps build from test snapshots; a removed device is in neither the maps nor the fleet results.

### Not verified
- Not run against real devices or a cluster of several nodes. The maps were tested on made-up data.
- A node on an older version does not send its devices to the maps.
- An internet connection that has only IPv6 is not recognised.

## [v310] - 2026-12-12 — The health card says what lowers the score

### Fixed
- The health card of the Dashboard and of Devices could read "1 of 283 need attention" beside 89 %: the headline left out devices with open alerts and devices not polled yet, which the score counts. The headline now counts every device that lowers the score.
- The **Not answering** tile on Devices listed the wrong devices: the filter read its words as NOT "answering". The tiles now filter by `is:down`, `is:answering`, `is:partly` and `is:nopoller`.

### Added
- Under the headline, what lowers the score (not answering, no poller, critical alerts, partly answering, other alerts, not polled yet), each a button that lists those devices.
- The help says how the score counts alerts.

### Verified
- `gofmt`, `go vet` and `go test -race` pass, vet and test also with cgo off; cross-builds for amd64, arm64, arm, 386 and riscv64; `node --check` on the changed scripts.
- Chromium, dark and light, the web app on made-up data (283 devices, 1 down, 33 with alerts): both cards, each button, the four tiles, the click on the card.

### Not verified
- Not run against a live daemon; sign-in (PAM) was not checked again, nothing there changed.

## [v309] - 2026-12-12 — Addresses in the Datacenter Manager inventory

### Fixed
- The IP address column of a Proxmox Datacenter Manager's VMs and containers was always empty. It now shows the address written in the guest's configuration: a container's static `ip`/`ip6`, a VM's cloud-init `ipconfig`. Each configuration is read again after 10 minutes.

### Verified
- `gofmt`, `go vet` and `go test -race` pass, vet also with cgo off; cross-builds for amd64, arm64, arm, 386 and riscv64.
- Against a real Datacenter Manager 1.2 (by hand): a container's configuration holds its static address; its resource list holds none.

### Not verified
- indir itself has not read these from a real Datacenter Manager. DHCP addresses and addresses set inside a VM are not shown: Datacenter Manager does not offer them.

## [v308] - 2026-12-12 — Proxmox Backup Server, with its backups as a tree

### Added
- **Proxmox Backup Server** can be added as a device (port 8007). Its driver was there but the GUI's platform list did not offer it.
- Its Inventory is a tree: datastore → namespace → backup group (VM, CT, Host) → snapshot, with time, size, verification, protected/encrypted and owner; expand and collapse, a filter, CSV. Past 10,000 snapshots each group lists its newest ones and those that failed verification. It is read with the facts (6 hours by default).
- Its Health tab: CPU, memory, swap, the root file system and how full each datastore is.
- `nms_device` leaves the snapshots out of an inventory longer than 1,000 rows and says how many.

### Verified
- `gofmt`, `go vet` and `go test -race` pass, vet also with cgo off; cross-builds for amd64, arm64, arm, 386 and riscv64.
- The built daemon polled a mock Backup Server shaped like a 4.2's answers; in Chromium: the tree, expand and collapse, the filter across a refresh, the Health tab. The field names were compared with a real 4.2 server's answers.
- PAM sign-in: a member gets in; a wrong password and a user outside the group are refused (the root attempt met the lockout).

### Not verified
- indir itself has not polled a real Backup Server. Encrypted and protected snapshots and a datastore in maintenance were only tried against mocks.

## [v307] - 2026-12-12 — BFD timers in milliseconds

### Changed
- A Cisco IOS-XE switch's BFD timers were shown as the raw microsecond counts (100,000) with a bar behind them. They now read in milliseconds (100 ms), in the table and in its CSV, with no bar. Cisco's model calls desired-min-tx-int and req-min-rx milliseconds; the values a switch answers are microseconds. Bars on other numeric columns are unchanged.

### Verified
- `dataview.js` in jsdom with sample rows: 100000 and 250000 read "100 ms" and "250 ms", no bar, the same in the CSV. Not seen on a switch or in a full browser.
- `gofmt`, `go vet` and `go test -race` pass, vet and tests also with cgo off; cross-builds for amd64, arm64, arm, 386 and riscv64. PAM sign-in was not re-checked (no server code changed).

## [v306] - 2026-12-12 — Notes save by themselves

### Changed
- The Notes tab has no Save button: the text is saved 0.8 s after the last key and when you leave the box or the tab, with "Saving…" and "Saved" beside the title, as the rest of the app saves.

### Verified
- In a browser (stubbed API): no button; nothing is posted while typing, one post after the pause, and the text is there on return.

## [v305] - 2026-12-12 — Device tabs on one row

### Fixed
- With the Notes tab the device page's tabs no longer fitted on one row at a normal width. They are closer together now (less padding, no wrapping); a window too narrow for all of them scrolls the row sideways.

### Verified
- In a browser at 1400 and 1000 pixels wide (stubbed API): one row at 1400, a scrolling row at 1000.

## [v304] - 2026-12-12 — The + at the right edge

### Fixed
- The + of the devices list sat next to the download button; it is at the right edge of the card now (as the + is not given the space by the header's spacer, it takes it with its own margin).

### Not verified
- In a browser on your screen; style change only.

## [v303] - 2026-12-12 — A + on the devices list

### Added
- A **+** at the top right of the All devices card opens the Add device dialog (the one of right-click ▸ Add). A read-only account does not see it. The empty list says to use it.

### Verified
- In a browser (stubbed API): one + for a read/write session, it opens Add device; none for a read-only session. `node --check`; no Go changed since v302.

### Not verified
- On a cluster.

## [v302] - 2026-12-12 — Notes tab on every device; cards stay still

### Added
- A **Notes** tab, the last one, on every device: a free-text box (up to 64 KB). It saves when you leave the box, on Save, or with Ctrl+S; what is typed and not yet saved stays through a redraw. The text is the device's `notes` in the inventory, so every node has it and the cluster's configuration history records that it changed (not the text). A read-only account can read it.
- The global search finds the lines of the notes (kind Note); picking one opens the Notes tab and lights the line.

### Changed
- Cards no longer move up when the pointer is over them (statistics, dashboard cards and tiles, device cards, gateways, query tiles); the shadow and border colour stay.

### Verified
- Tests: a change sets, keeps, refuses (too long) and clears the notes; the search finds a line of the notes, not words from two lines, not a device without notes. In a browser (stubbed API): Notes is the last tab, it shows the saved text, typing marks "Not saved", leaving the tab saves it (`notes` posted) and the text is there on return. `gofmt`, `go vet`, builds, full `go test`, race test.

### Not verified
- On a cluster.

## [v301] - 2026-12-11 — Search: less work per row, all cores

### Changed
- The text match built a joined, lower-cased copy of every row it looked at, and almost every row fails it. It now looks for each word in the fields as they are (no copy for ASCII text) and builds nothing for a row that does not match. A word query over 100 devices of 4000 table rows each: 104 ms to 48 ms on one core; an address query 120 ms to 85 ms (parsing the addresses is most of what is left).
- The devices are searched side by side, one share for each core of the node, instead of one after the other.

### Verified
- `containsFold` against `strings.Contains(strings.ToLower(…))` on ASCII, accented and edge cases; the search tests; `gofmt`, `go vet`, builds, full `go test`, race test of `internal/nms`.

### Not verified
- The gain on your nodes (their cores and tables decide it). What stays: the other node's answer is awaited (the slower of the two sets the time), and 150 ms of typing pause.

## [v300] - 2026-12-11 — SNMP: Cisco BFD sessions listed twice

### Fixed
- The BFD column of an ISR 4461 stayed empty. From its walk of CISCO-IETF-BFD-MIB: the router lists every session twice (index 327692 and 983052, 327695 and 983055, and so on, with the same local discriminator and address), so four sessions stood against two neighbors and none was matched. A session already read with the same address and discriminator is skipped now.

### Verified
- A test with the router's table (each session under both index ranges, two BGP neighbors over one address): two BFD entries, one per neighbor; the earlier cases still pass; `gofmt`, `go vet`, builds, full `go test`.
- The address column of that walk is the router's own address (208.67.128.41 and 2620:ad:8081:8080:208:67:128:41), as v297 assumed; all sessions up.

### Not verified
- On the router itself.

## [v299] - 2026-12-11 — SNMP: Cisco BFD with two neighbors on one address

### Fixed
- A Cisco router with two BGP neighbors over one local address and interface (two providers on one port) still showed no BFD: its BFD table names the local address only, and two neighbors share it, so v297 matched none. When there are as many sessions as neighbors and all sessions are in the same state, each neighbor is now given one (they cannot be told apart, but each has a session in that state). Sessions in different states are not guessed: they are listed with their local address and no neighbor.

### Verified
- Tests: two neighbors and two sessions in one state; in different states (not guessed); one and one (unchanged); `gofmt`, `go vet`, builds, full `go test`.

### Not verified
- A real router. If one session of two is down, the column of those two stays empty: the MIB gives no way to say which neighbor it is.

## [v298] - 2026-12-11 — Faster global search

### Changed
- A search parsed every line of both event files (up to 64 MB) on each node every time: 450 ms for a 25 MB file, before any device was looked at. The last week's events are now kept for 20 seconds (and for as long as the files do not change), so the events part of a search costs nothing after the first. A search shows events at most 20 seconds old.
- The box waits 150 ms (was 250) after the last key before it searches.

### Verified
- Measured: reading the events 450 ms per search; the device part about 110 ms for 100 devices with 4000 table rows each (left as it is). `gofmt`, `go vet`, builds, full `go test`.

### Not verified
- The time on your cluster: the size of your event files and your tables decides it.

## [v297] - 2026-12-11 — SNMP: Cisco BFD sessions match their BGP neighbor

### Fixed
- The BFD column of a Cisco switch read over SNMP stayed empty although the switch lists the sessions: CISCO-IETF-BFD-MIB has one address per session, and it is the switch's own interface address, not the neighbor's, so no session matched a neighbor. The address is now the session's local address, and its neighbor is taken from the BGP or OSPF session that runs over the same local address (and interface, when several do). A session with no single match is listed without a neighbor.

### Verified
- A test with a Cisco-only agent: a session with a matching BGP session gets its neighbor; without one it keeps the local address; `gofmt`, `go vet`, builds, full `go test`.

### Not verified
- A real Cisco agent: found from the sessions a switch reported, not from a walk. IPv6 sessions rely on the same address match.

## [v296] - 2026-12-11 — SNMP: BFD sessions on Cisco

### Fixed
- Over SNMP no BFD session was found on a Cisco IOS, IOS-XE or NX-OS agent: they answer CISCO-IETF-BFD-MIB (`ciscoBfdSessTable`, 1.3.6.1.4.1.9.10.137.1.2.1) and not BFD-STD-MIB, and only the standard table and Juniper's were read. The Cisco table is read now when the other two are absent: the state (up, down, init, admin-down), the neighbor's address and the interface, so the BFD column of the neighbors and the BFD count show them. The columns (state .6, address .14, interface .25) are from the MIB as published; that agent's table has no local address.

### Verified
- A test with a Cisco-only agent (one up, one down); the standard and Juniper cases still pass; `gofmt`, `go vet`, builds, full `go test`.

### Not verified
- A real Cisco agent. VRF-aware sessions (the MIB is not VRF-aware for IPv6) are listed without a VRF.

## [v295] - 2026-12-11 — PAN-OS: the BFD column of the routing neighbors

### Fixed
- The BFD column was "–" for every PAN-OS neighbor although the BFD card lists the sessions. The reader looked for the fields `peer-ip` and `state`; a firewall's BFD table has `neighbor-ip-address`, `local-ip-address` and `state-local` (taken from the columns of the card on a PA firewall). It reads those now (and the older names), so each BGP or OSPF neighbor shows its BFD session's state, IPv4 and IPv6.
- A device that names the VRF on its neighbor list and not on its BFD list is matched by the address alone.

### Verified
- A test with two sessions shaped as the BFD card's columns (IPv4 up, IPv6 down); `gofmt`, `go vet`, builds, full `go test`.

### Not verified
- The firewall itself: the field names come from the card's column headings, not from a raw answer.

## [v294] - 2026-12-11 — PAN-OS: IPv6 BGP neighbors shown with the port stuck on

### Fixed
- A PAN-OS IPv6 BGP neighbor was listed as `2620:ad:8081:8080:208:67:128:41:179` and its local address as `…:128:52:37279`: PAN-OS writes the port after an unbracketed IPv6 address, and only the IPv4 and bracketed forms were cut. An address too long to be an IPv6 address whose part before the last colon is one now loses that last part. A short form such as `2001:db8::1:179` is a valid address as it stands and is left alone (it cannot be told from one without a port).

### Verified
- A test with the two spellings from a PAN-OS neighbor table; `gofmt`, `go vet`, builds, full `go test`.

### Not verified
- BFD on PAN-OS: you say these have none, so the "–" is right and nothing was changed there.

## [v293] - 2026-12-11 — F5 BIG-IP: virtual servers and pools are Inventory

### Changed
- v292 listed the virtual servers and pools among the power, fans and sensors. They are now the **Inventory** of a BIG-IP: each virtual server with its availability (available, offline, unavailable, unknown or disabled), its address and port, its pool and its client connections; each pool with its availability and how many members are active. They are no longer sensors, so an offline pool or virtual server no longer raises a sensor alert (Inventory has no alert rule).

### Verified
- The test now checks the Inventory rows and that no sensors are listed. `gofmt`, `go vet`, builds, full `go test`.

### Not verified
- On a real BIG-IP (none reachable here); the answer shapes are F5's documentation's.

## [v292] - 2026-12-11 — F5 BIG-IP: CPU, memory and high availability (virtual servers and pools: see v293)

### Added
- BIG-IP polls gave only interface counters: no CPU, no memory, no HA state, so there was nothing to graph or alert on. Now: **CPU** (the mean over the cores of 100 less the idle time, over 5 seconds, 1 minute and 5 minutes), **memory** (the host's, and TMM's heap marked as a pool so the memory figure and alert are the host's), **HA** (this unit's failover state, active or passive, when the box is in a pair or cluster), and a **sensor for each virtual server and pool** (up to 300 of each): `ok` when available, `offline` or `unavailable` (an alert) when not, and neither for one nobody monitors (unknown) or one that is disabled. A virtual server's reading is its client connections, a pool's its active members.

### Verified
- A test with iControl REST statistics in the shape F5 documents (nested `nestedStats` per core, per memory group, per virtual server and pool): the figures, the host-not-TMM memory figure, the passive state, the sensor states. `gofmt`, `go vet`, builds, full `go test`.

### Not verified
- On a real BIG-IP: there is none on the devices I can reach, so the answer shapes are F5's documentation's. If a figure is missing on yours, `device_api_get /mgmt/tm/sys/cpu` (or memory, `ltm/virtual/stats`) on it shows what it sends.
- Not read: uptime, temperatures and fans, disks, throughput and connection totals.

## [v291] - 2026-12-11 — Dashboard: interface and traffic figures after a start

### Fixed
- After a node started (every upgrade), the dashboard showed 0 interfaces, 0 b/s and "No traffic counted yet" for minutes. The node worked those figures out only once the page first asked, reading six hours of samples for each device one after the other, and gave nothing until that was done. It now works them out at startup, reads four devices at a time, and the dashboard says "reading N devices…" (instead of zeros) for the devices whose figures are not in yet.

### Verified
- `gofmt`, `go vet`, builds, full `go test`, `go test -race` on the package; `node --check`.

### Not verified
- How long the first pass takes on your nodes (it depends on the samples on disk): the page now says so while it runs.

## [v290] - 2026-12-11 — FortiOS: the BFD column

### Fixed
- The BFD column of Routing neighbors was empty ("–") for every neighbor on a FortiGate. FortiOS has no BFD session monitor in its REST API (the monitor path answers 404 on a FortiGate 7.6.3), so nothing could fill it. The column now says **on** for a BGP neighbor that has `set bfd enable` in its configuration and for an OSPF neighbor on an interface with BFD enabled (its own setting, else the OSPF process's). It does not say up or down: the device does not report the session over the API. The pill's tooltip says so; the CSV has "on". A configured BFD is not a session, so it raises no alert and counts in no peer total.

### Verified
- On the real FG200E: the BGP neighbors (two IPv4, one IPv6) carry `bfd: enable` in the configuration and the monitor has no BFD; the OSPF configuration answers `bfd` and `ospf-interface`. A test with those shapes; a browser check of the table.
- Not changed, not run on a real device: NX-OS, PAN-OS, EOS, AOS-CX, Junos and FRR read BFD sessions from the shapes in their documentation. IOS-XE was fixed in v284 against a real switch.

### Not verified
- OSPF interface BFD on a real FortiGate (the one here runs no OSPF).

## [v289] - 2026-12-11 — Flow rows and log lines open the collector on just that

### Added
- On a device's Flows tab, a row of Top conversations, Top services or Interfaces opens FlowDirector on those flows (the pair of hosts in either direction, the port and protocol, or the exporter and interface), grouped one level down, for the range shown here. On the Logs tab, a line opens LogDirector on its sender, its program, up to five plain words of the message (all of them, in any order) and the minute it was sent (a window of two minutes: LogDirector v82 and later read `from` and `to`; an older one ignores them and shows the last hour). Rows keep a pointer cursor and a tooltip, and do nothing when the text is being selected. Needs FlowDirector v85 and LogDirector v81 or later; Monitor ▸ Logs (every device) has no links.

### Verified
- `node --check`; browser run: the links of a conversation, a service, an interface and a log line.

### Not verified
- On your collectors.

## [v288] - 2026-12-11 — Flows and Logs tiles: the collector's web port, no repeated address

### Fixed
- The tiles opened the collector at its API address (port 443, which serves only the MCP endpoint), so the page was "404 page not found". The link is now the collector's primary node on its web port (one below the cluster port `list_nodes` gives: FlowDirector 19996, LogDirector 11154); a short node name takes the domain of the device's address. If the nodes can't be read, the device's own host at those ports is used. Kept ten minutes.
- An exporter listed twice (the same address) was repeated in the filter, `exporter=A OR exporter=A`; each address is now once.

### Verified
- Tests for the node choice (primary, unreachable primary skipped, short name, wrapped answer, junk), the fallback, and the real collector path; `gofmt`, `go vet`, builds, full `go test`.

### Not verified
- On your collectors: the node name has to resolve from your browser, and the node's web port must be reachable from it.

## [v287] - 2026-12-11 — Fixed: the Flows and Logs tiles were never links

### Fixed
- The tiles on a device's Flows and Logs tabs did nothing since v285: the collector's web address was built, then dropped when the collector's answer replaced the part (only its name and address were kept). It is kept now. v285 and v286 never showed the link.

### Verified
- A test that goes through the real collector path and checks the address is in each part (it failed before the fix); `gofmt`, `go vet`, builds, full `go test`.

### Not verified
- On the real collectors.

## [v286] - 2026-12-11 — Flows and Logs tiles open the collector filtered to the device

### Changed
- Clicking a chart tile on a device's Flows or Logs tab now opens FlowDirector's `#flow?filter=exporter=…&range=…` or LogDirector's `#logs?source=…&range=…`: the device's exporter addresses (up to 8, joined with OR) or its first sender, and the range shown here (1h, 6h, 1d, 7d, 30d). Only addresses made of hex digits, `.` and `:` are passed. A collector older than FlowDirector v85 / LogDirector v81 opens the page unfiltered.

### Verified
- `node --check`; browser check of the generated link.

### Not verified
- Against real collectors after they are upgraded.

## [v285] - 2026-12-11 — The Flows and Logs tiles open FlowDirector and LogDirector

### Added
- On a device's Flows tab the traffic and packet charts, and on its Logs tab the messages chart and the "In this range" tile, open the collector's own page in a new tab when clicked (FlowDirector's Flow page, LogDirector's Logs page; Enter or Space on the keyboard). The collector's address comes from the inventory (its port if it is not 443). The tables keep their own clicks, menus and filter box.

### Verified
- gofmt, vet, five-architecture builds, the whole test suite; a test of the address built for a collector; node --check.

### Not verified
- The click in a browser, and that the page opens on the right device: the collector opens its page unfiltered (it takes no filter in its address), so the device's exporter or sender is searched there by hand. Monitor ▸ Device logs (every device, several collectors) has no link: it is not one collector's page.

## [v284] - 2026-12-11 — BFD shown for IOS-XE neighbors

### Fixed
- Routing neighbors on a Cisco IOS-XE switch (checked on a Catalyst 9300L, 17.18.4) showed "–" in the BFD column although all 33 sessions were up: IOS-XE 17 lists the sessions as `sessions/session/bfd-nbrs/bfd-nbr` and the reader accepted only keys with "session" in them. The BFD sessions (IPv4 and IPv6) are now read, and each neighbor shows its BFD state.

### Verified
- gofmt, vet, five-architecture builds, the whole test suite; a new test with the shape the switch answered.

### Not verified
- Other platforms' BFD columns (FortiOS has no BFD in its REST API and says so; the rest follow their documented shapes). On IOS-XE the next routing read (every 5 minutes) fills the column.

## [v283] - 2026-12-11 — The dashboard's MCP chart is the link

### Changed
- The "MCP calls in 24 h" tile on the dashboard opens Monitor ▸ MCP when clicked (the count and the bars; Enter or Space on the keyboard) and the separate "Monitor ▸ MCP ›" link is gone. The bars brighten on hover.

### Verified
- gofmt, vet, five-architecture builds, the whole test suite, node --check on the page script.

### Not verified
- The click in a browser (the dashboard needs a full set of mocked answers; the change is one handler on the tile).

## [v282] - 2026-12-11 — Datacenter Manager inventory fixed against a real one

### Fixed
- The Datacenter Manager Inventory was empty: its resources are typed pve-qemu, pve-lxc, pve-node and pbs-node (not qemu, lxc, node), and a machine's configuration is read with ?state=active. Checked against the answer of a real Datacenter Manager (3 remotes). A Backup Server remote's node is listed as Backup Server. A guest's network devices show the static address of a container (ip=).

### Verified
- gofmt, vet, five-architecture builds, the whole test suite, with the tests rewritten to the real field names.

### Not verified
- A VM's traffic counters (/resources/list gives none for guests here: the port shows 0 until it does), and the guest's configuration read on the real system (the path was read with state=active and node=).

## [v281] - 2026-12-11 — Create device from the Datacenter Manager inventory

### Added
- Right-click a VM or container in a Proxmox Datacenter Manager's Inventory ▸ **Create device**: a device of its own (platform pdm, options `remote` and `vmid`, the Datacenter Manager's address, token and gateways), read through Datacenter Manager, so it is found wherever the remote runs it. It shows the machine's state (not running is bad and an alert; a template is not), uptime, CPU, memory and disk as the host sees them, its network traffic in all, and its network devices with bridge, VLAN and MAC. No addresses: Datacenter Manager does not pass the guest agent through. A name already taken gets the remote and the number added.

### Verified
- gofmt, vet, five-architecture builds, the whole test suite; tests for a running guest, a template, a missing guest and options without a vmid; the menu in a headless browser.

### Not verified
- Against a real Datacenter Manager: /resources/list field names (see v280) and the guest's config read at /pve/remotes/REMOTE/qemu|lxc/VMID/config?node=NODE.

## [v280] - 2026-12-11 — Proxmox Datacenter Manager inventory

### Added
- Proxmox Datacenter Manager: Inventory lists every remote's nodes, virtual machines and containers (from `/resources/list`: type, ID, name, remote/node, state, vCPUs, memory, disk, tags; a remote it cannot reach is a row marked unreachable), read on every poll, with the filter and pages of the other inventories. No Create device here: a machine of a remote is a device of that remote's own Proxmox device.

### Verified
- gofmt, vet, five-architecture builds, the whole test suite; a test with a stub /resources/list; the table in a headless browser.

### Not verified
- Against a real Datacenter Manager: the field names of /resources/list (type, vmid, node, status, maxcpu, maxmem, tags, template) follow its documented resource types and were not read from a live one.

## [v279] - 2026-12-11 — Filter and pages on every Inventory table

### Changed
- Inventory ▸ Components always has the filter, the page controls and the page size above it (before: only past 25 rows). The filter, the page and the page size now stay when the tab is drawn again (every poll, or a visit to another tab and back); the 30-second refresh waits while the cursor is in the filter box. Same on the Proxmox, vCenter and XCP-ng, Meraki and Technitium tables.

### Verified
- gofmt, vet, five-architecture builds, the whole test suite; in a headless browser: 61 rows in pages of 50, the filter, the page, and both kept after a round trip through another tab.

### Not verified
- Other tables that use the same card with a 25-row threshold keep it; only Inventory is always on.

## [v278] - 2026-12-11 — XCP-ng (and XenServer) platform

### Added
- Platform **XCP-ng**: the pool master's XAPI over JSON-RPC (`/jsonrpc`, HTTPS port 443; credential a pool user such as root and its password). A member of the pool answers with the master's address. The device shows the pool and its master's release, the hosts (down or disabled raises an alert), each host's memory, each storage repository's use (an alert at 90 %), and an Inventory of the hosts and virtual machines (state, host, address from the guest tools, vCPUs, memory, tags; templates, snapshots and control domains left out).
- Right-click a VM in an XCP-ng Inventory ▸ **Create device**: a device of its own (option `vm` = the UUID) with its power state (not running is bad and an alert), memory given, guest OS, uptime, and its virtual interfaces with network, MAC and addresses.
- `device_show`: show vms, vm NAME|UUID, hosts, srs, networks, pool, version. `device_api_get`: any `get_` method of the classes VM, host, pool, SR, network, PIF, VIF, VBD, VDI, PBD, metrics, message and task (`/VM.get_all_records`, `/VM.get_record?arg=REF`); sessions, users, roles, secrets and authentication are refused, and free-form maps that carry user data are left out. `device_change_raw` (rw keys): POST `/VM.clean_shutdown` with the parameters after the session as a JSON array, the first one may be a UUID. With INDIR_DEVICE_GUARDS=1 only a VM's power, name, description and tags.

### Verified
- gofmt, vet, five-architecture builds, the whole test suite, race tests for the device package; tests against a stub pool (sign-in, an ended session renewed, refused sign-in, hosts, storage, inventory, one machine, reads, changes and refusals); the right-click in a headless browser.

### Not verified
- Against a real XCP-ng or XenServer pool: the field names of the release in use, a pool with HA or many hundreds of machines (the whole VM list is read at each poll), the guest tools' address keys on Windows guests, and AD users. No live CPU or network traffic: XAPI keeps those in RRDs.

## [v277] - 2026-12-10 — Create device on a Proxmox or vCenter VM

### Added
- Right-click a VM or LXC in a Proxmox cluster's Inventory ▸ **Create device**: a device of its own (platform proxmox, option `vmid`, the cluster's address, login and gateways; named after the guest) with its own page and history. It shows the guest's status (a stopped guest is bad and an alert), CPU, memory and disk as the host sees them, its network traffic in all (one port, from the guest's counters), its network devices with bridge, VLAN, MAC and addresses (a VM's from the guest agent when it runs one, a container's from its own list), the uptime, and the operating system a running VM's agent reports. The node it runs on is found at every poll, so a migration is followed. Not offered on nodes or templates; refused when the guest already is a device.
- Option `vmid` can also be set by hand on a Proxmox device.
- vCenter: Inventory now lists the ESXi hosts and the virtual machines (state, CPUs, memory; the first 1000), and right-click a machine ▸ **Create device** makes a vCenter device with option `vm` (vm-123): power state (a machine that is not on is bad and an alert), CPUs, memory, guest OS and the name VMware Tools reports, and its adapters with network, MAC, state and the addresses Tools sees. vCenter's API gives no live CPU or memory use, so there is none; no traffic counters either.

### Verified
- gofmt, vet, five-architecture builds, the whole test suite; new tests for a running VM, a stopped container, a missing guest, a bad vmid and the cluster's own device; the menu in a headless browser (the add is posted with vmid, none on a node or a template).

### Not verified
- Against a real vCenter: the list on a large inventory, the adapters on 7.x /rest, and what Tools reports without VMware Tools running.
- Against a real Proxmox: the guest agent calls (they need the agent installed and enabled in the VM), a VM's disk use (Proxmox does not give it from outside), and the traffic counters across a guest restart.

## [v276] - 2026-12-10 — Search finds wireless clients and access points

### Added
- The search box finds wireless clients (by name, IP address, MAC with or without colons, SSID, user, the access point they are on) and access points (name, serial, model, address) of the Wireless tab: "naveed" finds Naveeds-iPhone and opens the access point's Wireless tab. They show as "Wireless client" and "Access point" hits, ranked with MAC and ARP hits.

### Verified
- gofmt, vet, the whole test suite; a new test for the name, IP, MAC (both spellings), partial MAC, access point serial and a miss.

## [v275] - 2026-12-10 — Monitor ▸ Log opens on the whole cluster

### Changed
- In a cluster Monitor ▸ Log opens with the Node menu on **Cluster**, so a filter finds its lines on every node without picking one (v271 had the choice but opened on this node). It does so when the page is opened from another page and after a reload; picking a node in the menu keeps that node until you leave the page. Not in a cluster, no change.

### Verified
- gofmt, vet, the whole test suite; in a headless browser with three nodes: a reload on #log asks all three, picking this node stays, coming back from another page is on Cluster again.

## [v274] - 2026-12-10 — Wireless tab for Meraki access points

### Added
- Meraki access points (the device with option serial, model MR or CW) have a Wireless tab: the access point with its status, firmware and radios (per band the channel, power and busy time of the last ten minutes), and the wireless clients on it now (name, address, MAC, SSID, band and channel, traffic of the last 15 minutes). The organization device has it too: every access point with the dashboard's status and the busy time of its radios (the clients are read on each access point's own device: right-click an Inventory row ▸ Create device). A network's client list is read once for all its access points (kept 45 s). The usual wireless events (an access point gone or back, new firmware, a radio on another channel) work for it. v269 had put the radios only on Health as sensors.
- A radio or client the dashboard gives no channel, power or signal for shows what it has and no longer "undefined".

### Verified
- gofmt, vet, five-architecture builds, the whole test suite; new Meraki tests (radios, client placement by SSID, the client list read once, a switch without the tab, the organization list); the tab drawn in a headless browser.

### Not verified
- Against a real dashboard: that `networks/{id}/clients` with the Wireless filter names the access point in `recentDeviceSerial` for your CW9176I and MR models; a network with more than 1000 recent wireless clients (the first 1000 only); signal strength, SNR and data rate (the API gives them per client only through other, per-client calls: left empty).

## [v273] - 2026-12-10 — The gateways edit opens at once

### Fixed
- Devices ▸ Table: a double-click on a Gateways cell did nothing for the person who tried it. The boxes waited for the whole inventory to be read (slow with about 280 devices) and the list could be redrawn meanwhile, which threw the boxes away. They now open at once from the gateways the page already has (the inventory is asked only when the page has none), and the list is held from the moment of the double-click.

### Verified
- gofmt, vet, the whole test suite; in a headless browser with the inventory made to answer in 3 seconds the boxes are there within 300 ms; click-off saves, no change posts nothing, Escape cancels.

### Not verified
- That this was the cause: I could not reproduce "nothing happens" and found this by reading the code. If it still does nothing, the browser console's first error is what I need.

## [v272] - 2026-12-10 — Change a device's gateways in the Devices table

### Added
- Devices ▸ Table: double-click a device's Gateways cell to change its gateways in place: a tick for each gateway; a click anywhere else (or Enter) saves, Escape leaves them as they were; no buttons. Nothing is sent when nothing changed, and unticking every gateway is refused (at least one must stay). It saves as the inventory's `move`, shared by the cluster. A single click on the cell still opens the device (after a quarter second). The list is not redrawn while the boxes are open. Not offered to read-only accounts.

### Verified
- gofmt, vet, five-architecture builds, the whole test suite; in a headless browser: double-click opens the boxes, a click elsewhere posts `{"op":"move","gateways":[1,2]}`, no change posts nothing, Escape cancels, a single click opens the device.

### Not verified
- Against a real cluster; moving several devices at once (one device per edit).

## [v271] - 2026-12-10 — Monitor ▸ Log for the whole cluster

### Added
- The Node menu on Monitor ▸ Log offers **Cluster**: every node's log lines in one list in time order, each with its node's name (a Node column), the counts and the oldest line added up. The page asks every node itself, as Alerts does, so any node's page gives the whole cluster; a node that does not answer within 5 seconds is named above the log and left out. Download keeps the node names. A single node picked in the menu works as before. Not offered to MCP callers: the log stays barred there.

### Verified
- gofmt, vet, five-architecture builds, the whole test suite (the help-layout test included); the page was drawn in a headless browser with three nodes, one of them down.

### Not verified
- On a real cluster. Log lines carry the node's local time without a zone, so nodes in different time zones sort by their own clocks.

## [v270] - 2026-12-10 — Logs of every device in one query

### Added
- `nms_logs` without `device` searches every device's logs in one call: the LogDirector clusters of the inventory are all asked, the answers merged (a message both of two nodes of one cluster gave is kept once), the counts by severity and the busiest programs added, the newest messages first. Each message names its device where its sender is one (by address, or by the host name it gives).
- `GET /api/nms/logs` without `device=` does the same, and Monitor ▸ Device logs shows it: the charts and message table of a device's Logs tab with a Device column and the same filter words.

### Verified
- gofmt, vet, builds for amd64, arm64, arm, 386 and riscv64, the whole test suite, `-race` on internal/nms and internal/mcp; new tests for the merge, the device naming, the duplicate drop and the MCP shape. The page was drawn in a headless browser against a mock of the real response shape.

### Not verified
- Against a real LogDirector cluster: how long a fleet-wide search takes on a wide range, and that `logs_search` with no source answers for the whole cluster there (its own tests show it does).

## [v269] - 2026-12-10 — Meraki switches and access points

### Added
- A Meraki switch of its own: each port has traffic. Meraki gives the average speed of a window, not counters, so the driver asks for the last half hour (`timespan=1800`; if the dashboard refuses a window it asks without) and adds that speed times the time since the last look to a running total per port. The traffic charted is the half-hour average, not the instant, and the total starts at 0 with the first poll after a start or a change of node. The port's properties also hold the client count, the traffic and usage the dashboard gave, and the PoE energy.
- A Meraki access point (MR, CW) of its own: Health shows, for each band, the channel and the transmit power of the first SSID that is broadcasting on it, and the channel utilization (total; the Wi-Fi and other shares in the sensor's raw data) of the last ten minutes: over 70% is warn, over 90% bad.

### Verified
- Tests: a switch port's counters grow with the speed and time; a first look is 0; the window is asked; an access point's sensors (an SSID that is not broadcasting is left out); gofmt, vet, five architectures, tests.

### Not verified
- Against a real switch or access point: whether the dashboard accepts a 30-minute window for the ports, how late its figures are (it says the last five minutes may be incomplete), and whether a CW answers the wireless status as an MR does.

## [v268] - 2026-12-10 — Health of a Meraki appliance

### Added
- Health tab of a Meraki security appliance (MX, Z, vMX) of its own, as sensors beside the status ones of v267: **Appliance utilization** (the dashboard's `perfScore`, shown as the number it gives; only a primary appliance has one, a spare answers none and the sensor is left out) and, for each uplink that is not failed, **latency** (ms) and **loss** (%) to 8.8.8.8 over the last minutes (option `loss_ip` sets another address; loss over 1% is warn, over 5% bad). A read that fails is left out, not an error of the poll.

### Verified
- A test with an MX: the utilization, the newest sample with a figure for wan1 only, the states of the loss; gofmt, vet, five architectures, tests.

### Not verified
- Against a real MX: the range of the utilization score (Meraki's page does not say it), whether the loss and latency read answers for every uplink, how often the dashboard updates them.

## [v267] - 2026-12-10 — A Meraki appliance has traffic and a status

### Added
- A Meraki device of its own that is not a switch (an MX, a Z): its uplinks (wan1, wan2, cellular) have in and out byte counters, so the Interfaces tab and the charts show their traffic. Meraki keeps no counters for an appliance, only the bytes each uplink of the network sent and received in each minute (`appliance/uplinks/usageHistory`); the driver adds the minutes it has not seen to a running total per uplink. The total starts at 0 with the first poll after a start or after another node takes over (a counter that falls is a reset), the last 90 seconds are left out because the dashboard is still adding to them, and a network of two appliances (a high-availability pair) shows the network's figures for both.
- The Health tab of such a device (and of an access point or camera) shows the dashboard's own word for it, as sensors: **Meraki status** (online ok; alerting and dormant warn; offline bad) and **Last reported to the dashboard** (seconds ago). They count in the fleet's sensors, so `nms_fleet` with `what=sensors`, `state=bad` finds an offline device.

### Verified
- A test with an MX: the first poll starts the counters at 0, a later poll adds the new minute and leaves out one that is too fresh, no minute is added twice, the sensors have the status and the age; gofmt, vet, five architectures, tests.

### Not verified
- Against a real MX: whether the usage figures arrive as the documentation says, how late they are, and what an MR or MV answers (they have no uplinks, so only the management interface and the sensors). Meraki has no uptime figure for any of these devices, so Up stays empty.

## [v266] - 2026-12-10 — A Meraki device that is not a switch has interfaces

### Fixed
- A Meraki device of its own (option serial) that is a security appliance, an access point or a camera showed "1 of 5 reads failed: ports: the device answered HTTP 400 … only supports MS devices": the ports read asked for switch ports only. A device that is not a switch now has its management address (with its MAC) and, for an appliance, its uplinks (wan1, wan2, cellular) with state, address, public IP, gateway, DNS and provider, as ports. The Interfaces list of such a device has the same.

### Verified
- A test with an MX: the interfaces and the ports are management, wan1 (up, 192.0.2.10) and wan2 (down); gofmt, vet, five architectures, tests.

### Not verified
- Against a real MX or access point. Meraki has no CPU or memory figures for these devices, so the Health tab has nothing to read for them.

## [v265] - 2026-12-10 — Create device finds its organization

### Fixed
- Create device said "No device undefined in the inventory": it looked for the organization's device by a name the device's answer does not carry. It uses the name of the page's device.

### Verified
- The page run in a headless browser with a fake API shaped as the real one (the device's answer without its name): Create device sends the add with the organization's address, org option, serial, login, polling node and gateways; gofmt, vet, five architectures, tests.

### Not verified
- Against a real Meraki organization.

## [v264] - 2026-12-10 — Create device works

### Fixed
- Inventory ▸ right-click ▸ Create device (v262) did nothing visible: the device was made (or refused), but the message that says so was called from a place where it is not defined, so the page stopped with an error in the browser's console and showed nothing. The messages of the device page now use the shared one (Pause, Resume, Duplicate, Edit, the TCP and service rows had the same call).

### Verified
- The page run in a headless browser with a fake API: right-click ▸ Create device sends the add and the recheck and shows "Created the device …"; gofmt, vet, five architectures, tests.

### Not verified
- Against a real Meraki organization.

## [v263] - 2026-12-10 — The Inventory tab filters and pages

### Changed
- Inventory tab: a list of more than 25 components (a Meraki organization's devices, a Proxmox cluster's guests, a Technitium cluster, any device's components) has the filter and pages the other long tables have.

### Verified
- JavaScript syntax check; gofmt, vet, five architectures, tests.

### Not verified
- Not looked at in a browser.

## [v262] - 2026-12-10 — Create device from a Meraki organization's inventory

### Added
- Inventory tab of a Meraki organization: right-click a device ▸ **Create device** makes it a device of its own (option `serial`), taking the organization device's address, option `org`, login, certificate settings, gateways and polling node. It is named as the Meraki device is (characters a device name may not have become `-`; if the name is taken, the serial is added) and is polled at once. A serial that already is a device is not made again: the message names it. A read-only account does not get the item.

### Verified
- JavaScript syntax check; gofmt, vet, five architectures, tests.

### Not verified
- Not tried in a browser or against Meraki: the menu, the new device's first poll.

## [v261] - 2026-12-10 — nms_alerts has the alerts of every node

### Fixed
- The MCP tool for the alerts (nms_alerts, new in v260) answered with the alerts of the node it ran on only: a cluster that the Alerts page shows with 137 open alerts gave 10. Every node keeps the alerts about itself and the devices it polls, and the page asks every node and joins the answers; the tool now does the same. A node that does not answer is named in `nodes_down`. The answer has a summary by severity (need attention, acknowledged, silenced) and by node that matches the page's tiles; `closed`, `severity`, `rule`, `node` and `filter` narrow it.

### Verified
- A test with three nodes, one not answering: the alerts of the two are joined, the counts match the page's rules, the dead node is named; gofmt, vet, five architectures, tests.

### Not verified
- Not tried against the real cluster.

## [v260] - 2026-12-10 — The MCP can do what the GUI's Monitor pages do

The MCP had five tools for the devices, each for one device or the plain list. What the GUI does across the fleet was not there.

### Added
- **nms_fleet**: one question to every device at once. `what`: interfaces, neighbors, peers, inventory, macs, arp, vlans, routes, probes, health, sensors, services, tcp, wireless, errors. Narrow with `filter` (words in the row), `devices` (words in the device's name, vendor, model or address), `state` (interfaces and peers: up, down, admin_down; probes and TCP checks: ok, failing; services: running, stopped; sensors: ok, bad) and `min_percent` (health). Examples: the interfaces that are down, the BGP sessions not established, the device that has a MAC or an IP, every serial number of a model, the routes that hold an address, the devices over 80% CPU, the reads that failed at the last poll and why. Each node answers for the snapshots it keeps and the answers are merged, the newest whole copy of each device winning; the page for it is `GET /api/nms/fleet`.
- **nms_search**: the global search of the GUI, over the whole cluster.
- **nms_dashboard**: the Dashboard's figures (devices per state, interfaces up and down, throughput, sessions, probes, sensors, vendors, busiest interfaces, recent events); `with_devices` adds the row of every device.
- **alerts_list**, **nms_configs** (list, diff and text of a device's configuration versions; not for a read-only caller), **nms_logs** and **nms_flows**: the Alerts page, and the Configs, Logs and Flows tabs of a device.
- **nms_device** parts services, tcp, wireless, members and polling (the reads that failed and why, what each took, how late the poll started).
- **nms_history** kinds memory, storage, uptime, service, port and poll.

### Verified
- Unit tests: the fleet rows and their filters (interfaces down is up on the device's side and down on the wire, a switched-off BFD session is not a down session, a MAC, ARP and serial search, an address finds the routes that hold it, the cut), the tools' requests; gofmt, vet, five architectures, tests.

### Not verified
- Not tried against the real cluster: the time of a fleet question over 275 devices, and the size of the answers an MCP client takes in.

## [v259] - 2026-12-10 — The chart of one interface opens from any node

### Fixed
- Opening an interface's row (its chart) on a node that does not poll the device answered "path not allowed": the browser asks the polling node through the node it is on, and the relay refused any address with an encoded slash (`%2F`), which is what the name of an interface such as `1/1/7` becomes in the query. The check for a hidden slash, dot or backslash is now of the path only; the query may carry them (`..` and a raw backslash are still refused anywhere).

### Verified
- A test that the series of `1/1/7` is relayed and that hidden dots and slashes in the path are still refused; gofmt, vet, five architectures, tests.

### Not verified
- Not tried across two nodes of the real cluster.

## [v258] - 2026-12-10 — BFD is a column of the routing neighbors, not rows

### Changed
- Routing tab: the BFD sessions are no longer rows of the Routing neighbors table. A new **BFD** column gives `up` or `down` for the neighbor that has a BFD session to the same address (in the same VRF), `–` when it has none. The charts of the sessions do not count BFD either. The CSV has the column too.

- The dashboard's "Routing sessions" tile does not count BFD sessions either (up and down are BGP, OSPF and OSPFv3 only). Alerts on a BFD session going down are as before.

### Verified
- JavaScript syntax check; a test that the counts leave BFD out; tests; gofmt, vet, five architectures.

### Not verified
- Not looked at in a browser on a device with BFD sessions.

## [v257] - 2026-12-10 — The interfaces' properties and the routes' raw entries are kept gzipped

v256 let go of the interfaces' properties in memory and read them from the file when asked. This keeps both them and the routes as the device wrote them (2600 a big switch) in every place, packed.

### Changed
- After a poll the snapshot of a device holds its interfaces' properties and counters, and its routes' raw entries, as one gzipped JSON list each (`packed` in the file), beside the interfaces and routes themselves, which have the fields the pages show. The node's memory, the snapshot file and the copy for the second node have them so: a 10 MB switch snapshot is a fraction of that in each, and its copy no longer has to go lean or light to fit one message. A poll that did not read the interfaces or the routes carries the packed list with them; one that did makes a new one.
- The MCP tools and the bundle get them unpacked (what a node answers to a whole `snap` is unpacked; a page's lean one has neither). Files written before this have them as they were, and are read as before.
- Replaces what v256 did (the properties let go of in memory, read from the file).

### Verified
- Unit tests: packing and unpacking give back what went in (compared as JSON, through the file), what is carried and what is replaced, the answer unpacked for the whole one and without for the lean one, the lean read of a packed file; benchmark (6.9 ms to pack a 114-interface switch with 2600 routes of the size of these tests, about 0.3 s at the 10 MB of the real ones: a poll of a big switch costs about that much more CPU, the file written is smaller by what it saves); gofmt, vet, five architectures, tests.

### Not verified
- Not measured on the nodes: the compression ratio of real properties, the CPU of the nodes that poll the big switches, the memory after a few hours.
- A file of this version is read by an older version as a snapshot without properties or raw routes: going back loses them until the next poll.

## [v256] - 2026-12-10 — The node keeps the properties of the interfaces on the disk, not in memory

From the bundle of the 8 nodes after 74 minutes on v255: 0.3 to 1.75 GB live per node, the most on the nodes that poll the 10 MB Aruba switches, the interfaces' properties (every attribute the switch holds, as maps of maps of values, one allocation each) being most of it.

### Changed
- After a poll a node keeps the snapshot of the device in memory without the interfaces' properties and counters (the file has them, as before). A reader that wants them whole, the MCP tools and the bundle, gets the file's; the pages never had them (v252). The next poll reads them again. Estimated from a synthetic 56-interface switch: the snapshot in memory is a tenth of what it was.
- The log line about a copy that is too big for one message says what goes now (v252) and not what went before.

### Verified
- Unit tests (trimmed, the whole one from the file for the MCP, the lean one for a page); gofmt, vet, five architectures, tests.

### Not verified
- Not measured on the nodes: a bundle a few hours after the start will say. The routes as the switch wrote them are still held (2600 a switch); that is the next thing, if it is needed.
- A poll that fails to read the interfaces carries the ones it has, without their properties, into the file until the next poll that reads them.

## [v255] - 2026-12-10 — Starting a node no longer reads every big snapshot whole, several times over

From the bundle of the 8 nodes on v254, 7 to 10 minutes after they started: live heap 0.3 to 1.2 GB per node after a collection (was 1.8 GB on v250), resident 0.5 to 2.0 GB (was 4.2 GB), but the peak since the start still 3.4 to 6.1 GB, and the node that polls the two biggest switch rooms (lptxindir02) at 1.9 GB live and 12% of its CPU in the collector.

### Changed
- A device's first poll after the start loaded its snapshot from the disk whole and asked every other node for theirs, each whole: with 8 nodes and tens of devices at a time, the snapshots of megabytes were decoded eight times each, at once. The one read from the disk and the ones asked of the nodes are now lean (without the interfaces' properties and the routes as the device wrote them; the first poll reads everything again, so nothing is lost).
- A copy handed over by the other node was decoded whole to compare its time with the one kept; the time is read alone.

### Verified
- Unit tests (the stripping covers the routes' raw too); gofmt, vet, tests.

### Not verified
- Not measured: the peak at the start, and what lptxindir02 holds, need a bundle taken a few hours after a start. Its live heap is mostly the properties of the interfaces and the routes of its devices, which are held as decoded JSON.

## [v254] - 2026-12-09 — The Services tab comes between SLA and TCP

### Changed
- The device page's tabs: Health, Interfaces, Neighbors, Layer 2, SLA, **Services**, TCP, Inventory, Routing ...

### Verified
- node --check, build, tests.

## [v253] - 2026-12-09 — The TCP tab comes after SLA

### Changed
- The device page's tabs: Health, Interfaces, Services, Neighbors, Layer 2, SLA, **TCP**, Inventory, Routing ... (TCP was after Services).

### Verified
- node --check, build, tests.

## [v252] - 2026-12-09 — A device page of a big switch is quick and has its interfaces

From the nodes' logs: the snapshots of the Aruba 8360 switches are 10 MB each (114 interfaces with every property the switch holds for each, 2600 routes as the switch wrote them), more than the 6 MB one message to the second node may hold. The page asked the node that polls the device and the node that keeps its copy; the copy, which is small and next to this node, came first, and the page, which waited only 2 seconds more for the other, showed the copy: no interfaces ("Nothing reported."), until a refresh in which the 10 MB had arrived in time, 45 seconds at times.

### Fixed
- The page asks for the snapshot lean: without the interfaces' properties and the routes as the device wrote them, which the page does not show (the MCP tools and the bundle still have them). A switch's snapshot is a fifth of the size or less on the way to the page.
- The page does not settle for a copy that went without its tables while the node that polls the device has not answered yet: it waits for it (the nodes that are down are not waited for).
- The copy that is too big for one message goes lean first, with its interfaces and routes, and without the tables only if that is still too big. A node that keeps the copy of a big switch now has its interfaces.

### Verified
- Unit tests (lean keeps what is shown and leaves the original alone, the size of a lean snapshot); gofmt, vet, tests.

### Not verified
- Not timed on a cluster. The first page after a poll still waits for the polling node's snapshot, now smaller.

## [v251] - 2026-12-09 — The node's memory: no more every snapshot in memory at once

From the bundle of 8 nodes taken two minutes after the nodes started on v250: each held 1.8 GB live after a collection (20 million objects) and 3.3–3.8 GB when the bundle was taken, and the process had peaked at 6.0–6.5 GB in those two minutes (cgroup memory.peak), with no swap yet; the collector used about 1% of the CPU.

### Fixed
- The Dashboard's part of each node (every minute, and at start) and the clean-up of old snapshots read every snapshot file of the node into memory together, whole, before looking at any of them: a switch's is megabytes (interface properties and counters), a router's with its tables tens (the bundle shows a 14.5 MB file). They are now read one at a time, in a short form: the interfaces without properties and counters, and only the fields these two look at (the routes, routing, neighbors, layer 2 tables and inventory are passed over as text). 100 synthetic switches: 305 ms and 125 MB held at once before, 65 ms and one snapshot at a time now; a real node with its routers is far more.
- The snapshot summary of the bundle (nms-snapshots.json) reads them one at a time too. It, and raw-device-answers.json, were left out of all 8 nodes' bundles by the 60 s limit of v250.

### Changed
- The garbage collector runs when the heap has grown by half (GOGC=50) instead of doubled, unless GOGC is set. The nodes spent 1% of their CPU collecting; this makes it about 2% and holds the process nearer what it uses.

### Verified
- Benchmarks (perf_test.go) and a test of the short read; gofmt, vet, five architectures, tests.

### Not verified
- That these are all of what holds the 1.8 GB (the heap profile in memory.txt only accounted for 170 MB of it; the allocation sites it lists are the bundle's own). The node's polled devices keep their whole latest snapshot in memory; that is by design.

## [v250] - 2026-12-09 — The cluster's bundle no longer loses a node that is slow

### Fixed
- The cluster-wide troubleshooting bundle asks every node, but a node that is swapping or short of memory (the nodes with a heap of gigabytes) did not answer in time, and its folder said "context deadline exceeded" with nothing in it: 7 of 8 nodes in the last bundle, none of the others had memory.txt. A node waited for every section of its bundle, however long, and answered after the cluster had given up on it. Now a node leaves behind what is still running at its 60 seconds and answers with the rest, and its README says "some sections were still running after 60 s".
- indir/memory.txt is written twice: first at once, without forcing a collection (the heap profile is as of the last collection the runtime made), then, if there is time, again with a collection forced. A forced collection of a heap of gigabytes that is partly in swap takes minutes, and was the first thing to lose the node its bundle.

### Verified
- gofmt, vet, the bundle tests.

### Not verified
- Not tried on a node that is slow. A bundle from several nodes of one site is still collected through the cluster relay, all at once; a node that cannot be reached at all still has its note.

## [v249] - 2026-12-09 — The kept samples take less memory

### Changed
- The samples a device page asks for (v244) are kept 10 seconds for the next chart: up to 3000 samples an answer (was 20 000) and 8 answers at once (was 16). A 56-port switch's sample is about 10 KB decoded, so what could be held fell from several gigabytes at the worst to about 240 MB, and in practice to what one page needs.

### Not verified
- That this is what the node's memory is made of: it was a risk of v244 and later, not a finding. The bundle's indir/memory.txt (v239 and later) says what the heap holds.

## [v248] - 2026-12-09 — The device's Ports tab is the TCP tab

### Changed
- The device page's **Ports** tab (the TCP ports the polling node tries to connect to) is now **TCP**, its card **TCP ports**, so that it is not taken for the interfaces' ports next to it. The help text of the alert that mentions it says so too.

### Verified
- node --check, gofmt, build, tests.

### Not verified
- Not clicked through on a running daemon. A browser that had the old tab open on its page goes to the first tab.

## [v247] - 2026-12-09 — The global search is 12 times quicker on a node with many devices

### Changed
- A search read and decoded every snapshot file the node keeps (a 56-port switch: 100 KB, nine tenths of it the interfaces' properties and counters, which the search does not look in). On a node with 300 switches that was half a second and 280 MB of garbage for every search, on every node, at once. The search now takes those two parts out of the text before decoding it (a test checks that what is left reads the same), and keeps what it read for 30 seconds (up to 8 MB of text), so that the next go at the same search, typed a letter further, does not read the files again. 300 switches: 515 ms and 282 MB before, 160 ms and 85 MB with the first change, 42 ms and 19 MB with both (the second go).

### Verified
- Benchmark before and after (perf_test.go); unit test of the stripping, with braces and quoted key names in the text; gofmt, vet, tests.

### Not verified
- Not timed on a cluster. Search time is also the slowest node's: a node that is down or slow is waited for up to 2 seconds once it has failed (20 seconds the first time). A hit may be up to 30 seconds old.
- Not done: the events of the last seven days are still read in full by every search; the hits that are an address or a prefix are worked out for every route of every device.

## [v246] - 2026-12-09 — The week's charts are whole again

### Fixed
- v245 broke the charts of a week or more that are not interface traffic (CPU and memory, temperatures, probes ...): they were nearly empty. The samples were thinned for every chart, and the sample that was kept in each stretch was often one that does not hold the value charted (a failed poll, or a round that did not read it). Now only the interface chart is thinned, and only a sample that has interface counters starts a stretch; the other charts read every sample, without the interface counters (most of a line), which is the cost that mattered.

### Verified
- Unit tests of both (a poll without counters does not take a stretch; the read without counters has none and keeps the CPU); gofmt, vet, five architectures, tests.

### Not verified
- Not looked at on a running cluster.

## [v245] - 2026-12-09 — Long charts read a fraction of the samples

### Changed
- A chart of a span the chart cannot draw in full (more than 4 samples for each of its 600 points: a week or more at a minute's interval) is read with the samples a quarter of a point apart: one in about 5 for a week, one in 54 for ninety days. The lines that are not wanted are passed over without being decoded. A week of a 56-port switch reads in 35 ms and 23 MB (122 ms, 86 MB in v244, 770 ms, 160 MB before); ninety days no longer holds 130 000 decoded samples in memory. A gap in a chart is drawn after more than two of the longer stretches. The poll chart (which counts every poll) and spans up to a day are read as before.
- A node of an older version answers the same request with every sample; the chart is the same, only slower.

### Verified
- Unit tests of the thinned read (spacing, first sample kept, counters of the sample that was kept); gofmt, vet, five architectures, tests.

### Not verified
- Not looked at on a running cluster: a point of a week's chart is now the average of fewer samples (it was the average of all in its stretch), so a brief peak shows a little less.

## [v244] - 2026-12-09 — Faster reading of the samples, for the charts and the dashboard

Profiled the polling, storing, comparing, copying and reading paths with benchmarks (internal/nms/perf_test.go) on a 56-port switch. Polling, comparing and saving cost milliseconds. Reading samples back was the cost: a week of one device took 0.77 s and 160 MB, and the Dashboard reads six hours of every device every minute.

### Changed
- Reading a sample's interface counters (nearly all of a line) no longer goes through encoding/json: a week of a 56-port switch reads in 0.12 s and 86 MB (was 0.77 s, 160 MB), a day in 17 ms (was 103 ms). Anything the plain reader does not expect is read by encoding/json as before; a test compares the two.
- The charts of one device page asked for the same samples once each. Requests for the same device and span (to 15 seconds) now share one read, and a read of up to 20 000 samples is kept for 10 seconds for the ones that follow.
- The events of one device are looked up without reading the other devices' lines of the file.

### Verified
- Benchmarks before and after; gofmt, vet, five architectures, tests (also with -race) of the nms package.

### Not verified
- Not measured on a running cluster. A chart now shows samples up to 10 seconds old.
- Not done: a 90-day chart of a large switch still reads every sample (over 1 GB at 56 ports for a minute's interval); reading every Nth line for long spans would need the gaps handled in the series.

## [v243] - 2026-12-09 — Interfaces are in numerical order

### Fixed
- The Interfaces tab listed names as text (1/1/1, 1/1/10, 1/1/11 ... 1/1/2). The numbers in a name are now compared as numbers (1/1/2 before 1/1/10), also in the CSV download.

### Verified
- node --check, build, name order tried on AOS-CX style names.

### Not verified
- Not clicked through on a running daemon.

## [v242] - 2026-12-09 — A device's page no longer waits for the rates

### Fixed
- A device's page could sit on "Loading..." for 15 seconds or more. The page asked the nodes for the snapshot and, at the same time, for the last two samples (the traffic rates), and waited for both. A device with no sample in the last three polls, or a node slow to answer, made the second ask wait for every node up to 20 seconds although the snapshot was there. The page now waits at most 2 seconds for the rates after the snapshot and shows without them; the next refresh has them.

### Not verified
- That this is the delay on your cluster. A request over 3 seconds is logged with its steps (and is in the bundle's request-timings.json): the step "rates (samples from the nodes)" or a node that took long will say which node is slow.

## [v241] - 2026-12-09 — A poll that finds no interfaces keeps the last list

### Fixed
- An Aruba AOS-CX switch that answered its interface table with nothing (busy, throttling) was taken as a switch with no interfaces and the list went empty until a later poll. That is now a failed read ("the switch answered with no interfaces"), and for every platform a read that finds no interfaces where the last poll found some fails with "the last list is kept" instead of replacing the list.

### Verified
- gofmt, build, vet, five architectures, device and nms tests (AOS-CX test with an empty answer).

### Not verified
- That this is what happens on nptxdcswi107 and nbuchdcswi114; the Polling tab's error for `ports` will say.

## [v240] - 2026-12-09 — Interfaces no longer come and go on a big device

### Fixed
- A device's page could show "Nothing reported." for its interfaces on one refresh and the list on the next. When a device's snapshot is more than one cluster message may hold, the copy kept for the second node goes without its long tables (interfaces, routes, neighbors), and the page picked between the polling node's snapshot and that copy by site and age, so the copy won about as often as not. A snapshot with its tables now comes before a copy without them (unless it is over 15 minutes older).

### Added
- The log says (once an hour per device) when a copy goes without its tables and how big the snapshot is.

### Verified
- gofmt, build, vet, five architectures, unit test `TestBetterSnap`.

### Not verified
- That this is the cause on nbuchdcswi114: the log line `the snapshot of nbuchdcswi114 is ... MB` will say. If it does not appear, the list is being lost on the poll side (an AOS-CX answer with no interfaces).

## [v239] - 2026-12-09 — The troubleshooting bundle says what the daemon's memory is

### Added
- Each node's bundle has `indir/memory.txt`: the Go runtime's numbers as found and again after a collection (what the daemon really holds: heap in use and objects, idle and returned heap, stacks, the whole from the system, the next collection, collections and their cost), the soft limit and GOMEMLIMIT/GOGC, the process's own `Vm*`/`Rss*` lines, its service's cgroup numbers (current, peak, max, anon, file, kernel, slab), the ZFS cache (`size`, `c_max`, hits and misses) when the node has one, and the 40 allocation sites that hold the most live heap with their first frames. Numbers and function names only. The bundle runs one garbage collection for it, so the figures are of now.
- Help lists it.

### Verified
- `gofmt -l .`, `go build`, `go vet ./...`, `go test -race -count=1 ./...`, `CGO_ENABLED=0` vet and test, cross-compiles, `node --check` on every script. New tests: the bundle holds `memory.txt` with its parts, and the heap profile's text form is read into sites by live size. On the real daemon: `indir --tshoot` writes `indir/memory.txt` with the runtime numbers, the limit (6017.8 MB on this 8 GB machine), the process lines and the sites.

### Not verified
- Not on a node with ZFS or a systemd cgroup (this machine has neither, so those parts were empty); the figures that matter, from a node holding 3.8 GB, are the ones the next bundle will show.

## [v238] - 2026-12-09 — Dashboard: a cluster node opens in Monitor ▸ Node

### Changed
- Dashboard ▸ Cluster: clicking a node (or Enter on it) opens Monitor ▸ Node for that node: the node picker is set to it, or to this node when it is the one you are signed in to. A node that does not answer is not a link.

### Verified
- `gofmt -l .`, `go build`, `go vet ./...`, `go test -race -count=1 ./...`, `CGO_ENABLED=0` vet and test, cross-compiles, `node --check` on every script. On the real daemon: a click on this node opens Monitor ▸ Node on this node; with a second node added to the cluster answer in the browser, a click on it opens Monitor ▸ Node with that node as the target (its page then fails, as the node does not exist).

### Not verified
- Not with a second real node.

## [v237] - 2026-12-09 — Dashboard: a busy interface opens expanded

### Changed
- Dashboard ▸ Busiest interfaces: a click opens the device on its Interfaces tab with that interface already open (its charts under it) and scrolled into view.

### Verified
- `gofmt -l .`, `go build`, `go vet ./...`, `go test -race -count=1 ./...`, `CGO_ENABLED=0` vet and test, cross-compiles, `node --check` on every script. On the real daemon (a device with 60 interfaces and a busy one, the 48th, put into the answers in the browser): the click opens the Interfaces tab, the interface is open with its charts row, and it is in view.

### Not verified
- Nothing else.

## [v236] - 2026-12-09 — Dashboard: a busy interface opens its device's Interfaces tab

### Changed
- Dashboard ▸ Busiest interfaces: clicking a row opens that device on its Interfaces tab (it opened the tab the device was last on).

### Verified
- `gofmt -l .`, `go build`, `go vet ./...`, `go test -race -count=1 ./...`, `CGO_ENABLED=0` vet and test, cross-compiles, `node --check` on every script. On the real daemon (with a busy interface put into the dashboard answer, as the test config has no traffic): a click on the row opens the device on the Interfaces tab.

### Not verified
- Nothing else.

## [v235] - 2026-12-09 — Dashboard: an event opens its device's Events tab

### Changed
- Dashboard ▸ Events: clicking an event (the row, or the device name) opens that device on its Events tab. It used to open the device on whichever tab it was last on.

### Verified
- `gofmt -l .`, `go build`, `go vet ./...`, `go test -race -count=1 ./...`, `CGO_ENABLED=0` vet and test, cross-compiles, `node --check` on every script. On the real daemon: a click on an event of the Dashboard feed opens Devices on the Events tab.

### Not verified
- Nothing else.

## [v234] - 2026-12-09 — A web check: platform "HTTP(S) check"

### Added
- A device platform `http` (HTTP(S) check), beside Ping and DNS check: it asks a web server for one page and is down when the server does not answer, answers with a status that is not expected, lacks the text the page must hold, or has a certificate that ends in fewer than 14 days. It needs no login, polls like the others (a latency graph on the SLA tab, the round trip kept as a probe, "https GET" and the address as its type and target) and shows as "HTTP check" on the Dashboard.
- Fields in Topology ▸ Add/Edit device and in Devices ▸ Edit: Scheme (https, port 443, or http, port 80), Path, Expected status (`200`, `200,204`, `200-299`; empty is 200 to 399, and a redirect is not followed) and Expected text (in the first 256 KB of the page). The port and the Certificate setting (skip the check, or the device's own CA) work as for any API. Options on the line: `host` (the Host header and the name the certificate is checked for, for a check by IP address), `method=HEAD` and `cert_days` (`0` turns the expiry check off; the end date is read whatever the Certificate setting says).
- Help and README list it.

### Verified
- `gofmt -l .`, `go build`, `go vet ./...`, `go test -race -count=1 ./...`, `CGO_ENABLED=0` vet and test, cross-compiles for linux amd64, arm64, arm, 386 and riscv64, `node --check` on every script. New tests: the driver against a real TLS and a plain web server (status, range, redirect, text, host header, query, HEAD, closed port, untrusted certificate, certificate dates, options refused), and a poll that turns a wrong answer into a down device with the reason and the time it took.
- On the real daemon: the device added from Topology ▸ Add ▸ Device and changed from Devices ▸ Edit (fields shown and hidden by platform, no login row, values filled in again, saved as options), polled against a local HTTPS server (answering, probe `https GET`), then down with `http: https://127.0.0.1:8443/health answered 200, but the page has no "nothere"` after the expected text was changed.

### Not verified
- Not run against a real service behind a proxy or a load balancer. No login (Basic or a token) is sent: a page that needs one is checked by its status (`status=401` is a right answer, if that is what proves it is up).
## [v233] - 2026-12-09 — CPU graph: smoothed, and all CPUs of a Cisco

### Fixed
- The CPU graph, the dashboard, the device list and the CPU alert used the newest CPU reading, which on an Aruba CX
  (and Junos, FortiOS, Linux and others) swings between nearly 0 and 100 % from poll to poll, unlike the averages Observium
  shows. They now use the device's one-minute average where it gives one, else an average of the polls over about 3 minutes.
- A Cisco SNMP device's CPUs are averaged, not only the first.

### Not verified
- Not run against an Aruba CX. The CPU alert reacts a little later to a sudden rise, as it uses the average.

## [v232] - 2026-12-08 — Topology: alerts show as a dashed border, not a new colour

### Changed
- A device square keeps the colour of its last poll. An open alert gives it a dashed border: red for critical, amber for
  a warning. Replaces v231's recolouring.

### Verified
- In Chrome on a real daemon, with alert answers made up in the browser.

## [v231] - 2026-12-08 — Topology: open alerts colour the device squares

### Changed
- A device with an open critical alert is red on Topology and one with a warning amber, even when it answers its polls.
  Silenced and closed alerts do not count; acknowledged ones do. Hovering the square lists the alerts.

### Verified
- In Chrome on a real daemon, with alert answers made up in the browser.

## [v230] - 2026-12-08 — Palo Alto inventory

### Added
- Palo Alto devices had no inventory. It now lists both members of an HA pair with serial numbers and state (or the one
  chassis), power supplies, fans, transceivers and content versions; a Panorama lists its managed firewalls.
- The list is read again when the unit's HA state changes.

### Verified
- Tests against made-up PAN-OS answers.

### Not verified
- Not run against a real firewall or Panorama; the transceiver output in particular is read from its expected form.

## [v229] - 2026-12-08 — Palo Alto: the passive unit's BGP and OSPF are not alerted

### Changed
- A firewall whose HA state is "passive" has its BGP and OSPF sessions shown but not alerted, counted as down or reported
  as events. Open session alerts on it clear.
- When it becomes active, the sessions are read at every poll for 3 minutes and then judged as usual.
- The device page shows the HA state, and a change of it is an event.

### Verified
- Tests: the HA state read from a PAN-OS answer, and passive, takeover and a session still down afterwards in the poller.

### Not verified
- Not run against a real firewall pair.

## [v228] - 2026-12-08 — DNS cache for the devices polled

### Added
- A device given by name is looked up once and the address reused, in place of lookups at every poll. On by default, 60
  minutes: Configure ▸ Devices ▸ Checks, "Cache device DNS lookups" and "DNS cache time" (1 to 1440 minutes).
- A device that stops answering is looked up again (at most every 5 minutes). While DNS fails the last address is used for
  up to a day.
- The device page shows the IP address polled, and says so when it is an old one because DNS is failing.
- The network tools are not cached.

### Verified
- On a real daemon: four polls of an API, an SNMP and a ping device made one lookup per name; switched off, several per
  poll. Tests for expiry, DNS failure, a name that is gone, and re-lookup.

### Not verified
- Not run against the user's DNS servers. The SSH platforms' use of the cached address is tested only as far as the
  options given to ssh.

## [v227] - 2026-12-08 — Proxmox VE: Inventory lists the nodes, VMs and containers

### Added
- A Proxmox VE device's Inventory tab lists every node of the cluster, every VM and every LXC container (templates marked),
  with ID, name, node, status, node IP, CPUs, memory, disk and tags. It is read on every poll, so status is current.
  The login needs the PVEAuditor role on /; Proxmox leaves out what a login may not see.
- Topology ▸ Edit device has "Back up over" and "Backup login" for an SNMP device, as the Devices dialog does.

### Fixed
- A poll wrote to a list it shared with the snapshot before, which could be on its way to the second node at that moment.
  Go can stop a program for that.

### Verified
- Driver and poll tests; the tab looked at in Chrome on a real daemon against a stand-in Proxmox.

### Not verified
- Not run against a real Proxmox.

## [v226] - 2026-12-08 — devices going "not yet known" on the map: nodes answered too slowly, and copies were never delivered

### Fixed
- A node asked for its devices' state re-read every snapshot and 6 hours of samples of each (parsing the whole day's files)
  before answering, which on a large gateway took longer than the 4 s it is given. Its devices then showed as not yet known.
  Snapshots are now kept in short form and re-read only when they change, the dashboard's figures are worked out in the
  background (at most once a minute), and a sample outside the time asked for is passed over without being parsed.
- The copies a node hands the second node went in one message. Over 8 MB it was refused, kept, and grew: the second node
  never got them. They now go in as many messages as needed, and a failure is logged.

### Verified
- 60 devices of 100 ports with a day of samples: answering another node 11.1 s before, 0.06 s now.
- Tests for the message splitting, the short snapshots, the background figures and the line times.

### Not verified
- Not run on a cluster. The 8 MB refusal is worked out from the code and the table sizes; the old code did not log it.

## [v225] - 2026-12-08 — a device with alerts opens as fast as any other

### Fixed
- A device with alerts opens on its Alerts tab, which showed "Loading…" until every node had answered (up to 4 s for a slow
  one). It now shows the last answer at once and updates when the nodes reply.

### Verified
- On a single node in Chrome with alert answers delayed 4 s: table after 4.04 s before, 0.12 s now.

### Not verified
- Not timed on a cluster.

## [v224] - 2026-12-08 — AOS-CX: a BGP peer group is not a session

### Fixed
- AOS-CX lists BGP peer groups in the neighbor table beside the neighbors. They were read as sessions, shown as idle and
  alerted "Routing session down" (e.g. a group named spine-RR). Entries marked as a peer group are now left out.
- An alert still open after a restart never cleared if its subject was no longer reported. It now clears, no sooner than
  10 minutes after the start.

### Verified
- Tests for both; the switches' raw answers carry the is_peer_group flag used.

### Not verified
- Not run against a switch with a peer group.

## [v223] - 2026-12-08 — Polling tab: metrics for each device

### Changed
- Every device has a Polling tab: polls in the range, percent answered and with every read ok, no answer, started late, average / 95th percentile / slowest poll time, charts of poll time and polls answered, and what each read took the last time it ran.
- Failed polls are now kept in a device's history (only that they failed and how long they took). Rates, health charts, the dashboard and billing leave them out, as before.

### Verified
- Tests of the statistics, of failed polls being kept and left out of the rates, and of the read times; the tab in Chrome on a running indir; gofmt, build, vet, tests (race, CGO off) and five architectures.

### Not verified
- Not run on a cluster with real devices.

## [v222] - 2026-12-08 — Imports are not tagged; long tags fit

### Changed
- Imported devices are given no tags. The import filter still matches site= and os=. Devices imported before keep theirs (Configure ▸ Devices ▸ Tags ▸ right-click ▸ Remove from every device).

### Fixed
- A tag wider than its box made the device dialog scroll sideways, cutting off its left side. A long tag wraps now.
- The same tag no longer spills over the next column on Configure ▸ Devices.
- The import filter's site= has no coordinates from the Observium location.

### Verified
- The dialog with that tag in Chrome; unit test of the site tag; gofmt, build, vet, tests (race, CGO off) and five architectures.

## [v221] - 2026-12-08 — Pick which devices to import

### Changed
- The list in Import devices takes Ctrl-click and Shift-click. Import adds the picked devices, or all that is listed when none is picked; the button shows how many. Skipped devices are folded under the filter.

### Verified
- Click, Ctrl-click, Shift-click and the filter in Chrome, with what is sent to the server checked; gofmt, build, vet, tests (race, CGO off) and five architectures.

### Not verified
- Not run against a real Observium server.

## [v220] - 2026-12-08 — Import devices from the Topology menu

### Changed
- The Filter box of Import devices is below the list.

### Fixed
- Right-click ▸ Import devices on a device in Topology did nothing (a script error). It opens the same dialog as on the Devices page.
- The dialog's list and gateway boxes had styles the browser refused (Content-Security-Policy); they are in style.css now.

### Verified
- Both menus clicked in Chrome against a running indir, importing 400 devices from a stand-in Observium; gofmt, build, vet, tests (race, CGO off) and five architectures.

### Not verified
- Not run against a real Observium server.

## [v219] - 2026-12-08 — Observium (and the other import servers) in the Platform list

### Fixed
- Observium, IP Fabric, Centreon, Panorama, Proxmox VE, Proxmox Datacenter Manager, vCenter, Aruba Fabric Composer, Unimus and Device42 were not in the Platform list, so such a server could not be added in the GUI and Import devices (v217) could not be reached.

### Verified
- A test that every import server is in the list; adding an Observium device and opening its right-click menu in Chrome; gofmt, build, vet, tests (race, CGO off) and five architectures.

### Not verified
- Not run against a real Observium server.

## [v218] - 2026-12-08 — Filter what is imported

### Changed
- Import devices has a Filter box (name, address, platform, site=, os=; space is and, OR, !). The button says how many it will import, and only those are added.
- Devices imported from Observium are tagged os=NAME.

### Verified
- Unit test of adding only the named devices; the filter in Chrome; gofmt, build, vet, tests (race, CGO off) and five architectures.

### Not verified
- Not run against a real Observium server.

## [v217] - 2026-12-08 — Import devices from Observium and the other servers

### Changed
- Right-click an Observium (or IP Fabric, Centreon, Panorama, Proxmox, vCenter, Proxmox Datacenter Manager, Aruba Fabric Composer, Unimus, Device42) device ▸ Import devices, on the Devices page or in Topology. It lists what would be added, takes an SNMP login and the gateways, and imports. The import code was here but nothing called it.
- From Observium, a system with no driver of its own is added as SNMP (it was skipped), linux as Linux, and a device disabled in Observium is left out.

### Verified
- Unit tests of the mapping (against a stand-in Observium) and of adding to the configuration; the dialog in Chrome; gofmt, build, vet, tests (race, CGO off) and five architectures.

### Not verified
- Not run against a real Observium server.

## [v216] - 2026-12-08 — Technitium inventory: Role, Status, IP address

### Changed
- A Technitium device's Inventory shows Class, Name, Role, Status, IP address and Model. The Description column is split into the middle three; Serial, Hardware, Firmware and Software are gone. A server that is unreachable shows red.

### Verified
- Unit test of the three fields; the tab rendered in Chrome; gofmt, build, vet, tests (race, CGO off) and five architectures.

### Not verified
- Not run against a real Technitium cluster. The new columns appear once the inventory is read again (at a restart of indir).

## [v215] - 2026-12-08 — Every polling node is shown; Latency first on a DNS check

### Changed
- DNS check: Latency is the first tab and the one it opens on; the Configs tab is gone.

### Fixed
- A device on several gateways is polled by a node of each, but its page named only one. It now lists them all (Polling Nodes), and for ping and DNS checks the Latency tab shows each node's state, round trip and detail.

### Verified
- Go test: a device on four two-node gateways gets one poller at each. Chrome with a mock API. gofmt, vet, tests with the race detector and with cgo off, builds for amd64, arm64, arm, 386 and riscv64.

### Not verified
- On the cluster.

## [v214] - 2026-12-08 — Meraki devices that are alerting raise an alert

### Changed
- New alert rule "Meraki device alerting" (warning, after 2 minutes, on by default), beside "Meraki device offline". Starting to alert is also an event, and the Inventory tab's Status shows it in the warning colour.

### Verified
- Alert states and events in Go tests. gofmt, vet, tests with the race detector and with cgo off, builds for amd64, arm64, arm, 386 and riscv64.

### Not verified
- Against a real Meraki organization.

## [v213] - 2026-12-08 — DNS check device; Meraki devices up/down

### Changed
- New platform **DNS check**: Server, Question, Record type and Expected answer. No login, port 53. Down when there is no reply or the answer differs; Latency tab.
- Meraki: device statuses are read on every poll. A device that goes offline is an event and a "Meraki device offline" alert (critical, after 2 minutes, on by default); the Inventory tab's Status is that reading.
- A device option with spaces is written in quotes (expect="v=spf1 -all").

### Verified
- DNS check against a test server; both features in Go tests; the DNS form and Meraki inventory in Chrome with a mock API. gofmt, vet, tests with the race detector and with cgo off, builds for amd64, arm64, arm, 386 and riscv64.

### Not verified
- Against a real DNS server or Meraki organization. Meraki statuses are the first 1000 devices of an organization.

## [v212] - 2026-12-08 — Meraki inventory: site and address columns

### Changed
- Meraki organization, Inventory tab: columns are now Site, Name, Status, IP address, Public IP, MAC address, Model, Serial, Firmware (and Tags when any device has them). Class, Description and the empty Hardware and Software columns are gone there. The download has the same columns.

### Verified
- Chrome with a mock API. gofmt, vet, tests with the race detector and with cgo off, builds for amd64, arm64, arm, 386 and riscv64. TestSessionHoldsOnEveryNode failed once with cgo off (a timing race in sign-in sharing, not touched here) and passed on the reruns.

### Not verified
- Against a real Meraki organization.

## [v211] - 2026-12-08 — Pages no longer stay blank when replies are slow

### Fixed
- Devices (list and device page), Events, Bandwidth, Dashboard and MCP usage stayed blank, or stopped updating, when a reply took more than 2 seconds: the page asked again every 2 seconds and threw away every reply but the newest. A troubleshooting bundle showed one device page asked 72 times, each reply taking up to 156 seconds. A refresh now waits for the one before it; the sidebar and alert refreshes do too.

### Verified
- Chrome with a mock server answering after 6 seconds: v210 drew neither the device list nor a device page in 30 seconds; v211 drew both.
- gofmt, vet, tests with the race detector and with cgo off, builds for amd64, arm64, arm, 386 and riscv64.

### Not verified
- On the cluster. Why one reply is slow to reach the browser (size or link) is not measured; the server's own work took about 1 second.

## [v210] - 2026-12-07 — A second click closes a configuration

### Fixed
- Device ▸ Configs: clicking the open version again read it again, so it blinked shut and reopened. It now closes.

### Changed
- Devices says "Loading…" until the list arrives, instead of showing an empty page.

### Verified
- gofmt, build, vet and race tests pass; cross-builds for amd64, arm64, arm, 386, riscv64. With CGO off, the root package failed once in a test not identified from the output kept, then passed three times.
- In Chrome against made-up data: click opens, second click closes, third opens; a closed one stays closed after a redraw; Devices shows "Loading…" while the list is on its way.

## [v209] - 2026-12-07 — Technitium's cluster servers in the inventory

### Changed
- The Inventory tab of a Technitium DNS server lists the servers of its cluster: name, primary or secondary, state, address and version. It is read with the other inventory (every 6 hours by default).
- The user or token needs Administration: View for it; without it the device shows the error.

### Verified
- gofmt, build, vet, race and CGO-off tests pass; cross-builds for amd64, arm64, arm, 386, riscv64.
- New test: a two-server cluster and a lone server, from a stand-in.

### Not verified
- No real Technitium cluster: the answer in the test follows Technitium's API documentation.

## [v208] - 2026-12-07 — Technitium DNS can be added and shows its query counts

### Changed
- **Technitium DNS** is in the platform list (port 53443). indir had the driver, but the list did not offer it.
- Its Health tab shows DNS counts for the last hour and day (queries, failures, blocked, clients, zones, cache), which were read and not shown.
- The Health tab draws no empty "CPU and memory" chart for a device that reports neither.

### Verified
- gofmt, build, vet, race and CGO-off tests pass; cross-builds for amd64, arm64, arm, 386, riscv64.
- The device page rendered in Chrome against made-up data: no script errors, the DNS table shows, the platform is listed with port 53443.

### Not verified
- No real Technitium server: the counts in the page test are made up, with the field names of Technitium's API documentation.

## [v207] - 2026-12-07 — Infoblox CPU, memory, disk and temperatures

### Fixed
- An Infoblox had no CPU, memory, disk or temperature figures. WAPI gives them as text in each node's status list, which indir read for the state only. The numbers are now read out of it; CPU is the busiest node's.
- A file system known only by its percentage now gets a history chart.

### Verified
- gofmt, build, vet, race and CGO-off tests pass; cross-builds for amd64, arm64, arm, 386, riscv64.
- New test: CPU, memory, disk, temperature and fan speed are read from a stand-in appliance.

### Not verified
- No real Infoblox was read: the wording of the descriptions in the test is assumed. Infoblox's documentation names the entries but shows no samples of these.

## [v206] - 2026-12-07 — CodeQL alert: no hash of the backup logins

### Changed
- To see whether the list for ConfigDirector had changed, indir hashed it, logins included, with SHA-256 (alert #11). It now keeps the last list sent and compares it. The copy is in memory only, where the logins already are. What is sent and when is unchanged.

### Verified
- `gofmt -l .`, `go build`, `go vet ./...`, `go test -race -count=1 ./...`, `CGO_ENABLED=0` vet and test, cross-compiles for linux amd64, arm64, arm, 386 and riscv64 (cgo off, so the PAM stub). The existing push test covers the first send, no resend when unchanged and a resend after a password change.

### Not verified
- CodeQL was not run here: whether GitHub closes the alert on the next scan is not confirmed. No send to a real ConfigDirector.

## [v205] - 2026-12-06 — Pause and Resume a device from Devices

- Right-click a device in the Devices list: **Pause** (or **Resume** when it is paused). The page of a device has the same button beside Edit. A paused device is the one marked disabled in Configure ▸ Devices: never contacted, shown as Off, and not sent to ConfigDirector for backups.

## [v204] - 2026-12-06 — an ArubaOS-CX switch with a busy CPU says which process is using it

- While the CPU of a CX is at 40% or more, the poll also reads the switch's own processes (its daemons: restd is the REST API that indir talks to, bgpd, and so on) and the Health tab lists the six busiest under Power, fans and sensors, as kind "process" with their CPU percent. When the CPU is calmer the switch is not asked. If the switch refuses the read, or the path is not the one the software release uses, Health says so ("the switch's processes could not be read: ...") instead of staying silent.
- Why: v203 asked the switch far less, but a CX stayed at about 50% CPU for 15 to 20 minutes at a time, with quiet periods between, which does not follow the 60 s poll. This shows whether the load is the REST API (indir or another reader) or something inside the switch.

## [v203] - 2026-12-06 — a poll asks an ArubaOS-CX switch far less

- The resources read of a CX (CPU, memory, fans, temperatures, power supplies) asked every subsystem for its fans, sensors and power supplies, status and statistics each, some sixty requests every poll. It now does that read in full every 5 minutes; the polls in between read only the subsystem that has the CPU and memory, two requests, and keep the sensors of the full read.
- The configuration table of the interfaces (descriptions, addresses, VLANs) is kept for 5 minutes between polls instead of being read every poll. A change made through indir drops it at once; a change made at the switch shows within 5 minutes. The status and the counters are still read every poll.
- The switch is still logged in to and out of at every poll; that was not changed.

## [v202] - 2026-12-06 — a busy ArubaOS-CX switch no longer uses up the poll

- A read that an ArubaOS-CX switch refused with 429 ("bulk request limit reached": someone else has a read of that kind running) was asked again up to six times with pauses of 3, 6, 9, 12 and 15 s, 45 s in all. On nbuchcoreswi03 that was the whole 48 s poll: the BFD read ended as "no answer within the poll's time limit" and the poll took 48 s of its 60. It is now asked three times with pauses of 3 and 6 s, and a read that is still refused is given up as that read's own failure, so the other routing reads of the poll are kept.
- This does not say who the other reader is. If nbuchcoreswi03 keeps refusing, something else is reading its BFD sessions at the same time (another poller, a person, a second indir that polls it).

## [v201] - 2026-12-06 — a device opens on Health

- On a device page the Health tab is now the first, before Interfaces, and it is the one a device opens on (a device with open alerts still opens on Alerts).

## [v200] - 2026-12-06 — every request of the GUI is timed, and the timings are in the troubleshooting bundle

- Each API request is timed with its steps: the call to each node (and how long it took or why it failed), the node's own answer, the relay to another node, the part of a device page that reads the configuration. The newest 400 are kept in memory and are in the bundle as `indir/request-timings.json` (time, method, path with the device and range, status, milliseconds, whether another node relayed it, and the steps).
- A request that takes 3 s or longer is also logged as a warning with its steps ("web: slow request GET /api/nms/device?name=… took 41s; steps: node lbuchindir02 snap: …").
- Values other than device, range, kind, node and tab are not recorded, only the parameter names.
- To find a slow device page: open it, collect a troubleshooting bundle, and read `request-timings.json` on the node you were signed in to (and on the node it relayed to).

## [v199] - 2026-12-06 — a device opens faster in a cluster of eight nodes

- Opening a device asked the nodes for its snapshot and then, one after the other, for its last samples, and the samples (and so every chart) waited for the slowest of the eight nodes. The rates are now asked at the same time as the snapshot, and the samples are asked like the snapshot is: once the node that polls the device (or its copy) has answered, the others have three seconds to add theirs and the page goes on.
- The troubleshooting bundle of 2026-12-06 showed no node down and no poll longer than 7 s, so the wait was these sequential cluster calls, not the devices.

## [v198] - 2026-12-06 — which tags are backed up is a setting

- Configure ▸ Devices ▸ Checks has **Backup tags**: the list of tags that mark a device to be backed up by ConfigDirector. A device with any of them is. Empty keeps the old behaviour (the one tag `backup`). The tag box of the device form offers these tags.

## [v197] - 2026-12-05 — Configs reads backups named by date and time

- ConfigDirector v29 names a backup `2026-12-05-163857`: the Configs tab (read, Diff) takes that, and the older names, and shows the time of each from the list.

## [v196] - 2026-12-05 — v195, formatted

- No change in behavior: one test file of v195 was not formatted.

## [v195] - 2026-12-05 — an SNMP device can be backed up over SSH

- **Add or Edit device, for an SNMP device (platform `ios`): "Back up over" and "Backup login".** SNMP cannot read a configuration, so the device says how else: a ConfigDirector platform (Cisco IOS or IOS XE over SSH, NX-OS, EOS, Aruba CX, Junos, FortiOS, PAN-OS, BIG-IP) and a login made in Configure ▸ Devices. With the tag `backup`, the device is polled over SNMP as before and sent to ConfigDirector as that platform, with that login, on the same address (the SNMP port and community are not sent). They are kept as the options `backup_platform` and `backup_login`.

## [v194] - 2026-12-05 — Backup in the device menu

- **Right-click a device ▸ Backup** (Devices, the table and the cards, and the Topology map) has the ConfigDirector that holds the device back it up now, and says what came of it: a new version stored, no change, or why it failed. The ConfigDirector on the device's gateway is asked first. Not offered to a read-only account; the MCP key of the ConfigDirector's login must be read-write, as for the tag `backup`.

## [v193] - 2026-12-05 — the Configs tab lists the last five backups

- **Device ▸ Configs** lists the last five backups of the device. Click one to read it; Ctrl or Shift click several and right-click ▸ **Diff** to see what changed between them, oldest to newest. The tick boxes, the View buttons and the time stamp and context options are gone (time stamps and counters are hidden, three lines of context).

## [v192] - 2026-12-05 — tags are pills

- **The Tags box of the device dialog (Edit, Duplicate, Add; and the form on the Topology page) is a row of pills**: type a tag and press a space, a comma or Enter, the × on a pill takes it away, Backspace in the empty box takes the last one back. The tags already in use are offered while typing, and `backup` always is.
- **A device of platform `ios` is not sent to ConfigDirector** (v191) even when it has the tag `backup`: in indir that platform is the SNMP driver for any vendor, whose login is a community, and ConfigDirector's `ios` is Cisco IOS over SSH. Back these devices up by adding them with the platform of their CLI or API (`iosxe`, `nxos`, `eos`, …) and a login that is a user and a password.

## [v191] - 2026-12-05 — ConfigDirector backs up the devices tagged `backup`, with nothing set up in it

- **Every ConfigDirector in the inventory (platform `cfgdir`) is told which devices to back up: the enabled devices that have the tag `backup`**, with the logins they use (user, password, key or token, under the names they have here). It is sent when the ConfigDirector is added, within ten minutes of a change to a device, its tag or its login, and again every hour. Nothing has to be added in ConfigDirector: no devices, no indir address, no key for indir. Devices of the director platforms (`cfgdir`, `flowdir`, `logdir` and the like) are never sent.
- The MCP key in the ConfigDirector device's login must be a **read-write** one (it was enough for it to read before): the list is sent with the tool `backup_sync`, which ConfigDirector v19 has. An older ConfigDirector, or a read-only key, answers with an error and nothing is changed there.
- The node that polls the ConfigDirector sends, so a cluster sends once. Logins go over the connection that carries the key, TLS, and ConfigDirector keeps them sealed with the backups.

## [v190] - 2026-12-05 — Configs: the ConfigDirector on the device's gateway first

- **The Configs tab asks the ConfigDirectors one at a time, the one on the device's gateway first**, as the Flows and Logs tabs do since v188, and not every one at once. The next is asked only when the one before gave nothing: it is down, or it is on another gateway and holds no version of the device. The ConfigDirector on the device's own gateway is believed even when it holds none yet ("not stored there yet" is its answer). With none on the gateway, they are asked in name order, stopping at the first that holds a version.
- A ConfigDirector that was asked and gave nothing shows its error above the one that answered.

## [v189] - 2026-12-05 — A device's page no longer waits on a slow node

- **A device's page showed "Loading…" for as long as the slowest node of the cluster took** (up to 20 seconds) to answer the question "what is your newest snapshot of this device", although the node that polls it had answered at once. The page now takes the answers as they come: once one node has given a snapshot, the others have two seconds to add theirs, and a node still silent then is listed as not having answered in time (the notice above the page names it). The snapshot of the node that polls the device is still preferred when it arrives in time.
- Seen on a core switch polled from another site, when one of that site's nodes was slow (restarting for an update, or busy). The other questions the page asks (history, events) still wait for every node, as they need what each kept.

## [v188] - 2026-12-05 — Flows and Logs: one collector at a time, the next only when needed

- **The Flows and Logs tabs ask one collector at a time**, not all at once: first the ones on the gateway the device is on, then the others in name order. The next is asked only when the one before gave nothing: it is down (no answer, a refused key, a timeout), or it is on another gateway and does not know the device. A collector that answers in part counts as up, and the collector on the device's own gateway is believed even when it has no flows of the device.
- With no collector on the gateway (or the device on none), they are asked in name order, stopping at the first that knows the device.
- What was asked is shown: a collector that gave nothing appears with its error above the one that answered, and a collector whose gateway is the device's is named above its data.

## [v187] - 2026-12-05 — Flows and Logs: another collector when the one on the gateway is down

- Replaced by v188: v187 asked the collectors of the other gateways all at once, when none on the device's gateway answered.

## [v186] - 2026-12-05 — A device's Flows and Logs come from the collectors on its own gateway

- **The Flows and Logs tabs asked every FlowDirector and LogDirector in the inventory**, one after the other's equal, and showed what each knew of the device. They now ask the ones on a gateway the device is on (a gateway lists its devices, the collectors among them). When none of them is on the device's gateways, or the device is on no gateway, every one is asked as before.
- The collector asked is named above its data whenever the choice was made by gateway, so the page says whose answer it is.
- The Configs tab (ConfigDirector) is unchanged: it still asks every one in the inventory.

## [v185] - 2026-12-05 — One top bar: search, node and Help in a row

- **The "?" Help button is the last item of the top bar**, after the search box and the node picker, instead of floating alone in the corner above them. The row it took by itself is gone, so every page starts one row higher, and the node picker and the Help button end where the page content ends.
- The rule that dropped the node picker below the button in a narrow window is gone with the button's old place.

## [v184] - 2026-12-05 — Every page is as wide as the Devices page

- **All pages are 1500 px wide at most, the width the Devices page had.** The others were 1150 px, with a few widened to 1600 or 1900 px (the flow tables, the MCP page, the device editor); they are all the same now, and so are the top bar and the notices above the page. The node picker drops below the Help button in a window too narrow for both, as before, at a width that fits the wider page.
- The flow pages' tables and the device editor, which had their own wider limits, scroll sideways inside their card where they need more than 1500 px.

## [v183] - 2026-12-05 — Fix: a notice on the Health tab pushed a chart out of sight

- When a node did not answer, the notice "Not every node answered ..." sat in the grid of charts as if it were one, and pushed the last chart (Uptime) onto a row below. The notice now has a row of its own above the charts.

## [v182] - 2026-12-05 — Layer 2 tables: numbers left-aligned

- The VLAN column of the Layer 2 tables is left-aligned, like the other columns.

## [v181] - 2026-12-05 — Layer 2 tables: the full width, equal columns

- v180 made the Layer 2 tables too narrow. They are the whole width of the card again, with columns of equal width.

## [v180] - 2026-12-05 — Layer 2 tables: columns no longer spread across the card

- The MAC address, ARP and VLAN tables on the Layer 2 tab were stretched over the whole width, leaving a wide gap between the MAC address and the VLAN. The columns are now as wide as their contents.

## [v179] - 2026-12-05 — Less load on an ArubaOS-CX switch

- **A poll read the whole interface table of an AOS-CX switch five or six times** (the ports' status and configuration and their counters, then the neighbors, the VLANs and now the layer-2 tables each asked for the status and configuration again). That is a heavy request for the switch's REST service, and a core switch showed CPU peaks that followed the polls. The readers of one poll now share one read of the status and one of the configuration (what was read in the last 20 seconds is used again); the counters are always read afresh, and so is anything a change reads or writes.
- The layer-2 read skips VLANs that are down (no port of them is up, so they have no MAC addresses) and asks for the MAC table of at most 256 VLANs, one request each.
- Not measured on a real switch. If the peaks remain, the next things to look at are the polling interval of the device (Edit ▸ the interval) and which of the medium-poll reads (routes, BFD, neighbors per port) the peaks line up with: the Health graph's peaks against the "Last poll" time and the 5-minute marks will show it.

## [v178] - 2026-12-05 — Fix: the Layer 2 tab stayed hidden after the update

- **The Layer 2 tab stayed missing on devices that got their read in v172-v176** (an IOS-XE switch, an AOS-CX switch). v172 marked every platform without the read as "unsupported" and a poll does not ask again about what is marked, so the mark outlived the update that gave the driver the read.
- "No driver for it" is now worked out again at every poll and kept apart from a device's own answer that it has no such MIBs; that answer is asked again after six hours instead of for good. The old marks clear at the first poll after the update.
- A restart is not needed; the tab appears after the next medium poll of the device.

## [v177] - 2026-12-05 — MAC table of a Cisco switch read over SNMP

- **A Cisco switch read over SNMP showed "The device has no bridge table to read."** (a C9300L, with its ARP table fine). A Cisco switch answers neither Q-BRIDGE-MIB nor the plain BRIDGE-MIB in the default context: it keeps one bridge table per VLAN, behind the community `community@<vlan>` (SNMPv2c) or the context `vlan-<id>` (SNMPv3). When the ordinary tables are empty, indir now reads each VLAN (from the VTP VLAN names, without the legacy 1002-1005) in its own context and joins the tables, the bridge ports mapped to interface names within that VLAN's context.
- A switch that does not answer in a VLAN context costs two timeouts, not one per VLAN: the read stops after the second failure.
- The VLAN contexts must be allowed on the switch: for v3 the user needs access to the `vlan-<id>` contexts (`snmp-server group ... context vlan- match prefix`), and for v2c the community needs no change. Tested against a simulated agent, not a real switch; the table fills after the next medium poll.

## [v176] - 2026-12-05 — Fix: the Devices page failed with "middle is not defined"

- v175's middle-click helper was defined outside the Devices page's own scope, so the page showed "middle is not defined" instead of the list. It is defined where the list is drawn now. Nothing else changed.

## [v175] - 2026-12-05 — Middle click opens a device in a new tab

- **A middle click on a device in the Devices list (the table or the cards) opens that device in a new browser tab.** The tab's address is `#devices/<name>`, so the page can also be bookmarked or sent to a colleague; it opens on the Devices page with that device's page showing.
- An ordinary click is unchanged, and the middle button no longer starts the browser's scroll cursor on a row.

## [v174] - 2026-12-05 — Layer 2 tab for NX-OS, EOS, Junos, FortiOS, PAN-OS and BIG-IP

- **Every driver that reads over an API now reads the Layer 2 tables**, so the tab no longer hides on them (IOS-XE and ArubaOS-CX came in v172 and v173; the SNMP platforms, IOS-XR among them, always had it). Each table is read every 5 minutes:
  - **NX-OS**: VLANs, `show mac address-table`, `show ip arp vrf all` and the IPv6 neighbors.
  - **EOS**: VLANs, `show mac address-table`, `show ip arp vrf all` and `show ipv6 neighbors vrf all`.
  - **Junos**: the switching table (`get-ethernet-switching-table-information`), ARP and IPv6 neighbors. The VLAN list is not read.
  - **FortiOS**: VLANs and the ARP table of every VDOM. A FortiGate in routed mode has no MAC table, and the tab says so.
  - **PAN-OS**: VLANs, the ARP table, and the MAC table where the firewall has interfaces in layer 2 mode.
  - **BIG-IP**: VLANs, the forwarding database per VLAN, ARP and IPv6 neighbors.
- A table a device will not give is named on the tab, and the others still show.
- Not tried on real devices: the key names follow each vendor's documentation, and the entries are found by their leaf names wherever the answer nests them. A table that comes up empty on a real device is the thing to report; the tab fills after the next medium poll.

## [v173] - 2026-12-05 — Layer 2 tab for Cisco IOS-XE

- **The Layer 2 tab was missing on an IOS-XE switch** (a C9200L, say) because that driver, read over RESTCONF, did not read the MAC and ARP tables, and the tab hides itself on a platform that cannot. It now reads the VLANs, the MAC address table (Cisco-IOS-XE-matm-oper) and the ARP table (Cisco-IOS-XE-arp-oper) every 5 minutes. IPv6 neighbors are not read over RESTCONF.
- The entries are found by their leaf names (mac, port, address, hardware) wherever the model nests them, and a table the switch will not give is named on the tab. Not tried on a real switch; the tab appears after the next medium poll.

## [v172] - 2026-12-05 — Layer 2 tab for ArubaOS-CX

- **The Layer 2 tab was empty on an ArubaOS-CX switch** ("Not read yet" for good, "no VLANs") because only the SNMP driver read the MAC, ARP and VLAN tables, and an AOS-CX switch is read over REST. It now reads them over REST every 5 minutes: the VLANs with their ports, each VLAN's MAC table (`/system/vlans/<id>/macs`) and each VRF's neighbor table (IPv4 ARP and IPv6 ND, `/system/vrfs/<vrf>/neighbors`). A table the switch will not give is named on the tab and the others still show.
- **A platform whose driver reads none of these tables now says so** on the tab, instead of "Not read yet".
- The tshoot bundle's raw device answers include the three REST resources, so a wrong key name can be fixed from a real answer.
- From Aruba's REST reference and a stub; not tried on a real switch (the key names mac_addr, from, port, ip_address, mac, state are the ones to check). The tables fill after the next medium poll, not at once.

## [v171] - 2026-12-05 — UPS: battery, power source and load over SNMP

- **A UPS added as an SNMP device now has a Health tab** with its power source, battery charge and runtime left, battery voltage and temperature, input and output voltage, input frequency and output load. It reads the standard UPS-MIB (RFC 1628, which most makers answer) and, for an APC that does not, APC's PowerNet-MIB.
- **"On battery" is a state to be told of**: the power source goes critical when the UPS runs from its battery (APC's test and battery modes too), a low battery is a warning and a depleted or faulty one critical, and an APC that wants its battery replaced is a warning. These are events, count on the Dashboard and raise the existing "Power supply, fan or sensor failed" alert like any failed part, with no new rule to set up.
- A chart of the battery charge and the load is on the Health tab. A UPS has no CPU or memory: they are no longer named as missing.
- From the MIB files (RFC 1628, PowerNet); not tried on a real UPS. Other makers' own MIBs (Eaton, Vertiv, CyberPower) are not read: they answer UPS-MIB for the battery and the source.

## [v170] - 2026-12-05 — Optical transceiver power

- **An Optics list and a chart on the Health tab.** A transceiver's light and temperature (SFP, SFP+, QSFP… in dBm and °C) are no longer mixed with the chassis temperatures: they are listed on their own, with a chart of the **weakest receive power** (eight lines), so a failing fibre or optic shows days before the link drops. The Health tab's temperature chart keeps only the chassis.
- **Where the readings come from (SNMP):** ENTITY-SENSOR-MIB (dBm sensors now have their unit, and any sensor whose name says transceiver, optic, SFP, QSFP, DOM, lane, Rx or Tx power is an optic), and for **Juniper** JUNIPER-DOM-MIB: Rx and Tx power and temperature for every transceiver and lane, each with a state from the limits the transceiver reports itself (below the low alarm or above the high alarm: critical; past a warning limit: warning). An empty cage is left out.
- Not yet: Cisco's per-sensor thresholds (CISCO-ENTITY-SENSOR) give no state, so a Cisco optic shows its readings as "ok" while the sensor says so; the API platforms (IOS-XE, EOS, NX-OS, FortiOS) list transceivers in Inventory only, not their light.
- The readings are kept like the other sensors, so a switch with many optics has more to store.

## [v169] - 2026-12-05 — Junos (REST) Health tab

- **A Junos device read over REST now has a Health tab**: CPU (100 less idle of the master routing engine, else the busiest), memory (the routing engine's buffer use, with its DRAM size), power entry modules, fans and temperatures from the environment information, and the real file systems with their use. Each RPC (`get-route-engine-information`, `get-environment-information`, `get-system-storage`) is read on its own: one a platform does not have is named in the tab, and the others still show.
- The answers' shape is from Junos' documented JSON (the `[{"data": …}]` wrappers, the `junos:celsius` attribute), checked against a simulated device, not a real one. The troubleshooting bundle (`indir/raw-device-answers.json`, renamed from `aoscx-raw.json`) now holds, for each Junos device, the three RPCs as the device answered them (secrets hidden), so a field named differently on your model can be fixed from one bundle.

## [v168] - 2026-12-05 — SNMP: the makers' own MIBs for CPU, memory and the environment

- **Health of SNMP devices that the standard MIBs leave empty.** The SNMP read asks CISCO-PROCESS, HOST-RESOURCES and ENTITY-SENSOR first. Where one of them leaves CPU, memory or the environment empty, the maker's MIB is read, chosen by the enterprise number of sysObjectID (nothing the standard read already found is read twice):
  - **Cisco** (IOS-XR, NX-OS and others): memory pools from CISCO-ENHANCED-MEMPOOL (64-bit columns when a module has them), power supplies and fans from CISCO-ENTITY-FRU-CONTROL (on, off, failed; fan up, down, warning).
  - **Juniper:** the busiest routing engine's CPU and buffer use, and each part's temperature and state (power entry modules, fan trays) from JUNIPER-MIB's operating table.
  - **Fortinet:** CPU, memory (percent, KB capacity), disk (MB) and the hardware sensors with their alarm state, from FORTINET-FORTIGATE-MIB.
  - **F5:** CPU, memory, chassis fans, power supplies and temperatures from F5-BIGIP-SYSTEM-MIB.
- The OIDs and the meaning of each value were taken from the MIB files, and are tested against simulated agents. They have not been tried on real devices. Arista, Palo Alto and ArubaOS-CX are not added: their standard answers (ENTITY-SENSOR, HOST-RESOURCES) are what they report, and their own drivers (API) already read their health.
- Note: a device added with the `junos` (REST) platform has no Health tab; add it as SNMP to get one.

## [v167] - 2026-12-05 — Manufacturer popup, shorter

- The Manufacturer popup is titled just "Manufacturer" and shows the MAC address and the maker's name, without repeating the word.

## [v166] - 2026-12-05 — Manufacturer of a MAC address

- **Right-click a MAC address ▸ Manufacturer** (Layer 2 tab: the MAC table, and the ARP and IPv6 neighbors, which keep Ping, Traceroute, Scan, Lookup and Whois for the IP address). It names the maker from the first three bytes. Addresses that are locally administered (the made-up ones phones and laptops use) are said to have no maker, and group addresses are called that.
- The list is the IEEE's registry of 24-bit assignments as of early 2024, built into the program (350 KB compressed), so nothing is fetched. Assignments since, and the 28- and 36-bit blocks several makers share, are not in it and show as not found.
- `GET /api/oui?mac=` answers the same.

## [v165] - 2026-12-05 — Interface tags; bills by tag

- **Tags on interfaces.** Right-click an interface on a device's Interfaces tab ▸ **Tags…**; the tags show in a new Tags column (and the CSV). Kept with the device in the cluster's inventory (`if_tags`, also settable through the inventory change API).
- **A bill can take a tag** (Configure ▸ Billing ▸ Every interface tagged): every interface with it, on any device, is added to the bill, together with any picked by hand. Tag a new circuit and it is on the bill; untag it and it leaves. History of an interface that left the bill is kept on the nodes but no longer shown in its totals.

## [v164] - 2026-12-05 — Billing: 95th percentile and data-moved reports

- **Configure ▸ Billing and Monitor ▸ Billing.** A bill is a set of interfaces added together and charged by the 95th percentile of five-minute averages or by the data moved, with a fee, a commit or quota, a price for the excess, a currency and a period start day (1–28, UTC). The report shows in, out, billed, included, over and charge per bill, a coverage figure (slots with data against slots in the period), a chart with the billed rate drawn across it and what each interface carried, for this period or any of the last 60; CSV download.
- Each node rolls the samples it holds into five-minute averages (kept 800 days under `billing/`), backfilling up to 35 days when a bill is added; the report merges what the nodes hold. A slot with no data counts for nothing.
- New MCP tool `nms_billing`, API `GET /api/nms/billing`, search and help entries.

## [v163] - 2026-12-05 — Layer 2: MAC address, ARP and VLAN tables

- **A Layer 2 tab on a device** (SNMP platforms): the bridge forwarding table (MAC address, VLAN, port, whether it was learned, static or the device's own), the ARP and IPv6 neighbor table (IP address, MAC address, interface, type, state) and the VLANs with their names and the ports that have each as their native VLAN. Each table has a filter, pages and a CSV download.
- Read from Q-BRIDGE-MIB (BRIDGE-MIB on a device that only has the older one), IP-MIB's ipNetToPhysicalTable for IPv4 and IPv6 (ipNetToMediaTable on an older agent) and the VLAN names of Q-BRIDGE-MIB or Cisco's VTP MIB. Bridge port numbers are turned into interface names through dot1dBasePortIfIndex.
- Read with the medium polls (every few minutes), at most 5000 MAC and 5000 ARP entries kept per device; the tab says how many the whole table has. A failed read is shown on the tab and keeps the last good tables, but does not turn the device amber. A device with none of these MIBs does not get the tab and is not asked again.
- **Search** finds a MAC address in any form (`aa:bb:cc:dd:ee:ff`, `aabb.ccdd.eeff`, `aa-bb-cc-dd-ee-ff`, or a part of one), the IP address behind it, the VLAN by name, and the MAC address behind an IP address, on every device that has it.
- **Assistant (MCP):** `nms_device` has a new part `l2`, with `l2_filter` (words that must all be in a row) and `max_l2`.
- Not tried against a real device: the OIDs follow the MIBs and the tests use an agent written from them. API-based platforms (IOS-XE, NX-OS, EOS, ...) do not have the tab yet. Cisco's per-VLAN BRIDGE-MIB (`community@vlan`) is not read.

## [v162] - 2026-12-04 — re-issue of v161 so the retrying updater can be tested

- No code changes from v161. Upgrading v161 → v162 is the first update built by the updater that retries a killed Go toolchain.

## [v161] - 2026-12-04 — upgrades no longer need a reboot when the Go toolchain gets killed

- A node could fail an update with "go build failed: signal: terminated" a few seconds after the build started, then fail again until it was rebooted (seen on lptxindir01 and lnoidindir02, which build with the snap-packaged Go). The build was being killed from outside indir, and the node simply gave up.
- The updater now retries the build (up to 3 attempts, 3 s apart) when the toolchain dies from a signal; the build cache keeps the work already done, so a retry is cheap. A real compile error or the 10-minute timeout still fails at once.
- The build runs in its own process group, so signals aimed at indir's group no longer reach it.
- A non-snap Go (system or the copy install.sh keeps under /usr/local/share/indir/go) is now preferred over /snap/bin/go.
- The failure message now names the Go binary used.

## [v160] - 2026-12-04 — More room on the Email and Webhooks tabs

The Webhooks tab with no webhooks shows a dashed box for the empty state, with space around it and above the Add webhook button, and the webhook boxes have space above them; the Send test button of the Email tab has space above it. Before, the sentence and the buttons sat against the line under the heading.

## [v159] - 2026-12-04 — Alerts: tabs for Rules, Email and Webhooks, and any number of webhooks

Configure ▸ Alerts is three tabs: **Rules** (with Repeat every), **Email** and **Webhooks**.

**More than one webhook.** The Webhooks tab is a list: each webhook has a name, an address, which alerts it takes (every alert, warnings and critical, or critical only) and its own Send test and Remove, and Add webhook adds another. Every alert is posted to each webhook that takes its severity, so one alert can go to a chat room, a pager and a ticket system at once (a pager that takes only the critical ones, say). A webhook that refuses is logged by its name, and does not hold up the others. The single webhook address of before becomes the first entry of the list the first time the settings are saved; until every node runs this version, a node still on the old one posts to no webhook.

**Certificates.** Each webhook has "Do not check the server's certificate", for a receiver with a self-signed certificate (the connection is still encrypted); mail has the same, and its connection is encrypted by default (STARTTLS or TLS from the start).

**Send test** is on every webhook (it tries what is on the page, before it is saved), on the Email tab (the same), and for all the saved webhooks together; the answer says what was sent, or which webhook or step refused it. The tabs are checked in a browser against the page's own code; the mail and webhook delivery by tests against local servers, including one with a self-signed certificate.

## [v158] - 2026-12-04 — The Email section of Configure ▸ Alerts is laid out like the other forms

The Email section has a heading in the style of the other forms (a small caps title with a line under it and a sentence of what it does) and a shorter hint under Mail server that is no longer cut off.

## [v157] - 2026-12-04 — Alert mail is a designed page

Alert mail is now sent as a page as well as plain text (a mail reader shows whichever it can, and the plain text is the same as before): a coloured band across the top that says what happened (red CRITICAL, amber WARNING, blue INFO, green RESOLVED, or the severity with STILL OPEN for a repeat), the alert's title and what it is about, the message, and the details in a table (the node, the rule, the severity, when it opened, how many times, and for a resolved alert when it closed, how long it lasted and how it was resolved), with the node that sent it at the foot. Only tables and inline styles, so it reads the same in Outlook, Gmail and phones. Everything that comes from an alert is escaped. The first line of the preview in the inbox list is the message.

## [v156] - 2026-12-04 — Alerts can be sent by email

Configure ▸ Alerts has an **Email** section next to the webhook: the SMTP server (a host name, with :port if it is not the usual one), its security (STARTTLS on 587, TLS from the start on 465, or none on 25), an optional user name and password (PLAIN or LOGIN, whichever the server offers), the From address, one or more To addresses, and which alerts to mail (every alert, warnings and critical, or critical only). A mail is sent when an alert opens, when it resolves, and again at the Repeat interval while it stays open, like the webhook; the subject says the severity, the rule's title, what it is about and the node ("[indir] [critical] Node down — lptxindir02 (lphxindir01)"), with RESOLVED or STILL OPEN in front for those, and the body gives the details. The mail goes out from the node that raised the alert, so every node must reach the mail server, one message at a time in the order the alerts came, so a "resolved" never arrives before its "opened". A mail server that is down or refuses is logged once a minute at most, and a queue of 200 waiting mails drops the newest rather than growing.

**Send test** now sends to the webhook and to the mail addresses, and says what it sent. It uses the mail settings as they are on the page, so they can be tried before they are saved; an error names the step the server refused (the login, the sender, an address). The settings are checked when saved (the server, the addresses, the security). Like the device logins, the mail password is kept in the shared settings. "None" sends the password in the clear: it is for a relay on your own network.

## [v155] - 2026-12-03 — A new login can be made in the Add and Edit device dialogs

The Login list of the Add device and Edit device dialogs (Devices page) now ends with "＋ new login". Picking it shows the login's name (empty: the device's name), user name, password and token (for SNMP v2c, the community); the login is made with the device in one save, recorded in the configuration history like any change, and the device uses it. Before, the dialog could only pick a login that already existed, and sent you to Configure ▸ Devices to make one. A name that is taken, a name with characters that cannot be used, or a login with neither password nor token is refused with the reason, and nothing is saved. The password and token are never in the history message or the log. The MCP device tools do not take a login: logins are still made in the GUI only.

## [v154] - 2026-12-03 — A device on several gateways is polled from each of them

A device that more than one gateway lists is now polled by a node of every one of them, each by itself, not once for the whole cluster (8.8.8.8 on phx, ptx, buch and noid is polled from all four). The owner is chosen as before; for each of the device's other gateways the best node of that gateway (by the same rendezvous hashing, never one removed from the gateway or off its subnet) polls it too. A gateway with no node up is skipped, and a device on one gateway is polled once, as before.

What the pages show follows the node you are on (the Node picker in the top bar): the device list, the device page, its graphs, its events and the dashboard take a device's figures from the nodes at the same gateway as the node you are looking from, so from Noida the stats of 8.8.8.8 are noid's, not phx's. When no node of your gateway has anything yet for the device, the newest of the others is shown rather than nothing; from a node at none of the device's gateways, the newest as before. The Events page for all devices still merges every node.

Each polling node raises its own alerts for the device, so a device down at one gateway only is an alert from that gateway, and the extra gateways add that much polling load on the nodes that serve more than one.

## [v153] - 2026-12-03 — The GUI is compressed on its way to the browser

The GUI's answers to a browser are compressed with gzip when the browser says it takes it (every browser does): the page, its scripts and styles (about a megabyte in all) and the JSON of the API. Archives, images, event streams, a range of a file and answers with no body are sent as they are. Nothing to configure.

## [v152] - 2026-12-03 — Node-to-node answers are compressed

The JSON that a node answers another node with (the overview, snapshots, states, events, samples) is sent gzip-compressed when the asking node says it can read it, which Go's HTTP client does on its own, so nothing changes on the asking side, and an older node that does not ask gets the plain text as before. Archives (releases, troubleshooting bundles) are not compressed again. The text compresses to a fraction of its size, which is what matters across the WAN.

## [v151] - 2026-12-03 — Devices and Dashboard from memory

Devices, the Dashboard and the device list no longer wait on the other nodes across the WAN:
- Each node keeps what the other nodes last said of their devices (the light snapshots and the Dashboard's figures, in one "overview" answer instead of two) and refreshes it every 8 s while a page is being looked at (it stops after 3 minutes without one). A page is drawn from that memory, with this node's own devices fresh. A node that has said nothing, or nothing within 20 s, is asked once at that moment (4 s at most); what is older than 90 s is not shown, and the node is listed as not answering.
- The Dashboard asks the cluster once, for the devices and for its figures both (it asked twice, one after the other), and lists a node that did not answer once, not up to three times.
- The browser shows the last Dashboard and the last Devices list at once when you come back to them (up to 10 minutes old) and brings them up to date underneath, so "Gathering the cluster…" shows only the first time.

## [v150] - 2026-12-03 — Devices: pages

The Devices list, as cards and as a table, is shown a page at a time (50 by default; 25, 50, 100 or 250 per page) with first, previous, page number, next and last. The controls appear once there are more than 25 devices. The filter and the tiles narrow the whole list first, so a search finds a device on any page, and a new filter goes back to the first page.

## [v149] - 2026-12-03 — Device Alerts tab: no "N open" line

The line "4 open" above the Alerts card is gone; the card's own header (title, Show closed, download) is all there is.

## [v148] - 2026-12-03 — Fix: updates failing with "go build failed: signal: terminated"

From the tshoot bundle of lptxindir02: its updates failed again and again with "go build failed: signal: terminated" and went through after the node was restarted. The queued update was built under the context of the cluster sync round, which is cut off 40 s after the round starts; a round that had already spent most of that (slow peers, the waits before an update) left the build a few seconds, and the build was killed when the round's time ran out (each failure came 40 s after its round began). The build now has its own time (10 minutes) and no longer ends with the round.

## [v147] - 2026-12-03 — A node that is down is an alert; the device Alerts tab is back

- The "Not every node answered" line is gone from the Dashboard. A cluster node that does not answer the others is now an alert of its own, "Cluster node not answering" (critical, after 1 minute, like the other rules; it can be changed or switched off under Configure ▸ Alerts). One node reports it for the cluster: the first node, by address, that answers, so that three live nodes do not raise the same alert three times.
- Fix: the Alerts tab of a device showed only "4 open" and no table. A closing bracket in the v143/v144 change ended the page's call early, so the card was never added.

## [v146] - 2026-12-03 — A node that is down is not waited for at all

v145 still waited up to ~10 s on the first load after a node went down. Now the pages ask the cluster's own status round first: a node that round could not reach is skipped at once (shown as "not reachable"), the proxy refuses it at once, and the wait for any other node is 4 s (2 s for one that failed lately).

## [v145] - 2026-12-03 — A node that is down no longer holds the Dashboard, Devices or Alerts

Rebooting one node left "Gathering the cluster…" on the Dashboard of another for a long time: the pages asked every node and waited on the one that was down (up to the 20 s query timeout twice over, and 90 s through the proxy for the alerts). Now the pages that show the present (Dashboard, Devices) wait on a node 8 s at most, and a node that failed to answer in the last minute is waited on for 2 s only until it answers again; the alerts of the other nodes are asked with a 6 s limit in the browser. What the live nodes know is shown at once, with the usual "not every node answered" note for the one that is down.

## [v144] - 2026-12-03 — Device Alerts tab: "Show closed" in the card header

"Show closed" sits in the header of the Alerts card (beside the title), not above it; the card stays on screen with "No open alerts for this device." when nothing is open, so the box can still be ticked.

## [v143] - 2026-12-03 — Device Alerts tab: open alerts only

The Alerts tab of a device lists only the open alerts; a "Show closed" box in the card header (off by default) adds the closed ones.

## [v142] - 2026-12-03 — A device opens on the right tab

Opening a device from the list (or from anywhere that does not name a tab) goes to its Alerts tab when it has open alerts that are not silenced, and to Interfaces when it has none. Opening it on a named tab (the global search) still goes to that tab.

## [v141] - 2026-12-03 — Fix: device Alerts tab

The Alerts tab of a device failed with "dur is not defined"; it uses the shared duration helper now.

## [v140] - 2026-12-03 — No Silences card

The Silences card is gone from the Alerts page. A silence is written to the log when it is made, with who made it, the alert, how long and until when (and when it is ended); a shut-down BGP neighbor on ArubaOS-CX is read more broadly as "switched off" (shutdown as a boolean or a string, or an admin state of down), and the tshoot bundle now carries the raw bgp_routers answer, so a neighbor that was shut down on purpose and still raises an alert can be checked against what the switch says. A silenced alert still shows in its group, marked silenced, and can be unsilenced from its right-click menu.

## [v139] - 2026-12-03 — Alerts page: one group per device

The alerts list is no longer a seven-column table. Alerts are grouped by device: one line per device (name, how many alerts, a critical and a warning count), opened to one slim line per alert (severity dot, title, what is wrong without the device name repeated, how long). The first line is open while five devices or fewer have alerts, and closed above that; a click on the line changes it. Filter chips (All, Critical, Warning, Silenced) replace the wide table; "Show closed" and "Local time" stay on the right. Right-click an alert for the same menu as before; right-click a device for Acknowledge all, Silence all and Mark all resolved. The node, the count (×N), the start time and the state are in the hover text.

## [v138] - 2026-12-03 — Alerts tab on a device

A device has an Alerts tab after Events: its open alerts first, then the closed ones (the last 200), with severity, message, when it opened, how long it lasted or has been open, and its state (open, acknowledged, silenced, recovering, closed).

## [v137] - 2026-12-03 — Devices page hero matches the dashboard

The ring, caption (HEALTH), colour and headline at the top of Devices are now worked out the same way as on the dashboard: a device that answers but has an open alert counts half (nothing for an unacknowledged critical one), and with open alerts the headline reads "N alerts need attention" with "All N devices answering" beneath it.

## [v136] - 2026-12-03 — Dashboard health ring counts open alerts

The ring read 100% HEALTH beside "8 alerts need attention", because the percentage only counted whether devices answer. A device that answers but has an open alert (not silenced) now counts half, or nothing if the alert is critical and not acknowledged, so the percentage, the colour and the headline agree. The Devices page ring stays a plain "answering" count, as its caption says.

## [v135] - 2026-12-03 — ArubaOS-CX routing table: next hop and interface

The Routing table of an ArubaOS-CX switch now shows the next hop and the interface of each route. The switch lists a route's next hops only as a link to a collection of their own, and asking for them inline makes it busy for minutes and answer 429 to everything else, so they are read one route at a time: connected, local and static routes first, then OSPF, then the rest, shortest prefixes first, a few hundred per read and gently, with a pause of the whole round at the first 429. What was read is kept while the route stays the same (its age, source, distance and metric), so a large table fills in over a few medium polls and afterwards costs next to nothing. The poller reads the routes again at each medium poll until every route has its next hops.

## [v134] - 2026-12-03 — ArubaOS-CX routes: no depth 3

From a tshoot bundle: even with v133 the routes read got HTTP 429 ("Route resource bulk request(s) limit reached") for as long as it retried. The switch goes on with a depth-3 read of the routes for minutes after the reader gave up on it, and while it does it answers every other bulk read of the routes with 429; the depth-3 read that v131 to v133 made after the depth-2 one kept the switch in that state.

- The routes are read at depth 2 only (every route with prefix, protocol, distance, metric, VRF, selected). Their next hops and interfaces are not shown for an ArubaOS-CX switch: the switch gives them only at depth 3, or one route at a time.

## [v133] - 2026-12-03 — Routes read on their own time, and again after a failure

From a tshoot bundle: the AOS-CX routes had not been read since before the updates (the table stayed empty), although the switch answers them. The routes were the last read of the slow poll (every 6 hours) and got what the facts and the inventory left of its 90 s; a failure was also not tried again for six hours, and its error was gone by the next poll.

- The routes are read with their own time limit (3 minutes), not the rest of the poll's.
- When the routes have never been read, or the last read failed, they are tried again with each medium poll (every 5 minutes) instead of at the next slow poll.
- The reason of the last failed read is kept with the device (Routing tab: "The routing table could not be read: …") until a read works.
- The tshoot bundle's `nms-snapshots.json` also has each device's last poll time, facts time and routes error.

## [v132] - 2026-12-02 — Code scanning alerts

- The store of the poller only builds a file name from a device name that is one (letters, digits, `.`, `_`, `-`, up to 64, starting with a letter or digit): the series, the snapshots, reads and writes alike.
- A routing address of the SNMP routing MIBs is read octet by octet with a check that each is 0 to 255 (a bad one makes the address unreadable, not a wrapped number).
- The TSIG key file setting must be an absolute path, cleaned, that names a file.
- The certificate diagnostic (Network tools ▸ TLS) asks for TLS 1.2 at least.

## [v131] - 2026-12-02 — ArubaOS-CX routing table

From a tshoot bundle: the switch answered every routes request with HTTP 429 ("Route resource bulk request(s) limit reached" — it allows few bulk reads of the routes at a time), and the answer for depth 3 (with the next hops) is too large to come in time. The driver read both as "nothing there".

- A 429 is now asked again after a pause (3 s, 6 s, … up to 6 times) instead of being taken as no answer, and if it keeps coming the error is shown on the Routing tab.
- The routes are read at depth 2 (every route and its attributes, in one request), then at depth 3 for the next hops and interfaces with the time that is left in the poll; if depth 3 does not come, the routes are shown without next hops.
- The tshoot bundle's AOS-CX answers are fewer, so the bundle does not itself keep the switch busy.

## [v130] - 2026-12-02 — ArubaOS-CX BFD state; the tshoot bundle shows what the devices answer

- **ArubaOS-CX BFD**: the session state is read from `state.session` (the REST schema's state is an object: session, async, echo, remote); sessions were listed as "unknown". The port comes from `src_port` too.
- **Troubleshooting bundle**: `indir/nms-snapshots.json` lists, per device this node polls, the status, the reads that failed, what the platform has no driver for and how many routes and neighbors were kept. `indir/aoscx-raw.json` holds, for each ArubaOS-CX switch, its own answers (routes, RIB, VRFs, BFD) to a few requests, as they came and with secrets hidden, so an empty table can be fixed from the bundle.

## [v129] - 2026-12-02 — Routing tab says why the routing table is empty

- An empty routing table now has a line under it: the error the last read got (in red), or that the table has not been read yet (it is read with the slower polls), or that the device answered and listed no routes. Before, the card only said "Nothing reported" and the error was not shown anywhere on the tab.

## [v128] - 2026-12-02 — ArubaOS-CX routing table: more ways to ask, and say what the switch answered

- The routes of an ArubaOS-CX VRF are asked four ways in turn (depth 3 then 2, each with the status selector and without) until one gives routes, and a route's prefix and source are taken from its key (`10.0.0.0/8,connected`) when the entry does not carry them.
- When no VRF gives a single route, the Routing tab now says so, with what the switch answered to each request (a refusal, or an answer without routes), instead of showing an empty table. If it still shows nothing on your switch, that text says what to fix.

## [v127] - 2026-12-02 — BFD sessions on ArubaOS-CX; FortiOS says why there are none

- **ArubaOS-CX**: BFD sessions are read (`/system/vrfs/<vrf>/bfd_sessions`, status) and shown with the other routing sessions: address, VRF, state, up or down. The field names are read under the spellings the releases may use; not yet confirmed against a live switch, so if a switch shows no BFD sessions or the wrong state, send a tshoot bundle.
- **FortiOS**: the REST API has no BFD monitor (the router monitor answers BGP, OSPF, routes and SD-WAN only; BFD shows only in the CLI), so there is nothing to read. The Routing tab now says that instead of showing no BFD at all.
- **BIG-IP**: the note that its routing sessions are only in imish now covers BFD too.
- Already reporting BFD: Arista EOS, Junos, Linux (FRR), Cisco IOS-XE and NX-OS, PAN-OS, and SNMP devices that have a BFD MIB.

## [v126] - 2026-12-02 — Ports tab: right-click Add / Edit / Delete

- Right-click a port: **Add** (type more ports, they are added to the list), **Edit** (change that port's number), **Delete** (stop testing it). The button above the table still edits the whole list.

## [v125] - 2026-12-02 — Ports tab: click a port for its history

- Click a port on the Ports tab to open its charts under it (as a service's or an interface's): open or not over time, and the connect time. Point at a chart to enlarge it. The history is kept with the device's samples from this version on.

## [v124] - 2026-12-02 — Ports tab: just the numbers

- The Ports tab takes and shows plain port numbers (`22 80 443`); only TCP is tested, so `tcp/` is no longer asked for (it is still accepted).

## [v123] - 2026-12-02 — Ports tab

- New **Ports** tab on a device: choose the TCP ports to test (`tcp/80 tcp/443 tcp/22`, or just the numbers). The node that polls the device tries a connection to each one on every poll and shows open, closed (refused) or timeout, with the connect time. Works for every platform, ping devices included, and whether or not the login works.
- A port that stops answering raises the alert **Port not answering** (warning, on by default, 2 minutes) and an event on the device; it clears and logs again when the port opens. UDP is not offered: a closed UDP port gives no answer to test.
- Stored per device (`port_checks`), replicated with the shared settings, copied by Duplicate on the device list, and shown in the config history.

## [v122] - 2026-12-02 — Session rings in a fixed order

- The Sessions rings are in the order BGP, BFD, OSPF, OSPFv3 (they were alphabetical, which put BFD first).

## [v121] - 2026-12-02 — Session rings side by side

- On the Sessions card the rings (BGP, BFD, …) now have their label under them, so they sit next to each other instead of one under the other in a narrow card.

## [v120] - 2026-12-02 — Sessions card: rings only

- The Sessions card on the Routing tab drops the bar and legend under the rings ("4 established, 2 up, 2 down"): it mixed the states of different protocols (BGP established, BFD up) into one scale. The rings already show each protocol's up/total and how many are down.

## [v119] - 2026-12-02 — Duplicate a device on the topology map

- Right-click a device on the topology map ▸ **Duplicate**: the Add form opens filled with that device's platform, login, port, options, tags, certificate setting and polling, with the name and address empty. The copy is added to the same gateway.

## [v118] - 2026-12-02 — Duplicate a device

- Right-click a device ▸ **Duplicate** opens the Add dialog filled with that device's platform, login, gateways, port, options (watched services included), tags, certificate setting, polling settings and provider rates. Give it a name and an address and save; repeat for each one.

## [v117] - 2026-12-02 — BFD down is a warning

- BFD sessions going down now raise their own rule, **BFD session down**, at severity warning. **Routing session down** (critical) covers BGP, OSPF and OSPFv3 only. If you had changed the severity, silences or notification settings of Routing session down, they do not carry over to BFD: set them on the new rule.

## [v116] - 2026-12-02 — Silenced alerts stay off the dashboard

- The dashboard (health ring, Open alerts tile, device heat map) no longer counts or marks alerts that are silenced. They still show, marked silenced, on Monitor ▸ Alerts.

## [v115] - 2026-12-02 — Provider rate per interface

- An interface can now be given the rate the provider sells on it (e.g. a 1 Gb/s port on a 300 Mb/s down / 100 Mb/s up line). Right-click the interface on the Interfaces tab ▸ **Set provider rate…**, and give download (in) and upload (out) in Mb/s; leave a box empty to use the port speed for that direction, empty both to remove it.
- In use / Out use, the Link use chart, the dashboard's busiest interfaces and the history all use that rate instead of the port speed. The Speed column shows `300 Mb/s ↓ / 100 Mb/s ↑`.
- Stored per device (`link_rates`), replicated with the shared settings, and shown in the config history.

## [v114] - 2026-12-02 — Found it: the Settings page cut every device's watched services down to the first one

The Settings ▸ Devices table has an Options column. It shows a device's options as `services=apache2,chrony,ssh`, and on every save it read the column back by splitting on commas as well as spaces, so `chrony` and `ssh` were taken for options of their own and dropped, and only `services=apache2` was kept. Any save from the Settings page, for any setting (privacy, a login, the Web GUI), wrote that back to every device, which is why the lists shrank "by themselves" and why the history showed *Devices: changed* on unrelated saves. The tshoot bundle shows it: 8 services at 20:36:22, a Settings save at 20:38:27, and the list was `apache2` (the first of them) afterwards.

- The column is now read by white space only, and a value may be up to 500 characters (it was 100, which also dropped long lists). The device form on the Topology page had the same split and the same limit.
- v113's refusal of a list that shrinks and its history detail stay, so that nothing else can do this unnoticed.

## [v113] - 2026-12-02 — Watched services can no longer be dropped by an old page; Infoblox no longer alerts on healthy services

From the tshoot bundle: the history recorded the service changes as "Devices: changed" with no detail, so what took the list from nine services to one could not be read back. It could not be proven from the bundle, but the likely cause is a page (or a node) that still ran the code from before *add_services*/*remove_services*, which sends the whole list it knew and replaces what the device had. So:

- **A list that drops watched services is refused** unless the request says it means to (the *Edit device* dialog does when the Options box is changed). A page from before the change gets "reload the page" and nothing is changed.
- **The config history says what changed in a device:** "observium: services a,b,c → apache2", the fields changed otherwise (address, tags, option names). When services go missing again, the entry shows which save did it and who sent it.
- **Infoblox:** the alert *Power supply, fan or sensor failed* was raised for every service that was *working* (and *inactive* ones: OSPF, OSPF6 switched off). Both are fine now; a service that is failed or in warning still alerts.

If the services vanish again after every node runs v113, the history entry now names the save, and the tshoot will show it.

## [v112] - 2026-12-02 — Infoblox NIOS: the device is the grid

A NIOS device is the grid it is reached through, not only the member whose address it is. Inventory, Health and Interfaces now list every member (Interfaces and Health name each one: *ns1/lan1*, *ns1 DNS*); v111 had narrowed Health to one member. The facts (host name, model, serial) stay the member that answered.

- The **model** is the appliance's hardware type (IB-1526); it showed "PHYSICAL", which is only the kind of platform (that is the description now).
- The **NIOS version** (empty before) is asked of the upgrade status for the physical nodes, then the virtual nodes, then the grid, whichever answers. If it is still empty on your grid, the release does not give it through the API.

## [v111] - 2026-12-02 — Infoblox NIOS: health that reads right

- A service that is *working* was drawn red; it is green now, and an *inactive* one is grey. FAILED and WARNING keep their colours.
- The Health tab listed the services of every member of the grid. It now lists only the member the device is (when the address is one of the members'); a grid address still lists all, each with its member's name.
- A member that is an HA pair gave every service twice under one name; each is now named for its node ("node 1 CPU_USAGE").
- FAN, TEMP and POWER services are sorted as fans, temperatures and power supplies instead of "other"; the rest are services.

## [v110] - 2026-12-02 — Fix: the word "null" at the bottom of the Routing tab

When the device had nothing it could not read, an empty value was handed to the page as text and drawn as "null". It is left out now.

## [v109] - 2026-12-02 — Infoblox NIOS: named in the platform list, and its hardware in the Inventory tab

The Infoblox driver (platform `nios`, read over the WAPI) was already in the daemon but the device dialog listed it only as "nios". It is now **Infoblox NIOS**, and the Inventory tab lists the grid member's model, serial (hardware ID) and NIOS version. Facts, addresses, health (object capacity, each service's state) and the API request were there already. Not tested against a live grid.

## [v108] - 2026-12-02 — Topology: one Paste menu on a gateway

*Paste* ▸ Device (or the number of devices copied) / Anycast address / All anycast addresses, as in netdir, instead of Paste device and Paste anycast as two items.

## [v107] - 2026-12-02 — Topology: Paste anycast on a gateway

Right-click an anycast address ▸ Copy ▸ Anycast address / All anycast addresses, then right-click another gateway ▸ *Paste anycast* ▸ the same two choices. The paste was written but the gateway's menu did not list it. Each choice is greyed with its reason (nothing copied yet, same gateway, already there).

## [v106] - 2026-12-02 — The cluster Members table no longer scrolls sideways

Its last column (a node's error) is 20 rem wide even when empty, which pushed the table past its card. The column is now there only when a node has an error to show.

## [v105] - 2026-12-02 — ArubaOS-CX: the routing table was empty

The routes are read with the status selector now. Without a selector the switch answers a collection's configuration, and the routes are state, so the table came back with nothing in it. If a release refuses the selector the routes are read as before. Inferred from the API, not tested on a live 8360.

## [v104] - 2026-12-02 — The filter and pages in a table header no longer move

The count had a width of its own text and the page buttons came and went, so the filter and the page controls shifted as the content changed. The count now has a fixed width, left of the filter, and the page buttons are always shown (greyed when there is one page).

## [v103] - 2026-12-02 — Devices ▸ All devices (table): an Alerts column, amber for devices with alerts

The alerts moved from beside the name into an Alerts column, which replaces the Detail column (the detail is still the tooltip of the status). A device that answers but has an open alert shows its *Answering* in amber.

## [v102] - 2026-12-02 — Routing tab: the routing table under the neighbors, the BGP paths folded away, a filter and pages in the headers

- The routing table now follows the routing neighbors. The BGP paths (and BGP paths IPv6) are folded away and sit below the other protocol tables.
- The routing table and every long table the device answered in its own shape (the BGP paths among them, over 25 rows) have a filter, a page box and a rows-per-page choice in the card header, like the policy tables.

## [v101] - 2026-12-02 — Devices with an open alert come first on the Device map

They sort with the other devices that have a problem, ahead of the healthy ones, and are always shown, even past the 16.

## [v100] - 2026-12-02 — A device with an open alert is no longer green

A device that answers but has an open alert (not silenced), such as a BGP session down, now shows amber on the dashboard's Device map and on the cards of Devices ▸ All devices, instead of green. Its state word is unchanged.

## [v99] - 2026-12-02 — Tables: a column that repeats an earlier one is left out

In the BGP neighbors table (and any other detail table) a column whose value is the same as an earlier column's in every row, like *Peer ifname or group name* next to *Name*, is no longer shown.

## [v98] - 2026-12-02 — ArubaOS-CX: subsystem names that the switch lists in a different spelling

The 8360 lists its subsystems as "Chassis,1", "Fan tray,1/1", "Line card,1/1", and every read of one of them answered "not on this device", which left Health and Inventory empty. The driver now tries the spellings the REST tree can use (as listed, lower case with underscores, the comma escaped or not) until one is answered, and uses that spelling for the others.

## [v97] - 2026-12-02 — Device cards: the alert pill no longer wraps

On a narrow card the "3 alerts" pill broke onto two lines and squeezed the name to "nphxw…". The pill stays on one line, and the status word (Answering, Not answering) moved from the header to the footer beside the polling node, so the name has the room.

## [v96] - 2026-12-02 — ArubaOS-CX health and inventory, a device list that fits, honest dashboard alerts

- **ArubaOS-CX:** Health and Inventory read each subsystem (and its fans, temperature sensors and power supplies) with the status and statistics selectors together, falling back to the plain path if the switch refuses a selector. CPU and memory (`resource_utilization`) live under statistics on 10.10, which is why Health was empty. Fan speed uses `rpm`. This is inferred from the API layout, not tested on a live 8360: if Health or Inventory is still empty, expand *Not reported* on the Health tab, which lists the switch's own reasons.
- **Devices ▸ All devices (table):** the address, gateways and detail wrap and the cells are tighter, so the table fits its card without a horizontal scroll.
- **Dashboard:** the Open alerts tile and the health card read only this node's alerts, so alerts held by another node (the poller of the device) showed as "all quiet". They now ask every node, like the Alerts page. With open alerts the health card is no longer green and its headline says how many need attention.

## [v95] - 2026-12-02 — Adding a watched service no longer replaces the list

Saving the service picker (and *Delete* in the right-click menu) used to send the whole list as the browser had it, replacing what the device had. If that list was empty or old when the dialog opened, saving one service left only that one. The change now says what to **add** and what to **remove** (`add_services`, `remove_services` in the inventory `change`), and the server applies it to the list the device has at that moment, so the rest are kept. Saving without a change does nothing. The configuration history now records the list before and after (`services a,b → a,b,c`), so a list that changes can be traced.

## [v94] - 2026-12-02 — Fix: the Services tab was blank in v93

v93 read a variable that does not exist in the tab's code, so the Services tab drew nothing. Fixed.

## [v93] - 2026-12-02 — The watched services stay on the Services tab until a poll reads them

The services you watch are saved with the device in the cluster's configuration, so they survive a restart of any node. The Services tab, though, listed only what the last poll had read, so right after adding services (or after reloading the page, or on another node's console) the new ones were missing until the next poll, and could look as if they had vanished. The tab now lists what is configured: a service no poll has read yet is shown with the state *next poll*, and a removed one is gone at once.

## [v92] - 2026-12-02 — No Add device button on the Devices list

The *Add device* button next to the Cards/Table switch is gone. Add is in the right-click menu of the list (and of a device), as before.

## [v91] - 2026-12-02 — Choose the devices of the CPU and memory card

The Dashboard's **CPU and memory** card shows the six busiest devices; *Choose devices…* under it lets you tick which six to show instead (of the devices that report a CPU or memory), and *Automatic* goes back to the busiest. Kept in this browser, apart from the Device map's choice.

## [v90] - 2026-12-02 — Right-click a service: Add, Edit, Delete

On the device's Services tab, right-click a service for **Add** (the picker, to watch more), **Edit** (the same picker, to tick or untick) and **Delete** (stop watching that service). Before, a service could only be removed by unticking it in the picker, which was not obvious.

## [v89] - 2026-12-02 — A device with a watched service down goes amber

When a service you watch on a device is not running, the device's status is **amber** (some reads failed) instead of green, in the Topology, the Dashboard's device map and the Devices list, and its detail says which: `service not running: nginx`. It turns green again when the service runs. It is not an event of its own and does not make the device count as not answering: the alert *Service not running* and the service's event already say so.

## [v88] - 2026-12-02 — A service's chart enlarges when you point at it

The chart under a service on the Services tab now enlarges over the page when you hold the pointer on it, as an interface's charts do.

## [v87] - 2026-12-02 — A Meraki organization's devices and serial numbers are in its Inventory tab

The **Inventory** tab of a Cisco Meraki device that is a whole organization lists every device of the organization with its serial number, model and firmware, and its state, network, addresses, MAC and tags in the description, the way a FortiGate lists its FortiSwitches and FortiAPs. A serial that changes is an event, as for any inventory. A single Meraki device (option `serial`) shows itself. Read with the facts (every few hours, and when you recheck the device).

## [v86] - 2026-12-02 — README rewritten and brought up to date

The README is rewritten and brought up to date (the platforms, service watching, the device page and the dashboard). Entries that described where the code came from are reworded.

## [v85] - 2026-12-02 — A service's chart opens under its row

On the Services tab a click on a service opens its history chart in a row just under it, as an interface's charts open, and a second click closes it (before, the chart was drawn above the table).

## [v84] - 2026-12-02 — The ring on Alerts means something

The ring on the Alerts page was filled by an invented score (one critical alert left it two thirds full). It now shows the share of the open alerts that still need attention (not acknowledged, not silenced): one critical alert and nothing else open is a full ring; when some of the open alerts are acknowledged or silenced the ring is only partly filled; with nothing needing attention it is full and green.

## [v83] - 2026-12-02 — The service and uptime charts: no empty stretch, clear axis

The service chart showed an empty frame with "up, up, up, down, down" on its axis: the hours before the history was kept filled the range, and a service with one or two recorded polls drew no line. The service and uptime charts now start at their first recorded poll (with fewer than two, the chart says it has not enough samples yet), and the service axis reads *running* and *stopped*.

## [v82] - 2026-12-02 — The Uptime chart says when it has nothing yet

On the Health tab the Uptime chart (v79) was left out silently until two polls had recorded the uptime. It now shows a card saying it is collecting (for a device that reports an uptime).

## [v81] - 2026-12-02 — Cisco Meraki: the address fills itself in

In the **Add device** and **Edit device** dialogs, choosing Cisco Meraki fills in `api.meraki.com` (an address you typed is kept, and an empty one is filled when you save). One Meraki device instead of the whole organization: Options `serial=Q2XX-XXXX-XXXX`.

## [v80] - 2026-12-02 — An outage that is still going shows on the charts

A device that stopped answering kept its charts (CPU, memory, uptime, interfaces, services, probes) ending at the last good poll, so nothing looked wrong. The charts now run to the end of the range, and the stretch with no polls is a gap. (While a device does not answer no sample is kept, so a gap is what an outage is.)

## [v79] - 2026-12-02 — An Uptime chart under Health

The device's **Health** tab has an **Uptime** chart: how long the device had been up at each poll, over the chosen range. A sawtooth drop is a restart. Every poll records it (from the last facts read plus the time since); history starts with the first poll after this update. API: `kind=uptime` on `/api/nms/series`.

## [v78] - 2026-12-02 — A history chart for each watched service

Every poll now records whether each watched service was running. On the device's **Services** tab, click a service to see its chart (running or not over the chosen range, like the interface charts). History starts from the first poll after this update. API: `GET /api/nms/series?kind=service&key=<service name>`.

## [v77] - 2026-12-02 — The Dashboard's Device map shows at most 16 devices

The **Device map** no longer grows with the fleet: it shows 16 devices (those with a problem first). When there are more, *Choose devices…* under it lets you tick which ones to show, up to 16, with a filter; *Automatic* goes back to the first 16. The choice is kept in this browser. A device that is down, orphaned or warning is always shown, first, even if you did not choose it (still 16 at most).

## [v76] - 2026-12-02 — Windows (WinRM) driver; a service you add shows at once

**New platform Windows (WinRM)** for Windows servers without SSH: the same PowerShell reads as Windows (SSH) (resources, disks, interfaces, services, SLA), run over WinRM (WS-Management) on HTTPS port 5986. Login `DOMAIN\user`, `user@domain` or a local user, with its password; NTLMv2 by default. Options: `auth=basic` for Basic login, `scheme=http` for port 5985 (only if the host allows unencrypted WinRM). Kerberos is not supported, and NTLM is sent without message sealing, so use HTTPS. Not yet tried against a real Windows host.

**Services tab**: after **Save** in *Choose services to watch*, the services you picked are listed immediately (as the picker read them), and the polled state replaces them as the recheck lands. Before, the tab stayed unchanged until the next poll, which made it look as if nothing was saved.

## [v75] - 2026-12-02 — The services picker: filter under the list, by state too

In the **Services to watch** dialog the filter box is under the list, and it matches the state as well as the name and description: `running`, `inactive`, `failed`, `nginx OR ssh`, `!running` (the usual filter words). A service that is watched and fails raises the alert *Service not running*, since failed is not running.

## [v74] - 2026-12-02 — Add and Delete on the Devices list

**Right-click on the Devices list** now reads: the network tools (Ping, Traceroute, Scan, Lookup, Whois), a line, then **Add**, **Edit**, **Delete**, **Recheck**. **Add** (also a button, *Add device*, in the list's header) opens the device form with the gateways to put it on (the nodes of those gateways poll it); **Delete** asks first and removes the device from the inventory and every gateway (what was polled stays on disk until it ages out). Add, Edit and Delete go through the inventory route, like Configure ▸ Devices, and a read-only session does not see them. A new login is still made in Configure ▸ Devices. Checked: the script's syntax; not driven in a browser.

## [v73] - 2026-12-02 — Choose the services to watch on the device; Edit on the Devices list

**Services are chosen on the device.** A Linux or Windows device has a **Services** tab: **Choose services…** reads the host's own list of services (the node that polls it logs in and lists them; systemd units, or Windows services), shows them with a box each, a filter and their state, and saving writes the watch list (the option `services`, still visible under Options) and polls the device again at once. The tab is there for every Linux and Windows device, also before anything is watched. A watched service that is not running raises the alert *Service not running* and an event, as in v71.

**Right-click ▸ Edit on the Devices list** (cards and table), and an **Edit** button on the device page: the device's name (a rename keeps the history under the old name), platform, address, port, options, tags, certificate check, poll interval, polling node, login and off switch. It saves through the same route and checks as Configure ▸ Devices (validated, kept in the configuration history, copied to the other nodes). A new login is still made in Configure ▸ Devices. The right-click menu also lists Recheck and the network tools, as before.

**Fixed:** the device page did not know the device's platform, so the Latency tab and the hiding of the tabs a ping device cannot use (v70) never took effect; the platform is part of the answer now. Checked: the parsing of systemctl's list (test); the scripts' syntax; not driven in a browser or against a real host.

## [v72] - 2026-12-02 — Devices with alerts come first

**Devices with an alert are at the top of the Devices list**, in the cards and in the table, and carry a pill ("1 alert", "3 alerts": red when one is critical; hover it for the alerts). The alerts are those of every node that are open and not silenced (an acknowledged one still counts); the rest keep their order (cards: by state, then name). Alerts about a node itself, not a device, are not counted. Also: the card's tooltip says "backup node" instead of "a copy is kept on". Checked: the script's syntax; not driven in a browser.

## [v71] - 2026-12-02 — Watch services on Linux and Windows hosts; the ping graph draws

**Services.** Give a Linux (SSH) or Windows device the option `services=sshd,nginx` (Configure ▸ Devices ▸ Options; names separated by commas, no spaces; systemd unit names on Linux, service names such as `Spooler` or `MSSQL$SQLEXPRESS` on Windows). Every poll reads those services: the device page gets a **Services** tab (display name, name, state, how it starts), a service that is not running raises the alert **Service not running** (warning, after 2 minutes; Configure ▸ Alerts), and a service that stops or comes back is an event (kind *service*). A name the host does not know shows as "not found" and alerts too. Linux reads with `systemctl show` as the login user (no sudo needed); Windows with `Get-Service`. A service that exits by design (a oneshot unit) counts as running when systemd says it is active. Not done: watching every automatic service without naming them. Checked: the parsing of systemctl's answer and of the names (tests, including names that carry shell characters, which are refused); not run against a real host.

**The ping graph failed with "key= is the probe's ID".** The series call refused a probe ID without a colon (the IDs of IP SLA and ping-MIB probes have one), so the ping device's graph never drew. The probe named *ping* is accepted. Its tab is now named **Latency** on a ping device.

## [v70] - 2026-12-02 — A latency graph for ping devices; Polling Node and Backup Node

**A ping device has a graph.** The poller kept only whether a ping device answered, so its page was empty. Each poll now records the round trip as a probe named *ping*, and the device page opens on the SLA tab with the Round trip and Loss charts drawn (a one-probe device needs no click). The tabs that cannot hold anything for a ping device (Interfaces, Health, Neighbors, Inventory, Routing, Wireless) are hidden. The graph starts with the next poll; a poll that gets no answer leaves a gap, as before. The latency is the first reply of one ping per poll, so it is a sample, not a continuous measurement.

**Polling Node and Backup Node.** "Polled by" is now **Polling Node** in the device list, the events and the exports, and "Copy kept on" on the device page is **Backup Node** (the other node that holds a copy of what the polling node read).

## [v69] - 2026-12-02 — Drag devices on the topology map again

**Devices can be dragged again on Topology.** The squares of a gateway's devices were always drawn in alphabetical order, so they could not be moved. They now follow the gateway's device list: drag a square to another place and the list is saved in that order (the dashed outline shows where it will land; Escape puts it back). Edit ▸ Arrange sorts the list by name again. Dragging is off while the filter is used or the small squares are shown, because not every device is drawn then. A gateway that was never arranged is now drawn in the order its devices were added until you drag or Arrange it.

## [v68] - 2026-12-02 — Alerts of the whole cluster

**Monitor ▸ Alerts shows the cluster's alerts.** Each node keeps the alerts about itself and the devices it polls, and the page showed only the node you were looking at, so an alert on another node was easy to miss. In a cluster the page (and the red mark in the menu) now asks every node and joins the answers: a **Node** column says which node holds each alert (and each silence), the title says "Alerts of the cluster", and acknowledge, silence, mark resolved and the fixes go to the node that holds the alert. A node that does not answer is named above the list. The Node menu no longer changes this page. Without a cluster nothing changes. Not changed: the alerts are still each node's own (the rules and settings were already shared), so a silence made on one node quiets that node's alert only. Checked by reading the code and syntax checks; the page was not driven in a browser.

## [v67] - 2026-12-02 — Alert and event times in local time or UTC; a real CPU reading for Linux hosts; no false access-point restarts

**"Access point restarted" that did not happen.** Monitor ▸ Events said four access points restarted at once, and none had. The controller (FortiGate) reports each AP's boot time worked out from its uptime, and the value moves by a few seconds between polls (or shifts when the controller loses the AP for a moment); any rise counted as a restart. Now only a boot time that moves forward by a minute or more is a restart (a real one moves it by at least the AP's uptime). Events already recorded stay. If it still reports restarts that did not happen, send the `last_reboot_time_raw` of an AP from two polls (Device ▸ Wireless raw data) and the rule can be tightened on the real numbers.

**Alert times: Local time.** Monitor ▸ Alerts (next to Show closed) and Monitor ▸ Events (beside the filter) have a **Local time** box, on by default: times show in your browser's time zone; off, in UTC (marked "UTC"). One choice for both pages, remembered in the browser. Also: `TestConfigsFindsTheDeviceByNameThenAddress` depended on map order and failed at random; it now runs its cases in order.

**"CPU at 232%" for a Linux host.** The CPU of a Linux device (the "Device CPU busy" alert, the CPU charts, the device page) was its load average divided by its cores, which is not the CPU in use: the load counts tasks waiting for a core or a disk too, and ns1, just rebooted and settling, showed 232% while `top` said 4% busy. A Linux device's CPU is now the share of the time its cores were not idle over one second, read from /proc/stat in the same session (a second more to a poll; iowait counts as idle), at most 100%. The load average (1, 5 and 15 minutes) and the number of cores are kept as details of the device. A host with no /proc/stat falls back to the load per core, at most 100%. The 1 and 5 minute CPU figures of a Linux host, which were the load again, are gone. Samples already stored keep their old figures.

## [v66] - 2026-12-02 — A hole at the same minute in every device's charts; a device's page keeps your place

**The hole in every chart at the same time.** The charts of fw1, pve10 and the other devices all broke at the same minute (05:18), and each chart once an hour or so. The cause is the poller's rhythm: it looks at what is due every 2 s, and set the next poll of a device one interval after the moment the last one *started*, so every poll came up to 2 s later than the interval. A device polled every 60 s was sampled every 61 s or so, while the chart puts a sample on a grid of one slot to 60 s: every half hour or so the samples had drifted a whole slot, one slot stayed empty and the line broke. All devices share the rhythm of the rounds, so they broke at the same moment. Fixed in two places:

- The next poll is due one interval after the time the last one was due, so the polls keep their rhythm (`nextDue`). A poll that was far behind (more than a quarter of the interval: a device that was down, a recheck, a first poll) starts the rhythm again from now. A test runs 200 polls with the poller up to 2 s late and finds the next one due exactly 200 intervals on.
- The chart draws across a slot no poll fell in (up to three in a row, with a value on both sides), which also covers the samples already kept (v64).

The earlier changes of v64 and v65 (polls that missed their ports or a reading, no longer a hole) stay: they cover the holes of devices that really did not answer. I could not see the stored samples (the bundle has none), so that the drift made the holes you screenshotted is the best fit (the same minute for every device, one per hour, one slot wide), not something I measured: if a hole is still there in v66 after an hour of new samples, the samples themselves have a gap and the stored data would tell why.

**The node's uptime on Monitor ▸ Node.** At the right of the range buttons: how long the host has been up and how long indir has run on it ("Up 4d 18h · indir 1d 1h"; from /proc/uptime and the daemon's start). The Node menu of the top bar shows the node you picked; a node that runs an older version shows nothing there until it is upgraded.

**A device's page keeps your place when it refreshes.** The page of a device (Monitor ▸ Devices) was drawn again from scratch every 30 s: the page jumped back to the top, text typed into a filter box was lost, and a tab that fetches its data (Logs, Events, the charts) showed "Loading…" for a moment. A refresh now draws the page aside while the old one stays on screen, swaps it in when it is ready, and puts back the scroll position, what was typed in the filter boxes and the cursor. The list of devices keeps its scroll position across its refresh too.

Verified: the CPU share from two lines of /proc/stat (test, with iowait, idle, all busy, and unusable input) and the Linux resources read (test); the uptime on the Node page against stub data, and the parsing of /proc/uptime (test); the rhythm test above; the late-poll test, which now counts the lateness from the due time (183 s, not 180); a page of a device with 69 interfaces, scrolled to 500 px, refreshed by the poller: still at 500 px, no script errors.

Not verified: that the holes are gone on a live cluster; the typed text and the cursor across a refresh (the code puts them back by position; tried only on the scroll); the Logs, Events and Flows tabs in a browser; a chart zoomed by pointing at it is still closed by a refresh.

## [v65] - 2026-12-02 — No holes in the gauge charts; the poll time limit and the neighbors check are settings

**Holes in the gauge charts.** The CPU, memory, temperature and disk charts (and the probes') had holes at the same places as the traffic charts: a poll that did not get a reading left an empty point, and the line broke there. A gauge is a reading as polled, so a missing reading is now bridged: the line runs straight from the reading before to the one after, as long as they are no more than three polls apart. A longer silence stays a gap.

**Poll timers.** The bundle of indir2 shows switch1 answering "ports: context deadline exceeded" every other poll: its interface table takes longer to walk than a poll of a 60 s interval may take (48 s), the next poll is a slow one with 90 s and passes, and it flaps. How long a poll may take was fixed, and so was how often the neighbors and routing protocols are read. Both can now be set (Configure ▸ Devices ▸ Checks):

- **Poll time limit** (`settings.poll_timeout_s`, 10 to 600 s): how long one poll of a device may take. Empty keeps the automatic limit (80% of the interval, 20 s at least). A device can have its own in the new column "Time limit (s)" of the devices table (`poll_timeout_s`). A slow poll (facts, inventory, routes) still gets 90 s at least, or the limit if that is longer.
- **Neighbors check** (`settings.device_neighbors_min`, 1 to 1440 min, empty is 5): how often neighbors and the routing protocols are read.

The other polling timers were already settings: Poll interval (cluster and per device), Inventory check (facts, inventory and routes), and how long the samples are kept. Not settings, and not changed: how often the poller looks at what is due (2 s), how often the copies are handed to the second nodes (30 s), the wait after a start for the other nodes' answers (30 s), and the 10 s limit on fetching a device's snapshot from another node.

Verified: tests for the gauge bridge (one missed reading, and a stretch that stays a gap) and for the poll limit with and without a set limit; the help covers the new fields and their hints are short (the help tests); go vet; go test passes except TestUpdateBuildApplyAndRollbackGuard, which builds with cgo and fails here only because the PAM headers are missing in this sandbox; builds for amd64, arm64, arm, 386 and riscv64.

Not verified: the charts and the Settings page in a browser; that a longer limit stops switch1's timeouts, which depends on how long its ports read takes; the gaps of a reading that the device never sends (those are real).

## [v64] - 2026-12-02 — No hole in a traffic chart for a poll that missed its ports

A single missing point left a gap in the Traffic, Errors and Discards charts of an interface (both lines broke at the same place), although the data to cover it existed. The troubleshooting bundle of indir2 shows the cause: devices answer "ports: context deadline exceeded" now and then (switch1 46 times, fw1 8, pve11 3, grav1 and grav2 once each in the log), and the poll stores a sample without the interface table. A rate is taken between two polls, so that missing poll cost the chart its own point and the next one, a hole two or three slots wide in the line. Three changes:

- A poll without the interface, or without some of its counters, is now a point of its own. Each counter is read against the last poll that had it, and the average rate over that longer stretch is given to every point the stretch covers (the use of the link too). A stretch longer than three polls is still left empty, and so is a counter that went back (a restart, a cleared counter, a 32-bit wrap). Polls without the interface after its last real point are not kept, since it may be gone for good.
- Polls that land a little late or early can fall two slots apart on the chart's grid and leave a slot nobody filled. Such a slot, up to three in a row with a value on both sides, is now drawn across. A gap the daemon reports (a long silence, a restart) stays a gap.
- The ports timeouts themselves are not changed: switch1 is asked for its ports every 2 minutes in that log and does not answer in time. Raising the time its ports reads may take is a separate step.

Verified: tests for a missed counter, a poll without the ports, and the gap that stays at a shorter limit; the grid change run on a polls-too-late series and on one with a reported gap; go vet passes; go test passes except TestUpdateBuildApplyAndRollbackGuard, which builds with cgo and fails here only because the PAM headers are missing in this sandbox; builds for amd64, arm64, arm, 386 and riscv64.

Not verified: the full go test run on this change; the chart in a browser with your device's data (the bundle has no samples).

## [v63] - 2026-12-02 — Topology: the top box is only a filter

### Changed
- On the topology map the top box is **just a filter** ("Filter devices"): it narrows the devices drawn, with no search results dropping down and Enter doing nothing. On every other page it is the search, as before. Escape clears the filter.

### Verified
- `node --check`; headless-Chrome screenshot with "grav" typed (no dropdown, 3 shapes left).

### Not verified
- In a real browser, moving between the map and other pages with text in the box.

## [v62] - 2026-12-02 — Topology: one box for search and filter, and a finished look

### Changed
- On the topology map the **top Search box also filters the devices drawn** (same words as before, `node=` too); the separate "Filter devices" box is gone. Escape clears both. The cross-device search results still drop down when there are any; "Nothing found" no longer covers the map.
- The map has the dashboard look, with the same layout: a dotted backdrop with the accent line, status-coloured glow on the circle and the squares, rounded squares, softer links, a pill legend. Styling only, nothing moves (the map is redrawn on every poll, so an animation would restart each time).

### Verified
- `node --check`; headless-Chrome screenshots of the map in dark and light mode and with "grav" typed (3 shapes left).

### Not verified
- A real indir with many devices (the small-squares mode), dragging, and a very wide map.

## [v61] - 2026-12-02 — Rings: the arc is always drawn

### Fixed
- v60 could leave a ring with no arc ("100%" in an empty circle) when the first draw of the page was morphed into an element already on screen. The arc now always carries its final value, and the sweep-in is a CSS animation that runs only when the ring is first made, so polls leave it still.

### Verified
- `node --check`; screenshots of Scheduler and Cluster with the arc drawn.

### Not verified
- Across several polls in a real browser (the sweep not repeating).

## [v60] - 2026-12-02 — The rings no longer empty and redraw on every poll

### Fixed
- Every ring made by the page kit (Cluster, Gateways, Alerts, Anycast, Scheduler, Certificate) was emptied and swept in again on each poll: the page is rebuilt and morphed into the one on screen, and the rebuilt ring started empty. A ring now sweeps in only the first time its caption is shown and carries its final value afterwards.

### Verified
- `node --check`; the frames of the second screencast showed the repeat on the Cluster page.

### Not verified
- In a browser after the fix. A ring that shows again after you leave the page and come back no longer sweeps in.

## [v59] - 2026-12-02 — Operate ▸ Node: the ring no longer sweeps on every poll

### Fixed
- The hero on Operate ▸ Node was built again on every poll, so its ring replayed its draw animation every few seconds. It is now drawn again only when the paused state or the scheduled host action changes. The other pages with a ring update in place and were not changed.

### Verified
- `node --check`; the frames of the screencast showed the repeat.

### Not verified
- In a browser after the fix.

## [v58] - 2026-12-02 — Recheck in the device menu

### Added
- **Recheck** at the bottom of a device's Network tools menu on the topology map (under Whois), and at the bottom of the right-click menu of a device in the Devices list. It polls the device again within about 2 seconds, the slow reads too, on whichever node polls it (`POST /api/nms/recheck?name=`). A small message at the bottom of the page says it was queued, or that no node polls the device (paused or unknown).

### Verified
- `TestRecheckQueuesTheOwnersDevice`; `go vet`, `go test ./internal/nms ./internal/web`, `node --check`.

### Not verified
- In a browser, or across a real cluster where the poller is another node.

## [v57] - 2026-12-02 — Every page gets the dashboard look

### Changed
- A shared kit (`webui/app/kit.js`) and CSS give all pages the Dashboard/Devices look: rounded cards with an accent line, tiles with icon, big number and sub line, a ring hero.
- Cards, `.stat` and `.qtile` are restyled globally, so Configure forms, Monitor ▸ Node and MCP usage pick up the look without code changes.
- Hero and/or tiles added to: Alerts, Cluster (Monitor and Operate), Gateways, Events, Anycast (Monitor and Operate), Log, Capture, Operate ▸ Node, Scheduler, History, Upgrade, Users and Certificate.

### Verified
- `node --check` on every script, `go vet`, `go test .` (CGO_ENABLED=0), and screenshots in headless Chrome (dark mode, stubbed API) of most of the changed pages.

### Not verified
- A real indir in a real browser; light mode and narrow screens were not looked at page by page.
- Capture, Operate ▸ Node, Users, Monitor ▸ Node and the Configure pages were not looked at in a screenshot after the change.

## [v56] - 2026-12-02 — Logs: LogDirector's filter box in the Messages bar

### Changed
- The Logs tab has the **one filter box LogDirector has, in the Messages bar** (between the title and the download), in place of the search box and the severity list above the charts. It takes logdir's words (`link down`, `error and not timeout`, `action=deny`) plus `host=sw*`, `program=sshd` and `severity=err` (that severity or worse), as LogDirector's own page does; Enter sends it. `GET /api/nms/logs` takes `host=` and `program=` (wildcards `*`, checked) beside `q=` and `severity=`. A filter that leaves no Messages bar (a refused one) puts the box back on top so it can be changed.

### Verified
- `TestNMSLogs`-style tests of `internal/nms` updated for the new arguments; `go vet`, `go test ./internal/nms ./internal/web ./device`, `node --check`.

### Not verified
- In a real browser or against a real LogDirector with a host or program filter. LogDirector's severity list in the page (the tiles that filter by severity) is not copied: use `severity=`.

## [v55] - 2026-12-02 — Flows, Logs and Configs tabs only where there is a collector

### Changed
- The **Flows**, **Logs** and **Configs** tabs of the device page are shown only when the inventory has an enabled FlowDirector (platform `flowdir`), LogDirector (`logdir`) or ConfigDirector (`cfgdir`) device. Before, the tabs were always there and said what to add. `GET /api/nms/device` carries `collectors` (`flow`, `log`, `cfg`) for it. Configs stays hidden from a read-only account as well.

### Verified
- `TestCollectorKindsFollowTheInventory` (none; cfgdir and logdir configured with flowdir disabled); a jsdom run with only a LogDirector: Logs shown, Flows and Configs not.
- `gofmt`, `go vet`, `go test ./internal/...` (cgo off), `node --check`.

### Not verified
- In a real browser or indir. A page left open on an older version shows the tabs as before until it reloads itself.

## [v54] - 2026-12-02 — Wireless tab: FortiAPs, wireless clients and FortiSwitches

### Added
- **Wireless tab** on the device page of a controller (shown only when the device has any), after Routing. **Access points**: state, location, clients, each radio's channel, busy time and power (coloured by the controller's own health rating, with noise, interfering APs and retries on hover), uptime, firmware and the switch and port it hangs from by LLDP. **Wireless clients**: host name, address, MAC, access point, SSID, band and channel, signal, SNR, rate, bytes received and sent. **Switches** and their ports as the controller answers them. Both tables export to CSV.
- **Events (kind `wireless`)**: an access point or switch that is no longer connected (bad) or is back (ok), restarted, got other firmware, or whose radio moved to another channel.
- FortiOS reads `monitor/wifi/managed_ap`, `wifi/client`, `switch-controller/managed-switch/status` and `port-stats` in every VDOM (each row says which; fw1 keeps its access points in `wifi`, which the tab now shows).
- `device.Wirelesser`; the poll keeps the answer in the snapshot with the other medium-rate reads.

### Verified
- `TestFortiOSWireless` with the shapes fw1 answers (FortiOS 7.6.3: four FortiAPs in VDOM `wifi`, the empty `net` and `root`), `TestWirelessChanges`.
- A jsdom run of the tab with those shapes: the tab appears for a controller and is absent for a device without one; access point, radio, uplink, client, rate and switch cells drawn; a disconnected AP red, a connected one green.
- `gofmt`, `go vet ./...`, `go test` (cgo off), `node --check` of every script.

### Not verified
- **FortiSwitches**: fw1 manages none, so the switch list and `port-stats` were never answered; they are shown as the controller sends them (generic tables) and the change events for switches are untested against a real one. `port-stats` may need a switch name on some releases; if refused it is listed under Not reported.
- Not drawn in a real browser; not run in a real indir.
- Not yet: per-AP history charts, rogue AP lists, and the access points as devices of their own.

## [v53] - 2026-12-01 — Configs tab: a device's backed-up configurations, next to Events

### Added
- **Configs tab on the device page**, right after Events. It shows the configurations of the device that a **ConfigDirector** (cfgdir) cluster has backed up: the versions newest first, two ticked to compare (the two newest to start with), the changed lines in colour with 3, 10 or 20 lines of context, time stamps and counters the device changes by itself hidden or shown, and any version opened as text (paged).
  - **Read/write accounts only.** A read-only account is not offered the tab, and `GET /api/nms/configs`, `/configs/diff` and `/configs/text` answer it 403 whatever the page does.
  - New platform **cfgdir** (Configure ▸ Devices; address of a cfgdir gateway, port 443, an MCP key made there as the login's token), read like LogDirector and FlowDirector. Only its read tools are reachable from here (nodes, topology, `backup_devices`, `backup_versions`, `backup_get`, `backup_diff`); `backup_run` is not, and `device_change_raw` on it is refused.
  - The device is found in cfgdir by its name, then by its address. With no cfgdir in the inventory the tab says how to add one.
  - Configurations arrive through cfgdir's MCP, so secrets are hidden (and public addresses too at the standard privacy level of that key). With the key's privacy level set to **none** in cfgdir, nothing is filtered: none means none (cfgdir change, same day).

### Verified
- `TestCfgdirDriver`, the Configs tests of `internal/nms` (lookup by name and address, "none" says why, argument checks), `TestConfigsRefuseReadOnly`, `TestEveryPlatformIsWritable`.
- `gofmt`, `go vet ./...`, `go test ./...` (cgo off; `TestUpdateBuildApplyAndRollbackGuard` needs the PAM headers and fails here for that reason alone; `TestSessionHoldsOnEveryNode` failed once under load and passes alone), and `node --check` of every script.

### Not verified
- Against a real cfgdir, a real indir or a browser: the tab's page code was syntax-checked but not drawn.
- Choosing versions by Events (the version nearest an event) is not done.

## [v52] - 2026-12-01 — FortiGate: every VDOM, not only root

### Fixed
- **A FortiGate was read in one VDOM only** (the token's own, root), so what lives in another VDOM was missing: the four FortiAPs of fw1 (the wireless controller can be enabled in any VDOM), and the routes, neighbors, interfaces and policies of the others.
  - With no `vdom` option set (or `all`), indir now lists the VDOMs (`/cmdb/system/vdom`, asked again every 5 minutes, root first) and reads each of them. Set `vdom` to a name to read that one only, as before.
  - **Inventory**: the FortiGate, its HA members and its transceivers once; the FortiSwitches and FortiAPs of every VDOM, under the FortiGate.
  - **Routes**: each VDOM's table; a route's VRF is the VDOM name when there are several.
  - **Routing neighbors** (BGP, OSPF) of every VDOM, the VDOM as their VRF. The Routing tab's detail lists the rows of all VDOMs, each marked with its `vdom`; a single object (such as the BGP configuration) is kept once per VDOM, as "config_bgp (dmz)".
  - **Firewall**: the same, for the policies and objects.
  - **Interfaces, ports and VLANs**: the union by name.
- A VDOM the token cannot read is left out, as long as the first one answered. A token that cannot list the VDOMs at all (a VDOM-restricted admin, or an old release) reads its own VDOM, as before.

### Verified
- `TestFortiOSEveryVDOM`: a FortiGate with root and dmz: the four access points of dmz are listed under the FortiGate (which is not listed twice); the routes of each VDOM have its name as VRF; the BGP neighbor of dmz is marked `vdom` dmz and is a peer in VRF dmz.
- `TestFortiOSInventory`, `TestFortiOSInventoryRefused` (a `vdom` option set: that VDOM only) and the other FortiOS tests.
- `gofmt`, `go build`, `go vet ./...`, `go test -race ./...`, and `node --check` of every script.

### Not verified
- On fw1 itself, with its real VDOMs. A FortiGate with many VDOMs takes proportionally more requests per poll (at most 64 VDOMs are read).
- Resources (CPU, memory, sensors) and LLDP neighbors are the box's own and are read once.

## [v51] - 2026-12-01 — FortiOS inventory: access points and switches when the live list is not there, and why

### Fixed
- **A FortiGate's Inventory (fw1) listed only the FortiGate, not its four access points.** The live list of managed access points is the only thing v50 asked for; when it answered an error or nothing, nothing was shown and nothing said why.
  - When the live list of access points (`/monitor/wifi/managed_ap`) or of FortiSwitches (`/monitor/switch-controller/managed-switch/status`) is empty or refused, the **configured** ones are listed instead (`/cmdb/wireless-controller/wtp`, `/cmdb/switch-controller/managed-switch`), with their serial numbers.
  - **A read that is refused or fails is now a row**, "not read: monitor/wifi/managed_ap", with what the FortiGate answered (a token whose admin profile has no Wireless Controller access answers 403). A model without the feature (404) is left out as before.

### Verified
- `TestFortiOSInventoryRefused`: the live list answers 403: the two configured access points are listed, a row says what was refused, and a 404 (no transceiver table) adds none.
- `TestFortiOSInventory` and the checks: `gofmt`, `go build`, `go vet ./...`, `go test -race ./...`, `node --check`.

### Not verified
- On fw1: why the access points were not listed there. The row on the Inventory tab will say. If it is a 403, the API user's admin profile needs read access to Wireless Controller (and Switch Controller for FortiSwitches).

## [v50] - 2026-12-01 — Inventory for FortiOS

### Added
- **The Inventory tab of a FortiGate** (platform fortios) lists:
  - the FortiGate itself: model, serial number and release with its build;
  - the other members of its HA cluster (`/monitor/system/ha-peer`);
  - its transceivers, with vendor, part number, serial number and revision (`/monitor/system/interface/transceivers`);
  - the FortiSwitches it manages, and the FortiAPs, with serial number, release and status.
  - Everything but the FortiGate's own status is optional: a release or model that lacks one of the others lists the rest.
- Searched from the global search box, and a replaced part or new serial number is noticed.

### Verified
- `TestFortiOSInventory`: the FortiGate, its HA peer (not listed twice), a transceiver (an empty row left out), a FortiSwitch and a FortiAP.
- `gofmt`, `go build`, `go vet ./...`, `go test -race ./...`, and `node --check` of every script.

### Not verified
- On a real FortiGate: the field names come from Fortinet's API documentation and the sample answers here. Which of the optional lists a model answers varies; the transceiver table needs FortiOS 7.0 or later.

## [v49] - 2026-12-01 — Inventory for NX-OS, EOS, Junos and AOS-CX

### Added
- **The Inventory tab is filled for the other API platforms too**, as v48 did for IOS-XE:
  - **NX-OS** (`show inventory`): chassis, slots and modules, power supplies, fans and transceivers, with part number, serial number and version.
  - **EOS** (`show inventory`): the system, power supplies, fan trays, cards and transceivers. Empty slots are left out.
  - **Junos** (`get-chassis-inventory`): the chassis, its modules (routing engines, FPCs, power supplies, fans) and their sub-modules (PICs, transceivers), each under its parent.
  - **AOS-CX**: the subsystems (the chassis and any line cards or management modules) with their product information, and each one's power supplies and fans.
- They are searched from the global search box, and a replaced module or changed serial number is noticed.

### Not added
- FortiOS, BIG-IP, PAN-OS and ACI: they have no hardware inventory of this kind to read (their serial number and model are already in the facts).

### Verified
- `TestAPIInventory`: each of the four, from sample answers: the chassis with its model and serial number, modules, power supplies, fans and transceivers; EOS's empty slot left out; Junos sub-modules under their parent.
- `gofmt`, `go build`, `go vet ./...`, `go test -race ./...`, and `node --check` of every script.

### Not verified
- On real devices: the field names are from the vendors' documentation and the sample answers here. A release that names them differently shows fewer fields, or an empty list.

## [v48] - 2026-12-01 — Inventory for IOS-XE

### Fixed
- **A Cisco IOS-XE switch (platform iosxe, RESTCONF) showed "Nothing reported" on its Inventory tab.** Only the SNMP driver (ios) read an inventory. The IOS-XE driver now reads the hardware inventory (`Cisco-IOS-XE-device-hardware-oper`, device-inventory):
  - chassis, each stack member, modules, power supplies, fans and transceivers;
  - with the part number (as Model), serial number, hardware version and description.
- They are also searched from the global search box, and a replaced module or changed serial number is noticed as for SNMP devices.

### Verified
- `TestIOSXEInventory`: a chassis, a power supply and a transceiver are read with their classes, part and serial numbers.
- `gofmt`, `go build`, `go vet ./...`, `go test -race ./...`, and `node --check` of every script.

### Not verified
- On the switch itself (a C9300L): the model must answer on its RESTCONF; an old release without it shows an empty inventory.

## [v47] - 2026-12-01 — The search box just says Search

### Changed
- The search box at the top left now reads "Search" (it read "Search everything: address, route, AS, name, serial…"). Help ▸ Dashboard still says what it finds.

### Verified
- `gofmt`, `go build`, `go vet ./...`, `go test -race ./...`, and `node --check` of every script.

## [v46] - 2026-12-01 — Search everything, from every page

### Added
- **A search box at the top left of every page.** Press / or Ctrl+K (⌘K) to get to it. Results show under it as you type, the best first, each with what it is and where it was found.
  - Click a result, or pick it with ↓ ↑ and press Enter, to go there:
    - the device on the right tab (Interfaces, Neighbors, Routing, Inventory, SLA or Events);
    - the gateway on Topology;
    - the Configure page a setting is on;
    - Monitor ▸ Cluster for a node.
  - The row or field it came from is scrolled to and lit for a moment.
  - The box and its results stay put while the top bar redraws.
- **What it searches**: everything the cluster knows, from every node (`GET /api/search?q=`).
  - Each node searches the devices it polls or keeps a copy of; the node asked merges the answers.
  - **Devices**: name, host name, vendor, model, serial, software, and the inventory as configured (platform, address, tags), polled yet or not.
  - **Interfaces**: name, description, MAC address and addresses. An address also finds the interface whose subnet holds it.
  - **Routes**: prefix, next hop, interface, protocol and VRF.
    - An address finds every route that covers it, the most specific first, with the default route last.
    - A prefix finds the routes inside it.
  - **Routing neighbors** (BGP, OSPF, OSPFv3, BFD): address, router ID, local address, AS numbers, state, interface and VRF. AS65001, "asn 65001" or a bare 65001 finds the BGP sessions with that AS.
  - **The routing protocols as the device answered them**: every value, such as a BGP neighbor's description.
  - **LLDP and CDP neighbors**, **inventory** (components, models, serial numbers), **SLA probes**, and the **last 7 days of events**.
  - **The gateways** (name, addresses, FQDNs, anycast addresses, neighbors), **the nodes** (host names, addresses) and **every value of indir's own configuration**, with the page it is on.
- **How it matches**:
  - Several words must all be found in the same thing.
  - An exact match ranks above a match at the start, which ranks above a match anywhere.
  - At most 25 hits of one kind from one device (a full routing table answers an address with many routes; the most specific are kept) and 200 in all. "Show all" lists more than the first 60.
- **Secrets are never searched or shown**: passwords, tokens, keys, communities, the MCP keys' values, LLDP/SSO secrets, and secret values inside the routing protocols.
- Help ▸ Dashboard says how to use it.

### Verified
- `TestSearchSnapshot`:
  - An address finds the interface on its subnet first, then the routes that cover it, most specific first.
  - A prefix, AS numbers written three ways, an LLDP neighbor, a serial, a probe.
  - Two words together, and a word found nowhere.
  - A value inside the routing protocols is found; a password inside them is not.
- `TestSearchEventsAndCaps`: events, and the cap on a full routing table keeping the most specific route.
- `TestSearchConfig`:
  - A device as configured, and a gateway by its address (opens Topology on it).
  - A login's user name (Configure ▸ Devices), an LDAP server (Web GUI) and an MCP key's name (MCP).
  - None of five secrets is found or shown.
- `TestSearchEndpoint`: refused when not signed in, nothing for one letter, a setting found with its page.
- In headless Chrome, with sample answers:
  - / goes to the box. Typing lists the results with their kinds and places.
  - The box and its open list survive a redraw of the top bar.
  - ↓ then Enter opened core1 on its Routing tab with the route's row lit. No script errors.
- `gofmt`, `go build`, `go vet ./...`, `go test -race ./...`, and `node --check` of every script.

### Not verified
- On the cluster itself, with real devices and a large routing table.

### Not searched
- Devices' running configurations: indir does not read or keep them. It searches what the devices answer: interfaces, routes, neighbors, the routing protocols and the inventory.

## [v45] - 2026-12-01 — Every table sorts by any column

### Added
- **Click any column header to sort the table by it.** Click again to reverse the order, and a third time to return to the table's own order. An arrow shows which way it is sorted; Enter or Space works on a focused header.
  - This is one script (app/sorttable.js) that picks up every table with a header row as it appears. Pages need nothing of their own, and a table added later sorts too.
  - Cells sort as values:
    - Times ("19 s ago" before "3 min ago").
    - Dates.
    - Rates and sizes (900 Mbps before 1.2 Gbps) and percentages.
    - Addresses (10.0.0.9 before 10.0.0.10, IPv4 before IPv6).
    - Names with numbers as numbers (sw2 before sw10).
    - Empty cells ("–") stay last whichever way.
  - The order is kept when the page refreshes the table on its timer. Clicking a sorted row still opens that row's device.
  - A row opened under another, such as an interface's charts, moves with its row. The groups of the alert rules stay as they are, and rows are sorted within each group.
  - The editors of Configure (tables of input fields) are left alone: the order of their rows is the data.
- Help ▸ Devices says so.

### Verified
- In headless Chrome, with sample answers:
  - The Devices table by name (both ways), by Last poll and by Address.
  - The order kept across a redraw that adds a device, with its arrow still on.
  - A third click goes back to the page's order. The first row of a sorted table opens that device.
  - An interface's chart row moves with its interface. Alert-rule groups are sorted within themselves.
  - An editor table is not made sortable. No script errors.
- The value rules: names, "ago" times, percentages, bit rates, IPv4 and IPv6 addresses, dates, and empty cells last in both directions.
- `gofmt`, `go build`, `go vet ./...`, `go test -race ./...`, and `node --check` of every script.

## [v44] - 2026-12-01 — Checks shows only what the poller uses; the Devices table names its gateways

### Changed
- **Devices ▸ Table, Gateways column:** each gateway is shown by its name ("cush"), or by its address when it has none. Before, it showed "gateway 161" unless Configure had been opened first.
  - The page now loads the gateway list itself when it doesn't have one yet.
- **Devices ▸ Table:** the CPU and Memory columns are gone. The cards still show both as bars, and the device's own page still has both, with charts.
- **Active checks, Active facts and Idle checks are gone from Configure ▸ Devices ▸ Checks.**
  - They came from netdir's device health check, which indir does not run. Nothing read them, so changing them did nothing.
  - A configuration that has them still loads and keeps them, so nothing breaks on upgrade or on restoring a backup.
- **Idle facts is now "Inventory check"**: how often the facts, the inventory and the routing table are read (6 h by default). A device is still read again at once when it answers after not answering.
- The help says the same.

### Verified
- In headless Chrome, with sample answers: the table's columns are Status, Name, Platform, Address, Gateways, Polled by, Last poll and Detail. Gateways read "cush", and "cush, 10.9.9.9" for a device on a gateway that has no name. No script errors.
- `gofmt`, `go build`, `go vet ./...`, `go test -race ./...`, and `node --check` of every script.

## [v43] - 2026-12-01 — FlowDirector and LogDirector devices are green; Add device names itself from the address

### Fixed
- **A FlowDirector or LogDirector device was amber**, with "1 of 3 reads failed: interfaces: not supported on this platform".
  - A collector has no interfaces. The poller marked a missing read as unsupported for neighbors, resources, SLA and routing, but not for interfaces, so it counted as a failed read. (v40 said this already worked: it did not.)
  - Interfaces now go the same way: the read is marked unsupported, it isn't asked again, and the device is green when its other reads answer.
  - `TestCollectorWithoutInterfacesIsGreen` checks this. Without the fix it fails with the very message seen on the cluster.
- **Add device with no name gave a puzzling message**, "A name is up to 64 letters, digits…", at the bottom of the form, while the Name field showed only its grey example (core-sw1).
  - When the Name field is empty, it is filled from the host name as you leave the Address field: flowdir.cush.local gives "flowdir". A name you typed is never changed.
  - If the address is an IP address, there is nothing to take the name from. The form then says "Give the device a name (the Name field, at the top)."
  - A name that can't be used is quoted in the message, which also says what a name may hold.
- The Options placeholder shows the SNMP example only for SNMP. Other platforms say "key=value, if the platform needs one".

### Verified
- In headless Chrome, with sample answers:
  - FlowDirector picked and flowdir.cush.local typed: Name became "flowdir".
  - Name emptied and 10.0.0.9 typed: Add device shows the new message.
  - No script errors.
- The name rule: host name to first label, IPv4 and IPv6 give none, leading characters that can't be used are dropped.
- `node --check` of every script, and the full Go checks.

## [v42] - 2026-12-01 — The Devices menu always opens the list of all devices

### Changed
- **Clicking Devices in the side menu always opens the list of all devices.** Before, it reopened the device last looked at.
  - The Dashboard's tiles already went to the list.
  - The list is drawn straight away: the device no longer shows for a moment first.
  - Opening a device from anywhere else (a search, an alert, the topology) still opens that device.

### Verified
- In headless Chrome, with sample answers: open switch1 (the device page shows), then click Devices in the side menu. The list of all devices shows, with no script errors.
- `node --check` of every script, and the full Go checks.

## [v41] - 2026-12-01 — The login hints follow the platform

### Changed
- **Add device ▸ ＋ new login:** the hints under User name, Password and Token now say what each field is for the platform picked, and change when the platform changes. The full text is also in each hint's tooltip.
  - The old hints were the same for every platform, and the Token hint was cut off at "SNMP community/privacy …".
  - SNMP: "SNMPv3: the user. v2c: leave empty.", "SNMPv3: the authentication password.", "v2c: the community. v3: privacy key."
  - FlowDirector and LogDirector: user name and password not used; Token is "An MCP key made on that cluster."
  - Meraki: Token is "The Meraki dashboard API key."
  - Linux and Windows (SSH): the SSH user, its password, or an SSH private key in Token.
  - The other API platforms: the API user and its password, or an API token instead.

### Verified
- Every hint is at most 36 characters, the length of the one that already showed in full. `node --check` of every script, and the full Go checks.

### Not verified
- Not opened in a browser.

## [v40] - 2026-12-01 — FlowDirector and LogDirector can be added as devices

### Fixed
- **flowdir and logdir could not be picked when adding a device**, so the Flows and Logs tabs added in v36 had nothing to read from.
  - The back end accepted both platforms. The Platform list of the Add device form, and of Configure ▸ Devices, did not have them.
  - They are now listed as **FlowDirector (flows)** and **LogDirector (logs)**.
  - Give a gateway address of the cluster (port 443) and a login whose **Token** is an MCP key made there.
  - The collector is polled for its state like any device: facts and resources. It has no interfaces or neighbors, and those reads are marked unsupported rather than failed.
- Help ▸ Configure ▸ Devices ▸ Platform says how to add them and which key to use.

### Verified
- The platform list, as the form builds it, now includes both, in alphabetical order.
- `gofmt`, `go build`, `go vet ./...`, `go test -race ./...`, and `node --check` of every script.

### Not verified
- Not opened in a browser, and not against a live flowdir or logdir.

## [v39] - 2026-12-01 — The cluster no longer splits when the primary's host is renamed

### Fixed
- **The cluster split after the hosts were renamed (mondir1 → indir1, mondir2 → indir2).**
  - The primary moved its own address to the new name. The replica learned the new name as a peer, but went on following "mondir1:11162", which named no member any more.
  - Both nodes then logged "reports primary … promote exactly one node to resolve" every 5 seconds. The replica's settings sync failed with "the primary mondir1:11162 is not a known peer".
  - Now, when a member comes back under a new name with the same node ID and it was the primary, it stays the primary under the new name.
  - A replica that is already stuck repairs itself on the next sync (within seconds of the update), with no promotion needed. This happens only when the address it follows names no member, and a member at the same epoch says it is itself the primary. A real split between two members is still left to the operator.

### Verified
- `TestRenamedPrimaryIsFollowed` covers:
  - The rename carries the primary along.
  - A stuck replica follows the member that claims to be primary.
  - A claim is not followed if it comes from another epoch or from a node that is not a member.
  - A real conflict between two members is not touched.
- `gofmt`, `go build`, `go vet ./...`, `go test -race ./...`, and `node --check` of every script.

### Not verified
- On the renamed cluster itself. The test reproduces its state as the troubleshooting bundle shows it: epoch 43, indir2 following mondir1:11162, and indir1 known by its node ID.

## [v38] - 2026-12-01 — Edit menu order: Gateway, MCP, Arrange

### Changed
- Right-click the gateway circle ▸ **Edit**: the submenu now reads **Gateway, MCP, Arrange**, the same order as netdir. Arrange used to come before MCP.

### Verified
- `gofmt`, `go build`, `go vet ./...`, `go test -race ./...`, and `node --check` of every script.

### Not verified
- The menu was not opened in a browser. Only the order of the menu entries changed.

## [v37] - 2026-12-01 — Renamed to InsightDirector (indir)

### Changed
- **The name**: Monitoring Director (`mondir`) is now **InsightDirector** (`indir`): the binary (`/usr/local/sbin/indir`), the
  Go module, the state and config (`/var/lib/indir/indir.conf`, `indir-web.crt`/`.key`), the socket (`/run/indir/indir.sock`),
  the service (`indir.service`), the PAM service and file (`/etc/pam.d/indir`), the login groups (`indir`, `indir-ro`,
  `indir-users`), the environment variables (`INDIR_*`), the metrics (`indir_*`, and the Grafana dashboard and Prometheus
  alerts in contrib/), the virtual-MAC links (`indirN.M`), the uninstaller (`indir-uninstall`), the GitHub repository the
  updater and get.sh read (`micush/indir`), the GUI's title and the MCP server's name.  The entries below keep the name they
  were released under.
- **Kept, so a cluster can move a node at a time**: the cluster's wire names still say mondir (the join code `mondir-join-v1:`,
  the signed headers `X-Mondir-*`, the signature's context, the nodes' certificate name `mondir-node`, the backup account
  `mondirbackup`), and so do the FRR route-maps and prefix-lists (`MONDIR-IN`, `MONDIR-OUT`, `MONDIR-OSPF-*`,
  `MONDIR-ANYCAST-*`) and the statistics file's format key.  An indir node and a mondir v36 node form one cluster.
- **Upgrading from mondir**: the in-app update of a mondir node cannot cross the rename (it looks for a build called mondir);
  run install.sh (or get.sh) on each node, one at a time.  It carries the mondir install over, once, when
  `/var/lib/mondir/mondir.conf` exists and there is no indir config yet: it stops and disables `mondir.service` (and a mondir
  started by hand), copies `/var/lib/mondir` into `/var/lib/indir` (never over a file that is there) with `mondir*` files
  renamed `indir*`; in the copied config it renames mondir to indir in the login groups and PAM service and nowhere else; it
  adds the members of `mondir`, `mondir-ro` and `mondir-users` to the indir groups; it deletes mondir's virtual-MAC links,
  renames `frr.conf.pre-mondir` to `frr.conf.pre-indir` (so indir-uninstall puts it back) and removes mondir's lldpd file
  (indir writes its own while LLDP is on).  The old directory, binary and unit stay as a backup: `mondir-uninstall --purge`
  removes them and leaves indir alone.  An nmsdir install is still carried over the same way.
- An frr.conf written by mondir is known as the daemon's own: it is not saved as the copy from before indir.

### Added
- A backup made by mondir restores: its magic and product are taken, its files are renamed and its configuration's login
  groups and PAM service say indir, as install.sh does.
- The README's **Upgrading from mondir**.

### Verified
- gofmt, `go vet ./...`, `go test -race ./...` and `node --check` on every script, on the renamed tree.  A new test restores a
  mondir backup (files renamed, the config's groups and PAM service renamed and nothing else, a wrong magic still refused).
- install.sh on this machine (no systemd) over a made-up mondir install (a config, certificate and key, history, the three
  login groups with a member each, frr.conf.pre-mondir, mondir's lldpd file): the state copied and renamed, the config's groups
  and PAM service renamed and nothing else, the members added to indir, indir-ro and indir-users, the FRR copy renamed, the
  lldpd file removed, the old directory kept; the renamed daemon started on the carried-over config; then
  `indir-uninstall --purge`.

### Not verified
- On a machine with systemd, across a live cluster (an indir node next to mondir v36 nodes), or the deletion of mondir's
  virtual-MAC links (links cannot be made in this container).

## [v36] - 2026-12-01 — a device's Flows and Logs, from flowdir and logdir

### Added
- Two tabs on a device, Flows and Logs, filled from the FlowDirector (flowdir) and LogDirector (logdir) clusters of the
  inventory (Configure ▸ Devices, platform flowdir or logdir, an MCP key as the login's token): nothing new to configure.
  - Flows: the device is found among flowdir's exporters by its management address and every address of its interfaces; the
    tab shows its traffic and packets over the range, the top conversations and services, and its interfaces in the flows.
  - Logs: the device is found among logdir's senders by those addresses, or by its name or host name as the sender gives it
    (up to the 4 busiest senders are searched); the tab shows messages over time (errors, warnings, the rest), the counts by
    severity and the busiest programs, and the newest 200 messages, with logdir's search words and a severity to narrow them.
  - When nothing matches, the tab says what it looked for, and how many exporters or senders the key's privacy level hides.
  - `GET /api/nms/flows?device=&range=` and `GET /api/nms/logs?device=&range=&q=&severity=&limit=`; the exporter and sender
    lists are kept for a minute.  The flowdir/logdir driver gains `Read` (a read tool straight, without the tool list first).
- The Devices CSV has the make, model and serial of each device.

### Verified
- Unit tests: matching by address and by name, the disabled collector left out, errors of one report kept beside the others,
  two senders' counts and messages merged, the lists kept, no collector, a hidden address counted.
- In Chrome with sample answers: both tabs, the search and severity sent, the message when no logdir is in the inventory.
  The full checks.

### Not verified
- Against a live flowdir and logdir.

## [v35] - 2026-11-30 — Devices drawn like the Dashboard

### Changed
- Devices (the list) is drawn like the Dashboard: a ring of the share of devices answering (partly answering counts half;
  devices that are off are left out) with how many need attention, and a tile per state (Answering, Partly answering, Not
  answering, No poller); a tile filters the list to its devices, a second click shows them all again.
- The devices are cards, those that need attention first: each in its state's colour (a device that does not answer pulses),
  with its platform and address, CPU and memory as bars, the node that polls it and when, and what failed.  Cards | Table
  switches to the table as it was; the choice is kept in the browser.  Filter, CSV, right-click network tools and opening a
  device work in both.

### Verified
- In Chrome, dark and light, with eight devices in every state: the ring, the tiles, the cards; a tile filters to its
  devices and outlines itself; Table shows the rows; no page errors.  The full checks.

### Not verified
- With the cluster's own devices.

## [v34] - 2026-11-30 — an interface's chart enlarges only when the pointer rests on it

### Changed
- Devices ▸ a device ▸ Interfaces ▸ an interface: a small chart opens large only after the pointer has rested on it for 0.7 s;
  passing over it (or leaving before then) opens nothing.

### Verified
- In Chrome with the real chart code: a pass over a chart and 0.3 s on one open nothing; 0.9 s on one opens it.  The full checks.

## [v33] - 2026-11-30 — interface addresses on every platform, shown and their changes recorded; Devices under the Dashboard

### Added
- Devices ▸ a device ▸ Interfaces has an Addresses column (IPv4 and IPv6, one a line, IPv6 link-local dimmed), and its CSV
  an Addresses column.  The addresses were kept with each poll already; nothing showed them.
- A change of an interface's addresses is an event (Devices ▸ Events, the device's Events tab): "Interface Vlan5 addresses
  10.0.5.1/24 → 10.0.5.2/24", or "→ none".  IPv6 addresses that a driver starts reading on a device that had none (this
  version, on IOS-XE, FortiOS, NX-OS and SNMP devices) are not reported as a change; once a device has IPv6, they are.
- Addresses the drivers left out:
  - IOS-XE: the IPv6 addresses (`ipv6-addrs` of the interfaces model; without their prefix length, as the switch gives them).
  - SNMP (the `ios` platform, every device polled over SNMP): IP-MIB's ipAddressTable, so IPv6 addresses with their prefix
    length, and an IPv4 address the old ipAddrTable leaves out; broadcast addresses left out.
  - FortiOS: the secondary IPv4 addresses and the IPv6 ones (`ipv6.ip6-address`, `ip6-extra-addr`) from the interface's
    configuration (the same read as before), and the configured address when the monitor gives none.
  - NX-OS: the IPv6 addresses, from "show ipv6 interface vrf all" (one more command a poll; nothing changes on a switch that
    does not answer it).
  - BIG-IP: the self IPs, as ports of their own ("self NAME", no traffic counters), as the interface list already had them.
  - Meraki switches: the routed (layer 3) interfaces, as ports of their own ("Vlan10 users", no traffic counters).
  - Already complete: EOS, AOS-CX, Junos, PAN-OS, Linux, Windows, Observium and the rest.

### Changed
- Devices (was Monitor ▸ Devices) is an entry of its own right under the Dashboard, like it; Monitor no longer lists it.  Its
  address (#devices) is unchanged.

### Verified
- TestFortiOSMoreAddresses (fw1's own configuration shapes), TestSNMPIPAddressTable, TestMerakiRoutedPorts,
  TestNXOSIPv6Addresses, TestIOSXEInterfaceIPv6 (the shape switch1 answers), TestInterfaceAddressChangesAreEvents.  The
  Interfaces table with addresses in Chrome: fits at 1460 px and wider.  The sidebar in Chrome: Dashboard, Devices, Topology,
  …; Monitor without Devices.  The full checks.

### Not verified
- On the devices: NX-OS's command, BIG-IP and Meraki have no device here.

## [v32] - 2026-11-30 — memory and storage use over time, above the power supplies and fans

### Added
- Each poll keeps every memory's and every file system's use (%) with the device's other samples (`memp`, `disk`), and
  `/api/nms/series?kind=memory|storage` serves them.  Earlier samples have none: the charts fill from this version on.

### Changed
- Monitor ▸ Devices ▸ a device ▸ Health: Memory and Storage come before Power, fans and sensors, each beside a chart of its
  use over time, one line per memory or file system (click a name in the legend to see it alone).

### Fixed
- Health: a file system the device gave no name or size for showed as an empty row ("", 0.0 %, –); it is left out.  The tab
  ended with a stray "null" when nothing was missing from the device's answer.  Storage sizes of a GiB or more are in GiB.

### Verified
- TestMemoryAndStorageAreKeptOverTime (kept per poll, pools included; a nameless file system with no size left out; a memory
  missing from a poll is a gap).  The memory chart beside its table in Chrome, as tall as each other, the legend picking one
  line and back.  The full checks.

### Not verified
- On switch1.

## [v31] - 2026-11-30 — an interface's charts small, just under it, and large while pointed at

### Changed
- Monitor ▸ Devices ▸ a device ▸ Interfaces: clicking an interface opens its charts (Traffic, Link use, Errors, Discards) in
  a row of their own just under it, small and side by side on one line; clicking it again closes them.  Pointing at a chart
  shows it large over the page, centred on the small one and kept inside the window, with its tooltip and download, until the
  pointer leaves it (or Escape, or scrolling).  The small charts leave out the legend and download (both on the large one).

### Verified
- In Chrome with the real chart code: four charts on one line under the row at 1700 px; pointing at one opens the large chart
  under the pointer with its tooltip; leaving it closes it; no page errors.  node --check; the full checks.

### Not verified
- Against switch1's data.

## [v30] - 2026-11-30 — dashboard cards swapped

### Changed
- Dashboard: Busiest interfaces is left of Events, and CPU and memory left of the device map (each card keeps its width).

### Verified
- node --check; the full checks.

### Not verified
- In the browser.

## [v29] - 2026-11-30 — separate errors and discards charts, an Interfaces table that fits, and no red for a part that is fine

### Changed
- Monitor ▸ Devices ▸ a device ▸ Interfaces ▸ an interface: "Errors and discards" is two charts, Errors and Discards, each
  with In and Out (the old chart added in and out together).  With Traffic and Link use the four make two rows.
- The Interfaces table fits without scrolling sideways: a device's pages may use up to 1500 px of the window (other pages keep
  1150 px), the columns sit closer, and the description takes the room the other columns leave, cut with an ellipsis (the
  whole of it in the cell's tooltip).  A window too narrow for the other nine columns still scrolls.
- Health ▸ Power, fans and sensors: readings in short units (°C, W, rpm, V, A); a fan or power supply that is fine or absent
  and reads 0 shows "–" (IOS-XE gives 0 rpm and 0 W where it does not measure them).

### Fixed
- A part's state pill was red unless it was spelled exactly "ok", "normal", "running", "up", "completed" or "not present":
  IOS-XE's "Norm" was red, and "NotExist" too.  The pill now reads states as the alert rules do (v26), whatever the case,
  spaces or hyphens: fine (Norm, Normal, OK, Good, Up, Running…) green; an empty slot (NotExist, Not present, Absent, Not
  installed, Empty) grey; Warning, Minor, Degraded amber; anything else red.  The device's raw tables read "Norm" and "Good"
  as fine too.

### Verified
- The Interfaces table rendered in Chrome at 1280, 1460 and 1800 px: no sideways scroll at any; node --check; the full checks.

### Not verified
- The Health table and the charts in the browser against switch1.

## [v28] - 2026-11-30 — LDAP says why Active Directory refused a sign-in

### Changed
- When Active Directory refuses a bind, the test on Configure ▸ Logins ▸ LDAP and the sign-in log say why in words, beside
  AD's own message: "data 532" is "the password has expired: change it, then sign in"; also no such account (525), wrong
  user name or password (52e), not at this time of day (530), not from this computer (531), disabled (533), in too many
  groups (568), account expired (701), must change the password first (773), locked out (775).  This covers the person's
  own bind, the password check after the bind account's search, and the bind account itself.

### Verified
- TestADBindReason; the full checks.

### Not verified
- Against ad.cush.local.

## [v27] - 2026-11-30 — every page works on whichever node is picked

### Fixed
- With another node picked in the top bar, Monitor ▸ Devices (and the device pages, events, dashboard and inventory), syslog,
  queue statistics, the Prometheus and Grafana files, help, the LDAP test and a node's troubleshooting part answered "this part
  of the GUI always acts on the node you are logged in to" and the page stayed on "Loading…".  The relay between nodes took
  an allow-list of API areas, and these were never on it.  It now relays everything except what belongs to the node the
  browser talks to (sign-in, sign-out, the session, single sign-on, the relay itself) and the cluster-wide pages that already
  ask every node from wherever they are opened (cluster capture, Node ▸ Cluster and gateways, the troubleshooting bundle).
  A page added later relays without being listed.

### Verified
- TestEveryPageRelays (the monitoring pages and the rest relay; sign-in, session, SSO, the relay and the cluster-wide pages
  do not); the earlier relay tests; the full checks.

### Not verified
- On the cluster: switch1's page with indir2 picked.

## [v26] - 2026-11-30 — IOS-XE fans and power supplies that are fine no longer raise "Power supply, fan or sensor failed"

### Fixed
- IOS-XE gives a part that is fine as "Norm" and an empty power-supply slot as "NotExist"; both were read as failed, so every
  fan, temperature sensor and power supply of an IOS-XE switch raised a critical alert.  A part's state is now compared
  without case, spaces, hyphens or underscores, and the fine-or-empty states include "Norm", "Good", "NotExist", "Absent",
  "Not installed" and "Empty" beside "ok", "normal" and "not present".  The open alerts resolve on the next poll.  The
  dashboard's count of failed parts uses the same reading.

### Verified
- TestPartStates (fine: Norm, Normal, OK, NotExist, Not Present, Good, Absent; failed: Fail, Faulty, Critical, Warning,
  Shutdown, Bad, NotFunctioning); the full checks.

### Not verified
- On switch1: that the eight alerts resolve.

## [v25] - 2026-11-30 — indir's own tab icon

### Changed
- The browser tab icon is indir's: a white M on the console's blue (#2457d6), in place of the old orange F.

### Verified
- The icon rendered at 128 px; the full checks.

### Not verified
- In each browser; a browser may show the old icon from its cache until the page is reloaded.

## [v24] - 2026-11-30 — the console on the VIPs and anycast addresses, on 443, and a sign-in that holds on every node

### Added
- The gateways' addresses (each VIP and anycast address, port 443 by default: `settings.mcp_port`) serve the GUI as well as
  `/mcp`, so the console is at `https://VIP/` on whichever node answers the address.  Configure ▸ Web GUI ▸ "Also on the
  gateways' addresses" (`web.gateway_gui`, shared, on by default) turns it off.  The GUI keeps port 11161 on the nodes' own
  addresses.  (The GUI's own listen port is not moved to 443: a listener on every address at 443 would take that port from
  the per-address MCP listeners.)
- A sign-in holds on every node.  Signing in, signing out, and using a session (at most once a minute) are sent to the other
  nodes over the cluster's signed channel; a node handed a cookie it does not know asks the others once (and does not ask
  again about an unknown cookie for 30 s).  Only the session's key (the hash of the cookie) travels.  The node that takes a
  session over checks the account (group, directory) with its first request.  Signing out on one node signs out on all.
- With no certificate installed, the primary hands its self-signed certificate to the other nodes as it does an installed one,
  so every node answers with the same certificate and a browser that accepted it keeps working when an address moves.  A node
  whose own self-signed certificate a browser had accepted asks once more after the update.

### Verified
- TestSessionHoldsOnEveryNode (signed in on one, in on the other with the same CSRF token; signed out there, out on the
  first), TestSessionIsAskedForOnAMiss (a node that missed the sign-in asks once; an unknown cookie is asked about once),
  TestGatewayAddressServesTheGUI (console and API on a gateway address; with gateway_gui off only /mcp), TestGatewayGUIIsShared.

### Not verified
- On the cluster: a browser kept on a VIP while the answering node changes.

## [v23] - 2026-11-30 — no "indir" placeholder in a login's user name

### Changed
- Configure ▸ Devices ▸ Logins, and a new login on the topology: an empty User name is shown empty, not with a grey "indir"
  that read as a value.

### Verified
- node --check; the web tests.

## [v22] - 2026-11-30 — the dashboard counts open alerts only

### Fixed
- Dashboard ▸ Open alerts counted every alert the node returned, the closed ones too, so it showed "9 · 9 critical" while
  Monitor ▸ Alerts said nothing was open.  It now counts the alerts that are not closed, and its "critical" the open critical
  ones that are neither acknowledged nor silenced, as the Alerts page and the sidebar mark do.

### Verified
- node --check; the web tests.

### Not verified
- In a browser.

## [v21] - 2026-11-30 — no more neighbors coming and going on a switch whose CDP table swaps

### Fixed
- IOS-XE (and IOS over SNMP): every few minutes switch1 logged "New CDP neighbor FortiAP-U421EV (eth1) on …/13" with "… on
  …/17 is gone", though nothing moved.  The switch's LLDP table lists all of its identically named access points steadily, but
  its CDP table holds only some of them and swaps which.  A CDP entry on a port LLDP already covers was meant to be left out,
  but LLDP names the port Gi1/0/13 and CDP GigabitEthernet1/0/13, so they never matched and the swapping CDP entries came
  through.  Ports are now compared in one spelling (device.CanonPort), so a CDP entry on a port LLDP has a neighbor on is left
  out; what it added (the address, the platform) goes onto the LLDP entry of the same name.  IOS over SNMP did not leave them
  out at all; it now does the same.
- The change check compares neighbors' ports in that spelling too.

### Verified
- TestIOSXECDPOnLLDPPortsIsDropped with switch1's own LLDP and CDP answers (4 LLDP neighbors; the CDP one on a port with no
  LLDP neighbor stays), TestCanonPort, TestIOSOverSNMPv2c (one entry with CDP's address).

### Not verified
- On the cluster.  The first poll after the update logs the CDP entries that are now left out as gone, once.

## [v20] - 2026-11-30 — the device's Interfaces table comes before the interface charts

### Changed
- Monitor ▸ Devices ▸ a device ▸ Interfaces: the Interfaces table is at the top; the chosen interface's heading and its Traffic
  and Errors and discards charts are under it (and the hint to pick an interface, before one is picked).

### Verified
- node --check; the web tests.

### Not verified
- Looked at in a browser.

## [v19] - 2026-11-30 — Edit ▸ Arrange puts a gateway's devices in alphabetical order

### Added
- Topology: right-click a gateway ▸ Edit ▸ Arrange sorts its devices by name (case aside, numbers as numbers: sw2 before
  sw10) and saves the order, so they are drawn in that order.  It is greyed out, with the reason, when the gateway has fewer
  than two devices or they are already in order.  Help describes it.

### Verified
- The order on fw1, grav1, Grav2, pve10, pve11, sw2, sw10, switch1; node --check; the web tests.

### Not verified
- Clicked in a browser.

## [v18] - 2026-11-30 — the nodes share the devices about evenly

### Changed
- The nodes of a site split its devices by count, with a slow device weighing a little more (1, plus up to 1 for a poll of up
  to 60 s, in quarter steps), instead of by the seconds each poll takes.  One slow device (switch1, many seconds a poll) weighed
  as much as five quick ones, so one node polled it alone and the other polled everything else.  Since v15 a node polls 64
  devices at once and a slow poll mostly waits on the device, so the count is what loads a node.  The share a node may go over
  its fair part is 25%, without the extra device it was allowed before, so six devices on two nodes go three and three.
- Help: the gateway text says how the polling is split.

### Verified
- TestSlowDeviceDoesNotEmptyANode (switch1 at 20 s and five quick devices: 3 and 3), TestWeightIsSteady; the poller tests.

### Not verified
- On the cluster: the split after the costs are next fetched (every 2 minutes).

## [v17] - 2026-11-30 — the health charts say when a node's part is missing

### Changed
- Monitor ▸ Devices ▸ Health: the CPU, memory and temperature charts already join what every node polled of the device; when a
  node does not answer the query, the stretch it polled was left out without a word.  The charts now say which node did not
  answer and that its stretches are missing.

### Verified
- node --check; the series endpoint's node_errors were already returned.

### Not verified
- In a browser with a node down.

## [v16] - 2026-11-30 — the dashboard's throughput keeps its history when devices move between nodes

### Fixed
- Dashboard ▸ Throughput showed, for each device, only the history of the node that polls it now.  A device that moved to
  the other node (a restart, an update, the polls rebalanced) lost its chart from before the move, so the chart could start
  hours later than the data the nodes keep.  The chart now joins every node's history of the device; where two nodes kept the
  same stretch (the copy), it is counted once.  What is kept on disk did not change: the samples, snapshots and events are
  under /var/lib/indir/nms on each node and are kept for the "Keep days" setting (30 days by default), through restarts and
  reboots.

### Verified
- TestDashKeepsHistoryAcrossNodes.

### Not verified
- On the cluster: that the 6-hour chart fills back to before 21:30.

## [v15] - 2026-11-30 — polls keep up, and a late one says so

### Fixed
- Charts broke into dashes (a sample every few minutes instead of every minute) when a node had more devices than its 16 poll
  slots kept up with: a slow or unanswering device holds a slot for up to its poll's time limit, the others waited, and the
  round that starts polls waited with them (so the assignment of devices and the copies to the other node waited too).  A node
  now polls up to 64 devices at once, and a round that finds no free slot leaves the rest for the next round (2 s) instead of
  waiting.

### Added
- A poll that starts 10 s or more after it was due keeps how late it was (`late_s` in the snapshot); the device page shows it
  beside Last poll ("started 3m late (its node had no free poll slot)").

### Verified
- TestLatePollSaysSo, TestRoundDoesNotWaitForASlot.

### Not verified
- That this is what thinned switch1's charts on the cluster: the device page's Last poll line now says whether its polls start late.

## [v14] - 2026-11-30 — the devices table fits its columns; a new device starts gray

### Fixed
- Configure ▸ Devices: the column widths were set for an older order of columns, so Platform, Address, Certificate, Options and
  Poll every were cut short ("Cisco IOS-X", "skip ch", "snmp_ve"), the Certificate and Options headers ran into each other, Poll
  every's header spilled past the table, and the table scrolled sideways.  Each column now has a width for what it holds; Options
  takes what is left; headers wrap at their spaces; the page widens for this table (up to 1600 px) as it does for the MCP tables,
  and the table scrolls sideways only below about 78rem.
- Pills in a table cell (Gateways, Tags) no longer draw a second border inside the cell, and the typing space beside them
  shrinks, so one pill no longer pushes the row to two lines.

- A device just added showed red ("No poller") until the poller's next assignment gave it a node, then gray, then green.  A
  device no assignment has looked at yet is now "Not polled yet" (gray) on the device list, the dashboard, the topology and
  the MCP list; "No poller" is kept for a device an assignment found no node of its site for.  The device list's rows carry
  `pending` for it.

### Verified
- TestNewDeviceIsPendingNotOrphan: gray before the first assignment, "No poller" after one that finds no node on its site.
- Rendered with four devices at a 1266 px wide card: every column whole, no sideways scroll, rows one line high.

### Not verified
- Every theme and browser zoom.

## [v13] - 2026-12-01 — polls cut off by a restart are not kept; IOS-XE reads only the BGP sessions

### Fixed
- A poll that was running when the poller stopped (a restart, an update) was kept as "Partly answering" with the read that
  was cut off ("routing: … context canceled") and raised an event.  It is now dropped; the next poll after the start reads the
  device afresh.
- IOS-XE: the routing read took the whole `bgp-state-data`, which holds every BGP path the switch has (`bgp-route-vrfs`) and
  made a medium poll of a Catalyst take ~27 s.  It now reads `bgp-state-data/neighbors` (the sessions) and
  `bgp-state-data/address-families` (shown as `bgp_summary`).

### Changed
- A read that runs out of the poll's time now says "no answer within the poll's time limit (N s)" instead of
  "context deadline exceeded".

### Verified
- TestStoppedPollIsNotKept, TestTimedOutReadSaysTheLimit; device tests with the narrowed IOS-XE path.

### Not verified
- Against switch1 itself: the poll time after the narrower BGP read.

## [v12] - 2026-11-30 — IOS-XE memory is the switch's, and a poll interval per device

### Fixed
- **IOS-XE memory was IOSd's heap pools, not the switch's memory.** The driver read `Cisco-IOS-XE-memory-oper` only: the IOSd pools Processor, reserve Processor and lsmpi_io. The device's memory figure was the fullest of them, and lsmpi_io is always nearly full by design. So every IOS-XE switch read "memory 100% in use" in the device list, the Dashboard gauges, the charts and the "Device memory nearly full" alert.
  - Now read: the switch's own memory from `Cisco-IOS-XE-platform-software-oper` control-process `memory-stats` (kB). These are the figures the switch's web page and `show platform software status control-processor` give (a Catalyst: 7933508 kB total, 3792864 kB used, 48%). A stack has one per member ("System memory (switch 2, R0)").
  - Over SNMP the same figure comes from CISCO-PROCESS-MIB cpmCPUMemoryHCUsed/HCFree (the 32-bit columns as a fallback).
  - The IOS/IOSd pools are still listed, marked as process pools.
- **One memory figure everywhere** (`device.MemoryPercent`):
  - the fullest memory the device reports as its own;
  - else its Processor pool;
  - else the fullest pool that is not full by design (lsmpi, reserve).
  The device list, the Dashboard, the charts and the memory alert all use it.

### Added
- **A poll interval per device** (`poll_s`, 30–3600 s; empty is the cluster's). It is in:
  - the Add/Edit device form ("Poll every");
  - Configure ▸ Devices ("Poll every (s)" column);
  - the inventory API (`set.poll_s`);
  - MCP's `nms_device_add`/`nms_device_change` (`poll_s`).
  The poller polls such a device at its own interval.
- The device page shows "Polled every", and whether that interval is the device's own or the cluster's.
- The cluster's Poll interval (Configure ▸ Devices ▸ Checks) says it applies to devices without their own. The Active/Idle checks and Active facts fields there now say they are not used by the poller.
- **Health tab Memory table:** the device's memory first, then the process pools (greyed, labelled "process pool"). Each row has a usage bar and used / total in MiB or GiB, and the table has a CSV.
- The Health tab's "Not reported" line is the grouped, folded list the Routing tab has.

### Changed
- Monitor ▸ Devices list:
  - "Polled by" is just the node's name: no "(this node)".
  - The Sessions up column is gone; each device's Routing tab has the sessions.

### Verified
- gofmt, build, vet, `go test -race` on every package; `node --check` on every GUI script.
- New tests:
  - IOS-XE Resources with the figures of the switch's page: 48%, not lsmpi_io's 100%;
  - SNMP system memory from CISCO-PROCESS-MIB;
  - the MemoryPercent fallbacks;
  - the poll_s bounds;
  - the device's own interval in the poller.
- In Chrome against a stand-in IOS-XE switch:
  - the device list reads 48%;
  - the Memory table shows System memory 3.6 GiB / 7.6 GiB above the greyed pools;
  - the device page reads "Polled every 300 s (its own; the cluster's is 30 s)";
  - Configure ▸ Devices has the Poll every (s) column.

### Not verified
- Not read from a real Catalyst over RESTCONF or SNMP. The model and the MIB columns are Cisco's documented ones.

## [v11] - 2026-11-30 — Routing as tables and charts, neighbors on every routing platform, a clickable health card

### Added
- **The Routing tab is drawn, not dumped.** The "As the device answered" cards (raw JSON) are gone. Whatever a driver reads of its routing protocols is now shown as:
  - tables, with state pills (green established/full/up, amber in between, red idle/down), on/off pills, in-cell bars on number columns, sortable columns, and a bar of the row states above each table;
  - facts grids for plain settings, with each nested list as its own table under them;
  - the configuration parts (`config_*`) folded away under a Configuration heading;
  - a CSV button on every table.
  Parts that answered nothing are named in one line, and the parts that could not be read are folded into one "Not reported (n)" line grouped by reason ("not on this device" for a 404) instead of a paragraph of HTTP errors.
- **Charts at the top of the Routing tab:** Sessions (a ring per protocol with up/total and a bar of the session states), Routes by protocol, Prefix lengths, and Routes by interface.
- **Routing neighbors on every platform that reads routing protocols.** The Routing neighbors table (protocol, neighbor, AS or router ID, local address, state, time up, prefixes, interface, VRF) and the Routing session down alert used to cover only IOS (SNMP) and EOS. Now:
  - FortiOS: BGP (IPv4 and IPv6) and OSPF/OSPFv3 neighbors from the REST monitor.
  - IOS-XE: BGP, OSPF, OSPFv3 and BFD from the oper models.
  - NX-OS: BGP (IPv4 and IPv6, per VRF), OSPF, OSPFv3 and BFD.
  - PAN-OS: BGP peers (with accepted prefixes) and OSPF neighbors.
  - AOS-CX: BGP and OSPF/OSPFv3 per VRF.
  - Junos: BGP, OSPF, OSPFv3 and BFD (REST RPCs).
  - Linux with FRR: BGP, OSPF, OSPFv3 and BFD through vtysh's JSON; a host without FRR says so.
  - Windows with Routing and Remote Access: its BGP peers; a server without it says so.
  - BIG-IP: the table explains that session state is only in imish (which needs util/bash, never run by indir); the BGP/OSPF configuration is shown instead.
  A neighbor that a protocol answers once per address family is one row, its prefixes added up. A test fails if a driver reads routing protocols but lists no neighbors.
- **The Dashboard's health card is a link** to Monitor ▸ Devices ▸ All devices (click, or Enter/Space). It opens the list even when a single device was open last. The Vendors tile does the same.

### Changed
- On FortiOS, IOS-XE, NX-OS, PAN-OS, AOS-CX and BIG-IP the poller takes the neighbors from the routing read it already does, so a poll asks the device once rather than twice.
- The Routing neighbors table has a Local address column.
- `device.num` also reads Go integers and json.Number (it read only float64 and strings).

### Verified
- gofmt, build, vet, `go test -race` on every package; `node --check` on every GUI script.
- New tests: the neighbors of FortiOS (from what FG200E 7.6.3 answered), IOS-XE, NX-OS, PAN-OS, AOS-CX, FRR and Windows; uptime parsing (1w2d, 2d03h, 01:02:03, …); every routing driver lists neighbors; the poller reads routing once and takes the neighbors from it.
- In Chrome (light and dark) against a stand-in FortiGate: the Routing tab shows no JSON, its charts, the neighbors table (2 established, 1 active, 1 OSPF full), the configuration as tables; the health card opens All devices from the Dashboard after a device page.

### Not verified
- No real IOS-XE, NX-OS, PAN-OS, AOS-CX, Junos, FRR or Windows RRAS box has been read with the new neighbor code: the field names come from the vendors' documentation and examples. A field named differently leaves that column empty rather than failing the poll.

## [v10] - 2026-11-30 — Ping devices, an IOS-XE that no longer flaps, and the Dashboard without holes

### Added
- **Ping, a device platform** ("Ping (up or down)", `ping`). It only pings the address and reports up or down: no login, no port, no options, nothing else read. It sends up to three ICMP echo requests (IPv4 or IPv6) per poll, and one reply is enough. It uses a raw socket, and the system's `ping` program when a raw socket is refused. A device that does not answer is down, with the reason as its detail and event ("Not answering: ping: no reply to ping from 10.0.0.9 (3 tries) …").
  - In the Add/Edit device form, choosing Ping hides port, options, certificate and login.
  - Configure ▸ Devices, the inventory API and MCP's `nms_device_add` accept a ping device without a login. `credential` is no longer required by the MCP tool; every other platform still needs one.
  - On the Dashboard's Vendors tile ping devices count as "ping only".

### Fixed
- **An IOS-XE switch shown down every other minute** ("Not answering: ports: context deadline exceeded", then "Answering again"). The interface read fetched the switch's interfaces-oper tree twice, once directly and once more through Interfaces. That tree is the slowest thing a big Catalyst answers. Twice over, it ran past the fast poll's limit (80% of the interval: 48 s at 60 s). The device was then marked down, so its next poll was a slow one with 90 s, which passed, and the cycle repeated. Two fixes:
  - the tree is read once;
  - a device's poll may take twice what its last poll took, up to the 90 s a slow poll gets, so a slow but healthy device is not called down. Polls of one device never overlap, so a longer limit only delays its next one.
- **FortiOS** read its interface monitor and its interface configuration twice per poll in the same way. Each is read once now.
- **Linux (SSH): "resources: exit status 1"** on hosts with no thermal zone (most desktops and workstations, e.g. an HP Z400 running Proxmox). The resources script ended on a failed test, so it exited 1 and the load, memory and disks it had read were thrown away. The configuration script had the same weakness when its last file was missing. Both end with success now.
- A failed read is named once in the detail: "resources: exit status 1", not "resources: resources: …".

### Changed
- **The lower half of the Dashboard is two rows of two cards, each pair the same height.**
  - First row: **Events** and **Busiest interfaces**. Second row: the **Device map** and **CPU and memory**.
  - Before, the cards were laid out one after another, and a short card left empty space beside a tall one.
  - On narrow windows the cards fall one under the other.
- **CPU and memory gauges**: the memory figure is under the arcs, not between their ends, where "mem 100%" ran into them.

### Verified
- gofmt, `go vet ./...`, `go test -race ./...` and `node --check` on every script. New tests:
  - Ports reads each RESTCONF / FortiOS resource once (fails on v9's drivers);
  - the poll limit for slow devices;
  - a ping device up, down (with its detail and events) and up again;
  - a real echo to loopback, and no reply through a blackhole route;
  - the ICMP checksum;
  - a ping device needs no login, but another platform still does;
  - the Linux resources and configuration scripts run by a real shell on a host with no thermal zone (fails on v9's scripts);
  - a read named once.
- In a browser: two ping devices added over the API and one through the Add device form, where Ping left only Name, Platform, Address, Tags and Poll from. The one on loopback was green; the one behind a blackhole route was red, with "ping: no reply…" in the Events card. On the Dashboard, Events was as tall as Busiest interfaces, and the Device map as tall as CPU and memory, in light and dark.

### Not verified
- A real Catalyst over RESTCONF (the double read is proven by the test, but the timing comes from the description of the fault). A real Proxmox host over SSH. A multi-node cluster.
- Note: this test machine's network answers every ping itself, even to addresses that do not exist. That is why the no-reply test uses a blackhole route.

## [v9] - 2026-11-30 — The Dashboard without repeats

### Changed
- **Each figure on the Dashboard appears once.**
  - The **Devices** tile repeated the health card's count. It is now **Vendors**: how many there are, the devices of each, and a bar split by vendor. A click opens Monitor ▸ Devices.
  - The **Devices card** (donuts by state and by vendor) is gone: the health card has the states and the Vendors tile has the vendors.
  - The **Throughput** chart takes the whole width it left, with larger axis labels. The last time label is no longer cut off at the right edge.
  - The **Throughput now** tile lost its sparkline, a small copy of the chart.
  - The **device map** tiles lost their CPU bar (the CPU and memory gauges show it) and their traffic figures (the busiest-interfaces list shows them). They show the platform instead. Hovering a tile still shows the CPU, memory and traffic.
- The help panel and the README describe the new layout.

### Verified
- gofmt, `go vet ./...`, `go test -race ./...` and `node --check` on every script.
- In a browser (light and dark) with seven SNMP devices, six answering:
  - every card drew with no script errors;
  - the Vendors tile showed 2 with the split bar;
  - the chart spanned the page with every time label inside it;
  - the device map showed platforms.

### Not verified
- A multi-node cluster, and real routers (routing sessions and SLA probes were zero, as in v8).

## [v8] - 2026-11-30 — The Dashboard

### Added
- **Dashboard**, the start page and the first entry of the menu, where Flows used to be. It shows the whole cluster, whichever node you signed in to:
  - a **health ring**: devices answering, with partly answering ones counted as half and paused ones left out;
  - **tiles** for devices, interfaces up, throughput now (with a sparkline), routing sessions, SLA probes and open alerts;
  - a **6-hour throughput chart**: in above the line and out below it, with a crosshair and a tooltip;
  - **donuts** of the devices by state and by vendor;
  - a **device map** with the problem devices first (a red one pulses) and a CPU bar on each;
  - the **ten busiest interfaces**, with how full the link is;
  - **CPU and memory gauges** for the busiest devices;
  - **24 hours of events** by hour, and the newest ones;
  - the **cluster**: its nodes, its gateways and the MCP calls per hour.
  - The first drawing animates and later refreshes (every 15 s) do not. A refresh waits while the pointer is on the chart. Animations are off under "reduce motion". Clicking a device, an interface or an event opens the device; clicking a gateway opens it on Topology.
- **`GET /api/nms/dashboard`**: the figures behind the page, gathered from every node with a new cluster query (`dash`) and cached for 15 s on each node. Virtual interfaces (VLANs, port channels, loopbacks, tunnels, bridges) are left out of the port counts and the traffic, so nothing is counted twice.
- A help panel for the Dashboard.

### Changed
- **The device right-click menu on Topology**: **Delete** is a submenu, **From gateway** (it stays in the inventory) or **Device** (out of the inventory and off every gateway). It replaces Remove from gateway and Delete device.
- **Chart colours are the same in both themes**: the light theme now uses the dark theme's palette. The chart status colours (green, amber, red) are new variables, so text and status pills keep their darker, readable colours in the light theme. The two theme copies of the palette in style.css became one.
- Old bookmarks `#flow`, `#exporters` and `#cfg_exporters` open the Dashboard.

### Fixed
- **Device page** in the device right-click menu, and clicking a device square, did nothing: `NMS.open` was not exported. Both open Monitor ▸ Devices on that device again.

### Verified
- gofmt, `go vet ./...`, `go test -race ./...` and `node --check` on every script. There are new tests for the traffic totals and the top list, including one that a VLAN or port channel never shows up in it (it fails without the fix), and for a one-node Dashboard reply. The help tests cover the Dashboard panel.
- In a browser (light and dark): one gateway, seven SNMP devices (six answering, one not):
  - the Dashboard opened first and drew every card with no script errors and no security-policy refusals;
  - the throughput tooltip followed the pointer;
  - clicking a device tile opened Monitor ▸ Devices;
  - the gateway pill counted 7 devices;
  - Delete ▸ From gateway removed a device from the gateway, and Device page opened the device.

### Not verified
- A multi-node cluster (the `dash` query to other nodes is covered by the tests only), and a real router or switch with traffic, BGP sessions or SLA probes. The tiles for those showed zero in the test.

## [v7] - 2026-11-30 — The flow collector (NetFlow, IPFIX, sFlow) removed

### Removed
- **The flow collector**: the NetFlow v5/v9, IPFIX and sFlow v5 listeners (UDP 2055, 4739, 6343), the decoders and templates, the rollup store, reports and VXLAN decoding, and the cluster routes that carried them (`/cluster/flow/*`).
- **In the GUI**: the Flows page, **Monitor ▸ Exporters**, **Configure ▸ Exporters**, the **Flow** card of Configure ▸ Settings ▸ General (deduplication, chart mouseover, storage folder, disk and memory caps), and the exporter squares on Topology. Old bookmarks (`#flow`, `#exporters`, `#cfg_exporters`) open Topology.
- **Over MCP**: `flow_top`, `flow_timeseries`, `flow_exporters` and `flow_status`. **CLI**: `--flow`, `--flow-top`, `--flow-args`. **API**: `/api/flow/*` (now 404, and no longer relayed to other nodes).
- **Settings**: `settings.flow` (exporters, saved searches, ports, caps) and the per-node `flow_listen` and `flow_dir`. A configuration that still has them loads, the keys are ignored, and the next save leaves them out of the file.

### Changed
- **Topology is the start page** and the first entry of the menu. The squares under a gateway are its devices only; the filter box is now **Filter devices** (name, address, platform, tags, and `node=` for the node polling it).
- **Small square limit** (Configure ▸ Settings ▸ General ▸ Topology) now counts devices.
- The Go memory limit (a little above 70% of the machine's or cgroup's memory, unless `GOMEMLIMIT` is set) is set when the daemon starts; it used to be set by the collector.
- Help, README, QUICKSTART, CLAUDE.md, `--help` and the MCP server's instructions describe a network monitoring system without flows. The example configuration has no exporters.
- The removed source files are kept as emptied files, as the project's rule asks, so a tree copied over an older one still builds. `device/downstream.go` and its test, deleted in v4, are back as emptied files for the same reason. The flow screenshots were deleted from `snaps/`, and `snaps/topology.png` is new.

### Kept on purpose
- The `flowdir` device platform: it polls a separate FlowDirector appliance as a device (its nodes, host statistics and reports through its own MCP endpoint), like `logdir` and `dnsdir`. It is not part of indir's own collection.

### Upgrading
- Upgrade every node of a cluster: while a node still runs v6, the shared settings of the two versions differ.
- The rollups already on disk (`flow/` in the state directory, `/var/lib/indir/flow`, or the `flow_dir` you set) are not deleted. Remove that folder by hand when you no longer need it.

### Verified
- gofmt, `go vet ./...`, `go test -race ./...` and `node --check` on every script. The MCP tests now check that the four flow tools are offered to no one and answer "unknown tool"; the proxy test checks that `/api/flow/*` is not relayed.
- Copying the v7 tree over the v6 tree and over the v3 tree: `go vet ./...` and `go build` pass in both.
- A daemon started on a v6-style configuration with `settings.flow` (exporters, saved searches), `flow_dir` and `flow_listen`: it started without errors. After one device change was saved, the file had no `flow` key left.
- In a browser: Topology opened first; the menu had no Flows or Exporters entries; the gateway showed three devices (two green, one red); the filter box narrowed them to one; `#flow` opened Topology; the Settings page had no Flow card; no page asked for `/api/flow`; `/api/flow/*` answered 404.

### Not verified
- A multi-node cluster upgraded from v6, node by node.

## [v6] - 2026-11-30 — Topology: gateway right-click ▸ Add ▸ Device

### Added
- **Devices on the Topology page.** Each gateway now draws a square for every device assigned to it, coloured by its poll state (working, degraded, down, not polled yet, paused). A device whose address is also a flow exporter on that gateway shares the exporter's square instead of getting a second one. Click a device square to open its device page; the filter box also matches device names, platforms and tags.
- **Gateway right-click ▸ Add ▸ Device**, modelled on netdir's. It adds a **new device** (name, platform, address, port, options, tags, certificate check, Poll from, and an existing login or a new one with user/password/token), or **devices from the inventory** (a filtered multi-select, with "Resume the paused ones"). Saved through the same configuration write as the rest of the page.
- **Device right-click menu**: Device page, Open, Network tools, Edit, Copy, Paste, Pause/Resume, Remove from gateway, Delete device. **Gateway ▸ Copy ▸ All devices** and **Paste** copy devices between gateways.
- **Poll from**: pin a device to one node (`poll_node`), or leave it on any node.
- Help: the Topology panel covers devices, the circle menu, and every field of Add device / Edit device.

### Changed
- Select lists in Topology forms show platform display names instead of their internal keys.

### Differences from netdir (deliberate)
- **Pause/Resume is for the whole cluster only.** Pausing on one node would leave the device unpolled whenever the others still assign it there.
- **Delete is split**: *Remove from gateway* keeps the device in the inventory, *Delete device* removes it everywhere (it asks first).
- Devices merge with exporter squares; netdir has no exporters.

### Verified
- gofmt, `go vet ./...`, `go test -race ./...` and `node --check` on every script.
- In a browser against a running node with snmpd: Add ▸ Device made `sw2` (port 1161, tags role=lab, login `pub`), it was drawn and polled green; the device menu worked; Remove from gateway left `sw2` in the inventory; Add ▸ Device ▸ Devices from inventory put it back (gateway devices `sw1`, `sw2`, no console errors).

### Not verified
- Many devices on one gateway, or dot mode (small squares) with devices; browsers other than Chromium; a multi-node cluster (Poll from with real nodes, Paste across gateways on different nodes).

## [v5] - 2026-11-30 — New default ports 11161 and 11162; gateways numbered from 161

### Changed
- **The web GUI's default port is 11161** (was 19996) and **the cluster's is 11162** (was 19997): the daemon's defaults, `install.sh`, the example configuration, the settings pages' defaults, `--help` and the docs.
  - An existing node keeps its ports: a saved configuration always holds `web.listen` and `cluster.listen`, so only a new install, or a file written by hand without them, gets the new ones. To move a running cluster, change **Configure ▸ Web GUI ▸ Listen address** and **Configure ▸ Settings ▸ Cluster** (binding and advertised address) on each node, and open the new ports in the firewall first.
  - The MCP listeners on the gateway addresses stay on 443.
- **New gateways are numbered from 161** (was 230), counting up to the first free number; the allowed range is still 1 to 255, and existing gateways keep their numbers. This applies to Topology ▸ New gateway, `--canvas-add gateway` without `--group`, `--configure` and the gateway made on first start.

### Verified
- gofmt, `go vet ./...`, `go test -race ./...` and `node --check` on every script.
- A fresh node with an empty configuration listened on 11161 (GUI) and 11162 (cluster), and `--canvas-add gateway --vip 127.0.0.60/8` made gateway 161.

## [v4] - 2026-11-30 — The leftover NetworkDirector driver removed

### Removed
- The device platform `indir` (called `nmsdir` up to v2): netdir's driver for another NetworkDirector (port 22161), and of no use here. With it went `device/downstream.go` (reaching the devices of such a director through it) and its tests. The DNS, NTP, log, flow and file director drivers are unchanged.
- A configuration with a device on that platform is refused (no driver for the platform): remove the device first.

### Verified
- gofmt, `go vet ./...`, `go test -race ./...` and `node --check` on every script. The driver tests (MCP passthrough, write coverage, the answer-leak capture) cover the remaining director platforms.

## [v3] - 2026-11-30 — Renamed to InsightDirector (indir); devices managed over MCP

### Changed
- **The name**: NMSDirector (`nmsdir`) is now **InsightDirector** (`indir`) everywhere: the binary (`/usr/local/sbin/indir`), the Go module, the state and config (`/var/lib/indir/indir.conf`), the socket (`/run/indir/indir.sock`), the service (`indir.service`), the PAM service and file (`/etc/pam.d/indir`), the login groups (`indir`, `indir-ro`), the environment variables (`INDIR_*`), the cluster's request headers (`X-Mondir-*`), the uninstaller (`indir-uninstall`) and the device platform that reaches another one of these (`indir`). The entries below keep the name they were released under.
- A indir node does not talk to an nmsdir node (the cluster headers changed): upgrade every node of a cluster.
- **MCP**: an **rw** caller may now change devices (below); before, rw and ro were both read-only. `mcpWriteGuard` lets exactly one non-GET route through, `POST /api/nms/inventory`, and never through `/api/proxy`. rw is still for a single address or a key, never a network.
- MCP ▸ Usage: **Changes** counts the device write calls.

### Added
- **MCP tools to manage devices**:
  - `nms_inventory` (every caller): the devices as configured (platform, address, port, login name, tags, options, disabled, pin, gateways), the gateways by number and name, the logins by name only, the platforms and the nodes.
  - rw callers only: `nms_device_add` (name, platform, address, login, gateways …), `nms_device_change` (only the fields given; tags set, added or removed; options merged, null removes one; rename, with the gateways following), `nms_device_move` (replace its gateways, by number or name, and/or pin it to a node; empty unpins) and `nms_device_remove`. Each takes `dry_run`.
  - A change is made on the configuration as saved at that moment and saved the way Configure ▸ Devices saves: validated (an unknown login, platform or gateway is refused with the list to pick from), recorded in the configuration history as `mcp@ADDRESS` or `mcp:KEY@ADDRESS`, logged, and copied to every node. A save by someone else in between is never overwritten; the change is made again on the new configuration (twice at most).
  - A value as the privacy level hides it (an address with `x` for digits, `PUBLIC-IP-…`) is refused rather than saved.
  - Logins and their passwords cannot be read or set over MCP: a device names a login made in the GUI.
- `GET` and `POST /api/nms/inventory` for the same, from the GUI's API (a read-only account is refused the POST like any other change).
- **install.sh carries an nmsdir install over**, once, when `/var/lib/nmsdir/nmsdir.conf` exists and there is no indir config yet: it stops and disables `nmsdir.service`, copies `/var/lib/nmsdir` into `/var/lib/indir` (never over a file that is already there) with `nmsdir*` files renamed `indir*`; in the carried-over config it renames nmsdir to indir in the login groups and PAM service (`web.group`, `web.read_group`, `web.pam_service`, which a saved config always spells out) and nothing else; and it adds the members of `nmsdir`, `nmsdir-ro` and `nmsdir-users` to `indir`, `indir-ro` and `indir-users`. The old directory, binary and unit are left as a backup, to be removed with `nmsdir-uninstall`.

### Verified
- gofmt, `go vet ./...`, `go test -race ./...` and `node --check` on every script, on the renamed tree.
- The write tools through the endpoint in the test suite: add (with dry run, duplicate and unknown login refused), change (tags, options, address), a masked address refused, move (two gateways by name and number, pin; an unknown gateway refused), rename (the gateways follow), remove; an ro caller has no write tools and its call is refused.
- Live, the renamed daemon against a local SNMP agent: an rw client added, changed, pinned and removed devices over `/mcp`; each change went into the file and the configuration history as `mcp@127.0.0.1`; the added device was polled within a poll interval and shows pinned in the GUI, whose title reads InsightDirector v3. The daemon refuses `127.0.0.0/8 rw` (rw is for one address).
- install.sh on this machine (no systemd) over a made-up nmsdir install: state copied and renamed, the config's login groups and PAM service renamed and nothing else in it, the three old groups' members added to the new groups, the old directory kept; then `indir-uninstall --purge`.

### Not verified
- No assistant has called the write tools; they were driven by a test client.
- The nmsdir carry-over has not run on a machine with systemd, nor on a node with a real nmsdir history, nor across a cluster.
- As in v2: no real router has been polled.

## [v2] - 2026-12-01 — Routing neighbors over SNMP, balanced polling with pins and copies, device alerts, MCP tools for devices

### Added
- **Routing neighbors** (`device/snmprouting.go`, `device/eospeers.go`), read every 5 minutes in one shape for every platform: protocol, address, router ID, local address, AS numbers, state, uptime, accepted prefixes, interface and VRF.
  - BGP from CISCO-BGP4-MIB `cbgpPeer2Table` (IPv4 and IPv6, prefixes summed over the address families), else Juniper's BGP4-V2 (`jnxBgpM2`, routing instances named), else BGP4-MIB.
  - OSPF from OSPF-MIB `ospfNbrTable`, OSPFv3 from OSPFV3-MIB `ospfv3NbrTable`. A neighbor counts as up when it is full or two-way.
  - BFD from BFD-STD-MIB, else Juniper's BFD MIB.
  - EOS over its API: `show ip/ipv6 bgp summary vrf all`, `show ip/ipv6 ospf neighbor vrf all`, `show bfd peers`.
  - A table the agent does not have is named under the table (not read: …), not counted as a failure. Sessions are placed on interfaces by longest match on the interfaces' addresses.
- **Events** for routing peers: down (bad), switched off (info), back up (ok), flapped between polls (warn), BGP accepted prefixes fell by half from 10 or more (warn), a new peer that is not up (warn), a peer that was up and is gone (warn).
- **Balanced placement.** Each node publishes how long each of its devices took to poll (rounded to powers of two of 0.25 s, with hysteresis); every 2 minutes each node reads all the nodes' figures (`/cluster/nms/query` op `costs`). Pinned devices are placed first, then the rest from the slowest down, each to its best rendezvous node that is under its share × 1.25 + 1; when every node is full, the least loaded one gets it.
- **Poll from** (`poll_node` on a device; Configure ▸ Devices, column with the cluster's nodes offered): a host name or node ID. That node polls the device while it is up and at the device's site; otherwise the device is shared out as if it were not pinned.
- **Copies** (`nms_copies`, 1 or 2, default 2; Configure ▸ Devices ▸ Checks): the node that polls a device sends its samples, events and latest snapshot every 30 s to a second node of the site (`POST /cluster/nms/replica`), the one that would take the device over. A push that fails is kept and sent later (up to 240 samples a device and 2,000 events). Queries count a sample kept on two nodes once, and an event once.
- **Device alerts** (Configure ▸ Alerts): Device not answering (critical, 2 min), Routing session down (critical, 1 min; sessions switched off on the device left out), Power supply, fan or sensor failed (critical, 2 min), SLA probe failing (warning, 3 min), Device CPU busy and Device memory nearly full (90 % for 15 min), Named interface down (warning, off by default: an interface with a description, up in the configuration and down). Only the node that polls a device raises its alerts.
- **MCP tools** (read-only, through the privacy masking like every answer): `nms_devices`, `nms_device` (parts: interfaces with current rates, health, neighbors, peers, sla, inventory, routes, routing), `nms_history` (if, health, sensors or probe over 15m to 90d, as rows) and `nms_events` (optionally problems only).
- GUI: the device list has a Sessions up column, "Polled by" shows "· pinned", and the filter knows "session down" and "pinned". The device page shows where its copy is kept. The Routing tab opens with the neighbors table (CSV download), with the protocols' raw answers folded below.

### Changed
- `Assign` is now `AssignBalanced` without costs; with no costs and no pins it gives the same owners as v1.
- `Store.Samples` caps a range at 3,660 days.
- The device list's snapshots carry the counts of sessions up and down instead of the sessions.
- `VERSION` is 2.

### Verified
- gofmt, `go vet ./...`, `go test -race ./...` and `node --check` on every script.
- Every MIB column read was checked against the MIB files (netdisco-mibs; BGP4-MIB and OSPF-MIB also against pysnmp's copies). The readers are tested on made-up tables: BGP from all three MIBs including a Juniper instance, OSPF, OSPFv3, BFD both MIBs, and the address index decoding.
- EOS: the parser is tested on JSON in the shape of the EOS command reference (asdot AS numbers included).
- Placement: pins, cost balancing, the cap, the copy node and the cost rounding are unit-tested. Between two services in one process: pushes fail while the copy node is down, then the backlog (samples, events, snapshot) arrives once it answers, and a query over both nodes' events counts each once. The sample de-duplication across nodes is the v1 merge, unchanged.
- End to end against a local net-snmp agent: polling, a device that does not answer raising "Device not answering" 2 min 15 s after start, the Routing tab saying which neighbor MIBs the agent lacks, `poll_node` set in the file and shown as pinned, and the Devices, Routing, Alerts, Devices settings and Checks pages in headless Chrome with no script errors (besides the 401 before login).
- The MCP tools: shaping tested on made-up answers; `nms_devices` and `nms_events` called through the real endpoint.

### Not verified
- No real router or switch has been read: no BGP, OSPF or BFD session has been seen over SNMP or the EOS API. The EOS field names come from documentation, not a switch.
- The cluster parts (cost exchange, copies over HTTP between two machines, pins across nodes) ran only in unit tests, not on a real two-node cluster.
- When a device moves to another node, an open device alert closes on the first node and opens again on the second.
- The MCP tools were not called by an assistant.

## [v1] - 2026-11-30 — NMSDirector: the first release, with a device poller

nmsdir is a new product. Phase 1 of the network management system is below. It still carries a NetFlow, IPFIX and sFlow collector, which v7 removes.

### Added
- **Device inventory** (Configure ▸ Devices, tabs Devices, Logins, Checks and Tags): the driver package of netdir (`source/device/`), with its platforms (SNMP for any vendor, and the API drivers: EOS, NX-OS, IOS-XE, Junos, AOS-CX, FortiOS, PAN-OS, BIG-IP and the others). A device is put on the **gateways** whose nodes poll it (`groups[].devices`; the Gateways column). A gateway is a site. A device on no gateway is kept but not polled.
- **The poller** (`internal/nms`). The work is split between the nodes of each site by weighted rendezvous hashing. Every node works out the same owner for every device with no coordinator, and when a node goes away only its own devices move. A node that takes a device over first fetches the last snapshot from the other nodes, so it doesn't report what it finds as changes. After a start, polling waits up to 30 s for peers that are still being checked. At most 16 devices are polled at once.
  - Every **poll interval** (`poll_s`, 60 s): interfaces and their counters (octets, packets, errors, discards, state, speed), CPU, memory, storage, sensors (power supplies, fans, temperatures), and the SLA probes.
  - Every 5 minutes: LLDP and CDP neighbors, and the routing protocols (BGP, OSPF and BFD on the API platforms).
  - Every **Idle facts** interval (6 h), and when a device is first polled or answers again: the facts, the inventory with serial numbers, and the routing table (5,000 routes kept, and the count).
- **SNMP reads for any vendor** (`device/snmpnms.go`):
  - CPU: CISCO-PROCESS-MIB, falling back to HOST-RESOURCES;
  - memory: CISCO-MEMORY-POOL, falling back to hrStorage RAM;
  - storage from hrStorage;
  - sensors from ENTITY-SENSOR-MIB and CISCO-ENVMON-MIB;
  - the inventory from ENTITY-MIB `entPhysicalTable`;
  - SLA probes from CISCO-RTTMON-MIB (IP SLA: RTT, jitter, loss, MOS) and DISMAN-PING-MIB (Juniper RPM and others). The NMS only reads the results the routers compute; it runs no probes of its own.
  - The vendor now comes from sysObjectID, not a fixed "Cisco".
- **Storage** under `<state>/nms`:
  - one snapshot a device;
  - one line of raw counters a poll, a file a day, gzipped once the day is over;
  - an event log rotated at 32 MB.
  
  Kept for **Keep** days (`nms_keep_days`, 30). Rates are worked out from the raw counters when asked, across the samples of every node, so a device that changed poller has no hole in its charts. A brief overlap is merged.
- **Events**: a device that stops or starts answering, interfaces up and down, neighbors that come or go, a sensor's state, a probe that starts or stops failing, a part added, swapped or removed (by serial number), a software change, a restart.
- **Monitor ▸ Devices**: the cluster's devices with their status, poller, CPU and memory. A device opens on tabs: Interfaces (live rates, charts), Health, Neighbors, SLA, Inventory, Routing and Events, with ranges from an hour to a month. **Monitor ▸ Events**: every device's events, with a filter and CSV.
- API: `GET /api/nms/devices`, `/api/nms/device?name=`, `/api/nms/series?device=&kind=if|health|sensors|probe&key=&range=`, `/api/nms/events`. Between nodes: `POST /cluster/nms/query` (ops `snap`, `snaps`, `samples`, `events`).

### Changed
- A device whose login is missing from the configuration is switched off (and its login cleared) when the file is loaded, with a warning, instead of the file being refused.
- A counter the device did not hand over in a poll is stored as -1, not 0, and gives no rate. A 0 followed by the real value would have drawn a spike.

### Verified
- `TestSNMPResources`, `TestSNMPInventory`, `TestSNMPSLA` and `TestSNMPVendor` against the test agent.
- `assign_test.go`: an even split, only a lost node's devices move, the same answer on every node, sites respected, weights.
- `TestPollerSplitsSamplesAndHandsOver`, `TestThinAverages` and `TestIfSeriesSkipsMissingCounters`.
- `TestV1ConfigStillLoads` now expects the inventory to be kept.
- `gofmt`, `go vet ./...`, `go test -race ./...` and `node --check` all pass.
- **End to end:** the built daemon polled a real net-snmp agent on one node, alongside a device that does not exist. The live agent showed:
  - status *Answering*, vendor Net-SNMP;
  - four interfaces with rates, CPU and memory;
  - storage and the routing table.
  
  The missing device showed *Not answering* and raised an event. The new pages were checked in headless Chrome with no script errors.

### Not verified
- **No real router or switch has been polled.** The Cisco MIBs (CISCO-PROCESS, CISCO-MEMORY-POOL, CISCO-ENVMON, RTTMON, above all the jitter columns) and DISMAN-PING were only tested against the test agent's made-up tables.
- **The split between nodes has only been run in unit tests.** That covers the handover, the snapshot fetched from a peer, and the merge of an overlap. It has not been run on a real multi-node cluster.

### Not done yet (phase 2)
- BGP, OSPF and BFD neighbors over SNMP (BGP4-MIB, OSPF-MIB, BFD-STD-MIB). For now only the API drivers report them, under Routing.
- Rebalancing by polling cost, pinning a device to a node, and copying the samples to a second node (each node keeps only what it polled).
- Alerts on events, and MCP tools for the NMS data.
- The flow collector is still here, so the product does both for now.
