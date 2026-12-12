"use strict";
// InsightDirector web GUI: what a device answered in its own shape (a routing protocol's live state, its configuration),
// drawn as tables, facts, state pills, in-cell bars and small charts, never as JSON.  Used by Devices (app/nms.js).

const DATAVIEW = (() => {
  // ── words ──
  const WORDS = { bgp: "BGP", ospf: "OSPF", ospf6: "OSPFv3", ospfv3: "OSPFv3", bfd: "BFD", rip: "RIP", ripng: "RIPng", isis: "IS-IS", pim: "PIM",
    ipv4: "IPv4", ipv6: "IPv6", ip: "IP", ip6: "IPv6", vrf: "VRF", vrfs: "VRFs", as: "AS", asn: "ASN", id: "ID", ids: "IDs", mtu: "MTU", lsa: "LSA",
    dr: "DR", bdr: "BDR", rtt: "RTT", mac: "MAC", vlan: "VLAN", cpu: "CPU", gpu: "GPU", io: "I/O", ttl: "TTL", md5: "MD5", ecmp: "ECMP",
    nat: "NAT", ha: "HA", rd: "RD", rt: "RT", evpn: "EVPN", vpn: "VPN", mpls: "MPLS", ldp: "LDP", rsvp: "RSVP", igp: "IGP", ebgp: "eBGP",
    ibgp: "iBGP", med: "MED", pct: "%", ms: "(ms)", s: "(s)", src: "source", dst: "destination", addr: "address", nbr: "neighbor", af: "AF" };
  // "bgp_neighbors_ipv6" → "BGP neighbors IPv6"; "config_bgp" → "BGP configuration"; "remoteAs" → "Remote AS"
  function title(k) {
    let w = String(k).replace(/([a-z0-9])([A-Z])/g, "$1 $2").split(/[\s_\-.]+/).filter(Boolean).map((x) => x.toLowerCase());
    let conf = false;
    if (w[0] === "config" || w[0] === "cfg") { conf = true; w = w.slice(1); }
    w = w.map((x) => WORDS[x] || x);
    if (conf) w.push("configuration");
    const s = w.join(" ");
    return s ? s.charAt(0).toUpperCase() + s.slice(1) : String(k);
  }

  // ── values ──
  const isObj = (v) => v != null && typeof v === "object" && !Array.isArray(v);
  const isScalar = (v) => v == null || typeof v !== "object";
  const empty = (v) => v == null || v === "" || (Array.isArray(v) && !v.length) || (isObj(v) && !Object.keys(v).length);
  const NOISE = /^(q_|_)|^(href|self|links?)$/i;                     // FortiOS q_origin_key and the like: not for people
  const STATEKEY = /(^|[_\s.-])(state|status|oper|adjacency|link|health)([_\s.-]|$)|State$|Status$/;
  const IDKEY = /(^|[_\s.-])(id|as|asn|port|index|idx|ifindex|priority|prio|vlan|vrf|seq|number|num|type|mtu|area|instance|version|preference|distance|weight|tag)s?$/i;
  const ADDR = /^(\d{1,3}(\.\d{1,3}){3}(\/\d{1,2})?|[0-9a-f]{0,4}(:[0-9a-f]{0,4}){2,7}(\/\d{1,3})?)$/i;
  const GOOD = /^(established|full|full\/.*|2-?way.*|two-?way.*|up|ok|enabled?|connected|running|online|normal|norm|good|active-ok|present|true|yes)$/i;
  const WARN = /^(init|attempt|exstart|exchange|loading|connect|opensent|openconfirm|active|pending|degraded|warning|partial|starting)$/i;
  const BAD = /^(idle|down|failed|failing|error|err|admin-?down|unreachable|lost|missing|critical|false)$/i;
  const stateClass = (s) => { const t = String(s).trim(); return GOOD.test(t) ? "ok" : WARN.test(t) ? "warn" : BAD.test(t) ? "bad" : ""; };
  const statePill = (s) => h("span", { class: "pill " + stateClass(s) }, String(s));
  const onOff = (k) => /admin|enabl|status|active|shut/i.test(k);
  const fmtNum = (k, v) => (IDKEY.test(k) || !Number.isFinite(v) ? String(v) : v.toLocaleString());
  // Cisco IOS-XE's BFD timers (Cisco-IOS-XE-bfd-oper) are microseconds and are shown in milliseconds.  Its model calls
  // desired-min-tx-int and req-min-rx milliseconds, but a switch answers 100000 for "interval 100".
  const USEC = /(^|\.)(desired-min-tx-int|req-min-rx|(local|remote)-min-(tx|rx)-int|common-tx-interval|hold-down-interval)$/;
  const isUsec = (k, v) => USEC.test(k) && typeof v === "number";
  const msText = (v) => (v / 1000).toLocaleString() + " ms";
  // a value as text, for the CSV and for a cell's tooltip
  function text(v) {
    if (v == null) return "";
    if (Array.isArray(v)) return v.map(text).join(", ");
    if (isObj(v)) return Object.entries(v).map(([k, x]) => k + ": " + text(x)).join(", ");
    return String(v);
  }
  // a value in a cell
  function cell(k, v) {
    if (v == null || v === "") return h("span", { class: "muted" }, "–");
    if (typeof v === "boolean") return onOff(k) ? h("span", { class: "pill " + (v ? "ok" : "") }, v ? "on" : "off") : h("span", { class: "pill " + (v ? "ok" : "") }, v ? "yes" : "no");
    if (typeof v === "number") return isUsec(k, v) ? msText(v) : fmtNum(k, v);
    if (typeof v === "string") {
      if (STATEKEY.test(k) && v.length <= 24) return statePill(v);
      if (ADDR.test(v)) return h("span", { class: "mono" }, v);
      return v;
    }
    if (Array.isArray(v)) {
      if (v.every(isScalar)) return v.length > 6 ? v.slice(0, 6).join(", ") + " +" + (v.length - 6) + " more" : v.join(", ");
      // a few nested rows (a route map's rules, say) read as one line each; more are counted
      if (v.length <= 4 && v.every(isObj)) return h("span", { class: "dv-lines" }, v.map((r) => h("span", {}, line(r))));
      return h("span", { class: "muted" }, v.length + (v.length === 1 ? " entry" : " entries"));
    }
    const es = Object.entries(v).filter(([, x]) => !empty(x));
    return h("span", { class: "muted" }, es.length ? es.slice(0, 3).map(([a, x]) => a + " " + text(x)).join(" · ") + (es.length > 3 ? " …" : "") : "–");
  }

  // a nested row as one line: "action permit · prefix 10.0.0.0/8 · le 24"
  function line(r) {
    const es = Object.entries(r).filter(([k, x]) => !NOISE.test(k) && !empty(x) && isScalar(x)).slice(0, 5);
    return es.length ? es.map(([k, x]) => title(k).toLowerCase() + " " + x).join(" · ") : "–";
  }

  // why a part was not read, in a few words: a 404 is a part this device (or its release, or its licence) does not have
  function reason(e) {
    const t = String(e || "");
    if (/\b404\b|not found|unknown command|not supported|ErrUnsupported/i.test(t)) return "not on this device";
    if (/\b40[13]\b|forbidden|permission|not authori[sz]ed|privilege/i.test(t)) return "this login may not read it";
    if (/not (running|enabled|configured)|is not running|answered nothing/i.test(t)) return "nothing there (off, or no entries)";
    const s = t.replace(/:\s*[\[{].*$/s, "").trim();
    return s.length > 140 ? s.slice(0, 137) + "…" : s;
  }
  // the parts that were not read, grouped by why, folded under one line
  function notReported(m, label = "Not reported") {
    const by = new Map();
    for (const [k, e] of Object.entries(m || {})) { const r = reason(e); by.set(r, [...(by.get(r) || []), title(k)]); }
    if (!by.size) return null;
    const n = [...by.values()].reduce((a, l) => a + l.length, 0);
    return h("details", { class: "dv-notrep hint" }, h("summary", {}, label + " (" + n + ")"),
      h("ul", {}, [...by.entries()].map(([r, ks]) => h("li", {}, h("strong", {}, ks.join(", ")), ": " + r))));
  }

  // ── shapes ──
  // descend through wrappers that hold one thing ({"results": [...]}, NX-API's TABLE_x → ROW_x)
  function unwrap(v) {
    for (let i = 0; i < 4 && isObj(v); i++) {
      const ks = Object.keys(v).filter((k) => !NOISE.test(k));
      if (ks.length !== 1 || isScalar(v[ks[0]])) break;
      v = v[ks[0]];
    }
    return v;
  }
  // a map of like objects by name ({"Ethernet1": {...}, "Ethernet2": {...}}) is a table with the name first
  const isMapOfRows = (v) => isObj(v) && Object.keys(v).length >= 2 && Object.values(v).every(isObj);
  // rows: a nested object of plain values becomes columns of its own ("timers.hello"); anything deeper stays a cell
  function flatten(r) {
    const out = {};
    for (const [k, v] of Object.entries(r)) {
      if (NOISE.test(k)) continue;
      if (isObj(v) && Object.keys(v).length <= 6 && Object.values(v).every(isScalar)) for (const [a, x] of Object.entries(v)) out[k + "." + a] = x;
      else out[k] = v;
    }
    return out;
  }
  const IMPORTANT = /name|^id$|neighbor|peer|address|addr|^ip|_ip$|prefix|network|subnet|dst|gateway|next.?hop|interface|state|status|remote|local|router|as$|area|vrf|type|metric|cost|uptime|up_?time|prefixes|description|comment/i;
  function columns(rows) {
    const seen = new Map();
    rows.forEach((r) => Object.keys(r).forEach((k, i) => { if (!seen.has(k)) seen.set(k, seen.size + i / 100); }));
    const cols = [...seen.keys()].filter((k) => rows.some((r) => !empty(r[k])));
    // a column whose value never changes says little in a table; keep it only when the table is one row or it is important
    const varies = (k) => rows.length < 2 || new Set(rows.map((r) => text(r[k]))).size > 1;
    const score = (k) => (IMPORTANT.test(k) ? 0 : 1) + (varies(k) ? 0 : 2) + (k.includes(".") ? .5 : 0);
    return cols.map((k, i) => [k, score(k), i]).sort((a, b) => a[1] - b[1] || a[2] - b[2]).map((x) => x[0]);
  }
  const numericCol = (rows, k) => !IDKEY.test(k) && !USEC.test(k) && rows.some((r) => typeof r[k] === "number") && rows.every((r) => r[k] == null || r[k] === "" || typeof r[k] === "number") && new Set(rows.map((r) => r[k])).size > 1;

  // ── charts ──
  const NS = "http://www.w3.org/2000/svg";
  function sv(tag, attrs, ...kids) {
    const el = document.createElementNS(NS, tag);
    for (const [k, v] of Object.entries(attrs || {})) if (v != null) el.setAttribute(k, v);
    for (const kid of kids.flat()) if (kid != null) el.append(kid.nodeType ? kid : document.createTextNode(String(kid)));
    return el;
  }
  const PAL = ["t1", "t3", "t7", "t4", "t5", "t2", "t6", "t8"];
  // a horizontal stacked bar of counts with its legend underneath: the states of a table's rows, say
  function stackBar(counts, clsOf) {
    const tot = counts.reduce((a, [, n]) => a + n, 0) || 1;
    const bar = h("div", { class: "dv-stack", role: "img", "aria-label": counts.map(([k, n]) => n + " " + k).join(", ") });
    const legend = h("div", { class: "dv-legend" });
    counts.forEach(([k, n], i) => {
      const cls = clsOf(k, i), seg = h("span", { class: "dv-seg " + cls, title: n + " " + k });
      seg.style.flexGrow = String(n / tot);
      bar.append(seg);
      legend.append(h("span", { class: "dv-key " + cls }, h("i", {}), h("b", {}, n.toLocaleString()), " ", k));
    });
    return h("div", { class: "dv-summary" }, bar, legend);
  }
  const stateSeg = (k) => { const c = stateClass(k); return c === "ok" ? "g-ok" : c === "warn" ? "g-warn" : c === "bad" ? "g-bad" : "t-other"; };
  // a ring of a part of a whole: the sessions of one protocol that are up
  function ring(label, up, total, sub) {
    const R = 34, C = 2 * Math.PI * R, f = total ? up / total : 0;
    const arc = sv("circle", { cx: 44, cy: 44, r: R, class: "dv-ring-arc " + (!total ? "t-other" : f === 1 ? "g-ok" : f === 0 ? "g-bad" : "g-warn"), "stroke-dasharray": (C * f).toFixed(1) + " " + C.toFixed(1), transform: "rotate(-90 44 44)" });
    return h("div", { class: "dv-ring" },
      sv("svg", { viewBox: "0 0 88 88", width: 88, height: 88, role: "img", "aria-label": label + ": " + up + " of " + total + " up" },
        sv("circle", { cx: 44, cy: 44, r: R, class: "dv-ring-bg" }), arc,
        sv("text", { x: 44, y: 44, class: "dv-ring-n", "text-anchor": "middle", "dominant-baseline": "central" }, up + "/" + total)),
      h("div", { class: "dv-ring-l" }, h("strong", {}, label), h("span", { class: "muted" }, sub)));
  }
  // horizontal bars, biggest first: label, bar, count
  function bars(items, cls) {
    const max = Math.max(1, ...items.map((x) => x[1]));
    return h("div", { class: "dv-bars" }, items.map(([k, n], i) => {
      const fill = h("span", { class: "dv-fill " + (cls ? cls(k, i) : PAL[i % PAL.length]) });
      fill.style.width = Math.max(1.5, (100 * n) / max).toFixed(1) + "%";
      return h("div", { class: "dv-barrow", title: n.toLocaleString() + " " + k }, h("span", { class: "dv-bl" }, k), h("span", { class: "dv-track" }, fill), h("span", { class: "dv-bn" }, n.toLocaleString()));
    }));
  }
  // a column chart of counts by a small integer (the routes by prefix length)
  function columnsChart(counts, lo, hi, label) {
    const W = 420, H = 150, B = 22, n = hi - lo + 1, bw = W / n, max = Math.max(1, ...Object.values(counts));
    const g = [];
    for (let x = lo; x <= hi; x++) {
      const v = counts[x] || 0, bh = v ? Math.max(2, ((H - B - 14) * v) / max) : 0, X = (x - lo) * bw;
      if (v) g.push(sv("rect", { x: (X + 1).toFixed(1), y: (H - B - bh).toFixed(1), width: Math.max(1, bw - 2).toFixed(1), height: bh.toFixed(1), rx: 1.5, class: "dv-col" }, sv("title", {}, "/" + x + ": " + v.toLocaleString())));
      if ((x - lo) % (n > 40 ? 16 : 8) === 0 || x === hi) g.push(sv("text", { x: x === hi ? W : x === lo ? 0 : (X + bw / 2).toFixed(1), y: H - 6, class: "dv-ax", "text-anchor": x === hi ? "end" : x === lo ? "start" : "middle" }, "/" + x));
    }
    g.push(sv("line", { x1: 0, x2: W, y1: H - B + .5, y2: H - B + .5, class: "dv-base" }));
    return sv("svg", { viewBox: "0 0 " + W + " " + H, class: "dv-colchart", role: "img", "aria-label": label }, g);
  }

  // ── a filter and pages for a table, in its card's header (the same controls as the policy tables) ──
  // pager(onchange) is {el, slice(items, textOf)}: slice keeps the items that match the filter, shows one page of them and writes the
  // count and the page controls; a change of the filter, the page or the page size calls onchange to draw again.
  const PAGE_SIZES = [25, 50, 100, 250, 500];
  // st (optional) is an object that keeps the filter, the page and the page size from one drawing of the table to the next.
  function pager(onchange, size = 50, st = null) {
    let q = st && st.q || "", page = st && st.page || 0, shownN = 0;
    if (st && st.size) size = st.size;
    const save = () => { if (st) { st.q = q; st.page = page; st.size = size; } };
    const filter = h("input", { type: "text", class: "policy-filter", placeholder: "Filter", "aria-label": "Filter rows", autocomplete: "off", spellcheck: "false", value: q });
    const count = h("span", { class: "policy-count muted" }, "");
    const sizeSel = h("select", { "aria-label": "Rows per page" }, PAGE_SIZES.map((n) => h("option", { value: String(n) }, n + " per page")));
    sizeSel.value = String(size);
    const mk = (label, title) => h("button", { type: "button", class: "btn small", title, "aria-label": title }, label);
    const first = mk("«", "First page"), prev = mk("‹", "Previous page"), next = mk("›", "Next page"), last = mk("»", "Last page");
    const pageIn = h("input", { type: "number", min: "1", class: "policy-page", "aria-label": "Page number" });
    const pages = h("span", { class: "muted" }, "");
    const pg = h("span", { class: "policy-pager" }, first, prev, pageIn, pages, next, last);
    const el = h("span", { class: "policy-bar dv-pager" }, count, filter, pg, sizeSel);
    let nPages = 1;
    const go = (n) => { page = Math.min(Math.max(n, 0), nPages - 1); save(); onchange(); };
    filter.addEventListener("input", () => { q = filter.value; page = 0; save(); onchange(); });
    sizeSel.addEventListener("change", () => { size = +sizeSel.value; page = 0; save(); onchange(); });
    first.onclick = () => go(0); prev.onclick = () => go(page - 1); next.onclick = () => go(page + 1); last.onclick = () => go(nPages - 1);
    pageIn.addEventListener("change", () => go((parseInt(pageIn.value, 10) || 1) - 1));
    // inside a <summary> a click or a key is the card's own, not a toggle
    for (const ev of ["click", "keydown", "keyup", "change"]) el.addEventListener(ev, (e) => e.stopPropagation());
    el.addEventListener("keydown", (e) => { if (e.key === " " || e.key === "Enter") e.stopPropagation(); });
    return {
      el,
      slice(items, textOf) {
        const flt = parseFilter(q), vis = flt.empty ? items : items.filter((x) => { const t = textOf(x).toLowerCase(); return flt.match((w) => t.includes(w)); });
        nPages = Math.max(1, Math.ceil(vis.length / size));
        page = Math.min(Math.max(page, 0), nPages - 1);
        save();
        const from = page * size, out = vis.slice(from, from + size);
        shownN = vis.length;
        count.textContent = vis.length ? (from + 1) + "–" + (from + out.length) + " of " + vis.length.toLocaleString() + (vis.length !== items.length ? " (filtered from " + items.length.toLocaleString() + ")" : "") : (items.length ? "0 of " + items.length.toLocaleString() : "0 rows");
        pageIn.value = String(page + 1); pageIn.max = String(nPages); pages.textContent = "of " + nPages;
        first.disabled = prev.disabled = page === 0; next.disabled = last.disabled = page >= nPages - 1;
        return out;
      },
      get shown() { return shownN; },
    };
  }

  // ── a table of rows ──
  const MAXCOLS = 9, MAXROWS = 250;
  function table(name, rawRows) {
    const rows = rawRows.map((r) => (isObj(r) ? flatten(r) : { value: r }));
    // a column that says the same as an earlier one in every row is left out (a neighbor's name and its "peer ifname or group name" are both the address)
    const all = [];
    for (const k of columns(rows)) if (!all.some((j) => rows.every((r) => text(r[j]) === text(r[k])) && rows.some((r) => text(r[k]) !== ""))) all.push(k);
    if (!all.length) return null;
    let showAll = all.length <= MAXCOLS + 1, sortK = null, sortD = 1;
    const nums = new Set(all.filter((k) => numericCol(rows, k)));
    const timers = new Set(all.filter((k) => rows.some((r) => isUsec(k, r[k]))));   // right-aligned like numbers, but no bar
    const shown = (k, v) => (isUsec(k, v) ? msText(v) : text(v));
    const max = Object.fromEntries([...nums].map((k) => [k, Math.max(...rows.map((r) => Math.abs(r[k] || 0)))]));
    const box = h("div", { class: "scroll" });
    const pg = rows.length > PAGE_SIZES[0] ? pager(() => draw()) : null;   // a long table has a filter and pages in its header
    function draw() {
      const cols = showAll ? all : all.slice(0, MAXCOLS);
      let rs = rows.slice();
      if (sortK) rs.sort((a, b) => { const x = a[sortK], y = b[sortK]; return (typeof x === "number" && typeof y === "number" ? x - y : text(x).localeCompare(text(y), undefined, { numeric: true })) * sortD; });
      const head = cols.map((k) => h("th", { class: (nums.has(k) || timers.has(k) ? "num " : "") + "dv-sort", title: "Sort by " + title(k), onclick: () => { sortD = sortK === k ? -sortD : 1; sortK = k; draw(); } }, title(k), sortK === k ? (sortD > 0 ? " ▲" : " ▼") : ""));
      if (pg) rs = pg.slice(rs, (r) => all.map((k) => shown(k, r[k])).join(" "));
      const body = (pg ? rs : rs.slice(0, MAXROWS)).map((r) => h("tr", {}, cols.map((k) => {
        const v = r[k];
        if (nums.has(k) && typeof v === "number") {
          const fill = h("span", { class: "dv-cellbar" });
          fill.style.width = (max[k] ? (100 * Math.abs(v)) / max[k] : 0).toFixed(1) + "%";
          return h("td", { class: "num dv-bar" }, fill, h("span", { class: "dv-v" }, fmtNum(k, v)));
        }
        return h("td", { class: typeof v === "number" ? "num" : "", title: isScalar(v) ? null : text(v) }, cell(k, v));
      })));
      clear(box).append(h("table", {}, h("thead", {}, h("tr", {}, head)), h("tbody", {}, body)),
        ...(!pg && rs.length > MAXROWS ? [h("p", { class: "hint dv-pad" }, "First " + MAXROWS + " of " + rs.length.toLocaleString() + " rows; the CSV has them all.")] : []),
        ...(all.length > MAXCOLS + 1 ? [h("button", { type: "button", class: "btn small dv-more", onclick: () => { showAll = !showAll; draw(); } }, showAll ? "Fewer columns" : "All " + all.length + " columns")] : []));
    }
    draw();
    // the states of the rows, as a bar over the table
    const sk = all.find((k) => STATEKEY.test(k) && rows.every((r) => r[k] == null || typeof r[k] === "string" || typeof r[k] === "boolean"));
    let summary = null;
    if (sk && rows.length > 1) {
      const c = new Map();
      rows.forEach((r) => { const s = r[sk] == null ? "none" : typeof r[sk] === "boolean" ? (r[sk] ? "on" : "off") : r[sk]; c.set(s, (c.get(s) || 0) + 1); });
      summary = stackBar([...c.entries()].sort((a, b) => b[1] - a[1]), stateSeg);
    }
    const csv = () => [all.map(title), ...rows.map((r) => all.map((k) => shown(k, r[k])))];
    return { el: h("div", {}, summary, box), csv, count: rows.length, ctl: pg && pg.el };
  }

  // the facts of an object: its plain values as a grid, then each list or object in it as a section of its own
  function facts(v) {
    const kv = Object.entries(v).filter(([k, x]) => !NOISE.test(k) && !empty(x) && (isScalar(x) || (Array.isArray(x) && x.every(isScalar))));
    return kv.length ? h("div", { class: "nmsfacts dv-facts" }, kv.map(([k, x]) => h("div", { class: "nmsfact" }, h("span", { class: "muted" }, title(k)), h("span", { title: text(x) }, cell(k, x))))) : null;
  }
  function sections(v, depth) {
    const out = [];
    for (const [k, x0] of Object.entries(v)) {
      if (NOISE.test(k) || empty(x0) || isScalar(x0) || (Array.isArray(x0) && x0.every(isScalar))) continue;
      const x = unwrap(x0);
      out.push(h("h3", { class: "dv-sub" }, title(k), Array.isArray(x) ? h("span", { class: "pill tiny" }, String(x.length)) : null), body(x, depth + 1).el);
    }
    return out;
  }
  // anything, drawn: returns the element, its CSV (when it is a table) and its row count
  function body(v, depth = 0) {
    v = unwrap(v);
    if (isMapOfRows(v)) v = Object.entries(v).map(([k, r]) => ({ name: k, ...r }));
    if (Array.isArray(v)) {
      if (v.length && v.every(isScalar)) return { el: h("div", { class: "dv-chips" }, v.map((x) => h("span", { class: "dv-chip" + (ADDR.test(String(x)) ? " mono" : "") }, String(x)))), count: v.length };
      const t = table("", v.filter((r) => r != null));
      if (t) return t;
      return { el: h("div", { class: "empty" }, "Nothing reported."), count: 0 };
    }
    if (isObj(v)) {
      if (depth >= 3) return { el: h("div", { class: "muted dv-pad" }, text(v)), count: 1 };
      return { el: h("div", { class: "dv-obj" }, facts(v), sections(v, depth)), count: 1 };
    }
    return { el: h("div", { class: "dv-pad" }, cell("", v)), count: 1 };
  }

  // card(name, value, {collapsed, prefix}) is a card of what the device answered under name, or null when it answered nothing
  function card(name, value, opts = {}) {
    if (empty(unwrap(value))) return null;
    const t = title(name), b = body(value);
    const head = [h("h2", {}, t), Array.isArray(unwrap(value)) || isMapOfRows(unwrap(value)) ? h("span", { class: "pill tiny" }, b.count.toLocaleString()) : null, h("span", { class: "grow" }),
      b.ctl || null, b.csv ? csvButton((opts.prefix ? opts.prefix + " " : "") + t, b.csv) : null];
    if (opts.collapsed) return h("details", { class: "card dv-card" }, h("summary", { class: "bar" }, ...head), h("div", { class: "body flush" }, b.el));
    return h("div", { class: "card dv-card" }, h("header", { class: "bar" }, ...head), h("div", { class: "body flush" }, b.el));
  }

  // ── the Routing tab's charts: sessions up per protocol, routes by protocol and by prefix length ──
  const PROTO = { bgp: "BGP", ospf: "OSPF", ospfv3: "OSPFv3", bfd: "BFD" };
  function routingCharts(peers, routes, routeCount) {
    const out = [];
    if (peers.length) {
      const by = new Map();
      peers.forEach((p) => { const e = by.get(p.protocol) || { up: 0, n: 0, off: 0 }; e.n++; if (p.up) e.up++; else if (p.admin_down) e.off++; by.set(p.protocol, e); });
      const rings = [...by.entries()].sort((x, y) => { const o = ["bgp", "bfd", "ospf", "ospfv3"], i = o.indexOf(x[0]), j = o.indexOf(y[0]); return (i < 0 ? 9 : i) - (j < 0 ? 9 : j) || (x[0] < y[0] ? -1 : 1); }).map(([k, e]) => ring(PROTO[k] || k.toUpperCase(), e.up, e.n, e.up === e.n ? "all up" : (e.n - e.up - e.off) + " down" + (e.off ? ", " + e.off + " switched off" : "")));
      out.push(h("div", { class: "card dv-chartcard" }, h("header", { class: "bar" }, h("h2", {}, "Sessions")), h("div", { class: "body" }, h("div", { class: "dv-rings" }, rings))));
    }
    if (routes.length) {
      const part = routeCount > routes.length ? " (of the " + routes.length.toLocaleString() + " read)" : "";
      const byP = new Map();
      routes.forEach((r) => { const k = r.protocol || "other"; byP.set(k, (byP.get(k) || 0) + 1); });
      const items = [...byP.entries()].sort((a, b) => b[1] - a[1]);
      out.push(h("div", { class: "card dv-chartcard" }, h("header", { class: "bar" }, h("h2", {}, "Routes by protocol" + part)), h("div", { class: "body" }, bars(items.slice(0, 8)))));
      const lens = {};
      let v6 = 0;
      routes.forEach((r) => { const m = /\/(\d+)$/.exec(r.prefix || ""); if (!m) return; if ((r.prefix || "").includes(":")) v6++; lens[+m[1]] = (lens[+m[1]] || 0) + 1; });
      const ks = Object.keys(lens).map(Number);
      if (ks.length) {
        const hi = v6 && Math.max(...ks) > 32 ? 128 : 32;
        out.push(h("div", { class: "card dv-chartcard" }, h("header", { class: "bar" }, h("h2", {}, "Prefix lengths" + part)), h("div", { class: "body" }, columnsChart(lens, 0, hi, "Routes by prefix length"))));
      }
      const byIf = new Map();
      routes.forEach((r) => { const k = r.interface || r.next_hop; if (k) byIf.set(k, (byIf.get(k) || 0) + 1); });
      if (byIf.size > 1) out.push(h("div", { class: "card dv-chartcard" }, h("header", { class: "bar" }, h("h2", {}, "Routes by interface" + part)), h("div", { class: "body" }, bars([...byIf.entries()].sort((a, b) => b[1] - a[1]).slice(0, 8)))));
    }
    return out.length ? h("div", { class: "dv-charts" }, out) : null;
  }

  return { title, card, pager, routingCharts, empty, unwrap, reason, notReported };
})();
