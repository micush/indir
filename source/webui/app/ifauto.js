// Configure ▸ Devices ▸ DNS and ▸ Descriptions: the interfaces of the devices in DNS, and their descriptions written from what is
// connected.  The settings are saved with the rest of the page; the card under them shows what the last run did, or a preview.
"use strict";

const IFDNS_FIELDS = [
  { shared: true, k: "enabled", l: "Register the interfaces of the devices in DNS", t: "bool" },
  { shared: true, k: "ptr", l: "Reverse records too (PTR)", t: "bool", def: true },
  { shared: true, k: "replace", l: "Replace records indir did not write", t: "bool" },
  { shared: true, k: "interval_min", unit: "min", l: "Register every", t: "int", min: 5, max: 10080, def: 60 },
  { shared: true, k: "ttl", unit: "s", l: "Record TTL", t: "int", min: 1, max: 604800, def: 900 },
  { shared: true, k: "devices", l: "Devices to register", t: "rows", rows: "ifdevices" },
  { shared: true, k: "domains", l: "Domains", t: "rows", rows: "ifdomains", hint: "Every device goes into every one of them." },
  { shared: true, k: "rules", l: "Naming rules", t: "rows", rows: "ifdnsrules", hint: "{host} {interface} {type} {port}" },
];
const IFDESC_FIELDS = [
  { shared: true, k: "enabled", l: "Write the interface descriptions", t: "bool" },
  { shared: true, k: "save_config", l: "Save the device's configuration afterwards", t: "bool" },
  { shared: true, k: "interval_min", unit: "min", l: "Update every", t: "int", min: 5, max: 10080, def: 60 },
  { shared: true, k: "offline_days", unit: "days", l: "Remove when offline for", t: "int", min: 0, max: 3650, hint: "0: never." },
  { shared: true, k: "devices", l: "Devices to describe", t: "rows", rows: "ifdevices" },
  { shared: true, k: "rules", l: "Description rules", t: "rows", rows: "ifdescrules", hint: "{neighbor} {neighbor_port} {neighbor_ip} …" },
];

Object.assign(ROW_TABLES, {
  ifdevices: oneCol("ifdevices", "Name or wildcard", "core*, !core-lab*", "Every device."),
  ifdomains: {
    key: "ifdomains", empty: "No domains.", track: true,
    cols: [{ name: "Domain", ph: "net.example.com" }, { name: "TSIG key", secret: true, ph: "optional: NAME:SECRET[:ALG], or a key file" }],
    parse: (d) => [d.domain || "", d.key || ""],
    format: (c) => [{ domain: c[0].trim(), ...(c[1].trim() ? { key: c[1].trim() } : {}) }],
    mark: (c) => !c[0].trim(),
  },
  ifdnsrules: {
    key: "ifdnsrules", empty: "Every interface: {host}-{interface}.",
    cols: [{ name: "Interfaces", ph: "Vlan*, Loopback0" }, { name: "Name", ph: "empty: not registered" }],
    parse: (r) => [r.interfaces || "", r.name || ""],
    format: (c) => [{ interfaces: c[0].trim(), ...(c[1].trim() ? { name: c[1].trim() } : {}) }],
    mark: (c) => !c[0].trim(),
  },
  ifdescrules: {
    key: "ifdescrules", wide: true, empty: "Every interface: {neighbor} {neighbor_port} from LLDP or CDP, {neighbor} from ARP.",
    cols: [{ name: "Interfaces", ph: "Gi*, 1/1/*" }, { name: "Text from LLDP or CDP", ph: "empty: not used" }, { name: "Text from ARP and DNS", ph: "empty: not used" }],
    parse: (r) => [r.interfaces || "", r.neighbor || "", r.host || ""],
    format: (c) => [{ interfaces: c[0].trim(), ...(c[1].trim() ? { neighbor: c[1].trim() } : {}), ...(c[2].trim() ? { host: c[2].trim() } : {}) }],
    mark: (c) => !c[0].trim(),
  },
});
for (const k of ["ifdevices", "ifdomains", "ifdnsrules", "ifdescrules"]) SMALL_TABLES.add(k);

