"use strict";
// The global search: a box at the top left of every page (the top bar keeps it while it redraws itself).  What is typed is
// searched in everything the cluster knows (GET /api/search: every device's addresses, interfaces, routes, AS numbers, routing
// and LLDP/CDP neighbors, inventory, probes, events, and indir's own configuration), and the results are listed under the box.
// A result takes you to where it was found: the device on the right tab, the gateway on Topology, the Configure page, the node;
// there, the row or field it came from is scrolled to and lit for a moment.
//
// Keys: "/" or Ctrl+K (⌘K) goes to the box from anywhere; ↓ ↑ pick a result, Enter opens it, Escape closes the list.
const GSearch = (() => {
  const DEBOUNCE_MS = 150, FIRST = 60;
  const KIND = { device: "Device", gateway: "Gateway", node: "Node", interface: "Interface", peer: "Routing neighbor", neighbor: "LLDP/CDP",
    route: "Route", routing: "Routing", inventory: "Inventory", probe: "SLA probe", mac: "MAC address", arp: "ARP / neighbor", client: "Wireless client", accesspoint: "Access point", vlan: "VLAN", event: "Event", note: "Note", setting: "Setting" };
  const PAGE = { cfg_general: "Configure ▸ Settings", cfg_groups: "Configure ▸ Gateways", cfg_mcp: "Configure ▸ MCP", cfg_privacy: "Configure ▸ Privacy",
    cfg_devices: "Configure ▸ Devices", cfg_web: "Configure ▸ Web GUI", cfg_monitoring: "Configure ▸ Monitoring", cfg_alerts: "Configure ▸ Alerts", cfg_billing: "Configure ▸ Billing",
    cfg_backup: "Configure ▸ Backup", anycast: "Configure ▸ Anycast", nodes: "Monitor ▸ Cluster", topology: "Topology" };
  let root = null, input, list, seq = 0, timer = 0, hits = [], cur = -1, showAll = false, lastQ = "", info = "";

  function el() {
    if (root) return root;
    input = h("input", { type: "search", class: "gsearch-in", placeholder: "Search", autocomplete: "off", spellcheck: "false",
      "aria-label": "Search", role: "combobox", "aria-expanded": "false", "aria-controls": "gsearch-list", "aria-autocomplete": "list" });
    list = h("div", { id: "gsearch-list", class: "gsearch-list", role: "listbox", hidden: true });
    root = h("div", { class: "tbrow gsearch", id: "gsearch" }, input, list);
    input.addEventListener("input", () => {
      // on the map the box is only a filter of the devices drawn; everywhere else it searches
      if (state.tab === "topology") { clearTimeout(timer); hits = []; info = ""; close(); state.topoFilter = input.value; if (state.onTopoFilter) state.onTopoFilter(); return; }
      clearTimeout(timer); timer = setTimeout(run, DEBOUNCE_MS);
    });
    input.addEventListener("focus", () => { if (hits.length || info) open(); });
    input.addEventListener("keydown", key);
    document.addEventListener("mousedown", (e) => { if (root && !root.contains(e.target)) close(); });
    document.addEventListener("keydown", (e) => {
      const typing = e.target && (e.target.matches("input, textarea, select") || e.target.isContentEditable);
      if ((e.key === "/" && !typing) || ((e.ctrlKey || e.metaKey) && e.key.toLowerCase() === "k")) { e.preventDefault(); input.focus(); input.select(); }
    });
    return root;
  }

  async function run() {
    const q = input.value.trim();
    if (q === lastQ && hits.length) { open(); return; }
    lastQ = q; showAll = false;
    if (q.replace(/\s/g, "").length < 2) { hits = []; info = ""; close(); return; }
    const my = ++seq;
    info = "Searching…"; hits = []; draw(); open();
    try {
      const r = await api("GET", "/api/search?q=" + encodeURIComponent(q));
      if (my !== seq) return;
      hits = r.data.hits || [];
      const miss = (r.data.node_errors || []).map((e) => e.node);
      info = (hits.length ? hits.length + (r.data.more ? "+" : "") + " found" : "Nothing found for “" + q + "”") + (miss.length ? " · not every node answered (" + miss.join(", ") + "): what they poll is missing" : "");
    } catch (e) { if (my !== seq) return; hits = []; info = "The search failed: " + e.message; }
    cur = hits.length ? 0 : -1;
    draw(); open();
  }

  // the query's words lit in a line of text (text nodes only: nothing from the network is ever read as markup)
  function lit(text) {
    const words = lastQ.toLowerCase().split(/\s+/).filter(Boolean);
    const out = h("span", {}), low = text.toLowerCase();
    let i = 0;
    while (i < text.length) {
      let at = -1, len = 0;
      for (const w of words) { const j = low.indexOf(w, i); if (j >= 0 && (at < 0 || j < at)) { at = j; len = w.length; } }
      if (at < 0) { out.append(text.slice(i)); break; }
      out.append(text.slice(i, at), h("mark", {}, text.slice(at, at + len)));
      i = at + len;
    }
    return out;
  }
  const where = (x) => x.device ? x.device + (x.tab ? " ▸ " + x.tab : "") : PAGE[x.page] || x.page || "";

  function draw() {
    clear(list);
    const shown = showAll ? hits : hits.slice(0, FIRST);
    shown.forEach((x, i) => {
      const item = h("div", { class: "gs-item" + (i === cur ? " cur" : ""), role: "option", id: "gs-" + i, "aria-selected": i === cur ? "true" : "false",
        onmousedown: (e) => { e.preventDefault(); go(x); }, onmousemove: () => { if (cur !== i) { cur = i; mark(); } } },
        h("div", { class: "gs-top" }, h("span", { class: "gs-kind k-" + x.kind }, KIND[x.kind] || x.kind), h("span", { class: "gs-title" }, lit(x.title || "")),
          h("span", { class: "gs-where muted" }, where(x)), x.at ? h("span", { class: "gs-when muted small" }, NMS.ago(x.at)) : null),
        x.text ? h("div", { class: "gs-text muted small" }, lit(x.text)) : null);
      list.append(item);
    });
    const foot = h("div", { class: "gs-foot muted small" }, info);
    if (!showAll && hits.length > FIRST) foot.append(" · ", h("button", { type: "button", class: "linkbtn", onmousedown: (e) => { e.preventDefault(); showAll = true; draw(); } }, "show all " + hits.length));
    list.append(foot);
  }
  function mark() {
    list.querySelectorAll(".gs-item").forEach((n, i) => { n.classList.toggle("cur", i === cur); n.setAttribute("aria-selected", i === cur ? "true" : "false"); });
    const c = list.querySelector(".gs-item.cur");
    if (c) { c.scrollIntoView({ block: "nearest" }); input.setAttribute("aria-activedescendant", c.id); }
  }
  function open() { if (!list || state.tab === "topology") return; list.hidden = false; input.setAttribute("aria-expanded", "true"); }
  function close() { if (!list) return; list.hidden = true; input.setAttribute("aria-expanded", "false"); }

  function key(e) {
    const n = list.querySelectorAll(".gs-item").length;
    if (e.key === "ArrowDown" && n) { e.preventDefault(); open(); cur = (cur + 1) % n; mark(); }
    else if (e.key === "ArrowUp" && n) { e.preventDefault(); cur = (cur - 1 + n) % n; mark(); }
    else if (e.key === "Enter") {
      e.preventDefault(); clearTimeout(timer);
      if (state.tab === "topology") return;   // a filter: nothing to open
      if (input.value.trim() !== lastQ) { run(); return; }
      const shown = showAll ? hits : hits.slice(0, FIRST);
      if (shown[cur]) go(shown[cur]);
    } else if (e.key === "Escape") { if (!list.hidden) close(); else { input.value = ""; lastQ = ""; hits = []; info = ""; if (state.tab === "topology") { state.topoFilter = ""; if (state.onTopoFilter) state.onTopoFilter(); } } }
  }

  // go: the page the hit was found on, then the row or field it came from
  function go(x) {
    close(); input.blur();
    if (x.device) VIEWS.devices.openAt(x.device, x.tab || "");
    else if (x.page === "topology") { if (x.gateway) state.topo.gid = x.gateway; selectTab("topology"); return; }
    else if (x.page) {
      if (x.page === "cfg_general" && /^cluster\b/.test(x.title || "")) state.settingsTab = "cluster";
      selectTab(x.page);
    }
    if (x.find) flash(x.find);
  }

  // flash: once the page has drawn it, scroll to the visible row, field or line holding text, and light it for a moment
  function flash(text) {
    const want = String(text).toLowerCase(), until = Date.now() + 8000;
    const visible = (n) => n && n.getClientRects().length > 0;
    const look = () => {
      const main = document.getElementById("main");
      if (!main) return null;
      for (const f of main.querySelectorAll("input, textarea")) if (visible(f) && (f.value || "").toLowerCase().includes(want)) return f.closest("tr, label, .f") || f;
      for (const tr of main.querySelectorAll("tbody tr")) if (visible(tr) && tr.textContent.toLowerCase().includes(want)) return tr;
      const tw = document.createTreeWalker(main, NodeFilter.SHOW_TEXT);
      for (let t = tw.nextNode(); t; t = tw.nextNode()) if (t.nodeValue.toLowerCase().includes(want) && visible(t.parentElement)) return t.parentElement;
      return null;
    };
    const tick = () => {
      const n = look();
      if (n) {
        n.scrollIntoView({ block: "center", behavior: "smooth" });
        n.classList.remove("gs-flash"); void n.offsetWidth; n.classList.add("gs-flash");
        setTimeout(() => n.classList.remove("gs-flash"), 3000);
      } else if (Date.now() < until) setTimeout(tick, 200);
    };
    setTimeout(tick, 150);
  }

  return { el };
})();
