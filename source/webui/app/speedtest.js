"use strict";
// InsightDirector web GUI: the speed test (/speedtest on the gateways' addresses; Configure ▸ Settings ▸ Speed Test).

// Where it is: a row for each gateway's name (or address), and one for its anycast name.  cfg: the configuration as GET /api/config gives it.
const speedTestAt = (cfg) => {
  const set = cfg.settings || {}, port = set.mcp_port && set.mcp_port !== 443 ? ":" + set.mcp_port : "", bare = (a) => String(a || "").split("/")[0], out = [];
  for (const g of cfg.groups || []) {
    if (g.paused_all) continue;
    // the anycast name is in DNS, and answers, only while the gateway has an anycast address that is not paused
    const any = (g.extra_vips || []).filter((x) => !(g.paused_vips || []).includes(x)), name = g.name || bare(g.vip4) || bare(g.vip6) || "gateway " + g.group_id;
    for (const [kind, a] of [["VIP", g.fqdn || bare(g.vip4) || bare(g.vip6)], ["Anycast", any.length ? g.anycast_fqdn || bare(any[0]) : ""]]) {
      const url = "https://" + (a.includes(":") ? "[" + a + "]" : a) + port + "/speedtest";
      if (a && !out.some((x) => x.url === url)) out.push({ gateway: name, kind, url });
    }
  }
  return out;
};

// ── Operate ▸ Speed Test: in the menu while the speed test is on ──
VIEWS.speedtest = {
  async mount(main) {
    const bad = h("div", { "aria-live": "polite" }), body = h("div", {}, h("div", { class: "empty" }, "Loading…"));
    main.append(bad, body);
    try {
      const cfg = (await api("GET", "/api/config", undefined, true)).config || {}, on = ((cfg.settings || {}).speedtest || {}).enabled;
      const rows = on ? speedTestAt(cfg).sort((a, b) => a.gateway.localeCompare(b.gateway, undefined, { numeric: true }) || b.kind.localeCompare(a.kind)) : [];
      const none = (...what) => h("div", { class: "body" }, h("div", { class: "empty" }, ...what));
      clear(body).append(h("div", { class: "card" }, h("header", { class: "bar" }, h("h2", {}, "Speed Test"), h("span", { class: "grow" })),
        !on ? none("The speed test is off. It is switched on under Configure ▸ Settings ▸ Speed Test.") : !rows.length ? none("No gateway is in service.")
          : h("div", { class: "body flush" }, h("div", { class: "scroll" }, h("table", {}, h("thead", {}, h("tr", {}, ["Gateway", "Type", "Address"].map((c) => h("th", {}, c)))),
            h("tbody", {}, rows.map((r) => h("tr", {}, h("td", {}, h("strong", {}, r.gateway)), h("td", {}, r.kind), h("td", {}, h("a", { href: r.url, target: "_blank", rel: "noopener" }, r.url))))))))));
    } catch (e) { clear(body); fail(bad)(e); }
  },
};
