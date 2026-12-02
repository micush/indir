"use strict";
// Sortable tables, everywhere in the GUI: click a column's header to sort the table by it, again to reverse it, a third time
// for the table's own order.  Nothing has to be done where a table is built: every table with a header row is picked up as it
// appears (a MutationObserver), and the order chosen is kept when the page redraws the table on its timer.
//
// Left alone: a table whose body holds inputs (the editors of Configure: the order of their rows is the data, and some keep it),
// a table without a thead, and a header cell marked "nosort" or without text.  A row whose one cell spans the whole table (a
// device's interface charts, a backup's status line) stays under the row before it; a row whose cell is a th spanning the table
// (the groups of the alert rules) is a fence: rows are sorted between fences, never across them.
//
// What a cell is sorted by: its data-sort attribute when it has one; otherwise its text, read as
//   "–", "-", "" or "none"          always last, either way
//   "81 s ago", "3 min ago", "2 d"   a time (seconds; "ago" texts sort newest first when ascending)
//   "27%", "1.2 Gbps", "500 kB", "12" a number, with k M G T counted (bits and bytes alike: one column holds one kind)
//   "2026-12-01 16:04", "Dec 1 16:04" a date and time
//   "10.0.0.2", "fdf5::1"           an address, by its numbers
//   anything else                   text, numbers inside it as numbers (sw2 before sw10), case ignored
const SortTables = (() => {
  const orders = new Map();   // a table's key (page and headers) -> { col, dir: 1 | -1 }
  const busy = new WeakSet();   // tables being sorted now: their own mutations are not a redraw
  const pending = new Map();   // table -> whether the page redrew it (rows or text), not only touched a class
  const TIME = { s: 1, sec: 1, min: 60, m: 60, h: 3600, hr: 3600, d: 86400, day: 86400, days: 86400, w: 604800, ms: 0.001 };
  const SI = { k: 1e3, K: 1e3, M: 1e6, G: 1e9, T: 1e12, P: 1e15 };

  const eligible = (t) => {
    if (!t.tHead || !t.tHead.rows.length || t.classList.contains("nosort")) return false;
    return !t.tBodies[0] || !t.tBodies[0].querySelector("input, select, textarea");
  };
  const headRow = (t) => t.tHead.rows[t.tHead.rows.length - 1];
  const keyOf = (t) => ((typeof state !== "undefined" && state && state.tab) || location.hash) + "|" + [...headRow(t).cells].map((c) => c.textContent.trim()).join("|");

  function cellKey(cell) {
    if (!cell) return { k: 3, v: "" };
    const ds = cell.getAttribute("data-sort");
    if (ds != null) { const n = Number(ds); return isNaN(n) || ds === "" ? { k: 2, v: ds.toLowerCase() } : { k: 0, v: n }; }
    const s = cell.textContent.replace(/\s+/g, " ").trim();
    if (!s || /^[–—-]$/.test(s) || /^(none|n\/a|never)$/i.test(s)) return { k: 3, v: "" };
    // a time: "81 s ago", "3 min ago", "2 d 4 h", "1.5 h"
    const tm = s.match(/^((?:\d+(?:\.\d+)?\s*(?:ms|sec|min|hr|days?|[smhdw])\s*)+)(ago)?$/i);
    if (tm) {
      let sec = 0;
      for (const [, n, u] of tm[1].matchAll(/(\d+(?:\.\d+)?)\s*(ms|sec|min|hr|days?|[smhdw])/gi)) sec += Number(n) * (TIME[u.toLowerCase()] || 1);
      return { k: 0, v: sec };
    }
    // a date and time: "2026-12-01 16:04", "Dec 1, 16:04:40" (a bare "16:04:40" sorts well as text)
    if (/\d{1,2}:\d{2}/.test(s) && /\d{4}-\d{2}-\d{2}|[A-Za-z]{3}/.test(s)) { const ms = Date.parse(s); if (!isNaN(ms)) return { k: 0, v: ms / 1000 }; }
    // an IPv4 address (with a prefix or port, or not)
    const v4 = s.match(/^(\d{1,3})\.(\d{1,3})\.(\d{1,3})\.(\d{1,3})(?:[/:]\d+)?$/);
    if (v4) return { k: 1, v: "4." + v4.slice(1, 5).map((x) => x.padStart(3, "0")).join(".") };
    // an IPv6 address: by its groups, filled out
    if (/^[0-9a-f:]+(?:\/\d+)?$/i.test(s) && s.includes("::") || /^[0-9a-f]{1,4}(:[0-9a-f]{1,4}){7}$/i.test(s)) {
      const a = s.split("/")[0], [l, r = ""] = a.split("::"), L = l ? l.split(":") : [], R = r ? r.split(":") : [];
      const g = a.includes("::") ? [...L, ...Array(Math.max(0, 8 - L.length - R.length)).fill("0"), ...R] : L;
      return { k: 1, v: "6." + g.map((x) => x.padStart(4, "0").toLowerCase()).join(":") };   // after every IPv4 address
    }
    // a number, with a unit or a percent sign: "27%", "1.2 Gbps", "-3", "1,024", "6.8 k"
    const nm = s.match(/^([-+]?\d[\d,]*(?:\.\d+)?)\s*([kKMGTP])?(?:i?(?:b|B|bps|bit\/s|bits?|bytes?|pps|Hz|W|V|A|°C|°F|C|F|ms|s|%|x)\b|%|°C|°F)?\s*(?:\/s)?$/);
    if (nm) return { k: 0, v: Number(nm[1].replace(/,/g, "")) * (nm[2] ? SI[nm[2]] : 1) };
    return { k: 2, v: s.toLowerCase() };
  }
  const coll = new Intl.Collator(undefined, { numeric: true, sensitivity: "base" });
  function cmp(a, b, dir) {
    if (a.k === 3 || b.k === 3) return a.k === b.k ? 0 : a.k === 3 ? 1 : -1;   // empty cells last, either way
    if (a.k !== b.k) return (a.k - b.k) * dir;
    if (a.k === 1) return (a.v < b.v ? -1 : a.v > b.v ? 1 : 0) * dir;   // addresses: padded, so plain order is numeric order
    return (typeof a.v === "number" ? a.v - b.v : coll.compare(a.v, b.v)) * dir;
  }

  const spansAll = (tr, cols) => tr.cells.length === 1 && (tr.cells[0].colSpan >= cols || cols <= 1);
  // fromPage: the page has just drawn or redrawn the table, so the rows stand in its own order: that order is remembered (for the
  // third click) before sorting.  A click sorts from the order remembered.
  function apply(t, fromPage) {
    const st = orders.get(keyOf(t)), body = t.tBodies[0];
    if (!body) return;
    const cols = headRow(t).cells.length;
    // the rows in groups: a row and the full-width rows under it; a full-width th row is a fence
    const segments = [[]];
    for (const tr of [...body.rows]) {
      if (tr._sortIdx == null) tr._sortIdx = Infinity;
      if (spansAll(tr, cols) && tr.cells[0].tagName === "TH") { segments.push({ fence: tr }, []); continue; }
      const seg = segments[segments.length - 1];
      if (spansAll(tr, cols) && seg.length) seg[seg.length - 1].push(tr);   // a detail row: with the row above it
      else seg.push([tr]);
    }
    // the table's own order, as drawn: remembered so a third click goes back to it
    if (fromPage) [...body.rows].forEach((r, j) => { r._sortIdx = j; });
    const order = [];
    for (const seg of segments) {
      if (!Array.isArray(seg)) { order.push(seg.fence); continue; }
      const groups = seg.slice();
      if (st) {
        const keyed = groups.map((g) => ({ g, key: cellKey(g[0].cells[st.col]) }));
        keyed.sort((a, b) => cmp(a.key, b.key, st.dir) || a.g[0]._sortIdx - b.g[0]._sortIdx);
        groups.splice(0, groups.length, ...keyed.map((x) => x.g));
      }
      for (const g of groups) order.push(...g);
    }
    const now = [...body.rows];
    if (order.length === now.length && order.every((r, j) => r === now[j])) return;   // already so: touch nothing
    busy.add(t);
    for (const r of order) body.appendChild(r);
    Promise.resolve().then(() => busy.delete(t));
  }

  function mark(t) {
    const st = orders.get(keyOf(t));
    [...headRow(t).cells].forEach((th, i) => {
      if (th.classList.contains("nosort") || !th.textContent.trim() || th.colSpan > 1) return;
      th.classList.add("sortable");
      if (!th.hasAttribute("tabindex")) th.tabIndex = 0;
      if (!th.title) th.title = "Sort by this column";
      th.setAttribute("aria-sort", st && st.col === i ? (st.dir > 0 ? "ascending" : "descending") : "none");
    });
  }
  function setUp(t, redrawn) {
    if (!eligible(t)) return;
    if (!t.classList.contains("sorting")) t.classList.add("sorting");
    if (redrawn) apply(t, true);
    mark(t);
  }

  function clickHead(th) {
    const t = th.closest("table");
    if (!t || !eligible(t) || !th.classList.contains("sortable")) return;
    const col = [...th.parentNode.cells].indexOf(th), k = keyOf(t), st = orders.get(k);
    if (!st || st.col !== col) orders.set(k, { col, dir: 1 });
    else if (st.dir === 1) orders.set(k, { col, dir: -1 });
    else orders.delete(k);
    if (!orders.has(k)) {   // back to the table's own order
      const body = t.tBodies[0];
      if (body) {
        const rows = [...body.rows];
        busy.add(t);
        // the page's order, each detail row kept under its own row
        const cols = headRow(t).cells.length, groups = [];
        for (const r of rows) { if (spansAll(r, cols) && r.cells[0].tagName !== "TH" && groups.length) groups[groups.length - 1].push(r); else groups.push([r]); }
        groups.sort((a, b) => (a[0]._sortIdx ?? 0) - (b[0]._sortIdx ?? 0)).forEach((g) => g.forEach((r) => body.appendChild(r)));
        Promise.resolve().then(() => busy.delete(t));
      }
    } else apply(t);
    mark(t);
  }
  document.addEventListener("click", (e) => {
    const th = e.target.closest && e.target.closest("thead th.sortable");
    if (th && !e.target.closest("button, a, input, select")) clickHead(th);
  });
  document.addEventListener("keydown", (e) => {
    if ((e.key === "Enter" || e.key === " ") && e.target.matches && e.target.matches("thead th.sortable")) { e.preventDefault(); clickHead(e.target); }
  });

  // tables appear and are redrawn all the time: look at each one once the browser has settled the change
  const flush = () => { for (const [t, redrawn] of pending) if (t.isConnected) setUp(t, redrawn); pending.clear(); };
  new MutationObserver((muts) => {
    for (const m of muts) {
      const n = m.target.nodeType === 1 ? m.target : m.target.parentElement;
      if (!n) continue;
      const t = n.closest("table"), redrawn = m.type !== "attributes";
      if (t && !busy.has(t)) pending.set(t, pending.get(t) || redrawn);
      for (const a of m.addedNodes) if (a.nodeType === 1) {
        if (a.tagName === "TABLE") pending.set(a, true);
        else if (a.querySelectorAll) for (const x of a.querySelectorAll("table")) pending.set(x, true);
      }
    }
    if (pending.size) requestAnimationFrame(flush);
  // class: a redraw (morph) takes the header's marks off when nothing else changed; they are put back
  }).observe(document.documentElement, { childList: true, subtree: true, characterData: true, attributes: true, attributeFilter: ["class"] });

  return { cellKey, cmp };   // for tests
})();
