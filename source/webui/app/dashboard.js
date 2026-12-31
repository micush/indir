"use strict";
// ── Dashboard  (API: GET /api/nms/dashboard, /api/cluster, /api/alerts, /api/mcpusage, /api/canvas) ─────
// The start page: the whole cluster at a glance, whichever node you signed in to.  Every call is the node's own (local: the node
// picker does not apply), and the nms answer is already the cluster's.  The first drawing animates; the later ones (every 15 s)
// redraw without it, and wait while the pointer is on a chart so a tooltip is not pulled from under it.
VIEWS.dashboard = (() => {
  const REFRESH_MS = 15000;
  const SVGNS = "http://www.w3.org/2000/svg";
  // The page's security policy refuses style="" attributes, but not styles set through the CSSOM: a style here is set that way.
  const h = (tag, attrs, ...kids) => {
    const { style, ...rest } = attrs || {};
    const el = globalThis.h(tag, rest, ...kids);
    if (style) el.style.cssText = style;
    return el;
  };
  const sv = (tag, attrs, ...kids) => {
    const el = document.createElementNS(SVGNS, tag);
    for (const [k, v] of Object.entries(attrs || {})) {
      if (v == null || v === false) continue;
      if (k === "style") el.style.cssText = v;
      else if (k.startsWith("on")) el.addEventListener(k.slice(2), v); else el.setAttribute(k, v);
    }
    for (const kid of kids.flat(Infinity)) if (kid != null && kid !== false) el.append(kid.nodeType ? kid : document.createTextNode(String(kid)));
    return el;
  };
  let main, body, bad, lastAt = 0, seq = 0, busy = 0, drawn = false, gid = 0, data = null, cache = null, cacheAt = 0;
  const uid = (p) => "dash-" + p + "-" + (++gid);
  const reduced = () => window.matchMedia && window.matchMedia("(prefers-reduced-motion: reduce)").matches;
  const STATE = {   // the order the device map uses: problems first
    bad: ["Down", "bad"], orphan: ["No poller", "bad"], warn: ["Degraded", "warn"], none: ["Not polled yet", "idle"], ok: ["Up", "ok"], off: ["Disabled", "paused"] };
  const ORDER = ["bad", "orphan", "warn", "none", "ok", "off"];
  const PALETTE = ["t1", "t3", "t2", "t7", "t4", "t5", "t6", "t8"];
  const short = (v) => (v >= 1e9 ? (v / 1e9).toFixed(1) + "G" : v >= 1e6 ? (v / 1e6).toFixed(1) + "M" : v >= 1e3 ? (v / 1e3).toFixed(1) + "k" : String(Math.round(v)));
  const hhmm = (t) => { const d = new Date(t * 1000); return String(d.getHours()).padStart(2, "0") + ":" + String(d.getMinutes()).padStart(2, "0"); };
  const level = (v) => (v == null ? "idle" : v >= 85 ? "bad" : v >= 60 ? "warn" : "ok");

  // a number that counts up to its value the first time it is drawn
  function countUp(value, fmt = (v) => Math.round(v).toLocaleString()) {
    const el = h("span", { class: "dash-num" }, fmt(value));
    if (!drawn && !reduced() && value > 0) {
      const t0 = performance.now(), dur = 900;
      const step = (t) => { const k = Math.min(1, (t - t0) / dur), e = 1 - Math.pow(1 - k, 3); el.textContent = fmt(value * e); if (k < 1) requestAnimationFrame(step); };
      el.textContent = fmt(0);
      requestAnimationFrame(step);
    }
    return el;
  }
  // an arc's stroke that sweeps in from nothing the first time (stroke-dashoffset with a CSS transition)
  function sweep(el, full, offset) {
    if (drawn || reduced()) { el.setAttribute("stroke-dashoffset", offset); return el; }
    el.setAttribute("stroke-dashoffset", full);
    requestAnimationFrame(() => requestAnimationFrame(() => el.setAttribute("stroke-dashoffset", offset)));
    return el;
  }
  const card = (cls, title, sub, ...kids) => h("section", { class: "dash-card " + cls },
    title ? h("header", { class: "dash-head" }, h("h2", {}, title), sub ? h("span", { class: "dash-sub" }, sub) : null) : null, ...kids);

  // ── the health ring ──
  function healthRing(d, alerts) {
    const openA = (alerts || []).filter((a) => !a.closed && wantsAttention(a));
    const byDev = {};
    openA.filter((a) => !a.silenced_until).forEach((a) => { const n = alertAbout(a); (byDev[n] = byDev[n] || []).push(a); });
    const why = NMS.health(d.devices || [], byDev), score = why.score;
    const pct = Math.round(score * 100), R = 78, C = 2 * Math.PI * R, g = uid("ring");
    const critA = openA.filter((a) => a.severity === "critical" && !a.acked && !a.silenced_until).length;
    let cls = !d.total ? "idle" : score >= 0.95 ? "ok" : score >= 0.75 ? "warn" : "bad";
    if (cls === "ok" && openA.length) cls = critA ? "bad" : "warn";   // open alerts: the card is not green
    const svg = sv("svg", { class: "dash-ring st-" + cls, viewBox: "0 0 200 200", role: "img", "aria-label": "Health " + pct + "%" },
      sv("defs", {}, sv("linearGradient", { id: g, x1: "0", y1: "0", x2: "1", y2: "1" },
        sv("stop", { offset: "0", class: "ring-a" }), sv("stop", { offset: "1", class: "ring-b" }))),
      sv("circle", { cx: 100, cy: 100, r: R, class: "ring-track" }),
      ...Array.from({ length: 60 }, (_, i) => { const a = (i / 60) * 2 * Math.PI; return sv("line", { x1: 100 + 92 * Math.sin(a), y1: 100 - 92 * Math.cos(a), x2: 100 + (i % 5 ? 95 : 98) * Math.sin(a), y2: 100 - (i % 5 ? 95 : 98) * Math.cos(a), class: "ring-tick" }); }),
      sweep(sv("circle", { cx: 100, cy: 100, r: R, class: "ring-val", stroke: "url(#" + g + ")", "stroke-dasharray": C, transform: "rotate(-90 100 100)" }), C, C * (1 - score)),
      sv("text", { x: 100, y: 104, class: "ring-pct" }, d.total ? pct + "%" : "–"),
      sv("text", { x: 100, y: 130, class: "ring-cap" }, "HEALTH"));
    const need = why.lowering, notAll = (d.states.bad || 0) + (d.states.orphan || 0) + (d.states.warn || 0);
    const head = !d.total ? "No devices yet" : need ? need + " of " + d.total + " need attention" : openA.length ? openA.length + (openA.length === 1 ? " alert needs" : " alerts need") + " attention" : "All " + d.total + " devices up";
    const sub = !d.total ? "Right-click a gateway on Topology ▸ Add ▸ Device." : (notAll || !openA.length ? "" : "All " + d.total + " devices up · ") + "Polled every " + d.poll_s + " s across the cluster · updated " + hhmm(d.at);
    // the whole card opens Devices ▸ All devices (with no devices yet, its button opens Topology instead)
    const c = card("dash-hero span-4", null, null, h("div", { class: "dash-hero-in" }, h("div", { class: "dash-glow st-" + cls }), svg,
      h("div", { class: "dash-hero-text" }, h("div", { class: "dash-hero-h" }, head), NMS.healthWhy(why.parts, (q) => VIEWS.devices.all(q)), h("div", { class: "dash-hero-s" }, sub),
        !d.total ? h("button", { type: "button", class: "btn primary", onclick: () => selectTab("topology") }, "Open Topology") : null)));
    if (d.total) {
      const go = () => VIEWS.devices.all();
      c.classList.add("dash-click");
      c.setAttribute("role", why.parts.length ? "group" : "link");   // with its own buttons inside, the card is not one link
      c.setAttribute("tabindex", "0");
      c.setAttribute("title", "Open Devices");
      c.setAttribute("aria-label", head + ": open all devices");
      c.addEventListener("click", go);
      c.addEventListener("keydown", (e) => { if (e.target !== c) return; if (e.key === "Enter" || e.key === " ") { e.preventDefault(); go(); } });
    }
    return c;
  }

  // ── a tile: icon, a counting number, a line under it, and an optional sparkline ──
  const ICON = {
    dev: "M4 7h16v10H4zM8 17v3M16 17v3M7 11h.01M11 11h6",
    port: "M5 9h14v8H5zM8 9V6h8v3M8 13h.01M11 13h.01M14 13h.01M17 13h.01",
    flow: "M3 12h4l3-7 4 14 3-7h4",
    route: "M6 19a2 2 0 1 0 0-4 2 2 0 0 0 0 4zM18 9a2 2 0 1 0 0-4 2 2 0 0 0 0 4zM6 15V9a4 4 0 0 1 4-4h6M18 9v6a4 4 0 0 1-4 4H8",
    probe: "M12 21a9 9 0 1 0-9-9M12 12l6-6M3 12h2M12 3v2",
    bell: "M6 16V11a6 6 0 1 1 12 0v5l2 2H4zM10 20a2 2 0 0 0 4 0",
  };
  const icon = (p) => sv("svg", { viewBox: "0 0 24 24", class: "dash-ico", "aria-hidden": "true" }, sv("path", { d: p }));
  const tile = (cls, ic, label, num, line, extra, go) => h(go ? "button" : "div", { class: "dash-tile " + cls, type: go ? "button" : null, onclick: go || null },
    h("div", { class: "dash-tile-top" }, icon(ic), h("span", { class: "dash-tile-l" }, label)),
    h("div", { class: "dash-tile-v" }, num), h("div", { class: "dash-tile-s" }, line || " "), extra || null);
  // the vendors as one bar split by how many devices each has (the device count itself is in the health card)
  function vendorBar(vend) {
    const tot = vend.reduce((a, x) => a + x[1], 0);
    if (!tot) return null;
    return h("div", { class: "dash-vbar", "aria-hidden": "true" }, vend.map(([v, n], i) =>
      h("span", { class: "vb " + (i < PALETTE.length ? PALETTE[i] : "t-other"), title: v + ": " + n, style: "flex-grow:" + n })));
  }

  function tiles(d, alerts) {
    const need = (d.states.bad || 0) + (d.states.orphan || 0);
    const ports = d.ports || {}, pTot = (ports.up || 0) + (ports.down || 0);
    const vend = Object.entries(d.vendors || {}).sort((a, b) => b[1] - a[1] || a[0].localeCompare(b[0]));
    // open: not closed (the node also returns the closed ones, which Monitor ▸ Alerts shows only with Show closed); critical:
    // open, and neither acknowledged nor silenced, as the Alerts page and the sidebar mark count them
    const openList = (alerts || []).filter((a) => !a.closed);
    const open = openList.length, crit = openList.filter((a) => a.severity === "critical" && !a.acked && !a.silenced_until).length;
    return h("div", { class: "dash-tiles span-8" },
      tile("c-t7", ICON.dev, "Vendors", countUp(vend.length), vend.length ? vend.map(([v, n]) => v + " " + n).join(" · ") : "none known yet", vendorBar(vend), () => VIEWS.devices.all()),
      d.warming && !pTot ? tile("c-t7", ICON.port, "Interfaces up", "…", "reading " + d.warming + " devices", null)
        : tile(ports.down ? "c-warn" : "c-ok", ICON.port, "Interfaces up", h("span", {}, countUp(ports.up || 0), h("small", {}, " / " + pTot)), (ports.down || 0) + " down · " + (ports.admin_down || 0) + " shut" + (d.warming ? " · " + d.warming + " still being read" : ""), null),
      d.warming && !pTot ? tile("c-t1", ICON.flow, "Throughput now", "…", "reading " + d.warming + " devices", null)
        : tile("c-t1", ICON.flow, "Throughput now", countUp(d.in_bps + d.out_bps, (v) => NMS.bits(v)), "↓ " + NMS.bits(d.in_bps) + "  ↑ " + NMS.bits(d.out_bps), null),
      tile(d.peers_down ? "c-bad" : "c-t7", ICON.route, "Routing sessions", h("span", {}, countUp(d.peers_up), h("small", {}, " up")), d.peers_down ? d.peers_down + " down" : d.peers_up ? "none down" : "no BGP, OSPF or BFD seen", null),
      tile(d.probes_bad ? "c-warn" : "c-t3", ICON.probe, "SLA probes", countUp(d.probes), d.probes ? (d.probes_bad ? d.probes_bad + " failing" : "all passing") + (d.rtt_avg != null ? " · " + d.rtt_avg.toFixed(1) + " ms avg" : "") : "none on the devices", null),
      tile(crit ? "c-bad" : openList.some(wantsAttention) ? "c-warn" : "c-ok", ICON.bell, "Open alerts", countUp(open), crit ? crit + " critical" : !open ? "all quiet" : openList.every((a) => a.severity === "info") ? "info only" : "none critical", null, () => selectTab("alerts")));
  }

  // ── throughput: in above the line, out below it, the cluster's total over six hours ──
  // Dragged to the right it shows six hours earlier on, to the left it comes forward again (as the charts of a device's page do).
  // past is the stretch shown instead of the last six hours; want is the end of the one asked for while it is on its way.
  let past = null, want = 0, drag = null;
  const tpEnd = (d) => (past ? past.to : d.series.t[d.series.t.length - 1]);
  function tpWhen(to) {   // the dates and the way back, or "last 6 hours"
    if (!to) return ["last 6 hours"];
    return [NMS.spanText({ from: to - 6 * 3600, to }), h("a", { href: "#", onclick: (e) => { e.preventDefault(); tpShow(0); } }, "Now")];
  }
  const tpCard = () => body && body.querySelector(".dash-tpcard");
  const tpMove = (secs) => { const c = tpCard(); for (const g of c ? c.querySelectorAll(".tp-move") : []) g.setAttribute("transform", "translate(" + secs * g.perSec + " 0)"); };
  function tpRedraw() { const c = tpCard(); if (c && data) c.replaceWith(throughput(data.d)); }
  async function tpShow(to) {   // 0: the last six hours
    want = to;
    if (!to) { past = null; tpRedraw(); return; }
    try {
      const r = await api("GET", "/api/nms/throughput?to=" + to, undefined, true);
      if (want !== to || !main || drag) { if (want === to && drag) drag.late = { to, r: r.data }; return; }
      past = { to, ...r.data };
      tpRedraw();
    } catch (e) { if (want === to && main) { want = past ? past.to : 0; tpRedraw(); fail(bad)(e); } }
  }
  function tpDown(e, perPx) {
    if (e.button || drag || !data || e.ctrlKey || e.metaKey || e.shiftKey || e.altKey) return;
    const shown = tpEnd(data.d), at = want || shown, now = Math.floor(Date.now() / 1000), first = data.d.first || at - 6 * 3600;
    drag = { id: e.pointerId, x: e.clientX, moved: false, secs: 0, late: null };
    const my = drag, back = Math.max(0, at - 6 * 3600 - first), on = Math.max(0, (want ? now : at) - at);
    const move = (ev) => {
      if (ev.pointerId !== my.id) return;
      const dx = ev.clientX - my.x;
      if (!my.moved && Math.abs(dx) < 5) return;
      my.moved = true;
      document.documentElement.classList.add("qpanning");
      my.secs = Math.max(-on, Math.min(back, dx * perPx));
      tpMove(shown - at + my.secs);
      const w = tpCard() && tpCard().querySelector(".tp-when");
      if (w) clear(w).append(...tpWhen(my.secs || want ? Math.round(at - my.secs) : 0));
    };
    const up = (ev) => {
      if (ev.pointerId !== my.id) return;
      document.removeEventListener("pointermove", move); document.removeEventListener("pointerup", up); document.removeEventListener("pointercancel", up);
      document.documentElement.classList.remove("qpanning");
      drag = null;
      if (!main) return;
      const to = Math.round((at - my.secs) / 300) * 300;
      if (!my.moved || ev.type === "pointercancel" || !my.secs || to === at) {   // where it was
        if (my.late) { past = { to: my.late.to, ...my.late.r }; tpRedraw(); } else if (my.moved) { if (want && want !== (past && past.to)) tpMove(shown - at); else tpRedraw(); }
        return;
      }
      if (to >= now - 300) tpShow(0); else { tpMove(shown - to); tpShow(to); }   // it stays where it was let go until the answer is there
    };
    document.addEventListener("pointermove", move); document.addEventListener("pointerup", up); document.addEventListener("pointercancel", up);
  }
  function throughput(d) {
    const src = past || d, T = src.series.t, IN = src.series.in, OUT = src.series.out, n = T.length;
    const have = IN.some((x) => x != null) || OUT.some((x) => x != null);
    const W = 1400, H = 300, L = 64, Rr = 10, top = 14, mid = H / 2, bot = H - 24, half = mid - top;
    const max = Math.max(1, ...IN.map((x) => x || 0), ...OUT.map((x) => x || 0)) * 1.1;
    const X = (i) => L + (n > 1 ? (i / (n - 1)) * (W - L - Rr) : 0), Yi = (v) => mid - 2 - (v / max) * (half - 4), Yo = (v) => mid + 2 + (v / max) * (bot - mid - 4);
    const path = (arr, Y, base) => { let line = "", area = "", seg = []; const flush = () => { if (seg.length > 1) { const l = seg.map((p, k) => (k ? "L" : "M") + p[0].toFixed(1) + " " + p[1].toFixed(1)).join(""); line += l; area += l + `L${seg[seg.length - 1][0].toFixed(1)} ${base}L${seg[0][0].toFixed(1)} ${base}Z`; } seg = []; };
      arr.forEach((v, i) => { if (v == null) flush(); else seg.push([X(i), Y(v)]); }); flush(); return { line, area }; };
    const pi = path(IN, Yi, mid), po = path(OUT, Yo, mid), gi = uid("gin"), go = uid("gout"), clip = uid("clip");
    const grid = [];
    for (const f of [0.5, 1]) {
      grid.push(sv("line", { x1: L, x2: W - Rr, y1: Yi(max / 1.1 * f), y2: Yi(max / 1.1 * f), class: "tp-grid" }), sv("text", { x: L - 8, y: Yi(max / 1.1 * f) + 4, class: "tp-ax end" }, short(max / 1.1 * f)));
      grid.push(sv("line", { x1: L, x2: W - Rr, y1: Yo(max / 1.1 * f), y2: Yo(max / 1.1 * f), class: "tp-grid" }), sv("text", { x: L - 8, y: Yo(max / 1.1 * f) + 4, class: "tp-ax end" }, short(max / 1.1 * f)));
    }
    const hours = [];
    for (let i = 0; i < n; i++) if (T[i] % 3600 === 0) hours.push(sv("line", { x1: X(i), x2: X(i), y1: top, y2: bot, class: "tp-vgrid" }), sv("text", { x: X(i), y: H - 6, class: "tp-ax " + (X(i) > W - 40 ? "end" : "mid") }, hhmm(T[i])));
    // what a drag moves (the hours and the lines), cut off at the sides
    const move = (...kids) => { const g = sv("g", { class: "tp-move" }, kids); g.perSec = n > 1 ? (W - L - Rr) / ((T[n - 1] - T[0]) || 1) : 0; return g; };
    const win = (x, w, ...kids) => sv("svg", { x, y: 0, width: w, height: H, viewBox: `${x} 0 ${w} ${H}` }, move(...kids));
    const grow = sv("rect", { x: 0, y: 0, width: drawn || reduced() ? W : 0, height: H });
    if (!drawn && !reduced()) grow.append(sv("animate", { attributeName: "width", from: 0, to: W, dur: "1.4s", fill: "freeze", calcMode: "spline", keySplines: "0.2 0.7 0.2 1", keyTimes: "0;1" }));
    const cross = sv("line", { y1: top, y2: bot, class: "tp-cross", visibility: "hidden" });
    const dIn = sv("circle", { r: 4.5, class: "tp-dot in", visibility: "hidden" }), dOut = sv("circle", { r: 4.5, class: "tp-dot out", visibility: "hidden" });
    const tip = h("div", { class: "dash-tip hidden" });
    const svg = sv("svg", { class: "dash-tp", viewBox: `0 0 ${W} ${H}`, role: "img", "aria-label": "Throughput of every device over six hours" },
      sv("defs", {},
        sv("linearGradient", { id: gi, x1: 0, y1: 0, x2: 0, y2: 1 }, sv("stop", { offset: "0", class: "tpi-a" }), sv("stop", { offset: "1", class: "tpi-b" })),
        sv("linearGradient", { id: go, x1: 0, y1: 1, x2: 0, y2: 0 }, sv("stop", { offset: "0", class: "tpo-a" }), sv("stop", { offset: "1", class: "tpo-b" })),
        sv("clipPath", { id: clip }, grow)),
      grid, win(L - 24, W - L + 24, hours), sv("line", { x1: L, x2: W - Rr, y1: mid, y2: mid, class: "tp-axis" }),
      sv("text", { x: L + 6, y: top + 12, class: "tp-tag in" }, "▲ IN"), sv("text", { x: L + 6, y: bot - 6, class: "tp-tag out" }, "▼ OUT"),
      sv("g", { "clip-path": "url(#" + clip + ")" }, win(L - 1, W - L - Rr + 2,
        sv("path", { d: pi.area, fill: "url(#" + gi + ")" }), sv("path", { d: po.area, fill: "url(#" + go + ")" }),
        sv("path", { d: pi.line, class: "tp-line in" }), sv("path", { d: po.line, class: "tp-line out" }))),
      cross, dIn, dOut,
      sv("rect", { x: L, y: top, width: W - L - Rr, height: bot - top, class: "tp-hit",
        onpointerdown: (e) => tpDown(e, (T[n - 1] - T[0]) / (e.currentTarget.getBoundingClientRect().width || 1)),
        onmousemove: (e) => {
          const r = svg.getBoundingClientRect(), x = ((e.clientX - r.left) / r.width) * W;
          const i = Math.max(0, Math.min(n - 1, Math.round(((x - L) / (W - L - Rr)) * (n - 1))));
          cross.setAttribute("x1", X(i)); cross.setAttribute("x2", X(i)); cross.setAttribute("visibility", "visible");
          for (const [dot, v, Y] of [[dIn, IN[i], Yi], [dOut, OUT[i], Yo]]) { if (v == null) dot.setAttribute("visibility", "hidden"); else { dot.setAttribute("cx", X(i)); dot.setAttribute("cy", Y(v)); dot.setAttribute("visibility", "visible"); } }
          clear(tip).append(h("b", {}, hhmm(T[i]) + "–" + hhmm(T[i] + src.step)), h("div", {}, h("i", { class: "sw in" }), "In ", IN[i] == null ? "–" : NMS.bits(IN[i])), h("div", {}, h("i", { class: "sw out" }), "Out ", OUT[i] == null ? "–" : NMS.bits(OUT[i])));
          tip.classList.remove("hidden");
          const px = (X(i) / W) * r.width;
          tip.style.left = Math.min(r.width - 150, Math.max(0, px + 14)) + "px";
        },
        onmouseleave: () => { cross.setAttribute("visibility", "hidden"); dIn.setAttribute("visibility", "hidden"); dOut.setAttribute("visibility", "hidden"); tip.classList.add("hidden"); } }));
    const peakIn = Math.max(0, ...IN.map((x) => x || 0)), peakOut = Math.max(0, ...OUT.map((x) => x || 0));
    return card("span-12 dash-tpcard", "Throughput", h("span", {}, "every device's physical interfaces · ", h("span", { class: "tp-when" }, tpWhen(past ? past.to : 0)), past && (past.errors || []).length ? h("span", { class: "warn" }, " · " + past.errors.length + (past.errors.length === 1 ? " node" : " nodes") + " missing") : null),
      h("div", { class: "dash-tp-legend" }, h("span", {}, h("i", { class: "sw in" }), "In · peak " + NMS.bits(peakIn)), h("span", {}, h("i", { class: "sw out" }), "Out · peak " + NMS.bits(peakOut))),
      have || past ? h("div", { class: "dash-tp-wrap chart-hover" }, svg, tip) : h("div", { class: "dash-empty" }, d.warming ? "Reading the traffic of " + d.warming + " devices…" : "No traffic counted yet: it takes two polls."));
  }

  // ── every device as a tile: its state, its CPU as a bar, a pulse on the ones that are down ──
  function heatGrid(d, alerts) {
    const alerting = new Set((alerts || []).filter((a) => !a.closed && !a.silenced_until && wantsAttention(a)).map(alertAbout));   // devices with an open alert, info aside
    const rank = (x) => ORDER.indexOf(x.state === "ok" && alerting.has(x.name) ? "warn" : x.state);
    const all = [...d.devices].sort((a, b) => rank(a) - rank(b) || a.name.localeCompare(b.name, undefined, { numeric: true }));
    const picked = mapPick(), mine = picked ? all.filter((x) => picked.includes(x.name)) : [];
    const sick = (x) => ["bad", "orphan", "warn"].includes(x.state) || alerting.has(x.name);
    // a device with a problem is always shown (first); then the ones chosen, else the first ones; 16 at most
    const list = (picked && mine.length ? [...all.filter(sick), ...mine.filter((x) => !sick(x))] : all).slice(0, MAP_MAX);
    const nodes = state.dashNodes || {};
    return card("span-7 dash-pair", "Device map", "click a device to open it",
      list.length ? h("div", {}, h("div", { class: "dash-grid" }, list.map((x, i) => {
        const cpu = x.cpu, al = alerting.has(x.name), cls = x.state === "ok" && al ? "warn" : STATE[x.state] ? STATE[x.state][1] : "idle";
        const tipText = [x.name + " — " + platformName(x.platform) + ", " + x.address, (STATE[x.state] || [x.state])[0] + (al ? " · open alerts" : "") + (x.detail && x.state !== "ok" ? ": " + x.detail : ""),
          x.vendor ? x.vendor + (x.model ? " " + x.model : "") : "", cpu != null ? "CPU " + NMS.pct(cpu) : "", x.mem != null ? "Memory " + NMS.pct(x.mem) : "",
          x.in_bps || x.out_bps ? "In " + NMS.bits(x.in_bps) + " · Out " + NMS.bits(x.out_bps) : "", x.ports_up || x.ports_down ? x.ports_up + " interfaces up, " + x.ports_down + " down" : "",
          x.uptime_s ? "Up " + NMS.dur(x.uptime_s) : "", x.poller ? "Polling node: " + (nodes[x.poller] || x.poller) : ""].filter(Boolean).join("\n");
        return h("button", { type: "button", class: "dash-dev st-" + cls, style: drawn ? null : "animation-delay:" + Math.min(600, i * 25) + "ms", title: tipText, onclick: () => NMS.open(x.name) },
          h("span", { class: "dd-dot" }), h("span", { class: "dd-name" }, x.name),
          h("span", { class: "dd-sub" }, platformName(x.platform)));   // its traffic is in the tooltip and the busiest list
      })), all.length > MAP_MAX || picked ? h("div", { class: "muted small", style: "margin-top:.6rem" }, "Showing " + list.length + " of " + all.length + " · ",
        h("button", { type: "button", class: "linkbtn", onclick: () => pickMap(all) }, "Choose devices…")) : null) : h("div", { class: "dash-empty" }, "No devices yet."));
  }

  // the Device map shows at most 16 devices: the ones you choose (kept in this browser), else the first 16
  const MAP_MAX = 16;
  const GAUGE_MAX = 6;   // the CPU and memory card: the same choice, kept apart
  const mapPick = (key = "indir.devmap") => { try { const v = JSON.parse(localStorage.getItem(key) || "null"); return Array.isArray(v) && v.length ? v : null; } catch (_) { return null; } };
  const mapSave = (v, key = "indir.devmap") => { try { if (v && v.length) localStorage.setItem(key, JSON.stringify(v)); else localStorage.removeItem(key); } catch (_) { /* not kept */ } };
  // the dialog: tick up to `max` of the devices `all` (the order they are given in is the automatic one)
  function pickMap(all, key = "indir.devmap", max = MAP_MAX, title = "Devices on the map") {
    const MAP_MAX = max;
    const cur = mapPick(key), chosen = new Set(cur ? cur.filter((n) => all.some((x) => x.name === n)) : all.slice(0, MAP_MAX).map((x) => x.name));
    const q = h("input", { type: "text", class: "listfilter", autocomplete: "off", spellcheck: "false", placeholder: "Filter by name", "aria-label": "Filter devices" });
    const listEl = h("div", { class: "svclist" }), status = h("div", { class: "hint", "aria-live": "polite" });
    const names = all.map((x) => x.name).sort((a, b) => a.localeCompare(b, undefined, { numeric: true }));
    const paint = () => {
      const f = parseFilter(q.value);
      clear(listEl).append(...names.filter((n) => chosen.has(n) || f.empty || f.match((w) => hasWord(n.toLowerCase(), w))).map((n) => h("label", { class: "nt-opt svcrow" },
        h("input", { type: "checkbox", checked: chosen.has(n), onchange: (e) => {
          if (e.target.checked) { if (chosen.size >= MAP_MAX) { e.target.checked = false; status.textContent = "At most " + MAP_MAX + " devices"; return; } chosen.add(n); } else chosen.delete(n);
          status.textContent = chosen.size + " of " + MAP_MAX + " chosen"; } }), h("span", { class: "mono" }, n))));
      status.textContent = chosen.size + " of " + MAP_MAX + " chosen";
    };
    q.addEventListener("input", paint);
    dialog(title, (close) => [h("form", { onsubmit: (e) => { e.preventDefault(); mapSave([...chosen], key); close(); draw(); } }, listEl, q, status,
      h("p", { class: "hint" }, "Up to " + MAP_MAX + " devices. Chosen in this browser only."),
      h("div", { class: "toolbar" }, h("button", { class: "btn primary", type: "submit" }, "Save"),
        h("button", { class: "btn", type: "button", onclick: () => { mapSave(null, key); close(); draw(); } }, (key === "indir.devmap" ? "Automatic (first " + MAP_MAX + ")" : "Automatic (the busiest " + MAP_MAX + ")")), h("button", { class: "btn", type: "button", onclick: close }, "Cancel")))]);
    paint();
  }

  // ── the busiest interfaces ──
  function topIfs(d) {
    const l = d.top_ifs || [], max = Math.max(1, ...l.map((x) => Math.max(x.in_bps, x.out_bps)));
    return card("span-5 dash-pair", "Busiest interfaces", "right now",
      l.length ? h("ol", { class: "dash-top" }, l.map((x, i) => {
        const u = Math.max(x.in_util == null ? -1 : x.in_util, x.out_util == null ? -1 : x.out_util);
        return h("li", { onclick: () => VIEWS.devices.openAt(x.device, "Interfaces", x.name),
          onmousedown: (e) => { if (e.button === 1) e.preventDefault(); },   // no auto-scroll cursor
          onauxclick: (e) => { if (e.button !== 1) return; e.preventDefault(); window.open(location.pathname + location.search + "#devices/" + [x.device, "Interfaces", x.name].map(encodeURIComponent).join("/"), "_blank", "noopener"); },   // a new browser tab, on that interface
          title: x.device + " " + x.name + (x.desc ? " (" + x.desc + ")" : "") + (x.speed_mbps ? " · " + x.speed_mbps + " Mb/s link" : "") },
          h("span", { class: "dt-rank" }, i + 1),
          h("span", { class: "dt-name" }, h("b", {}, x.device), " ", x.name, x.desc ? h("span", { class: "dt-desc" }, " · " + x.desc) : null),
          u >= 0 ? h("span", { class: "dt-util lv-" + level(u) }, NMS.pct(u)) : h("span", { class: "dt-util" }, ""),
          h("span", { class: "dt-bars" },
            h("span", { class: "dt-bar in", style: "width:" + (x.in_bps / max) * 100 + "%" }), h("span", { class: "dt-bar out", style: "width:" + (x.out_bps / max) * 100 + "%" })),
          h("span", { class: "dt-v" }, "↓ " + NMS.bits(x.in_bps), h("br"), "↑ " + NMS.bits(x.out_bps)));
      })) : h("div", { class: "dash-empty" }, d.warming ? "Reading the traffic of " + d.warming + " devices…" : "No traffic counted yet."));
  }

  // ── the hottest devices: CPU outside, memory inside, as half-circle gauges ──
  function gauges(d) {
    const busy = d.devices.filter((x) => x.cpu != null || x.mem != null).sort((a, b) => Math.max(b.cpu || 0, b.mem || 0) - Math.max(a.cpu || 0, a.mem || 0));
    const GK = "indir.gauges", picked = mapPick(GK), mine = picked ? busy.filter((x) => picked.includes(x.name)) : [];
    const l = (picked && mine.length ? mine : busy).slice(0, GAUGE_MAX);   // the devices chosen, else the busiest
    const arc = (r) => `M ${100 - r} 100 A ${r} ${r} 0 0 1 ${100 + r} 100`;
    const g1 = (x) => {
      const L1 = Math.PI * 70, L2 = Math.PI * 52;
      return h("button", { type: "button", class: "dash-gauge", onclick: () => NMS.open(x.name), title: x.name + ": CPU " + NMS.pct(x.cpu) + ", memory " + NMS.pct(x.mem) },
        sv("svg", { viewBox: "0 0 200 134", "aria-hidden": "true" },
          sv("path", { d: arc(70), class: "gg-track", "stroke-width": 14 }), sv("path", { d: arc(52), class: "gg-track", "stroke-width": 10 }),
          x.cpu != null ? sweep(sv("path", { d: arc(70), class: "gg-val lv-" + level(x.cpu), "stroke-width": 14, "stroke-dasharray": L1 }), L1, L1 * (1 - Math.min(100, x.cpu) / 100)) : null,
          x.mem != null ? sweep(sv("path", { d: arc(52), class: "gg-val mem", "stroke-width": 10, "stroke-dasharray": L2 }), L2, L2 * (1 - Math.min(100, x.mem) / 100)) : null,
          sv("text", { x: 100, y: 92, class: "gg-v" }, x.cpu != null ? NMS.pct(x.cpu) : "–"),
          sv("text", { x: 100, y: 130, class: "gg-l" }, x.mem != null ? "mem " + NMS.pct(x.mem) : "")),
        h("span", { class: "gg-name" }, x.name));
    };
    return card("span-5 dash-pair", "CPU and memory", "the busiest devices, or the ones you choose · outer CPU, inner memory",
      l.length ? h("div", {}, h("div", { class: "dash-gauges" }, l.map(g1)), busy.length > GAUGE_MAX || picked ? h("div", { class: "muted small", style: "margin-top:.6rem" }, "Showing " + l.length + " of " + busy.length + " · ",
        h("button", { type: "button", class: "linkbtn", onclick: () => pickMap(busy, GK, GAUGE_MAX, "Devices in CPU and memory") }, "Choose devices…")) : null) : h("div", { class: "dash-empty" }, "No device reports its CPU or memory yet."));
  }

  // ── events: the last 24 hours by hour, and the newest ──
  function events(d) {
    const hrs = d.hours || [], max = Math.max(1, ...hrs.map((x) => x.ok + x.info + x.warn + x.bad));
    const W = 480, H = 96, bw = W / 24;
    const bars = hrs.map((x, i) => {
      let y = H;
      const parts = [["bad", x.bad], ["warn", x.warn], ["info", x.info], ["ok", x.ok]].filter(([, n]) => n).map(([k, n]) => { const hgt = (n / max) * (H - 8); y -= hgt; return sv("rect", { x: i * bw + 2, y, width: bw - 4, height: hgt, rx: 2, class: "ev-" + k }); });
      return sv("g", { class: "ev-col", style: drawn ? null : "animation-delay:" + i * 30 + "ms" }, sv("title", {}, hhmm(x.t) + ": " + (x.bad + x.warn + x.info + x.ok) + " events" + (x.bad ? ", " + x.bad + " problems" : "")),
        sv("rect", { x: i * bw, y: 0, width: bw, height: H, class: "ev-hit" }), parts);
    });
    const total = hrs.reduce((a, x) => a + x.ok + x.info + x.warn + x.bad, 0), probs = hrs.reduce((a, x) => a + x.bad, 0);
    const nodes = state.dashNodes || {};
    return card("span-7 dash-pair", "Events", total + " in the last 24 hours" + (probs ? " · " + probs + " problems" : ""),
      sv("svg", { class: "dash-ev", viewBox: `0 0 ${W} ${H + 16}`, preserveAspectRatio: "none", role: "img", "aria-label": "Events by hour" }, bars,
        hrs.map((x, i) => (i % 6 === 0 ? sv("text", { x: i * bw + 2, y: H + 13, class: "tp-ax" }, hhmm(x.t)) : null))),
      (d.recent || []).length ? h("ul", { class: "dash-feed" }, d.recent.slice(0, 7).map((e, i) => h("li", { class: "clk", title: "Open the device's events", style: drawn ? null : "animation-delay:" + (300 + i * 60) + "ms", onclick: () => VIEWS.devices.openAt(e.device, "Events") },
        h("i", { class: "fd-dot sev-" + (e.severity || "info") }), h("span", { class: "fd-when" }, NMS.ago(e.t)),
        h("a", { href: "#", onclick: (ev) => ev.preventDefault() }, e.device), h("span", { class: "fd-text", title: e.text + (e.node ? " · " + (nodes[e.node] || e.node) : "") }, e.text))))
        : h("div", { class: "dash-empty" }, "Nothing has changed."));
  }

  // ── the cluster: its nodes, its gateways and what the assistants asked ──
  // a node: Monitor ▸ Node, driving that node (this one when it is the node you are signed in to)
  function goNode(p) { selectTab("host"); setTarget(p.self ? null : p.addr); }
  function clusterCard(cl, gws, mcp) {
    const peers = (cl && cl.peers) || [];
    const hours = ((mcp && mcp.hours) || []).slice(-24), mx = Math.max(1, ...hours.map((x) => x.calls)), calls = hours.reduce((a, x) => a + x.calls, 0);
    return card("span-12", "Cluster", peers.length ? peers.length + (peers.length === 1 ? " node" : " nodes") + " · " + gws.length + (gws.length === 1 ? " gateway" : " gateways") : "",
      h("div", { class: "dash-cluster" },
        h("div", { class: "dash-nodes" }, peers.map((p) => h("div", { class: "dash-node" + (p.reachable ? " clk" : " down"), ...(p.reachable ? { role: "button", tabindex: "0", title: "Open " + (p.hostname || p.addr) + " in Monitor ▸ Node", onclick: () => goNode(p), onkeydown: (ev) => { if (ev.key === "Enter" || ev.key === " ") { ev.preventDefault(); goNode(p); } } } : {}) },
          h("span", { class: "dn-pulse" + (p.reachable ? "" : " down") }),
          h("div", {}, h("b", {}, p.hostname || p.addr), p.self ? h("span", { class: "dash-chip" }, "this node") : null, p.is_primary ? h("span", { class: "dash-chip pri" }, "primary") : null),
          h("div", { class: "dash-node-s" }, (p.reachable ? "v" + p.version : "unreachable") + (p.updating ? " · updating" : ""))))),
        h("div", { class: "dash-gws" }, gws.map((g) => h("button", { type: "button", class: "dash-gw st-" + (g.cluster_status || g.status || "idle"), onclick: () => { state.topo.gid = g.group_id; selectTab("topology"); },
          title: (g.cluster_detail || g.detail || "") }, h("i", { class: "dot st-" + (g.cluster_status || g.status || "idle") }), g.name || bareIP(g.vip4) || bareIP(g.vip6) || "gateway " + g.group_id,
          h("small", {}, ((n) => n + (n === 1 ? " device" : " devices"))(data.d.devices.filter((x) => (x.gateways || []).includes(g.group_id)).length))))),
        h("div", { class: "dash-mcp go", role: "link", tabindex: "0", "aria-label": "MCP calls in 24 hours: open Monitor, MCP", onclick: () => selectTab("mcpusage"),
          onkeydown: (e) => { if (e.key === "Enter" || e.key === " ") { e.preventDefault(); selectTab("mcpusage"); } } }, h("div", { class: "dash-mcp-h" }, h("b", {}, countUp(calls)), " MCP calls in 24 h"),
          h("div", { class: "dash-mcp-bars" }, hours.map((x, i) => h("span", { class: "mb", title: hhmm(x.t) + ": " + x.calls + " calls" + (x.errors ? ", " + x.errors + " errors" : ""),
            style: "height:" + Math.max(3, (x.calls / mx) * 100) + "%" + (drawn ? "" : ";animation-delay:" + i * 25 + "ms") }))))));
  }

  // ── fetch and draw ──
  async function load() {
    busy++;
    const my = ++seq;
    try {
      const get = (p) => api("GET", p, undefined, true).catch((e) => { if (e.message === "unauthenticated") throw e; return null; });
      const [r, cl, al, mcp, cv] = await Promise.all([api("GET", "/api/nms/dashboard", undefined, true), get("/api/cluster"), alertsAll().catch(() => null), get("/api/mcpusage?range=1d"), get("/api/canvas?own=1")]);
      if (my !== seq || !main) return;
      state.dashNodes = r.nodes || {};
      data = cache = { d: r.data, cl: cl && cl.data, alerts: al ? (al.alerts || []).filter((a) => !a.silenced_until) : [], mcp: mcp && (mcp.data || mcp), gws: (cv && cv.data) || [] };
      clear(bad);
      if (drag || (want && want !== (past && past.to)) || main.querySelector(".chart-hover:hover")) { lastAt = Date.now() - REFRESH_MS + 4000; return; }   // the pointer is on the chart: try again in a few seconds
      cacheAt = Date.now();
      draw();
      lastAt = Date.now();
    } catch (e) { if (my === seq) fail(bad)(e); } finally { busy--; }
  }
  function draw() {
    if (!data) return;
    const { d, cl, alerts, mcp, gws } = data;
    const grid = h("div", { class: "dash" + (drawn ? "" : " dash-in") },
      healthRing(d, alerts), tiles(d, alerts), throughput(d),
      // two rows of two: the cards of a row are as tall as each other (Busiest interfaces as Events, the gauges as the device
      // map), so there is no hole beside a short card; the narrower card of each row is on the left
      topIfs(d), events(d), gauges(d), heatGrid(d, alerts),
      clusterCard(cl, gws, mcp));
    clear(body).append(grid);
    drawn = true;
  }
  return {
    mount(m) {
      main = m; drawn = false; data = cache && Date.now() - cacheAt < 600000 ? cache : null;
      bad = h("div", { "aria-live": "polite" });
      body = h("div", {}, h("div", { class: "dash-loading" }, h("span", { class: "qspin" }), " Gathering the cluster…"));
      main.append(bad, body);
      if (data) draw();   // the last picture at once, brought up to date by load() below
      load();
    },
    async poll() { if (!busy && !drag && Date.now() - lastAt >= REFRESH_MS) await load(); },
    leave() { seq++; main = null; past = null; want = 0; },
  };
})();