const IFAUTO = (() => {
  const TONE = { failed: "bad", "not ours": "warn", removed: "warn", changed: "ok", added: "ok", set: "ok", ok: "" };
  const kept = { dns: {}, desc: {} };

  // the card under the settings.  spec: {url, title, cols, row(x) -> cells, csv(x) -> cells, words(view, report) -> what is said above the table, buttons: [[label, action, sure]]}
  function results(spec) {
    const msg = h("span", { class: "hint", role: "status" });
    const say = h("div", { class: "hint nomargin" });
    const bar = h("header", { class: "bar" });
    const table = h("div", {});
    const card = h("div", { class: "card" }, bar, h("div", { class: "body" }, say), table);
    let timer = null, waiting = false;
    const buttons = spec.buttons.map(([label, action, sure]) => {
      const b = h("button", { type: "button", class: "btn" }, label);
      b.addEventListener("click", async (ev) => {
        ev.stopPropagation(); // not a config edit
        if (sure && !confirm(sure)) return;
        buttons.forEach((x) => { x.disabled = true; });
        msg.textContent = "Working…";
        waiting = true;
        try { await api("POST", spec.url, { action }); } catch (e) {
          waiting = false;
          buttons.forEach((x) => { x.disabled = false; });
          if (e.message === "unauthenticated") throw e;
          msg.textContent = "Not started: " + e.message;
          return;
        }
        load();
      });
      return b;
    });
    // a value too long for its column is cut with "…", and the whole of it is the tooltip
    const cell = (c) => { const td = h("td", {}, c || h("span", { class: "muted" }, "–")); if (c) tipWhenCut(td, () => c); return td; };
    function draw(v, nodes) {
      const prev = !!v.preview, part = v.preview || v.last || v.report, r = part && (part.report || part);   // DNS: a part has the nodes beside the report
      clear(bar).append(h("h2", {}, tc(prev ? "Preview" : "Last run")), h("span", { class: "grow" }));
      clear(table);
      clear(say).append(...spec.words(v, r, prev, (id) => nodes[id] || id).flatMap((x) => (x ? [h("div", {}, x)] : [])));
      const rows = (r && r.rows) || [];
      if (!rows.length) return;
      const pg = DATAVIEW.pager(() => paint(), 25, kept[spec.key]);
      const trs = rows.map((x) => {
        const cells = spec.row(x), res = spec.result(x, prev);
        const tr = h("tr", {}, cells.map(cell), h("td", { class: "ifres" }, TONE[x.result] ? pill(res, TONE[x.result] + " tiny") : res, x.error ? h("div", { class: "hint" }, x.error + (x.node ? " (on " + (nodes[x.node] || x.node) + ")" : "")) : null));
        tr.dataset.text = cells.concat(res, x.error || "").join(" ");
        return tr;
      });
      const tbody = h("tbody", {});
      function paint() { clear(tbody).append(...pg.slice(trs, (tr) => tr.dataset.text)); }
      paint();
      const cols = spec.cols.concat("Result");
      bar.append(pg.el, csvButton(spec.title, () => [cols.concat("Detail"), ...rows.map((x) => spec.row(x).concat(spec.result(x, prev), x.error || ""))]));
      table.append(h("div", { class: "body flush" }, h("div", { class: "scroll" }, h("table", { class: "ifauto " + spec.key }, h("thead", {}, h("tr", {}, cols.map((c) => h("th", {}, c)))), tbody))));
      if (r.more) say.append(h("div", {}, r.more.toLocaleString() + " more are not listed."));
    }
    async function load() {
      clearTimeout(timer);
      try {
        const a = await api("GET", spec.url), v = a.data;
        draw(v, a.nodes || {});
        buttons.forEach((x) => { x.disabled = !!v.running; });
        if (v.running) msg.textContent = "Working…";
        else if (waiting || msg.textContent === "Working…") { msg.textContent = ""; waiting = false; }
        if (v.running) timer = setTimeout(() => { if (card.isConnected) load(); }, 2000);
      } catch (e) {
        if (e.message === "unauthenticated") throw e;
        buttons.forEach((x) => { x.disabled = false; });
        msg.textContent = e.message;
      }
    }
    load().catch(() => {});
    return { card, bar: h("div", { class: "toolbar nomargin" }, buttons, msg) };
  }

  const count = (r, words) => words.filter(([k]) => r.counts[k]).map(([k, w]) => r.counts[k].toLocaleString() + " " + w).join(" · ");
  const nextWord = (v) => (v.enabled ? (v.next * 1000 <= Date.now() + 60000 ? "Next: within a few minutes." : "Next: " + dateTime(v.next * 1000) + ".") : "Off: nothing is changed on its own.");

  function dns(conf) {
    conf = conf || {};
    const fs = fieldset(IFDNS_FIELDS, { ...conf, ptr: !conf.no_ptr });
    const res = results({
      key: "dns", url: "/api/nms/ifdns", title: "Interfaces in DNS", cols: ["Name", "Type", "Value", "Was", "Device"],
      row: (x) => [x.name, x.type, x.value || "", x.was || "", x.device || ""],
      result: (x, prev) => (prev ? { added: "to add", changed: "to change", removed: "to remove" }[x.result] || x.result : x.result),
      words: (v, r, prev, node) => {
        if (!r) return ["Nothing registered yet.", nextWord(v)];
        const part = prev ? v.preview : v.last, nodes = (part.nodes || []).slice().sort((a, b) => node(a.node).localeCompare(node(b.node)));
        const w = prev ? [["added", "to add"], ["changed", "to change"], ["removed", "to remove"], ["ok", "right"], ["not ours", "not ours"], ["no zone", "without a reverse zone"], ["failed", "failed"]]
          : [["added", "added"], ["changed", "changed"], ["removed", "removed"], ["ok", "right"], ["not ours", "not ours"], ["no zone", "without a reverse zone"], ["failed", "failed"]];
        const share = (n) => node(n.node) + (n.state === "done" ? " " + n.names.toLocaleString() : n.state === "working" ? " (working)" : " (did not answer)");
        return [
          (prev ? "Preview of " + dateTime(part.at * 1000) + ", nothing was changed: " : (part.action === "remove" ? "Removal of " : "") + dateTime(part.at * 1000) + ": ") + (r.error || count(r, w) || "no interface with an address"),
          ...(r.zones || []).map((z) => z.domain + ": " + (z.error || "zone " + z.zone + " on " + z.server + (z.signed ? ", signed" : ", not signed"))),
          nodes.length > 1 ? "Names by node: " + nodes.map(share).join(" · ") : "",
          ...nodes.flatMap((n) => (n.notes || []).map((t) => node(n.node) + ": " + t + ".")),
          nextWord(v)];
      },
      buttons: [["Preview", "preview"], ["Register now", "run"], ["Remove records", "remove", "Remove every record indir registered for the interfaces?\n\nWhile this is switched on they are registered again at the next run."]],
    });
    const get = () => {
      const v = fs.get(), o = {};
      if (v.enabled) o.enabled = true;
      if (!v.ptr) o.no_ptr = true;
      if (v.replace) o.replace = true;
      if (v.interval_min && v.interval_min !== 60) o.interval_min = v.interval_min;
      if (v.ttl && v.ttl !== 900) o.ttl = v.ttl;
      for (const k of ["devices", "domains", "rules"]) if (v[k].length) o[k] = v[k];
      return Object.keys(o).length ? { interface_dns: o } : {};
    };
    return { el: fs.el, bar: res.bar, card: res.card, get };
  }

  function desc(conf) {
    conf = conf || {};
    const fs = fieldset(IFDESC_FIELDS, { ...conf, interval_min: conf.interval_min || 60, offline_days: conf.offline_days == null ? 7 : conf.offline_days });
    const FROM = { lldp: "LLDP", cdp: "CDP", arp: "ARP and DNS", offline: "offline" };
    const res = results({
      key: "desc", url: "/api/nms/ifdesc", title: "Interface descriptions", cols: ["Device", "Interface", "Description", "Was", "From"],
      row: (x) => [x.device, x.port, x.text || "", x.was || "", FROM[x.from] || x.from || ""],
      result: (x, prev) => x.result === "several" ? "several neighbors" : (prev ? { set: "to write", removed: "to remove" }[x.result] || x.result : x.result === "set" ? "written" : x.result),
      words: (v, r, prev) => {
        if (!r) return ["No description written yet.", nextWord(v)];
        return [
          (prev ? "Preview of " + dateTime(r.at * 1000) + ", nothing was changed: " : dateTime(r.at * 1000) + ": ") + r.devices.toLocaleString() + (r.devices === 1 ? " device" : " devices")
            + (r.devices ? " · " + (count(r, [["set", prev ? "to write" : "written"], ["removed", prev ? "to remove" : "removed"], ["ok", "right"], ["kept", "written by hand, left alone"], ["several", "with several neighbors"], ["nothing", "offline or nothing known to be connected"], ["failed", "failed"]]) || "no interfaces") : ""),
          ...(r.skipped || []).slice(0, 10).map((x) => "Passed over: " + x), (r.skipped || []).length > 10 ? "and " + (r.skipped.length - 10) + " more passed over" : "",
          ...(v.node_errors || []).map((x) => "Node " + x.node + " did not answer: " + x.error), nextWord(v)];
      },
      buttons: [["Preview", "preview"], ["Update now", "run"]],
    });
    const get = () => {
      const v = fs.get(), o = {};
      if (v.enabled) o.enabled = true;
      if (v.save_config) o.save_config = true;
      if (v.interval_min && v.interval_min !== 60) o.interval_min = v.interval_min;
      if (v.offline_days !== 7) o.offline_days = v.offline_days;
      for (const k of ["devices", "rules"]) if (v[k].length) o[k] = v[k];
      return Object.keys(o).length ? { interface_descriptions: o } : {};
    };
    return { el: fs.el, bar: res.bar, card: res.card, get };
  }
  return { dns, desc };
})();
