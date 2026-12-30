"use strict";
// InsightDirector web GUI: Topology ▸ Map.
//
// Every gateway that has coordinates (Edit gateway ▸ Latitude, Longitude) is a round marker on a map of the world.  Its number is how
// many of its devices have an open alert; the lines are the links between the gateways (GET /api/nms/sitemap).  The outlines are a
// file of indir's own (worldmap.js, loaded the first time): nothing is fetched from anywhere else.
VIEWS.map = (() => {
  const SRC = "@@WORLD@@";
  const NS = "http://www.w3.org/2000/svg";
  const JOIN = 40;            // markers closer than this (pixels) are one
  const K_MAX = 8;            // pixels per unit of the outlines, zoomed in all the way
  const K_ALONE = 0.8;        // one gateway: its part of the world, not its street
  const LINKS_EVERY = 30000;
  let loading = null;
  const loadWorld = () => (loading = loading || new Promise((done, failed) => {
    if (typeof WORLD_MAP !== "undefined") { done(); return; }
    const s = h("script", { src: SRC });
    s.addEventListener("load", () => (typeof WORLD_MAP !== "undefined" ? done() : failed(new Error("worldmap.js is not what was expected"))));
    s.addEventListener("error", () => { s.remove(); failed(new Error("The outlines of the map could not be loaded.")); });
    document.head.append(s);
  }).catch((e) => { loading = null; throw e; }));

  const sv = (tag, attrs, ...kids) => {
    const el = document.createElementNS(NS, tag);
    for (const [k, v] of Object.entries(attrs || {})) {
      if (v == null || v === false) continue;
      if (k.startsWith("on")) el.addEventListener(k.slice(2), v); else el.setAttribute(k, v);
    }
    for (const kid of kids.flat(Infinity)) if (kid != null) el.append(kid.nodeType ? kid : document.createTextNode(String(kid)));
    return el;
  };
  // Mercator, in the units of the outlines
  const place = (lat, lon) => {
    const S = WORLD_MAP.size, f = Math.max(-85, Math.min(85, lat)) * Math.PI / 180;
    return { x: (lon + 180) / 360 * S, y: S / 2 - Math.log(Math.tan(Math.PI / 4 + f / 2)) * S / (2 * Math.PI) };
  };
  const plural = (n, one) => n + " " + one + (n === 1 ? "" : "s");
  const ago = (t) => { const s = Math.max(0, Math.floor(Date.now() / 1000 - t)); return s < 90 ? "just now" : s < 5400 ? Math.round(s / 60) + " min" : s < 129600 ? Math.round(s / 3600) + " h" : Math.round(s / 86400) + " days"; };
  const rate = (b) => { let i = 0; while (b >= 1000 && i < 4) { b /= 1000; i++; } return (b >= 100 || i === 0 ? Math.round(b) : b.toFixed(1)) + " " + ["b/s", "kb/s", "Mb/s", "Gb/s", "Tb/s"][i]; };

  let ui = null;                    // the page's elements, while it is shown
  let fitted = true;                // the window shows every gateway: it is kept so when the page changes size
  let view = null;                  // { x, y, k }: the middle of the window in units, pixels per unit; kept while the GUI is open
  let sites = [], unplaced = [], links = [], linksAt = 0, linksErr = "", ready = false, picked = null, hover = null;

  // ── what is where ──
  function gather(gws, rows, alerts) {
    const byName = new Map(rows.map((r) => [r.name, r])), open = new Map();
    // as on the gateway's own drawing: a device's open alerts, critical or warning, that nobody silenced
    for (const a of alerts) {
      if (a.closed || a.silenced_until || !String(a.rule).startsWith("device_") || (a.severity !== "critical" && a.severity !== "warning")) continue;
      const n = String(a.subject).split(" ")[0];
      if (!open.has(n)) open.set(n, []);
      open.get(n).push(a);
    }
    const flt = parseFilter(state.topoFilter);
    sites = []; unplaced = [];
    for (const g of gws) {
      const devs = [];
      for (const n of g.devices) {
        const r = byName.get(n);
        if (!r) continue;
        const text = [g.label, r.name, r.address, r.platform, platformName(r.platform), ...(r.tags || [])].join(" ").toLowerCase();
        if (!flt.empty && !flt.match((w) => hasWord(text, w))) continue;
        const st = NMS.statusOf(r), al = st === "off" ? [] : open.get(n) || [];
        devs.push({ name: n, st, down: st === "bad" || st === "orphan", alerts: al });
      }
      if (!flt.empty && !devs.length) continue;
      const s = { id: g.id, label: g.label, address: g.address || "", devs, bad: devs.filter((d) => d.alerts.length) };
      if (g.lat == null) unplaced.push(s); else sites.push(Object.assign(s, place(g.lat, g.lon)));
    }
  }
  // ok: no device in alert; alert: some are, all of them still up; bad: one of them is down
  const toneOf = (list) => (list.some((s) => s.bad.some((d) => d.down)) ? "bad" : list.some((s) => s.bad.length) ? "alert" : "ok");
  // a device on several gateways of one marker counts once
  const countOf = (list) => new Set(list.flatMap((s) => s.bad.map((d) => d.name))).size;
  const nameOf = (list) => (list.length <= 2 ? list.map((s) => s.label).join(" + ") : list[0].label + " + " + (list.length - 1) + " more");

  // ── the window on the world ──
  const size = () => ({ w: Math.max(200, ui.wrap.clientWidth), h: Math.max(200, ui.wrap.clientHeight) });
  const kMin = (s) => Math.max(s.w, s.h) / WORLD_MAP.size;
  function clampView(v, s) {
    const S = WORLD_MAP.size, k = Math.min(K_MAX, Math.max(kMin(s), v.k)), hw = s.w / 2 / k, hh = s.h / 2 / k;
    return { k, x: Math.min(S - hw, Math.max(hw, v.x)), y: Math.min(S - hh, Math.max(hh, v.y)) };
  }
  function fit(list) {
    const s = size(), S = WORLD_MAP.size;
    if (!list.length) return clampView({ x: S * 0.47, y: S * 0.4, k: 0 }, s);
    const xs = list.map((p) => p.x), ys = list.map((p) => p.y), x0 = Math.min(...xs), x1 = Math.max(...xs), y0 = Math.min(...ys), y1 = Math.max(...ys);
    const k = Math.min(K_ALONE, (s.w - 240) / Math.max(1, x1 - x0), (s.h - 160) / Math.max(1, y1 - y0));
    return clampView({ x: (x0 + x1) / 2, y: (y0 + y1) / 2, k }, s);
  }
  function zoomBy(f, px, py) {   // px, py: the point that stays where it is
    if (!view) return;
    const s = size(), dx = (px == null ? s.w / 2 : px) - s.w / 2, dy = (py == null ? s.h / 2 : py) - s.h / 2;
    const k = Math.min(K_MAX, Math.max(kMin(s), view.k * f));
    fitted = false;
    view = clampView({ k, x: view.x + dx / view.k - dx / k, y: view.y + dy / view.k - dy / k }, s);
    draw();
  }
  // the gateways that are too close to tell apart are one marker, wherever they are listed
  function markers() {
    const s = size(), at = (p) => ({ x: (p.x - view.x) * view.k + s.w / 2, y: (p.y - view.y) * view.k + s.h / 2 });
    const out = [];
    for (const p of sites) {
      const q = at(p), m = out.find((o) => Math.hypot(o.x - q.x, o.y - q.y) < JOIN);
      if (!m) { out.push({ ...q, list: [p] }); continue; }
      m.list.push(p);
      const mid = m.list.map(at);
      m.x = mid.reduce((a, b) => a + b.x, 0) / mid.length; m.y = mid.reduce((a, b) => a + b.y, 0) / mid.length;
    }
    for (const m of out) { m.key = m.list.map((p) => p.id).sort((a, b) => a - b).join(","); m.n = countOf(m.list); m.tone = toneOf(m.list); m.r = m.n > 99 ? 23 : 19; }
    return out;
  }
  // can these be told apart by zooming in?
  const splits = (list) => { let d = 0; for (const a of list) for (const b of list) d = Math.max(d, Math.hypot(a.x - b.x, a.y - b.y)); return d * K_MAX > JOIN * 1.2; };

  // ── drawing ──
  const RANK = { ok: 0, warn: 1, bad: 2 };
  function lines(ms) {
    const of = new Map();
    for (const m of ms) for (const p of m.list) of.set(p.id, m);
    const by = new Map();
    for (const l of links) {
      const a = of.get(l.a), b = of.get(l.b);
      if (!a || !b || a === b) continue;
      const flip = a.key > b.key, key = flip ? b.key + "|" + a.key : a.key + "|" + b.key;
      const e = by.get(key) || { key, a: flip ? b : a, b: flip ? a : b, states: [], parts: [] };
      e.states.push(l.state); e.parts.push(l);
      by.set(key, e);
    }
    return [...by.values()].map((e) => ({ ...e, state: e.states.every((s) => s === "bad") ? "bad" : e.states.some((s) => s !== "ok") ? "warn" : "ok" }))
      .sort((x, y) => RANK[x.state] - RANK[y.state]);   // what is down is drawn over the others
  }
  function curve(a, b) {   // bent to the north, more the longer it is
    const at = (t) => ({ x: (1 - t) * (1 - t) * a.x + 2 * t * (1 - t) * cx + t * t * b.x, y: (1 - t) * (1 - t) * a.y + 2 * t * (1 - t) * cy + t * t * b.y });
    const dx = b.x - a.x, dy = b.y - a.y, d = Math.hypot(dx, dy) || 1, lift = Math.min(90, d * 0.16), sg = dx >= 0 ? 1 : -1;
    const cx = (a.x + b.x) / 2 + sg * dy / d * lift, cy = (a.y + b.y) / 2 - sg * dx / d * lift;
    return { d: `M${a.x.toFixed(1)} ${a.y.toFixed(1)}Q${cx.toFixed(1)} ${cy.toFixed(1)} ${b.x.toFixed(1)} ${b.y.toFixed(1)}`, dots: Array.from({ length: Math.min(400, Math.ceil(d / 12)) }, (_, i, n = Math.min(400, Math.ceil(d / 12))) => at((i + 0.5) / n)) };
  }
  // the name goes right of the marker, or left, below or above where that is free: of lines too, if it can be
  function labels(ms, s, dots) {
    const taken = ms.map((m) => ({ x0: m.x - m.r - 4, x1: m.x + m.r + 4, y0: m.y - m.r - 4, y1: m.y + m.r + 4 }));
    for (const m of ms) {
      const w = nameOf(m.list).length * 7.4 + 4, g = m.r + 9;
      const at = [{ x: m.x + g, y: m.y + 4.5, an: "start", x0: m.x + g }, { x: m.x - g, y: m.y + 4.5, an: "end", x0: m.x - g - w }, { x: m.x, y: m.y + m.r + 20, an: "middle", x0: m.x - w / 2 }, { x: m.x, y: m.y - m.r - 11, an: "middle", x0: m.x - w / 2 }];
      const box = (p) => ({ x0: p.x0, x1: p.x0 + w, y0: p.y - 13, y1: p.y + 5 });
      const free = (b) => b.x0 > 2 && b.x1 < s.w - 2 && b.y0 > 2 && b.y1 < s.h - 2 && !taken.some((t) => b.x0 < t.x1 && b.x1 > t.x0 && b.y0 < t.y1 && b.y1 > t.y0);
      const clean = (b) => !dots.some((q) => q.x > b.x0 - 2 && q.x < b.x1 + 2 && q.y > b.y0 - 1 && q.y < b.y1 + 1);
      m.lab = at.find((p) => free(box(p)) && clean(box(p))) || at.find((p) => free(box(p))) || at[0];
      taken.push(box(m.lab));
    }
  }
  function draw() {
    if (!ui || !ready) return;
    const s = size();
    view = !view || fitted ? fit(sites) : clampView(view, s);
    ui.svg.setAttribute("viewBox", `0 0 ${s.w} ${s.h}`);
    ui.land.setAttribute("transform", `translate(${(s.w / 2 - view.x * view.k).toFixed(2)} ${(s.h / 2 - view.y * view.k).toFixed(2)}) scale(${view.k})`);
    ui.svg.classList.toggle("near", view.k > 0.3);   // the states' borders only when they can be told apart
    const ms = markers(), ls = lines(ms).map((l) => ({ ...l, path: curve(l.a, l.b) }));
    labels(ms, s, ls.flatMap((l) => l.path.dots));
    const focus = document.activeElement && ui.over.contains(document.activeElement) ? document.activeElement.dataset.key : null;
    clear(ui.over).append(
      ...ls.map((l) => {
        const p = l.path, key = "l" + l.key;
        return sv("g", { class: "sm-line st-" + l.state, onmouseenter: (e) => show(key, l, e), onmousemove: (e) => move(e), onmouseleave: () => hide(key) },
          sv("path", { d: p.d, class: "hit" }), sv("path", { d: p.d, class: "ln" }));
      }),
      ...ms.map((m) => {
        const key = "m" + m.key, name = nameOf(m.list);
        return sv("g", { class: "sm-mark st-" + m.tone + (picked === m.key ? " on" : "") + (m.list.length > 1 ? " many" : ""), "data-key": key, tabindex: "0", role: "button",
          "aria-label": name + ": " + (m.n ? plural(m.n, "device") + " in alert" : "no device in alert"),
          onmouseenter: (e) => show(key, m, e), onmousemove: (e) => move(e), onmouseleave: () => hide(key),
          onclick: () => { if (!ui.dragged) pick(m); }, onkeydown: (e) => { if (e.key === "Enter" || e.key === " ") { e.preventDefault(); pick(m); } },
          oncontextmenu: (e) => { hide(key); if (m.list.length === 1) rowMenu(menu(m.list[0]))(e); else e.preventDefault(); } },
          m.list.length > 1 ? sv("circle", { class: "ring", cx: m.x, cy: m.y, r: m.r + 4 }) : null,
          picked === m.key ? sv("circle", { class: "sel", cx: m.x, cy: m.y, r: m.r + (m.list.length > 1 ? 9 : 5) }) : null,
          sv("circle", { class: "dot", cx: m.x, cy: m.y, r: m.r }),
          m.n ? sv("text", { class: "num", x: m.x, y: m.y + 5, "text-anchor": "middle" }, m.n) : sv("path", { class: "tick", d: `M${m.x - 6} ${m.y + 0.5}l4 4 8.5-9` }),
          m.x < -m.r || m.y < -m.r || m.x > s.w + m.r || m.y > s.h + m.r ? null : sv("text", { class: "name", x: m.lab.x, y: m.lab.y, "text-anchor": m.lab.an }, name));
      }));
    if (focus) { const el = [...ui.over.querySelectorAll("[data-key]")].find((x) => x.dataset.key === focus); if (el) el.focus({ preventScroll: true }); }
    if (hover) {   // the card follows what it is about: new figures, or gone
      const t = ms.find((m) => "m" + m.key === hover.key) || ls.find((l) => "l" + l.key === hover.key);
      if (t) fillCard(t); else hide(hover.key);
    }
    const total = countOf([...sites, ...unplaced]);
    ui.sum.textContent = !sites.length && !unplaced.length ? "" : total ? plural(total, "device") + " in alert" : "No device in alert";
    ui.sum.className = "sm-sum" + (total ? " has" : "");
    ui.rest.classList.toggle("hidden", !unplaced.length);
    ui.rest.textContent = unplaced.length === 1 ? "1 gateway has no coordinates" : unplaced.length + " gateways have no coordinates";
    ui.none.classList.toggle("hidden", !!sites.length);
    ui.none.textContent = !parseFilter(state.topoFilter).empty ? "No device on the map matches the filter." : unplaced.length ? "No gateway has a place yet. Edit a gateway and give its address or its coordinates." : "No gateway yet.";
    ui.err.textContent = linksErr; ui.err.classList.toggle("hidden", !linksErr);
    panel();
  }

  // ── the card at the pointer ──
  function fillCard(t) {
    clear(ui.card);
    if (t.list) {
      const devs = [...new Map(t.list.flatMap((p) => p.devs).map((d) => [d.name, d])).values()], bad = devs.filter((d) => d.alerts.length);
      const down = bad.filter((d) => d.down).length;
      ui.card.append(...[h("div", { class: "sm-ct" }, h("strong", {}, nameOf(t.list)), h("span", { class: "muted" }, plural(devs.length, "device"))),
        t.list.length === 1 && t.list[0].address ? h("div", { class: "muted small" }, t.list[0].address) : null,
        h("div", { class: "sm-pills" }, down ? h("span", { class: "pill bad" }, down + " down") : null, bad.length - down ? h("span", { class: "pill sm-al" }, (bad.length - down) + " alert") : null,
          !bad.length ? h("span", { class: "pill ok" }, "none in alert") : null)].filter(Boolean));
      const ids = new Set(t.list.map((p) => p.id)), rows = [];
      for (const l of links) {
        const here = ids.has(l.a), there = ids.has(l.b);
        if (here === there) continue;
        const o = [...sites, ...unplaced].find((p) => p.id === (here ? l.b : l.a));
        if (!o) continue;
        const b = (l.a_bps || 0) + (l.b_bps || 0), has = l.a_bps != null || l.b_bps != null;
        rows.push([RANK[l.state], o.label, h("div", { class: "sm-to" }, h("span", { class: "muted" }, "To " + o.label), h("span", { class: "st-" + l.state }, (l.state === "ok" ? "up" : l.state === "bad" ? "down" : "partly down") + (has && l.state !== "bad" ? ", " + rate(b) : "")))]);
      }
      rows.sort((x, y) => y[0] - x[0] || x[1].localeCompare(y[1]));
      ui.card.append(...rows.slice(0, 8).map((r) => r[2]), rows.length > 8 ? h("div", { class: "muted small" }, "and " + (rows.length - 8) + " more") : "",
        h("div", { class: "sm-hint muted small" }, t.list.length > 1 && splits(t.list) ? "Click to zoom in" : "Click for the devices in alert"));
      return;
    }
    const ab = t.parts.flatMap((l) => l.lines || []).sort((x, y) => /: up$/.test(x) - /: up$/.test(y)), more = t.parts.reduce((n, l) => n + (l.more || 0), 0) + Math.max(0, ab.length - 8);
    ui.card.append(h("div", { class: "sm-ct" }, h("strong", {}, nameOf(t.a.list) + " – " + nameOf(t.b.list)), h("span", { class: "st-" + t.state }, t.state === "ok" ? "up" : t.state === "bad" ? "down" : "partly down")),
      ...ab.slice(0, 8).map((x) => h("div", { class: "sm-part small" + (/: up$/.test(x) ? " muted" : " st-bad") }, x)), more ? h("div", { class: "muted small" }, "and " + more + " more") : "");
  }
  function move(e) {
    if (!hover) return;
    const b = ui.wrap.getBoundingClientRect(), w = ui.card.offsetWidth, hh = ui.card.offsetHeight;
    let x = e.clientX - b.left + 18, y = e.clientY - b.top + 18;
    if (x + w > b.width - 8) x = e.clientX - b.left - w - 14;
    if (y + hh > b.height - 8) y = b.height - hh - 8;
    ui.card.style.left = Math.max(8, x) + "px"; ui.card.style.top = Math.max(8, y) + "px";
  }
  function show(key, t, e) { if (ui.drag) return; hover = { key }; fillCard(t); ui.card.classList.remove("hidden"); move(e); }
  function hide(key) { if (hover && hover.key === key) { hover = null; ui.card.classList.add("hidden"); } }

  // ── a click ──
  const go = (p, action) => { state.topo.gid = p.id; if (action) state.topo.action = action; selectTab("topology"); };
  const canEdit = () => !(state.session && state.session.read_only);
  const menu = (p) => [["Open the gateway", () => go(p)], ...(canEdit() ? [["Edit", () => go(p, "edit")]] : [])];
  function pick(m) {
    if (m.list.length > 1 && splits(m.list)) {
      const s = size(), xs = m.list.map((p) => p.x), ys = m.list.map((p) => p.y), w = Math.max(...xs) - Math.min(...xs), hh = Math.max(...ys) - Math.min(...ys);
      let d = Infinity;   // near enough that the two closest that can be told apart are
      for (const a of m.list) for (const b of m.list) { const q = Math.hypot(a.x - b.x, a.y - b.y); if (q * K_MAX > JOIN * 1.2) d = Math.min(d, q); }
      fitted = false;
      const k = Math.min((s.w - 240) / Math.max(1, w), (s.h - 160) / Math.max(1, hh), JOIN * 2 / d);
      view = clampView({ x: (Math.min(...xs) + Math.max(...xs)) / 2, y: (Math.min(...ys) + Math.max(...ys)) / 2, k: Math.max(k, view.k * 1.5) }, s);
      hover = null; ui.card.classList.add("hidden"); draw(); return;
    }
    picked = picked === m.key ? null : m.key;
    hover = null; ui.card.classList.add("hidden");
    draw();
  }
  let panelSig = "";
  function panel(force) {
    const rest = picked === "rest", list = rest ? unplaced : picked ? picked.split(",").map((id) => sites.find((p) => p.id === +id)).filter(Boolean) : [];
    if (!list.length) { if (picked) { picked = null; } ui.side.classList.add("hidden"); ui.box.classList.remove("open"); panelSig = ""; return; }
    const sig = JSON.stringify([picked, list.map((p) => [p.label, p.devs.length, p.bad.map((d) => [d.name, d.st, d.alerts.map((a) => [a.title, a.message, ago(a.opened)])])])]);
    ui.side.classList.remove("hidden");
    ui.box.classList.add("open");
    if (sig === panelSig && !force) return;
    panelSig = sig;
    const word = (d) => (d.down ? "Down" : d.alerts.map((a) => a.title || a.message).filter((x, i, l) => l.indexOf(x) === i).slice(0, 2).join(", "));
    const first = (d) => Math.min(...d.alerts.map((a) => a.opened || Infinity));
    clear(ui.side).append(
      h("header", {}, h("h2", {}, rest ? "No coordinates" : nameOf(list)),
        rest ? null : h("span", { class: "muted small" }, countOf(list) + " of " + plural(new Set(list.flatMap((p) => p.devs.map((d) => d.name))).size, "device") + " in alert"),
        h("button", { type: "button", class: "btn small", "aria-label": "Close", title: "Close", onclick: () => { picked = null; draw(); } }, "×")),
      h("div", { class: "sm-list" }, rest
        ? list.map((p) => h("button", { type: "button", class: "sm-dev", onclick: () => go(p, canEdit() ? "edit" : null) }, h("strong", {}, p.label), h("span", { class: "muted" }, p.bad.length ? plural(p.bad.length, "device") + " in alert" : canEdit() ? "Edit" : "")))
        : list.map((p) => [
          list.length > 1 ? h("h3", {}, p.label) : null,
          ...p.bad.slice().sort((a, b) => b.down - a.down || first(a) - first(b) || a.name.localeCompare(b.name, undefined, { numeric: true })).map((d) =>
            h("button", { type: "button", class: "sm-dev", title: d.alerts.map((a) => (a.title ? a.title + ": " : "") + a.message).join("\n"), onclick: () => NMS.open(d.name) },
              h("strong", {}, d.name), h("span", { class: d.down ? "st-bad" : "st-alert" }, word(d)), h("span", { class: "muted small" }, first(d) < Infinity ? ago(first(d)) : ""))),
          h("div", { class: "sm-ok muted small" }, !p.devs.length ? "No devices on this gateway." : p.bad.length ? (p.devs.length > p.bad.length ? "The other " + (p.devs.length - p.bad.length) + (p.devs.length - p.bad.length === 1 ? " has" : " have") + " no open alert." : "") : "No device in alert."),
          h("div", { class: "sm-links small" }, h("a", { href: "#topology", onclick: (e) => { e.preventDefault(); go(p); } }, "Open the gateway"),
            p.devs.length ? h("a", { href: "#devices", onclick: (e) => { e.preventDefault(); VIEWS.devices.all(p.label); } }, "All its devices") : null)])));
  }

  // ── the page ──
  function drag(e) {
    if (e.button !== 0 || !view) return;
    const x0 = e.clientX, y0 = e.clientY, v0 = view;
    ui.dragged = false; ui.held = true;
    const mv = (ev) => {
      if (!ui) return;
      if (!ui.drag && Math.hypot(ev.clientX - x0, ev.clientY - y0) < 4) return;
      if (!ui.drag) { ui.drag = ui.dragged = true; ui.wrap.classList.add("panning"); hover = null; ui.card.classList.add("hidden"); }
      fitted = false;
      view = clampView({ k: v0.k, x: v0.x - (ev.clientX - x0) / v0.k, y: v0.y - (ev.clientY - y0) / v0.k }, size());
      draw();
    };
    const up = () => {
      window.removeEventListener("pointermove", mv); window.removeEventListener("pointerup", up); window.removeEventListener("pointercancel", up);
      if (!ui) return;
      ui.drag = ui.held = false; ui.wrap.classList.remove("panning");
      setTimeout(() => { if (ui) ui.dragged = false; }, 0);   // the click that ends a drag is not a click on a marker
    };
    window.addEventListener("pointermove", mv); window.addEventListener("pointerup", up); window.addEventListener("pointercancel", up);
  }
  async function poll() {
    const mine = ui;
    if (!mine) return;
    if (Date.now() - linksAt > LINKS_EVERY) {   // not waited for: every node is asked, and the markers can be drawn before
      linksAt = Date.now();
      api("GET", "/api/nms/sitemap", undefined, true).then((r) => {
        const d = r.data || {}, n = (d.node_errors || []).length;
        links = d.links || [];
        linksErr = n ? plural(n, "node") + " did not answer: lines may be missing" : "";
        if (ui && !ui.held) draw();
      }).catch((e) => { if (e.message !== "unauthenticated") { linksErr = "The lines could not be read: " + e.message; if (ui && !ui.held) draw(); } });
    }
    const [, devs, al] = await Promise.all([gatewayDevices(), devicesList().then((r) => (r.data || {}).devices || []), alertsAll().catch(() => alertsAll.last)]);
    if (ui !== mine) return;
    kept = { devs, alerts: (al && al.alerts) || [] };
    ready = true;
    mine.wait.classList.add("hidden");
    regather();
  }
  let kept = null;
  function regather() {
    if (!ui || !kept) return;
    const map = gatewayDevices.map || {}, geo = gatewayDevices.geo || {};
    gather(Object.keys(map).map((id) => ({ id: +id, devices: map[id], ...geo[id] })).sort((a, b) => a.label.localeCompare(b.label, undefined, { numeric: true, sensitivity: "base" })), kept.devs, kept.alerts);
    if (!ui.held) draw();   // while a button is held down a new drawing would take the marker from under it
  }
  const btn = (text, label, fn) => h("button", { type: "button", class: "btn small", title: label, "aria-label": label, onclick: fn }, text);
  return {
    async mount(main) {
      ready = false; hover = null; picked = null; panelSig = ""; kept = null;
      gatewayDevices.at = 0; linksAt = 0;   // a place just saved is there at once
      const u = {
        land: null, over: sv("g"), svg: null, drag: false, dragged: false,
        card: h("div", { class: "sm-card hidden", role: "tooltip" }), side: h("section", { class: "sm-side hidden", "aria-label": "Devices in alert" }),
        sum: h("div", { class: "sm-sum" }), rest: h("button", { type: "button", class: "btn small sm-rest hidden", onclick: () => { picked = picked === "rest" ? null : "rest"; draw(); } }),
        none: h("div", { class: "sm-none hidden" }), err: h("div", { class: "sm-err muted small hidden" }), wait: h("div", { class: "sm-none" }, "Loading the map…"),
      };
      u.wrap = h("div", { class: "sm-wrap", onpointerdown: (e) => { if (!e.target.closest("button")) drag(e); } });
      u.box = h("div", { class: "sm-box" }, u.wrap, u.side);
      main.append(h("div", { class: "sm-page" }, u.box,
        h("div", { class: "cv-legend muted small" }, "Number: devices in alert ", h("span", { class: "dot st-ok" }), "none ", h("span", { class: "dot st-alert" }), "all still up ", h("span", { class: "dot st-bad" }), "some down")));
      state.onTopoFilter = regather;
      u.wrap.append(u.wait);
      try { await loadWorld(); } catch (e) { u.wait.textContent = e.message; return; }
      if (!u.wrap.isConnected) return;   // another page meanwhile
      u.land = sv("g", { class: "sm-land" }, sv("path", { class: "land", d: WORLD_MAP.land }), sv("path", { class: "states", d: WORLD_MAP.states }), sv("path", { class: "borders", d: WORLD_MAP.borders }));
      u.svg = sv("svg", { role: "group", "aria-label": "Map of the gateways" }, u.land, u.over);
      u.wrap.prepend(u.svg);
      u.wrap.append(h("div", { class: "sm-zoom" }, btn("+", "Zoom in", () => zoomBy(1.6)), btn("−", "Zoom out", () => zoomBy(1 / 1.6)), btn("Fit", "Show every gateway", () => { fitted = true; draw(); })), u.sum, u.rest, u.none, u.err, u.card);
      u.wrap.addEventListener("wheel", (e) => { e.preventDefault(); const b = u.wrap.getBoundingClientRect(); zoomBy(Math.exp(-Math.max(-60, Math.min(60, e.deltaMode ? e.deltaY * 20 : e.deltaY)) * 0.005), e.clientX - b.left, e.clientY - b.top); }, { passive: false });
      ui = u;
      u.watch = new ResizeObserver(() => { if (ui === u) draw(); });
      u.watch.observe(u.wrap);
      poll().catch((e) => { if (e && e.message !== "unauthenticated") u.wait.textContent = e.message; });
    },
    poll,
    leave() { if (ui && ui.watch) ui.watch.disconnect(); ui = null; },
  };
})();
