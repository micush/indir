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
  const W = 176, H = 46, HG = 26;                    // a box, and the room between neighbors
  let VG = 100;                                      // the room between levels: more where the lines also say their traffic
  const BW = 156, BH = 40, BHP = 54, BG = 10, PAD = 12;        // a box inside a group, and the group's padding
  const DS = 12, DP = 19;                            // a small square and the distance to the next
  const FOLD_AT = 4;                                 // more leaves than this in a group are drawn as small squares
  const CABLED_MAX = 16;                             // Layer 2: up to this many on one switch each keep their own box and line
  const ROW_MAX = 1700;                              // unconnected parts wrap to a new row past this width
  const NETWORK = new Set(["ios", "iosxe", "nxos", "eos", "junos", "aoscx", "fortios", "panos", "snmp", "aci", "meraki", "bigip", "fortiap"]);

  const keep = {};                                   // per gateway and layer: the data, its time, the zoom, the scroll
  const open = new Set();                            // groups shown with their names
  let openAll = false;                               // the DrawIO file has every device by name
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
  // the port as a line shows it; a bare MAC address (a port that names itself so) stays in the tooltip
  const MACISH = /^([0-9a-f]{2}[:.-]?){5}[0-9a-f]{2}$|^([0-9a-f]{4}\.){2}[0-9a-f]{4}$/i;
  const portText = (ports) => { const t = shortPort((ports || [])[0]); return t && !MACISH.test(t) ? t : ""; };
  // inside a group there is one line for all, so a named box says its own two ends, one row a link: the parent's side first
  const portRows = (m) => (m.link ? m.link.links.map((l) => {
    const childIsA = l.a === m.f.id;
    return [[portText(childIsA ? l.b_ports : l.a_ports), portText(childIsA ? l.a_ports : l.b_ports)].filter(Boolean).join(" — "), rates(l, childIsA)];
  }).flat().filter(Boolean) : []);

  const worse = (states) => (states.every((s) => s === "bad") ? "bad" : states.some((s) => s === "bad" || s === "warn") ? "warn" : "ok");

  // ── how full a link is (Layer 2) ──
  // bits per second, short: 2.4G, 412M, 6.2M, 80k
  const bits = (v) => (v >= 1e9 ? (v / 1e9).toFixed(1).replace(/\.0$/, "") + "G" : v >= 1e7 ? Math.round(v / 1e6) + "M" : v >= 1e6 ? (v / 1e6).toFixed(1).replace(/\.0$/, "") + "M" : v >= 1e3 ? Math.round(v / 1e3) + "k" : "0");
  // the colour of a line: none of them means a state (red, yellow and green do)
  const USE = [[1, "u0", "under 1%", "#8b94a5"], [10, "u1", "1–10%", "#4f7fe0"], [40, "u2", "10–40%", "#1fa5bd"], [70, "u3", "40–70%", "#9a62e8"], [Infinity, "u4", "over 70%", "#e246b4"]];
  const useLevel = (l) => {
    const u = l && l.use;
    if (!u || l.state !== "ok" || (u.down_pct == null && u.up_pct == null)) return null;   // a line with a problem keeps its state's colour
    const p = Math.max(u.down_pct || 0, u.up_pct || 0);
    return USE.find((x) => p < x[0]);
  };
  const rates = (l, flip) => (l.use ? bits(flip ? l.use.up : l.use.down) + " / " + bits(flip ? l.use.down : l.use.up) : "");
  const pct = (v) => (v == null ? "" : " (" + (v > 0 && v < 1 ? "<1" : Math.round(v)) + "%)");

  // what a line writes: the interface at each end, and in the middle its traffic (down / up as drawn), or a subnet above its
  // routing protocols
  const midRows = (l, flip) => (l.kind === "cable" || l.kind === "internet" ? (l.use ? [rates(l, flip)] : []) : l.label ? l.label.split(" · ") : []);
  const PORT_FONT = "600 11px monospace";
  const textWidth = (t) => { measure = measure || document.createElement("canvas").getContext("2d"); measure.font = PORT_FONT; return measure.measureText(t).width; };
  // every link is a line; those between the same two boxes run side by side, a label's width apart
  function pairUp(links, has) {
    const pairs = new Map();
    for (const l of links) {
      if (!has(l.a) || !has(l.b)) continue;
      const k = JSON.stringify([l.a, l.b].sort());
      if (!pairs.has(k)) pairs.set(k, { a: l.a, b: l.b, links: [] });
      pairs.get(k).links.push(l);
    }
    const order = (l) => portText(l.a_ports) + " " + portText(l.b_ports) + " " + (l.label || "");
    for (const p of pairs.values()) {
      p.links.sort((x, y) => order(x).localeCompare(order(y), undefined, { numeric: true }));
      p.state = p.links.length === 1 ? p.links[0].state : worse(p.links.map((l) => l.state));
      const texts = p.links.flatMap((l) => [portText(l.a_ports), portText(l.b_ports), ...midRows(l)]);
      p.pitch = Math.max(40, ...texts.map((t) => textWidth(t) + 12));
    }
    return [...pairs.values()];
  }
  const room_ = (p) => (p && p.links.length > 1 ? p.links.length * p.pitch + 16 : 0);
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
      f.hit = flt.empty || flt.match((w) => hasWord(text, w));
      f.found = !flt.empty && f.hit;                   // a match is drawn with its name, also inside a group
    }
    const adj = new Map([...faces.keys()].map((id) => [id, []]));
    const pairs = pairUp(data.links, (id) => faces.has(id));
    for (const l of pairs) { adj.get(l.a).push({ to: l.b, l }); adj.get(l.b).push({ to: l.a, l }); }
    const deg = (id) => adj.get(id).length;
    const coreness = new Map([...faces.keys()].map((id) => [id, faces.get(id).net ? adj.get(id).filter((e) => faces.get(e.to).net).length : 0]));
    const isNet = (id) => faces.get(id).kind === "internet";
    const publicAS = (f) => f.kind === "external" && f.n.as > 0 && !(f.n.as >= 64512 && f.n.as <= 65534) && !(f.n.as >= 4200000000);
    const rank = (a, b) => (isNet(b) - isNet(a)) || (faces.get(b).net - faces.get(a).net) || coreness.get(b) - coreness.get(a) || deg(b) - deg(a) ||
      faces.get(a).name.localeCompare(faces.get(b).name, undefined, { numeric: true });
    const seen = new Set(), roots = [], lone = [], treeLinks = new Set();
    for (const id of [...faces.keys()].sort(rank)) {
      if (seen.has(id)) continue;
      if (!deg(id)) { seen.add(id); lone.push(id); continue; }   // linked to nothing: not drawn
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
    return { faces, roots, lone, pairs, extra: pairs.filter((l) => !treeLinks.has(l)) };
  }

  // a group of boxes hanging on one box: small squares for the healthy, names on demand
  function block(id, title, members) {
    const shown = openAll || open.has(id);
    const byName = [...members].sort((a, b) => (problem(b) - problem(a)) || a.f.name.localeCompare(b.f.name, undefined, { numeric: true }));
    const folding = members.length > FOLD_AT;
    const boxes = shown || !folding ? byName : byName.filter((m) => problem(m) || m.f.found || m.f.net || m.f.kind === "other");
    const dots = byName.filter((m) => !boxes.includes(m));
    const cols = boxes.length ? Math.min(boxes.length, boxes.length > 12 ? 5 : boxes.length > 6 ? 4 : boxes.length > 2 ? 2 : boxes.length) : 0;
    const dcols = dots.length ? Math.min(dots.length, 14) : 0;
    const bw = cols ? cols * BW + (cols - 1) * BG : 0, dw = dcols ? dcols * DP - (DP - DS) : 0;
    const width = Math.max(bw, dw, 150) + 2 * PAD;
    const rows = cols ? Math.ceil(boxes.length / cols) : 0, drows = dcols ? Math.ceil(dots.length / dcols) : 0;
    const most = Math.max(0, ...boxes.map((m) => portRows(m).length));
    const each = most ? BHP + (most - 1) * 13 : BH;          // a line more for each link's interfaces
    const bh = rows ? rows * each + (rows - 1) * BG : 0, dh = drows ? drows * DP - (DP - DS) : 0;
    const height = PAD + 18 + bh + (bh && dh ? BG + 2 : 0) + dh + PAD;
    return { isBlock: true, id, title, members, boxes, dots, cols, dcols, bw, dw, bh, each, width, height, folding, shown };
  }

  const total = (parts) => parts.reduce((s, p) => s + p.width, 0) + HG * Math.max(0, parts.length - 1);
  // the port of the box above that a child is cabled to
  const portOn = (k) => portText(k.link.links[0].a === k.f.id ? k.link.links[0].b_ports : k.link.links[0].a_ports);
  function partsOf(t) {
    // a switch or firewall keeps its own box; hosts and endpoints hanging on one box are grouped.  On Layer 2 what is cabled to
    // a switch, router or firewall (an access point, a phone, a server) is each on its own port: it gets its own box and line.
    const groupable = (k) => k.leaf && !(k.f.net && k.f.kind !== "other");
    const leaves = t.kids.filter(groupable), inner = t.kids.filter((k) => !groupable(k));
    const parts = inner.map((k) => (size(k), k));
    const cabled = cur.layer === 2 && t.f.net && leaves.length <= CABLED_MAX;
    if (cabled) leaves.sort((a, b) => portOn(a).localeCompare(portOn(b), undefined, { numeric: true }));
    if (leaves.length > 3 && !cabled) parts.push(block("blk:" + t.f.id, leaves.length + (t.f.kind === "subnet" ? " devices on it" : " on " + t.f.name), leaves));
    else parts.push(...leaves.map((k) => (size(k), k)));
    return parts;
  }
  // a box is wide enough for the lines side by side that end on it
  let extraOf = new Map();
  const boxWidth = (t) => Math.max(W, room_(t.link), ...t.parts.filter((p) => !p.isBlock).map((p) => room_(p.link)), ...(extraOf.get(t.f.id) || []).map(room_));
  function size(t) {
    t.parts = partsOf(t);
    span(t);
    return t;
  }
  // where a box stands in its stretch of the row (boxX), how wide it is (w), and where what hangs on it begins (shift)
  function span(t) {
    const need = boxWidth(t);
    let px = 0, lo = Infinity, hi = -Infinity;
    for (const p of t.parts) {
      const mid = px + (p.isBlock ? p.width / 2 : p.boxX + p.w / 2);
      const half = p.isBlock ? 40 : Math.max(40, room_(p.link) / 2 + 8);
      lo = Math.min(lo, mid - half); hi = Math.max(hi, mid + half);
      px += p.width + HG;
    }
    const all = total(t.parts);
    t.w = t.parts.length ? Math.max(need, hi - lo) : need;
    const x = t.parts.length ? (lo + hi - t.w) / 2 : 0, left = Math.min(0, x);
    t.shift = -left; t.boxX = x - left;
    t.width = Math.max(all, x + t.w) - left;
  }
  function place(t, x, y, out) {
    out.boxes.push({ t, id: t.f.id, x: x + t.boxX, y, w: t.w, h: H });
    below(t.parts, x + t.shift, y + H + VG, out);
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
    VG = data.links.some((l) => l.use) ? 132 : 100;
    extraOf = new Map();
    for (const p of g.extra) for (const id of [p.a, p.b]) extraOf.set(id, [...(extraOf.get(id) || []), p]);
    let x = 0, y = 0, rowH = 0;
    for (const tops of g.roots) {
      let width, deepest;
      if (tops.length === 1) {
        const t = size(tops[0]);
        width = t.width;
        if (x && x + width > ROW_MAX) { x = 0; y += rowH + VG; rowH = 0; }
        place(t, x, y, out);
        deepest = depth(t, 0);
      } else {                                           // cores side by side: what hangs on any of them in one row below
        for (const t of tops) { t.parts = partsOf(t); t.w = boxWidth(t); }
        const parts = tops.flatMap((t) => t.parts);
        const across = total(tops.map((t) => ({ width: t.w }))) + (tops.length - 1) * HG * 2;
        width = Math.max(across, total(parts));
        if (x && x + width > ROW_MAX) { x = 0; y += rowH + VG; rowH = 0; }
        let tx = x + (width - across) / 2;
        for (const t of tops) { out.boxes.push({ t, id: t.f.id, x: tx, y, w: t.w, h: H }); tx += t.w + HG * 3; }
        below(parts, x + (width - total(parts)) / 2, y + H + VG, out);
        deepest = Math.max(H, ...parts.map((p) => (p.isBlock ? H + VG + p.height : depth(p, 0) + H + VG)));
      }
      rowH = Math.max(rowH, deepest);
      x += width + HG * 2;
    }
    return out;
  }

  // ── large maps ───────────────────────────────────────────────────────
  // Past this, one drawing of everything cannot be read.  The map then shows the switches and firewalls (the overview), and a
  // click on one shows it with all that is linked to it, a row each.
  const BIG_LINES = 60, BIG_WIDTH = 2600;
  const PER_ROW = 8, OW = 168, OGAP = 40;            // the overview: boxes in a row, their width and the room between
  const ROW = 46, NW = 230, CW = 230, SPAN = 380;    // one device's view: a row, a neighbor's and the middle box, a line
  const isBig = (lay) => {
    const lines = lay.boxes.filter((b) => b.t.isBlock).length + lay.g.pairs.reduce((s, p) => s + p.links.length, 0);
    const width = lay.boxes.length ? Math.max(...lay.boxes.map((b) => b.x + b.w)) - Math.min(...lay.boxes.map((b) => b.x)) : 0;
    return lines > BIG_LINES || width > BIG_WIDTH;
  };
  const neighborsOf = (g) => {
    const adj = new Map([...g.faces.keys()].map((id) => [id, new Set()]));
    for (const p of g.pairs) { adj.get(p.a).add(p.b); adj.get(p.b).add(p.a); }
    return adj;
  };
  const infra = (f) => f.net && f.kind !== "other";
  const byName = (a, b) => a.localeCompare(b, undefined, { numeric: true });

  // what the overview keeps: the internet, switches, routers, firewalls, and the subnets two of those are in
  function mainOnes(g, adj) {
    const kept = new Set([...g.faces.keys()].filter((id) => adj.get(id).size && infra(g.faces.get(id)) && g.faces.get(id).kind !== "subnet"));
    for (const [id, f] of g.faces) if (f.kind === "subnet" && [...adj.get(id)].filter((n) => kept.has(n)).length > 1) kept.add(id);
    // one of them that is joined to the rest only through something else keeps that too
    for (const id of [...kept]) {
      if ([...adj.get(id)].some((n) => kept.has(n))) continue;
      for (const via of adj.get(id)) if ([...adj.get(via)].some((n) => n !== id && kept.has(n))) kept.add(via);
    }
    return kept;
  }

  // switches and firewalls in rows, by how many links they are from the top; every link is a line, without text
  function overview(d, g, adj, kept) {
    const name = (id) => g.faces.get(id).name;
    const near = new Map([...kept].map((id) => [id, [...adj.get(id)].filter((n) => kept.has(n))]));
    const order = [...kept].sort((a, b) => near.get(b).length - near.get(a).length || byName(name(a), name(b)));
    const depthOf = new Map();
    for (const start of [...order.filter((id) => g.faces.get(id).kind === "internet"), ...order]) {
      if (depthOf.has(start)) continue;
      // with no internet above them, the cores (the most linked) stand at the top together
      const most = near.get(start).length;
      const tops = g.faces.get(start).kind === "internet" || most < 3 ? [start] : order.filter((id) => !depthOf.has(id) && near.get(id).length >= most * .7).slice(0, 4);
      for (const id of tops) depthOf.set(id, 0);
      const q = [...tops];
      while (q.length) {
        const id = q.shift();
        for (const n of near.get(id)) if (!depthOf.has(n)) { depthOf.set(n, depthOf.get(id) + 1); q.push(n); }
      }
    }
    const tiers = [];
    for (const [id, k] of depthOf) (tiers[k] = tiers[k] || []).push(id);

    const boxes = [], placed = new Map();
    let y = 0;
    for (const tier of tiers.filter(Boolean)) {
      const pull = (id) => { const xs = near.get(id).filter((n) => placed.has(n)).map((n) => placed.get(n)); return xs.length ? xs.reduce((a, b) => a + b, 0) / xs.length : 0; };
      tier.sort((a, b) => pull(a) - pull(b) || byName(name(a), name(b)));
      const rows = Math.ceil(tier.length / PER_ROW), per = Math.ceil(tier.length / rows);
      for (let r = 0; r < rows; r++) {
        const part = tier.slice(r * per, (r + 1) * per), wide = part.length * (OW + OGAP) - OGAP;
        part.forEach((id, i) => {
          const f = g.faces.get(id);
          const hidden = [...adj.get(id)].filter((n) => !kept.has(n)).map((n) => g.faces.get(n));
          const found = hidden.filter((n) => n.found);
          const face_ = Object.assign({}, f, {
            sub: hidden.length ? [f.kind === "device" ? f.sub.split(" · ")[0] : "", hidden.length + " on it"].filter(Boolean).join(" · ") : f.sub,
            hit: f.hit || found.length > 0,
            tip: found.length ? [...f.tip, "Matches on it: " + found.slice(0, 8).map((n) => n.name).join(", ")] : f.tip,
          });
          const x = -wide / 2 + i * (OW + OGAP) + (r % 2 ? (OW + OGAP) / 2 : 0);
          boxes.push({ t: { f: face_ }, id: "o:" + id, node: id, x, y, w: OW, h: H, drag: true, go: () => focus(id) });
          placed.set(id, x + OW / 2);
        });
        y += H + (r + 1 < rows ? 56 : VG);
      }
    }

    const wiring = (at) => {
      const runs = [];
      for (const pr of g.pairs) {
        const a = at.get("o:" + pr.a), b = at.get("o:" + pr.b);
        if (!a || !b) continue;
        pr.links.forEach((l, i) => {
          const [p, q] = a.y <= b.y ? [a, b] : [b, a];
          runs.push({ p, q, l, state: l.state, off: (i - (pr.links.length - 1) / 2) * Math.min(6, 60 / pr.links.length), level: q.y - p.y < p.h + 10 });
        });
      }
      // the ends spread along a box's edge in the order of where the lines go, so that they can be told apart
      const ends_ = new Map();
      const add = (box, run, key, other) => { const k = box.id + key; if (!ends_.has(k)) ends_.set(k, { box, list: [] }); ends_.get(k).list.push({ run, key, to: other.x + other.w / 2 + run.off }); };
      for (const r of runs) if (!r.level) { add(r.p, r, "x1", r.q); add(r.q, r, "x2", r.p); }
      for (const { box, list } of ends_.values()) {
        list.sort((a, b) => a.to - b.to);
        const step = Math.min(14, (box.w - 20) / Math.max(1, list.length - 1));
        list.forEach((e, i) => { e.run[e.key] = box.x + box.w / 2 + (i - (list.length - 1) / 2) * step; });
      }
      let lowest = 0;
      const wires = runs.map((r) => {
        const { p, q, level } = r;
        const x1 = level ? p.x + p.w / 2 + r.off : r.x1, x2 = level ? q.x + q.w / 2 + r.off : r.x2, y1 = p.y + p.h, y2 = level ? q.y + q.h : q.y;
        const cy = Math.max(y1, y2) + 44 + r.off;
        if (level) lowest = Math.max(lowest, (Math.max(y1, y2) + cy) / 2 + 14);
        return { p, q, l: r.l, block: null, state: r.state, level, x1, y1, x2, y2, cx: (x1 + x2) / 2, cy, labels: [] };
      });
      return { wires, lowest };
    };
    return { g, boxes, wiring, overview: true, info: kept.size + " of " + (d.nodes.length - g.lone.length) + " boxes" };
  }

  // one device and what is linked to it: switches and firewalls on the left, everything else on the right, a row a link
  function around(d, g, adj, id) {
    const f = g.faces.get(id), sides = [new Map(), new Map()];
    let count = 0, traffic = false;
    for (const l of d.links) {
      const other = l.a === id ? l.b : l.b === id ? l.a : null;
      if (other == null || !g.faces.has(other)) continue;
      const side = sides[infra(g.faces.get(other)) ? 0 : 1];
      if (!side.has(other)) side.set(other, []);
      side.get(other).push(l);
      count++; traffic = traffic || !!l.use;
    }
    const mine = (l) => portText(l.a === id ? l.a_ports : l.b_ports), theirs = (l) => portText(l.a === id ? l.b_ports : l.a_ports);
    const rows = sides.map((side) => [...side].map(([other, links]) => ({ other, links: links.sort((a, b) => byName(mine(a), mine(b))) }))
      .sort((a, b) => byName(mine(a.links[0]), mine(b.links[0])) || byName(g.faces.get(a.other).name, g.faces.get(b.other).name)));
    const height = Math.max(1, ...sides.map((side) => [...side.values()].reduce((s, l) => s + l.length, 0))) * ROW - 6;
    const middle = { t: { f }, id: "f:" + id, node: id, x: 0, y: 0, w: CW, h: height, go: f.n.device ? () => NMS.open(f.n.device) : null };
    const boxes = [middle], wires = [], heads = [];
    rows.forEach((list, side) => {
      const left = side === 0;
      let y = 0;
      for (const row of list) {
        const nf = g.faces.get(row.other), h_ = row.links.length * ROW - 6;
        const x = left ? -SPAN - NW : CW + SPAN;
        // one with more behind it opens its own view, another the device's page
        const go = adj.get(row.other).size > 1 ? () => focus(row.other) : nf.n.device ? () => NMS.open(nf.n.device) : null;
        const box = { t: { f: nf }, id: "f:" + row.other, node: row.other, x, y, w: NW, h: h_, go };
        boxes.push(box);
        row.links.forEach((l, i) => {
          const ly = y + i * ROW + (ROW - 6) / 2, near = left ? 0 : CW, far = left ? -SPAN : CW + SPAN, dir = left ? -1 : 1;
          const w = { p: middle, q: box, l, block: null, state: l.state, level: false, across: true, x1: near, y1: ly, x2: far, y2: ly, labels: [] };
          const put = (text, x_) => { if (text) w.labels.push({ text, f: Math.abs(x_ - near) / SPAN, dy: 0, x: x_, y: ly - 9 }); };
          const a = mine(l), b = theirs(l);
          if (a) put(a, near + dir * (10 + textWidth(a) / 2));
          put(l.kind === "cable" || l.kind === "internet" ? rates(l, l.a !== id) : (l.label || "").split(" · ").join("  "), near + dir * SPAN / 2);
          if (b) put(b, far - dir * (10 + textWidth(b) / 2));
          wires.push(w);
        });
        y += h_ + 6;
      }
      if (list.length && traffic) heads.push({ text: "out / in", x: left ? -SPAN / 2 : CW + SPAN / 2, y: -10 });
    });
    return { g, boxes, heads, wiring: () => ({ wires, lowest: 0 }), focus: id, info: f.name + " · " + count + (count === 1 ? " link" : " links") };
  }

  // shows one device's view, or the overview again (null)
  function focus(id) {
    const st = state_();
    st.focus = id; st.zoom = null; st.x = 0; st.y = 0;
    cur.wrap.scrollLeft = 0; cur.wrap.scrollTop = 0;
    render(true);
    cur.wrap.scrollLeft = 0; cur.wrap.scrollTop = 0;
  }

  // the boxes where they are drawn: laid out, then moved by what was dragged
  function arrange(d, st) {
    let lay = layout(d);
    const at = new Map();                              // node or group id → its rectangle
    if (isBig(lay)) {
      const g = lay.g, adj = neighborsOf(g);
      if (st.focus && g.faces.has(st.focus) && adj.get(st.focus).size) lay = around(d, g, adj, st.focus);
      else {
        const kept = mainOnes(g, adj);
        if (kept.size > 1) lay = overview(d, g, adj, kept);
      }
    }
    for (const b of lay.boxes) { const o = st.pos[b.id]; if (o) { b.x += o[0]; b.y += o[1]; } at.set(b.id, b); }
    return { lay, at };
  }
  // where the i-th named box of a group stands
  const memberAt = (b, i) => ({ x: b.x + (b.w - b.t.bw) / 2 + (i % b.t.cols) * (BW + BG), y: b.y + PAD + 18 + Math.floor(i / b.t.cols) * (b.t.each + BG), w: BW, h: b.t.each });
  // Where each line leaves the upper box and meets the lower one.  It drops straight down where the upper box reaches that far.
  // Lines into one box from several stand in the order of those, and lines out of one box in the order of where they go, so
  // that they do not cross.
  function spread(runs) {
    const mid = (b) => b.x + b.w / 2;
    const by = (key) => {
      const m = new Map();
      for (const r of runs) if (!r.level) { if (!m.has(key(r))) m.set(key(r), []); m.get(key(r)).push(r); }
      return [...m.values()];
    };
    for (const into of by((r) => r.q)) {               // the lower ends
      const from = [...new Set(into.map((r) => r.p))].sort((a, b) => mid(a) - mid(b));
      const wide = from.map((p) => into.filter((r) => r.p === p)).map((g) => ({ g, w: g.length * (g[0].pitch || 40) }));
      let x = mid(into[0].q) - wide.reduce((s, v) => s + v.w, 0) / 2;
      for (const v of wide) {
        const centre = wide.length === 1 ? mid(into[0].q) : x + v.w / 2;
        for (const r of v.g) r.x2 = centre + r.off;
        x += v.w;
      }
    }
    for (const out of by((r) => r.p)) {                // the upper ends: straight above the lower one, else as near as the box allows
      const p = out[0].p, left = p.x + 12, right = p.x + p.w - 12;
      out.sort((a, b) => a.x2 - b.x2);
      const gap = Math.min(16, (right - left) / Math.max(1, out.length - 1));
      for (const r of out) r.x1 = Math.max(left, Math.min(right, r.x2));
      out.forEach((r, i) => { if (i) r.x1 = Math.max(r.x1, out[i - 1].x1 + gap); });
      for (let i = out.length - 1; i >= 0; i--) out[i].x1 = Math.min(out[i].x1, i === out.length - 1 ? right : out[i + 1].x1 - gap);
    }
  }
  // the lines: from which box to which, their ends, and what is written where on them (f is how far along)
  function route(lay, at) {
    if (lay.wiring) return lay.wiring(at);             // a large map's views lead their own lines
    const draws = [];                                  // [from rectangle, to rectangle, link or null, group, state, offset, place in its bundle]
    for (const b of lay.boxes) if (b.t.isBlock && b.parent) draws.push([at.get(b.parent), b, null, b.t, worse(b.t.members.map((m) => m.link.state)), 0, 0, 0]);
    for (const pr of lay.g.pairs) {
      const a = at.get(pr.a), b = at.get(pr.b);
      if (a && b) pr.links.forEach((l, i) => draws.push([a, b, l, null, l.state, (i - (pr.links.length - 1) / 2) * pr.pitch, i, pr.pitch]));
    }
    let lowest = 0;                                    // how far down the bowed lines reach
    const runs = draws.map(([a, b, l, block_, state_, off, nth, pitch]) => {
      const [p, q] = a.y <= b.y ? [a, b] : [b, a];
      const level = q.y - p.y < p.h + 10;              // side by side: the line bows below so it does not run through boxes
      return { p, q, l, block: block_, state: state_, off, nth, pitch, level };
    });
    spread(runs);
    const wires = runs.map((r) => {
      const { p, q, l, level, nth } = r;
      const bow = 58 + nth * 56;
      const x1 = level ? p.x + p.w / 2 : r.x1, x2 = level ? q.x + q.w / 2 : r.x2, y1 = p.y + p.h, y2 = level ? q.y + q.h : q.y;
      const w = { p, q, l, block: r.block, state: r.state, level, x1, y1, x2, y2, cx: (x1 + x2) / 2, cy: Math.max(y1, y2) + bow, labels: [] };
      if (level) lowest = Math.max(lowest, Math.max(y1, y2) + bow / 2 + 14);
      if (!l) return w;
      const along = (f) => (level ? { x: x1 + (x2 - x1) * f, y: Math.max(y1, y2) + bow * 2 * f * (1 - f) } : { x: x1 + (x2 - x1) * f, y: y1 + (y2 - y1) * f });
      const flip = p !== at.get(l.a);
      const upper = portText(flip ? l.b_ports : l.a_ports), lower = portText(flip ? l.a_ports : l.b_ports);
      const mid = midRows(l, flip);
      // the upper end's name sits far enough down that the labels of a fan of links do not run into each other
      const put = (text, f, dy) => { if (text) { const m = along(f); w.labels.push({ text, f, dy: dy || 0, x: m.x, y: m.y + (dy || 0) }); } };
      // lines that fan out of one box are still close at the start: with traffic figures the names sit further down
      const traffic = !!l.use;
      put(upper, level ? .14 : traffic ? .46 : mid.length ? .26 : .56);
      mid.forEach((t, i) => put(t, level ? .5 : traffic ? .68 : .57, (i - (mid.length - 1) / 2) * 13));
      put(lower, traffic ? .9 : .87);
      return w;
    });
    return { wires, lowest };
  }

  // ── boxes hidden by hand ──
  // "Show hidden ▸" with a row a box, for the right-click menus; nothing while none is hidden
  function showItems() {
    const list = cur.edit ? cur.edit.list() : [];
    if (!list.length) return [];
    const one = (x) => [x.name || x.id, () => cur.edit.save(cur.edit.list().filter((y) => y.id !== x.id))];
    return [["Show hidden", [...list.slice().sort((a, b) => byName(a.name || a.id, b.name || b.id)).map(one), ...(list.length > 1 ? [["Show all", () => cur.edit.save([])]] : [])]]];
  }
  const boxMenu = (f) => (cur.edit ? (e) => rowMenu([["Hide from map", () => cur.edit.save([...cur.edit.list().filter((x) => x.id !== f.id), { id: f.id, name: f.name }])], ...showItems()])(e) : null);
  // a right-click beside the boxes
  function paperMenu(e) {
    const items = showItems();
    if (items.length && !e.defaultPrevented) rowMenu(items)(e);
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
    const sig = JSON.stringify([cur.gid, cur.layer, d.nodes, d.links, looks, state.topoFilter, [...open], st.pos, st.error, st.focus]);
    if (!force && sig === cur.sig && wrap.querySelector("svg")) return;   // nothing changed: leave it, so a tooltip stays up
    cur.sig = sig;

    const { lay, at } = arrange(d, st);

    const lines = [], shapes = [], texts = [];
    const nameOf = (id) => lay.g.faces.get(id).name;
    const linkTip = (l) => {
      const out = [nameOf(l.a) + " — " + nameOf(l.b)];
      if (l.kind === "cable") (l.a_ports || []).forEach((p, i) => out.push((p || "?") + "  ↔  " + ((l.b_ports || [])[i] || "?")));
      if (l.use) out.push(nameOf(l.a) + " → " + nameOf(l.b) + ": " + bits(l.use.down) + "b/s" + pct(l.use.down_pct), nameOf(l.b) + " → " + nameOf(l.a) + ": " + bits(l.use.up) + "b/s" + pct(l.use.up_pct));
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
    const edgeCls = (l, state_) => "edge" + (state_ === "bad" ? " down" : state_ === "warn" ? " warn" : "") + (l && l.kind === "session" ? " session" : "") + (useLevel(l) ? " " + useLevel(l)[1] : "");
    const chip = (x, y, t) => texts.push(sv("text", { x, y: y + 4, class: "map-label", "text-anchor": "middle" }, t));

    const { wires, lowest } = route(lay, at);
    for (const w of wires) {
      const l = w.l, tip = l ? linkTip(l) : w.block.title;
      const path = w.level ? `M${w.x1},${w.y1} Q${w.cx},${w.cy} ${w.x2},${w.y2}` : `M${w.x1},${w.y1} L${w.x2},${w.y2}`;
      lines.push(sv("g", { class: l ? "link" : "", "data-a": lay.overview ? l.a : null, "data-b": lay.overview ? l.b : null, onclick: l && ((l.a_ports || []).length || (l.b_ports || []).length) ? openLink(l) : null },
        sv("title", {}, tip), sv("path", { d: path, class: edgeCls(l, w.state) }), sv("path", { d: path, class: "hit" })));
      for (const t of w.labels) chip(t.x, t.y, t.text);
    }

    const boxShape = (f, x, y, w, h_, dragId, link, ports = [], go = f.n.device ? () => NMS.open(f.n.device) : null) => {
      const cls = "shape map-node " + f.cls + f.border + (link && link.state === "bad" && !f.border ? " al-bad" : link && link.state === "warn" && !f.border ? " al-warn" : "") + (f.hit ? "" : " dim");
      const tip = [f.tip.join("\n"), ...(link ? link.links.map((l) => "\n\n" + linkTip(l)) : [])].join("");
      const small = h_ < H || ports.length > 0;
      return sv("g", { class: cls, "data-id": f.id, tabindex: "0", role: "button", "aria-label": f.name,
        onclick: () => { if (!cur.moved && go) go(); },
        onkeydown: (e) => { if (e.key === "Enter" && go) go(); },
        onpointerdown: dragId ? (e) => dragStart(e, dragId) : null,
        oncontextmenu: boxMenu(f) },
        sv("title", {}, tip),
        sv("rect", { x, y, width: w, height: h_ }),
        sv("text", { x: x + w / 2, y: y + (f.sub ? (small ? 17 : 20) : h_ / 2 + 4), "text-anchor": "middle", class: "t1" }, fitText(f.name, w - 14, "600 13px system-ui, sans-serif")),
        f.sub ? sv("text", { x: x + w / 2, y: y + (small ? 32 : 36), "text-anchor": "middle", class: "t2" }, fitText(f.sub, w - 12, "400 11px system-ui, sans-serif")) : null,
        ports.map((t, i) => sv("text", { x: x + w / 2, y: y + 47 + i * 13, "text-anchor": "middle", class: "map-port" }, fitText(t, w - 12, PORT_FONT))));
    };

    for (const b of lay.boxes) {
      const t = b.t;
      if (!t.isBlock) {
        const box = lay.wiring ? boxShape(t.f, b.x, b.y, b.w, b.h, b.drag ? b.id : null, null, [], b.go) : boxShape(t.f, b.x, b.y, b.w, b.h, b.id);
        if (lay.overview) {                            // pointing at a box leaves only its own lines bright
          const light = (on) => {
            const svg = box.ownerSVGElement;
            svg.classList.toggle("pointing", on);
            for (const el of svg.querySelectorAll("g.link")) el.classList.toggle("lit", on && (el.dataset.a === b.node || el.dataset.b === b.node));
          };
          box.addEventListener("mouseenter", () => light(true)); box.addEventListener("mouseleave", () => light(false));
        }
        shapes.push(box); continue;
      }
      const g = sv("g", { class: "map-group", "data-id": b.id });
      g.append(sv("rect", { x: b.x, y: b.y, width: b.w, height: b.h, class: "map-block", onpointerdown: (e) => dragStart(e, b.id) }),
        sv("text", { x: b.x + PAD, y: b.y + PAD + 8, class: "t2" }, fitText(t.title, b.w - 2 * PAD - (t.folding ? 80 : 0), "400 11px system-ui, sans-serif")));
      if (t.folding) {
        g.append(sv("text", { x: b.x + b.w - PAD, y: b.y + PAD + 8, "text-anchor": "end", class: "map-toggle", tabindex: "0", role: "button",
          onclick: () => { if (t.shown) open.delete(b.id); else open.add(b.id); render(); },
          onkeydown: (e) => { if (e.key === "Enter") { if (t.shown) open.delete(b.id); else open.add(b.id); render(); } } }, t.shown ? "fold" : "show names"));
      }
      const top = b.y + PAD + 18;
      t.boxes.forEach((m, i) => { const q = memberAt(b, i); g.append(boxShape(m.f, q.x, q.y, q.w, q.h, null, m.link, portRows(m))); });
      const dy = top + (t.bh ? t.bh + BG + 2 : 0);
      t.dots.forEach((m, i) => g.append(sv("g", { class: "shape dotsq " + m.f.cls + (m.f.hit ? "" : " dim"), tabindex: "0", role: "button", "aria-label": m.f.name,
        oncontextmenu: boxMenu(m.f),
        onclick: () => { if (m.f.n.device) NMS.open(m.f.n.device); },
        onkeydown: (e) => { if (e.key === "Enter" && m.f.n.device) NMS.open(m.f.n.device); } },
        sv("title", {}, m.f.tip.join("\n") + (m.link ? m.link.links.map((l) => "\n\n" + linkTip(l)).join("") : "")),
        sv("rect", { x: b.x + (b.w - t.dw) / 2 + (i % t.dcols) * DP, y: dy + Math.floor(i / t.dcols) * DP, width: DS, height: DS }))));
      shapes.push(g);
    }

    for (const t of lay.heads || []) texts.push(sv("text", { x: t.x, y: t.y, class: "t2", "text-anchor": "middle" }, t.text));
    cur.root.querySelector(".map-back").classList.toggle("hidden", !lay.focus);

    // the key to the colours, while some line has one
    cur.key.replaceChildren(...(d.links.some((l) => useLevel(l)) ? USE.map((u) => h("span", { class: "map-swatch " + u[1] }, u[2])) : []));

    const drawn = d.nodes.length - lay.g.lone.length;
    const info = [drawn + (drawn === 1 ? " box" : " boxes"), d.links.length + (d.links.length === 1 ? " link" : " links")];
    if ((d.no_data || []).length) info.push(d.no_data.length + " not polled yet");
    if ((d.node_errors || []).length) info.push(d.node_errors.length + " node" + (d.node_errors.length === 1 ? "" : "s") + " did not answer");
    if (st.error) info.push("not refreshed: " + st.error);
    if (lay.info) info.splice(0, 2, lay.info);
    bar.textContent = info.join(" · ");
    bar.title = [(d.no_data || []).length ? "Not polled yet: " + d.no_data.join(", ") : "", ...(d.node_errors || []).map((e) => (e.node || "") + " " + (e.error || ""))].filter(Boolean).join("\n");

    if (!lay.boxes.length) { wrap.replaceChildren(h("div", { class: "empty" }, d.nodes.length ? "Nothing is linked yet." : "This gateway has no devices yet. Add them under Devices.")); return; }
    // as wide to the left of the laid-out drawing's middle as to the right: dragging a box out does not shift the rest
    const moved = (b) => (st.pos[b.id] || [0, 0]);
    const mid = (Math.min(...lay.boxes.map((b) => b.x - moved(b)[0])) + Math.max(...lay.boxes.map((b) => b.x - moved(b)[0] + b.w))) / 2;
    const half = Math.max(...lay.boxes.map((b) => Math.max(mid - b.x, b.x + b.w - mid))) + 24;
    const minX = mid - half, minY = Math.min(...lay.boxes.map((b) => Math.min(b.y, b.y - moved(b)[1]))) - (lay.heads && lay.heads.length ? 28 : 16);
    const vw = 2 * half, vh = Math.max(lowest, ...lay.boxes.map((b) => b.y + b.h)) + 30 - minY;
    const svg = sv("svg", { class: "cv map", viewBox: `${minX} ${minY} ${vw} ${vh}`, width: vw, height: vh, role: "group", "aria-label": "Layer " + cur.layer + " diagram" }, lines, shapes, texts);
    // to the width, and to the height the window leaves it, but never so small that names cannot be read (then it scrolls)
    const room = () => window.innerHeight - 14 * parseFloat(getComputedStyle(document.documentElement).fontSize);
    const fitScale = () => Math.max(.65, Math.min(1, (wrap.clientWidth || vw) / vw, lay.focus ? 1 : room() / vh));   // one device's rows scroll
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

  function save(name, type, text) {
    const url = URL.createObjectURL(new Blob([text], { type }));
    const a = h("a", { href: url, download: name });
    document.body.append(a); a.click(); a.remove();
    setTimeout(() => URL.revokeObjectURL(url), 1000);
  }

  // the map as a draw.io (diagrams.net) diagram, to edit there: every device by name (groups opened), lines joined to their
  // boxes so that they follow when one is moved, and the interface names as labels of their lines
  const DIO = { "st-ok": "fillColor=#d5e8d4;strokeColor=#82b366;", "st-warn": "fillColor=#fff2cc;strokeColor=#d6b656;", "st-bad": "fillColor=#f8cecc;strokeColor=#b85450;",
    "st-idle": "fillColor=#f5f5f5;strokeColor=#666666;", "st-paused": "fillColor=#ffffff;strokeColor=#666666;dashed=1;",
    subnet: "fillColor=#dae8fc;strokeColor=#6c8ebf;arcSize=50;", internet: "shape=cloud;fillColor=#dae8fc;strokeColor=#6c8ebf;" };
  function exportDrawIO() {
    const st = cur && state_();
    if (!st || !st.data) return;
    openAll = true;
    let lay, at;
    try { ({ lay, at } = arrange(st.data, st)); } finally { openAll = false; }
    if (!lay.boxes.length) return;
    const { wires } = route(lay, at);
    const dx = 20 - Math.min(...lay.boxes.map((b) => b.x)), dy = 20 - Math.min(...lay.boxes.map((b) => b.y));

    const doc = document.implementation.createDocument(null, "mxfile");
    const add = (parent, tag, attrs) => {
      const el = doc.createElement(tag);
      for (const [k, v] of Object.entries(attrs || {})) el.setAttribute(k, v);
      parent.appendChild(el);
      return el;
    };
    doc.documentElement.setAttribute("host", "InsightDirector");
    const model = add(add(doc.documentElement, "diagram", { id: "layer" + cur.layer, name: "Layer " + cur.layer }), "mxGraphModel", { grid: "1", gridSize: "10" });
    const root = add(model, "root");
    add(root, "mxCell", { id: "0" });
    add(root, "mxCell", { id: "1", parent: "0" });
    let n = 1;
    const cell = (attrs, geo) => {
      const id = "c" + ++n;
      const c = add(root, "mxCell", { id, ...attrs });
      return { id, geo: add(c, "mxGeometry", { ...geo, as: "geometry" }) };
    };
    const vertex = (value, style, x, y, w, h_, parent) => cell({ value, style, vertex: "1", parent: parent || "1" },
      { x: Math.round(x), y: Math.round(y), width: Math.round(w), height: Math.round(h_) }).id;
    const device = (f, x, y, w, h_, ports, parent) => {
      let look = DIO[f.cls] || (f.n.kind === "external" ? DIO["st-paused"] : "fillColor=#ffffff;strokeColor=#666666;");
      if (f.border.includes("al-bad")) look += "strokeColor=#b85450;strokeWidth=2;";
      else if (f.border.includes("al-warn")) look += "strokeColor=#d6b656;strokeWidth=2;";
      return vertex([f.name, f.sub, ...ports].filter(Boolean).join("\n"), "rounded=1;whiteSpace=wrap;html=0;fontSize=11;fontColor=#000000;" + look, x, y, w, h_, parent);
    };

    const ids = new Map();                             // node or group id → its cell
    for (const b of lay.boxes) {
      const t = b.t;
      if (!t.isBlock) { ids.set(b.id, device(t.f, b.x + dx, b.y + dy, b.w, b.h, [])); continue; }
      const group = vertex(t.title, "html=0;fillColor=none;strokeColor=#999999;verticalAlign=top;align=left;spacingLeft=8;fontSize=11;container=1;collapsible=0;", b.x + dx, b.y + dy, b.w, b.h);
      ids.set(b.id, group);
      t.boxes.forEach((m, i) => { const q = memberAt(b, i); device(m.f, q.x - b.x, q.y - b.y, q.w, q.h, portRows(m), group); });
    }
    const share = (x, box) => Math.round(Math.max(0, Math.min(1, (x - box.x) / box.w)) * 1000) / 1000;
    for (const w of wires) {
      const down = (y, box) => Math.round(Math.max(0, Math.min(1, (y - box.y) / box.h)) * 1000) / 1000;
      const ends_ = w.across ? [share(w.x1, w.p), down(w.y1, w.p), share(w.x2, w.q), down(w.y2, w.q)] : [share(w.x1, w.p), 1, share(w.x2, w.q), w.level ? 1 : 0];
      let style = "endArrow=none;html=0;fontSize=10;exitX=" + ends_[0] + ";exitY=" + ends_[1] + ";exitDx=0;exitDy=0;entryX=" + ends_[2] + ";entryY=" + ends_[3] + ";entryDx=0;entryDy=0;";
      const use = useLevel(w.l);
      style += w.state === "bad" ? "strokeColor=#b85450;" : w.state === "warn" ? "strokeColor=#d6b656;" : use ? "strokeColor=" + use[3] + ";strokeWidth=2;" : "strokeColor=#666666;";
      if (w.l && w.l.kind === "session") style += "dashed=1;";
      if (w.level) style += "curved=1;";
      const edge = cell({ value: "", style, edge: "1", parent: "1", source: ids.get(w.p.id), target: ids.get(w.q.id) }, { relative: "1" });
      if (w.level) add(add(edge.geo, "Array", { as: "points" }), "mxPoint", { x: Math.round(w.cx + dx), y: Math.round(w.cy + dy) });
      for (const t of w.labels) {
        const label = add(root, "mxCell", { id: "c" + ++n, value: t.text, style: "edgeLabel;html=0;align=center;verticalAlign=middle;resizable=0;points=[];fontSize=10;", vertex: "1", connectable: "0", parent: edge.id });
        const geo = add(label, "mxGeometry", { x: Math.round((2 * t.f - 1) * 100) / 100, relative: "1", as: "geometry" });
        add(geo, "mxPoint", { x: "0", y: Math.round(t.dy), as: "offset" });
      }
    }
    // a line break inside a value has to be written as a character reference: a bare one is read back as a space
    const xml = new XMLSerializer().serializeToString(doc).replace(/\n/g, "&#10;");
    save("layer" + cur.layer + "-gateway" + cur.gid + ".drawio", "application/xml", xml);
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
    save("layer" + cur.layer + "-gateway" + cur.gid + ".svg", "image/svg+xml", new XMLSerializer().serializeToString(copy));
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
    if (st.again) { st.again = false; fetchMap(st, gid, layer); return; }   // what is hidden changed while this was on its way
    if (cur && cur.gid === gid && cur.layer === layer) render();
  }

  return {
    // show draws layer 2 or 3 of a gateway into host; called again on every poll and change of the page.
    // reload reads the maps again: what is hidden has changed.
    reload() {
      for (const st of Object.values(keep)) { st.at = 0; if (st.busy) st.again = true; }
      if (cur) fetchMap(state_(), cur.gid, cur.layer);
    },
    // edit (for who may change the configuration): list() the hidden boxes, save(list) them.
    show(host, gid, layer, look, key, edit) {
      if (!cur || cur.host !== host || cur.gid !== gid || cur.layer !== layer || !host.contains(cur.root)) {
        const wrap = h("div", { class: "map-wrap", onpointerdown: (e) => pan(e), oncontextmenu: (e) => paperMenu(e) });
        wrap.addEventListener("wheel", zoom, { passive: false });
        wrap.addEventListener("scroll", () => { if (cur && cur.wrap === wrap) { const s = state_(); s.x = wrap.scrollLeft; s.y = wrap.scrollTop; } });
        const root = h("div", { class: "map-root" },
          h("div", { class: "map-bar" }, h("button", { type: "button", class: "btn small map-back hidden", title: "Back to all switches and firewalls", onclick: () => focus(null) }, "‹ All"),
            h("span", { class: "map-info muted small" }),
            h("button", { type: "button", class: "btn small", title: "Fit the drawing to the window again (or use the mouse wheel to zoom)", onclick: () => { state_().zoom = null; if (cur.size) cur.size(); } }, "Fit"),
            h("button", { type: "button", class: "btn small", title: "Forget where boxes were dragged to (kept in this browser)", onclick: () => { const s = state_(); s.pos = {}; s.zoom = null; open.clear(); store(posKey(), null); render(true); } }, "Reset"),
            h("button", { type: "button", class: "btn small", title: "Save the picture as an SVG file", onclick: exportSVG }, "SVG"),
            h("button", { type: "button", class: "btn small", title: "Save as a diagram to edit in draw.io (diagrams.net)", onclick: exportDrawIO }, "draw.io")),
          wrap);
        clear(host); host.append(root);
        clear(key);
        cur = { host, gid, layer, look, key, root, wrap, sig: "", drag: false, moved: false };
        wrap.scrollLeft = 0;
      }
      cur.look = look; cur.edit = edit;
      const st = state_();
      render();
      if (Date.now() - st.at > 30000) fetchMap(st, gid, layer);
    },
    leave() { if (cur) clear(cur.key); cur = null; },
  };
})();
