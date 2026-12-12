"use strict";
// InsightDirector web GUI: the Layer 2 and Layer 3 drawings of the Topology page.  The server works out who is linked to whom
// (/api/nms/map, nms/netmap.go); this file lays the boxes out, lets them be dragged, and exports the picture.

const NetMap = (() => {
  const SVGNS = "http://www.w3.org/2000/svg";
  const sv = (tag, attrs, ...kids) => {
    const el = document.createElementNS(SVGNS, tag);
    for (const [k, v] of Object.entries(attrs || {})) {
      if (v == null || v === false) continue;
      if (k.startsWith("on")) el.addEventListener(k.slice(2), v); else el.setAttribute(k, v);
    }
    for (const kid of kids.flat(Infinity)) if (kid != null) el.append(kid.nodeType ? kid : document.createTextNode(String(kid)));
    return el;
  };
  const W = 176, H = 46, HG = 26, VG = 100;          // a box, the room between neighbors and between levels
  const BW = 156, BH = 40, BHP = 54, BG = 10, PAD = 12;        // a box inside a group, and the group's padding
  const DS = 12, DP = 19;                            // a small square and the distance to the next
  const FOLD_AT = 4;                                 // more leaves than this under one box are drawn as a group of small squares
  const ROW_MAX = 1700;                              // unconnected parts wrap to a new row past this width
  const NETWORK = new Set(["ios", "iosxe", "nxos", "eos", "junos", "aoscx", "fortios", "panos", "snmp", "aci", "meraki", "bigip"]);

  const keep = {};                                   // per gateway and layer: the data, its time, the zoom, the scroll
  const open = new Set();                            // groups shown with their names
  let cur = null;                                    // { host, gid, layer, look, root, wrap, sig, drag }

  let measure = null;
  const fitText = (t, px, font) => {
    measure = measure || document.createElement("canvas").getContext("2d");
    measure.font = font;
    if (measure.measureText(t).width <= px) return t;
    let n = t.length;
    while (n > 1 && measure.measureText(t.slice(0, n) + "…").width > px) n--;
    return t.slice(0, n) + "…";
  };
  const shortPort = (p) => String(p || "").replace(/^TenGigabitEthernet/i, "Te").replace(/^TwoGigabitEthernet/i, "Tw").replace(/^TwentyFiveGigE/i, "Twe")
    .replace(/^FortyGigabitEthernet/i, "Fo").replace(/^HundredGigE/i, "Hu").replace(/^GigabitEthernet/i, "Gi").replace(/^FastEthernet/i, "Fa").replace(/^Port-channel/i, "Po");

  const store = (k, v) => {
    try {
      if (v === undefined) return JSON.parse(localStorage.getItem(k)) || {};
      if (v === null) localStorage.removeItem(k); else localStorage.setItem(k, JSON.stringify(v));
    } catch (e) { /* no storage: positions last until the page is left */ }
    return {};
  };
  const posKey = () => "indir.map." + cur.gid + "." + cur.layer;
  const state_ = () => keep[cur.gid + "." + cur.layer] || (keep[cur.gid + "." + cur.layer] = { data: null, at: 0, zoom: null, x: 0, y: 0, pos: null, busy: false });

  // ── what a node looks like ───────────────────────────────────────────
  function face(n) {
    const d = n.device ? cur.look(n.device) : null;
    const f = { id: n.id, n, kind: n.kind, name: n.name, sub: "", cls: "st-idle", border: "", tip: [n.name, ...(n.info || [])], net: false };
    if (n.kind === "device" || n.kind === "foreign") {
      if (d) { f.cls = "st-" + d.status; f.border = d.border; f.find = d.find; f.sub = d.address + " · " + d.platform; f.tip = [d.tip, ...(n.info || [])]; }
      f.net = NETWORK.has(n.platform);
      if (n.kind === "foreign") f.tip.push("A device of another gateway");
      if (n.as) f.sub = "AS " + n.as + " · " + (d ? d.address : "");
      if (n.stubs) f.tip.push(n.stubs === 1 ? "1 more subnet only this device is in" : n.stubs + " more subnets only this device is in");
    } else if (n.kind === "other") {
      f.sub = "not in the inventory"; f.tip.push("A neighbor that is not a device here");
    } else if (n.kind === "external") {
      f.cls = "st-paused"; f.sub = "routing neighbor, not polled"; f.net = true;
    } else if (n.kind === "internet") {
      f.cls = "internet"; f.net = true; f.tip = ["Internet: the devices directly connected to it are right below"];
    } else {                                           // a subnet
      f.cls = "subnet"; f.sub = (n.info || []).slice(1).join("  "); f.net = true;
      f.tip = ["Subnet " + (n.info || [n.name]).join(", ")];
    }
    return f;
  }
  const worse = (states) => (states.every((s) => s === "bad") ? "bad" : states.some((s) => s === "bad" || s === "warn") ? "warn" : "ok");
  const problem = (leaf) => leaf.f.cls !== "st-ok" || !!leaf.f.border || (leaf.link && leaf.link.state !== "ok" && leaf.link.state !== "idle");

  // ── the layout: trees hanging from the core of each connected part ──
  // The internet is at the top, with the devices directly connected to it right below (and providers' routing neighbors
  // beside it).  A part without it hangs from its core: the switch, router or firewall (or subnet) linked to the most others
  // of its kind; two cores of a redundant pair stand side by side.
  function plan(data) {
    const faces = new Map(data.nodes.map((n) => [n.id, face(n)]));
    const flt = parseFilter(state.topoFilter);
    for (const f of faces.values()) {
      const text = f.find || (f.name + " " + (f.n.info || []).join(" ")).toLowerCase();
      f.hit = flt.empty || flt.match((w) => text.includes(w));
      f.found = !flt.empty && f.hit;                   // a match is drawn with its name, also inside a group
    }
    const adj = new Map([...faces.keys()].map((id) => [id, []]));
    for (const l of data.links) { if (adj.has(l.a) && adj.has(l.b)) { adj.get(l.a).push({ to: l.b, l }); adj.get(l.b).push({ to: l.a, l }); } }
    const deg = (id) => adj.get(id).length;
    const coreness = new Map([...faces.keys()].map((id) => [id, faces.get(id).net ? adj.get(id).filter((e) => faces.get(e.to).net).length : 0]));
    const isNet = (id) => faces.get(id).kind === "internet";
    const publicAS = (f) => f.kind === "external" && f.n.as > 0 && !(f.n.as >= 64512 && f.n.as <= 65534) && !(f.n.as >= 4200000000);
    const rank = (a, b) => (isNet(b) - isNet(a)) || (faces.get(b).net - faces.get(a).net) || coreness.get(b) - coreness.get(a) || deg(b) - deg(a) ||
      faces.get(a).name.localeCompare(faces.get(b).name, undefined, { numeric: true });
    const seen = new Set(), roots = [], lone = [], treeLinks = new Set();
    for (const id of [...faces.keys()].sort(rank)) {
      if (seen.has(id)) continue;
      if (!deg(id)) { seen.add(id); lone.push({ f: faces.get(id) }); continue; }
      const part = new Set([id]);
      for (const n of part) for (const e of adj.get(n)) part.add(e.to);   // a Set visits what is added while it is walked
      const most = coreness.get(id);
      let top = most >= 3 ? [...part].filter((n) => coreness.get(n) === most).sort(rank).slice(0, 4) : [id];
      if (isNet(id)) {                                 // the internet, and the providers that speak routing with what is on it
        const edge = new Set(adj.get(id).map((e) => e.to));
        top = [id, ...[...part].filter((n) => publicAS(faces.get(n)) && adj.get(n).some((e) => edge.has(e.to)))];
      }
      const tops = top.map((n) => ({ f: faces.get(n), kids: [] }));
      for (const t of tops) seen.add(t.f.id);
      const q = [...tops];
      while (q.length) {
        const t = q.shift();
        for (const { to, l } of [...adj.get(t.f.id)].sort((a, b) => rank(a.to, b.to))) {
          if (seen.has(to)) continue;
          seen.add(to); treeLinks.add(l);
          const k = { f: faces.get(to), kids: [], link: l, leaf: deg(to) === 1 && !isNet(t.f.id) };   // what is on the internet keeps its box
          t.kids.push(k); q.push(k);
        }
      }
      roots.push(tops);
    }
    return { faces, roots, lone, extra: data.links.filter((l) => !treeLinks.has(l) && faces.has(l.a) && faces.has(l.b)) };
  }

  // the ports of an interface list as a line shows them: the first, and how many more; a bare MAC address (a port that names
  // itself so) stays in the tooltip
  const MACISH = /^([0-9a-f]{2}[:.-]?){5}[0-9a-f]{2}$|^([0-9a-f]{4}\.){2}[0-9a-f]{4}$/i;
  const portText = (ports) => { const t = shortPort((ports || [])[0]); return t && !MACISH.test(t) ? t + ((ports || []).length > 1 ? " +" + (ports.length - 1) : "") : ""; };
  // inside a group there is one line for all, so a named box says its own two ends: the parent's side first
  const portPair = (m) => {
    if (!m.link) return "";
    const childIsA = m.link.a === m.f.id;
    return [portText(childIsA ? m.link.b_ports : m.link.a_ports), portText(childIsA ? m.link.a_ports : m.link.b_ports)].filter(Boolean).join(" — ");
  };

  // a group of boxes hanging on one box (or the unconnected ones): small squares for the healthy, names on demand
  function block(id, title, members) {
    const shown = open.has(id);
    const byName = [...members].sort((a, b) => (problem(b) - problem(a)) || a.f.name.localeCompare(b.f.name, undefined, { numeric: true }));
    const folding = members.length > FOLD_AT;
    const boxes = shown || !folding ? byName : byName.filter((m) => problem(m) || m.f.found || m.f.net || m.f.kind === "other");
    const dots = byName.filter((m) => !boxes.includes(m));
    const cols = boxes.length ? Math.min(boxes.length, boxes.length > 12 ? 5 : boxes.length > 6 ? 4 : boxes.length > 2 ? 2 : boxes.length) : 0;
    const dcols = dots.length ? Math.min(dots.length, 14) : 0;
    const bw = cols ? cols * BW + (cols - 1) * BG : 0, dw = dcols ? dcols * DP - (DP - DS) : 0;
    const width = Math.max(bw, dw, 150) + 2 * PAD;
    const rows = cols ? Math.ceil(boxes.length / cols) : 0, drows = dcols ? Math.ceil(dots.length / dcols) : 0;
    const each = boxes.some((m) => portPair(m)) ? BHP : BH;   // a third line for the interfaces
    const bh = rows ? rows * each + (rows - 1) * BG : 0, dh = drows ? drows * DP - (DP - DS) : 0;
    const height = PAD + 18 + bh + (bh && dh ? BG + 2 : 0) + dh + PAD;
    return { isBlock: true, id, title, members, boxes, dots, cols, dcols, bw, dw, bh, each, width, height, folding, shown };
  }

  const total = (parts) => parts.reduce((s, p) => s + p.width, 0) + HG * Math.max(0, parts.length - 1);
  function partsOf(t) {
    // a switch or firewall keeps its own box; hosts and endpoints hanging on one box are grouped
    const groupable = (k) => k.leaf && !(k.f.net && k.f.kind !== "other");
    const leaves = t.kids.filter(groupable), inner = t.kids.filter((k) => !groupable(k));
    const parts = inner.map((k) => (size(k), k));
    if (leaves.length > 3) parts.push(block("blk:" + t.f.id, leaves.length + (t.f.kind === "subnet" ? " devices on it" : " on " + t.f.name), leaves));
    else parts.push(...leaves.map((k) => (size(k), k)));
    return parts;
  }
  function size(t) {
    t.parts = partsOf(t);
    t.width = Math.max(W, total(t.parts));
    return t;
  }
  function place(t, x, y, out) {
    out.boxes.push({ t, id: t.f.id, x: x + (t.width - W) / 2, y, w: W, h: H });
    below(t.parts, x + (t.width - total(t.parts)) / 2, y + H + VG, out);
  }
  function below(parts, px, y, out) {
    for (const p of parts) {
      if (p.isBlock) out.boxes.push({ t: p, id: p.id, x: px, y, w: p.width, h: p.height, parent: p.id.slice(4) });
      else place(p, px, y, out);
      px += p.width + HG;
    }
  }
  const depth = (t, y) => Math.max(y + H, ...t.parts.map((p) => (p.isBlock ? y + H + VG + p.height : depth(p, y + H + VG))));

  function layout(data) {
    const g = plan(data), out = { boxes: [], g };
    let x = 0, y = 0, rowH = 0;
    for (const tops of g.roots) {
      for (const t of tops) t.parts = partsOf(t);
      const parts = tops.flatMap((t) => t.parts);      // what hangs on any of the cores, in one row below them all
      const across = tops.length * W + (tops.length - 1) * HG * 3, width = Math.max(across, total(parts));
      if (x && x + width > ROW_MAX) { x = 0; y += rowH + VG; rowH = 0; }
      tops.forEach((t, i) => out.boxes.push({ t, id: t.f.id, x: x + (width - across) / 2 + i * (W + HG * 3), y, w: W, h: H }));
      below(parts, x + (width - total(parts)) / 2, y + H + VG, out);
      rowH = Math.max(rowH, H, ...parts.map((p) => (p.isBlock ? H + VG + p.height : depth(p, 0) + H + VG)));
      x += width + HG * 2;
    }
    if (g.lone.length) {
      const b = block("blk:lone", g.lone.length + (cur.layer === 2 ? " with no neighbor found" : " in no shared subnet"), g.lone);
      out.boxes.push({ t: b, id: b.id, x: 0, y: g.roots.length ? y + rowH + VG : 0, w: b.width, h: b.height });
    }
    return out;
  }

  // ── drawing ──────────────────────────────────────────────────────────
  function render(force) {
    if (!cur || !cur.host.isConnected || cur.drag) return;
    const st = state_();
    const bar = cur.root.querySelector(".map-info"), wrap = cur.wrap;
    if (!st.data) { wrap.replaceChildren(h("div", { class: "empty" }, st.error || "Loading…")); bar.textContent = ""; return; }
    const d = st.data;
    st.pos = st.pos || store(posKey());
    const looks = d.nodes.map((n) => (n.device ? cur.look(n.device) : null)).map((l) => l && [l.status, l.border, l.tip]);
    const sig = JSON.stringify([cur.gid, cur.layer, d.nodes, d.links, looks, state.topoFilter, [...open], st.pos, st.error]);
    if (!force && sig === cur.sig && wrap.querySelector("svg")) return;   // nothing changed: leave it, so a tooltip stays up
    cur.sig = sig;

    const lay = layout(d);
    const at = new Map();                              // node or group id → its rectangle, dragged offsets applied
    for (const b of lay.boxes) { const o = st.pos[b.id]; if (o) { b.x += o[0]; b.y += o[1]; } at.set(b.id, b); }
    const inBlock = new Map();                         // node id → the group that holds it
    for (const b of lay.boxes) if (b.t.isBlock) for (const m of b.t.members) inBlock.set(m.f.id, b);

    const lines = [], shapes = [], texts = [];
    const nameOf = (id) => lay.g.faces.get(id).name;
    const linkTip = (l) => {
      const out = [nameOf(l.a) + " — " + nameOf(l.b)];
      if (l.kind === "cable") (l.a_ports || []).forEach((p, i) => out.push((p || "?") + "  ↔  " + ((l.b_ports || [])[i] || "?")));
      out.push(...(l.info || []));
      if (l.state === "bad") out.push("Down"); else if (l.state === "warn") out.push("Partly down");
      return out.join("\n");
    };
    const openLink = (l) => () => {
      for (const [id, port] of [[l.a, (l.a_ports || [])[0]], [l.b, (l.b_ports || [])[0]]]) {
        const f = lay.g.faces.get(id);
        if (f.n.device && port) { VIEWS.devices.openAt(f.n.device, "Interfaces", port); return; }
      }
    };
    const edgeCls = (l, state_) => "edge" + (state_ === "bad" ? " down" : state_ === "warn" ? " warn" : "") + (l && l.kind === "session" ? " session" : "");
    const chip = (x, y, t) => texts.push(sv("text", { x, y: y + 4, class: "map-label", "text-anchor": "middle" }, t));

    const draws = [];                                  // [from rectangle, to rectangle, link, state, tooltip]
    for (const b of lay.boxes) if (b.t.isBlock && b.parent) draws.push([at.get(b.parent), b, null, worse(b.t.members.map((m) => m.link.state)), b.t.title]);
    for (const l of d.links) {
      const a = at.get(l.a), b = at.get(l.b);
      if (a && b) draws.push([a, b, l, l.state, linkTip(l)]);
    }
    for (const [a, b, l, ls, tip] of draws) {
      const [p, q] = a.y <= b.y ? [a, b] : [b, a];
      const level = q.y - p.y < p.h + 10;              // side by side: the line bows below so it does not run through boxes
      const x1 = p.x + p.w / 2, x2 = q.x + q.w / 2, y1 = level ? p.y + p.h : p.y + p.h, y2 = level ? q.y + q.h : q.y;
      const path = level ? `M${x1},${y1} Q${(x1 + x2) / 2},${Math.max(y1, y2) + 58} ${x2},${y2}` : `M${x1},${y1} L${x2},${y2}`;
      lines.push(sv("g", { class: l ? "link" : "", onclick: l && ((l.a_ports || []).length || (l.b_ports || []).length) ? openLink(l) : null },
        sv("title", {}, tip), sv("path", { d: path, class: edgeCls(l, ls) }), sv("path", { d: path, class: "hit" })));
      if (!l) continue;
      const along = (f) => (level ? { x: x1 + (x2 - x1) * f, y: Math.max(y1, y2) + 58 * 2 * f * (1 - f) } : { x: x1 + (x2 - x1) * f, y: y1 + (y2 - y1) * f });
      const flip = p !== at.get(l.a);
      const upper = portText(flip ? l.b_ports : l.a_ports), lower = portText(flip ? l.a_ports : l.b_ports);
      const mid = l.kind === "cable" ? "" : l.label;
      // the upper end's name sits far enough down that the labels of a fan of links do not run into each other
      const put = (t, f) => { if (t) { const m = along(f); chip(m.x, m.y, t); } };
      put(upper, level ? .14 : mid ? .3 : .56);
      put(mid, level ? .5 : .6);
      put(lower, .86);
    }

    const boxShape = (f, x, y, w, h_, dragId, link, ports) => {
      const cls = "shape map-node " + f.cls + f.border + (link && link.state === "bad" && !f.border ? " al-bad" : link && link.state === "warn" && !f.border ? " al-warn" : "") + (f.hit ? "" : " dim");
      const tip = [f.tip.join("\n"), link ? "\n" + linkTip(link) : ""].join("");
      const small = h_ < H || !!ports;
      return sv("g", { class: cls, "data-id": f.id, tabindex: "0", role: "button", "aria-label": f.name,
        onclick: () => { if (!cur.moved && f.n.device) NMS.open(f.n.device); },
        onkeydown: (e) => { if (e.key === "Enter" && f.n.device) NMS.open(f.n.device); },
        onpointerdown: dragId ? (e) => dragStart(e, dragId) : null },
        sv("title", {}, tip),
        sv("rect", { x, y, width: w, height: h_ }),
        sv("text", { x: x + w / 2, y: y + (f.sub ? (small ? 17 : 20) : h_ / 2 + 4), "text-anchor": "middle", class: "t1" }, fitText(f.name, w - 14, "600 13px system-ui, sans-serif")),
        f.sub ? sv("text", { x: x + w / 2, y: y + (small ? 32 : 36), "text-anchor": "middle", class: "t2" }, fitText(f.sub, w - 12, "400 11px system-ui, sans-serif")) : null,
        ports ? sv("text", { x: x + w / 2, y: y + 47, "text-anchor": "middle", class: "map-port" }, fitText(ports, w - 12, "600 11px monospace")) : null);
    };

    for (const b of lay.boxes) {
      const t = b.t;
      if (!t.isBlock) { shapes.push(boxShape(t.f, b.x, b.y, b.w, b.h, b.id)); continue; }
      const g = sv("g", { class: "map-group", "data-id": b.id });
      g.append(sv("rect", { x: b.x, y: b.y, width: b.w, height: b.h, class: "map-block", onpointerdown: (e) => dragStart(e, b.id) }),
        sv("text", { x: b.x + PAD, y: b.y + PAD + 8, class: "t2" }, fitText(t.title, b.w - 2 * PAD - (t.folding ? 80 : 0), "400 11px system-ui, sans-serif")));
      if (t.folding) {
        g.append(sv("text", { x: b.x + b.w - PAD, y: b.y + PAD + 8, "text-anchor": "end", class: "map-toggle", tabindex: "0", role: "button",
          onclick: () => { if (t.shown) open.delete(b.id); else open.add(b.id); render(); },
          onkeydown: (e) => { if (e.key === "Enter") { if (t.shown) open.delete(b.id); else open.add(b.id); render(); } } }, t.shown ? "fold" : "show names"));
      }
      const top = b.y + PAD + 18;
      t.boxes.forEach((m, i) => g.append(boxShape(m.f, b.x + (b.w - t.bw) / 2 + (i % t.cols) * (BW + BG), top + Math.floor(i / t.cols) * (t.each + BG), BW, t.each, null, m.link, portPair(m))));
      const dy = top + (t.bh ? t.bh + BG + 2 : 0);
      t.dots.forEach((m, i) => g.append(sv("g", { class: "shape dotsq " + m.f.cls + (m.f.hit ? "" : " dim"), tabindex: "0", role: "button", "aria-label": m.f.name,
        onclick: () => { if (m.f.n.device) NMS.open(m.f.n.device); },
        onkeydown: (e) => { if (e.key === "Enter" && m.f.n.device) NMS.open(m.f.n.device); } },
        sv("title", {}, m.f.tip.join("\n") + (m.link ? "\n\n" + linkTip(m.link) : "")),
        sv("rect", { x: b.x + (b.w - t.dw) / 2 + (i % t.dcols) * DP, y: dy + Math.floor(i / t.dcols) * DP, width: DS, height: DS }))));
      shapes.push(g);
    }

    const info = [d.nodes.length + (d.nodes.length === 1 ? " box" : " boxes"), d.links.length + (d.links.length === 1 ? " link" : " links")];
    if ((d.no_data || []).length) info.push(d.no_data.length + " not polled yet");
    if ((d.node_errors || []).length) info.push(d.node_errors.length + " node" + (d.node_errors.length === 1 ? "" : "s") + " did not answer");
    if (st.error) info.push("not refreshed: " + st.error);
    bar.textContent = info.join(" · ");
    bar.title = [(d.no_data || []).length ? "Not polled yet: " + d.no_data.join(", ") : "", ...(d.node_errors || []).map((e) => (e.node || "") + " " + (e.error || ""))].filter(Boolean).join("\n");

    if (!lay.boxes.length) { wrap.replaceChildren(h("div", { class: "empty" }, "This gateway has no devices yet. Add them under Devices.")); return; }
    // as wide to the left of the laid-out drawing's middle as to the right: dragging a box out does not shift the rest
    const moved = (b) => (st.pos[b.id] || [0, 0]);
    const mid = (Math.min(...lay.boxes.map((b) => b.x - moved(b)[0])) + Math.max(...lay.boxes.map((b) => b.x - moved(b)[0] + b.w))) / 2;
    const half = Math.max(...lay.boxes.map((b) => Math.max(mid - b.x, b.x + b.w - mid))) + 24;
    const minX = mid - half, minY = Math.min(...lay.boxes.map((b) => Math.min(b.y, b.y - moved(b)[1]))) - 16;
    const vw = 2 * half, vh = Math.max(...lay.boxes.map((b) => b.y + b.h)) + 66 - minY;
    const svg = sv("svg", { class: "cv map", viewBox: `${minX} ${minY} ${vw} ${vh}`, width: vw, height: vh, role: "group", "aria-label": "Layer " + cur.layer + " diagram" }, lines, shapes, texts);
    // to the width, and to the height the window leaves it, but never so small that names cannot be read (then it scrolls)
    const room = () => window.innerHeight - 14 * parseFloat(getComputedStyle(document.documentElement).fontSize);
    const fitScale = () => Math.max(.65, Math.min(1, (wrap.clientWidth || vw) / vw, room() / vh));
    cur.size = () => { const s = st.zoom || fitScale(); svg.style.width = Math.round(vw * s) + "px"; svg.style.height = Math.round(vh * s) + "px"; };
    const x = wrap.scrollLeft || st.x, y = wrap.scrollTop || st.y;
    cur.size();
    wrap.replaceChildren(svg);
    wrap.scrollLeft = x; wrap.scrollTop = y;
    cur.view = { w: vw, svg };
  }

  // ── moving things ────────────────────────────────────────────────────
  function dragStart(e, id) {
    if (e.button !== 0 || cur.drag) return;
    e.stopPropagation();
    const st = state_(), svg = cur.view.svg, scale = svg.getBoundingClientRect().width / cur.view.w || 1;
    const x0 = e.clientX, y0 = e.clientY, was = st.pos[id] || [0, 0];
    cur.moved = false;
    const shape = e.currentTarget.closest("[data-id]");
    const move = (ev) => {
      const dx = ev.clientX - x0, dy = ev.clientY - y0;
      if (!cur.moved && Math.hypot(dx, dy) < 5) return;
      cur.moved = true; cur.drag = true;
      shape.setAttribute("transform", `translate(${dx / scale},${dy / scale})`);
    };
    const end = (ev) => {
      window.removeEventListener("pointermove", move); window.removeEventListener("pointerup", end); window.removeEventListener("pointercancel", end);
      if (!cur.drag) return;
      cur.drag = false;
      st.zoom = scale;
      st.pos[id] = [was[0] + Math.round((ev.clientX - x0) / scale), was[1] + Math.round((ev.clientY - y0) / scale)];
      store(posKey(), st.pos);
      render(true);
      setTimeout(() => { if (cur) cur.moved = false; }, 0);
    };
    window.addEventListener("pointermove", move); window.addEventListener("pointerup", end); window.addEventListener("pointercancel", end);
  }

  function pan(e) {
    const wrap = cur.wrap, t = e.target;
    if (e.button !== 0 || !(t === wrap || t.tagName.toLowerCase() === "svg")) return;
    const x0 = e.clientX, y0 = e.clientY, l = wrap.scrollLeft, tp = wrap.scrollTop;
    const move = (ev) => { wrap.classList.add("panning"); wrap.scrollLeft = l - (ev.clientX - x0); wrap.scrollTop = tp - (ev.clientY - y0); };
    const end = () => { window.removeEventListener("pointermove", move); window.removeEventListener("pointerup", end); wrap.classList.remove("panning"); };
    window.addEventListener("pointermove", move); window.addEventListener("pointerup", end);
  }

  function zoom(e) {
    if (!cur.view) return;
    e.preventDefault();
    const st = state_(), wrap = cur.wrap, svg = cur.view.svg;
    const r0 = svg.getBoundingClientRect(), s0 = r0.width / cur.view.w || 1;
    const unit = e.deltaMode === 1 ? 16 : e.deltaMode === 2 ? 100 : 1;
    const s1 = Math.max(.2, Math.min(3, s0 * Math.exp(-e.deltaY * unit * 0.0015)));
    const ux = (e.clientX - r0.left) / s0, uy = (e.clientY - r0.top) / s0;
    st.zoom = s1; cur.size();
    const r1 = svg.getBoundingClientRect();
    wrap.scrollLeft += r1.left + ux * s1 - e.clientX;
    wrap.scrollTop += r1.top + uy * s1 - e.clientY;
  }

  // the picture as a file of its own: the styles the page gives it are written into it
  function exportSVG() {
    const svg = cur && cur.wrap.querySelector("svg");
    if (!svg) return;
    const copy = svg.cloneNode(true);
    const from = [svg, ...svg.querySelectorAll("*")], to = [copy, ...copy.querySelectorAll("*")];
    const props = ["fill", "stroke", "stroke-width", "stroke-dasharray", "stroke-opacity", "stroke-linejoin", "paint-order", "opacity", "font-family", "font-size", "font-weight", "rx", "ry"];
    from.forEach((el, i) => {
      if (el.tagName === "title" || el === svg) return;
      const cs = getComputedStyle(el);
      for (const p of props) to[i].style.setProperty(p, cs.getPropertyValue(p));
    });
    copy.querySelectorAll(".map-toggle").forEach((el) => el.remove());
    const [x, y, w, ht] = svg.getAttribute("viewBox").split(" ").map(Number);
    copy.setAttribute("width", w); copy.setAttribute("height", ht); copy.removeAttribute("style");
    const bg = sv("rect", { x, y, width: w, height: ht });
    bg.style.fill = getComputedStyle(cur.root.closest(".cv-card")).backgroundColor;
    copy.insertBefore(bg, copy.firstChild);
    const url = URL.createObjectURL(new Blob([new XMLSerializer().serializeToString(copy)], { type: "image/svg+xml" }));
    const a = h("a", { href: url, download: "layer" + cur.layer + "-gateway" + cur.gid + ".svg" });
    document.body.append(a); a.click(); a.remove();
    setTimeout(() => URL.revokeObjectURL(url), 1000);
  }

  async function fetchMap(st, gid, layer) {
    if (st.busy) return;
    st.busy = true;
    try {
      const r = await api("GET", "/api/nms/map?gateway=" + gid + "&layer=" + layer, undefined, true);
      st.data = r.data; st.error = ""; st.at = Date.now();
    } catch (ex) {
      st.error = ex.message; st.at = Date.now();
    } finally { st.busy = false; }
    if (cur && cur.gid === gid && cur.layer === layer) render();
  }

  return {
    // show draws layer 2 or 3 of a gateway into host; called again on every poll and change of the page.
    show(host, gid, layer, look) {
      if (!cur || cur.host !== host || cur.gid !== gid || cur.layer !== layer || !host.contains(cur.root)) {
        const wrap = h("div", { class: "map-wrap", onpointerdown: (e) => pan(e) });
        wrap.addEventListener("wheel", zoom, { passive: false });
        wrap.addEventListener("scroll", () => { if (cur && cur.wrap === wrap) { const s = state_(); s.x = wrap.scrollLeft; s.y = wrap.scrollTop; } });
        const root = h("div", { class: "map-root" },
          h("div", { class: "map-bar" }, h("span", { class: "map-info muted small" }),
            h("button", { type: "button", class: "btn small", title: "Fit the drawing to the window again (or use the mouse wheel to zoom)", onclick: () => { state_().zoom = null; if (cur.size) cur.size(); } }, "Fit"),
            h("button", { type: "button", class: "btn small", title: "Forget where boxes were dragged to (kept in this browser)", onclick: () => { const s = state_(); s.pos = {}; s.zoom = null; open.clear(); store(posKey(), null); render(true); } }, "Reset layout"),
            h("button", { type: "button", class: "btn small", onclick: exportSVG }, "Export SVG")),
          wrap);
        clear(host); host.append(root);
        cur = { host, gid, layer, look, root, wrap, sig: "", drag: false, moved: false };
        wrap.scrollLeft = 0;
      }
      cur.look = look;
      const st = state_();
      render();
      if (Date.now() - st.at > 30000) fetchMap(st, gid, layer);
    },
    leave() { cur = null; },
  };
})();
