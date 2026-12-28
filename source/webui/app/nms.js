"use strict";
// InsightDirector web GUI: the network management pages, Devices and Monitor ▸ Events (internal/nms).

// ── shared helpers of the two pages ──
const NMS = (() => {
  const bits = (v) => (v >= 1e9 ? (v / 1e9).toFixed(2) + " Gb/s" : v >= 1e6 ? (v / 1e6).toFixed(v >= 1e8 ? 0 : 2) + " Mb/s" : v >= 1e3 ? (v / 1e3).toFixed(v >= 1e5 ? 0 : 1) + " kb/s" : Math.round(v) + " b/s");
  const pct = (v) => (v == null ? "–" : (v >= 10 ? Math.round(v) : Number(v).toFixed(1)) + "%");
  const num = (v, d = 1) => (v == null ? "–" : Number(v).toFixed(Number.isInteger(v) ? 0 : d));
  const perSec = (v) => (!v ? "0" : v >= 100 ? Math.round(v).toLocaleString() : v >= 1 ? v.toFixed(1) : v.toFixed(2)) + "/s";
  const ago = (u) => { if (!u) return "never"; const s = Math.max(0, Math.floor(Date.now() / 1000 - u)); return s < 90 ? s + " s ago" : s < 5400 ? Math.round(s / 60) + " min ago" : s < 172800 ? Math.round(s / 3600) + " h ago" : Math.round(s / 86400) + " d ago"; };
  const dur = (s) => (!s ? "–" : s >= 86400 ? Math.floor(s / 86400) + "d " + Math.floor((s % 86400) / 3600) + "h" : s >= 3600 ? Math.floor(s / 3600) + "h " + Math.floor((s % 3600) / 60) + "m" : Math.floor(s / 60) + "m");
  // times of alerts and events: the browser's time zone (the default) or UTC; one choice for both pages, kept in the browser
  let localTime = true;
  try { localTime = localStorage.getItem("alerts_local_time") !== "0"; } catch (e) {}
  const useLocal = (v) => { if (v === undefined) return localTime; localTime = !!v; try { localStorage.setItem("alerts_local_time", localTime ? "1" : "0"); } catch (e) {} return localTime; };
  const when = (u) => (localTime ? dateTime(u * 1000) : dateTime(u * 1000, { timeZone: "UTC" }) + " UTC");
  const localBox = (change) => { const b = h("input", { type: "checkbox", checked: localTime }); b.addEventListener("change", () => { useLocal(b.checked); change(); });
    return h("label", { class: "nt-opt", title: "Checked: times in your browser's time zone; unchecked: UTC" }, b, " Local time"); };
  const STATUS = { ok: ["ok", "Up"], alert: ["warn", "Alert"], warn: ["warn", "Degraded"], bad: ["bad", "Down"], none: ["info", "Not polled yet"], off: ["", "Disabled"], orphan: ["bad", "No poller"] };   // alert: up, with an open alert
  const statusWord = (st) => (STATUS[st] || ["", st])[1];
  const statusOf = (row) => (row.disabled ? "off" : !row.poller ? (row.pending ? "none" : "orphan") : row.snap ? row.snap.status : "none");
  // health is the score of the ring on the Dashboard and on Devices, and what lowers it. devs: [{name, state}]; open: the
  // open alerts that are not silenced, by device name. Each part's n is a number of devices and its q finds them in the
  // Devices filter (deviceMarks), so the card names what it counts.
  const WHY = [["down", "bad", 1, "down", "is:down"], ["orphan", "bad", 1, "with no poller", "is:nopoller"], ["crit", "bad", 1, "with critical alerts", "is:critical"],
    ["partly", "warn", 0.5, "degraded", "is:degraded"], ["alert", "warn", 0.5, "with other alerts", "is:alerting"], ["unpolled", "info", 1, "not polled yet", "is:unpolled"]];
  const whyOf = (state, list) => (state === "bad" ? "down" : state === "orphan" ? "orphan" : state === "warn" ? "partly" : state === "none" ? "unpolled"
    : state === "ok" && list && list.length ? (list.some((a) => a.severity === "critical" && !a.acked) ? "crit" : "alert") : "");
  const health = (devs, open) => {
    const n = {};
    let counted = 0, lost = 0, lowering = 0;
    for (const d of devs) {
      if (d.state === "off") continue;
      counted++;
      const w = whyOf(d.state, open[d.name]);
      if (w) { n[w] = (n[w] || 0) + 1; lowering++; lost += WHY.find((x) => x[0] === w)[2]; }
    }
    const parts = WHY.filter((x) => n[x[0]]).map(([key, cls, , words, q]) => ({ key, cls, n: n[key], q, text: n[key] + " " + (key === "alert" && !n.crit ? "with alerts" : words) }));
    return { counted, lowering, parts, score: counted ? Math.max(0, (counted - lost) / counted) : 1 };
  };
  // the words of a device in the Devices filter that the card's parts search for
  const STATE_MARK = { ok: "is:up is:answering", warn: "is:degraded is:partly", bad: "is:down", orphan: "is:nopoller", none: "is:unpolled", off: "is:disabled" };   // is:answering and is:partly: the words before v430
  const deviceMarks = (state, list) => [STATE_MARK[state] || "", { crit: "is:critical", alert: "is:alerting" }[whyOf(state, list)] || ""].join(" ").trim();
  const healthWhy = (parts, go) => (parts.length ? h("div", { class: "dash-why" }, parts.map((p) => h("button", { type: "button", class: "dash-why-b " + p.cls, title: "Show these devices",
    onclick: (e) => { e.stopPropagation(); go(p.q); } }, p.text))) : null);
  const statusPill = (st, title) => { const [cls, word] = STATUS[st] || ["", st]; return h("span", { class: "pill " + cls, title: title || null }, word); };
  // A state, however the device spells it ("Norm", "NotExist", "not-present"): fine is green, an empty slot grey, a warning amber,
  // anything else red.  The alert rules read states the same way (internal/nms partOK).
  const stateKey = (s) => String(s || "").toLowerCase().replace(/[\s_-]+/g, "");
  const STATE_FINE = new Set(["ok", "normal", "norm", "good", "green", "running", "up", "on", "online", "connected", "poweron", "completed", "working"]);
  const STATE_EMPTY = new Set(["notpresent", "notexist", "notexists", "absent", "notinstalled", "empty", "inactive"]);
  const STATE_WARN = new Set(["warning", "warn", "minor", "degraded"]);
  const stateClass = (s) => { const k = stateKey(s); return STATE_FINE.has(k) ? "ok" : STATE_EMPTY.has(k) ? "" : STATE_WARN.has(k) ? "warn" : "bad"; };
  const statePill = (s) => { if (!s) return h("span", { class: "muted" }, "–"); return h("span", { class: "pill " + stateClass(s) }, s); };
  const SEV = { ok: "ok", info: "info", warn: "warn", bad: "bad" };
  // a chart series on a regular grid: the gaps (no value, or a stretch between two polls longer than the step allows) are -1
  function grid(ser, step) {
    const T = (ser && ser.t) || [];
    if (T.length < 2) return null;
    const st = ser.step || step || 60, start = T[0], n = Math.min(5000, Math.round((T[T.length - 1] - start) / st) + 1);
    const idx = T.map((t) => Math.min(n - 1, Math.round((t - start) / st)));
    // a slot that no poll fell in (polls a little late or early land two slots apart) is not a gap in the data: it is drawn across
    // when the slots on both sides have a value; a slot the daemon sent as empty (a restart, a long silence) stays a gap
    const taken = new Set(idx);
    const col = (k, f = (v) => v) => {
      const a = new Array(n).fill(-1);
      ((ser.values || {})[k] || []).forEach((v, i) => { if (v != null) a[idx[i]] = f(v); });
      for (let i = 1; i < n - 1; i++) {
        if (taken.has(i) || a[i] !== -1) continue;
        let j = i; while (j < n && !taken.has(j)) j++;
        if (j >= n || j - i > 3 || a[i - 1] < 0 || a[j] < 0) { i = j; continue; }
        for (let m = i; m < j; m++) a[m] = a[i - 1] + ((a[j] - a[i - 1]) * (m - i + 1)) / (j - i + 1);
        i = j;
      }
      return a;
    };
    return { d: { n, start, step: st, from: start, to: T[T.length - 1] }, col };
  }
  const RANGES = [["1h", "Last Hour"], ["6h", "6 Hours"], ["1d", "Last Day"], ["7d", "Last Week"], ["30d", "Last Month"], ["90d", "90 Days"], ["180d", "6 Months"], ["365d", "1 Year"]];
  // A range is one of RANGES, chosen dates as "c:FROM:TO" (unix seconds), or one of RANGES moved back in time as "p:7d:FROM:TO".
  const movedBase = (r) => { const m = /^p:(\w+):/.exec(r || ""); return m ? m[1] : ""; };
  const customRange = (r) => { const m = /^(?:c|p:\w+):(\d+):(\d+)$/.exec(r || ""); return m ? { from: +m[1], to: +m[2] } : null; };
  const rangeQuery = (r) => { const c = customRange(r); return c ? "from=" + c.from + "&to=" + c.to : "range=" + r; };
  const rangeSpan = (r) => {   // its start and end, unix seconds
    const c = customRange(r);
    if (c) return c;
    const to = Math.floor(Date.now() / 1000), n = parseInt(r, 10) || 1;
    return { from: to - n * (/h$/.test(r) ? 3600 : 86400), to };
  };
  // a range moved so many seconds back in time; one that reaches the present again is the plain range
  const moveRange = (r, secs) => {
    const s = rangeSpan(r), base = movedBase(r) || (customRange(r) ? "" : r), from = Math.round(s.from - secs), to = Math.round(s.to - secs);
    return !base ? "c:" + from + ":" + to : to >= Date.now() / 1000 - (to - from) / 200 ? base : "p:" + base + ":" + from + ":" + to;
  };
  // the dates of a stretch of time, for reading: with the time of day when it is short
  function spanText(s) {
    const a = s.from * 1000, b = s.to * 1000;
    if (s.to - s.from > 2 * 86400) return dateYmd(a) + " – " + dateYmd(b);
    const hm = (t) => new Date(t).toLocaleTimeString([], { hour: "2-digit", minute: "2-digit" });
    return dateYmd(a) + " " + hm(a) + " – " + (dateYmd(a) === dateYmd(b) ? "" : dateYmd(b) + " ") + hm(b);
  }
  // The time range list; "Custom Dates…" opens two date fields beside it, and both days are included.
  function rangeBar(cur, set) {
    const base = movedBase(cur), c = base ? null : customRange(cur), now = rangeSpan(cur);
    const ymd = (t) => { const d = new Date(t * 1000); return d.getFullYear() + "-" + two(d.getMonth() + 1) + "-" + two(d.getDate()); };
    const day = (label, v) => h("input", { type: "date", "aria-label": label, value: ymd(v), max: ymd(Date.now() / 1000) });
    const fromIn = day("From date", now.from), toIn = day("To date", now.to);
    const apply = () => {
      const a = new Date(fromIn.value + "T00:00:00").getTime() / 1000, b = new Date(toIn.value + "T23:59:59").getTime() / 1000;
      if (!(a > 0 && b > a && b - a <= 3660 * 86400)) { flash("Pick a From date that is not after the To date (10 years at most).", true); return; }
      delete box.dataset.editing;
      show("c:" + Math.floor(a) + ":" + Math.floor(b));
      set("c:" + Math.floor(a) + ":" + Math.floor(b));
    };
    const dates = h("span", { class: "rangedates" + (c ? "" : " hidden") }, fromIn, h("span", { class: "muted" }, "to"), toIn, h("button", { type: "button", class: "btn", onclick: apply }, "Show"));
    const sel = h("select", { "aria-label": "Time range", onchange: (e) => {
      if (e.target.value === "custom") { box.dataset.editing = "1"; dates.classList.remove("hidden"); fromIn.focus(); return; }
      delete box.dataset.editing;
      dates.classList.add("hidden");
      show(e.target.value);
      set(e.target.value);
    } }, RANGES.map(([v, l]) => h("option", { value: v }, l)), h("option", { value: "custom" }, "Custom Dates…"));
    sel.value = c ? "custom" : base || cur;
    // moved back in time (the charts were dragged): the dates shown, and the way back to the present
    const at = h("span", { class: "rangeat" });
    const show = (r) => {
      const m = movedBase(r), s = customRange(r);
      if (s && !m) { fromIn.value = ymd(s.from); toIn.value = ymd(s.to); }
      clear(at).append(...(m ? [h("span", {}, spanText(s)), h("a", { href: "#", onclick: (e) => { e.preventDefault(); show(m); set(m); } }, "Now")] : []));
    };
    show(cur);
    const box = h("span", { class: "rangepick", oninput: (e) => { if (e.target.type === "date") box.dataset.editing = "1"; } }, sel, dates, at);
    box.showRange = show;
    return box;
  }
  function eventsTable(evs, withDevice, open) {
    if (!evs.length) return h("div", { class: "empty" }, "No changes in this range.");
    return h("div", { class: "scroll" }, h("table", {},
      h("thead", {}, h("tr", {}, ["When", ...(withDevice ? ["Device"] : []), "Kind", "What", "Polling Node"].map((x) => h("th", {}, x)))),
      h("tbody", {}, evs.map((e) => h("tr", {},
        h("td", { class: "mono", title: new Date(e.t * 1000).toISOString() }, when(e.t)),
        ...(withDevice ? [h("td", {}, open ? h("a", { href: "#", onclick: (ev) => { ev.preventDefault(); open(e.device); } }, e.device) : e.device)] : []),
        h("td", {}, h("span", { class: "pill " + (SEV[e.severity] || "") }, e.kind)),
        h("td", { class: "wrap" }, e.text),
        h("td", { class: "mono muted" }, e.nodeName || e.node || ""))))));
  }
  // open: Devices on one device (VIEWS.devices is made further down this file, so it is looked up when called)
  const open = (name) => VIEWS.devices.open(name);
  // the device's memory in use, as the daemon reckons it (device.MemoryPercent): the fullest memory the device reports as its
  // own, else its Processor pool, else the fullest pool that is not full by design (IOS-XE's lsmpi_io, the reserve pools)
  function memPct(ms) {
    ms = ms || [];
    const top = (l) => (l.length ? Math.max(...l.map((x) => x.used_percent || 0)) : -1);
    const own = ms.filter((x) => !x.pool);
    if (own.length) return top(own);
    const proc = ms.filter((x) => (x.name || "").toLowerCase() === "processor");
    if (proc.length) return top(proc);
    return top(ms.filter((x) => !/lsmpi|^reserve/i.test(x.name || "")));
  }
  // poll a device again now (the node that polls it does so within a couple of seconds)
  const flash = (text, bad) => {
    const t = h("div", { class: "kit-toast" + (bad ? " bad" : ""), role: "status" }, text);
    document.body.append(t);
    setTimeout(() => t.remove(), bad ? 6000 : 2500);
  };
  const recheck = async (name) => {
    try { await api("POST", "/api/nms/recheck?name=" + encodeURIComponent(name), {}); flash("Rechecking " + name + "…"); }
    catch (e) { flash(e.message || String(e), true); }
  };
  // Backup: the ConfigDirector that holds the device pulls its configuration now
  const backupNow = async (name) => {
    flash("Backing up " + name + "…");
    try { const m = (await api("POST", "/api/nms/backup?name=" + encodeURIComponent(name), {})).data.message; flash(m); return m; }
    catch (e) { flash(e.message || String(e), true); return null; }
  };
  return { flash, recheck, backupNow, bits, pct, num, perSec, ago, dur, when, statusOf, statusWord, statusPill, statePill, stateClass, grid, rangeBar, rangeQuery, rangeSpan, customRange, movedBase, moveRange, spanText, eventsTable, open, memPct, localBox, useLocal, health, healthWhy, deviceMarks };
})();

// Import: what a server (Observium, IP Fabric, ...) knows, listed first, then added to the inventory
async function importDevices(name, done) {
  let inv;
  try { inv = (await api("GET", "/api/nms/inventory")).data; } catch (e) { NMS.flash(e.message, true); return; }
  const src = (inv.devices || []).find((x) => x.name === name);
  if (!src) { NMS.flash("No device " + name + " in the inventory.", true); return; }
  const login = h("select", {}, h("option", { value: "" }, "none (add paused)"), (inv.logins || []).map((l) => h("option", { value: l }, l)));
  const gws = (inv.gateways || []).map((g) => [g.id, h("input", { type: "checkbox", checked: (src.gateways || []).includes(g.id) }), g.name || "gateway " + g.id]);
  const err = h("div", { "aria-live": "polite" }), out = h("pre", { class: "mono small import-list" }, "Asking " + name + "…");
  // the devices to pick from (Ctrl-click, Shift-click), what is left out, and the count above them
  const pick = h("select", { multiple: true, size: "12", class: "mono small import-pick", "aria-label": "Devices to import", hidden: true });
  const count = h("div", { class: "small", "aria-live": "polite" });
  const left = h("pre", { class: "mono small import-list" }), leftSum = h("summary", {}), leftBox = h("details", { hidden: true }, leftSum, left);
  const go = h("button", { class: "btn primary", type: "submit", disabled: true }, "Import");
  // the filter narrows the preview, and Import adds only what it shows
  const q = h("input", { type: "text", autocomplete: "off", spellcheck: "false", placeholder: "phx !linux OR os=nxos" });
  let preview = null;
  const words = (d) => [d.name, d.address, d.platform, PLATFORM_LABEL[d.platform] || "", ...(d.tags || [])].join(" ").toLowerCase();
  const shown = () => { const f = parseFilter(q.value); return preview.added.filter((d) => f.match((w) => hasWord(words(d), w))); };
  // what Import adds: the picked ones, or all that is listed when none is picked
  const chosen = () => { const sel = new Set([...pick.selectedOptions].map((o) => o.value)); return shown().filter((d) => !sel.size || sel.has(d.name)); };
  const mark = () => {
    const n = chosen().length, picked = pick.selectedOptions.length;
    count.textContent = "To import: " + n + (picked ? " picked of " + pick.options.length + " listed" : "");
    go.disabled = !n;
    go.textContent = "Import " + n;
  };
  const line = (d) => (d.name.padEnd(20) + " " + (PLATFORM_LABEL[d.platform] || d.platform).padEnd(18) + " " + d.address).replace(/ /g, "\u00a0");
  const paint = () => {
    if (!preview || go.hidden) return;
    const f = parseFilter(q.value), was = new Set([...pick.selectedOptions].map((o) => o.value));
    clear(pick).append(...shown().map((d) => { const o = h("option", { value: d.name }, line(d)); o.selected = was.has(d.name); return o; }));
    const skipped = preview.skipped.filter((s) => f.match((w) => hasWord((s.name + " " + (s.os || "") + " " + s.reason).toLowerCase(), w)));
    leftBox.hidden = !skipped.length;
    leftSum.textContent = "Skipped: " + skipped.length;
    left.textContent = skipped.map((s) => s.name.padEnd(20) + " " + s.reason).join("\n");
    out.hidden = true; pick.hidden = false;
    mark();
  };
  q.addEventListener("input", paint);
  pick.addEventListener("change", mark);
  const ask = (dry) => api("POST", "/api/nms/import", { device: name, dry_run: dry, login: login.value, gateways: gws.filter((g) => g[1].checked).map((g) => g[0]), ...(!dry && preview ? { only: chosen().map((d) => d.name) } : {}) });
  const text = (r) => "Imported: " + r.added.length + "\n" +
    r.added.map((d) => "  " + d.name.padEnd(20) + " " + (PLATFORM_LABEL[d.platform] || d.platform).padEnd(18) + " " + d.address).join("\n") +
    (r.skipped.length ? "\n\nSkipped: " + r.skipped.length + "\n" + r.skipped.map((s) => "  " + s.name.padEnd(20) + " " + s.reason).join("\n") : "");
  const filterBox = h("div", { class: "grid" }, h("label", { class: "f wide" }, "Filter", q, h("span", { class: "hint" }, "Ctrl or Shift click picks. None picked: all listed.")));
  dialog("Import devices from " + name, (close) => [h("form", { onsubmit: async (e) => {
    e.preventDefault();
    go.disabled = true; clear(err);
    try {
      const r = (await ask(false)).data;
      out.textContent = text(r); go.hidden = true; out.hidden = false;
      for (const el of [pick, count, leftBox, filterBox]) el.hidden = true;
      if (done) done();
    }
    catch (ex) { go.disabled = false; errorBox(err, ex.message); }
  } },
    h("div", { class: "grid" }, h("label", { class: "f wide" }, "SNMP login", login, h("span", { class: "hint" }, "SNMP devices get it and are polled. Others are added paused.")),
      gws.length ? h("div", { class: "f wide" }, "Gateways", h("div", { class: "import-gws" }, gws.map((g) => h("label", { class: "f check" }, g[1], g[2]))), h("span", { class: "hint" }, "Their nodes poll the devices. None: not polled.")) : null),
    count, out, pick, filterBox, leftBox,
    err, h("div", { class: "toolbar" }, go, h("button", { class: "btn", type: "button", onclick: close }, "Close")))]);
  try { preview = (await ask(true)).data; paint(); }
  catch (ex) { out.textContent = ""; errorBox(err, ex.message); }
}

// ── Devices, Monitor  (API: GET /api/nms/devices, /api/nms/device, /api/nms/series, /api/nms/events) ─────
// The list: every device of the inventory, which node polls it, and what it said last time.  A row opens the device: its facts,
// then a tab for each part (interfaces, health, neighbors, SLA probes, inventory, routing, events), with charts over a time range.
VIEWS.devices = (() => {
  const REFRESH_MS = 10000;
  let main, bad, body, lastAt = 0, seq = 0, busy = 0, list = null, listAt = 0, nodes = {}, pollS = 60;
  const kept = { q: "", tab: 0, range: "1h", ifSel: null, probeSel: null, logQ: "", logSev: "" };
  const nodeName = (id) => (!id ? "–" : nodes[id] || id);

  // ── the list ──
  // Drawn like the Dashboard: a health ring and a tile per state (a tile filters the list to its devices), then every device
  // as a card (its state's colour, CPU and memory as bars) or, with Table, as the rows of a table.
  const svl = (tag, attrs, ...kids) => {
    const el = document.createElementNS("http://www.w3.org/2000/svg", tag);
    for (const [k, v] of Object.entries(attrs || {})) if (v != null) el.setAttribute(k, v);
    for (const c of kids) el.append(c);
    return el;
  };
  let ringN = 0, listDrawn = false, alerting = {};   // alerting: device name → its open alerts (not silenced), from every node
  // several devices picked with Ctrl/⌘-click or Shift-click (cards and table), for right-click ▸ Pause / Resume on all of them
  const picked = new Set();
  let anchor = null, pickOrder = [], shownAll = 0, countEl = null;   // pickOrder: the names as the list shows them (all pages)
  const DEV_CLS = { ok: "ok", warn: "warn", bad: "bad", orphan: "bad", none: "idle", off: "paused" };
  const shownState = (r) => { const st = NMS.statusOf(r); return st === "ok" && (alerting[r.name] || []).length ? "alert" : st; };   // the status a person sees
  const ICONS = {
    ok: "M5 12l4 4 10-10",
    warn: "M12 4l9 16H3zM12 10v4M12 17h.01",
    bad: "M6 6l12 12M18 6L6 18",
    orphan: "M12 3v4M12 17v4M3 12h4M17 12h4M8 8l-2-2M16 8l2-2M8 16l-2 2M16 16l2 2",
  };
  try { kept.view = localStorage.getItem("indir.devices.view") || "cards"; } catch (_) { kept.view = "cards"; }
  // right-click on a device of the list: Edit, Recheck and the network tools
  // the network tools, then Add, Edit, Delete, Recheck (a read-only session has no Add, Edit or Delete)
  const devMenu = (r) => rowMenu([...(r.address ? [...netToolMenu(r.address), ...(r.platform === "ios" ? [["SNMP walk", () => snmpWalkDialog(r.name)]] : []), "-"] : []), ...(canEdit() ? [["Add", () => deviceDialog(null)], ["Duplicate", () => deviceDialog(null, r.name)], ["Edit", () => editDevice(r.name)], [r.disabled ? "Resume" : "Pause", () => setPaused(r.name, !r.disabled)], ["Delete", () => deleteDevice(r.name), "danger"]] : []), ...(canEdit() && IMPORT_FROM.has(r.platform) ? [["Import devices", () => importDevices(r.name, load)]] : []), ...(canEdit() ? [["Backup", () => NMS.backupNow(r.name)]] : []), ["Recheck", () => NMS.recheck(r.name)], ...(canReboot(r.platform) ? ["-", ["Reboot…", () => rebootDialog(r.name), "danger"]] : [])]);
  const countRows = () => { if (countEl) countEl.textContent = (pickOrder.length === shownAll ? shownAll + " devices" : pickOrder.length + " of " + shownAll) + (picked.size > 1 ? " · " + picked.size + " selected" : ""); };
  const paintPicked = () => { for (const el of body.querySelectorAll("[data-device]")) el.classList.toggle("picked", picked.has(el.dataset.device)); countRows(); };
  const unpick = () => { picked.clear(); anchor = null; paintPicked(); };
  document.addEventListener("keydown", (e) => { if (e.key === "Escape" && picked.size && !dev && state.tab === "devices") unpick(); });
  // a click with Ctrl, ⌘ or Shift picks devices and does not open one (a read-only session has nothing to do with a selection)
  const selectable = (el, name) => {
    const modified = (e) => canEdit() && e.button === 0 && (e.ctrlKey || e.metaKey || e.shiftKey)
      && !(e.ctrlKey && !e.metaKey && /Mac/.test(navigator.platform));   // on a Mac, Ctrl-click is the right click
    el.addEventListener("mousedown", (e) => { if (modified(e)) e.preventDefault(); }, true);   // no text selection
    el.addEventListener("dblclick", (e) => { if (modified(e)) { e.preventDefault(); e.stopPropagation(); } }, true);
    el.addEventListener("click", (e) => {
      if (!modified(e)) return;
      e.preventDefault(); e.stopPropagation();
      const a = pickOrder.indexOf(anchor), b = pickOrder.indexOf(name);
      if (e.shiftKey && a >= 0) {
        if (!e.ctrlKey && !e.metaKey) picked.clear();
        for (const n of pickOrder.slice(Math.min(a, b), Math.max(a, b) + 1)) picked.add(n);
      } else {
        if (!picked.delete(name)) picked.add(name);
        anchor = name;
      }
      paintPicked();
    }, true);
    return el;
  };
  const setPausedAll = async (names, off) => {
    try { await api("POST", "/api/nms/inventory", { op: "change", names, set: { disabled: off } }); unpick(); load(); } catch (e) { NMS.flash(e.message, true); }
  };
  // right-click: on one of several picked devices, the menu for all of them; on any other, the selection goes and the device's own menu shows
  const itemMenu = (r) => (e) => {
    if (picked.size && !picked.has(r.name)) unpick();
    if (picked.size < 2) return devMenu(r)(e);
    const rows = (list.devices || []).filter((x) => picked.has(x.name));
    rowMenu([false, true].flatMap((paused) => {
      const names = rows.filter((x) => !!x.disabled === paused).map((x) => x.name);
      return names.length ? [[(paused ? "Resume " : "Pause ") + names.length + (names.length === 1 ? " device" : " devices"), () => setPausedAll(names, !paused)]] : [];
    }))(e);
  };
  // a middle click opens the device in a new browser tab (the page reads "#devices/<name>" when it starts)
  const middle = (name) => ({
    onmousedown: (e) => { if (e.button === 1) e.preventDefault(); },   // no auto-scroll cursor
    onauxclick: (e) => { if (e.button !== 1) return; e.preventDefault(); window.open(location.pathname + location.search + "#devices/" + encodeURIComponent(name), "_blank", "noopener"); },
  });

  function drawList() {
    loadWrites();
    const rows = list.devices || [];
    const counts = { ok: 0, warn: 0, bad: 0, none: 0, orphan: 0, off: 0 };
    for (const r of rows) counts[NMS.statusOf(r)]++;
    const filter = h("input", { type: "text", class: "policy-filter", placeholder: "Filter devices", "aria-label": "Filter devices", autocomplete: "off", spellcheck: "false", value: kept.q });
    const setFilter = (q) => { kept.q = filter.value = q; kept.page = 0; fill(); };
    // the ring: the same score as the Dashboard's (NMS.health); devices that are off are not counted
    const counted = rows.length - counts.off;
    const why = NMS.health(rows.map((r) => ({ name: r.name, state: NMS.statusOf(r) })), alerting), score = why.score;
    const critDevs = rows.filter((r) => (alerting[r.name] || []).some((a) => a.severity === "critical" && !a.acked)).length;
    const nAlerts = Object.values(alerting).reduce((n, l) => n + l.length, 0);
    const R = 78, C = 2 * Math.PI * R, gid = "devring" + ++ringN, rc = !rows.length ? "idle" : score >= 0.95 ? "ok" : score >= 0.75 ? "warn" : "bad";
    const rcc = rc === "ok" && nAlerts ? (critDevs ? "bad" : "warn") : rc;
    const val = svl("circle", { cx: 100, cy: 100, r: R, class: "ring-val", stroke: "url(#" + gid + ")", "stroke-dasharray": C, "stroke-dashoffset": listDrawn ? C * (1 - score) : C, transform: "rotate(-90 100 100)" });
    if (!listDrawn) requestAnimationFrame(() => requestAnimationFrame(() => val.setAttribute("stroke-dashoffset", C * (1 - score))));
    const ring = svl("svg", { class: "dash-ring st-" + rcc, viewBox: "0 0 200 200", role: "img", "aria-label": "Health " + Math.round(score * 100) + "%" },
      svl("defs", {}, svl("linearGradient", { id: gid, x1: "0", y1: "0", x2: "1", y2: "1" }, svl("stop", { offset: "0", class: "ring-a" }), svl("stop", { offset: "1", class: "ring-b" }))),
      svl("circle", { cx: 100, cy: 100, r: R, class: "ring-track" }),
      ...Array.from({ length: 60 }, (_, i) => { const a = (i / 60) * 2 * Math.PI; return svl("line", { x1: 100 + 92 * Math.sin(a), y1: 100 - 92 * Math.cos(a), x2: 100 + (i % 5 ? 95 : 98) * Math.sin(a), y2: 100 - (i % 5 ? 95 : 98) * Math.cos(a), class: "ring-tick" }); }),
      val, svl("text", { x: 100, y: 104, class: "ring-pct" }, rows.length ? Math.round(score * 100) + "%" : "–"), svl("text", { x: 100, y: 130, class: "ring-cap" }, "HEALTH"));
    const need = why.lowering;
    const hero = h("section", { class: "dash-card dash-hero span-4" }, h("div", { class: "dash-hero-in" }, h("div", { class: "dash-glow st-" + rcc }), ring,
      h("div", { class: "dash-hero-text" }, h("div", { class: "dash-hero-h" }, !rows.length ? "No devices yet" : need ? need + " of " + rows.length + " need attention" : nAlerts ? nAlerts + (nAlerts === 1 ? " alert needs" : " alerts need") + " attention" : "All " + rows.length + " devices up"),
        NMS.healthWhy(why.parts, (q) => setFilter(kept.q === q ? "" : q)),
        h("div", { class: "dash-hero-s" }, (counts.bad + counts.orphan + counts.warn || !nAlerts ? "" : "All " + rows.length + " devices up · ") + "Polled every " + pollS + " s across the cluster" + (counts.off ? " · " + counts.off + " disabled" : "")))));
    const tile = (cls, ic, label, n, line, q) => h("button", { type: "button", class: "dash-tile " + cls + (q && kept.q === q ? " on" : ""), title: q ? "Show only these devices (click again for all)" : "Show all devices",
      onclick: () => setFilter(q && kept.q !== q ? q : "") },
      h("div", { class: "dash-tile-top" }, svl("svg", { viewBox: "0 0 24 24", class: "dash-ico", "aria-hidden": "true" }, svl("path", { d: ic })), h("span", { class: "dash-tile-l" }, label)),
      h("div", { class: "dash-tile-v" }, String(n)), h("div", { class: "dash-tile-s" }, line || " "));
    const tiles = h("div", { class: "dash-tiles devtiles span-8" },
      tile("c-ok", ICONS.ok, "Up", counts.ok, counts.ok === counted && counted ? "all of them" : "of " + counted + " devices", "is:up"),
      tile(counts.warn ? "c-warn" : "c-t3", ICONS.warn, "Degraded", counts.warn, "some reads failed or a service is down", "is:degraded"),
      tile(counts.bad ? "c-bad" : "c-t3", ICONS.bad, "Down", counts.bad, "did not answer the last poll", "is:down"),
      tile(counts.orphan ? "c-bad" : "c-t3", ICONS.orphan, "No poller", counts.orphan, "no node at their site answers", "is:nopoller"));
    const tbody = h("tbody", {}), cards = h("div", { class: "devcards" });
    countEl = h("span", { class: "policy-count muted" }, "");
    const STATUS_WORDS = { ok: "up answering ok", warn: "degraded partly warn", bad: "down not answering bad", none: "not polled", orphan: "no poller", off: "disabled off" };
    const hay = (r) => [r.snap && r.snap.peers_down ? "session down" : "", r.pin ? "pinned" : "", r.name, r.platform, platformName(r.platform), r.address, ...(r.tags || []), (STATUS_WORDS[NMS.statusOf(r)] || ""), NMS.deviceMarks(NMS.statusOf(r), alerting[r.name]), r.snap && r.snap.detail].filter(Boolean).join(" ").toLowerCase();
    const bar = (label, v) => h("div", { class: "dc-bar" }, h("span", { class: "dc-bl" }, label),
      h("span", { class: "dc-track" }, (() => { const f = h("span", { class: "dc-fill " + (v == null || v < 0 ? "" : v >= 90 ? "g-bad" : v >= 75 ? "g-warn" : "g-ok") }); f.style.width = (v == null || v < 0 ? 0 : Math.min(100, Math.max(2, v))) + "%"; return f; })()),
      h("span", { class: "dc-bv" }, v == null || v < 0 ? "–" : NMS.pct(v)));
    // pages: a long list is shown a page at a time, cards and table alike (the filter and the tiles narrow the whole list first)
    kept.psize = kept.psize || 50;
    const pbtn = (label, title, to) => h("button", { type: "button", class: "btn small", title, "aria-label": title, onclick: () => { kept.page = to(); fill(); } }, label);
    const pFirst = pbtn("«", "First page", () => 0), pPrev = pbtn("‹", "Previous page", () => (kept.page || 0) - 1), pNext = pbtn("›", "Next page", () => (kept.page || 0) + 1), pLast = pbtn("»", "Last page", () => 1e9);
    const pageIn = h("input", { type: "number", min: "1", class: "policy-page", "aria-label": "Page number" }), pageOf = h("span", { class: "muted" }, "");
    pageIn.addEventListener("change", () => { kept.page = (parseInt(pageIn.value, 10) || 1) - 1; fill(); });
    const pageSel = h("select", { "aria-label": "Devices per page" }, [25, 50, 100, 250].map((n) => h("option", { value: String(n) }, n + " per page")));
    pageSel.addEventListener("change", () => { kept.psize = +pageSel.value; kept.page = 0; fill(); });
    const pageBar = h("span", { class: "policy-bar dv-pager" }, h("span", { class: "policy-pager" }, pFirst, pPrev, pageIn, pageOf, pNext, pLast), pageSel);
    const tableWrap = h("div", { class: "scroll" }, h("table", { class: "nmslist devtable" },
      h("thead", {}, h("tr", {}, ["Status", "Name", "Platform", "Address", "Gateways", "Polling Node", "Last poll", "Alerts"].map((x) => h("th", {}, x)))), tbody));
    // the polling node is asked for by name (pollingnode=X), and no plain word looks at it: its host name matched what was meant for the devices
    const has = (r, w) => (w.startsWith("pollingnode=") ? hasWord(nodeName(r.poller).toLowerCase(), w.slice(12)) : hasWord(hay(r), w));
    function fill() {
      const flt = parseFilter(kept.q), vis = flt.empty ? rows : rows.filter((r) => flt.match((w) => has(r, w)));
      for (const t of tiles.children) t.classList.remove("on");
      const order = ["bad", "orphan", "warn", "none", "ok", "off"];
      const nal = (r) => (alerting[r.name] || []).length;
      const byAlert = (a, b) => (nal(b) > 0) - (nal(a) > 0);   // the devices with an alert come first
      const sortedAll = kept.view === "cards" ? [...vis].sort((a, b) => byAlert(a, b) || order.indexOf(NMS.statusOf(a)) - order.indexOf(NMS.statusOf(b)) || a.name.localeCompare(b.name, undefined, { numeric: true })) : [...vis].sort(byAlert);
      const nPages = Math.max(1, Math.ceil(sortedAll.length / kept.psize));
      kept.page = Math.min(Math.max(kept.page || 0, 0), nPages - 1);
      const sorted = sortedAll.slice(kept.page * kept.psize, (kept.page + 1) * kept.psize);
      pickOrder = sortedAll.map((r) => r.name); shownAll = rows.length;
      for (const n of picked) if (!pickOrder.includes(n)) picked.delete(n);   // what the filter hides is not acted on
      countRows();
      pageBar.hidden = sortedAll.length <= 25;
      pageIn.value = String(kept.page + 1); pageOf.textContent = "of " + nPages;
      pFirst.disabled = pPrev.disabled = kept.page <= 0; pNext.disabled = pLast.disabled = kept.page >= nPages - 1;
      pageSel.value = String(kept.psize);
      const alertPill = (r) => { const l = alerting[r.name] || []; return l.length ? h("span", { class: "pill " + (l.some((a) => a.severity === "critical") ? "bad" : "warn"), title: l.map((a) => a.title + ": " + a.message).join("\n") }, l.length + (l.length === 1 ? " alert" : " alerts")) : null; };
      if (kept.view === "cards") {
        clear(cards).append(...sorted.map((r, i) => {
          const sn = r.snap || {}, res = sn.resources || {}, cpu = res.cpu ? (res.cpu.one_min_percent || res.cpu.now_percent) : null, mem = NMS.memPct(res.memory), st = NMS.statusOf(r);
          return selectable(h("button", { type: "button", "data-device": r.name, class: "devcard st-" + (st === "ok" && nal(r) ? "warn" : DEV_CLS[st]) + (picked.has(r.name) ? " picked" : ""), style: listDrawn ? null : "animation-delay:" + Math.min(500, i * 20) + "ms",
            title: [r.name + " — " + platformName(r.platform), NMS.statusWord(shownState(r)) + (sn.detail ? ": " + sn.detail : ""), r.pin ? "pinned to " + r.pin : "", r.copy ? "backup node: " + nodeName(r.copy) : ""].filter(Boolean).join("\n"),
            onclick: () => open(r.name), ...middle(r.name), oncontextmenu: itemMenu(r) },
            h("div", { class: "dc-head" }, h("span", { class: "dd-dot" }), h("span", { class: "dc-name" }, r.name), alertPill(r)),
            h("div", { class: "dc-sub" }, platformName(r.platform), r.address ? h("span", { class: "mono" }, r.address) : null),
            bar("CPU", cpu), bar("Mem", mem),
            h("div", { class: "dc-foot" }, h("span", {}, h("span", { class: "dc-state" }, NMS.statusWord(shownState(r))), " · " + nodeName(r.poller) + (r.pin ? " · pinned" : "")), h("span", {}, sn.at ? NMS.ago(sn.at) : "not polled yet")),
            st !== "ok" && sn.detail ? h("div", { class: "dc-detail" }, sn.detail) : null), r.name);
        }));
        if (!sorted.length && rows.length) cards.append(h("div", { class: "dash-empty" }, "No device matches the filter."));
      } else {
        clear(tbody).append(...sorted.map((r) => {
          const sn = r.snap || {};
          return selectable(h("tr", { "data-device": r.name, class: "click" + (r.disabled ? " muted" : "") + (picked.has(r.name) ? " picked" : ""), tabindex: "0", onclick: () => open(r.name), ...middle(r.name), onkeydown: (e) => { if (e.key === "Enter") open(r.name); },
            oncontextmenu: itemMenu(r) },
          h("td", {}, NMS.statusPill(shownState(r), shownState(r) === "alert" ? "Up, with an open alert" : sn.detail || null)),
          h("td", {}, h("strong", {}, r.name)),
          h("td", {}, platformName(r.platform)),
          h("td", { class: "mono" }, r.address || "–"),
          gwCell(r),
          h("td", { class: "mono", title: [r.pin ? "Pinned to " + r.pin + (r.poller && (r.poller === r.pin || nodeName(r.poller).toLowerCase() === r.pin.toLowerCase()) ? "" : ", which cannot poll it now") : "", r.copy ? "A copy is kept on " + nodeName(r.copy) : ""].filter(Boolean).join(". ") || null },
            nodeName(r.poller) + (r.pin ? " · pinned" : "")),
          h("td", {}, sn.at ? NMS.ago(sn.at) : "–"),
          h("td", {}, alertPill(r))), r.name);
        }));
      }
      const on = { "is:up": 0, "is:degraded": 1, "is:down": 2, "is:nopoller": 3 }[kept.q];
      if (on != null) tiles.children[on].classList.add("on");
    }
    filter.addEventListener("input", () => { kept.q = filter.value; kept.page = 0; fill(); });
    const viewBtn = (v, label) => h("button", { type: "button", class: "seg", "aria-pressed": kept.view === v ? "true" : "false",
      onclick: () => { if (kept.view === v) return; kept.view = v; try { localStorage.setItem("indir.devices.view", v); } catch (_) { /* a browser that keeps nothing */ } drawList(); } }, label);
    fill();
    const empty = rows.length ? null : h("div", { class: "dash-empty" }, "No devices yet. Add one with the + above (or under Configure ▸ Devices), on the gateway whose nodes should poll it.");
    const listCard = h("section", { class: "dash-card span-12 devlist" },
      h("header", { class: "dash-head" }, h("h2", {}, "All devices"), h("span", { class: "dash-sub" }, "click one to open it"), h("span", { class: "grow" }),
        h("span", { class: "segs", role: "group", "aria-label": "View" }, viewBtn("cards", "Cards"), viewBtn("table", "Table")),
        csvButton("Devices", () => [["Status", "Name", "Platform", "Address", "Make", "Model", "Serial", "Gateways", "Polling Node", "Last poll (UTC)", "Detail"], ...rows.map((r) => { const f = (r.snap && r.snap.facts) || {}; return [NMS.statusWord(shownState(r)), r.name, r.platform, r.address, f.vendor || "", f.model || "", f.serial || "", (r.gateways || []).join(" "), nodeName(r.poller), r.snap && r.snap.at ? csvIso(r.snap.at) : "", (r.snap && r.snap.detail) || ""]; })]),
        canEdit() ? h("button", { type: "button", class: "btn iconbtn", title: "Add a device", "aria-label": "Add a device", onclick: () => deviceDialog(null) }, "+") : null),
      h("div", { class: "policy-bar" }, filter, countEl, h("span", { class: "grow" }), pageBar),
      empty || (kept.view === "cards" ? cards : tableWrap));
    clear(body).append(h("div", { class: "dash devdash" + (listDrawn ? "" : " dash-in") }, hero, tiles, listCard));
    listDrawn = true;
  }
  // The Gateways cell: a click opens the device (after a moment, in case it is the first of a double click); a double click changes
  // the gateways in place (a tick for each; a click anywhere else or Enter keeps them, Escape leaves them).  The nodes of the gateways poll it.
  const gwCell = (r) => {
    const td = h("td", { title: canEdit() ? "Double-click to change" : null }, (r.gateways || []).map((g) => gwName(g)).join(", ") || h("span", { class: "muted" }, "none"));
    if (!canEdit()) return td;
    let timer = 0;
    td.onclick = (e) => { e.stopPropagation(); clearTimeout(timer); timer = setTimeout(() => open(r.name), 260); };
    td.ondblclick = async (e) => {
      e.stopPropagation(); clearTimeout(timer);
      if (kept.gwEdit) return;
      kept.gwEdit = true;   // at once: the list is not redrawn under the boxes (or while the gateways are still being read)
      // the gateways the page already has (the inventory of 280 devices is slow to read); only when it has none, ask
      let gl = [...((state.cfg && state.cfg.groups) || []), ...(state.gws || [])].filter((g, i, a) => a.findIndex((x) => x.group_id === g.group_id) === i).map((g) => ({ id: g.group_id, name: gwTitle(g) }));
      if (!gl.length) {
        try { gl = ((await api("GET", "/api/nms/inventory")).data.gateways) || []; } catch (ex) { kept.gwEdit = false; NMS.flash(ex.message, true); return; }
      }
      const inv = { gateways: gl };
      const boxes = (inv.gateways || []).map((g) => [g.id, h("input", { type: "checkbox", checked: (r.gateways || []).includes(g.id) }), g.name || "gateway " + g.id]);
      const done = () => { kept.gwEdit = false; drawList(); };
      let over = false;   // saved or left: the box losing the focus then does nothing more
      const save = async () => {
        if (over) return;
        over = true;
        const ids = boxes.filter((b) => b[1].checked).map((b) => b[0]);
        if (ids.length === (r.gateways || []).length && ids.every((i) => (r.gateways || []).includes(i))) { done(); return; }   // nothing changed
        if (!ids.length) { NMS.flash("Pick at least one gateway: its nodes poll the device. Nothing changed.", true); done(); return; }
        try { await api("POST", "/api/nms/inventory", { op: "move", name: r.name, gateways: ids }); NMS.flash("Gateways of " + r.name + " changed.", false); kept.gwEdit = false; load(); } catch (ex) { NMS.flash(ex.message, true); done(); }
      };
      // a click anywhere else keeps what is ticked; Enter does too, Escape leaves the gateways as they were
      clear(td).append(h("div", { class: "gwedit", tabindex: "-1", onclick: (ev) => ev.stopPropagation(), ondblclick: (ev) => ev.stopPropagation(),
        onfocusout: (ev) => { if (!ev.currentTarget.contains(ev.relatedTarget)) save(); },
        onkeydown: (ev) => { ev.stopPropagation(); if (ev.key === "Enter") { ev.preventDefault(); save(); } else if (ev.key === "Escape") { over = true; done(); } } },
        ...boxes.map(([, cb, label]) => h("label", { class: "opt" }, cb, " " + label))));
      const first = td.querySelector("input"); if (first) first.focus();
    };
    return td;
  };
  // a gateway by its name (or its address when it has none), from whichever list of gateways the page already has; the Devices
  // page loads the list itself when none is there yet (loadGws), so a gateway is never shown as "gateway 161" for long
  const gwName = (id) => {
    const g = [...((state.cfg && state.cfg.groups) || []), ...(state.gws || [])].find((x) => x.group_id === id);
    return g ? gwTitle(g) : "gateway " + id;
  };
  let gwsLoading = false;
  const loadGws = async () => {
    if (gwsLoading || (state.gws && state.gws.length) || (state.cfg && state.cfg.groups)) return;
    gwsLoading = true;
    try { state.gws = ((await api("GET", "/api/config", undefined, true)).config || {}).groups || []; state.gwsAt = Date.now(); if (!dev && state.tab === "devices") drawList(); } catch (_) { /* the numbers stay */ }
    gwsLoading = false;
  };

  // ── changing a device from the pages of the monitor: the inventory route (validated and saved like Configure ▸ Devices) ──
  const canEdit = () => !(state.session && state.session.read_only);
  const invChange = (name, set) => api("POST", "/api/nms/inventory", { op: "change", name, set });
  // Pause stops all contact with the device (it stays in the inventory); Resume polls it again at the next round
  const setPaused = async (name, off) => {
    try { await invChange(name, { disabled: off }); NMS.flash((off ? "Paused " : "Resumed ") + name + ".", false); load(); } catch (e) { NMS.flash(e.message, true); }
  };
  // What the pages may do to a device itself (a read/write account): shut a port down or bring it up, restart the device.  The platforms
  // whose driver can come from the server; the poller node does it with the device's own login.
  let writes = null;
  const loadWrites = () => { if (!writes && canEdit()) api("GET", "/api/nms/writes").then((r) => { writes = r.data; }).catch(() => {}); };
  const canShut = (platform) => canEdit() && !!writes && writes.shutdown.includes(platform);
  const canDescribe = (platform) => canEdit() && !!writes && writes.description.includes(platform);
  const canClear = (platform) => canEdit() && !!writes && writes.clear.includes(platform);
  const canVLAN = (platform) => canEdit() && !!writes && writes.vlan.includes(platform);
  const canPeer = (platform) => canEdit() && !!writes && (writes.peer || []).includes(platform);
  const canReboot = (platform) => canEdit() && !!writes && writes.reboot.includes(platform);
  // asks first; the answer (or why not) stays in the dialog
  // A change asked for runs in the background, and the page would show the old state until the device is polled again.  What was
  // asked for is kept here and shown at once, and the page reads the device again every few seconds until the poll holds it (or
  // three minutes have passed: the device refused it, and the event says why).
  const pend = {};
  function overlay(dev, p) {
    const k = dev + "|" + p.name, e = pend[k];
    if (!e) return p;
    const done = (e.description === undefined || (p.description || "").trim() === e.description) && (e.admin_up === undefined || (p.admin_up !== false) === e.admin_up);
    if (done || Date.now() - e.t > 180000) { delete pend[k]; return p; }
    return Object.assign({}, p, e.description !== undefined ? { description: e.description } : {}, e.admin_up !== undefined ? { admin_up: e.admin_up } : {}, { pending: true });
  }
  function overlayPeer(dev, p, readAt) {
    if (p.protocol !== "bgp") return p;
    const k = dev + "|bgp|" + (p.vrf || "") + "|" + p.address, e = pend[k];
    if (!e) return p;
    // done when the device lists it so, or when its neighbors were read after the request (a platform that does not report a neighbor as switched off never agrees)
    if ((p.admin_down === true) === e.admin_down || (readAt || 0) * 1000 > e.t || Date.now() - e.t > 180000) { delete pend[k]; return p; }
    return Object.assign({}, p, { admin_down: e.admin_down, up: false, state: e.admin_down ? "shutdown" : "starting", pending: true });
  }
  // shutdown or no shutdown of one BGP neighbor
  function peerAdminDialog(name, p, down) {
    dialog((down ? "Shut down BGP neighbor " : "No shutdown BGP neighbor ") + p.address + " on " + name + "?", (close) => [
      h("p", {}, down ? "The session with " + p.address + " goes down and stays down until it is brought up again." : "Bring the session with " + p.address + " up?"),
      h("div", { class: "toolbar" },
        h("button", { class: "btn" + (down ? " danger" : " primary"), type: "button", onclick: async () => {
          close();
          try { await api("POST", "/api/nms/peeradmin", { name, address: p.address, vrf: p.vrf || "", action: down ? "shutdown" : "no_shutdown" }); asked(name, "bgp|" + (p.vrf || "") + "|" + p.address, { admin_down: down }); load(); } catch (ex) { /* a refusal is an event of the device */ }
        } }, down ? "Shut down" : "No shutdown"),
        h("button", { class: "btn", type: "button", onclick: close }, "Cancel"))]);
  }
  function asked(name, port, what) {
    const k = name + "|" + port;
    pend[k] = Object.assign({ t: Date.now() }, what);
    const tick = () => { if (!pend[k]) return; if (dev === name) load(); setTimeout(tick, 4000); };
    setTimeout(tick, 2000);
  }
  function actDialog(title, text, okLabel, ready, run, done) {
    const err = h("div", { "aria-live": "polite" }), out = h("p", { class: "hint" });
    const go = h("button", { class: "btn danger", type: "button" }, okLabel), cancel = h("button", { class: "btn", type: "button" }, "Cancel");
    const extra = ready ? ready(() => { go.disabled = !ready.ok(); }) : null;
    go.disabled = !!ready && !ready.ok();
    dialog(title, (close) => {
      cancel.onclick = () => close();
      go.onclick = async () => {
        go.disabled = true; cancel.disabled = true; clear(err); out.textContent = "Working…";
        try { out.textContent = await run(); go.hidden = true; cancel.disabled = false; cancel.textContent = "Close"; if (done) done(); }
        catch (ex) { out.textContent = ""; errorBox(err, ex.message); cancel.disabled = false; go.disabled = !!ready && !ready.ok(); }
      };
      return [h("p", {}, text), ...(extra ? [extra] : []), out, err, h("div", { class: "toolbar" }, go, cancel)];
    });
    if (!ready) go.focus();
  }
  // shutdown or no shutdown of one port
  function portAdminDialog(name, port) {
    const down = port.admin_up !== false;
    dialog((down ? "Shut down " + port.name + " on " + name + "?" : "No shutdown " + port.name + " on " + name), (close) => [
      h("p", {}, down ? "Traffic on " + port.name + " stops until it is brought up again." : "Bring " + port.name + " up?"),
      h("div", { class: "toolbar" },
        h("button", { class: "btn danger", type: "button", onclick: async () => {
          close();
          try { await api("POST", "/api/nms/portchange", { name, action: down ? "shutdown" : "no_shutdown", ports: [port.name] }); asked(name, port.name, { admin_up: !down }); load(); } catch (ex) { /* a refusal is an event of the device */ }
        } }, down ? "Shut down" : "No shutdown"),
        h("button", { class: "btn", type: "button", onclick: close }, "Cancel"))]);
  }
  function portClearDialog(name, port) {
    dialog("Clear counters of " + port.name + " on " + name + "?", (close) => [
      h("p", {}, "Its counters on the device go back to zero; this cannot be undone. The charts show no rate for that one interval."),
      h("div", { class: "toolbar" },
        h("button", { class: "btn danger", type: "button", onclick: async () => {
          close();
          try { await api("POST", "/api/nms/portchange", { name, action: "clear_counters", ports: [port.name] }); } catch (ex) { /* a refusal is an event of the device */ }
        } }, "Clear counters"),
        h("button", { class: "btn", type: "button", onclick: close }, "Cancel"))]);
  }
  // the access VLAN of one port; the device says so when the port is not an access port
  function portVLANDialog(name, port) {
    const err = h("div", { "aria-live": "polite" }), box = h("input", { type: "number", min: "1", max: "4094", step: "1", autocomplete: "off", "aria-label": "VLAN" });
    const out = h("p", { class: "hint" }), save = h("button", { class: "btn primary", type: "submit" }, "Save"), cancel = h("button", { class: "btn", type: "button" }, "Cancel");
    dialog("VLAN of " + port.name + " on " + name, (close) => {
      cancel.onclick = () => close();
      return [h("form", { onsubmit: async (e) => {
        e.preventDefault();
        const v = Number(box.value);
        if (!Number.isInteger(v) || v < 1 || v > 4094) { errorBox(err, "A VLAN is a number from 1 to 4094."); return; }
        try { await api("POST", "/api/nms/portvlan", { name, port: port.name, vlan: v }); close(); setTimeout(() => load(), 5000); } catch (ex) { errorBox(err, ex.message); }
      } },
      h("label", { class: "f" }, "Access VLAN", box), out, err, h("div", { class: "toolbar" }, save, cancel))];
    });
    box.focus();
  }
  // the description of one port: empty removes it
  function portDescDialog(name, port) {
    const err = h("div", { "aria-live": "polite" }), box = h("input", { type: "text", maxlength: "200", value: port.description || "", spellcheck: "false", "aria-label": "Description" });
    dialog("Description of " + port.name + " on " + name, (close) => [h("form", { onsubmit: async (e) => {
      e.preventDefault();
      const v = box.value.trim(), same = v === (port.description || "").trim();
      if (same) { close(); return; }
      try { await api("POST", "/api/nms/portchange", { name, action: v ? "description" : "clear_description", ports: [port.name], value: v }); close(); asked(name, port.name, { description: v }); load(); } catch (ex) { errorBox(err, ex.message); }
    } },
    h("label", { class: "f" }, "Description", box), err,
    h("div", { class: "toolbar" }, h("button", { class: "btn primary", type: "submit" }, "Save"), h("button", { class: "btn", type: "button", onclick: close }, "Cancel")))]);
  }
  // a restart is asked for twice: the device's name is typed
  function rebootDialog(name) {
    const box = h("input", { type: "text", autocomplete: "off", spellcheck: "false", "aria-label": "Device name", placeholder: name });
    const go = h("button", { class: "btn danger", type: "button", disabled: true }, "Reboot");
    box.addEventListener("input", () => { go.disabled = box.value.trim().toLowerCase() !== name.toLowerCase(); });
    dialog("Reboot " + name + "?", (close) => {
      go.onclick = async () => {
        close();
        try { await api("POST", "/api/nms/reboot", { name, confirm: box.value.trim() }); setTimeout(() => load(), 8000); } catch (ex) { /* a refusal is an event of the device */ }
      };
      return [h("p", {}, name + " restarts now and stops answering until it is back. Changes that are not saved on it are lost."),
        h("label", { class: "f" }, "Type the name to confirm", box), h("div", { class: "toolbar" }, go, h("button", { class: "btn", type: "button", onclick: close }, "Cancel"))];
    });
    box.focus();
  }
  // Right-click a device of the platform SNMP ▸ SNMP walk: the variables under an OID, read with the device's own login by the node
  // that polls it (500 at most).  Numbers only: the MIB names are not known here.
  function snmpWalkDialog(name) {
    const oid = h("input", { type: "text", value: "1.3.6.1.2.1.1", autocomplete: "off", spellcheck: "false", "aria-label": "OID", class: "mono" });
    const out = h("pre", { class: "mono nettool-out" }, "");
    const go = h("button", { type: "button", class: "btn primary" }, "Walk");
    let busy = false, last = "";
    const run = async () => {
      if (busy) return;
      busy = true; go.disabled = true; out.textContent = "walking...";
      try {
        const r = (await api("GET", "/api/nms/snmpwalk?name=" + encodeURIComponent(name) + "&oid=" + encodeURIComponent(oid.value.trim()))).data;
        last = r.text || "";
        out.textContent = (last || "nothing under " + r.oid) + (r.truncated ? "\n... the first " + r.count + " variables: give a longer OID to read the rest" : "");
      } catch (e) { last = ""; out.textContent = "Error: " + e.message; }
      busy = false; go.disabled = false;
    };
    go.addEventListener("click", run);
    oid.addEventListener("keydown", (e) => { if (e.key === "Enter") { e.preventDefault(); run(); } });
    const d = dialog("SNMP walk " + name, (close) => [
      h("label", { class: "f" }, "OID", oid, h("span", { class: "hint" }, "Numbers separated by dots, for example 1.3.6.1.2.1.2.2 (interfaces); names are not looked up.")),
      out, h("div", { class: "toolbar nettool-bar" }, go, copyBtn(() => last), h("span", { class: "grow" }), h("button", { class: "btn", type: "button", onclick: () => close() }, "Close"))]);
    d.classList.add("nettool", "nettool-wide");
    run();
  }
  // Add and Edit: the fields of Configure ▸ Devices that matter (not a new login: that is Configure ▸ Devices).  name null: a new device
  async function deviceDialog(name, copyOf) {
    let inv;
    try { inv = (await api("GET", "/api/nms/inventory")).data; } catch (e) { NMS.flash(e.message, true); return; }
    const adding = !name, firstPlat = PLATFORMS.includes("ios") ? "ios" : PLATFORMS[0];
    const src = copyOf ? (inv.devices || []).find((x) => x.name === copyOf) : null;
    if (copyOf && !src) { NMS.flash("No device " + copyOf + " in the inventory.", true); return; }
    // Duplicate: everything of the original but its name and address
    const d = copyOf ? { ...src, name: "", address: "" } : adding ? { name: "", platform: firstPlat, address: "" } : (inv.devices || []).find((x) => x.name === name);
    if (!d) { NMS.flash("No device " + name + " in the inventory.", true); return; }
    const nodeNames = [...new Set(Object.values(inv.nodes || {}).filter(Boolean))].sort();
    if (d.poll_node && !nodeNames.includes(d.poll_node)) nodeNames.push(d.poll_node);
    const ANY = "any node of the site", NEWLOGIN = "＋ new login";
    const inp = (v, ph) => h("input", { type: "text", autocomplete: "off", spellcheck: "false", value: v || "", placeholder: ph || "" });
    const sel = (opts, v, labels) => h("select", {}, opts.map((o) => h("option", { value: o, selected: o === v }, (labels && labels[o]) || o)));
    const gws = inv.gateways || [];
    const f = {
      name: inp(d.name, "core-sw1"), platform: sel(PLATFORMS, d.platform, PLATFORM_LABEL), address: inp(d.address, "10.0.0.2"), port: inp(d.port ? String(d.port) : portDef(d.platform)),
      opts: inp(fmtOpts(Object.fromEntries(Object.entries(d.options || {}).filter(([a]) => !a.startsWith("backup_") && !(d.platform === "dns" && DNS_KEYS.includes(a)) && !(d.platform === "http" && HTTP_KEYS.includes(a))))), "key=value, if the platform needs one"),
      hs: sel(["https", "http"], d.platform === "http" ? (d.options || {}).scheme || "https" : "https"), hp: inp(d.platform === "http" ? (d.options || {}).path : "", "/"), ht: inp(d.platform === "http" ? (d.options || {}).status : "", "200-399"), he: inp(d.platform === "http" ? (d.options || {}).expect : "", "ok"),
      dq: inp(d.platform === "dns" ? (d.options || {}).question : "", "www.example.com"), dt: sel(DNS_TYPES, ((d.platform === "dns" && (d.options || {}).type) || "A").toUpperCase()), de: inp(d.platform === "dns" ? (d.options || {}).expect : "", "10.0.0.5"), tags: tagPicker(d.tags || [], () => {}, () => [...new Set(["backup", ...(inv.devices || []).flatMap((x) => x.tags || [])])], "Tags"),
      cert: sel(["skip check", "check"], d.insecure ? "skip check" : "check"), every: inp(d.poll_s ? String(d.poll_s) : ""),
      pin: sel([ANY, ...nodeNames], d.poll_node || ANY), login: sel(["", ...(inv.logins || []), NEWLOGIN], d.credential || (adding && ((inv.logins || [])[0] || NEWLOGIN)) || "", { "": "(none)" }),
      lname: inp("", "defaults to the device's name"), luser: inp("", "user name"), lpass: h("input", { type: "password", autocomplete: "new-password", value: "" }), ltoken: h("input", { type: "password", autocomplete: "new-password", value: "" }),
      tp: inp((d.port_checks || []).map((p) => p.port).join(" "), "22 80 443"),
      off: h("input", { type: "checkbox", checked: !!d.disabled }),
      bkp: sel(["", ...BACKUP_PLATFORMS], (d.options || {}).backup_platform || "", BACKUP_LABEL), bkl: sel(["", ...(inv.logins || [])], (d.options || {}).backup_login || "", { "": "(none)" }),
      gw: h("select", { multiple: true, size: String(Math.min(Math.max(gws.length, 2), 6)) }, gws.map((g, i) => h("option", { value: String(g.id), selected: src ? (src.gateways || []).includes(g.id) : i === 0 }, g.name || "gateway " + g.id))),
    };
    // a new login is made here too: its fields show while "＋ new login" is picked (and the platform takes a login)
    const lrows = [];
    const showLogin = () => { const on = f.login.value === NEWLOGIN && !NO_LOGIN.has(f.platform.value); for (const r of lrows) r.hidden = !on; f.login.parentNode.hidden = NO_LOGIN.has(f.platform.value); };
    // an SNMP device (platform ios) cannot be backed up over SNMP: it may say how else (another platform and login for the same address)
    const bkRows = [];
    const showBk = () => { for (const r of bkRows) r.hidden = f.platform.value !== "ios"; };
    // a DNS check: the server, the question, the type and the answer expected, and no options or certificate
    const dnsRows = [], httpRows = [], plain = [], tcpRows = [], portRows = [];
    let addrLabel = null;
    const showDns = () => {
      const on = f.platform.value === "dns", web = f.platform.value === "http";
      for (const r of dnsRows) r.hidden = !on;
      for (const r of httpRows) r.hidden = !web;
      const tcp = f.platform.value === "tcp";
      for (const r of plain) r.hidden = on || tcp;
      for (const r of tcpRows) r.hidden = !tcp;
      for (const r of portRows) r.hidden = tcp;
      addrLabel.firstChild.textContent = on ? "Server" : "Address";
    };
    f.platform.addEventListener("change", showDns);
    f.login.addEventListener("change", showLogin);
    f.platform.addEventListener("change", showLogin);
    f.platform.addEventListener("change", showBk);
    let platWas = f.platform.value;
    f.platform.addEventListener("change", () => {
      // the port follows the platform while it is empty or still the default of the platform the form had before; a port typed stays
      const curPort = f.port.value.trim();
      if (!curPort || curPort === portDef(platWas)) f.port.value = portDef(f.platform.value);
      platWas = f.platform.value;
      // a cloud service has its own address (Meraki: api.meraki.com): filled in unless you typed another
      const cur = f.address.value.trim();
      if (!cur || Object.values(SERVICE_ADDR).includes(cur)) f.address.value = SERVICE_ADDR[f.platform.value] || "";
    });
    if (adding && !f.address.value.trim()) f.address.value = SERVICE_ADDR[f.platform.value] || "";
    const row = (label, el, hint) => h("label", { class: "f" }, label, el, hint ? h("span", { class: "hint" }, hint) : null);
    const err = h("div", { "aria-live": "polite" });
    dialog(copyOf ? "Duplicate device " + copyOf : adding ? "Add device" : "Edit device " + name, (close) => [h("form", { onsubmit: async (e) => {
      e.preventDefault();
      const v = (k) => f[k].value.trim();
      if (!v("name")) { errorBox(err, "Give the device a name."); return; }
      if (!/^[A-Za-z0-9][A-Za-z0-9._-]{0,63}$/.test(v("name"))) { errorBox(err, "The name can't be used: up to 64 letters, digits, '.', '-' or '_', starting with a letter or digit."); return; }
      if (!v("address") && SERVICE_ADDR[v("platform")]) f.address.value = SERVICE_ADDR[v("platform")];
      if (!v("address")) { errorBox(err, "Give the address or host name."); return; }
      if (v("platform") !== "tcp" && v("port") && !(Number(v("port")) >= 1 && Number(v("port")) <= 65535)) { errorBox(err, "The port is 1 to 65535."); return; }
      const tcp = v("platform") === "tcp", tcpList = tcp ? portList(v("tp")) : null;
      if (tcp && !(tcpList && tcpList.length)) { errorBox(err, PORTS_NEEDED); return; }
      const port = !tcp && v("port") && v("port") !== portDef(v("platform")) ? Number(v("port")) : 0;
      let opts = {};
      if (v("platform") === "dns") {
        if (!v("dq")) { errorBox(err, "Give the question: the name to ask the server for."); return; }
        if (v("de").includes('"')) { errorBox(err, "The expected answer is written without quotes."); return; }
        opts = { question: v("dq"), ...(v("dt") !== "A" ? { type: v("dt") } : {}), ...(v("de") ? { expect: v("de") } : {}) };
      } else if (!tcp) {
        const p = parseOpts(v("opts"));
        if (p.bad) { errorBox(err, "Options are key=value pairs, separated by spaces, e.g. snmp_version=3 or services=sshd,nginx."); return; }
        opts = p.opts;
        if (v("platform") === "http") {
          if (v("hp") && !v("hp").startsWith("/")) { errorBox(err, "The path starts with /."); return; }
          if (v("he").includes('"')) { errorBox(err, "The expected text is written without quotes."); return; }
          opts = { ...opts, ...httpOptions({ hs: v("hs"), hp: v("hp"), ht: v("ht"), he: v("he") }) };
        }
      }
      if (v("platform") === "ios" && v("bkp")) { opts.backup_platform = v("bkp"); if (v("bkl")) opts.backup_login = v("bkl"); }
      const tags = v("tags").split(/[\s,]+/).filter(Boolean);
      const ev = v("every").replace(/\s*s$/i, "");
      if (ev && !(/^\d+$/.test(ev) && Number(ev) >= 30 && Number(ev) <= 3600)) { errorBox(err, "Poll every is 30 to 3600 seconds, or empty for the cluster's interval."); return; }
      const pin = v("pin") === ANY ? "" : v("pin");
      let login = null, cred = NO_LOGIN.has(v("platform")) ? "" : v("login");
      if (cred === NEWLOGIN) {
        login = { name: v("lname") || v("name"), ...(v("luser") ? { username: v("luser") } : {}), ...(f.lpass.value ? { password: f.lpass.value } : {}), ...(f.ltoken.value ? { token: f.ltoken.value } : {}) };
        if (!login.password && !login.token) { errorBox(err, "A new login needs a password or a token (for SNMP v2c, the community in Token)."); return; }
        cred = login.name;
      }
      try {
        if (adding) {
          const device = { name: v("name"), platform: v("platform"), address: v("address"), ...(port ? { port } : {}), ...(Object.keys(opts).length ? { options: opts } : {}), ...(tags.length ? { tags } : {}),
            ...(v("cert") === "skip check" ? { insecure: true } : {}), ...(src && src.ca_pem ? { ca_pem: src.ca_pem } : {}), ...(src && src.link_rates ? { link_rates: src.link_rates } : {}), ...(src && src.port_checks ? { port_checks: src.port_checks } : {}), ...(src && src.poll_timeout_s ? { poll_timeout_s: src.poll_timeout_s } : {}), ...(tcp ? { port_checks: tcpList } : {}), ...(ev ? { poll_s: Number(ev) } : {}), ...(pin ? { poll_node: pin } : {}), ...(cred ? { credential: cred } : {}), ...(f.off.checked ? { disabled: true } : {}) };
          await api("POST", "/api/nms/inventory", { op: "add", device, ...(login ? { login } : {}), gateways: [...f.gw.selectedOptions].map((o) => Number(o.value)) });
          close(); load();
          return;
        }
        const set = {};
        if (v("name") !== d.name) set.new_name = v("name");
        if (v("platform") !== d.platform) set.platform = v("platform");
        if (v("address") !== d.address) set.address = v("address");
        if (port !== (d.port || 0)) set.port = port;
        if (tcp && tcpList.map((p) => p.port).join() !== (d.port_checks || []).map((p) => p.port).join()) set.port_checks = tcpList;
        const od = {};
        for (const k of Object.keys(d.options || {})) if (!(k in opts)) od[k] = null;
        for (const [k, val] of Object.entries(opts)) if ((d.options || {})[k] !== val) od[k] = val;
        if (Object.keys(od).length) set.options = od;
        if ("services" in od) set.replace_services = true;   // typed in this dialog: the list is meant to be replaced
        if (tags.join(" ") !== (d.tags || []).join(" ")) set.tags = tags;
        if ((v("cert") === "skip check") !== !!d.insecure) set.insecure = v("cert") === "skip check";
        if (Number(ev || 0) !== (d.poll_s || 0)) set.poll_s = Number(ev || 0);
        if (pin !== (d.poll_node || "")) set.poll_node = pin;
        if (cred !== (d.credential || "")) set.credential = cred;
        if (f.off.checked !== !!d.disabled) set.disabled = f.off.checked;
        if (!Object.keys(set).length) { close(); return; }
        if (login) await api("POST", "/api/nms/inventory", { op: "change", name, set, login }); else await invChange(name, set);
        close(); if (set.new_name && dev === name) dev = set.new_name; load();
      } catch (ex) { errorBox(err, ex.message); }
    } },
    h("div", { class: "grid" }, row("Name", f.name, adding ? (copyOf ? "A new name; everything else is copied from " + copyOf + "." : "") : "Renaming keeps the history under the old name."), row("Platform", f.platform), (addrLabel = row("Address", f.address)), (portRows[0] = row("Port (optional)", f.port)), (tcpRows[0] = row("TCP ports", f.tp, "Every port must answer, e.g. 22 80 443. Nothing is pinged.")),
      ...[["Question", f.dq, "The name to ask for."], ["Record type", f.dt], ["Expected answer", f.de, "Commas between several. Empty: any."]].map(([l, el, hint]) => { const r = row(l, el, hint); dnsRows.push(r); return r; }),
      ...[["Scheme", f.hs], ["Path", f.hp, "Empty: /"], ["Expected status", f.ht, "200, 200,204 or 200-299."], ["Expected text", f.he, "Must be on the page. Empty: any."]].map(([l, el, hint]) => { const r = row(l, el, hint); httpRows.push(r); return r; }),
      ...(adding ? [h("label", { class: "f wide" }, "Gateways", f.gw, h("span", { class: "hint" }, "The nodes of these gateways poll it (Ctrl-click for more than one)."))] : []),
      (plain[0] = row("Options (optional)", f.opts, "key=value, spaces between; services=a,b")), h("div", { class: "f" }, h("span", {}, "Tags (optional)"), f.tags, h("span", { class: "hint" }, "Space or Enter adds a tag.")), (plain[1] = row("Certificate", f.cert)), row("Poll every", f.every, "Seconds. Empty: the cluster's interval."),
      row("Poll from", f.pin), row("Login", f.login, "Pick ＋ new login to make one here (or Configure ▸ Devices)."),
      ...[["Back up over", f.bkp, "SNMP cannot read a configuration. With the tag backup, ConfigDirector logs in with this platform instead."], ["Backup login", f.bkl, "A login made in Configure ▸ Devices: user name and password for SSH or the API."]].map(([l, el, hint]) => { const r = row(l, el, hint); bkRows.push(r); return r; }),
      ...[["Login name", f.lname, "Empty: the device's name."], ["User name", f.luser], ["Password", f.lpass], ["Token", f.ltoken, "Or a token instead; for SNMP v2c, the community."]].map(([l, el, hint]) => { const r = row(l, el, hint); lrows.push(r); return r; }), h("label", { class: "f check wide" }, f.off, "Off (not polled)")),
    err, h("div", { class: "toolbar" }, h("button", { class: "btn primary", type: "submit" }, adding ? "Add device" : "Save"), h("button", { class: "btn", type: "button", onclick: close }, "Cancel")))]);
    showLogin(); showBk(); showDns();
    f.name.focus();
  }
  const editDevice = (name) => deviceDialog(name);
  // Delete: out of the inventory (and every gateway); what was polled stays on disk until it ages out
  function deleteDevice(name) {
    const err = h("div", { "aria-live": "polite" });
    dialog("Delete device " + name, (close) => [h("p", {}, "Remove " + name + " from the inventory and every gateway? Nothing is polled any more; what was polled stays on disk until it ages out."), err,
      h("div", { class: "toolbar" }, h("button", { class: "btn danger", type: "button", onclick: async () => {
        try { await api("POST", "/api/nms/inventory", { op: "remove", name }); close(); if (dev === name) back(); else load(); } catch (ex) { errorBox(err, ex.message); }
      } }, "Delete"), h("button", { class: "btn", type: "button", onclick: close }, "Cancel"))]);
  }
  // the services of a Linux or Windows host to watch: pick them from the host's own list (the option services of the device)
  const pendingSvc = {};   // device -> {names, rows}: what was just chosen, shown until the poll has read it
  async function pickServices(name) {
    let watched = [];
    try { const inv = (await api("GET", "/api/nms/inventory")).data, x = (inv.devices || []).find((y) => y.name === name); watched = ((x && x.options && x.options.services) || "").split(/[,\s;]+/).filter(Boolean); } catch (_) { /* the list is shown without what is watched */ }
    const status = h("div", { class: "hint", "aria-live": "polite" }, "Reading the host's services…");
    const listEl = h("div", { class: "svclist" });
    const err = h("div", { "aria-live": "polite" });
    let all = [];
    const chosen = new Set(watched);
    const q = h("input", { type: "text", class: "listfilter", autocomplete: "off", spellcheck: "false", placeholder: "Filter: name or state: nginx, running, failed, ssh OR dns", "aria-label": "Filter services" });
    const paint = () => {
      const flt = parseFilter(q.value);
      const rows = all.filter((x) => chosen.has(x.name) || flt.empty || flt.match((w) => hasWord((x.name + " " + (x.display || "") + " " + (x.state || "")).toLowerCase(), w)));
      clear(listEl).append(...rows.map((x) => h("label", { class: "nt-opt svcrow" }, h("input", { type: "checkbox", checked: chosen.has(x.name), onchange: (e) => { if (e.target.checked) chosen.add(x.name); else chosen.delete(x.name); } }),
        h("span", { class: "mono" }, x.name), h("span", { class: "muted small" }, x.display && x.display !== x.name ? x.display : ""), h("span", { class: "pill " + (x.up ? "ok" : "idle"), style: "margin-left:auto" }, x.state || "?"))));
      status.textContent = all.length ? chosen.size + " watched of " + all.length + " services" : "";
    };
    q.addEventListener("input", paint);
    dialog("Services to watch on " + name, (close) => [h("form", { onsubmit: async (e) => {
      e.preventDefault();
      try { const add = [...chosen].filter((n) => !watched.includes(n)), rem = watched.filter((n) => !chosen.has(n)); if (!add.length && !rem.length) { close(); return; } await invChange(name, { add_services: add, remove_services: rem }); pendingSvc[name] = { names: [...chosen], rows: all.filter((x) => chosen.has(x.name)) }; close(); api("POST", "/api/nms/recheck?name=" + encodeURIComponent(name)).catch(() => {}); load(); [2500, 6000, 12000, 20000].forEach((t) => setTimeout(load, t)); } catch (ex) { errorBox(err, ex.message); }
    } }, listEl, q, status, err,
    h("p", { class: "hint" }, "A watched service that is not running raises the alert Service not running, and each change is an event. Ticked ones stay shown while you filter."),
    h("div", { class: "toolbar" }, h("button", { class: "btn primary", type: "submit" }, "Save"), h("button", { class: "btn", type: "button", onclick: close }, "Cancel")))]);
    try {
      const r = await api("GET", "/api/nms/services?name=" + encodeURIComponent(name));
      all = r.data.services || [];
      const have = new Set(all.map((x) => x.name));
      for (const n of watched) if (!have.has(n)) all.unshift({ name: n, state: "not found", up: false });   // watched, but the host does not list it
      paint();
    } catch (ex) { status.textContent = ""; errorBox(err, ex.message); }
  }

  // The rates the provider sells on an interface (a 1 Gb/s port on a 300 down / 100 up line): the use of the link is worked out against them
  function linkRateDialog(name, port, cur) {
    const err = h("div"), mb = (v) => (v ? String(v) : "");
    const down = h("input", { type: "number", min: "0", step: "any", value: mb(cur && cur.in_mbps), placeholder: port.speed_mbps ? String(port.speed_mbps) : "port speed" });
    const up = h("input", { type: "number", min: "0", step: "any", value: mb(cur && cur.out_mbps), placeholder: port.speed_mbps ? String(port.speed_mbps) : "port speed" });
    dialog("Provider rate of " + port.name + " on " + name, (close) => [h("form", { onsubmit: async (e) => {
      e.preventDefault();
      const d = Math.round(Number(down.value) || 0), u = Math.round(Number(up.value) || 0);
      try { await invChange(name, { link_rates: { [port.name]: d || u ? { in_mbps: d, out_mbps: u } : null } }); close(); load(); } catch (ex) { errorBox(err, ex.message); }
    } },
    h("p", {}, "What the provider sells on this link, if that is less than the port's speed" + (port.speed_mbps ? " (" + port.speed_mbps + " Mb/s)" : "") + ". In use and Link use are worked out against these, including the history."),
    h("label", { class: "f" }, "Download, in (Mb/s)", down), h("label", { class: "f" }, "Upload, out (Mb/s)", up),
    h("p", { class: "hint" }, "Leave a box empty to use the port's speed for that direction; empty both to remove the setting."), err,
    h("div", { class: "toolbar" }, h("button", { class: "btn primary", type: "submit" }, "Save"), h("button", { class: "btn", type: "button", onclick: close }, "Cancel")))]);
  }

  // Tags on an interface: what a bill (Configure ▸ Billing) can take every interface with a tag by
  function ifTagsDialog(name, port, cur) {
    const err = h("div"), box = h("input", { type: "text", value: (cur || []).join(" "), placeholder: "transit acme", spellcheck: "false" });
    dialog("Tags of " + port.name + " on " + name, (close) => [h("form", { onsubmit: async (e) => {
      e.preventDefault();
      const tags = [...new Set(box.value.split(/[\s,;]+/).filter(Boolean))];
      if (tags.some((t) => t.length > 40)) { errorBox(err, "A tag is 40 characters at most."); return; }
      try { await invChange(name, { if_tags: { [port.name]: tags } }); close(); load(); } catch (ex) { errorBox(err, ex.message); }
    } },
    h("p", {}, "Words that label this interface, separated by spaces. A bill can charge every interface that has a tag, on any device."),
    h("label", { class: "f" }, "Tags", box), err,
    h("div", { class: "toolbar" }, h("button", { class: "btn primary", type: "submit" }, "Save"), h("button", { class: "btn", type: "button", onclick: close }, "Cancel")))]);
  }

  // TCP tab: the TCP ports the polling node tries to connect to on the device's address, every poll
  const portText = (l) => (l || []).map((p) => p.port).join(" ");
  // how: "all" (the whole list), "add" (more ports, added to it) or a port number (that one is replaced by what is typed)
  function portsDialog(name, cur, how = "all") {
    const editing = typeof how === "number", base = how === "all" ? [] : (cur || []).filter((c) => c.port !== how);
    const err = h("div"), ta = h("textarea", { rows: how === "all" ? "4" : "2", spellcheck: "false", placeholder: "22 80 443" }, how === "all" ? portText(cur) : editing ? String(how) : "");
    dialog(how === "all" ? "Ports to test on " + name : editing ? "Edit port " + how + " on " + name : "Add ports to test on " + name, (close) => [h("form", { onsubmit: async (e) => {
      e.preventDefault();
      const list = base.map((c) => ({ proto: c.proto || "tcp", port: c.port })), seen = new Set(base.map((c) => String(c.port)));
      for (const t of ta.value.split(/[\s,;]+/).filter(Boolean)) {
        const m = /^(?:tcp\/)?(\d{1,5})$/i.exec(t);
        if (!m || Number(m[1]) < 1 || Number(m[1]) > 65535) { errorBox(err, "“" + t + "” is not a port: write port numbers, 1 to 65535, separated by spaces, commas or lines."); return; }
        if (!seen.has(m[1])) { seen.add(m[1]); list.push({ proto: "tcp", port: Number(m[1]) }); }
      }
      if (list.length > 64) { errorBox(err, "Up to 64 ports."); return; }
      if (editing && !ta.value.trim()) { errorBox(err, "Give the port, or use Delete to stop testing it."); return; }
      try { await invChange(name, { port_checks: list }); close(); api("POST", "/api/nms/recheck?name=" + encodeURIComponent(name)).catch(() => {}); load(); [3000, 8000].forEach((t) => setTimeout(load, t)); } catch (ex) { errorBox(err, ex.message); }
    } },
    h("p", {}, "Each port is tried with a TCP connection to the device's address on every poll, from the node that polls it. A port that does not accept the connection raises the alert Port not answering. Only TCP is tested."),
    ta, h("p", { class: "hint" }, "Port numbers, e.g. 22 80 443, separated by spaces, commas or lines. UDP can't be tested: a closed UDP port says nothing."), err,
    h("div", { class: "toolbar" }, h("button", { class: "btn primary", type: "submit" }, "Save"), h("button", { class: "btn", type: "button", onclick: close }, "Cancel")))]);
    ta.focus();
  }

  // ── one device ──
  let dev = null, devData = null, tabEls = null;
  let shownDev = null;   // the device whose page is on screen: the next refresh of it is drawn aside and swapped in, in place
  function open(name, tab, ifName) {   // ifName: on the Interfaces tab, that interface is open
    // a device with alerts opens on its Alerts tab, one without on Health; a caller that names a tab gets that tab
    const want = tab || ((alerting[name] || []).length ? "Alerts" : "Health"), i = TABS.indexOf(want);   // (a tab the device does not have: its first one)
    if (i >= 0) kept.tab = i;
    picked.clear(); anchor = null; dev = name; devData = null; shownDev = null; kept.ifSel = ifName || null; kept.ifScroll = !!ifName; kept.probeSel = null; kept.portSel = null; draw(); load(); }
  function back() { dev = null; devData = null; shownDev = null; draw(); load(); }
  // Configs hold what the network keeps secret: only a read/write account is offered the tab (the server refuses a read-only one too)
  const TABS = ["Health", "Interfaces", "Neighbors", "Layer 2", "SLA", "Services", "TCP", "Inventory", "Routing", "Wireless", "Flows", "Logs", "Polling", "Events", "Alerts"].concat(state.session && state.session.read_only ? [] : ["Configs"], ["Notes"]);
  // The page of a device is refreshed every 30 s.  That must not cost the reader the place: the scroll position, what was typed
  // in a filter box and where the cursor was are taken before the refresh and put back after it.
  function saveView() {
    const c = document.querySelector(".content"), ins = [...body.querySelectorAll("input:not([type=checkbox]):not([type=radio]):not([type=button]),select,textarea")];
    const ae = document.activeElement, i = ins.indexOf(ae);
    return { top: c ? c.scrollTop : 0, win: window.scrollY, vals: ins.map((e) => e.value), focus: i, a: i >= 0 && ae.selectionStart != null ? [ae.selectionStart, ae.selectionEnd] : null };
  }
  function restoreView(v) {
    const ins = [...body.querySelectorAll("input:not([type=checkbox]):not([type=radio]):not([type=button]),select,textarea")];
    if (ins.length === v.vals.length) ins.forEach((e, k) => { if (!e.closest(".rangepick") && e.value !== v.vals[k]) e.value = v.vals[k]; });
    if (v.focus >= 0 && ins[v.focus]) { ins[v.focus].focus({ preventScroll: true }); try { if (v.a) ins[v.focus].setSelectionRange(v.a[0], v.a[1]); } catch (_) { /* a field with no selection */ } }
    const c = document.querySelector(".content");
    if (c) c.scrollTop = v.top;
    window.scrollTo(0, v.win);
  }
  async function drawDevice(soft) {
    const d = devData || {}, sn = d.snap;
    const head = h("div", { class: "toolbar" }, h("button", { type: "button", class: "btn", onclick: back }, "‹ All devices"), h("span", { class: "grow" }), canEdit() ? h("button", { type: "button", class: "btn", onclick: () => editDevice(dev) }, "Edit") : null, canEdit() ? h("button", { type: "button", class: "btn", onclick: () => setPaused(dev, !d.disabled) }, d.disabled ? "Resume" : "Pause") : null, NMS.rangeBar(kept.range, (r) => { kept.range = r; drawTab(); }));
    if (!sn) {
      clear(body).append(head, h("div", { class: "card" }, h("header", {}, h("h2", {}, dev)), h("div", { class: "body" }, h("div", { class: "empty" }, devData ? "Not polled yet: " + (d.poller ? "node " + nodeName(d.poller) + " polls it, and has not reported." : "no node at its site answers, or it is off.") : "Loading…"))));
      return;
    }
    const f = sn.facts || {};
    const fact = (k, v) => h("div", { class: "nmsfact" }, h("span", { class: "muted" }, k), h("span", {}, v || "–"));
    const wrapped = (el) => { el.lastChild.style.whiteSpace = "normal"; return el; };   // several names: shown whole, not cut
    const facts = h("div", { class: "card" }, h("header", { class: "bar" }, h("h2", {}, sn.device), h("span", { class: "grow" }), NMS.statusPill(sn.status, sn.detail)),
      h("div", { class: "body nmsfacts" },
        fact("Host name", f.hostname), fact("Vendor", f.vendor), fact("Model", f.model), fact("Serial", f.serial), fact("Software", f.os_version), fact("Up", NMS.dur(f.uptime_s)),
        (d.views || []).length > 1 ? wrapped(fact("Polling Nodes", d.views.map((x) => nodeName(x.node)).join(", "))) : fact("Polling Node", nodeName(d.poller || sn.node)), fact("Backup Node", d.copy ? nodeName(d.copy) : "no other node"), fact("Last poll", NMS.ago(sn.at) + " · " + ((sn.duration_ms || 0) / 1000).toFixed(1) + " s" + (sn.late_s ? " · started " + (sn.late_s < 60 ? sn.late_s + " s" : NMS.dur(sn.late_s)) + " late (" + (sn.late_own ? "its previous poll was still running" : "its node had no free poll slot") + ")" : "")),
        fact("Polled every", d.poll_s ? d.poll_s + " s" + (d.cluster_poll_s && d.poll_s !== d.cluster_poll_s ? " (its own; the cluster's is " + d.cluster_poll_s + " s)" : " (the cluster's interval)") : "–"),
        ...(sn.resources && sn.resources.ha ? [fact("HA state", sn.resources.ha)] : []),
        ...(sn.ip ? [fact("IP address", sn.ip + (sn.ip_old ? " (DNS failing; looked up " + NMS.ago(sn.ip_old) + ")" : ""))] : []),
        ...(sn.detail ? [h("div", { class: "nmsfact wide" }, h("span", { class: "muted" }, "Detail"), h("span", { class: sn.status === "bad" ? "bad" : "warn" }, sn.detail))] : [])));
    // Wireless is for a controller; Flows, Logs and Configs are there only when the inventory has a FlowDirector, LogDirector or ConfigDirector
    const col = d.collectors || {}, hidden = (t) => (t === "Wireless" && !sn.wireless) || (t === "Layer 2" && !sn.l2 && sn.unsupported && (sn.unsupported.l2 || sn.unsupported.l2_nodriver)) || (t === "Flows" && !col.flow) || (t === "Logs" && !col.log) || (t === "Configs" && !col.cfg) || (t === "Services" && !["linux", "windows", "winrm"].includes(d.platform)) || ((d.platform === "ping" || d.platform === "dns") && ["Interfaces", "Health", "Neighbors", "Layer 2", "Inventory", "Routing", "Wireless"].includes(t)) || (d.platform === "dns" && (t === "Flows" || t === "Logs" || t === "Configs")) || (d.platform === "tcp" && ["Interfaces", "Health", "Neighbors", "Layer 2", "SLA", "Inventory", "Routing", "Wireless", "Flows", "Logs", "Configs"].includes(t));   // a ping device and a DNS check have only their latency
    // a DNS or HTTP check: Latency comes first, in the row and as the tab it opens on; a TCP ports device: TCP does
    const first = d.platform === "dns" || d.platform === "http" ? "SLA" : d.platform === "tcp" ? "TCP" : "", order = first ? [first, ...TABS.filter((t) => t !== first)] : TABS;
    if (hidden(TABS[kept.tab])) kept.tab = TABS.indexOf(order.find((t) => !hidden(t)));
    const buttons = order.map((t) => { const i = TABS.indexOf(t); return hidden(t) ? null : h("button", { type: "button", role: "tab", class: "dtab" + (i === kept.tab ? " on" : ""), "aria-selected": i === kept.tab ? "true" : "false", onclick: () => { kept.tab = i; drawDevice(); } }, t === "SLA" && (d.platform === "ping" || d.platform === "dns") ? "Latency" : t); }).filter(Boolean);
    const tabsRow = h("div", { class: "dtabs nmsdevwide", role: "tablist", "aria-label": "Device parts" }, buttons), next = h("div", { class: "nmspan" });
    shownDev = dev;
    // a refresh leaves the Configs tab alone: drawing it again lost the comparison or the configuration the reader had open
    if (soft && TABS[kept.tab] === "Configs" && tabEls.dataset.cfg === dev && body.children[3] === tabEls) {
      [head, facts, tabsRow].forEach((x, k) => body.replaceChild(x, body.children[k]));
      return;
    }
    if (soft) {
      // a refresh: the tab is drawn aside, the page on screen stays as it is until the new one is ready, then it is swapped in
      const view = saveView();
      tabEls = next;
      await drawTab();
      if (tabEls !== next || dev === null) return;   // the reader moved on meanwhile
      clear(body).append(head, facts, tabsRow, next);
      restoreView(view);
      return;
    }
    tabEls = next;
    clear(body).append(head, facts, tabsRow, next);
    drawTab();
  }
  let tabSeq = 0;
  // the port a transceiver sensor is about: "Ethernet1 Rx power" and "1/1/2 lane 3 Rx power" are about "Ethernet1" and "1/1/2"
  const opticPortOf = (n) => String(n).replace(/ (Rx power|Tx power|temperature|Tx bias|voltage)$/, "").replace(/ lane \d+$/, "");
  // an interface's name in one spelling: "TenGigabitEthernet1/1/1" (SNMP, ifDescr) and "Te1/1/1" (ifName) are one port
  const IFLONG = [["tengigabitethernet", "te"], ["tengige", "te"], ["twentyfivegige", "twe"], ["fortygigabitethernet", "fo"], ["fortygige", "fo"], ["hundredgigabitethernet", "hu"], ["hundredgige", "hu"], ["twogigabitethernet", "tw"], ["gigabitethernet", "gi"], ["fastethernet", "fa"], ["ethernet", "eth"]];
  const ifKey = (n) => { const l = String(n).trim().toLowerCase(); const p = IFLONG.find((x) => l.startsWith(x[0])); return p ? p[1] + l.slice(p[0].length) : l; };
  async function series(kind, key) {
    const r = await api("GET", "/api/nms/series?device=" + encodeURIComponent(dev) + "&kind=" + kind + (key ? "&key=" + encodeURIComponent(key) : "") + "&" + NMS.rangeQuery(kept.range));
    const miss = (r.data.node_errors || []).map((e) => e.node);
    if (miss.length && r.data.series) r.data.series.missing = miss;   // nodes that did not answer: what they polled is not in the chart
    return r.data.series;
  }
  const card = (title, ...kids) => h("div", { class: "card" }, h("header", { class: "bar" }, h("h2", {}, tc(title))), h("div", { class: "body" }, ...kids));
  // paged: a long table gets a filter and pages in its header (rows are <tr>s, matched by their text)
  const pagerKept = {};
  const tableCard = (title, cols, rows, csvRows, numCols = [], tableClass = "", paged = false, extra = null, emptyText = "Nothing reported.") => {
    // a table with paged === "always" (the inventory) has the filter and the pages whatever its length; both keep what was typed and the page
    // across the redrawing of the tab
    const pg = paged && (paged === "always" || rows.length > 25) ? DATAVIEW.pager(() => paint(), 50, (pagerKept[dev + "|" + title] = pagerKept[dev + "|" + title] || {})) : null;
    const tbody = h("tbody", {}, pg ? [] : rows);
    function paint() { clear(tbody).append(...pg.slice(rows, (tr) => tr.textContent)); }
    if (pg) paint();
    return h("div", { class: "card" }, h("header", { class: "bar" }, h("h2", {}, tc(title)), h("span", { class: "grow" }), extra, pg ? pg.el : null, csvRows ? csvButton(dev + " " + title, csvRows) : null),
      rows.length ? h("div", { class: "body flush" }, h("div", { class: "scroll" }, h("table", { class: tableClass }, h("thead", {}, h("tr", {}, cols.map((c, i) => h("th", { class: numCols.includes(i) ? "num" : "" }, c)))), tbody)))
        : h("div", { class: "body" }, h("div", { class: "empty" }, emptyText)));
  };
  // What a Proxmox Backup Server holds, as a tree: datastore → namespace → backup group → snapshot (each component names its
  // parent).  Datastores and namespaces start open, groups closed; what was opened, and the filter, stay across a redraw of the tab.
  const treeKept = {};
  function backupTree(inv, readAt) {
    const kept = (treeKept[dev] = treeKept[dev] || { open: {}, q: "" });
    const byId = new Map(inv.map((c) => [c.index, c])), kids = new Map();
    for (const c of inv) { const p = byId.has(c.parent) ? c.parent : ""; if (!kids.has(p)) kids.set(p, []); kids.get(p).push(c); }
    const below = (c) => kids.get(c.index) || [];
    const isGroup = (c) => c.count > 0 && c.class !== "Snapshot";
    const isOpen = (c) => (c.index in kept.open ? kept.open[c.index] : c.class === "Datastore" || c.class === "Namespace");
    // what is beneath a row: snapshots, the newest of them, and how the listed ones were verified
    const sums = new Map();
    const sum = (c) => {
      let s = sums.get(c.index);
      if (s) return s;
      s = { n: 0, at: 0, seen: 0, ok: 0, failed: 0 };
      if (c.class === "Snapshot") { s.n = s.seen = 1; s.at = c.time || 0; s.ok = c.status === "verified" ? 1 : 0; s.failed = c.status === "verify failed" ? 1 : 0; }
      else {
        for (const k of below(c)) { const x = sum(k); s.n += x.n; s.seen += x.seen; s.ok += x.ok; s.failed += x.failed; s.at = Math.max(s.at, x.at); }
        if (isGroup(c)) { s.n = c.count; s.at = c.time || s.at; }
      }
      sums.set(c.index, s);
      return s;
    };
    const size = (n) => { if (!n) return ""; const u = ["B", "KB", "MB", "GB", "TB", "PB"]; let i = 0; while (n >= 1024 && i < u.length - 1) { n /= 1024; i++; } return (n >= 10 || Number.isInteger(n) ? Math.round(n) : n.toFixed(1)) + " " + u[i]; };
    const verified = (c) => {
      const s = sum(c);
      if (c.status === "not read" || c.status === "maintenance") return h("span", { class: "pill warn" }, c.status);
      if (s.failed) return h("span", { class: "pill bad" }, c.class === "Snapshot" ? "failed" : s.failed + " failed");
      if (!s.ok) return h("span", { class: "muted" }, "–");
      // a group past the listing limit has snapshots whose verification is not known here
      return s.ok === s.n ? h("span", { class: "pill ok" }, "verified") : h("span", { class: "muted" }, s.ok + " of " + s.n);
    };
    const label = (c) => (c.class === "Snapshot" ? NMS.when(c.time) : c.class === "Namespace" ? String(c.name).split("/").pop() : c.name);
    const KIND = { Datastore: "Datastore", Namespace: "Namespace", VM: "VM", CT: "CT", Host: "Host" };
    const matches = (c, q) => hasWord(wordsOf(c), q);
    const wordsOf = (c) => [c.name, c.descr, c.owner, c.tags, c.status, c.class, c.class === "Snapshot" ? NMS.when(c.time) : ""].join(" ").toLowerCase();
    const tbody = h("tbody", {});
    const count = h("span", { class: "policy-count muted" });
    function paint() {
      const q = kept.q.trim().toLowerCase();
      // with a filter: the rows that match, what leads to them (opened) and, under a match, whatever is opened
      const hit = new Set();
      if (q) {
        const mark = (c) => { let any = matches(c, q); for (const k of below(c)) any = mark(k) || any; if (any) hit.add(c.index); return any; };
        (kids.get("") || []).forEach(mark);
      }
      const out = [];
      const walk = (c, depth, inMatch) => {
        const self = !q || matches(c, q);
        if (q && !inMatch && !hit.has(c.index)) return;
        const ch = below(c), forced = !!q && ch.some((k) => hit.has(k.index)) && !(c.index in kept.open);
        const open = forced || isOpen(c), s = sum(c), snap = c.class === "Snapshot";
        const toggle = ch.length ? h("button", { type: "button", class: "bk-tog", "aria-expanded": String(open), "aria-label": (open ? "Close " : "Open ") + c.name, onclick: (e) => { if (allOfThem(e)) { for (const x of inv) if (below(x).length) kept.open[x.index] = !open; } else kept.open[c.index] = !open; paint(); } }, open ? "▾" : "▸") : h("span", { class: "bk-tog" });
        const first = h("td", { class: "bk-name" }, toggle, KIND[c.class] ? h("span", { class: "pill tiny" }, KIND[c.class]) : null, h("span", { class: snap ? "" : "bk-label" }, label(c)),
          c.descr ? h("span", { class: "muted bk-note", title: c.descr }, c.descr) : null);
        first.style.paddingLeft = 0.6 + depth * 1.4 + "rem";
        out.push(h("tr", { class: "bk-" + c.class.toLowerCase() }, first,
          h("td", { title: s.at ? NMS.when(s.at) : "" }, snap ? NMS.ago(c.time) : s.at ? NMS.ago(s.at) : "–"),
          h("td", { class: "num" }, c.class === "Datastore" ? (c.total ? size(c.disk) + " of " + size(c.total) : "–") : size(c.disk) || "–"),
          h("td", { class: "num" }, snap ? "" : s.n.toLocaleString()),
          h("td", {}, verified(c)), h("td", {}, c.tags || ""), h("td", {}, c.owner || "")));
        if (!open) return;
        for (const k of ch) walk(k, depth + 1, inMatch || (!!q && self));
        // newest only were kept: say how many the server holds beyond them
        if (isGroup(c) && c.count > ch.length && !q) {
          const more = h("td", { class: "muted bk-name", colspan: "7" }, h("span", { class: "bk-tog" }), (c.count - ch.length).toLocaleString() + " older snapshots are not listed");
          more.style.paddingLeft = 0.6 + (depth + 1) * 1.4 + "rem";
          out.push(h("tr", {}, more));
        }
      };
      (kids.get("") || []).forEach((c) => walk(c, 0, false));
      count.textContent = q && !out.length ? "Nothing matches" : "";
      clear(tbody).append(...out);
    }
    const all = (open) => { for (const c of inv) if (below(c).length) kept.open[c.index] = open || c.class === "Datastore"; paint(); };
    const filter = h("input", { type: "text", class: "policy-filter", placeholder: "Filter", "aria-label": "Filter backups", autocomplete: "off", spellcheck: "false", value: kept.q });
    filter.addEventListener("input", () => { kept.q = filter.value; paint(); });
    const csv = () => {
      const rows = [["Datastore", "Namespace", "Type", "ID", "Name", "Taken (UTC)", "Size (bytes)", "Snapshots in group", "Verification", "Flags", "Owner"]];
      for (const s of inv) {
        if (s.class !== "Snapshot") continue;
        const g = byId.get(s.parent) || {};
        let up = byId.get(g.parent), ns = "";
        while (up && up.class === "Namespace") { ns = ns || up.name; up = byId.get(up.parent); }
        rows.push([up ? up.name : "", ns, g.class || "", String(g.name || "").split("/").pop(), s.descr || "", new Date(s.time * 1000).toISOString(), s.disk || "", g.count || "", s.status || "", s.tags || "", s.owner || ""]);
      }
      return rows;
    };
    paint();
    const cols = ["Backup", "Latest", "Size", "Snapshots", "Verification", "Flags", "Owner"];
    return [h("div", { class: "card" }, h("header", { class: "bar" }, h("h2", {}, tc("Backups")), h("span", { class: "grow" }), h("span", { class: "policy-bar dv-pager" }, count, filter,
        h("button", { type: "button", class: "btn small", onclick: () => all(true) }, "Expand all"), h("button", { type: "button", class: "btn small", onclick: () => all(false) }, "Collapse all")), csvButton(dev + " Backups", csv)),
      h("div", { class: "body flush" }, h("div", { class: "scroll" }, h("table", { class: "nosort bk-tree" }, h("thead", {}, h("tr", {}, cols.map((c, i) => h("th", { class: i === 2 || i === 3 ? "num" : "" }, c)))), tbody)))),
    ];
  }
  const pctAxis = (v) => (Number.isInteger(v) ? v : v.toFixed(1)) + "%";
  // The enlarged chart: drawn again at a large size over the small one, centred on it and kept inside the window, so the
  // pointer is on it as it appears; it goes when the pointer leaves it, on Escape, on scrolling, and when the tab is redrawn.
  // It opens only once the pointer has rested on the small chart for ZOOM_DELAY_MS, not as it passes over.
  const ZOOM_DELAY_MS = 700;
  let zoomEl = null, zoomWait = 0, zoomKeep = false;
  function unzoom() { clearTimeout(zoomWait); if (zoomEl) { zoomEl.remove(); zoomEl = null; } }
  document.addEventListener("keydown", (e) => { if (e.key === "Escape") unzoom(); });
  document.addEventListener("scroll", unzoom, true);
  function zoomChart(small, make, open) {
    unzoom();
    const r = small.getBoundingClientRect();
    const vw = document.documentElement.clientWidth, vh = document.documentElement.clientHeight;
    const w = Math.max(r.width, Math.min(900, vw - 32));
    const z = h("div", { class: "ifzoom" }, make());
    z.style.width = w + "px";
    document.body.append(z);
    const zh = z.getBoundingClientRect().height;
    const left = Math.min(Math.max(8, r.left + r.width / 2 - w / 2), vw - w - 8);
    const top = Math.min(Math.max(8, r.top + r.height / 2 - zh / 2), Math.max(8, vh - zh - 8));
    z.style.left = left + "px"; z.style.top = top + "px";
    z.addEventListener("mouseleave", () => { if (!pan) unzoom(); });
    if (open) { z.classList.add("go"); z.title = open.title || ""; z.addEventListener("click", () => { unzoom(); open(); }); }   // a click on the large chart goes on to the details
    zoomEl = z;
  }
  // ── Dragging a chart through time ──
  // A drag to the right shows what came before, to the left what came after; the range keeps its length.  Every chart of the tab moves along
  // while the pointer does, and what the new stretch holds is read when it is let go.  Not past now, nor past the oldest sample kept.
  let pan = null;
  const panTab = () => (body && dev !== null ? body.querySelector(".nmspan") : null);   // the tab on the page (tabEls may be one still being drawn aside)
  const panCharts = () => [panTab(), zoomEl].filter(Boolean).flatMap((x) => [...x.querySelectorAll("svg.qchart")]);
  const panDraw = (secs) => { for (const g of panCharts()) if (g.qsecs) for (const m of g.querySelectorAll(".qmove")) m.setAttribute("transform", "translate(" + ((g.qoff || 0) + secs) / g.qsecs * g.qwidth + " 0)"); };
  const panRange = (secs) => NMS.moveRange(kept.range, secs);
  document.addEventListener("pointerdown", (e) => {
    if (e.button || pan || !panTab() || e.ctrlKey || e.metaKey || e.shiftKey || e.altKey || !e.target.closest) return;
    const el = e.target.closest(".qhit, .hostcharts > .empty, .ifstrip > .empty");   // a stretch with nothing in it can be dragged on, too
    if (!el || !(panTab().contains(el) || (zoomEl && zoomEl.contains(el)))) return;
    const s = NMS.rangeSpan(kept.range), now = Date.now() / 1000, first = (devData && devData.snap && devData.snap.first) || 0;
    const perPx = ((el.ownerSVGElement && el.ownerSVGElement.qsecs) || s.to - s.from) / (el.getBoundingClientRect().width || 1);
    pan = { id: e.pointerId, x: e.clientX, perPx, secs: 0, moved: false, back: first ? Math.max(0, s.from - first) : 3650 * 86400, on: Math.max(0, now - s.to) };
    clearTimeout(zoomWait);
  });
  document.addEventListener("pointermove", (e) => {
    if (!pan || e.pointerId !== pan.id) return;
    const dx = e.clientX - pan.x;
    if (!pan.moved && Math.abs(dx) < 5) return;
    pan.moved = true;
    clearTimeout(zoomWait);
    document.documentElement.classList.add("qpanning");
    pan.secs = Math.max(-pan.on, Math.min(pan.back, dx * pan.perPx));
    panDraw(pan.secs);
    const bar = body && body.querySelector(".rangepick");
    if (bar) bar.showRange(pan.secs ? panRange(pan.secs) : kept.range);
  });
  const panEnd = async (e) => {
    if (!pan || e.pointerId !== pan.id) return;
    const p = pan;
    pan = null;
    document.documentElement.classList.remove("qpanning");
    if (!p.moved) return;
    // the click that ends a drag opens nothing
    const eat = (ev) => { ev.stopPropagation(); ev.preventDefault(); };
    window.addEventListener("click", eat, true); setTimeout(() => window.removeEventListener("click", eat, true), 0);
    const z = zoomEl, r = z && z.getBoundingClientRect(), over = !!r && e.clientX >= r.left && e.clientX <= r.right && e.clientY >= r.top && e.clientY <= r.bottom;
    if (z && !over) unzoom();
    if (e.type === "pointercancel" || !p.secs || dev === null) { panDraw(0); const bar = body && body.querySelector(".rangepick"); if (bar) bar.showRange(kept.range); return; }
    for (const g of panCharts()) g.qoff = (g.qoff || 0) + p.secs;   // they stay where they were let go until the new ones are there
    const next = panRange(p.secs), name = dev, title = over && z.querySelector("h2") ? z.querySelector("h2").textContent : "";
    kept.range = next;
    zoomKeep = !!title;
    try { await drawDevice(true); } finally { zoomKeep = false; }
    if (!title || zoomEl !== z || pan) return;
    // the large chart is drawn again with the new stretch, from the small one of the same name
    const again = dev === name && kept.range === next && panTab() ? [...panTab().querySelectorAll(".card")].find((c) => c.querySelector("svg.qchart") && c.querySelector("h2") && c.querySelector("h2").textContent === title) : null;
    if (again) requestAnimationFrame(() => requestAnimationFrame(() => { if (zoomEl === z || !zoomEl) again.click(); })); else unzoom();
  };
  document.addEventListener("pointerup", panEnd);
  document.addEventListener("pointercancel", panEnd);
  // ── Flows and Logs: what the FlowDirector and LogDirector clusters of the inventory know of this device (internal/nms/collect.go) ──
  const bytes = (v) => { v = v || 0; const u = ["B", "kB", "MB", "GB", "TB", "PB"]; let i = 0; while (v >= 1000 && i < u.length - 1) { v /= 1000; i++; } return (i ? v.toFixed(v >= 100 ? 0 : 1) : Math.round(v)) + " " + u[i]; };
  // a chart's grid from points [{t, …}] at a regular step
  // The last bucket is still being filled when it ends after now: it is left out, as the collectors' own charts do.
  const ifFlowCache = new Map();   // the flows of an interface by device, interface and range: a refresh draws them at once
  const closedPts = (pts) => {
    if (!pts || pts.length < 3) return pts;
    const ms = pts[0].t > 1e11, step = (pts[1].t - pts[0].t) || (ms ? 60000 : 60), end = pts[pts.length - 1].t + step;
    return end > (ms ? Date.now() : Date.now() / 1000) ? pts.slice(0, -1) : pts;
  };
  const pointsGrid = (pts) => {
    if (!pts || pts.length < 2) return null;
    const step = pts[1].t - pts[0].t || 60;
    return { n: pts.length, start: pts[0].t, step, from: pts[0].t, to: pts[pts.length - 1].t };
  };
  const addrName = (r, k) => { const a = (r.group || {})[k] || "", n = (r.names || {})[k]; return n ? h("span", { title: a }, n, h("span", { class: "muted mono small" }, " " + a)) : h("span", { class: "mono" }, a); };
  const share = (r) => (r.share_pct != null ? NMS.pct(r.share_pct) : "–");
  const rate = (r) => (r.avg_bits_per_sec != null ? NMS.bits(r.avg_bits_per_sec) : "–");
  // A row of a Flows or Logs table opens the collector's page on just that: its own filter, and the range shown here (or, for a message, the
  // minute it was sent).  params is what the page reads from its address (collector: #flow?filter=… and #logs?q=…); nothing is added when the
  // collector has no usable web address.
  const OKADDR = /^[0-9A-Fa-f:.]+$/, OKWORD = /^[\w.%\-\/]{1,80}$/;
  function rowLink(tr, p, page, params, what) {
    if (!params || !p.gui || !/^https:\/\/[^/?#\s]+$/.test(p.gui)) return tr;
    const url = p.gui + "/#" + page + "?" + Object.entries(params).map(([k, v]) => k + "=" + encodeURIComponent(v)).join("&");
    const go = () => { if (!String(window.getSelection && window.getSelection()).length) window.open(url, "_blank", "noopener"); };
    tr.classList.add("go"); tr.setAttribute("role", "link"); tr.tabIndex = 0; tr.title = "Open " + what + " on " + p.collector;
    tr.addEventListener("click", (e) => { if (!e.target.closest("a, button, input, select, textarea")) go(); });
    tr.addEventListener("keydown", (e) => { if ((e.key === "Enter" || e.key === " ") && e.target === tr) { e.preventDefault(); go(); } });
    return tr;
  }
  // the range as the collectors' own pages take it: theirs stop at a month, so anything longer goes as dates
  const linkRange = (r) => (["1h", "6h", "1d", "7d", "30d"].includes(r) ? { range: r } : NMS.rangeSpan(r));
  // the filter of one flow row, and the grouping to show it by (FlowDirector's own next level down)
  const flowRowParams = (kind, g) => {
    let filter = "", by = "";
    if (kind === "conv" && OKADDR.test(g.a || "") && OKADDR.test(g.b || "")) { filter = "(src=" + g.a + " AND dst=" + g.b + ") OR (src=" + g.b + " AND dst=" + g.a + ")"; by = "service"; }
    else if (kind === "svc" && /^\d{1,5}$/.test(String(g.port || "")) && g.port !== "0") { filter = "port=" + g.port + (OKWORD.test(String(g.proto || "")) ? " AND proto=" + g.proto : ""); by = "host"; }
    else if (kind === "if" && OKWORD.test(String(g.exporter || "")) && /^\d{1,10}$/.test(String(g.ifindex || ""))) { filter = "exporter=" + g.exporter + " AND interface=" + g.ifindex; by = "host"; }
    return filter ? { filter, by, ...linkRange(kept.range) } : null;
  };
  // the words of a log line that make a safe search: no operators, no field syntax, at most five
  const logWords = (text) => String(text || "").split(/\s+/).filter((w) => /^[A-Za-z0-9][\w.\-\/:]{2,40}$/.test(w) && !/^(and|or|not)$/i.test(w) && !/[=<>]/.test(w)).slice(0, 5).join(" and ");
  const logRowParams = (m) => {
    const t = Math.floor(Number(m.t) / 1000);
    if (!(t > 1e9)) return null;
    const o = {};
    if (OKADDR.test(m.source || "")) o.source = m.source;
    if (OKWORD.test(m.program || "")) o.program = m.program;
    const q = logWords(m.message);
    if (q) o.q = q;
    if (!o.source && !o.program && !o.q) return null;
    o.from = t - 60; o.to = t + 60;
    return o;
  };
  // The chart tiles of Flows and Logs open the collector's own page (FlowDirector's Flow, LogDirector's Logs) in a new tab.
  function linkTiles(box, p, page, what) {
    if (!p.gui || !/^https:\/\/[^/?#\s]+$/.test(p.gui)) return box;
    // the page opens already set to this device (its exporter addresses, or its first sender) and the range shown here
    const addrs = [...new Set((p.matched || []).filter((a) => /^[0-9A-Fa-f:.]+$/.test(a)))].slice(0, 8);
    let hash = "#" + page;
    if (addrs.length) hash += "?" + (page === "flow" ? "filter=" + encodeURIComponent(addrs.map((a) => "exporter=" + a).join(" OR ")) : "source=" + encodeURIComponent(addrs[0])) + "&" + new URLSearchParams(linkRange(kept.range)).toString();
    const url = p.gui + "/" + hash, title = "Open " + what + " on " + p.collector;
    const go = () => window.open(url, "_blank", "noopener");
    for (const c of box.querySelectorAll(":scope > .card")) {
      c.classList.add("go"); c.setAttribute("role", "link"); c.tabIndex = 0; c.title = title;
      c.addEventListener("click", (e) => { if (!e.target.closest("a, button, input, select, textarea")) go(); });
      c.addEventListener("keydown", (e) => { if ((e.key === "Enter" || e.key === " ") && e.target === c) { e.preventDefault(); go(); } });
    }
    return box;
  }
  function flowPart(p) {
    const d = p.data || {}, out = [];
    const ser = ((d.series || {}).series || []).find((x) => !x.group) || ((d.series || {}).series || [])[0];
    const sp = ser && closedPts(ser.points), g = sp && pointsGrid(sp);
    if (g) {
      const bps = sp.map((x) => (x.bytes * 8) / g.step), pps = sp.map((x) => x.packets / g.step);
      out.push(linkTiles(h("div", { class: "hostcharts" },
        QCHARTS.lineChart("Traffic seen by " + (p.matched.length > 1 ? "its exporters" : "its exporter"), g, [{ label: "Traffic", cls: "t5", values: bps, text: (i) => NMS.bits(bps[i]) }], { unit: "bits/s", floor: 1000, axis: (v) => NMS.bits(v) }),
        QCHARTS.lineChart("Packets", g, [{ label: "Packets", cls: "t6", values: pps, text: (i) => NMS.perSec(pps[i]) }], { unit: "per second", floor: 1, axis: (v) => NMS.num(v, 1) })), p, "flow", "the flows"));
    }
    const rows = (k) => ((d[k] || {}).rows || []);
    const tot = (d.conversations || d.series || {}).total;
    if (tot) out.push(h("p", { class: "hint" }, "In this range: " + bytes(tot.bytes) + ", " + (tot.packets || 0).toLocaleString() + " packets, " + (tot.flows || 0).toLocaleString() + " flows" + (tot.avg_bits_per_sec ? ", " + NMS.bits(tot.avg_bits_per_sec) + " on average" : "") + ((d.conversations || {}).approximate ? " (long ranges come from hourly rollups that keep only the biggest)" : "") + "."));
    const conv = rows("conversations");
    out.push(tableCard("Top conversations", ["Host", "Host", "Bytes", "Share", "Average"], conv.map((r) => rowLink(h("tr", {}, h("td", {}, addrName(r, "a")), h("td", {}, addrName(r, "b")), h("td", { class: "num" }, bytes(r.bytes)), h("td", { class: "num" }, share(r)), h("td", { class: "num" }, rate(r))), p, "flow", flowRowParams("conv", r.group), "these flows")),
      () => [["A", "A name", "B", "B name", "Bytes", "Packets", "Flows", "Share (%)", "Average (b/s)"], ...conv.map((r) => [r.group.a, (r.names || {}).a || "", r.group.b, (r.names || {}).b || "", r.bytes, r.packets, r.flows, r.share_pct ?? "", r.avg_bits_per_sec ?? ""])], [2, 3, 4]));
    const svc = rows("services");
    if (d.services) out.push(tableCard("Top services", ["Service", "Protocol", "Bytes", "Share", "Average"], svc.map((r) => rowLink(h("tr", {}, h("td", {}, (r.names || {}).port || (r.group.port && r.group.port !== "0" ? "port " + r.group.port : "–"), r.group.port && r.group.port !== "0" ? h("span", { class: "muted mono small" }, " " + r.group.port) : null), h("td", {}, (r.names || {}).proto || r.group.proto), h("td", { class: "num" }, bytes(r.bytes)), h("td", { class: "num" }, share(r)), h("td", { class: "num" }, rate(r))), p, "flow", flowRowParams("svc", r.group), "these flows")),
      () => [["Port", "Service", "Protocol", "Bytes", "Packets", "Flows", "Share (%)", "Average (b/s)"], ...svc.map((r) => [r.group.port, (r.names || {}).port || "", (r.names || {}).proto || r.group.proto, r.bytes, r.packets, r.flows, r.share_pct ?? "", r.avg_bits_per_sec ?? ""])], [2, 3, 4]));
    const ifs = rows("interfaces");
    if (d.interfaces) out.push(tableCard("Interfaces in the flows", ["Interface", "Direction", "Bytes", "Share", "Average"], ifs.map((r) => rowLink(h("tr", {}, h("td", {}, (r.names || {}).interface || h("span", { class: "muted" }, "ifIndex " + r.group.ifindex)), h("td", {}, r.group.direction || ""), h("td", { class: "num" }, bytes(r.bytes)), h("td", { class: "num" }, share(r)), h("td", { class: "num" }, rate(r))), p, "flow", flowRowParams("if", r.group), "these flows")),
      () => [["Exporter", "ifIndex", "Interface", "Direction", "Bytes", "Packets", "Flows", "Share (%)", "Average (b/s)"], ...ifs.map((r) => [r.group.exporter, r.group.ifindex, (r.names || {}).interface || "", r.group.direction || "", r.bytes, r.packets, r.flows, r.share_pct ?? "", r.avg_bits_per_sec ?? ""])], [2, 3, 4]));
    const ex = d.exporters || [];
    out.push(h("p", { class: "hint" }, "Exported as " + ex.map((e) => e.addr + (e.format ? " (" + e.format + (e.sampling_rate > 1 ? ", 1 in " + e.sampling_rate : "") + (e.last_seen ? ", last heard " + NMS.ago(e.last_seen) : "") + ")" : "")).join(", ") + "."));
    return out;
  }
  const SEV_ORDER = ["emerg", "alert", "crit", "err", "warning", "notice", "info", "debug"];
  const sevClass = (s) => (["emerg", "alert", "crit", "err"].includes(s) ? "bad" : s === "warning" ? "warn" : s === "notice" ? "info" : "");
  // The one filter box of the Messages bar, with LogDirector's words: words (and, or, not, !word, action=deny) plus host=sw*,
  // program=sshd and severity=err (that severity or worse).  The text is kept (kept.logQ); Enter sends it.
  function logFilterParts(text) {
    const o = { q: [], host: "", program: "", severity: "" };
    for (const w of String(text || "").trim().split(/\s+/).filter(Boolean)) {
      const m = /^(host|program|prog|severity|sev)=(.+)$/i.exec(w);
      if (!m) o.q.push(w);
      else if (/^host$/i.test(m[1])) o.host = m[2];
      else if (/^(program|prog)$/i.test(m[1])) o.program = m[2];
      else o.severity = m[2].toLowerCase();
    }
    o.q = o.q.join(" ");
    return o;
  }
  function logFilterBox() {
    const qIn = h("input", { type: "text", class: "policy-filter nmslogfilter", placeholder: "failed password and not root   host=sw* program=sshd severity=err", "aria-label": "Filter messages", value: kept.logQ || "",
      spellcheck: "false", autocomplete: "off", onkeydown: (e) => { if (e.key === "Enter") { kept.logQ = qIn.value.trim(); drawTab(); } } });
    return qIn;
  }
  // past: the stretch shown when it is an earlier one: with nothing in it, the chart is drawn empty, so that it can be dragged on
  // box: what goes in the bar of the Messages, where every device's logs are shown (Monitor ▸ Device logs)
  function logPart(p, box, past) {
    const d = p.data || {}, out = [];
    const st = d.stats || {}, pts = closedPts(st.series || []), charts = [];
    const g = pointsGrid(pts);
    if (g) {
      const ss = st.severity_series || {};
      const col = (k) => pts.map((_, i) => ((ss[k] || [])[i] || 0));
      const lines = ss.error || ss.warning || ss.info
        ? [["Errors", "sev-err", col("error")], ["Warnings", "sev-warn", col("warning")], ["Other", "sev-other", col("info")]].map(([label, cls, values]) => ({ label, cls, values, text: (i) => values[i].toLocaleString() }))
        : [{ label: "Messages", cls: "t5", values: pts.map((x) => x.count), text: (i) => pts[i].count.toLocaleString() }];
      const per = g.step === 60 ? "minute" : g.step === 3600 ? "hour" : g.step === 86400 ? "day" : g.step >= 3600 ? g.step / 3600 + " hours" : g.step / 60 + " minutes";
      charts.push(QCHARTS.lineChart("Messages per " + per, g, lines, { unit: "messages", floor: 5, axis: (v) => NMS.num(v, 0) }));
    }
    else if (past && st.total != null) {
      const n = 60, z = new Array(n).fill(0);
      charts.push(QCHARTS.lineChart("Messages", { n, start: past.from, step: (past.to - past.from) / (n - 1), from: past.from, to: past.to }, [{ label: "Messages", cls: "t5", values: z, text: () => "0" }], { unit: "messages", floor: 5, axis: (v) => NMS.num(v, 0) }));
    }
    const bySev = st.by_severity || {};
    const sevs = SEV_ORDER.filter((k) => bySev[k]);
    const progs = st.top_programs || [];
    // beside the chart: how many, by severity, and the busiest programs
    if (st.total != null) charts.push(card("In this range",
      h("div", { class: "nmslogsum" }, h("span", {}, h("strong", {}, Number(st.total).toLocaleString()), " messages"), ...sevs.map((k) => h("span", { class: "pill " + sevClass(k) }, k + " " + Number(bySev[k]).toLocaleString()))),
      ...(progs.length ? [h("table", { class: "tight" }, h("thead", {}, h("tr", {}, h("th", {}, "Busiest programs"), h("th", { class: "num" }, "Messages"))),
        h("tbody", {}, progs.slice(0, 8).map((x) => h("tr", {}, h("td", { class: "mono" }, x.name || "–"), h("td", { class: "num" }, Number(x.count).toLocaleString())))))] : [])));
    if (charts.length) out.push(linkTiles(h("div", { class: "hostcharts" }, ...charts), p, "logs", "the messages"));
    const msgs = [...(((d.messages || {}).messages) || [])].reverse();   // newest first
    const more = (d.messages || {}).truncated;
    const wide = !!box;   // every device's logs (Monitor ▸ Logs): a column for the device each message came from
    const msgCard = tableCard("Messages" + (msgs.length ? " (" + (more ? "newest " : "") + msgs.length.toLocaleString() + ")" : ""), wide ? ["When", "Device", "Severity", "Program", "Message"] : ["When", "Severity", "Program", "Message"],
      msgs.map((m) => rowLink(h("tr", {}, h("td", { class: "mono", title: m.time || "" }, dateTime(m.t)),
        ...(wide ? [h("td", { class: "mono", title: (m.host || "") + (m.source ? " " + m.source : "") }, m.device || m.host || m.source || "")] : []),
        h("td", {}, h("span", { class: "pill " + sevClass(m.severity) }, m.severity)), h("td", { class: "mono" }, m.program || ""), h("td", { class: "wrap mono small" }, m.message || "")), p, "logs", wide ? null : logRowParams(m), "these messages")),
      () => [["Time (UTC)", "Device", "Severity", "Facility", "Host", "Program", "Sender", "Message"], ...msgs.map((m) => [m.time || new Date(m.t).toISOString(), m.device || "", m.severity, m.facility || "", m.host || "", m.program || "", m.source || "", m.message || ""])], [], "tight nmslogs");
    // the filter sits in the Messages bar, between its title and the download, as in LogDirector
    const bar = msgCard.querySelector("header.bar");
    if (bar) { bar.classList.add("evbar"); for (const el of box || [logFilterBox()]) bar.insertBefore(el, bar.querySelector(".grow")); }
    out.push(msgCard);
    const sd = d.senders || [], asked = d.searched || [];
    if (!box) out.push(h("p", { class: "hint" }, "Sent from " + sd.map((x) => x.addr + (x.host ? " (" + x.host + ")" : "")).join(", ") + (sd.length > asked.length ? "; the " + asked.length + " busiest are searched" : "") + "."));
    return out;
  }
  // the answer of every collector: its data, or why there is none
  function collectorView(rep, flows) {
    if (rep.none) return [card(flows ? "Flows" : "Logs", h("div", { class: "empty" }, rep.none))];
    const what = flows ? "exporter" : "sender", ids = [...(rep.addresses || []), ...(flows ? [] : rep.names || [])];
    return rep.parts.flatMap((p) => {
      const head = rep.parts.length > 1 || rep.scope === "gateway" ? [h("h3", { class: "dv-head" }, p.collector)] : [];
      if (p.error) toLog(p.collector + ": " + p.error, !!p.data);
      if (!p.data) {
        if (p.error) return head;
        return [...head, card(flows ? "Flows" : "Logs", h("div", { class: "empty" },
          p.collector + " has no " + what + " that is this device. Looked for " + (ids.length ? ids.join(", ") : "its address (none known yet)") + "." +
          (p.hidden ? " " + p.hidden + " " + what + (p.hidden > 1 ? "s'" : "'s") + " address is hidden by the privacy level of the MCP key indir uses there: give that key the privacy level none." : "")))];
      }
      return [...head, ...(flows ? flowPart(p) : logPart(p, null, NMS.customRange(kept.range)))];
    });
  }
  async function drawTab() {
    loadWrites();
    if (!zoomKeep) unzoom();   // (kept while a drag on the large chart brings in another stretch)
    if (!tabEls || !devData || !devData.snap) return;
    const my = ++tabSeq, sn = devData.snap, el = tabEls;
    const fresh = () => my === tabSeq;
    const unsupported = (k) => sn.unsupported && sn.unsupported[k];
    switch (TABS[kept.tab]) {
    case "Interfaces": {
      const rates = devData.rates || {};
      const lrates = devData.link_rates || {};
      const itags = devData.if_tags || {};
      const ports = [...(sn.ports || [])].sort((x, y) => x.name.localeCompare(y.name, undefined, { numeric: true })); // 1/1/2 before 1/1/10
      const rateTxt = (m) => (m >= 1000 ? m / 1000 + " Gb/s" : m + " Mb/s");
      // A click on an interface opens its charts in a row of their own just under it, small and side by side; a click on it
      // again closes them.  Pointing at a chart shows it large over the page until the pointer leaves it.
      const COLS = 12;   // (right-click an interface: Set provider rate…)
      // an interface's addresses, one a line; IPv6 link-local ones (fe80::) dimmed
      const addrCell = (l) => h("td", { class: "addrs" }, ...(l && l.length ? l.flatMap((a, k) => [...(k ? [h("br")] : []), h("span", { class: /^fe80:/i.test(a) ? "muted" : "" }, a)]) : ["–"]));
      const charts = h("div", { class: "ifstrip" });
      const rows = ports.flatMap((p0) => {
        const p = overlay(dev, p0);
        const r = rates[p.name], admin = p.admin_up === false, oper = p.oper_up, on = kept.ifSel === p.name;
        const lr = lrates[p.name];
        const tr = h("tr", { class: "click" + (on ? " sel" : "") + (admin ? " muted" : ""), oncontextmenu: canEdit() ? rowMenu([["Set provider rate…", () => linkRateDialog(dev, p, lr)], ["Tags…", () => ifTagsDialog(dev, p, itags[p.name])], ...(canDescribe(devData.platform) ? [["Description…", () => portDescDialog(dev, p)]] : []), ...(canVLAN(devData.platform) ? [["VLAN…", () => portVLANDialog(dev, p)]] : []), ...(canClear(devData.platform) ? [["Clear counters…", () => portClearDialog(dev, p)]] : []), ...(canShut(devData.platform) ? ["-", [admin ? "No shutdown" : "Shutdown", () => portAdminDialog(dev, p), admin ? "" : "danger"]] : [])]) : null, "aria-expanded": on ? "true" : "false", onclick: () => { kept.ifSel = on ? null : p.name; drawTab(); } },
          h("td", {}, h("strong", {}, p.name)), h("td", { class: "trunc" + (p.pending ? " muted" : ""), title: p.description || "" }, p.description || ""),
          h("td", {}, ...(itags[p.name] || []).map((t) => h("span", { class: "pill" }, t))), addrCell(p.addresses),
          h("td", {}, admin ? h("span", { class: "pill" }, "admin down") : oper == null ? "–" : h("span", { class: "pill " + (oper ? "ok" : "bad") }, oper ? "up" : "down")),
          h("td", { class: "num", title: lr ? "port " + (p.speed_mbps ? rateTxt(p.speed_mbps) : "speed unknown") + "; the provider's rate is used for In use / Out use (right-click to change)" : "" },
            lr ? h("span", {}, (lr.in_mbps ? rateTxt(lr.in_mbps) : "port") + " ↓ / " + (lr.out_mbps ? rateTxt(lr.out_mbps) : "port") + " ↑") : p.speed_mbps ? rateTxt(p.speed_mbps) : "–"),
          h("td", { class: "num" }, r ? NMS.bits(r.in_bps) : "–"), h("td", { class: "num" }, r ? NMS.bits(r.out_bps) : "–"),
          h("td", { class: "num" }, r && r.in_util != null ? NMS.pct(r.in_util) : "–"), h("td", { class: "num" }, r && r.out_util != null ? NMS.pct(r.out_util) : "–"),
          h("td", { class: "num" + (r && (r.in_err || r.out_err) ? " bad" : "") }, r ? NMS.perSec(r.in_err + r.out_err) : "–"),
          h("td", { class: "num" + (r && (r.in_disc || r.out_disc) ? " warn" : "") }, r ? NMS.perSec(r.in_disc + r.out_disc) : "–"));
        return on ? [tr, h("tr", { class: "ifchartsrow" }, h("td", { colspan: COLS }, charts))] : [tr];
      });
      clear(el).append(tableCard("Interfaces", ["Name", "Description", "Tags", "Addresses", "State", "Speed", "In", "Out", "In use", "Out use", "Errors", "Discards"], rows,
        () => [["Name", "Description", "Tags", "Addresses", "Admin up", "Oper up", "Speed (Mb/s)", "In (b/s)", "Out (b/s)", "Errors (/s)", "Discards (/s)"], ...ports.map((p) => { const r = rates[p.name] || {}; return [p.name, p.description || "", (itags[p.name] || []).join(" "), (p.addresses || []).join(" "), p.admin_up, p.oper_up, p.speed_mbps || "", r.in_bps ?? "", r.out_bps ?? "", r.in_err + r.out_err || "", r.in_disc + r.out_disc || ""]; })], [5, 6, 7, 8, 9, 10, 11], "tight nmsports"),
      );
      if (kept.ifScroll) { kept.ifScroll = false; const t = el.querySelector("tr.sel"); if (t) t.scrollIntoView({ block: "center" }); }   // opened from the Dashboard: the interface is in view
      if (!kept.ifSel) return;
      charts.append(h("div", { class: "empty" }, "Loading…"));
      // The flows of the interface are asked for at once, beside the other charts' data (the transceiver's take a while, and the flows
      // must not wait for them, nor they for the flows).
      const ifn0 = kept.ifSel, fkey = dev + "\x00" + ifn0 + "\x00" + kept.range, fhit = ifFlowCache.get(fkey);
      const flowReq = !(devData.collectors || {}).flow ? null : (fhit && Date.now() - fhit.at <= 45000) ? Promise.resolve(fhit.r)
        : api("GET", "/api/nms/flows/interface?device=" + encodeURIComponent(dev) + "&interface=" + encodeURIComponent(ifn0) + "&" + NMS.rangeQuery(kept.range))
          .then((r) => { ifFlowCache.set(fkey, { at: Date.now(), r: r.data }); if (ifFlowCache.size > 200) ifFlowCache.delete(ifFlowCache.keys().next().value); return r.data; }, () => null);
      try {
        const s = await series("if", kept.ifSel);
        if (!fresh()) return;
        const g = NMS.grid(s, pollS);
        if (!g) { clear(charts).append(h("div", { class: "empty" }, "Not enough samples of " + kept.ifSel + " in this range yet.")); return; }
        const inB = g.col("in_bps"), outB = g.col("out_bps"), inU = g.col("in_util"), outU = g.col("out_util"), inE = g.col("in_err"), outE = g.col("out_err"), inD = g.col("in_disc"), outD = g.col("out_disc");
        const perSec = (title, a, b) => () => QCHARTS.lineChart(title, g.d, [{ label: "In", cls: "t5", values: a, text: (i) => NMS.perSec(a[i]) }, { label: "Out", cls: "t6", values: b, text: (i) => NMS.perSec(b[i]) }], { unit: "per second", floor: 1, axis: (v) => NMS.num(v, 2) });
        // a transceiver's light (and temperature) in the port's own charts: the sensors named for this port, and their history
        const optic = ((sn.resources && sn.resources.sensors) || []).filter((x) => x.kind === "optic" && x.reading != null && ifKey(opticPortOf(x.name)) === ifKey(kept.ifSel));
        let gs2 = null;
        if (optic.length) { try { gs2 = NMS.grid(await series("sensors"), pollS); } catch (_) { gs2 = null; } if (!fresh()) return; }
        const lights = optic.filter((x) => x.units === "dBm").sort((a, b) => a.name.localeCompare(b.name, undefined, { numeric: true })), biases = optic.filter((x) => x.units === "mA" && / Tx bias$/.test(x.name)).sort((a, b) => a.name.localeCompare(b.name, undefined, { numeric: true }));
        const optT = optic.find((x) => x.units !== "dBm" && !(x.units === "mA" || x.units === "V" || x.units === "A")), optV = optic.find((x) => x.units === "V" && / voltage$/.test(x.name));
        const LCLS = ["t5", "t6", "t1", "t2", "t3", "t4", "t7", "t8"];
        const lightChart = () => QCHARTS.lineChart("Optical power", gs2.d, lights.slice(0, 8).map((x, k) => {
          const v = gs2.col(x.name, (y) => Math.max(0, y + 60));   // the chart draws from 0 and takes no negative value: dBm is drawn 60 up
          return { label: x.name.slice(opticPortOf(x.name).length + 1).replace(/ power$/, ""), cls: LCLS[k], values: v, text: (i) => (v[i] == null || v[i] < 0 ? "–" : NMS.num(v[i] - 60, 2) + " dBm") };
        }), { unit: "dBm", floor: 60, axis: (v) => NMS.num(v - 60, 0) });
        const optTempChart = () => { const v = gs2.col(optT.name); return QCHARTS.lineChart("Transceiver temperature", gs2.d, [{ label: "Temperature", cls: "t3", values: v, text: (i) => (v[i] == null || v[i] < 0 ? "–" : NMS.num(v[i], 1) + " °C") }], { unit: "°C", floor: 10, axis: (y) => NMS.num(y, 0) }); };
        const biasChart = () => QCHARTS.lineChart("Tx bias", gs2.d, biases.slice(0, 8).map((x, k) => {
          const v = gs2.col(x.name);
          return { label: x.name.slice(opticPortOf(x.name).length + 1).replace(/ ?Tx bias$/, "") || "Bias", cls: LCLS[k], values: v, text: (i) => (v[i] == null || v[i] < 0 ? "–" : NMS.num(v[i], 2) + " mA") };
        }), { unit: "mA", floor: 1, axis: (y) => NMS.num(y, 0) });
        const voltChart = () => { const v = gs2.col(optV.name); return QCHARTS.lineChart("Transceiver voltage", gs2.d, [{ label: "Voltage", cls: "t2", values: v, text: (i) => (v[i] == null || v[i] < 0 ? "–" : NMS.num(v[i], 2) + " V") }], { unit: "V", floor: 1, axis: (y) => NMS.num(y, 1) }); };
        const makers = [
          () => QCHARTS.lineChart("Traffic", g.d, [{ label: "In", cls: "t5", values: inB, text: (i) => NMS.bits(inB[i]) }, { label: "Out", cls: "t6", values: outB, text: (i) => NMS.bits(outB[i]) }], { unit: "bits/s", floor: 1000, axis: (v) => NMS.bits(v) }),
          ...(inU.some((v) => v >= 0) ? [() => QCHARTS.lineChart("Link use", g.d, [{ label: "In", cls: "t5", values: inU, text: (i) => NMS.pct(inU[i]) }, { label: "Out", cls: "t6", values: outU, text: (i) => NMS.pct(outU[i]) }], { unit: "%", floor: 10, axis: pctAxis })] : []),
          perSec("Errors", inE, outE), perSec("Discards", inD, outD),
          ...(gs2 && lights.length ? [lightChart] : []), ...(gs2 && optT ? [optTempChart] : []),
          ...(gs2 && biases.length ? [biasChart] : []), ...(gs2 && optV ? [voltChart] : [])];
        charts.style.gridTemplateColumns = "repeat(" + (makers.length > 6 ? 4 : makers.length) + ", minmax(0, 1fr))";   // a port with all the transceiver's charts takes two rows
        // pointing at a chart (or a click on it) shows it large; `open` is what a click on the large one does
        const tile = (make, open) => {
          const c = make();
          c.addEventListener("mouseenter", () => { clearTimeout(zoomWait); zoomWait = setTimeout(() => { if (c.isConnected && c.matches(":hover")) zoomChart(c, make, open); }, ZOOM_DELAY_MS); });
          c.addEventListener("mouseleave", () => clearTimeout(zoomWait));
          c.addEventListener("click", () => { clearTimeout(zoomWait); zoomChart(c, make, open); });
          return c;
        };
        clear(charts).append(...makers.map((m) => tile(m)));
        // The flows the FlowDirector saw on this interface, as one more chart when there are some: asked after the others are drawn (it
        // can take a while), and only when the inventory has a FlowDirector.
        if (flowReq) {
          const ifn = ifn0, d0 = dev;
          // Not charts.isConnected: a refresh draws the tab aside and swaps it in when it is done, so its charts are not on the page yet.
          const alive = () => fresh() && kept.ifSel === ifn && dev === d0;
          let flowMake = null;
          const note = () => {};   // no chart is all there is to say: nothing is written under the charts
          const paint = (data) => {
            for (const o of charts.querySelectorAll(".ifflow")) o.remove();
            if (!data) return;
            const parts = data.parts || [], part = parts.find((x) => x.data && x.data.series);
            const why = parts.map((x) => x.note || x.error).filter(Boolean)[0];
            if (!part) { if (why) note(why); return; }
            const ser = (part.data.series || {}).series || [];
            // the report also has the interfaces at the other end of the same flows: only this one's own series count
            const own = part.data.ifindex ? String(part.data.ifindex) : "";
            const pick = (dir) => { const x = ser.find((y) => { const q = y.group || {}; return q.direction === dir && (!own || String(q.ifindex) === own); }); return x ? x.points || [] : []; };
            const pin = pick("in"), pout = pick("out"), ts = [...pin, ...pout].map((x) => x.t).sort((a, b) => a - b), step = (part.data.series || {}).step_sec || 0;
            // a minute without a flow has no point: the grid is made from the width of a point, and what is missing is 0
            const fg = step ? pointsGrid(closedPts(Array.from({ length: ts.length ? Math.min(5000, Math.round((ts[ts.length - 1] - ts[0]) / step) + 1) : 0 }, (_, i) => ({ t: ts[0] + i * step })))) : pointsGrid(closedPts(pin.length >= pout.length ? pin : pout));
            if (!fg) { note("FlowDirector has too few points in this range"); return; }
            const bps = (pts) => { const m = new Map(pts.map((x) => [x.t, x])); return Array.from({ length: fg.n }, (_, i) => { const x = m.get(fg.start + i * fg.step); return x ? (x.bytes * 8) / fg.step : 0; }); };
            const fi = bps(pin), fo = bps(pout);
            const make = () => QCHARTS.lineChart("Flows", fg, [{ label: "In", cls: "t5", values: fi, text: (i) => NMS.bits(fi[i]) }, { label: "Out", cls: "t6", values: fo, text: (i) => NMS.bits(fo[i]) }],
              { unit: "bits/s", floor: 1000, axis: (v) => NMS.bits(v) });
            if (flowMake) makers.splice(makers.indexOf(flowMake), 1);
            makers.push(flowMake = make);
            charts.style.gridTemplateColumns = "repeat(" + (makers.length > 6 ? 4 : makers.length) + ", minmax(0, 1fr))";
            // a click on the large chart opens FlowDirector's own Flow page on just this interface: its hosts, services and conversations, in the range shown here
            let open = null;
            const exps = String(part.data.exporter || "").split(",").filter((x) => OKADDR.test(x)), idx = String(part.data.ifindex || "");
            if (exps.length && /^\d{1,10}$/.test(idx) && /^https:\/\/[^/?#\s]+$/.test(part.gui || "")) {
              const url = part.gui + "/#flow?" + new URLSearchParams({ filter: "(" + exps.map((x) => "exporter=" + x).join(" OR ") + ") AND interface=" + idx, by: "host", ...linkRange(kept.range) }).toString();
              open = () => window.open(url, "_blank", "noopener");
              open.title = "Open the flows of " + ifn + " on " + part.collector;
            }
            const hosts = (part.data.hosts || []).filter((x) => OKADDR.test(x));   // a server that does not export: the flows to and from its addresses
            if (hosts.length && /^https:\/\/[^/?#\s]+$/.test(part.gui || "")) {
              const url = part.gui + "/#flow?" + new URLSearchParams({ filter: "host=" + hosts.join(","), by: "conversation", ...linkRange(kept.range) }).toString();
              open = () => window.open(url, "_blank", "noopener");
              open.title = "Open the flows of " + hosts.join(", ") + " on " + part.collector;
            }
            const c = tile(make, open);
            c.classList.add("ifflow");
            charts.append(c);
          };
          const draw = (data) => { try { if (data) paint(data); else note("FlowDirector did not answer"); } catch (e) { note("it could not be drawn (" + (e && e.message || e) + ")"); } };
          // a refresh waits for it a moment only; a slower answer is drawn on the page when it comes (as long as it is still this drawing)
          const r = await Promise.race([flowReq, new Promise((res) => setTimeout(() => res(undefined), 1500))]);
          if (r !== undefined) { if (alive()) draw(r); } else flowReq.then((x) => { if (alive()) draw(x); });
        }
      } catch (e) { if (fresh()) fail(charts)(e); }
      return;
    }
    case "Health": {
      // A reading in short units; a fan or power supply that is fine (or absent) and reads 0 has no reading: IOS-XE gives 0 rpm
      // and 0 W where it does not measure them.
      const UNIT = { celsius: "°C", "degrees-celsius": "°C", watts: "W", watt: "W", "revolutions-per-minute": "rpm", rpm: "rpm", volts: "V", amperes: "A", percent: "%" };
      const sensorReading = (s) => {
        if (s.reading == null || (s.reading === 0 && (s.kind === "fan" || s.kind === "psu") && NMS.stateClass(s.state) !== "bad" && NMS.stateClass(s.state) !== "warn")) return "–";
        const u = s.units ? UNIT[String(s.units).toLowerCase()] || s.units : "";
        return NMS.num(s.reading, 2) + (u ? (u === "°C" || u === "%" ? "" : " ") + u : "");
      };
      const res = sn.resources;
      if (!res) { clear(el).append(card("Health", h("div", { class: "empty" }, unsupported("resources") ? "This platform's driver does not read the device's health." : "Not read yet."))); return; }
      const charts = h("div", { class: "hostcharts" });
      const allSens = res.sensors || [];
      // a transceiver's readings are charted with its interface (Interfaces tab); one that names no interface is listed here, not lost
      const portKeys = new Set((sn.ports || []).map((p) => ifKey(p.name)));
      const sens = allSens.filter((s) => s.kind !== "optic" || !portKeys.has(ifKey(opticPortOf(s.name))));
      const order = { ups: 0, battery: 1, psu: 2, fan: 3, temperature: 4 };
      sens.sort((a, b) => (order[a.kind] ?? 9) - (order[b.kind] ?? 9) || a.name.localeCompare(b.name, undefined, { numeric: true }));
      const why = DATAVIEW.notReported(res.details && res.details.unavailable);
      // a DNS server (Technitium) answers with query counts, not CPU or memory
      const said = (res.details && res.details.protocols) || {}, hour = (said.stats_last_hour || {}).stats, day = (said.stats_last_day || {}).stats;
      const DNS = [["Queries", "totalQueries"], ["No error", "totalNoError"], ["Server failure", "totalServerFailure"], ["No such name", "totalNxDomain"], ["Refused", "totalRefused"],
        ["Authoritative", "totalAuthoritative"], ["Recursive", "totalRecursive"], ["Cached", "totalCached"], ["Blocked", "totalBlocked"], ["Dropped", "totalDropped"], ["Clients", "totalClients"],
        ["Zones", "zones"], ["Cache entries", "cachedEntries"], ["Blocked zones", "blockedZones"], ["Block list zones", "blockListZones"]].filter(([, k]) => [hour, day].some((s) => s && s[k] != null));
      const count = (s, k) => (s && s[k] != null ? Number(s[k]).toLocaleString() : "–");
      const dnsCard = DNS.length ? tableCard("DNS", ["", "Last hour", "Last day"], DNS.map(([l, k]) => h("tr", {}, h("td", {}, l), h("td", { class: "num" }, count(hour, k)), h("td", { class: "num" }, count(day, k)))),
        () => [["", "Last hour", "Last day"], ...DNS.map(([l, k]) => [l, (hour || {})[k] ?? "", (day || {})[k] ?? ""])], [1, 2]) : null;
      const mems = [...(res.memory || [])].sort((a, b) => !!a.pool - !!b.pool);
      const disks = (res.storage || []).filter((d) => d.name || d.size);   // a file system the device names nothing of is not one
      // Memory and Storage each beside its chart of use over time, then the power supplies, fans and sensors
      const memChart = h("div", {}), diskChart = h("div", {});
      const memCard = tableCard("Memory", ["Memory", "Used", "", "Used / total"], mems.map((m) => {
        const fill = h("span", { class: "dv-fill " + (m.pool ? "t-other" : m.used_percent >= 90 ? "g-bad" : m.used_percent >= 75 ? "g-warn" : "g-ok") });
        fill.style.width = Math.min(100, Math.max(1, m.used_percent || 0)).toFixed(1) + "%";
        const gib = (b) => (b >= 1073741824 ? (b / 1073741824).toFixed(1) + " GiB" : (b / 1048576).toFixed(b >= 10485760 ? 0 : 1) + " MiB");
        return h("tr", { class: m.pool ? "muted" : "" }, h("td", {}, m.name || "memory", m.pool ? h("span", { class: "pill tiny", title: "A heap of one process (IOS, or IOS-XE's IOSd), not the device's memory: it is not what the charts, the Dashboard and the memory alert use. IOS-XE's lsmpi_io is always nearly full by design." }, "process pool") : null),
          h("td", { class: "num" }, NMS.pct(m.used_percent)), h("td", { class: "dv-memtrack" }, h("span", { class: "dv-track" }, fill)),
          h("td", { class: "num" }, m.total ? gib(m.used || m.total - (m.free || 0)) + " / " + gib(m.total) : "–"));
      }), () => [["Memory", "Process pool", "Used (%)", "Used (bytes)", "Free (bytes)", "Total (bytes)"], ...mems.map((m) => [m.name, !!m.pool, m.used_percent, m.used || "", m.free || "", m.total || ""])], [1, 3]);
      const diskCard = tableCard("Storage", ["File system", "Used", "Size"], disks.map((d) => h("tr", {}, h("td", {}, d.name || "–"), h("td", { class: "num" }, NMS.pct(d.used_percent)), h("td", { class: "num" }, d.size ? (d.size >= 1073741824 ? (d.size / 1073741824).toFixed(1) + " GiB" : (d.size / 1048576).toFixed(0) + " MiB") : "–"))), null, [1, 2]);
      if (dnsCard && !mems.length && !disks.length && !allSens.length) clear(el).append(dnsCard, charts, ...(why ? [why] : []));
      else clear(el).append(charts,
        ...(dnsCard ? [dnsCard] : []),
        h("div", { class: "hostcharts" }, memCard, memChart),
        ...(disks.length ? [h("div", { class: "hostcharts" }, diskCard, diskChart)] : [diskCard]),
        tableCard("Power, fans and sensors", ["Kind", "Name", "State", "Reading"], sens.map((s) => h("tr", {}, h("td", {}, s.kind), h("td", {}, s.name), h("td", {}, NMS.statePill(s.state)), h("td", { class: "num" }, sensorReading(s)))),
          () => [["Kind", "Name", "State", "Reading", "Units"], ...sens.map((s) => [s.kind, s.name, s.state || "", s.reading ?? "", s.units || ""])], [3]),
        ...(why ? [why] : []));
      // one line per memory (or file system), in the table's order; click a name in the legend to see that one alone
      const useChart = (box, title, ser, names, none) => {
        const gx = NMS.grid(ser, pollS);
        const have = gx ? names.filter((n) => gx.col(n).some((v) => v >= 0)) : [];
        if (!have.length) { clear(box).append(card(title, h("div", { class: "empty" }, none))); return false; }
        const cls = ["t1", "t3", "t2", "t4", "t5", "t6", "t7", "t8"];
        clear(box).append(QCHARTS.lineChart(title, gx.d, have.slice(0, 8).map((n, k) => { const v = gx.col(n); return { label: n, cls: cls[k], values: v, text: (i) => NMS.pct(v[i]) }; }),
          { unit: "%", fixedMax: 100, axis: pctAxis, legend: true, legendBelow: true, pick: { sel: null } }));
        return true;
      };
      const since = "Not enough samples in this range yet: each poll keeps it from v32 on.";
      try {
        const [hs, ss, ms, ds, us] = await Promise.all([series("health"), series("sensors"), series("memory"), disks.length ? series("storage") : null, series("uptime").catch(() => null)]);
        if (!fresh()) return;
        const memDrawn = useChart(memChart, "Memory use", ms, mems.map((m) => m.name || "memory"), since);
        if (disks.length) useChart(diskChart, "Storage use", ds, disks.map((d) => d.name), since);
        const g = NMS.grid(hs, pollS);
        if (g && ["cpu", "mem"].some((k) => g.col(k).some((v) => v >= 0))) {
          const cpu = g.col("cpu"), mem = g.col("mem");
          // the memory has its own chart beside its table; its line is drawn here only when that chart has nothing to show
          const lines = [], some = (v) => v.some((x) => x >= 0);
          if (some(cpu)) lines.push({ label: "CPU", cls: "t1", values: cpu, text: (i) => NMS.pct(cpu[i]) });
          if (!memDrawn && some(mem)) lines.push({ label: "Memory", cls: "t3", values: mem, text: (i) => NMS.pct(mem[i]) });
          if (lines.length) charts.append(QCHARTS.lineChart(lines.map((l) => l.label).join(" and ").replace("and M", "and m"), g.d, lines, { unit: "%", fixedMax: 100, axis: pctAxis }));
        }
        const gs = NMS.grid(ss, pollS), temps = sens.filter((s) => s.kind === "temperature" && s.reading != null).map((s) => s.name);
        if (gs && temps.length) {
          const cls = ["t1", "t2", "t3", "t4", "t5", "t6", "t7", "t8"];
          charts.append(QCHARTS.lineChart("Temperatures", gs.d, temps.slice(0, 8).map((n, k) => { const v = gs.col(n); return { label: n, cls: cls[k], values: v, text: (i) => NMS.num(v[i]) + " °C" }; }), { unit: "°C", floor: 40, axis: (v) => Math.round(v) + " °C", legend: true, legendBelow: true }));
        }
        // a UPS: the battery's charge and what it carries, in per cent
        const upsLines = sens.filter((s) => s.reading != null && s.units === "%" && (s.kind === "battery" || /load/i.test(s.name)));
        if (gs && upsLines.length) {
          const cls = ["t3", "t1", "t2", "t4"];
          charts.append(QCHARTS.lineChart("Battery and load", gs.d, upsLines.slice(0, 4).map((x, k) => { const v = gs.col(x.name); return { label: x.name, cls: cls[k], values: v, text: (i) => NMS.num(v[i], 1) + " %" }; }), { unit: "%", fixedMax: 100, axis: pctAxis }));
        }
        const gu = NMS.grid(us, pollS);
        if (gu && gu.col("uptime").some((v) => v >= 0)) {   // a drop is a restart
          const up = gu.col("uptime").map((v) => (v == null || v < 0 ? v : v / 86400));
          charts.append(QCHARTS.lineChart("Uptime", gu.d, [{ label: "Uptime", cls: "t2", values: up, text: (i) => (up[i] == null || up[i] < 0 ? "–" : NMS.dur(Math.round(up[i] * 86400))) }], { unit: " d", floor: 1, axis: (v) => (v < 1 ? Math.round(v * 24) + " h" : Math.round(v * 10) / 10 + " d") }));
        }
        else if (!(gu && gu.col("uptime").some((v) => v >= 0)) && !(sn.facts && sn.facts.uptime_s)) { /* the device reports no uptime: no chart */ }
        else if (!(gu && gu.col("uptime").some((v) => v >= 0))) charts.append(card("Uptime", h("div", { class: "empty" }, "Collecting: the chart needs two polls that read the uptime. It is kept from v79 on.")));
        if (!g && !gs && !gu) charts.append(h("div", { class: "empty" }, "Not enough samples in this range yet."));
      } catch (e) { if (fresh()) { fail(charts)(e); clear(memChart); clear(diskChart); } }
      return;
    }
    case "Polling": {
      const top = h("div", {}), charts = h("div", { class: "hostcharts" });
      // a slow read is followed by the requests it sent (key "read › path"), the slowest first
      const all = Object.entries(sn.reads || {}), errs = sn.errors || {};
      const kids = (k) => all.filter(([, r]) => r.read === k).sort((a, b) => b[1].ms - a[1].ms);
      const reads = all.filter(([, r]) => !r.read).sort((a, b) => b[1].ms - a[1].ms).flatMap((e) => [e, ...kids(e[0])]);
      const took = (ms) => (ms < 1000 ? ms + " ms" : (ms / 1000).toFixed(1) + " s");
      const size = (b) => (b < 1024 ? b + " B" : b < 1048576 ? (b / 1024).toFixed(0) + " KB" : (b / 1048576).toFixed(1) + " MB");
      const why = (k) => errs[k] || (k === "l2" && sn.l2_err) || (k === "routes" && sn.routes_err) || "";
      // what a request line says: how many were sent, the slowest, how much came back, how many failed or were cut off
      const detail = (r) => r.n + (r.n === 1 ? " request" : " requests") + (r.n > 1 ? ", slowest " + took(r.max) : "") + ", " + size(r.bytes || 0) + (r.bad ? ", " + r.bad + " failed or cut off" : "");
      const name = (k, r) => (r.read ? h("span", { class: "muted", title: k }, "↳ " + k.slice(r.read.length + 3)) : k);
      const cols = ["Read", "Took", "Last run", "Result"];
      clear(el).append(top, charts, tableCard("Reads", cols, reads.map(([k, r]) => h("tr", {}, h("td", {}, name(k, r)), h("td", { class: "num" }, took(r.ms)), h("td", {}, NMS.ago(r.at)), h("td", { class: why(k) || r.bad ? "trunc bad" : "", title: why(k) || (r.read ? detail(r) : "") }, why(k) || (r.read ? detail(r) : "ok")))),
        () => [cols, ...reads.map(([k, r]) => [k, r.ms, new Date(r.at * 1000).toISOString(), why(k) || (r.read ? detail(r) : "ok")])], [1]));
      try {
        const r = (await api("GET", "/api/nms/series?device=" + encodeURIComponent(dev) + "&kind=poll&" + NMS.rangeQuery(kept.range))).data;
        if (!fresh()) return;
        const st = r.stats, of = (n) => (st.polls ? (Math.floor((1000 * n) / st.polls) / 10) + " %" : "–");
        const stat = (k, v) => h("div", { class: "nmsfact" }, h("span", { class: "muted" }, k), h("span", {}, v));
        top.append(card("Polls", st.polls ? h("div", { class: "nmsfacts" }, stat("Polls", String(st.polls)), stat("Answered", of(st.polls - st.failed)), stat("Every read ok", of(st.polls - st.failed - st.part)),
          stat("No answer", String(st.failed)), stat("Started late", String(st.late)), stat("Average time", took(st.avg_ms)), stat("95% within", took(st.p95_ms)), stat("Slowest", took(st.max_ms)))
          : h("div", { class: "empty" }, "No polls kept in this range yet.")));
        const g = NMS.grid(r.series, pollS);
        if (g) {
          const sec = g.col("seconds"), ans = g.col("answered"), all = g.col("complete");
          charts.append(QCHARTS.lineChart("Poll time", g.d, [{ label: "Seconds", cls: "t1", values: sec, text: (i) => (sec[i] < 0 ? "–" : NMS.num(sec[i], 2) + " s") }], { unit: " s", floor: 1, axis: (v) => NMS.num(v, 1) + " s" }),
            QCHARTS.lineChart("Polls answered", g.d, [{ label: "Answered", cls: "t3", values: ans, text: (i) => NMS.pct(ans[i]) }, { label: "Every read ok", cls: "t2", values: all, text: (i) => NMS.pct(all[i]) }], { unit: "%", fixedMax: 100, axis: pctAxis, legend: true, legendBelow: true }));
        }
      } catch (e) { if (fresh()) fail(charts)(e); }
      return;
    }
    case "TCP": {
      const cfg = devData.port_checks || [], got = new Map((sn.port_checks || []).map((r) => [r.proto + "/" + r.port, r]));
      const charts = h("div", { class: "ifstrip" });
      // right-click a port: Add (more ports), Edit (change this one), Delete (stop testing it)
      const dropPort = async (c) => {
        try {
          await invChange(dev, { port_checks: cfg.filter((x) => x.port !== c.port) });
          if (kept.portSel === String(c.port)) kept.portSel = null;
          load();
        } catch (ex) { NMS.flash(ex.message, true); }
      };
      const portMenu = (c) => (canEdit() ? rowMenu([["Add", () => portsDialog(dev, cfg, "add")], ["Edit", () => portsDialog(dev, cfg, c.port)], ["Delete", () => dropPort(c), "danger"]]) : null);
      if (kept.portSel && !cfg.some((c) => String(c.port) === kept.portSel)) kept.portSel = null;
      const rows = cfg.flatMap((c) => {
        const k = (c.proto || "tcp") + "/" + c.port, r = got.get(k), on = kept.portSel === String(c.port);
        const tr = h("tr", { class: "click" + (on ? " sel" : ""), "aria-expanded": on ? "true" : "false", oncontextmenu: portMenu(c), onclick: () => { kept.portSel = on ? null : String(c.port); drawTab(); } }, h("td", { class: "mono" }, c.port), h("td", {}, r ? h("span", { class: "pill " + (r.state === "open" ? "ok" : "bad") }, r.state) : h("span", { class: "pill idle" }, "not tested yet")),
          h("td", { class: "num" }, r && r.rtt_ms != null ? r.rtt_ms.toFixed(1) + " ms" : "–"), h("td", { class: "muted" }, r && r.error ? r.error : ""));
        return on ? [tr, h("tr", { class: "ifchartsrow" }, h("td", { colspan: 4 }, charts))] : [tr];
      });
      clear(el).append(
        h("div", { class: "toolbar" }, canEdit() ? h("button", { class: "btn primary", type: "button", onclick: () => portsDialog(dev, cfg, cfg.length ? "all" : "add") }, cfg.length ? "Choose ports…" : "Add ports…") : null,
          h("span", { class: "muted small" }, cfg.length ? cfg.length + " tested" : "none tested")),
        cfg.length ? tableCard("TCP ports", ["Port", "State", "Connect time", "Detail"], rows, () => [["Port", "State", "Connect time (ms)", "Detail"], ...cfg.map((c) => { const r = got.get((c.proto || "tcp") + "/" + c.port) || {}; return [c.port, r.state || "", r.rtt_ms ?? "", r.error || ""]; })], [2], "nmsports")
          : h("p", { class: "hint" }, "Choose the TCP ports to test on this device, e.g. 22 80 443. Each is tried on every poll; one that does not answer raises an alert and an event."),
      );
      if (!kept.portSel) return;
      charts.append(h("div", { class: "empty" }, "Loading…"));
      try {
        const sr = await series("port", kept.portSel);
        if (!fresh()) return;
        const g = NMS.grid(sr, pollS);
        if (!g) { clear(charts).append(h("div", { class: "empty" }, "Not enough samples of port " + kept.portSel + " in this range yet.")); return; }
        const up = g.col("up"), rtt = g.col("rtt");
        const makers = [
          () => QCHARTS.lineChart("Open or not", g.d, [{ label: "tcp/" + kept.portSel, cls: "t1", values: up, text: (i) => (up[i] == null || up[i] < 0 ? "–" : up[i] >= 1 ? "open" : "not answering") }], { unit: "", fixedMax: 1, axis: (v) => (Math.abs(v - 1) < 0.01 ? "open" : Math.abs(v) < 0.01 ? "closed" : "") }),
          ...(rtt.some((v) => v != null && v >= 0) ? [() => QCHARTS.lineChart("Connect time", g.d, [{ label: "tcp/" + kept.portSel, cls: "t5", values: rtt, text: (i) => (rtt[i] == null || rtt[i] < 0 ? "–" : rtt[i].toFixed(1) + " ms") }], { unit: "ms", floor: 1, axis: (v) => v.toFixed(v < 10 ? 1 : 0) })] : []),
        ];
        clear(charts).append(...makers.map((make) => {
          const c = make();   // pointing at one shows it large, as an interface's charts do
          c.addEventListener("mouseenter", () => { clearTimeout(zoomWait); zoomWait = setTimeout(() => { if (c.isConnected && c.matches(":hover")) zoomChart(c, make); }, ZOOM_DELAY_MS); });
          c.addEventListener("mouseleave", () => clearTimeout(zoomWait));
          return c;
        }));
      } catch (e) { if (fresh()) fail(charts)(e); }
      return;
    }
    case "Services": {
      let vs = sn.services || [];
      // the list is what is configured (it is saved with the device, so it stays over a reload and a restart); the polled state is shown where
      // a poll has read it, and a service no poll has read yet says so
      const pend = pendingSvc[dev], names = Array.isArray(devData.watch) ? devData.watch : pend ? pend.names : null;
      if (names) {
        const by = new Map(vs.map((v) => [v.name, v]));
        vs = names.map((n) => by.get(n) || (pend && pend.rows.find((r) => r.name === n)) || { name: n, state: "next poll", up: true, waiting: true });
        if (pend && devData.watch && names.length === (sn.services || []).length && names.every((n) => by.has(n))) delete pendingSvc[dev];
      }
      const pick = canEdit() ? h("button", { type: "button", class: "btn primary", onclick: () => pickServices(dev) }, vs.length ? "Choose services…" : "Choose services to watch…") : null;
      // a click on a service opens its chart in a row of its own just under it (as an interface's); a click again closes it
      const charts = h("div", { class: "ifstrip" });
      if (kept.svcSel && !vs.some((v) => v.name === kept.svcSel)) kept.svcSel = null;
      // right-click a service: Add (the picker), Edit (the picker too: tick or untick), Delete (stop watching it)
      const unwatch = async (name) => {
        const rest = vs.filter((x) => x.name !== name);
        try {
          await invChange(dev, { remove_services: [name] });
          pendingSvc[dev] = { names: rest.map((x) => x.name), rows: rest };
          if (kept.svcSel === name) kept.svcSel = null;
          api("POST", "/api/nms/recheck?name=" + encodeURIComponent(dev)).catch(() => {});
          load();
        } catch (ex) { NMS.flash(ex.message, true); }
      };
      const svcMenu = (v) => (canEdit() ? rowMenu([["Add", () => pickServices(dev)], ["Edit", () => pickServices(dev)], ["Delete", () => unwatch(v.name), "danger"]]) : null);
      const rows = vs.flatMap((v) => {
        const on = kept.svcSel === v.name;
        const tr = h("tr", { oncontextmenu: svcMenu(v), class: "click" + (v.up ? "" : " paused") + (on ? " sel" : ""), "aria-expanded": on ? "true" : "false", onclick: () => { kept.svcSel = on ? null : v.name; drawTab(); } },
          h("td", {}, h("strong", {}, v.display || v.name)), h("td", { class: "mono" }, v.name), h("td", {}, h("span", { class: "pill " + (v.up ? "ok" : "bad") }, v.state)), h("td", {}, v.start || "–"));
        return on ? [tr, h("tr", { class: "ifchartsrow" }, h("td", { colspan: 4 }, charts))] : [tr];
      });
      clear(el).append(h("div", { class: "toolbar" }, pick, h("span", { class: "muted small" }, vs.length ? vs.length + " watched" : "Nothing is watched yet.")),
        tableCard("Services", ["Service", "Name", "State", "Starts"], rows, () => [["Service", "Name", "State", "Starts"], ...vs.map((v) => [v.display, v.name, v.state, v.start])], [], "nmsports"),
      );
      if (!kept.svcSel) return;
      charts.append(h("div", { class: "empty" }, "Loading…"));
      try {
        const sr = await series("service", kept.svcSel);
        if (!fresh()) return;
        const g = NMS.grid(sr, pollS);
        if (!g) { clear(charts).append(h("div", { class: "empty" }, "Not enough samples of " + kept.svcSel + " in this range yet.")); return; }
        const up = g.col("up");
        charts.style.gridTemplateColumns = "minmax(0, 32rem)";
        const make = () => QCHARTS.lineChart("Running or not", g.d, [{ label: kept.svcSel, cls: "t1", values: up, text: (i) => (up[i] == null || up[i] < 0 ? "–" : up[i] >= 1 ? "running" : "not running") }], { unit: "", fixedMax: 1, axis: (v) => (Math.abs(v - 1) < 0.01 ? "running" : Math.abs(v) < 0.01 ? "stopped" : "") });
        const c = make();   // pointing at it shows it large, as an interface's charts do
        c.addEventListener("mouseenter", () => { clearTimeout(zoomWait); zoomWait = setTimeout(() => { if (c.isConnected && c.matches(":hover")) zoomChart(c, make); }, ZOOM_DELAY_MS); });
        c.addEventListener("mouseleave", () => clearTimeout(zoomWait));
        clear(charts).append(c);
      } catch (e) { if (fresh()) fail(charts)(e); }
      return;
    }
    case "Neighbors": {
      const byPort = (a, b) => String(a || "").localeCompare(String(b || ""), undefined, { numeric: true });
      const ns = [...(sn.neighbors || [])].sort((a, b) => byPort(a.local_port, b.local_port) || byPort(a.remote_name, b.remote_name));   // 1/1/2 before 1/1/10
      clear(el).append(tableCard("Neighbors (LLDP and CDP)", ["Protocol", "Local port", "Neighbor", "Its port", "Address", "Description"],
        ns.map((n) => h("tr", { oncontextmenu: n.remote_addr ? rowMenu(netToolMenu(n.remote_addr)) : null }, h("td", {}, (n.protocol || "").toUpperCase()), h("td", {}, n.local_port), h("td", {}, h("strong", {}, n.remote_name || "–")), h("td", {}, n.remote_port || "–"), h("td", { class: "mono" }, n.remote_addr || "–"), h("td", { class: "trunc", title: n.remote_desc || "" }, n.remote_desc || ""))),
        () => [["Protocol", "Local port", "Neighbor", "Its port", "Address", "Description"], ...ns.map((n) => [n.protocol, n.local_port, n.remote_name, n.remote_port, n.remote_addr, n.remote_desc])]),
    );
      return;
    }
    case "Layer 2": {
      const l2 = sn.l2 || {}, macs = l2.macs || [], arp = l2.arp || [], vlans = l2.vlans || [];
      const why = DATAVIEW.notReported(l2.unavailable);
      const counted = (name, shown, whole) => name + (whole ? " (" + whole.toLocaleString() + (whole > shown ? ", first " + shown.toLocaleString() + " kept" : "") + ")" : "");
      const STATUS = { learned: "", self: "the device's own", static: "static", other: "other" };
      clear(el).append(
        tableCard(counted("MAC address table", macs.length, l2.mac_count), ["MAC address", "VLAN", "Port", "Status"],
          macs.map((m) => h("tr", { oncontextmenu: rowMenu([ouiItem(m.mac)]) }, h("td", { class: "mono" }, m.mac), h("td", { class: "num" }, m.vlan || "–"), h("td", {}, m.port || "–"), h("td", {}, STATUS[m.status] != null ? STATUS[m.status] || "learned" : m.status || ""))),
          () => [["MAC address", "VLAN", "Port", "Status"], ...macs.map((m) => [m.mac, m.vlan || "", m.port, m.status])], [1], "l2t", true, null,
          sn.l2_err ? "" : l2.unavailable && l2.unavailable.mac ? "The device has no bridge table to read." : (unsupported("l2") || unsupported("l2_nodriver")) ? "This platform's driver does not read the MAC table." : !sn.l2_at ? "Not read yet: the tables are read every 5 minutes." : "The device lists no MAC addresses."),
        tableCard(counted("ARP and IPv6 neighbors", arp.length, l2.arp_count), ["IP address", "MAC address", "Interface", "Type", "State"],
          arp.map((a) => h("tr", { oncontextmenu: rowMenu([...netToolMenu(a.ip), "-", ouiItem(a.mac)]) }, h("td", { class: "mono" }, a.ip), h("td", { class: "mono" }, a.mac), h("td", {}, a.interface || "–"), h("td", {}, a.type || "–"), h("td", {}, a.state || "–"))),
          () => [["IP address", "MAC address", "Interface", "Type", "State"], ...arp.map((a) => [a.ip, a.mac, a.interface, a.type, a.state])], [], "l2t", true, null,
          l2.unavailable && l2.unavailable.arp ? "The device has no ARP table to read." : (unsupported("l2") || unsupported("l2_nodriver")) ? "This platform's driver does not read the ARP table." : !sn.l2_at ? "Not read yet: the tables are read every 5 minutes." : "The device lists no neighbors."),
        tableCard("VLANs", ["VLAN", "Name", "Ports (native VLAN)"],
          vlans.map((v) => h("tr", {}, h("td", { class: "num" }, v.id), h("td", {}, v.name || "–"), h("td", {}, (v.ports || []).length > 12 ? v.ports.slice(0, 12).join(", ") + " … +" + (v.ports.length - 12) : (v.ports || []).join(", ") || "–"))),
          () => [["VLAN", "Name", "Ports"], ...vlans.map((v) => [v.id, v.name, (v.ports || []).join(" ")])], [0], "l2t", false, null, (unsupported("l2") || unsupported("l2_nodriver")) ? "This platform's driver does not read the VLAN table here." : "The device lists no VLANs."),
        ...(why ? [why] : []));
      return;
    }
    case "SLA": {
      // a ping, DNS or HTTP device that does not answer: the reading at hand is that of its last answer
      const silent = sn.status === "bad" && sn.probes_at !== sn.at && ["ping", "dns", "http"].includes(devData.platform);
      const ps = (sn.probes || []).map((p) => (silent ? { ...p, state: "no answer", rtt_ms: null, loss_pct: 100 } : p));
      const charts = h("div", { class: "hostcharts" });
      const ms = (v) => (v == null ? "–" : NMS.num(v) + " ms");
      if (!kept.probeSel && ps.length === 1) kept.probeSel = ps[0].id;   // one probe (a ping device's latency): drawn without a click
      const selP = ps.find((x) => x.id === kept.probeSel);
      // ping and DNS checks on several gateways: what each polling node finds, since one gateway's answer is not another's
      const vs = (devData.platform === "dns" || devData.platform === "http" || devData.platform === "ping") ? devData.views || [] : [];
      const word = { ok: "Up", warn: "Degraded", bad: "Down" };
      const perNode = vs.length > 1 ? tableCard("Every polling node", ["Node", "State", "RTT", "Last poll", "Detail"],
        vs.map((x) => h("tr", {}, h("td", {}, nodeName(x.node)), h("td", {}, x.status ? NMS.statePill(word[x.status] || x.status) : "–"), h("td", { class: "num" }, ms(x.rtt_ms)), h("td", {}, x.at ? NMS.ago(x.at) : "–"), h("td", { class: "trunc", title: x.detail || "" }, x.detail || ""))),
        () => [["Node", "State", "RTT (ms)", "Last poll", "Detail"], ...vs.map((x) => [nodeName(x.node), x.status || "", x.rtt_ms ?? "", x.at ? new Date(x.at * 1000).toISOString() : "", x.detail || ""])]) : null;
      clear(el).append(...(perNode ? [perNode] : []), ...(selP ? [h("h3", { class: "nmssel" }, "Probe ", h("span", { class: "mono" }, selP.tag || selP.id))] : []), charts, tableCard("SLA probes", ["Probe", "Type", "Target", "State", "RTT", "Min / max", "Jitter", "Loss", "MOS", "Every"],
        ps.map((p) => h("tr", { class: "click" + (kept.probeSel === p.id ? " sel" : ""), onclick: () => { kept.probeSel = p.id; drawTab(); } },
          h("td", { title: p.id }, h("strong", {}, p.tag || p.id)), h("td", {}, p.type || "–"), h("td", { class: "mono" }, p.target || "–"), h("td", {}, NMS.statePill(p.state)),
          h("td", { class: "num" }, ms(p.rtt_ms)), h("td", { class: "num" }, p.min_ms == null ? "–" : NMS.num(p.min_ms) + " / " + NMS.num(p.max_ms)), h("td", { class: "num" }, ms(p.jitter_ms)),
          h("td", { class: "num" + (p.loss_pct ? " bad" : "") }, p.loss_pct == null ? "–" : NMS.pct(p.loss_pct)), h("td", { class: "num" }, p.mos == null ? "–" : p.mos.toFixed(2)), h("td", { class: "num" }, p.freq_s ? p.freq_s + " s" : "–"))),
        () => [["ID", "Tag", "Type", "Target", "State", "RTT (ms)", "Min (ms)", "Max (ms)", "Jitter (ms)", "Loss (%)", "MOS", "Every (s)"], ...ps.map((p) => [p.id, p.tag, p.type, p.target, p.state, p.rtt_ms ?? "", p.min_ms ?? "", p.max_ms ?? "", p.jitter_ms ?? "", p.loss_pct ?? "", p.mos ?? "", p.freq_s || ""])], [4, 5, 6, 7, 8, 9]),
    );
      if (!kept.probeSel) return;
      try {
        const s = await series("probe", kept.probeSel);
        if (!fresh()) return;
        const g = NMS.grid(s, pollS), p = ps.find((x) => x.id === kept.probeSel) || {};
        if (!g) { charts.append(h("div", { class: "empty" }, "Not enough samples of this probe in this range yet.")); return; }
        const rtt = g.col("rtt"), jit = g.col("jitter"), loss = g.col("loss");
        charts.append(QCHARTS.lineChart("Round trip", g.d, [{ label: "RTT", cls: "t1", values: rtt, text: (i) => ms(rtt[i]) }, ...(jit.some((v) => v >= 0) ? [{ label: "Jitter", cls: "t4", values: jit, text: (i) => ms(jit[i]) }] : [])], { unit: "ms", floor: 10, axis: (v) => Math.round(v) + " ms" }));
        if (loss.some((v) => v >= 0)) charts.append(QCHARTS.lineChart("Loss", g.d, [{ label: "Loss", cls: "t8", values: loss, text: (i) => NMS.pct(loss[i]) }], { unit: "%", floor: 5, axis: pctAxis }));
      } catch (e) { if (fresh()) fail(charts)(e); }
      return;
    }
    case "Inventory": {
      const inv = sn.inventory || [];
      if (devData.platform === "pbs" && inv.length) { clear(el).append(...backupTree(inv, sn.inventory_at)); return; }
      // an organization's list (Meraki) has its own columns: the site and the addresses of each member
      const org = devData.platform === "meraki" && inv.some((c) => c.site || c.mac), tags = org && inv.some((c) => c.tags);
      const orgCols = ["Site", "Name", "Status", "IP address", "Public IP", "MAC address", "Model", "Serial", "Firmware"].concat(tags ? ["Tags"] : []);
      const live = Object.fromEntries((sn.members || []).map((m) => [m.serial, m.status]));   // read every poll; the rest of the list with the inventory
      const orgRow = (c) => [c.site, c.name, live[c.serial] || c.status, c.ip, c.public_ip, c.mac, c.model, c.serial, c.fw_rev].concat(tags ? [c.tags] : []).map((v) => v || "");
      // Create device: one Meraki device of the organization as a device of its own (option serial), with this device's address, login and gateways
      const createMember = async (c) => {
        try {
          const inv = (await api("GET", "/api/nms/inventory")).data, devs = inv.devices || [];
          const have = devs.find((x) => x.platform === "meraki" && String((x.options || {}).serial || "").toUpperCase() === c.serial.toUpperCase());
          if (have) { NMS.flash(c.serial + " is already the device " + have.name + ".", true); return; }
          const org = devs.find((x) => x.name === dev);
          if (!org) { NMS.flash("No device " + dev + " in the inventory.", true); return; }
          const taken = new Set(devs.map((x) => x.name.toLowerCase()));
          let nm = String(c.name || c.serial).replace(/[^A-Za-z0-9._-]+/g, "-").replace(/^[^A-Za-z0-9]+/, "").slice(0, 64) || c.serial;
          if (taken.has(nm.toLowerCase())) nm = nm.slice(0, 64 - c.serial.length - 1) + "-" + c.serial;
          const device = { name: nm, platform: "meraki", address: org.address, options: { ...(org.options || {}), serial: c.serial },
            ...(org.port ? { port: org.port } : {}), ...(org.insecure ? { insecure: true } : {}), ...(org.ca_pem ? { ca_pem: org.ca_pem } : {}), ...(org.credential ? { credential: org.credential } : {}), ...(org.poll_node ? { poll_node: org.poll_node } : {}) };
          await api("POST", "/api/nms/inventory", { op: "add", device, gateways: org.gateways || [] });
          NMS.flash("Created the device " + nm + " (" + c.serial + ").", false);
          api("POST", "/api/nms/recheck?name=" + encodeURIComponent(nm), {}).catch(() => {});
        } catch (e) { NMS.flash(e.message, true); }
      };
      // Create device on a Proxmox VM or container (option vmid) or a vCenter virtual machine (option vm): a device of its own with the cluster's address, login and gateways
      const guestOpt = devData.platform === "proxmox" || devData.platform === "pdm" ? "vmid" : "vm";
      const createGuest = async (c) => {
        const parts = String(c.index || "").split("/"), vmid = parts.pop();
        const remote = devData.platform === "pdm" ? parts[1] || "" : "";   // Datacenter Manager: qemu/REMOTE/100
        try {
          const inv = (await api("GET", "/api/nms/inventory")).data, devs = inv.devices || [];
          const org = devs.find((x) => x.name === dev);
          if (!org) { NMS.flash("No device " + dev + " in the inventory.", true); return; }
          const have = devs.find((x) => x.platform === devData.platform && String((x.options || {})[guestOpt] || "") === vmid && (!remote || (x.options || {}).remote === remote) && x.address === org.address && (x.port || 0) === (org.port || 0));
          if (have) { NMS.flash(c.class + " " + vmid + " is already the device " + have.name + ".", true); return; }
          const taken = new Set(devs.map((x) => x.name.toLowerCase()));
          let nm = String(c.name || "guest-" + vmid).replace(/[^A-Za-z0-9._-]+/g, "-").replace(/^[^A-Za-z0-9]+/, "").slice(0, 64) || "guest-" + vmid;
          const sfx = (remote ? remote + "-" : "") + vmid;
          if (taken.has(nm.toLowerCase())) nm = nm.slice(0, Math.max(1, 64 - sfx.length - 1)) + "-" + sfx;
          const opts = { ...(org.options || {}), [guestOpt]: vmid, ...(remote ? { remote } : {}) };
          delete opts.node;   // the guest is found wherever it runs
          const device = { name: nm, platform: devData.platform, address: org.address, options: opts,
            ...(org.port ? { port: org.port } : {}), ...(org.insecure ? { insecure: true } : {}), ...(org.ca_pem ? { ca_pem: org.ca_pem } : {}), ...(org.credential ? { credential: org.credential } : {}), ...(org.poll_node ? { poll_node: org.poll_node } : {}) };
          await api("POST", "/api/nms/inventory", { op: "add", device, gateways: org.gateways || [] });
          NMS.flash("Created the device " + nm + " (" + c.class + " " + vmid + ").", false);
          api("POST", "/api/nms/recheck?name=" + encodeURIComponent(nm), {}).catch(() => {});
        } catch (e) { NMS.flash(e.message, true); }
      };
      const pveMenu = (c) => (canEdit() && (c.class === "VM" || c.class === "LXC") && /\/(vm-\d+|\d+|[0-9a-f]{8}-[0-9a-f-]{27})$/.test(c.index || "") ? rowMenu([["Create device", () => createGuest(c)]]) : null);
      // Create device on a FortiAP of a FortiGate's list: the access point as a device of its own (option serial), read through this
      // FortiGate with its address, login and gateways
      const createAP = async (c) => {
        try {
          const inv = (await api("GET", "/api/nms/inventory")).data, devs = inv.devices || [];
          const org = devs.find((x) => x.name === dev);
          if (!org) { NMS.flash("No device " + dev + " in the inventory.", true); return; }
          const have = devs.find((x) => x.platform === "fortiap" && String((x.options || {}).serial || "").toUpperCase() === c.serial.toUpperCase());
          if (have) { NMS.flash(c.serial + " is already the device " + have.name + ".", true); return; }
          // an access point still called by its serial number is named after its location
          const where = String(c.descr || "").split(" · ")[1], plain = !c.name || c.name.toUpperCase() === c.serial.toUpperCase();
          const taken = new Set(devs.map((x) => x.name.toLowerCase()));
          let nm = String(plain && where ? "ap-" + where : c.name || c.serial).replace(/[^A-Za-z0-9._-]+/g, "-").replace(/^[^A-Za-z0-9]+/, "").slice(0, 64) || c.serial;
          if (taken.has(nm.toLowerCase())) nm = nm.slice(0, 64 - c.serial.length - 1) + "-" + c.serial;
          const device = { name: nm, platform: "fortiap", address: org.address, options: { serial: c.serial },
            ...(org.port ? { port: org.port } : {}), ...(org.insecure ? { insecure: true } : {}), ...(org.ca_pem ? { ca_pem: org.ca_pem } : {}), ...(org.credential ? { credential: org.credential } : {}), ...(org.poll_node ? { poll_node: org.poll_node } : {}) };
          await api("POST", "/api/nms/inventory", { op: "add", device, gateways: org.gateways || [] });
          NMS.flash("Created the device " + nm + " (" + c.serial + ").", false);
          api("POST", "/api/nms/recheck?name=" + encodeURIComponent(nm), {}).catch(() => {});
        } catch (e) { NMS.flash(e.message, true); }
      };
      const apMenu = (c) => (canEdit() && devData.platform === "fortios" && c.serial && String(c.descr || "").startsWith("FortiAP") ? rowMenu([["Create device", () => createAP(c)]]) : null);
      const orgMenu = (c) => (canEdit() && c.serial ? rowMenu([...(c.ip ? [...netToolMenu(c.ip), "-"] : []), ["Create device", () => createMember(c)]]) : c.ip ? rowMenu(netToolMenu(c.ip)) : null);
      // a Technitium cluster's servers: what each is, how it answers and where
      const cluster = devData.platform === "technitium" && inv.some((c) => c.role);
      const clCols = ["Class", "Name", "Role", "Status", "IP address", "Model"];
      const clRow = (c) => [c.class, c.name, c.role, c.status, c.ip, c.model].map((v) => v || "");
      // a Proxmox cluster's nodes, VMs and containers
      const pve = (devData.platform === "proxmox" || devData.platform === "vcenter" || devData.platform === "xcpng" || devData.platform === "pdm") && inv.length > 0, pveTags = pve && inv.some((c) => c.tags);
      const pveCols = ["Type", "ID", "Name", "Node", "Status", "IP address", "CPUs", "Memory", "Disk"].concat(pveTags ? ["Tags"] : []);
      const size = (n) => { if (!n) return ""; const u = ["B", "KB", "MB", "GB", "TB"]; let i = 0; while (n >= 1024 && i < u.length - 1) { n /= 1024; i++; } return (n >= 10 || Number.isInteger(n) ? Math.round(n) : n.toFixed(1)) + " " + u[i]; };
      const pveRow = (c) => [c.class, !/^(VM|LXC)/.test(c.class) ? "" : String(c.index || "").split("/").pop(), c.name, !/^(VM|LXC)/.test(c.class) ? "" : c.host, c.status, c.ip, c.cpus, size(c.mem), size(c.disk)].concat(pveTags ? [c.tags] : []).map((v) => (v == null ? "" : String(v)));
      clear(el).append(pve ? tableCard("Components", pveCols,
        inv.map((c) => h("tr", { oncontextmenu: pveMenu(c) }, ...pveRow(c).map((v, i) => h("td", { class: i === 4 && v === "offline" ? "bad" : i === 4 && v === "stopped" ? "muted" : i === 5 ? "mono" : i === 1 || i >= 6 && i <= 8 ? "num" : "" }, v || "–")))),
        () => [pveCols, ...inv.map(pveRow)], [1, 6, 7, 8], "", "always") : cluster ? tableCard("Components", clCols,
        inv.map((c) => h("tr", {}, ...clRow(c).map((v, i) => h("td", { class: i === 3 && v === "unreachable" ? "bad" : i === 4 ? "mono" : "" }, v || "–")))),
        () => [clCols, ...inv.map(clRow)], [], "", "always") : org ? tableCard("Components", orgCols,
        inv.map((c) => h("tr", { oncontextmenu: orgMenu(c) }, ...orgRow(c).map((v, i) => h("td", { class: i === 2 && v === "offline" ? "bad" : i === 2 && v === "alerting" ? "warn" : i >= 3 && i <= 5 || i === 7 ? "mono" : "" }, v || "–")))),
        () => [orgCols, ...inv.map(orgRow)], [], "", "always") : tableCard("Components", ["Class", "Name", "Description", "Model", "Serial", "Hardware", "Firmware", "Software"],
        inv.map((c) => h("tr", { oncontextmenu: apMenu(c) }, h("td", {}, c.class || "–"), h("td", {}, c.name || ""), h("td", { class: "trunc", title: c.descr || "" }, c.descr || ""), h("td", {}, c.model || ""), h("td", { class: "mono" }, c.serial || ""), h("td", {}, c.hw_rev || ""), h("td", {}, c.fw_rev || ""), h("td", {}, c.sw_rev || ""))),
        () => [["Index", "Parent", "Class", "Name", "Description", "Model", "Serial", "Vendor", "Hardware", "Firmware", "Software"], ...inv.map((c) => [c.index, c.parent || "", c.class, c.name, c.descr, c.model, c.serial, c.vendor, c.hw_rev, c.fw_rev, c.sw_rev])], [], "", "always"),
    );
      return;
    }
    case "Wireless": {
      const wl = sn.wireless || {}, prot = wl.protocols || {};
      const aps = (prot.aps || []).slice().sort((a, b) => String(a.name).localeCompare(String(b.name))), cls = prot.clients || [];
      const now = Math.floor(Date.now() / 1000), SEVC = { good: "ok", fair: "warn", poor: "bad" };
      const multi = new Set([...aps, ...cls].map((x) => x.vdom).filter(Boolean)).size > 0;
      const radio = (ap, band) => {
        const r = (ap.radio || []).find((x) => new RegExp(band).test(x.radio_type || "") && x.mode === "AP");
        if (!r) return h("span", { class: "muted" }, "–");
        const sev = r.health && r.health.overall ? SEVC[r.health.overall.severity] || "" : "";
        const has = (v) => v != null && v !== "";
        const tip = ["radio " + r.radio_id + " " + (r.radio_type || "") + ": " + (r.client_count || 0) + " clients", has(r.noise_floor) ? "noise " + r.noise_floor + " dBm" : "", has(r.interfering_aps) ? r.interfering_aps + " interfering APs" : "", has(r.tx_retries_percent) ? r.tx_retries_percent + "% retries" : "", r.channel_width ? "width " + r.channel_width : ""].filter(Boolean).join(", ");
        return h("span", { class: sev, title: tip },
          [has(r.oper_chan) ? "ch " + r.oper_chan : "", has(r.channel_utilization_percent) ? Math.round(r.channel_utilization_percent) + "%" : "", has(r.oper_txpower) ? r.oper_txpower + " dBm" : ""].filter(Boolean).join(" · ") || "–");
      };
      const uplink = (ap) => { const l = (ap.lldp || [])[0]; return l ? (l.system_name || l.chassis_id || "") + " " + (l.port_id || "") : ""; };
      const mbps = (bps) => (bps ? Math.round(bps / 1e6) + " Mbit/s" : "–");
      const bytes = (n) => { if (!n) return "0"; const u = ["B", "KB", "MB", "GB", "TB"]; let i = 0; while (n >= 1024 && i < u.length - 1) { n /= 1024; i++; } return n.toFixed(i ? 1 : 0) + " " + u[i]; };
      const apCols = ["Access point", "Location", "State", "Clients", "2.4 GHz (channel · busy · power)", "5 GHz", "Up", "Uplink", "Firmware"].concat(multi ? ["VDOM"] : []);
      const apRows = aps.map((a) => h("tr", {}, h("td", {}, a.name || a.wtp_id || ""), h("td", {}, a.location || ""), h("td", {}, NMS.statePill(a.connection_state || a.status)), h("td", { class: "num" }, a.clients ?? ""),
        h("td", {}, radio(a, "2G")), h("td", {}, radio(a, "5G")), h("td", { class: "num" }, a.last_reboot_time_raw ? NMS.dur(now - a.last_reboot_time_raw) : "–"),
        h("td", { class: "trunc", title: uplink(a) }, uplink(a)), h("td", {}, a.os_version || ""), ...(multi ? [h("td", {}, a.vdom || "")] : [])));
      const clCols = ["Station", "Address", "MAC", "Access point", "SSID", "Band · channel", "Signal", "SNR", "Rate", "Received", "Sent"].concat(multi ? ["VDOM"] : []);
      const clRows = cls.slice().sort((a, b) => String(a.wtp_name).localeCompare(String(b.wtp_name)) || String(a.ssid).localeCompare(String(b.ssid))).map((c) => h("tr", {},
        h("td", { title: [c.manufacturer, c.os].filter(Boolean).join(" · ") }, c.hostname || c.host || "–"), h("td", { class: "mono" }, c.ip || ""), h("td", { class: "mono" }, c.mac || ""),
        h("td", {}, c.wtp_name || c.wtp_id || ""), h("td", {}, c.ssid || ""), h("td", {}, [({ 2: "2.4 GHz", 5: "5 GHz", 6: "6 GHz" }[(/(\d)G$/.exec(c.radio_type || "") || [])[1]] || c.radio_type || ""), c.channel].filter((x) => x != null && x !== "").join(" · ")),
        h("td", { class: "num " + (c.health && c.health.signal_strength ? SEVC[c.health.signal_strength.severity] || "" : "") }, c.signal != null ? c.signal + " dBm" : ""),
        h("td", { class: "num " + (c.health && c.health.snr ? SEVC[c.health.snr.severity] || "" : "") }, c.snr ?? ""), h("td", { class: "num" }, mbps(c.data_rate_bps)),
        h("td", { class: "num" }, bytes(c.bytes_rx)), h("td", { class: "num" }, bytes(c.bytes_tx)), ...(multi ? [h("td", {}, c.vdom || "")] : [])));
      const rest = Object.keys(prot).filter((k) => k !== "aps" && k !== "clients" && k !== "self")   // self: a FortiAP's own reading.sort().map((k) => DATAVIEW.card(k, prot[k], { collapsed: false, prefix: dev })).filter(Boolean);
      const unavailable = DATAVIEW.notReported(wl.unavailable);
      clear(el).append(
        tableCard("Access points", apCols, apRows, () => [apCols, ...aps.map((a) => [a.name, a.location, a.connection_state || a.status, a.clients, a.os_version, a.vdom])], [3, 6],
          ""),
        tableCard("Wireless clients", clCols, clRows, () => [clCols, ...cls.map((c) => [c.hostname || c.host, c.ip, c.mac, c.wtp_name, c.ssid, c.radio_type, c.channel, c.signal, c.snr, c.data_rate_bps, c.bytes_rx, c.bytes_tx, c.vdom])], [6, 7, 8, 9, 10]),
        ...rest, ...(unavailable ? [unavailable] : []),
      );
      return;
    }
    case "Routing": {
      const rs = sn.routes || [], prot = (sn.routing && sn.routing.protocols) || {};
      const routeRows = rs.map((r) => h("tr", {}, h("td", { class: "mono" }, r.prefix), h("td", {}, r.protocol || ""), h("td", { class: "mono" }, r.next_hop || ""), h("td", {}, r.interface || ""), h("td", { class: "num" }, r.metric ?? ""), h("td", {}, r.vrf || "")));
      const unavailable = DATAVIEW.notReported(sn.routing && sn.routing.unavailable);
      const pr = sn.peers || null, allPeers = (pr && pr.peers) || [];
      // BFD is not a routing protocol: its sessions are not rows, they are the BFD column of the neighbor with the same address (and VRF)
      const bfdKey = (p) => (p.vrf || "") + "|" + String(p.address || "").toLowerCase();
      const bfdOf = new Map(allPeers.filter((p) => p.protocol === "bfd").map((p) => [bfdKey(p), p.up ? "up" : "down"]));
      // a session is found by its VRF and address; a device that names the VRF on one list and not on the other (a firewall's BFD table) is found by the address
      const bfdAddr = new Map(); for (const p of allPeers) if (p.protocol === "bfd" && !bfdAddr.has(String(p.address || "").toLowerCase())) bfdAddr.set(String(p.address || "").toLowerCase(), p.up ? "up" : "down");
      const bfdOfPeer = (p) => bfdOf.get(bfdKey(p)) || bfdAddr.get(String(p.address || "").toLowerCase());
      const peers = allPeers.filter((p) => p.protocol !== "bfd");
      const PROTO = { bgp: "BGP", ospf: "OSPF", ospfv3: "OSPFv3", bfd: "BFD" };
      // what the device answered in its own shape, as tables: the live state first, the configuration folded away under it.
      // A list of neighbors the table above already has (the protocol answered in the common shape) is not shown twice.
      const protoOf = (k) => { const m = /^(bgp|ospf6|ospfv3|ospf|bfd)/i.exec(k); return m ? ({ ospf6: "ospfv3" })[m[1].toLowerCase()] || m[1].toLowerCase() : ""; };
      const inPeers = (k) => pr && /neighbo|peer|session/i.test(k) && protoOf(k) && !(pr.unavailable && pr.unavailable[protoOf(k)]);
      const keys = Object.keys(prot).sort().filter((k) => !inPeers(k) && !(k === "kernel_routes" && rs.length));
      const nothing = [], live = [], conf = [], paths = [];
      for (const k of keys) {
        // the BGP paths (every route a neighbor sent) are long: folded away, below the routing table
        const isConf = /^(config|cfg)[_-]/i.test(k), isPaths = !isConf && /bgp.*path|path.*bgp/i.test(k), c = DATAVIEW.card(k, prot[k], { collapsed: isConf || isPaths, prefix: dev });
        if (!c) nothing.push(DATAVIEW.title(k));
        else (isConf ? conf : isPaths ? paths : live).push(c);
      }
      const peerState = (p) => h("span", { class: "pill " + (p.up ? "ok" : p.admin_down || p.pending ? "" : "bad") + (p.pending ? " muted" : "") }, p.admin_down && !p.up ? "off: " + p.state : p.state);
      const peerCard = tableCard("Routing neighbors", ["Protocol", "Neighbor", "AS / router ID", "Local address", "State", "BFD", "For", "Prefixes", "Interface", "VRF"],
        peers.map((p0) => { const p = overlayPeer(dev, p0, sn.peers_at); return h("tr", { oncontextmenu: p.address && p.address !== "?" ? rowMenu([...netToolMenu(p.address), ...(p.protocol === "bgp" && canPeer(devData.platform) ? ["-", ["Shutdown", () => peerAdminDialog(dev, p, true), "danger"], ["No shutdown", () => peerAdminDialog(dev, p, false)]] : [])]) : null },
          h("td", {}, PROTO[p.protocol] || p.protocol), h("td", { class: "mono" }, p.address), h("td", { class: "mono" }, p.remote_as ? "AS " + p.remote_as : p.router_id || "–"), h("td", { class: "mono" }, p.local || "–"),
          h("td", {}, peerState(p)), h("td", {}, bfdOfPeer(p) ? h("span", { class: "pill " + (bfdOfPeer(p) === "up" ? "ok" : "bad") }, bfdOfPeer(p)) : p.bfd ? h("span", { class: "pill", title: "BFD is switched on for this neighbor in the configuration; this device does not report the session itself" }, "on") : "–"), h("td", { class: "num" }, p.up && p.up_s ? NMS.dur(p.up_s) : "–"), h("td", { class: "num" }, p.prefixes == null ? "–" : p.prefixes.toLocaleString()),
          h("td", {}, p.interface || "–"), h("td", {}, p.vrf || "")); }),
        () => [["Protocol", "Neighbor", "Router ID", "Remote AS", "Local AS", "Local address", "State", "BFD", "Up", "Switched off", "Up for (s)", "Prefixes", "Interface", "VRF"], ...peers.map((p) => [p.protocol, p.address, p.router_id || "", p.remote_as || "", p.local_as || "", p.local || "", p.state, bfdOfPeer(p) || (p.bfd ? "on" : ""), p.up, !!p.admin_down, p.up_s || "", p.prefixes ?? "", p.interface || "", p.vrf || ""])], [6, 7]);
      clear(el).append(
        ...[DATAVIEW.routingCharts(peers, rs, sn.route_count || 0)].filter(Boolean),
        ...(pr ? [peerCard] : []),
        tableCard("Routing table" + (sn.route_count ? " (" + sn.route_count.toLocaleString() + (sn.route_count > rs.length ? ", first " + rs.length.toLocaleString() + " shown" : "") + ")" : ""), ["Prefix", "Protocol", "Next hop", "Interface", "Metric", "VRF"], routeRows,
          () => [["Prefix", "Protocol", "Next hop", "Interface", "Metric", "VRF"], ...rs.map((r) => [r.prefix, r.protocol, r.next_hop, r.interface, r.metric, r.vrf])], [4], "", true),
        ...live,
        ...(!live.length && !pr && !conf.length ? [card("Routing protocols", h("div", { class: "empty" }, unsupported("routing") ? "This platform's driver does not read the routing protocols." : "None reported."))] : []),
        ...paths,
        ...(conf.length ? [h("h3", { class: "dv-head" }, "Configuration"), ...conf] : []),
        ...(unavailable ? [unavailable] : []));
      return;
    }
    case "Flows":
    case "Logs": {
      const flows = TABS[kept.tab] === "Flows";
      const lf = logFilterParts(kept.logQ);
      const box = h("div", {}, h("div", { class: "empty" }, "Asking " + (flows ? "FlowDirector" : "LogDirector") + "…"));
      clear(el).append(box);
      try {
        const qs = "device=" + encodeURIComponent(dev) + "&" + NMS.rangeQuery(kept.range) + (flows ? "" : (lf.q ? "&q=" + encodeURIComponent(lf.q) : "") + (lf.severity ? "&severity=" + encodeURIComponent(lf.severity) : "") +
          (lf.host ? "&host=" + encodeURIComponent(lf.host) : "") + (lf.program ? "&program=" + encodeURIComponent(lf.program) : ""));
        const r = await api("GET", "/api/nms/" + (flows ? "flows" : "logs") + "?" + qs);
        if (!fresh()) return;
        clear(box).append(...collectorView(r.data, flows));
      } catch (e) { if (fresh()) fail(clear(box))(e); }
      // a filter that left nothing to hang the box on (a refused filter, no data) must still be changeable
      if (!flows && kept.logQ && fresh() && !el.querySelector(".nmslogfilter")) el.insertBefore(h("div", { class: "toolbar nmslogbar" }, logFilterBox()), el.firstChild);
      return;
    }
    case "Events": {
      clear(el).append(h("div", { class: "empty" }, "Loading…"));
      try {
        const r = await api("GET", "/api/nms/events?device=" + encodeURIComponent(dev) + "&" + NMS.rangeQuery(kept.range));
        if (!fresh()) return;
        const evs = r.data.events.map((e) => ({ ...e, nodeName: nodeName(e.node) }));
        clear(el).append(h("div", { class: "card" }, h("header", { class: "bar" }, h("h2", {}, tc("Events"))), h("div", { class: "body flush" }, NMS.eventsTable(evs, false))));
      } catch (e) { if (fresh()) fail(clear(el))(e); }
      return;
    }
    case "Alerts": {
      let drawn = "";
      const show = (v) => {
        const mine = (v.alerts || []).filter((a) => alertAbout(a) === dev && (kept.alertsClosed || !a.closed)).sort((x, y) => (!!x.closed - !!y.closed) || y.opened - x.opened || String(x.message).localeCompare(String(y.message), undefined, { numeric: true })).slice(0, 200);
        const sig = JSON.stringify(mine.map((a) => [a.id, a._node, a.message, a.closed, a.acked, a.silenced_until, a.recovering, a.count, a.severity]));
        if (sig === drawn) return;   // nothing new: the table is not drawn again under the reader
        drawn = sig;
        const closedBox = h("input", { type: "checkbox", checked: !!kept.alertsClosed });
        closedBox.addEventListener("change", () => { kept.alertsClosed = closedBox.checked; drawTab(); });
        const when = (t) => dateTime(t * 1000);
        const stateOf = (a) => a.closed ? ["closed", "ok"] : a.silenced_until ? ["silenced", ""] : a.acked ? ["acknowledged", "info"] : a.recovering ? ["recovering", "warn"] : ["open", a.severity === "critical" ? "bad" : "warn"];
        const rows = mine.map((a) => { const st = stateOf(a);
          return h("tr", { class: a.closed ? "paused" : "" }, h("td", {}, h("span", { class: "pill " + (a.severity === "critical" ? "bad" : a.severity === "warning" ? "warn" : "info") }, a.severity)),
            h("td", {}, a.title), h("td", { class: "wrap" }, a.message), h("td", {}, when(a.opened), h("div", { class: "small muted" }, a.closed ? "lasted " + NMS.dur(a.closed - a.opened) : "for " + NMS.dur(v.now - a.opened))),
            h("td", {}, h("span", { class: "pill " + st[1] }, st[0])), h("td", { class: "num" }, a.count > 1 ? "×" + a.count : "")); });
        clear(el).append(
          tableCard("Alerts", ["Severity", "Alert", "Message", "Opened", "State", "Seen"], rows, () => [["Severity", "Alert", "Message", "Opened", "State", "Seen"], ...mine.map((a) => [a.severity, a.title, a.message, when(a.opened), stateOf(a)[0], a.count || 1])], [5], "nmsalerts", false, h("label", { class: "nt-opt" }, closedBox, " Show closed"), kept.alertsClosed ? "No alerts for this device." : "No open alerts for this device."));
      };
      // what was last heard is shown at once; asking every node again can take seconds
      const closed = !!kept.alertsClosed, have = alertsAll.last;
      if (have) show(have); else clear(el).append(h("div", { class: "empty" }, "Loading…"));
      try {
        const v = await alertsAll({ closed });
        if (fresh()) show(v);
      } catch (e) { if (fresh() && !have) fail(clear(el))(e); }
      return;
    }
    case "Notes": {
      // free text kept on the device (device.notes in the inventory, so every node has it); what is typed and not yet saved survives a redraw
      const drafts = kept.notes || (kept.notes = {}), saved = (devData && devData.notes) || "";
      const ta = h("textarea", { class: "nmsnotes", rows: 18, spellcheck: "true", "aria-label": "Notes on " + dev, placeholder: canEdit() ? "Anything you want to keep about this device." : "", readonly: !canEdit() });
      ta.value = drafts[dev] !== undefined ? drafts[dev] : saved;
      const stat = h("span", { class: "muted" }, "");
      const dirty = () => ta.value !== ((devData && devData.notes) || "");
      let timer = null, busy = false;
      const save = async () => {
        clearTimeout(timer);
        if (busy || !dirty()) return;
        const v = ta.value;
        busy = true; stat.textContent = "Saving…";
        try {
          await invChange(dev, { notes: v });
          if (devData) devData.notes = v;
          if (drafts[dev] === v) delete drafts[dev];
          stat.textContent = ta.value === v ? "Saved" : "";
        } catch (e) { stat.textContent = e.message; busy = false; return; }
        busy = false;
        if (dirty()) timer = setTimeout(save, 300);   // typed while it was saving
      };
      // saved a moment after the last key, and on leaving the box or the tab: no Save button
      ta.addEventListener("input", () => { drafts[dev] = ta.value; stat.textContent = ""; clearTimeout(timer); timer = setTimeout(save, 800); });
      ta.addEventListener("blur", save);
      if (dirty() && canEdit()) timer = setTimeout(save, 800);   // a draft kept through a redraw
      clear(el).append(h("div", { class: "card" }, h("header", { class: "bar" }, h("h2", {}, tc("Notes")), canEdit() ? h("span", { class: "nmsnotesbar" }, stat) : null), h("div", { class: "body" }, ta)));
      return;
    }
    case "Configs": {
      clear(el).append(h("div", { class: "empty" }, "Asking ConfigDirector…"));
      try {
        const r = await api("GET", "/api/nms/configs?device=" + encodeURIComponent(dev));
        if (!fresh()) return;
        clear(el).append(...configsView(r.data, fresh));
        if (!((r.data.parts || []).some((x) => x.error))) el.dataset.cfg = dev;   // a refresh leaves it as it is (drawDevice)
      } catch (e) { if (fresh()) fail(clear(el))(e); }
      return;
    }
    }
  }
  // ── Configs: the backed-up configurations of this device that ConfigDirector (cfgdir) holds (internal/nms/configs.go) ──
  // The last five.  Click one to read it, again to close it; Ctrl or Shift click several and right-click ▸ Diff to see what changed between them (oldest to newest).
  const cfgSel = {};   // per collector: the ids selected
  const cfgAnchor = {};
  const CFG_SHOWN = 5;
  function configsView(rep, fresh) {
    const card = (...kids) => h("div", { class: "card" }, h("header", { class: "bar" }, h("h2", {}, tc("Configs"))), ...kids);
    if (rep.none) return [card(h("div", { class: "body" }, h("div", { class: "empty" }, rep.none)))];
    return rep.parts.map((p) => {
      if (p.error) return card(h("div", { class: "body" }, h("div", { class: "msg bad" }, p.collector + ": " + p.error)));
      const all = ((p.data && p.data.versions) || []).slice().reverse();   // newest first
      const vs = all.slice(0, CFG_SHOWN);
      const stt = (p.data && p.data.status) || {};
      if (!vs.length) return card(h("div", { class: "body" }, h("div", { class: "empty" }, "No configuration of " + dev + " is stored in " + p.collector + " yet" + (stt.err ? ": " + stt.err : ". Tag the device backup here and let cfgdir run a backup."))));
      const ids = vs.map((v) => v.id);
      cfgSel[p.collector] = (cfgSel[p.collector] || []).filter((id) => ids.includes(id));
      const out = h("div", {}), rows = h("tbody", {});
      const q = (o) => Object.entries(o).map(([k, v]) => k + "=" + encodeURIComponent(v)).join("&");
      const at = (t) => dateTime(t * 1000);
      const sel = () => cfgSel[p.collector];
      const byId = (id) => vs.find((v) => v.id === id);
      let shown = 0;   // what the box below belongs to, so an answer that arrives late is dropped
      const trs = vs.map((v, i) => h("tr", { class: "click nosel", onclick: (e) => click(e, v), oncontextmenu: (e) => menu(e, v) },
        h("td", {}, at(v.at), i === 0 ? h("span", { class: "pill tiny" }, "current") : null), h("td", { class: "mono" }, v.hash)));
      rows.append(...trs);
      const paintRows = () => trs.forEach((tr, i) => { const on = sel().includes(vs[i].id); tr.classList.toggle("sel", on); tr.setAttribute("aria-selected", String(on)); });
      const click = (e, v) => {
        let s2;
        if (e.shiftKey && cfgAnchor[p.collector]) {
          const x = ids.indexOf(cfgAnchor[p.collector]), y = ids.indexOf(v.id);
          s2 = ids.slice(Math.min(x, y), Math.max(x, y) + 1);
        } else if (e.ctrlKey || e.metaKey) {
          s2 = sel().includes(v.id) ? sel().filter((id) => id !== v.id) : [...sel(), v.id];
          cfgAnchor[p.collector] = v.id;
        } else { s2 = sel().length === 1 && sel()[0] === v.id ? [] : [v.id]; cfgAnchor[p.collector] = v.id; }   // a second click closes it
        cfgSel[p.collector] = s2;
        paintRows(); update();
      };
      const menu = (e, v) => {
        if (!sel().includes(v.id)) { cfgSel[p.collector] = [v.id]; cfgAnchor[p.collector] = v.id; paintRows(); update(); }
        const list = sel();
        const gui = /^https:\/\/[^/?#\s]+$/.test(p.gui || "") ? [["ConfigDirector", () => window.open(p.gui + "/#backups/" + encodeURIComponent(p.backup), "_blank", "noopener")]] : [];
        // Backup: the ConfigDirector that holds the device pulls its configuration now.  The version is not always in the list at once (the
        // node that answers the list may not have it yet: the versions spread between the nodes), so the list is asked again, a few times,
        // until its newest version is another than the one shown, and drawn again then.
        const name = dev, was = all.length ? all[0].id : "";
        const backup = [["Backup", async () => {
          const msg = await NMS.backupNow(name);
          if (!msg) return;
          const here = () => dev === name && TABS[kept.tab] === "Configs";
          for (const wait of /new version/.test(msg) ? [0, 2000, 3000, 5000, 8000] : [0]) {
            if (wait) await new Promise((r) => setTimeout(r, wait));
            if (!here()) return;
            try {
              const rep = (await api("GET", "/api/nms/configs?device=" + encodeURIComponent(name))).data;
              const part = (rep.parts || []).find((x) => x.collector === p.collector), vers = (part && part.data && part.data.versions) || [];
              if (vers.length && vers[vers.length - 1].id !== was) break;
            } catch (e) { /* asked again, or drawn as it is below */ }
          }
          if (here()) drawTab();
        }]];
        rowMenu([...(list.length > 1 ? [["Diff", () => showDiff()]] : [["View", () => showText(byId(list[0]), 0)]]), ...backup, ...gui])(e);
      };
      const update = () => {
        shown++;
        const s2 = sel();
        if (s2.length === 1) showText(byId(s2[0]), 0); else clear(out).append(...(s2.length ? [h("div", { class: "empty" }, "Right-click ▸ Diff to compare the " + s2.length + " selected.")] : []));
      };
      const showDiff = async () => {
        const my = ++shown, s2 = sel().slice().sort();   // ids begin with the time: oldest first
        clear(out).append(h("div", { class: "empty" }, "Comparing…"));
        const parts = [];
        try {
          for (let i = 1; i < s2.length; i++) {
            const d = (await api("GET", "/api/nms/configs/diff?" + q({ collector: p.collector, backup: p.backup, from: s2[i - 1], to: s2[i], noise: 1, context: 3 }))).data;
            if (!fresh() || my !== shown) return;
            const df = d.diff || {}, trs = [];
            (df.hunks || []).forEach((hk, k) => {
              if (k) trs.push(h("tr", { class: "dl skip" }, h("td", { colspan: 4 }, "⋯")));
              for (const l of hk.lines) trs.push(h("tr", { class: "dl " + (l.t === "+" ? "add" : l.t === "-" ? "del" : "") }, h("td", { class: "ln" }, l.a || ""), h("td", { class: "ln" }, l.b || ""), h("td", { class: "op" }, l.t === " " ? "" : l.t), h("td", {}, l.s)));
            });
            parts.push(h("div", { class: "body" }, h("p", {}, at(byId(s2[i - 1]).at) + "  →  " + at(byId(s2[i]).at) + "  ",
              df.same ? h("span", { class: "pill tiny" }, "no change") : h("span", {}, h("span", { class: "pill tiny ok" }, "+" + df.added), " ", h("span", { class: "pill tiny bad" }, "−" + df.removed)),
              df.coarse ? h("span", { class: "pill tiny warn" }, "rewritten") : null, d.truncated ? h("span", { class: "pill tiny warn" }, "cut: very long") : null),
              trs.length ? h("div", { class: "scroll" }, h("table", { class: "diff" }, h("tbody", {}, trs))) : null));
          }
          clear(out).append(...parts);
          out.scrollIntoView({ block: "nearest" });
        } catch (e) { if (fresh() && my === shown) fail(clear(out))(e); }
      };
      const showText = async (v, off) => {
        const my = off ? shown : ++shown;
        if (!off) clear(out).append(h("div", { class: "body" }, h("div", { class: "empty" }, "Loading…")));
        try {
          const d = (await api("GET", "/api/nms/configs/text?" + q({ collector: p.collector, backup: p.backup, version: v.id, offset: off }))).data;
          if (!fresh() || my !== shown) return;
          let pre = off ? out.querySelector("pre") : null;
          if (pre) { pre.textContent += d.text; const m = out.querySelector("button.more"); if (m) m.remove(); }
          else { pre = h("pre", { class: "mono wrapall" }, d.text); clear(out).append(h("div", { class: "body" }, h("h3", {}, dev + " · " + at(v.at)), pre)); }
          if (d.more) pre.parentNode.append(h("button", { type: "button", class: "btn small more", onclick: () => showText(v, d.next_offset) }, "Load more"));
        } catch (e) { if (fresh() && my === shown) fail(clear(out))(e); }
      };
      paintRows(); update();
      return card(h("div", { class: "body flush" }, h("div", { class: "scroll" }, h("table", {}, h("thead", {}, h("tr", {}, ["First seen", "Hash"].map((c) => h("th", {}, c)))), rows))),
        h("div", { class: "body" }, h("span", { class: "muted" }, p.collector + " · the last " + vs.length + (all.length > vs.length ? " of " + all.length : "") + " · click to open or close, Ctrl or Shift click several and right-click ▸ Diff")), out);
    });
  }
  function draw() { if (dev) drawDevice(); else if (list) drawList(); }
  async function load() {
    busy++;
    const my = ++seq;
    try {
      if (dev) {
        const r = await api("GET", "/api/nms/device?name=" + encodeURIComponent(dev));
        if (my !== seq) return;
        devData = r.data; nodes = r.data.nodes || nodes; pollS = r.data.poll_s || pollS;
        clear(bad);
        await drawDevice(shownDev === dev && tabEls && body.contains(tabEls));
      } else {
        const [r, al] = await Promise.all([devicesList(), alertsAll().catch(() => null)]);
        if (my !== seq) return;
        if (al) {   // the open alerts of every node, by the device they are about (the subject starts with its name)
          alerting = {};
          for (const a of al.alerts) if (!a.closed && !a.silenced_until) { const n = alertAbout(a); (alerting[n] = alerting[n] || []).push(a); }
        }
        list = r.data; listAt = Date.now(); nodes = r.data.nodes || {}; pollS = r.data.poll_s || pollS;
        loadGws();
        clear(bad);
        const sc = document.querySelector(".content"), keepTop = sc ? sc.scrollTop : 0, keepWin = window.scrollY;
        if (document.activeElement && document.activeElement.classList.contains("policy-filter")) {
          const pos = document.activeElement.selectionStart; drawList(); const f = body.querySelector(".policy-filter"); if (f) { f.focus(); f.setSelectionRange(pos, pos); }
        } else drawList();
        if (sc) sc.scrollTop = keepTop;
        window.scrollTo(0, keepWin);
      }
      lastAt = Date.now();
    } catch (e) { if (my === seq) fail(bad)(e); } finally { busy--; }
  }
  return {
    mount(m) {
      main = m; bad = h("div", { "aria-live": "polite" }); body = h("div", {});
      main.append(bad, body);
      if (dev) drawDevice();
      else if (list && Date.now() - listAt < 600000) drawList();   // what was there a moment ago, at once; load() below brings it up to date
      else body.append(h("div", { class: "empty" }, "Loading…"));   // the list waits for every node: not a blank page meanwhile
      load();
    },
    async poll() { if (!busy && !pan && !kept.gwEdit && !(body && document.activeElement && body.contains(document.activeElement) && document.activeElement.matches("input.policy-filter")) && !(body && body.querySelector(".rangepick[data-editing]")) && Date.now() - lastAt >= (dev ? 30000 : REFRESH_MS)) await load(); },
    open(name) { selectTab("devices"); open(name); },
    // openAt: a device on one of its tabs (the global search: "Routing", "Interfaces", …; "" keeps the tab it was on)
    openAt(name, tab, ifName) { selectTab("devices"); open(name, TABS.includes(tab) ? tab : TABS[kept.tab], ifName); },
    // all: Devices on the list of all devices (not the device last opened)
    // (the device is dropped first, so the list is drawn straight away and never the device for a moment)
    all(q) { dev = null; devData = null; if (q != null) { kept.q = q; kept.page = 0; } selectTab("devices"); },
    logPart, logFilterParts,   // Monitor ▸ Logs draws the same charts and table
  };
})();

// ── Events, Monitor  (API: GET /api/nms/events) ─────
// What the polls found changing, on every device: interfaces up and down, neighbors that came or went, power supplies and fans,
// probes that failed, parts swapped, devices that stopped answering.
VIEWS.events = (() => {
  let bad, body, tiles, count, rows, lastAt = 0, seq = 0, busy = 0, evs = [], vis = [];
  const kept = { range: "1d", q: "", sev: "" };
  function render() {
    const flt = parseFilter(kept.q);
    vis = evs.filter((e) => (!kept.sev || (kept.sev === "problems" ? e.severity === "bad" || e.severity === "warn" : true)) && (flt.empty || flt.match((w) => hasWord([e.device, e.kind, e.text, e.nodeName].join(" ").toLowerCase(), w))));
    // the top: how many, how many of them problems and warnings, on how many devices, each with its events over the range
    const span = NMS.rangeSpan(kept.range), SECS = span.to - span.from, NB = 24, now = span.to;
    const per = (f) => { const a = new Array(NB).fill(0); for (const e of vis) if (f(e)) a[Math.max(0, Math.min(NB - 1, Math.floor(((e.t - (now - SECS)) / SECS) * NB)))]++; return a; };
    const nBad = vis.filter((e) => e.severity === "bad").length, nWarn = vis.filter((e) => e.severity === "warn").length;
    const byDev = {}; for (const e of vis) byDev[e.device] = (byDev[e.device] || 0) + 1;
    const busiest = Object.entries(byDev).sort((a, b) => b[1] - a[1])[0];
    clear(tiles).append(KIT.tiles([
      { tone: "t1", icon: "list", label: "Events", value: vis.length.toLocaleString(), sub: "in this range", extra: KIT.spark(per(() => true), "t1") },
      { tone: nBad ? "bad" : "ok", icon: nBad ? "bad" : "ok", label: "Problems", value: nBad.toLocaleString(), sub: nBad ? "things that went wrong" : "none", extra: KIT.spark(per((e) => e.severity === "bad"), "bad") },
      { tone: nWarn ? "warn" : "ok", icon: nWarn ? "warn" : "ok", label: "Warnings", value: nWarn.toLocaleString(), sub: nWarn ? "worth a look" : "none", extra: KIT.spark(per((e) => e.severity === "warn"), "warn") },
      { tone: "t7", icon: "dev", label: "Devices", value: Object.keys(byDev).length, sub: busiest ? "most: " + busiest[0] + " (" + busiest[1] + ")" : "none changed" }]));
    count.textContent = vis.length + (vis.length === evs.length ? "" : " of " + evs.length);
    clear(rows).append(NMS.eventsTable(vis, true, (d) => VIEWS.devices.open(d)));
  }
  // the range, the filter and the other choices sit in the bar of the table, as the filter of Device logs does; the bar stays when the
  // rows are drawn again, so typing goes on
  function frame() {
    const filterEl = h("input", { type: "text", class: "policy-filter nmslogfilter", placeholder: "Filter events", "aria-label": "Filter events", autocomplete: "off", spellcheck: "false", value: kept.q, oninput: () => { kept.q = filterEl.value; render(); } });
    tiles = h("div", {}); count = h("span", { class: "muted evcount" }); rows = h("div", { class: "body flush" }, h("div", { class: "empty" }, "Loading…"));
    const sev = h("select", { "aria-label": "Which events", onchange: (e) => { kept.sev = e.target.value; render(); } }, h("option", { value: "" }, "All events"), h("option", { value: "problems" }, "Problems only"));
    sev.value = kept.sev;
    return h("div", {}, tiles, h("div", { class: "card" }, h("header", { class: "bar evbar" }, h("h2", {}, tc("Events")), NMS.rangeBar(kept.range, (x) => { kept.range = x; load(); }), filterEl, h("span", { class: "grow" }), sev, NMS.localBox(render), count,
      csvButton("Events", () => [["When (UTC)", "Device", "Kind", "Severity", "What", "From", "To", "Polling Node"], ...vis.map((e) => [csvIso(e.t), e.device, e.kind, e.severity, e.text, e.from || "", e.to || "", e.nodeName || e.node || ""])])), rows));
  }
  async function load() {
    busy++;
    const my = ++seq;
    try {
      const [r, d] = await Promise.all([api("GET", "/api/nms/events?" + NMS.rangeQuery(kept.range) + "&max=5000"), devicesList().catch(() => null)]);
      if (my !== seq) return;
      const nodes = (d && d.data.nodes) || {};
      evs = r.data.events.map((e) => ({ ...e, nodeName: nodes[e.node] || e.node }));
      clear(bad);
      render();
      lastAt = Date.now();
    } catch (e) { if (my === seq) fail(bad)(e); } finally { busy--; }
  }
  return {
    mount(main) {
      bad = h("div", { "aria-live": "polite" }); body = frame();
      main.append(bad, body);
      load();
    },
    async poll() { if (!busy && Date.now() - lastAt >= 15000) await load(); },
  };
})();

// ── Monitor ▸ Subnets  (API: GET /api/nms/fleet?what=subnets) ─────
// Every subnet an interface of any device is in: one row each, with the devices and interfaces in it.  The filter and the pages are
// the table's own (the same words as everywhere: and, or, not).
VIEWS.subnets = (() => {
  let bad, body, seq = 0, lastAt = 0, busy = 0, rows = [], nDevs = 0;
  const kept = { pg: {} };
  // does a subnet hold an address, or overlap a prefix: both as text, IPv4 or IPv6
  const SUBNET = (() => {
    const big = (a) => {
      if (a.includes(":")) {
        const [l, r = ""] = a.split("::"), L = l ? l.split(":") : [], R = r ? r.split(":") : [], g = a.includes("::") ? L.concat(new Array(Math.max(0, 8 - L.length - R.length)).fill("0"), R) : L;
        if (g.length !== 8 || g.some((x) => !/^[0-9a-f]{1,4}$/i.test(x))) return null;
        return g.reduce((n, x) => (n << 16n) | BigInt(parseInt(x, 16)), 0n);
      }
      const o = a.split(".");
      if (o.length !== 4 || o.some((x) => !/^\d{1,3}$/.test(x) || +x > 255)) return null;
      return o.reduce((n, x) => (n << 8n) | BigInt(+x), 0n);
    };
    const range = (t) => {
      const [a, l] = t.split("/"), n = big(a), w = a.includes(":") ? 128 : 32, bits = l === undefined ? w : +l;
      if (n === null || !(bits >= 0 && bits <= w)) return null;
      const host = (1n << BigInt(w - bits)) - 1n, lo = n & ~host;
      return { w, lo, hi: lo | host };
    };
    return { valid: (q) => !!range(q), holds(prefix, q) {
      const p = range(prefix), x = range(q);
      return !!p && !!x && p.w === x.w && p.lo <= x.hi && x.lo <= p.hi;
    } };
  })();
  const num = (a, b) => (a < b ? -1 : a > b ? 1 : 0);
  // an address as a number to sort by: IPv4 before IPv6, then by address, then by length
  const key = (p) => {
    const [a, l] = p.split("/");
    const parts = a.includes(":") ? a.split("::").map((x) => x.split(":").filter(Boolean)) : [a.split(".")];
    let k;
    if (a.includes(":")) { const L = parts[0], R = parts[1] || [], g = L.concat(new Array(Math.max(0, 8 - L.length - R.length)).fill("0"), R); k = "6" + g.map((x) => x.padStart(4, "0")).join(""); }
    else k = "4" + parts[0].map((x) => x.padStart(3, "0")).join("");
    return k + String(l).padStart(3, "0");
  };
  function group(list) {
    const by = new Map();
    for (const r of list) {
      let g = by.get(r.prefix);
      if (!g) by.set(r.prefix, g = { prefix: r.prefix, family: r.family, bits: r.bits, at: [], gws: new Set() });
      for (const w of r.gateways || []) g.gws.add(w);
      g.at.push(r);
    }
    return [...by.values()].map((g) => ({ ...g, devices: new Set(g.at.map((x) => x.device)).size, k: key(g.prefix) })).sort((a, b) => num(a.k, b.k));
  }
  // the devices, interfaces and addresses in one subnet: a table of its own, with its filter and pages
  function members(g) {
    const kept2 = {};
    const nat = (a, b) => String(a).localeCompare(String(b), undefined, { numeric: true });
    const list = g.at.slice().sort((a, b) => nat(a.device, b.device) || nat(a.interface, b.interface));
    const d = dialog("Subnet " + g.prefix, (close) => {
      const pg = DATAVIEW.pager(() => paint(), 25, kept2);
      const trs = list.map((x) => {
        const tr = h("tr", {}, h("td", {}, h("a", { href: "#", onclick: (ev) => { ev.preventDefault(); close(); VIEWS.devices.openAt(x.device, "Interfaces", x.interface); } }, x.device)),
          h("td", {}, x.interface), h("td", { class: "mono" }, x.address), h("td", {}, (x.gateways || []).join(", ") || h("span", { class: "muted" }, "none")));
        tr.dataset.text = [x.device, x.interface, x.address, (x.gateways || []).join(" ")].join(" ");
        return tr;
      });
      const tbody = h("tbody", {});
      function paint() { clear(tbody).append(...pg.slice(trs, (tr) => tr.dataset.text)); }
      paint();
      const csv = (csvButton("Subnet " + g.prefix, () => [["Subnet", "Device", "Interface", "Address", "Gateways"], ...list.map((x) => [g.prefix, x.device, x.interface, x.address, (x.gateways || []).join(" ")])]));
      return [h("div", {}, pg.el),
        h("div", { class: "scroll" }, h("table", { class: "subnets" }, h("thead", {}, h("tr", {}, ["Device", "Interface", "Address", "Gateways"].map((c) => h("th", {}, c)))), tbody)),
        h("div", { class: "toolbar" }, csv, h("button", { class: "btn", type: "button", onclick: close }, "Close"))];
    });
    d.classList.add("nettool-wide");
  }
  function render() {
    const all = group(rows), vis = all;
    const v4 = all.filter((g) => g.family === "IPv4").length, v6 = all.length - v4;
    const trs = vis.map((g) => {
      const tr = h("tr", { class: "go", tabindex: "0", role: "link", title: "Show the devices in " + g.prefix, onclick: () => members(g),
        onkeydown: (e) => { if (e.key === "Enter" || e.key === " ") { e.preventDefault(); members(g); } } },
        h("td", { class: "mono" }, g.prefix),
        h("td", {}, g.devices),
        h("td", { title: [...g.gws].sort(num).join(", ") }, [...g.gws].sort(num).join(", ") || h("span", { class: "muted" }, "none")));
      tr.dataset.text = g.prefix + " " + [...g.gws].join(" ") + " " + g.at.map((x) => x.device + " " + x.interface).join(" ");
      return tr;
    });
    const pg = DATAVIEW.pager(() => paint(), 50, kept.pg);
    const tbody = h("tbody", {});
    // an address (or a prefix) in the filter box finds the subnets that hold it (the longest first), whatever else the rows say
    const isAddr = (q) => /^[0-9a-f:.]+(\/\d{1,3})?$/i.test(q) && SUBNET.valid(q);   // only a whole address or prefix; a start such as 10.129 is plain text
    function paint() {
      const q = (kept.pg.q || "").trim();
      if (isAddr(q)) {
        const hit = new Set(vis.filter((g) => SUBNET.holds(g.prefix, q)));
        const order = vis.map((g, i) => [g, trs[i]]).filter(([g]) => hit.has(g)).sort((a, b) => b[0].bits - a[0].bits).map(([, tr]) => tr);
        clear(tbody).append(...pg.slice(order, () => q));
      } else clear(tbody).append(...pg.slice(trs, (tr) => tr.dataset.text));
    }
    paint();
    clear(body).append(KIT.tiles([
      { tone: "t1", icon: "list", label: "Subnets", value: all.length.toLocaleString(), sub: "in use" },
      { tone: "t5", icon: "dev", label: "IPv4", value: v4.toLocaleString(), sub: "subnets" },
      { tone: "t6", icon: "dev", label: "IPv6", value: v6.toLocaleString(), sub: "subnets" },
      { tone: "t7", icon: "dev", label: "Devices", value: nDevs.toLocaleString(), sub: "looked at" }]),
    h("div", { class: "card" }, h("header", { class: "bar" }, h("h2", {}, tc("Subnets")), h("span", { class: "grow" }), pg.el,
      csvButton("Subnets", () => [["Subnet", "Devices", "Gateways", "Device", "Interface", "Address"], ...vis.flatMap((g) => g.at.map((x) => [g.prefix, g.devices, [...g.gws].join(" "), x.device, x.interface, x.address]))])),
    all.length ? h("div", { class: "body flush" }, h("div", { class: "scroll" }, h("table", { class: "subnets" }, h("thead", {}, h("tr", {}, ["Subnet", "Devices", "Gateways"].map((c) => h("th", {}, c)))), tbody)))
      : h("div", { class: "body" }, h("div", { class: "empty" }, "No device has told an address yet."))));
  }
  async function load() {
    busy++;
    const my = ++seq;
    try {
      const r = (await api("GET", "/api/nms/fleet?what=subnets&max=5000")).data;
      if (my !== seq) return;
      rows = r.rows || [];
      nDevs = r.devices || 0;
      if (r.truncated) toLog("Subnets: more than " + rows.length + " addresses, the list is cut", true);
      clear(bad);
      render();
      lastAt = Date.now();
    } catch (e) { if (my === seq) fail(bad)(e); } finally { busy--; }
  }
  return {
    mount(main) {
      bad = h("div", { "aria-live": "polite" }); body = h("div", {});
      main.append(bad, body);
      if (rows.length) render();
      load();
    },
    async poll() { if (!busy && Date.now() - lastAt >= 60000) await load(); },
  };
})();

// ── Monitor ▸ Logs  (API: GET /api/nms/logs, no device) ─────
// What the LogDirector clusters of the inventory received from every device: the counts over the range and the newest messages,
// each naming its device where the sender is one.  The same filter words as a device's Logs tab.
VIEWS.logs = (() => {
  let bad, body, bar, seq = 0;
  const kept = { range: "1h", q: "" };
  async function load(soft) {   // soft: what is there stays until the answer is
    const my = ++seq;
    const lf = VIEWS.devices.logFilterParts(kept.q);
    if (soft !== true) clear(body).append(bare("Asking LogDirector…"));
    try {
      const qs = NMS.rangeQuery(kept.range) + (lf.q ? "&q=" + encodeURIComponent(lf.q) : "") + (lf.severity ? "&severity=" + encodeURIComponent(lf.severity) : "") +
        (lf.host ? "&host=" + encodeURIComponent(lf.host) : "") + (lf.program ? "&program=" + encodeURIComponent(lf.program) : "");
      const r = (await api("GET", "/api/nms/logs?" + qs)).data;
      if (my !== seq) return;
      clear(bad);
      const out = [];
      if (r.none) out.push(bare(r.none));
      for (const p of r.parts || []) {
        if (p.error) toLog(p.error, !!p.data);
        if (p.data) out.push(...VIEWS.devices.logPart(p, out.length ? [filterBox()] : [bar, filterBox()], NMS.customRange(kept.range)));
      }
      if (!out.length) out.push(bare("LogDirector did not answer."));
      clear(body).append(...out);
    } catch (e) { if (my === seq) { clear(body).append(bare("Nothing to show.")); fail(bad)(e); } }
  }
  // the bar of the Messages without any: the range and the filter can be changed whatever the answer was
  const bare = (text) => h("div", { class: "card" }, h("header", { class: "bar evbar" }, h("h2", {}, tc("Messages")), bar, filterBox(), h("span", { class: "grow" })), h("div", { class: "body" }, h("div", { class: "empty" }, text)));
  const filterBox = () => {
    const qIn = h("input", { type: "text", class: "policy-filter nmslogfilter", placeholder: "failed password and not root   host=sw* program=sshd severity=err", "aria-label": "Filter messages", value: kept.q,
      spellcheck: "false", autocomplete: "off", onkeydown: (e) => { if (e.key === "Enter") { kept.q = qIn.value.trim(); load(); } } });
    return qIn;
  };
  return {
    mount(main) {
      bad = h("div", { "aria-live": "polite" }); body = h("div", {});
      bar = NMS.rangeBar(kept.range, (r) => { kept.range = r; load(); });
      // how long a LogDirector keeps its messages is not known here: past them the chart is empty
      chartPan(body, { span: () => NMS.rangeSpan(kept.range), first: () => 0, show: (secs) => bar.showRange(secs ? NMS.moveRange(kept.range, secs) : kept.range),
        go: (secs) => { kept.range = NMS.moveRange(kept.range, secs); bar.showRange(kept.range); load(true); } });
      main.append(bad, body);
      load();
    },
    async poll() {},
  };
})();

// ── Monitor ▸ Billing  (API: GET /api/nms/billing) ─────
// The bills for a period: what each interface group carried, its 95th percentile (or the data moved) and what is owed.  A row opens the bill:
// a chart of its five-minute slots with the billable rate drawn across, and what each interface carried.
VIEWS.billing = (() => {
  let bad, body, lastAt = 0, seq = 0, busy = 0, list = null, detail = null;
  const kept = { ago: 0, bill: "" };
  const money = (b, v) => (b.currency ? b.currency + " " : "") + Number(v || 0).toLocaleString(undefined, { minimumFractionDigits: 2, maximumFractionDigits: 2 });
  const day = (t) => new Date(t * 1000).toISOString().slice(0, 10);   // CSV and file names
  const dayText = (t) => dateYmd(t * 1000, true);
  const span = (b) => dayText(b.from) + " → " + dayText(b.to - 1) + (b.open ? " (so far)" : "");
  const mbps = (v) => NMS.bits(v);
  const gb = (v) => (v / 1e9).toLocaleString(undefined, { maximumFractionDigits: 2 }) + " GB";
  const kindWord = (b) => (b.kind === "transfer" ? "Data moved" : "95th percentile");
  const methodWord = (b) => ({ max: "the greater of in and out", sum: "in plus out", in: "in only", out: "out only" })[b.method] || b.method;
  const covPill = (b) => h("span", { class: "pill " + (b.coverage >= 99 ? "ok" : b.coverage >= 90 ? "warn" : "bad"), title: b.slots.toLocaleString() + " of " + b.expected.toLocaleString() + " five-minute slots" }, b.expected ? b.coverage.toFixed(1) + "%" : "–");
  const billed = (b) => (b.kind === "transfer" ? gb(b.total_bytes) : mbps(b.billable_bps));
  const included = (b) => (b.kind === "transfer" ? (b.quota_gb ? b.quota_gb.toLocaleString() + " GB" : "–") : b.commit_mbps ? b.commit_mbps.toLocaleString() + " Mb/s" : "–");
  const csvRows = (bs) => () => [["Bill", "Customer", "Period start (UTC)", "Period end (UTC)", "Charged by", "Counts", "Coverage (%)", "In 95th (bit/s)", "Out 95th (bit/s)", "Billable (bit/s)", "Peak (bit/s)", "Data in (bytes)", "Data out (bytes)", "Included", "Over", "Fee", "Currency", "Charge"],
    ...bs.map((b) => [b.name, b.customer || "", day(b.from), day(b.to - 1), kindWord(b), methodWord(b), b.coverage.toFixed(1), Math.round(b.in95_bps), Math.round(b.out95_bps), Math.round(b.billable_bps), Math.round(b.peak_bps), Math.round(b.in_bytes), Math.round(b.out_bytes), included(b), b.over.toFixed(3), b.fee || 0, b.currency || "", b.charge])];

  function drawDetail(b) {
    const members = h("div", { class: "card" }, h("header", { class: "bar" }, h("h2", {}, tc("What each interface carried")), h("span", { class: "grow" }),
      csvButton(b.name + " interfaces", () => [["Device", "Interface", "Slots", "Average in (bit/s)", "Average out (bit/s)", "In 95th (bit/s)", "Out 95th (bit/s)", "Data in (bytes)", "Data out (bytes)"],
        ...b.members.map((m) => [m.device, m.interface, m.slots, Math.round(m.avg_in_bps), Math.round(m.avg_out_bps), Math.round(m.in95_bps), Math.round(m.out95_bps), Math.round(m.in_bytes), Math.round(m.out_bytes)])])),
      h("div", { class: "body flush" }, h("div", { class: "scroll" }, h("table", {}, h("thead", {}, h("tr", {}, ["Device", "Interface", "Slots", "Average in", "Average out", "95th in", "95th out", "Data in", "Data out"].map((c, i) => h("th", { class: i >= 2 ? "num" : "" }, c)))),
        h("tbody", {}, b.members.map((m) => h("tr", {}, h("td", {}, h("a", { href: "#", onclick: (e) => { e.preventDefault(); VIEWS.devices.openAt(m.device, "Interfaces"); } }, m.device)), h("td", { class: "mono" }, m.interface), h("td", { class: "num" }, m.slots.toLocaleString()),
          h("td", { class: "num" }, mbps(m.avg_in_bps)), h("td", { class: "num" }, mbps(m.avg_out_bps)), h("td", { class: "num" }, mbps(m.in95_bps)), h("td", { class: "num" }, mbps(m.out95_bps)), h("td", { class: "num" }, gb(m.in_bytes)), h("td", { class: "num" }, gb(m.out_bytes)))))))));
    const pts = b.chart || [], step = b.chart_step || 300;
    let chart;
    if (pts.length < 2) chart = h("div", { class: "card" }, h("div", { class: "body" }, h("div", { class: "empty" }, b.slots ? "Too few slots to draw." : "No traffic has been recorded for this bill in this period yet. The nodes add a slot every five minutes, from the samples of the interfaces.")));
    else {
      const start = pts[0][0] - (pts[0][0] % step), n = Math.round((pts[pts.length - 1][0] - start) / step) + 1;
      const a = new Array(n).fill(-1), o = new Array(n).fill(-1), line = new Array(n).fill(b.kind === "transfer" ? -1 : b.billable_bps);
      for (const p of pts) { const i = Math.min(n - 1, Math.round((p[0] - start) / step)); a[i] = p[1]; o[i] = p[2]; }
      const d = { n, start, step, from: start, to: start + (n - 1) * step };
      chart = QCHARTS.lineChart("Traffic", d,
        [{ label: "In", cls: "t5", values: a, text: (i) => NMS.bits(a[i]) }, { label: "Out", cls: "t6", values: o, text: (i) => NMS.bits(o[i]) },
          ...(b.kind === "transfer" ? [] : [{ label: "Billed (95th)", cls: "t1", values: line, text: () => NMS.bits(b.billable_bps) }])], { unit: "bits/s", floor: 1000, axis: (v) => NMS.bits(v) });
    }
    return [h("h3", { class: "nmssel" }, b.name, h("span", { class: "muted" }, "  " + span(b))), chart,
      ...(step > 300 ? [h("p", { class: "hint" }, "Each point is the highest of " + (step / 300) + " five-minute slots (" + NMS.dur(step) + "), so the peaks show; the billed figure is worked out from every slot.")] : []), members];
  }

  function render() {
    const bs = (list && list.bills) || [];
    const tbody = h("tbody", {}, bs.map((b) => h("tr", { class: "click" + (kept.bill === b.id ? " sel" : ""), onclick: () => { kept.bill = kept.bill === b.id ? "" : b.id; detail = null; render(); if (kept.bill) loadDetail(); } },
      h("td", {}, h("strong", {}, b.name), h("div", { class: "muted small" }, [kindWord(b), b.customer].filter(Boolean).join(" · "))), h("td", {}, covPill(b)),
      h("td", { class: "num" }, b.kind === "transfer" ? gb(b.in_bytes) : mbps(b.in95_bps)), h("td", { class: "num" }, b.kind === "transfer" ? gb(b.out_bytes) : mbps(b.out95_bps)),
      h("td", { class: "num" }, h("strong", {}, billed(b))), h("td", { class: "num" }, included(b)), h("td", { class: "num" + (b.over > 0 ? " warn" : "") }, b.over > 0 ? b.over.toLocaleString(undefined, { maximumFractionDigits: 2 }) + (b.kind === "transfer" ? " GB" : " Mb/s") : "–"),
      h("td", { class: "num" }, h("strong", {}, money(b, b.charge))))));
    const total = bs.reduce((m, b) => { m[b.currency || ""] = (m[b.currency || ""] || 0) + b.charge; return m; }, {});
    const first = bs[0];
    const agoSel = h("select", { "aria-label": "Billing period", onchange: (e) => { kept.ago = Number(e.target.value); kept.bill = ""; detail = null; load(); } },
      Array.from({ length: 13 }, (_, i) => h("option", { value: String(i), selected: i === kept.ago }, i === 0 ? "This period" : i === 1 ? "Last period" : i + " periods ago")));
    clear(body).append(
      h("div", { class: "toolbar qbar" }, agoSel, h("span", { class: "grow" }), first ? h("span", { class: "muted" }, "Periods start on the day set for each bill, at 00:00 UTC. Showing " + span(first) + (bs.some((b) => b.from !== first.from) ? " and others" : "") + ".") : null),
      bs.length ? h("div", { class: "card" }, h("header", { class: "bar" }, h("h2", {}, tc("Bills")), h("span", { class: "grow" }),
          h("span", { class: "muted" }, Object.entries(total).filter(([, v]) => v > 0).map(([c, v]) => (c ? c + " " : "") + v.toLocaleString(undefined, { minimumFractionDigits: 2, maximumFractionDigits: 2 })).join(" + ") + (Object.values(total).some((v) => v > 0) ? " in all" : "")),
          csvButton("Billing " + (first ? day(first.from) : ""), csvRows(bs))),
        h("div", { class: "body flush" }, h("div", { class: "scroll" }, h("table", {}, h("thead", {}, h("tr", {}, ["Bill", "Coverage", "In", "Out", "Billed", "Included", "Over", "Charge"].map((c, i) => h("th", { class: i >= 2 ? "num" : "" }, c)))), tbody))))
        : h("div", { class: "card" }, h("div", { class: "body" }, h("div", { class: "empty" }, "No bills yet. "), h("div", { class: "toolbar" }, h("button", { type: "button", class: "btn primary", onclick: () => selectTab("cfg_billing") }, "Add one under Configure ▸ Billing")))),
      bs.length ? h("p", { class: "hint" }, "Click a bill for its chart and its interfaces. In and Out are the 95th percentiles (or the data moved), and Billed the one the charge is worked out from. The 95th percentile is taken of the five-minute averages, the highest 5 % thrown away; a slot with no samples counts for nothing, and Coverage says how much of the period there is. The period still running is charged as it stands.") : null,
      ...(kept.bill && detail ? drawDetail(detail) : kept.bill ? [h("div", { class: "empty" }, "Loading…")] : []));
  }
  async function loadDetail() {
    const my = ++seq, id = kept.bill;
    try {
      const r = await api("GET", "/api/nms/billing?bill=" + encodeURIComponent(id) + "&ago=" + kept.ago);
      if (my !== seq || kept.bill !== id) return;
      detail = (r.data.bills || [])[0] || null;
      render();
    } catch (e) { if (my === seq) fail(bad)(e); }
  }
  async function load() {
    busy++;
    const my = ++seq;
    try {
      const r = await api("GET", "/api/nms/billing?ago=" + kept.ago);
      if (my !== seq) return;
      list = r.data;
      clear(bad);
      render();
      lastAt = Date.now();
      if (kept.bill) loadDetail();
    } catch (e) { if (my === seq) fail(bad)(e); } finally { busy--; }
  }
  return {
    mount(main) {
      bad = h("div", { "aria-live": "polite" }); body = h("div", {});
      main.append(bad, body);
      if (list) render();
      load();
    },
    async poll() { if (!busy && Date.now() - lastAt >= 60000) await load(); },
  };
})();
