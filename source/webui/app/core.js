"use strict";
// InsightDirector web GUI: what every page shares (state, the API, drawing helpers, the shell, sign-in).  No framework, no
// innerHTML: every value from the server goes through textContent, so nothing it returns can inject markup.
//
// The GUI is classic scripts that share one global scope, loaded in order by index.html:
// this file, one file per page (each adds its view to VIEWS), and boot.js last.

const POLL_MS = 2000;
const state = { prefill: {}, topo: { list: [], gid: null, action: null }, session: null, tab: "dashboard", timer: null, cfg: null, cfgMode: "form", cfgInfo: null, usersTab: 0, devTab: 0,
  target: null, nodes: [], clustered: false }; // target: address of the node being driven, null = this one
const root = document.getElementById("app");

// Theme: Auto follows the system (prefers-color-scheme); Light and Dark force one.  The choice is kept in this browser only.
const THEMES = [["auto", "Auto"], ["light", "Light"], ["dark", "Dark"]];
const themeGet = () => { try { const t = localStorage.getItem("theme"); return THEMES.some(([k]) => k === t) ? t : "auto"; } catch (_) { return "auto"; } };
const themeApply = (t) => { if (t === "auto") delete document.documentElement.dataset.theme; else document.documentElement.dataset.theme = t; };
themeApply(themeGet());
function themeToggle() {
  const svg = (tag, a) => { const e = document.createElementNS("http://www.w3.org/2000/svg", tag); for (const k in a) e.setAttribute(k, a[k]); return e; };
  const ICON = {
    auto: () => [svg("circle", { cx: 8, cy: 8, r: 6 }), svg("path", { d: "M8 2a6 6 0 0 1 0 12z", fill: "currentColor" })],
    light: () => [svg("circle", { cx: 8, cy: 8, r: 3 }), ...[0, 45, 90, 135, 180, 225, 270, 315].map((a) => svg("path", { d: "M8 1.2v1.6", transform: "rotate(" + a + " 8 8)" }))],
    dark: () => [svg("path", { d: "M13.4 9.6A5.6 5.6 0 0 1 6.4 2.6a5.6 5.6 0 1 0 7 7z" })],
  };
  const btn = h("button", { class: "theme-btn", type: "button" });
  const draw = () => {
    const t = themeGet(), i = THEMES.findIndex(([k]) => k === t), next = THEMES[(i + 1) % THEMES.length];
    const s = svg("svg", { viewBox: "0 0 16 16", width: 16, height: 16, fill: "none", stroke: "currentColor", "stroke-width": 1.5, "stroke-linecap": "round", "aria-hidden": "true" });
    for (const e of ICON[t]()) s.append(e);
    btn.replaceChildren(s);
    btn.title = "Theme: " + THEMES[i][1] + (t === "auto" ? " (follows the system)" : "") + ". Click for " + next[1] + ".";
    btn.setAttribute("aria-label", btn.title);
  };
  btn.addEventListener("click", () => {
    const next = THEMES[(THEMES.findIndex(([k]) => k === themeGet()) + 1) % THEMES.length][0];
    try { if (next === "auto") localStorage.removeItem("theme"); else localStorage.setItem("theme", next); } catch (_) { /* no storage: lasts until reload */ }
    themeApply(next); draw();
  });
  draw();
  return h("div", { class: "nav-theme" }, btn);
}

// A small eye (struck through while the value is shown), drawn with DOM calls: no innerHTML.
function eyeIcon(struck) {
  const NS = "http://www.w3.org/2000/svg";
  const el = (n, a) => { const e = document.createElementNS(NS, n); for (const k in a) e.setAttribute(k, a[k]); return e; };
  const svg = el("svg", { viewBox: "0 0 24 24", width: "14", height: "14", fill: "none", stroke: "currentColor", "stroke-width": "2", "stroke-linecap": "round", "stroke-linejoin": "round", "aria-hidden": "true" });
  svg.append(el("path", { d: "M1.5 12S5.5 5 12 5s10.5 7 10.5 7-4 7-10.5 7S1.5 12 1.5 12z" }), el("circle", { cx: "12", cy: "12", r: "3" }));
  if (struck) svg.append(el("path", { d: "M3 3l18 18" }));
  return svg;
}

// Every password box except the sign-in one gets an eye button beside it, so a saved password, token or key can be read.
(function revealPasswords() {
  const decorate = (inp) => {
    if (inp._rv || inp.getAttribute("autocomplete") === "current-password") return;
    inp._rv = true;
    const b = document.createElement("button");
    b.type = "button"; b.className = "reveal"; b.title = "Show";
    b.append(eyeIcon(false));
    b.setAttribute("aria-pressed", "false");
    b.setAttribute("aria-label", "Show " + (inp.getAttribute("aria-label") || "value"));
    b.addEventListener("click", (e) => {
      e.preventDefault(); e.stopPropagation();
      const on = inp.type === "password";
      inp.type = on ? "text" : "password";
      b.title = on ? "Hide" : "Show";
      b.replaceChildren(eyeIcon(on));
      b.setAttribute("aria-pressed", String(on));
    });
    const wrap = document.createElement("span");
    wrap.className = "reveal-wrap";
    inp.replaceWith(wrap);
    wrap.append(inp, b);
  };
  const scan = (n) => {
    if (n.nodeType !== 1) return;
    if (n.matches("input[type=password]")) decorate(n);
    else n.querySelectorAll("input[type=password]").forEach(decorate);
  };
  new MutationObserver((ms) => ms.forEach((m) => m.addedNodes.forEach(scan))).observe(root, { childList: true, subtree: true });
})();

// The daemon puts its version in BUILD when it serves this file. After an upgrade the daemon restarts with a new
// interface; a page left open notices (the session says which version answers) and reloads itself, but not while
// a dialog is open, a field is being typed in, or a Configure page is open (it may hold changes not yet saved).
const BUILD = "@@BUILD@@";
let reloading = false;
function checkBuild(v) {
  if (reloading || BUILD.charAt(0) === "@" || !v || String(v) === BUILD) return;
  reloading = true;
  const go = () => {
    const a = document.activeElement, typing = a && (a.tagName === "TEXTAREA" || a.tagName === "SELECT" || (a.tagName === "INPUT" && a.type !== "checkbox" && a.type !== "radio" && a.type !== "button"));
    if (document.querySelector("dialog[open]") || typing || String(state.tab).startsWith("cfg")) { setTimeout(go, 3000); return; }
    location.reload();
  };
  go();
}
setInterval(() => {
  if (!state.session || document.hidden || reloading) return;
  api("GET", "/api/session", undefined, true).then((s) => checkBuild(s && s.version)).catch(() => { /* the daemon is restarting: look again next time */ });
}, 15000);

// ── DOM helper ────────────────────────────────────────────────────────────
function h(tag, attrs, ...kids) {
  const el = document.createElement(tag);
  for (const [k, v] of Object.entries(attrs || {})) {
    if (v === false || v == null) continue;
    if (k === "class") el.className = v;
    else if (k.startsWith("on")) { el.addEventListener(k.slice(2), v); (el.__on = el.__on || {})[k.slice(2)] = v; }
    else if (k === "value") el.value = v;
    else if (v === true) el.setAttribute(k, "");
    else el.setAttribute(k, v);
  }
  for (const kid of kids.flat(Infinity)) {
    if (kid == null || kid === false) continue;
    el.append(kid.nodeType ? kid : document.createTextNode(String(kid)));
  }
  return el;
}
const clear = (el) => { while (el.firstChild) el.removeChild(el.firstChild); return el; };
// A filter box: words must all match (AND, also written out); OR makes alternatives; a ! before a word (!dns), or NOT, means "does not match".
// "phx AND !dns" and "phx !dns" both find what has phx and not dns; "phx OR sea" finds either.  `match(test)` asks test(word) for each word.
function parseFilter(text) {
  const groups = [[]];
  let pend = false;   // a "not" waits for the word it applies to
  for (const raw of String(text || "").toLowerCase().split(/\s+/).filter(Boolean)) {
    if (raw === "and") { pend = false; continue; }
    if (raw === "or") { pend = false; if (groups[groups.length - 1].length) groups.push([]); continue; }
    if (raw === "not") { pend = !pend; continue; }
    const w = raw.replace(/^!+/, ""), neg = ((raw.length - w.length) % 2 === 1) !== pend;
    pend = false;
    if (w) groups[groups.length - 1].push({ w, neg });
  }
  const gs = groups.filter((g) => g.length);
  return { empty: !gs.length, match: (test) => !gs.length || gs.some((g) => g.every((t) => !!test(t.w) !== t.neg)) };
}
// Does text have the word?  A * in the word stands for any characters short of a space: phx*dir finds nphxflowdir01, and does not
// run from one column into the next.  Every list filter asks this.
function hasWord(text, w) {
  if (!w.includes("*")) return text.includes(w);
  return new RegExp(w.split(/\*+/).map((p) => p.replace(/[.+?^${}()|[\]\\]/g, "\\$&")).join("\\S*")).test(text);
}
function tagSuggest(input, tagsNow) {
  let pop = null, items = [], at = -1;
  const word = () => { const m = /[^\s,]*$/.exec(input.value); return m ? m[0] : ""; };
  const close = () => { if (pop) { pop.remove(); pop = null; } items = []; at = -1; };
  const pick = (t) => {
    input.value = input.value.slice(0, input.value.length - word().length) + t + " ";
    close();
    input.dispatchEvent(new Event("input", { bubbles: true }));
    input.focus();
  };
  const paint = () => { if (pop) [...pop.children].forEach((b, i) => b.classList.toggle("on", i === at)); };
  const open = (all) => {
    const w = word().toLowerCase(), have = new Set(input.value.split(/[\s,]+/).filter(Boolean).slice(0, -1).map((x) => x.toLowerCase()));
    if (!w && !all) return close();
    let tags = []; try { tags = tagsNow() || []; } catch (_) { /* a row that is not finished */ }
    items = [...new Set(tags)].filter((t) => !have.has(t.toLowerCase()) && t.toLowerCase() !== w && t.toLowerCase().includes(w)).sort((a, b) => (b.toLowerCase().startsWith(w) ? 1 : 0) - (a.toLowerCase().startsWith(w) ? 1 : 0) || a.localeCompare(b)).slice(0, 8);
    if (!items.length) return close();
    if (!pop) pop = h("div", { class: "tagpop", role: "listbox", "aria-label": "Tags in use" });
    clear(pop).append(...items.map((t) => h("button", { type: "button", role: "option", tabindex: "-1", onmousedown: (e) => { e.preventDefault(); pick(t); } }, t)));
    const r = input.getBoundingClientRect();
    pop.style.left = r.left + "px"; pop.style.top = r.bottom + 2 + "px"; pop.style.minWidth = r.width + "px";
    (input.closest("dialog") || document.body).append(pop);
    at = -1;
  };
  input.setAttribute("autocomplete", "off");
  input.addEventListener("input", () => open(false));
  input.addEventListener("blur", close);
  input.addEventListener("keydown", (e) => {
    if (e.key === "ArrowDown" && !pop) { open(true); if (pop) { at = 0; paint(); e.preventDefault(); } return; }
    if (!pop) return;
    if (e.key === "ArrowDown" || e.key === "ArrowUp") { e.preventDefault(); at = (at + (e.key === "ArrowDown" ? 1 : -1) + items.length) % items.length; paint(); }
    else if ((e.key === "Enter" || e.key === "Tab") && at >= 0) { e.preventDefault(); pick(items[at]); }
    else if (e.key === "Escape") { e.preventDefault(); e.stopPropagation(); close(); }
  });
}

// A box of tags as pills: type a tag, then a space, a comma or Enter to make it a pill; the x on a pill removes it; Backspace in the empty box takes the last one back.
// The tags already in use are offered while typing (tagsNow()).  `.value` is the tags separated by spaces (what the daemon's lists are saved from).
function tagPicker(list, onChange, tagsNow, label) {
  let items = [...new Set((list || []).filter(Boolean))];
  const el = h("div", { class: "devpick tagpick", role: "group", "aria-label": label || "Tags" });
  const input = h("input", { type: "text", autocomplete: "off", spellcheck: "false", "aria-label": "Add a tag", title: "Type a tag such as site=dc1, then a space or Enter. Tags in use are offered." });
  tagSuggest(input, () => (tagsNow ? tagsNow() : []).filter((t) => !items.includes(t)));
  function draw() {
    clear(el).append(...items.map((x) => h("span", { class: "pill info" }, x, h("button", { type: "button", "aria-label": "Remove " + x, title: "Remove " + x, onclick: () => set(items.filter((y) => y !== x), true) }, "\u00d7"))), input);
    input.placeholder = items.length ? "" : "add tag";
  }
  function set(next, focus) {
    items = next;
    draw();
    onChange(items);
    el.dispatchEvent(new Event("change", { bubbles: true }));
    if (focus) input.focus();
  }
  function add(focus) {
    const w = input.value.split(/[\s,]+/).filter(Boolean);
    input.value = "";
    if (!w.length) return false;
    const next = [...items];
    for (const x of w) if (!next.includes(x)) next.push(x);
    set(next, focus);
    return true;
  }
  input.addEventListener("input", () => { if (/[\s,]/.test(input.value)) add(true); });   // a space or a comma, a paste, or a choice from the list
  input.addEventListener("keydown", (e) => {
    if (e.defaultPrevented) return;
    if (e.key === "Enter" && input.value.trim()) { e.preventDefault(); e.stopPropagation(); add(true); }
    else if (e.key === "Backspace" && !input.value && items.length) set(items.slice(0, -1), true);
  });
  input.addEventListener("change", (e) => { e.stopPropagation(); add(false); });
  Object.defineProperty(el, "value", { get: () => items.concat(input.value.split(/[\s,]+/).filter(Boolean)).join(" "), configurable: true });
  draw();
  return el;
}
// The device platforms an NMS polls (device/): what the list says, by the stored name; a new device starts with the first.
const PORT_DEF = { ios: "161", junos: "3443", technitium: "53443", linux: "22", windows: "22", winrm: "5986", proxmox: "8006", pdm: "8443", pbs: "8007", ping: "", dns: "53", http: "", tcp: "" };   // the API port of a platform that is not 443 (ping has none)
const portDef = (platform) => (platform in PORT_DEF ? PORT_DEF[platform] : "443");
const NO_LOGIN = new Set(["tools", "ping", "dns", "http", "tcp"]);   // platforms that work without a login (device.NoLogin)
// the port numbers typed for a TCP ports device (device.PortCheck); null when one of them is not a port, or there are too many
const portList = (s) => {
  const out = [];
  for (const t of String(s || "").split(/[\s,;]+/).filter(Boolean)) {
    const m = /^(?:tcp\/)?(\d{1,5})$/i.exec(t), n = m ? Number(m[1]) : 0;
    if (n < 1 || n > 65535) return null;
    if (!out.some((p) => p.port === n)) out.push({ proto: "tcp", port: n });
  }
  return out.length > 64 ? null : out;
};
const PORTS_NEEDED = "Give the TCP ports to test: numbers from 1 to 65535, separated by spaces or commas (up to 64).";
// Dates read year first everywhere: 2026/12/09, and with a time 2026/12/09 1:55:45 PM (the time as the browser writes it).  t is
// anything new Date takes; opts are toLocaleTimeString's (timeZone "UTC" turns the date too).  CSV files, file names and the
// browser's own date boxes keep 2026-12-09.
const two = (n) => String(n).padStart(2, "0");
const dateYmd = (t, utc) => { const d = new Date(t); return utc ? d.getUTCFullYear() + "/" + two(d.getUTCMonth() + 1) + "/" + two(d.getUTCDate()) : d.getFullYear() + "/" + two(d.getMonth() + 1) + "/" + two(d.getDate()); };
const dateTime = (t, opts) => dateYmd(t, !!opts && opts.timeZone === "UTC") + " " + new Date(t).toLocaleTimeString([], opts);
const monthDay = (t) => { const d = new Date(t); return two(d.getMonth() + 1) + "/" + two(d.getDate()); };   // a chart's axis, where a year does not fit
const SERVICE_ADDR = { meraki: "api.meraki.com" };   // the API address of a platform that is a cloud service
// how an SNMP device may be backed up: the option backup_platform
const BACKUP_PLATFORMS = ["iosxe", "ios", "nxos", "eos", "aoscx", "junos", "fortios", "panos", "bigip"];
const BACKUP_LABEL = { "": "(not backed up this way)", ios: "Cisco IOS (SSH)", iosxe: "Cisco IOS XE (SSH)", nxos: "Cisco NX-OS", eos: "Arista EOS", aoscx: "Aruba CX", junos: "Juniper Junos", fortios: "FortiOS", panos: "PAN-OS", bigip: "F5 BIG-IP" };
const PLATFORM_LABEL = {
  aci: "Cisco ACI", aoscx: "ArubaOS-CX", bigip: "F5 BigIP", eos: "Arista EOS", fortiap: "Fortinet FortiAP", fortios: "Fortinet FortiOS", ios: "SNMP (any vendor)", iosxe: "Cisco IOS-XE",
  junos: "Juniper Junos", linux: "Linux (SSH)", meraki: "Cisco Meraki", nios: "Infoblox NIOS", nxos: "Cisco NX-OS", panos: "Palo Alto PanOS", dns: "DNS check", http: "HTTP(S) check", ping: "Ping (up or down)", tcp: "TCP ports (no ping)", technitium: "Technitium DNS", windows: "Windows (SSH)", winrm: "Windows (WinRM)",
  flowdir: "FlowDirector (flows)", logdir: "LogDirector (logs)", cfgdir: "ConfigDirector (configs)",   // the collectors a device's Flows and Logs tabs read (nms/collect.go)
  // servers devices are imported from (IMPORT_FROM)
  observium: "Observium", ipfabric: "IP Fabric", centreon: "Centreon", panorama: "Palo Alto Panorama", proxmox: "Proxmox VE", pdm: "Proxmox Datacenter Manager", pbs: "Proxmox Backup Server", vcenter: "VMware vCenter", xcpng: "XCP-ng",
  afc: "Aruba Fabric Composer", unimus: "Unimus", device42: "Device42",
};
// A DNS check's own fields, kept as options of the device (device/dnscheck.go).
// the platforms devices can be imported from (device.ImportSources)
const IMPORT_FROM = new Set(["observium", "ipfabric", "centreon", "panorama", "pdm", "afc", "unimus", "device42", "proxmox", "vcenter"]);
const DNS_TYPES = ["A", "AAAA", "CNAME", "MX", "NS", "PTR", "SOA", "SRV", "TXT"];
const DNS_KEYS = ["question", "type", "expect"];
// An HTTP check's own fields (device/httpcheck.go); host, method and cert_days stay in the options line.
const HTTP_KEYS = ["scheme", "path", "status", "expect"];
const httpOptions = (v) => ({ ...(v.hs === "http" ? { scheme: "http" } : {}), ...(v.hp && v.hp !== "/" ? { path: v.hp } : {}), ...(v.ht ? { status: v.ht } : {}), ...(v.he ? { expect: v.he } : {}) });
// A device's options as one line, key=value separated by spaces; a value with spaces is written in quotes.
const fmtOpts = (o) => Object.entries(o || {}).map(([a, b]) => a + "=" + (/\s/.test(b) ? '"' + b + '"' : b)).join(" ");
// parseOpts reads that line: the options, and whether something in it was not a key=value pair.
function parseOpts(line) {
  const opts = {};
  let bad = false;
  for (const p of String(line || "").match(/[^\s="]+="[^"]*"(?=\s|$)|\S+/g) || []) {
    const m = /^([a-z_]{1,32})=(?:"([^"]{1,500})"|(\S{1,500}))$/.exec(p);
    if (m) opts[m[1]] = m[2] !== undefined ? m[2] : m[3]; else bad = true;
  }
  return { opts, bad };
}
const platformName = (p) => PLATFORM_LABEL[p] || p;
const PLATFORMS = Object.keys(PLATFORM_LABEL).sort((a, b) => PLATFORM_LABEL[a].localeCompare(PLATFORM_LABEL[b]));   // as the person reads them

// A box to choose one of a list by typing: the list under it keeps what holds every word typed (in the name shown or in the stored one), a click opens all of it.
// It stands in for a select: `value` is the stored value of the choice, and "change" is sent when another one is chosen.  Leaving the box with
// something typed takes the only match, or puts the choice back.
function filterSelect(values, value, attrs) {
  const label = (v) => PLATFORM_LABEL[v] || v;
  const inp = h("input", { type: "text", class: "filtersel", role: "combobox", "aria-expanded": "false", "aria-autocomplete": "list", autocomplete: "off", spellcheck: "false", ...(attrs || {}) });
  const text = Object.getOwnPropertyDescriptor(HTMLInputElement.prototype, "value");
  const shown = () => text.get.call(inp), show = (t) => text.set.call(inp, t);
  let cur = value, pop = null, items = [], at = -1, typed = false, own = false;
  Object.defineProperty(inp, "value", { get: () => cur, set: (v) => { cur = v; typed = false; show(label(v)); } });
  inp.shown = shown;
  show(label(cur));
  const find = (t) => {
    const q = parseFilter(t), w = t.trim().toLowerCase();
    const rank = (v) => (v.toLowerCase() === w || label(v).toLowerCase() === w ? 0 : label(v).toLowerCase().startsWith(w) || v.toLowerCase().startsWith(w) ? 1 : 2);
    const l = values.filter((v) => q.match((x) => (label(v) + " " + v).toLowerCase().includes(x)));
    return w ? l.map((v, i) => [rank(v), i, v]).sort((a, b) => a[0] - b[0] || a[1] - b[1]).map((x) => x[2]) : l;
  };
  const away = (e) => { if (e.target !== inp && !(pop && pop.contains(e.target))) close(); };   // the page scrolled away under the list (a long name scrolls in its box too: that is nothing)
  function close() {
    if (!pop) return;
    pop.remove(); pop = null; items = []; at = -1;
    inp.setAttribute("aria-expanded", "false");
    window.removeEventListener("scroll", away, true); window.removeEventListener("resize", close);
  }
  function choose(v) {
    const was = cur;
    inp.value = v;
    close();
    if (v !== was) { own = true; try { inp.dispatchEvent(new Event("change", { bubbles: true })); } finally { own = false; } }
  }
  const paint = () => { if (pop) [...pop.children].forEach((b, i) => { const on = i === at; b.classList.toggle("on", on); if (on) b.scrollIntoView({ block: "nearest" }); }); };
  function open() {
    items = find(typed ? shown() : "");
    if (!pop) {
      // the mouse down must not take the focus from the box (that would close the list), on its scroll bar too
      pop = h("div", { class: "tagpop", role: "listbox", "aria-label": inp.getAttribute("aria-label") || "Choices", onmousedown: (e) => e.preventDefault() });
      (inp.closest("dialog") || document.body).append(pop);
      inp.setAttribute("aria-expanded", "true");
      window.addEventListener("scroll", away, true); window.addEventListener("resize", close);
    }
    clear(pop).append(...(items.length ? items.map((v) => h("button", { type: "button", role: "option", tabindex: "-1", onclick: () => choose(v) }, label(v))) : [h("div", { class: "none" }, "No match")]));
    const r = inp.getBoundingClientRect(), below = window.innerHeight - r.bottom, up = below < pop.offsetHeight + 6 && r.top > below;
    pop.style.left = r.left + "px"; pop.style.minWidth = r.width + "px";
    pop.style.top = (up ? Math.max(4, r.top - pop.offsetHeight - 2) : r.bottom + 2) + "px";
    at = typed ? (items.length ? 0 : -1) : items.indexOf(cur);
    paint();
  }
  // what is typed is a filter, not yet a choice: a page that saves on input or change must not hear of it
  inp.addEventListener("input", (e) => { e.stopImmediatePropagation(); typed = true; open(); });
  inp.addEventListener("change", (e) => { if (!own) e.stopImmediatePropagation(); });
  inp.addEventListener("focus", () => inp.select());
  inp.addEventListener("mousedown", (e) => {   // opens and closes like a select; while something is typed the click only moves the caret
    if (e.button !== 0 || typed || e.ctrlKey || e.metaKey || e.shiftKey) return;   // those pick rows of a table
    e.preventDefault();   // or the browser drops the selection when the button goes up
    inp.focus(); inp.select();
    if (pop) close(); else open();
  });
  inp.addEventListener("blur", () => {
    const l = typed && shown().trim() ? find(shown()) : [], w = shown().trim().toLowerCase();
    close();
    if (l.length && (l.length === 1 || l[0].toLowerCase() === w || label(l[0]).toLowerCase() === w)) choose(l[0]);
    else inp.value = cur;
  });
  inp.addEventListener("keydown", (e) => {
    if (e.key === "ArrowDown" || e.key === "ArrowUp") {
      e.preventDefault(); e.stopPropagation();
      if (!pop) { open(); return; }
      if (items.length) { at = at < 0 ? 0 : (at + (e.key === "ArrowDown" ? 1 : -1) + items.length) % items.length; paint(); }
    } else if (pop && e.key === "Enter") { e.preventDefault(); e.stopPropagation(); if (at >= 0) choose(items[at]); } else if (pop && e.key === "Tab") { if (at >= 0 && (typed || items[at] !== cur)) choose(items[at]); } else if (e.key === "Escape" && (pop || typed)) { e.preventDefault(); e.stopPropagation(); inp.value = cur; close(); inp.select(); }
  });
  return inp;
}

// morph makes the children of dst the same as the children of src, reusing the elements that are already there (only
// their text and attributes are patched).  A page that is redrawn on a timer uses it so that what the browser keeps
// about an element survives the redraw: the position of a horizontal scroll bar, a text selection.  Emptying a
// container and building it again, which these pages did, destroys every scroll box in it, so a scroll bar that had been
// moved sprang back and the bars flashed on every redraw.  Only for markup without event handlers: the handlers are
// not copied.  An inline style is skipped too (the page's policy allows it only through the CSSOM, so the caller sets it).
function morph(dst, src) {
  const from = Array.from(src.childNodes);
  from.forEach((s, i) => {
    const d = dst.childNodes[i];
    if (!d) { dst.appendChild(s); return; }
    if (d.nodeType !== s.nodeType || d.nodeName !== s.nodeName) { dst.replaceChild(s, d); return; }
    if (s.nodeType !== 1) { if (d.nodeValue !== s.nodeValue) d.nodeValue = s.nodeValue; return; }
    for (const at of Array.from(d.attributes)) if (at.name !== "style" && !s.hasAttribute(at.name)) d.removeAttribute(at.name);
    for (const at of Array.from(s.attributes)) if (at.name !== "style" && d.getAttribute(at.name) !== at.value) d.setAttribute(at.name, at.value);
    // handlers: the new element's replace the old ones (they close over the new data)
    const dOn = d.__on || {}, sOn = s.__on || {};
    for (const ev of Object.keys(dOn)) if (dOn[ev] !== sOn[ev]) d.removeEventListener(ev, dOn[ev]);
    for (const ev of Object.keys(sOn)) if (dOn[ev] !== sOn[ev]) d.addEventListener(ev, sOn[ev]);
    d.__on = sOn;
    // form state is a property, not an attribute; what the person is typing into is left alone
    if (d.nodeName === "INPUT" && d !== document.activeElement) { if (d.type === "checkbox" || d.type === "radio") d.checked = s.checked; else if (d.value !== s.value) d.value = s.value; }
    if (d.nodeName === "INPUT" || d.nodeName === "BUTTON") d.disabled = s.disabled;
    morph(d, s);
  });
  while (dst.childNodes.length > from.length) dst.removeChild(dst.lastChild);
}
// fill(el, ...kids): what `clear(el).append(...kids)` does, but el keeps the elements it already has (see morph), so the
// scroll boxes inside it are not destroyed and re-created by every poll.
const fill = (el, ...kids) => { morph(el, h("div", {}, ...kids)); return el; };
// tc(text): a card heading in title case ("Upload a release" -> "Upload a Release").  Short joining words stay small (but not
// first); a word that already has a capital after its first letter (BGP, NTS, GUI) is left as it is, and so is what follows a
// hyphen ("Kiss-o'-death", "Policy-Based").
const SMALL_WORDS = new Set(["a", "an", "and", "as", "at", "but", "by", "for", "in", "nor", "of", "on", "or", "per", "the", "to", "via", "vs"]);
const tc = (t) => (typeof t !== "string" ? t : t.replace(/(?<![\w'’-])[A-Za-z][A-Za-z'’]*/g, (w, i) => ((i > 0 && SMALL_WORDS.has(w)) || /[A-Z]/.test(w.slice(1)) ? w : w[0].toUpperCase() + w.slice(1))));
// Width (in chart units) the y-axis labels need: the chart's left margin grows with the longest label so big
// numbers are never cut off.  ~6.6 units a character at the 11px axis font, plus the gap and a little edge room.
const axisMargin = (labels, min) => Math.max(min, Math.ceil(Math.max(0, ...labels.map((t) => String(t).length)) * 6.6) + 14);
const pill = (text, kind) => h("span", { class: "pill " + (kind || "") }, text);
// what lldpd is doing on a node (GET /api/lldp), in a few words; the same as `indir --lldp`
const lldpWords = (st) => !st.installed ? "lldpd is not installed on this node"
  : st.deferred ? (st.running ? "Running, managed in DNSDirector on this host" : "Stopped: DNSDirector is on this host and decides")
  : st.running ? "Running" : st.enabled ? "Stopped: see the log" : "Stopped";

// ── API ───────────────────────────────────────────────────────────────────
// Everything follows the node picked in the top bar (relayed through the node
// you are logged in to) except the login itself.  The picker's own list of
// nodes is asked of the login node explicitly (api(..., true)).
const LOCAL_API = /^\/api\/(login|logout|session|proxy|log\/note|tshoot\/download)(\/|\?|$)/;
// The Node menu's "Cluster" entry: Monitor ▸ Node shows every node's numbers added together (the node you are logged in to
// asks the others), Monitor ▸ Capture captures on every node, and Monitor ▸ Log shows every node's lines together.  Only those pages offer it, and only their requests change;
// anything else a page asks goes to this node as before.
const CLUSTER = "*cluster";
// Node and Capture also offer each gateway: the nodes that serve it, together like Cluster.
const GW = "*gw:";
const GW_TABS = ["host", "capture"];   // the pages that offer the gateways
const isGw = () => typeof state.target === "string" && state.target.startsWith(GW);
const gwTitle = (g) => g.name || String(g.vip4 || g.vip6 || "").split("/")[0] || "gateway " + g.group_id;
const gwItems = () => (state.gws || []).map((g) => {
  const n = state.nodes.filter((p) => !(g.excluded_nodes || []).includes(p.node_id)).length;
  return n ? [GW + g.group_id, "Gateway " + gwTitle(g) + " (" + n + ")", false] : null;
}).filter(Boolean);
const CLUSTER_TABS = ["host", "capture", "log"];
const CLUSTER_API = [[/^\/api\/host(\?|$)/, "/api/clusterhost"]];
function route(path) {
  if (isGw()) { const to = /^\/api\/host(\?|$)/.test(path) ? "/api/clusterhost" : ""; return to ? path.replace(/^\/api\/[a-z]+/, to) + (path.includes("?") ? "&" : "?") + "gw=" + encodeURIComponent(state.target.slice(GW.length)) : path; }
  if (state.target === CLUSTER) {
    for (const [re, to] of CLUSTER_API) if (re.test(path)) return path.replace(/^\/api\/[a-z]+/, to);
    return path;
  }
  if (!state.target || LOCAL_API.test(path)) return path;
  return "/api/proxy?node=" + encodeURIComponent(state.target) + "&path=" + encodeURIComponent(path);
}
// The token this tab holds can go stale while the session lives on: the cookie is shared by every tab, so a sign-in in another tab
// (or a node that restarted and was signed in to again) leaves this one with a token the daemon no longer accepts.  The daemon answers
// 403 "missing or invalid CSRF token"; ask who we are now, take the current token and send the request once more.
const csrfRefused = (res, data) => res.status === 403 && data && /CSRF token/.test(data.error || "");
async function refreshCsrf() {
  try {
    const r = await fetch("/api/session", { credentials: "same-origin" });
    if (!r.ok) return false;
    const j = await r.json();
    if (!j || !j.csrf || !state.session || j.csrf === state.session.csrf) return false;
    state.session.csrf = j.csrf;
    return true;
  } catch (_) { return false; }
}
async function api(method, path, body, local, retried, signal) {
  const orig = path;
  if (!local) path = route(path);
  const headers = {};
  if (body !== undefined) headers["Content-Type"] = "application/json";
  if (state.session && method !== "GET") headers["X-CSRF-Token"] = state.session.csrf;
  const res = await fetch(path, {
    method, headers, credentials: "same-origin", signal,
    body: body === undefined ? undefined : JSON.stringify(body),
  });
  let data = null;
  try { data = await res.json(); } catch (_) { /* non-JSON error */ }
  if (res.status === 401 && orig !== "/api/login") {
    stopAllTimers();
    state.session = null;
    showLogin();
    throw new Error("unauthenticated");
  }
  if (!retried && method !== "GET" && csrfRefused(res, data) && await refreshCsrf()) return api(method, orig, body, local, true, signal);
  if (!res.ok) {
    const err = new Error((data && data.error) || res.statusText || "request failed");
    err.status = res.status;
    err.data = data;
    throw err;
  }
  return data;
}

// Upload raw bytes (release archive); the CSRF token still applies.
async function apiUpload(path, file, retried) {
  const res = await fetch(route(path), {
    method: "POST", credentials: "same-origin",
    headers: { "Content-Type": "application/octet-stream", "X-CSRF-Token": state.session.csrf },
    body: file,
  });
  let data = null;
  try { data = await res.json(); } catch (_) { /* non-JSON error */ }
  if (res.status === 401) { stopAllTimers(); state.session = null; showLogin(); throw new Error("unauthenticated"); }
  if (!retried && csrfRefused(res, data) && await refreshCsrf()) return apiUpload(path, file, true);
  if (!res.ok) throw new Error((data && data.error) || res.statusText || "upload failed");
  return data;
}

// Download a file the daemon builds (a capture): fetched with the session, named by the server's Content-Disposition.
async function apiDownload(path, fallback) {
  const res = await fetch(route(path), { credentials: "same-origin" });
  if (res.status === 401) { stopAllTimers(); state.session = null; showLogin(); throw new Error("unauthenticated"); }
  if (!res.ok) {
    let data = null;
    try { data = await res.json(); } catch (_) { /* not JSON */ }
    throw new Error((data && data.error) || res.statusText || "download failed");
  }
  const m = /filename="?([^";]+)"?/.exec(res.headers.get("Content-Disposition") || "");
  const a = h("a", { href: URL.createObjectURL(await res.blob()), download: m ? m[1] : fallback });
  document.body.append(a); a.click(); a.remove();
  setTimeout(() => URL.revokeObjectURL(a.href), 4000);
}

// ── login ─────────────────────────────────────────────────────────────────
function showLogin(message) {
  stopAllTimers();
  // Already showing the form (a late 401 from a request still in flight): leave
  // it alone, so nothing being typed is wiped.
  if (!message && root.querySelector("form input[name=username]")) return;
  clear(root);
  const err = h("div", { class: "notice bad hidden", role: "alert" });
  if (message) { err.textContent = message; err.classList.remove("hidden"); }
  const user = h("input", { type: "text", name: "username", autocomplete: "username", required: true, autofocus: true, autocapitalize: "none", spellcheck: "false" });
  const pass = h("input", { type: "password", name: "password", autocomplete: "current-password", required: true });
  const btn = h("button", { class: "btn primary", type: "submit" }, "Log in");
  let lockTimer = null;
  const setLocked = (on) => { user.disabled = pass.disabled = btn.disabled = on; };
  // Locked out: disable the form and count down to the end of the lockout.
  function lockFor(secs) {
    const end = Date.now() + secs * 1000;
    setLocked(true);
    clearInterval(lockTimer);
    const tick = () => {
      const left = Math.ceil((end - Date.now()) / 1000);
      if (!form.isConnected) { clearInterval(lockTimer); return; }
      if (left <= 0) {
        clearInterval(lockTimer);
        setLocked(false);
        err.classList.add("hidden");
        user.focus();
        return;
      }
      err.textContent = "Too many failed attempts.";
      err.classList.remove("hidden");
    };
    tick();
    lockTimer = setInterval(tick, 1000);
  }
  const form = h("form", {
    onsubmit: async (e) => {
      e.preventDefault();
      btn.disabled = true;
      err.classList.add("hidden");
      try {
        state.session = await api("POST", "/api/login", { username: user.value, password: pass.value });
        checkBuild(state.session.version);
        pass.value = "";
        showShell();
      } catch (ex) {
        pass.value = "";
        const d = ex.data || {};
        // a wrong name or password, not a server that is busy or away: the box shakes.  From here and not from the style sheet, so that it
        // does on a system that asks for less motion too.
        if (ex.status === 401 || ex.status === 429) form.closest(".card").animate([0, -12, 12, -12, 12, -12, 12, -6, 0].map((x) => ({ transform: "translateX(" + x + "px)" })), { duration: 500, easing: "ease-in-out" });
        if (ex.status === 429 && d.retry_after) { lockFor(d.retry_after); return; }
        err.textContent = ex.message;
        err.classList.remove("hidden");
        pass.focus();
        btn.disabled = false;
      }
    },
  },
    h("label", { class: "f" }, "Username", user),
    h("label", { class: "f" }, "Password", pass),
    btn);
  const ssoBox = h("div", { class: "sso-buttons hidden" });
  root.append(h("div", { class: "login-wrap" }, h("div", { class: "login" },
    h("div", { class: "card" }, h("div", { class: "body" },
      h("h1", {}, "InsightDirector"),
      form, ssoBox)), err)));
  user.focus();
  // back from a failed single sign-on: say why
  try {
    const sp = new URLSearchParams(location.search);
    if (sp.get("sso_error")) { err.textContent = sp.get("sso_error"); err.classList.remove("hidden"); history.replaceState(null, "", location.pathname); }
  } catch (_) { /* no message */ }
  // already locked out (page reloaded)? show it before anything is typed
  fetch("/api/login/state", { credentials: "same-origin" }).then((r) => r.json()).then((d) => {
    if (d.locked && d.retry_after) lockFor(d.retry_after);
    // the providers that are set up: a full-page trip to the provider and back (no script on the way)
    for (const p of d.sso || []) ssoBox.append(h("a", { class: "btn sso", href: "/api/sso/start?p=" + encodeURIComponent(p.id) }, "Sign in with " + p.title));
    if ((d.sso || []).length) ssoBox.classList.remove("hidden");
  }).catch(() => { /* the form still works */ });
}

// ── shell / navigation ────────────────────────────────────────────────────
// Sidebar groups: one open at a time; the group holding the current page is open.
// Topology comes first; its items are the gateways themselves (filled in from the daemon).
const TOPO = "Topology";
const DASH = "Dashboard";   // its own entry above Topology: no list under it
const DEVS = "Devices";     // Monitor ▸ Devices, on its own under the Dashboard (v33): no list under it either
const NAV_GROUPS = [
  ["Configure", [["cfg_general", "Settings"], ["cfg_groups", "Gateways"], ["cfg_mcp", "MCP"], ["cfg_privacy", "Privacy"], ["cfg_devices", "Devices"], ["cfg_web", "Web GUI"], ["cfg_monitoring", "Monitoring"], ["cfg_alerts", "Alerts"], ["cfg_billing", "Billing"], ["cfg_backup", "Backup"], ["anycast", "Anycast"], ["users", "Users"]]],
  ["Operate", [["node", "Node"], ["cluster", "Cluster"], ["anycastop", "Anycast"], ["scheduler", "Scheduler"], ["speedtest", "Speed Test"], ["history", "History"], ["updates", "Upgrade"]]],
  ["Monitor", [["events", "Events"], ["logs", "Device logs"], ["mcpusage", "MCP"], ["host", "Node"], ["gateways", "Gateways"], ["nodes", "Cluster"], ["anycaststatus", "Anycast"], ["subnets", "Subnets"], ["alerts", "Alerts"], ["billing", "Billing"], ["capture", "Capture"], ["log", "Log"]]],
];
const TABS = [["dashboard", DASH], ["devices", DEVS], ["topology", TOPO], ["map", "Map"]].concat(NAV_GROUPS.flatMap(([, items]) => items));
const groupOf = (id) => (id === "dashboard" ? DASH : id === "devices" ? DEVS : id === "topology" || id === "map" ? TOPO : (NAV_GROUPS.find(([, items]) => items.some(([i]) => i === id)) || [null])[0]);
const onDrawing = () => state.tab === "topology" || state.tab === "map";   // the search box filters what is drawn there
const bareIP = (a) => (a || "").split("/")[0];

// The gateways listed under Topology: bare address, a status dot, nothing else.
async function refreshTopoNav() {
  try {
    // always the node you signed in to, and the gateway's state for the cluster as a whole (from its nodes), so the dot does not change with the Node menu
    const r = await api("GET", "/api/canvas?own=1", undefined, true);
    const sp = root.querySelector('.nav-item[data-tab="speedtest"]');
    if (sp) sp.classList.toggle("hidden", !r.speedtest);   // in the menu while it is on
    state.topo.list = (r.data || []).map((g) => ({ id: g.group_id, label: g.name || bareIP(g.vip4) || bareIP(g.vip6) || "gateway " + g.group_id,
      status: g.cluster_status || g.status, title: "Group " + g.group_id + (g.name ? " · " + (bareIP(g.vip4) || bareIP(g.vip6)) : "") + " — " + (g.cluster_status ? g.cluster_detail : g.detail) }));
  } catch (_) { return; }
  state.topo.list.sort((a, b) => a.label.localeCompare(b.label, undefined, { numeric: true, sensitivity: "base" }) || a.id - b.id);   // alphabetical (10.0.0.2 before 10.0.0.10)
  if (!state.topo.list.some((g) => g.id === state.topo.gid)) state.topo.gid = state.topo.list.length ? state.topo.list[0].id : null;
  renderTopoNav();
}
// An info alert is a notice (a device restarted): it is listed, and counts nowhere as needing attention.
const wantsAttention = (a) => a.severity !== "info";
// A red warning triangle on Monitor ▸ Alerts (and on the Monitor heading, which may be folded) while the node picked in the top bar has an alert
// that is open, not acknowledged and not silenced, info aside.
const alertMark = () => {
  const m = h("span", { class: "alert-mark", role: "img", title: "There is an alert that needs attention", "aria-label": "alert" });
  m.innerHTML = '<svg viewBox="0 0 16 16" width="15" height="15" aria-hidden="true"><path d="M8 1.4 15 14H1z" fill="#fff" stroke="#d32f2f" stroke-width="1.6" stroke-linejoin="round"/><path d="M8 5.9v3.9M8 11.3v1" stroke="#d32f2f" stroke-width="1.7" stroke-linecap="round"/></svg>';
  return m;
};
// Alerts are kept by each node (about itself and the devices it polls), so the page and the mark ask every node and join the answers;
// an action goes to the node that holds the alert.  Not in a cluster: this node's own.  The last answer is kept (alertsAll.last), so
// that a view can draw at once and not wait for the slowest node.
const ALERTS_HELD = 120000;   // how long a silent node's last alerts stay on the page (ms)
const viaNode = (n, path) => (n.self ? path : "/api/proxy?node=" + encodeURIComponent(n.addr) + "&path=" + encodeURIComponent(path));
// The node the page is on asks the others (GET /api/alerts/all): one answer, and a short one when nothing changed.
// closed: the closed alerts too (only the lists that show them ask for those); fresh: ask the nodes now (after an action).
async function alertsAll({ closed = false, fresh = false } = {}) {
  const kinds = (alertsAll.kinds = alertsAll.kinds || {}), k = (kinds[closed] = kinds[closed] || { asked: 0, kept: 0, held: new Map() });
  const asked = ++k.asked, prev = k.last;
  const names = JSON.stringify(state.nodes.map((n) => [n.addr, n.hostname, n.self]));   // the rows say the nodes' names
  const have = prev && !prev.down.length && k.names === names ? k.sig : "";
  const r = (await api("GET", "/api/alerts/all?closed=" + (closed ? 1 : 0) + (fresh ? "&fresh=1" : "") + (have ? "&have=" + have : ""), undefined, true)).data;
  if (r.same) {
    const out = { ...prev, now: r.now };
    if (asked >= k.kept) { k.kept = asked; k.last = out; if (!closed) alertsAll.last = out; }
    return out;
  }
  const got = r.nodes.map((x) => ({ n: state.nodes.find((n) => n.addr === x.addr) || { addr: x.addr, hostname: x.name, self: !!x.self }, v: x.v, err: x.error }));
  // A node that misses one question keeps its last answer for a while: left out, its alerts would come and go with each poll and
  // the counts would jump.  An answer older than ALERTS_HELD is dropped, so a node that is really gone leaves the list.
  const held = k.held;
  for (const x of got) {
    if (x.n.self) continue;
    const h = held.get(x.n.addr);
    if (x.v) held.set(x.n.addr, { v: x.v, at: Date.now() });
    else if (h && Date.now() - h.at < ALERTS_HELD) x.old = h.v;
  }
  const ok = got.filter((x) => x.v || x.old);
  if (!ok.length) throw new Error((got[0] && got[0].err) || "no node answered");
  const first = ok.find((x) => x.n.self) || ok[0];
  const out = { node: first.v.node, now: first.v.now, rules: first.v.rules, alerts: [], silences: [], down: got.filter((x) => !x.v).map((x) => ({ node: nodeLabel(x.n), error: x.err + (x.old ? "; its last answer is shown" : "") })), clustered: r.nodes.length > 1 };
  for (const { n, v: now, old } of ok) {
    const v = now || old;
    for (const a of v.alerts || []) out.alerts.push({ ...a, _addr: n.addr, _self: !!n.self, _node: nodeLabel(n.addr ? n : null) === "this node" ? v.node : nodeLabel(n) });
    for (const s of v.silences || []) out.silences.push({ ...s, _node: nodeLabel(n.addr ? n : null) === "this node" ? v.node : nodeLabel(n) });
  }
  out.alerts = mergeAlerts(out.alerts);
  const rank = { critical: 0, warning: 1, info: 2 };
  out.alerts.sort((a, b) => (!!a.closed - !!b.closed) || ((rank[a.severity] ?? 3) - (rank[b.severity] ?? 3)) || b.opened - a.opened);
  if (asked >= k.kept) { k.kept = asked; k.last = out; k.sig = r.sig; k.names = names; if (!closed) alertsAll.last = out; }   // a late answer to an older question is not kept
  return out;
}
// The device list (GET /api/nms/devices), of which only the rows that changed since the last one are sent.  What it gives has every row; the
// rows are shared between the views, so none of them may change one.
async function devicesList() {
  const kept = (devicesList.kept = devicesList.kept || new Map()), at = state.target || "", c = kept.get(at);
  const r = await api("GET", "/api/nms/devices?have=" + (c ? c.tok : "")), d = r.data;
  let rows = d.devices;
  if (!rows) {
    const now = new Map((d.changed || []).map((x) => [x.name, x]));
    rows = c.rows.map((x) => now.get(x.name) || x);
  }
  kept.set(at, { tok: d.tok, rows });
  return { ...r, data: { ...d, devices: rows.slice() } };
}
// What an alert is about, as the lists group it: a device alert's subject starts with the device's name; a gateway's and a node's are the
// subject whole; what a node says of itself (its disks, CPU, memory, certificate, backup, late polls) is about that node.
const ALERT_WHOLE = new Set(["listener_down", "gateway_down", "no_active_gateway", "node_down"]);
const alertAbout = (a) => (/^device_/.test(a.rule || "") ? String(a.subject || "").split(" ")[0] : ALERT_WHOLE.has(a.rule) ? a.subject : a._node || a.node) || "(no device)";
// A node that is also in the inventory reports a full disk twice: itself, and through the node that polls it as a device.
const ALERT_TWINS = { disk_full: "device_disk_high", cpu_high: "device_cpu_high", memory_high: "device_memory_high" };
const shortHost = (n) => String(n || "").toLowerCase().split(".")[0];
// A device that several nodes poll (it is on several gateways) is alerted on by each of them: the copies of one device alert are one row,
// naming the nodes, and an action on it goes to every copy.  So are a node's own alert and the same one of it as a device (ALERT_TWINS).
// Other alerts of a node itself (its polls late, a node down) stay one to a node.
function mergeAlerts(list) {
  const by = new Map(), out = [];
  for (const a of list) {
    const twin = ALERT_TWINS[a.rule], dev = /^device_/.test(a.rule || "") && a.subject;
    let what = dev ? a.rule + "\u0000" + a.subject : "";
    if (twin) what = twin + "\u0000" + shortHost(a.node) + (a.subject ? " " + a.subject : "");
    else if (dev && Object.values(ALERT_TWINS).includes(a.rule)) { const [n, ...rest] = a.subject.split(" "); what = a.rule + "\u0000" + [shortHost(n), ...rest].join(" "); }
    const k = what ? what + "\u0000" + (a.closed ? 1 : 0) : "";
    const one = { id: a.id, _addr: a._addr, _self: a._self, _node: a._node };
    if (!k) { out.push(a); continue; }
    const m = by.get(k);
    if (!m) { const c = { ...a, _copies: [one] }; by.set(k, c); out.push(c); continue; }
    m._copies.push(one);
    if (ALERT_TWINS[m.rule] && dev) { m.rule = a.rule; m.title = a.title; m.subject = a.subject; m.message = a.message; m.value = a.value; }   // the row is the device's: the maps and the device page look for it there
    m._node = [...new Set(m._copies.map((c) => c._node))].join(", ");
    m.opened = Math.min(m.opened, a.opened);
    m.acked = m.acked && a.acked;
    m.recovering = m.recovering && a.recovering;
    m.silenced_until = m.silenced_until && a.silenced_until ? Math.min(m.silenced_until, a.silenced_until) : 0;
    if (a._self && !m._self) { m._self = a._self; m._addr = a._addr; m.id = a.id; }
  }
  return out;
}
// an alert action on the node that holds the alert (on every node that holds a copy of it)
async function alertAction(a, path, body) {
  let r;
  for (const c of a._copies || [a]) r = await api("POST", viaNode({ self: c._self !== false, addr: c._addr }, "/api/alerts/" + path), c === a ? body : { ...body, id: c.id }, true);
  return r;
}
// Which devices each gateway lists (group id -> names), for the triangles in the Topology list; read again every minute, and at once
// after the topology page saves (gatewayDevices.at = 0).
async function gatewayDevices() {
  if (!gatewayDevices.at || Date.now() - gatewayDevices.at > 60000) {
    try {
      const gs = ((await api("GET", "/api/config", undefined, true)).config || {}).groups || [];
      gatewayDevices.map = Object.fromEntries(gs.map((g) => [g.group_id, g.devices || []]));
      gatewayDevices.geo = Object.fromEntries(gs.map((g) => [g.group_id, { label: g.name || bareIP(g.vip4) || bareIP(g.vip6) || "gateway " + g.group_id, lat: g.latitude, lon: g.longitude, address: g.address }]));   // for the map
      gatewayDevices.at = Date.now();
    } catch (_) { /* the last lists stay */ }
  }
  return gatewayDevices.map || {};
}
async function refreshAlertMark() {
  let on = false, gws = new Set();
  try {
    const v = await alertsAll();
    const open = (v.alerts || []).filter((a) => !a.closed && !a.acked && !a.silenced_until && wantsAttention(a));
    on = open.length > 0;
    // a device alert (its subject starts with the device's name) marks every gateway that lists the device
    const devs = new Set(open.filter((a) => a.rule.startsWith("device_")).map((a) => a.subject.split(" ")[0]));
    if (devs.size) {
      const map = await gatewayDevices();
      for (const [id, names] of Object.entries(map)) if (names.some((n) => devs.has(n))) gws.add(+id);
    }
  } catch (_) { return; }
  const was = [...(state.topo.alerting || [])].sort().join();
  state.topo.alerting = gws;
  if ([...gws].sort().join() !== was) renderTopoNav();
  const marks = [root.querySelector('.nav-item[data-tab="alerts"]'), root.querySelector('.nav-group[data-group="Monitor"] .nav-group-label')];
  for (const el of marks) {
    if (!el) continue;
    const old = el.querySelector(".alert-mark");
    if (on && !old) el.append(alertMark());
    else if (!on && old) old.remove();
  }
}
function renderTopoNav() {
  const box = root.querySelector('.nav-group[data-group="' + TOPO + '"] .nav-items');
  if (!box) return;
  const here = state.tab === "topology";
  clear(box).append(h("button", { type: "button", class: "nav-item", "aria-current": state.tab === "map" ? "page" : null, onclick: () => selectTab("map") }, "Map"),
    ...state.topo.list.map((g) => h("button", { type: "button", class: "nav-item", title: g.title, "data-gw": g.id,
      "aria-current": here && g.id === state.topo.gid ? "page" : null,
      onclick: () => { state.topo.gid = g.id; selectTab("topology"); },
      oncontextmenu: rowMenu([["Rename", () => { state.topo.gid = g.id; state.topo.action = "rename"; selectTab("topology"); }],
        ["MCP", () => selectTab("cfg_mcp")],
        ["Delete", () => { state.topo.gid = g.id; state.topo.action = "delete"; selectTab("topology"); }, "danger"]]) },
    h("span", { class: "dot st-" + g.status }), g.label, (state.topo.alerting || new Set()).has(g.id) ? alertMark() : null)),
    h("button", { type: "button", class: "nav-item add", onclick: () => { state.topo.action = "new"; selectTab("topology"); } }, "＋ New gateway"));
}

// Ctrl-click (on a Mac ⌘-click) on a chevron opens or closes all of its kind: what was clicked goes the other way, and the rest go with
// it.  The sidebar, the groups of Monitor ▸ Alerts and the tree of a backup server do it where they are drawn; the cards that fold
// (<details>), all of the page or the dialog, here.
const allOfThem = (e) => e.ctrlKey || e.metaKey;
document.addEventListener("click", (e) => {
  const sum = allOfThem(e) && !e.defaultPrevented && e.target.closest ? e.target.closest("summary") : null, one = sum && sum.parentElement;
  if (!one || one.tagName !== "DETAILS" || (e.target.closest("a,button,input,select,label") && sum.contains(e.target.closest("a,button,input,select,label")))) return;
  e.preventDefault();
  const open = !one.open;
  for (const d of (one.closest("dialog,[role=dialog],#main") || document).querySelectorAll("details")) d.open = open;
});

// Dashboard and Devices (single) have nothing under them: "open" marks them as the page shown.
// The sidebar has one group open, the one of the page shown; navAll (Ctrl-click) keeps all of them open until a heading is clicked again.
let navAll = false;
function navGroups(isOpen) {
  for (const g of root.querySelectorAll(".nav-group")) {
    const single = g.classList.contains("single"), open = isOpen(g.dataset.group, single, g);
    g.querySelector(".nav-group-label").classList.toggle("open", open);
    g.querySelector(".nav-group-label").setAttribute("aria-expanded", String(open));
    g.querySelector(".nav-items").classList.toggle("hidden", !open);
  }
}
const openNavGroup = (name) => navGroups((g, single) => (navAll && !single) || g === name);

function showShell() {
  stopAllTimers();
  clear(root);
  const s = state.session;
  const groups = [[DASH, []], [DEVS, []], [TOPO, []]].concat(NAV_GROUPS).map(([name, items]) => h("div", { class: "nav-group" + (name === DASH || name === DEVS ? " single" : ""), "data-group": name },
    h("button", { type: "button", class: "nav-group-label", "aria-expanded": "false",
      onclick: (e) => {
        if (allOfThem(e) && name !== DASH && name !== DEVS) { navAll = e.currentTarget.getAttribute("aria-expanded") !== "true"; navGroups((g, single, el) => (single ? el.querySelector(".nav-group-label").classList.contains("open") : navAll)); return; }
        navAll = navAll && (name === DASH || name === DEVS);
        if (name === DASH) selectTab("dashboard"); else if (name === DEVS) VIEWS.devices.all(); /* always the list of all devices, not the device last opened */ else if (name === TOPO) selectTab("topology"); else openNavGroup(name); } },
      h("span", { class: "nav-chevron" }), name),
    h("div", { class: "nav-items hidden" },
      items.map(([id, label]) => h("button", { type: "button", class: "nav-item" + (id === "speedtest" ? " hidden" : ""), "data-tab": id, onclick: () => selectTab(id) }, label)))));
  const nav = h("nav", { class: "side", "aria-label": "Sections" },
    h("div", { class: "mark" }, h("div", { class: "brand" }, "InsightDirector"),
      h("div", { class: "muted small" }, "v" + s.version + (s.hostname && s.hostname.toLowerCase() !== "indir" ? " · " + s.hostname : ""))),
    h("div", { class: "nav-section" }, groups),
    themeToggle(),
    h("div", { class: "nav-footer" },
      h("div", { class: "who" }, "Signed in as ", h("strong", {}, s.user)),
      h("button", { class: "nav-signout", type: "button", onclick: logout }, "Sign out")));
  root.append(helpControls());
  root.append(h("div", { class: "shell" }, nav,
    h("div", { class: "content" },
      h("div", { id: "topbar", class: "topbar hidden" }),
      h("main", { id: "main" }))));
  state.target = null;
  state.nodes = [];
  state.clustered = false;
  document.body.classList.remove("remote");
  certBanner();
  refreshTopoNav();
  refreshNodes();
  state.topoTimer = setInterval(oneAtATime(refreshTopoNav), 4000);
  state.nodesTimer = setInterval(oneAtATime(refreshNodes), 6000);
  refreshAlertMark();
  state.alertTimer = setInterval(oneAtATime(refreshAlertMark), 5000);
  let wanted = location.hash.slice(1);
  if (wanted === "flow" || wanted === "exporters" || wanted === "cfg_exporters") wanted = "dashboard"; // the flow pages are gone (v7); the Dashboard took their place (v8)
  if (wanted === "canvas") wanted = "topology"; // the page's old name: keep old bookmarks working
  if (wanted === "neighbors") wanted = "nodes"; // likewise
  if (wanted === "power" || wanted === "gateway") wanted = "node"; // Power and the short-lived Gateway page became Operate ▸ Node
  if (wanted === "bgpstatus") wanted = "anycaststatus"; // Monitor ▸ BGP became Monitor ▸ Anycast
  if (wanted === "bgp") wanted = "anycast"; // likewise Configure ▸ BGP
  if (wanted === "certificate") wanted = "cfg_web"; // moved under Configure ▸ Web GUI
  if (wanted === "config") wanted = "cfg_general"; // Configure ▸ Settings was split into one page per tab
  if (wanted === "cfg_cluster") { wanted = "cfg_general"; state.settingsTab = "cluster"; } // moved under Configure ▸ Settings
  // "#devices/<name>" is one device's page: a middle click on a device in the list opens it in a new browser tab
  // "#devices/<name>/<tab>/<interface>" opens it on that tab, on that interface (each part is encoded, so a "/" in a name is safe)
  let wantedDev = "", wantedTab = "", wantedIf = "";
  if (wanted.startsWith("devices/")) {
    try { [wantedDev, wantedTab, wantedIf] = wanted.slice(8).split("/").map((x) => decodeURIComponent(x || "")); } catch (_) { wantedDev = ""; /* not a name */ }
    wanted = "devices";
  }
  selectTab(TABS.some(([id]) => id === wanted) ? wanted : "dashboard");
  if (wantedDev && state.tab === "devices" && VIEWS.devices.open) { if (wantedTab && VIEWS.devices.openAt) VIEWS.devices.openAt(wantedDev, wantedTab, wantedIf || undefined); else VIEWS.devices.open(wantedDev); }
}

async function logout() {
  try { await api("POST", "/api/logout", {}); } catch (_) { /* already gone */ }
  stopAllTimers();
  state.target = null;
  document.body.classList.remove("remote");
  state.session = null;
  showLogin();
}

function selectTab(id) {
  const prev = VIEWS[state.tab];
  if (prev && prev.leave) prev.leave();   // a page may drop a request still running
  const from = state.tab;
  state.tab = id;
  // Monitor ▸ Log opens on the whole cluster (a filter then finds its lines on every node); the Node menu still picks one node
  if (id === "log" && from !== "log" && state.clustered && !state.target && !isGw()) state.target = CLUSTER;
  if (id === "log" && state.clustered) state.logSeen = true;   // (a reload opens on the page before the cluster is known: refreshNodes does it then)
  if (state.target === CLUSTER && !CLUSTER_TABS.includes(id)) state.target = null;   // the other pages are about one node: back to this one
  if (isGw() && !GW_TABS.includes(id)) state.target = null;
  renderTopbar();   // the Cluster entry is on the menu for Statistics and Monitor ▸ Node only
  history.replaceState(null, "", "#" + id);
  for (const b of root.querySelectorAll("nav.side .nav-item[data-tab]")) {
    if (b.dataset.tab === id) b.setAttribute("aria-current", "page"); else b.removeAttribute("aria-current");
  }
  const grp = groupOf(id);
  if (grp) openNavGroup(grp);
  renderTopoNav();
  stopPolling();
  const main = clear(document.getElementById("main"));
  const view = VIEWS[id];
  Promise.resolve(view.mount(main)).catch((e) => { if (e) toLog(e.message); });
  if (document.getElementById("help-panel") && document.getElementById("help-panel").classList.contains("open")) fillHelp();
  if (view.poll) {
    startPolling(view.poll);
  }
}

// ── help: the "?" in the top right, a slide-out panel for the current page ──
// Content is data in help.js (INDIR_HELP); this builds it with DOM calls only.  help.js is a fifth of the GUI and is loaded the first
// time the panel is opened.
const HELP_SRC = "@@HELP@@";
let helpLoading = null;
const helpReady = () => typeof INDIR_HELP !== "undefined";
function loadHelp() {
  return helpLoading = helpLoading || new Promise((done, failed) => {
    const s = h("script", { src: HELP_SRC });
    s.addEventListener("load", () => (helpReady() ? done() : failed(new Error("help.js is not what was expected"))));
    s.addEventListener("error", () => { s.remove(); failed(new Error("The help could not be loaded.")); });
    document.head.append(s);
  }).catch((e) => { helpLoading = null; throw e; });   // the next opening tries again
}
function richText(str) {
  const out = [];
  for (const part of String(str).split(/(\*\*[^*]+\*\*|`[^`]+`|\*[^*]+\*)/)) {
    if (!part) continue;
    if (part.startsWith("**")) out.push(h("strong", {}, part.slice(2, -2)));
    else if (part.startsWith("`")) out.push(h("code", {}, part.slice(1, -1)));
    else if (part.startsWith("*") && part.length > 2) out.push(h("em", {}, part.slice(1, -1)));
    else out.push(part);
  }
  return out;
}
function helpBody(topic) {
  const t = INDIR_HELP[topic] || INDIR_HELP._default;
  const kids = t.body.map((blk) => {
    if (typeof blk === "string") return h("p", {}, richText(blk));
    if (blk[0] === "h") return h("h3", {}, blk[1]);
    if (blk[0] === "ul") return h("ul", {}, blk[1].map((li) => h("li", {}, richText(li))));
    if (blk[0] === "ol") return h("ol", {}, blk[1].map((li) => h("li", {}, richText(li))));
    if (blk[0] === "note") return h("p", { class: "help-note" }, richText(blk[1]));
    if (blk[0] === "fields") return h("dl", { class: "help-fields" }, blk[1].flatMap(([name, text]) => [h("dt", {}, name), h("dd", {}, richText(text))]));
    if (blk[0] === "cli") return h("div", {}, h("h3", {}, "Command line"), h("pre", { class: "help-cli" }, blk[1]));
    return null;
  });
  return [t.title, kids];
}
function helpControls() {
  const overlay = h("div", { class: "help-overlay hidden", id: "help-overlay" });
  const title = h("h2", { id: "help-title" });
  const body = h("div", { class: "help-panel-body", id: "help-body" });
  // Find: every match in the page's help is marked; Enter goes to the next one, Shift+Enter to the one before, Esc empties the box
  const find = h("input", { type: "text", class: "help-find", id: "help-find", placeholder: "Find", "aria-label": "Find in help", autocomplete: "off", spellcheck: "false",
    oninput: () => markHelp(true),
    onkeydown: (ev) => {
      if (ev.key === "Enter") { ev.preventDefault(); stepHelp(ev.shiftKey ? -1 : 1); }
      else if (ev.key === "Escape" && find.value) { ev.stopPropagation(); find.value = ""; markHelp(true); }
    } });
  const panel = h("aside", { class: "help-panel", id: "help-panel", "aria-hidden": "true", "aria-label": "Help" },
    h("div", { class: "help-panel-header" }, title),
    h("div", { class: "help-find-row" }, find, h("span", { class: "help-find-count muted small", id: "help-find-count" })), body);
  const btn = h("button", { class: "help-btn", id: "help-btn", type: "button", title: "Help for this page", "aria-label": "Help",
    onclick: () => setHelp(!panel.classList.contains("open")) }, "?");
  overlay.addEventListener("click", () => setHelp(false));
  return h("div", {}, btn, overlay, panel);
}
// Opening (and every page change while open) fills the panel for the current page.
function setHelp(open) {
  const panel = document.getElementById("help-panel"), overlay = document.getElementById("help-overlay");
  if (!panel) return;
  if (open) fillHelp();
  panel.classList.toggle("open", !!open);
  overlay.classList.toggle("hidden", !open);
  panel.setAttribute("aria-hidden", open ? "false" : "true");
  const b = document.getElementById("help-btn");
  b.setAttribute("aria-label", open ? "Close help" : "Help");
  b.title = open ? "Close help (Esc)" : "Help for this page";
}
let helpHits = [], helpAt = 0;
function markHelp(jump) {
  const body = document.getElementById("help-body"), box = document.getElementById("help-find"), count = document.getElementById("help-find-count");
  if (!body || !box) return;
  for (const m of body.querySelectorAll("mark.help-hit")) m.replaceWith(document.createTextNode(m.textContent));   // take the old marks out
  body.normalize();
  helpHits = []; helpAt = 0;
  const q = box.value.toLowerCase();
  if (q) {
    const walker = document.createTreeWalker(body, NodeFilter.SHOW_TEXT);
    const texts = [];
    for (let n = walker.nextNode(); n; n = walker.nextNode()) texts.push(n);
    for (const node of texts) {
      let cur = node;
      for (let i = cur.data.toLowerCase().indexOf(q); i >= 0; i = cur.data.toLowerCase().indexOf(q)) {
        const hit = cur.splitText(i), rest = hit.splitText(q.length);
        const m = h("mark", { class: "help-hit" }, hit.data);
        hit.replaceWith(m);
        helpHits.push(m);
        cur = rest;
      }
    }
  }
  count.textContent = q ? (helpHits.length ? "1 / " + helpHits.length : "0") : "";
  if (helpHits.length) stepHelp(0, jump);
}
// the current match gets its own colour and is scrolled into view
function stepHelp(d, jump = true) {
  if (!helpHits.length) return;
  helpHits[helpAt].classList.remove("cur");
  helpAt = (helpAt + d + helpHits.length) % helpHits.length;
  const m = helpHits[helpAt];
  m.classList.add("cur");
  document.getElementById("help-find-count").textContent = (helpAt + 1) + " / " + helpHits.length;
  if (jump) m.scrollIntoView({ block: "center" });
}
// Which panel the help shows: one for every page, and for every tab and sub-tab of a page that has them.
function helpTopicKey() {
  const k = (() => {
    switch (state.tab) {
    case "cfg_general": return state.settingsTab === "cluster" ? "config_cluster" : state.settingsTab === "upgrades" ? "config_upgrades" : state.settingsTab === "dns" ? "config_dns" : state.settingsTab === "general" ? "config_general" : state.settingsTab === "speedtest" ? "config_speedtest" : "config_logs";
    case "cfg_groups": return "config_groups";
    case "cfg_devices": return state.devTab === 5 ? "config_ifdesc" : state.devTab === 4 ? "config_ifdns" : state.devTab === 3 ? "config_tags" : state.devTab === 2 ? "config_checks" : state.devTab === 1 ? "config_logins" : "config_devices";
    case "cfg_web": return "config_web";
    case "anycast": return "anycast_" + (state.anycastTab === 1 ? "ospf" : "bgp");
    case "anycaststatus": return "anycaststatus_" + (state.anycastMonTab === 1 ? "ospf" : "bgp");
    case "anycastop": return "anycastop_" + (state.anycastOpTab === 1 ? "ospf" : "bgp");
    case "cfg_alerts": return "config_alerts";
    case "cfg_billing": return "config_billing";
    case "cfg_backup": return "config_backup";
    case "cfg_mcp": return "config_mcp";
    case "cfg_privacy": return "config_privacy";
    case "cfg_monitoring": return state.monTab === 1 ? "config_metrics" : "config_snmp";
    case "users": return state.usersTab === 1 ? "users_ldap" : state.usersTab === 2 ? "users_sso" + (state.ssoTab >= 0 ? state.ssoTab : 0) : "users_local";
    default: return state.tab;
    }
  })();
  return INDIR_HELP[k] ? k : state.tab;
}
// a tab inside a page was changed: if the help is open, show the panel of that tab
function refreshHelp() {
  const pn = document.getElementById("help-panel");
  if (pn && pn.classList.contains("open")) fillHelp();
}
function fillHelp() {
  if (!helpReady()) {
    const say = (t) => { document.getElementById("help-title").textContent = "Help"; clear(document.getElementById("help-body")).append(h("p", {}, t)); };
    say("Loading…");
    loadHelp().then(refreshHelp, (e) => say(e.message));
    return;
  }
  const topic = helpTopicKey();
  const [t, kids] = helpBody(topic);
  document.getElementById("help-title").textContent = t;
  const body = clear(document.getElementById("help-body"));
  body.append(...kids);
  body.scrollTop = 0;
  markHelp(false);   // a word typed in Find stays marked on the next page's help
}
document.addEventListener("keydown", (ev) => { if (ev.key === "Escape") setHelp(false); });

// ── node picker (top right) ────────────────────────────────────────────────
const selfNode = () => state.nodes.find((n) => n.self) || null;
const currentNode = () => state.nodes.find((n) => n.addr === state.target) || null;
// the host name, or the address too when two nodes share a name
const nodeLabel = (n) => {
  if (!n) return "this node";
  if (!n.hostname) return n.addr;
  return state.nodes.filter((x) => x.hostname === n.hostname).length > 1 ? n.hostname + " (" + n.addr + ")" : n.hostname;
};

async function refreshNodes() {
  let v;
  try { v = (await api("GET", "/api/cluster", undefined, true)).data; } catch (_) { return; }
  state.clustered = !!(v && v.enabled && (v.peers || []).length > 1);
  state.nodes = state.clustered ? v.peers : [];
  if (GW_TABS.includes(state.tab) && state.nodes.length >= 2 && Date.now() - (state.gwsAt || 0) > 20000) {   // the gateways for the Node menu
    state.gwsAt = Date.now();
    try { state.gws = ((await api("GET", "/api/config", undefined, true)).config || {}).groups || []; } catch (_) { /* the last list stays */ }
  }
  if (state.target === CLUSTER || isGw() ? state.nodes.length < 2 : state.target && !state.nodes.some((n) => n.addr === state.target && !n.self)) setTarget(null);
  if (state.tab === "log" && state.clustered && !state.target && !isGw() && !state.logSeen) { state.logSeen = true; setTarget(CLUSTER); return; }   // Monitor ▸ Log opens on the whole cluster
  renderTopbar();
}

// The filter box takes the focus when a gateway's drawing is opened, and again for each gateway picked in the sidebar, but not from another
// box being typed in or an open dialog, and never again for the same gateway (the drawing and the bar are redrawn all the time).
function focusTopoFilter(gid) {
  if (state.topoFocusGid === gid) return;
  const f = document.querySelector("#gsearch input");
  if (!f) return;
  state.topoFocusGid = gid;
  const ae = document.activeElement;
  if (document.querySelector("dialog[open]") || (ae && ae !== f && /^(INPUT|TEXTAREA|SELECT)$/.test(ae.tagName))) return;
  f.focus();
}
function renderTopbar() {
  const bar = document.getElementById("topbar");
  if (!bar) return;
  const helpBtn = document.getElementById("help-btn");   // the "?" is the last item of the bar, once it exists
  if (helpBtn && helpBtn.parentNode !== bar) { bar.append(helpBtn); bar.classList.remove("hidden"); delete bar.dataset.sig; }
  // The nodes are asked for every few seconds; the bar is only redrawn when what it shows changed, and not at all while one of its
  // pickers has the focus (redrawing it shut an open list).
  const view = [state.tab, state.target];
  const sig = JSON.stringify([view, GW_TABS.includes(state.tab) ? gwItems() : null, state.nodes.map((n) => [n.addr, nodeLabel(n), n.is_primary, n.reachable, !!n.self])]);
  if (bar.dataset.sig === sig) return;
  if (bar.contains(document.activeElement) && bar.dataset.view === JSON.stringify(view)) return;
  bar.dataset.sig = sig;
  bar.dataset.view = JSON.stringify(view);
  // the global search (search.js) is one element for the life of the page: it is kept, never drawn again, so what is typed
  // into it and its open results survive the bar being redrawn
  const gs = typeof GSearch !== "undefined" ? GSearch.el() : null;
  const hb = document.getElementById("help-btn");   // the "?" ends the bar: search, node picker and help are one row
  for (const c of [...bar.children]) if (c !== gs && c !== hb) c.remove();
  if (gs && gs.parentNode !== bar) bar.prepend(gs);
  const rows = [];
  const gin = gs && gs.querySelector("input");
  if (gin) gin.placeholder = onDrawing() ? "Filter devices" : "Search";
  if (onDrawing()) {   // on the drawings the one search box also filters the devices drawn (search.js sends what is typed to state.topoFilter)
    if (gin && gin !== document.activeElement && gin.value !== (state.topoFilter || "")) gin.value = state.topoFilter || "";
    if (state.tab === "topology") setTimeout(() => focusTopoFilter(state.topo.gid), 0);   // once for each gateway: later redraws of the bar never take the focus from what is being typed
  } else state.topoFocusGid = null;
  if (state.nodes.length >= 2) {
    const sel = h("select", { id: "node-pick", "aria-label": "Node to configure and monitor", onchange: (e) => setTarget(e.target.value || null) });
    const self = selfNode();
    sel.append(h("option", { value: "" }, nodeLabel(self) + " (this node)"));
    for (const n of state.nodes.filter((x) => !x.self)) {
      const o = h("option", { value: n.addr }, nodeLabel(n) + (n.is_primary ? " · primary" : "") + (n.reachable ? "" : n.checking ? " · checking…" : " · unreachable"));
      if (!n.reachable && n.addr !== state.target) o.disabled = true;
      sel.append(o);
    }
    if (GW_TABS.includes(state.tab)) for (const [value, text] of gwItems()) sel.append(h("option", { value }, text));   // nodes, then gateways, then the whole cluster
    if (CLUSTER_TABS.includes(state.tab)) sel.append(h("option", { value: CLUSTER }, "Cluster (" + state.nodes.length + ")"));
    sel.value = state.target || "";
    rows.push(h("div", { class: "tbrow tbnode" }, h("label", { for: "node-pick", class: "muted small" }, "Node"), sel));
  }
  bar.classList.toggle("hidden", rows.length === 0 && !gs && !hb);
  bar.append(...rows);
  if (hb) bar.append(hb);   // last, after the node picker
}

function setTarget(addr) {
  if ((addr || null) === state.target) return;
  state.target = addr || null;
  document.body.classList.toggle("remote", !!state.target && state.target !== CLUSTER && !isGw());   // another node's page is marked; the cluster's is no node
  renderTopbar();
  state.topo.action = null;   // the gateway picked stays picked: the sidebar list is the signed-in node's, whichever node is driven
  refreshTopoNav();
  certBanner();
  if (document.getElementById("main")) selectTab(state.tab);
}

// A refresh on a timer waits for the one before it.  A reply slower than the timer otherwise starts another request every tick: a page that
// keeps only the newest reply then never draws, and the requests queue up until none of them gets through.
function oneAtATime(fn) {
  let busy = false;
  return async () => {
    if (busy || document.hidden) return;
    busy = true;
    try { await fn(); } finally { busy = false; }
  };
}
function startPolling(fn) {
  const tick = oneAtATime(async () => { try { await fn(); } catch (e) { if (e && e.status) toLog(e.message); } });   // what the view did not report itself
  tick();
  state.timer = setInterval(tick, POLL_MS);
}
function stopPolling() { if (state.timer) clearInterval(state.timer); state.timer = null; }
// Every timer the signed-in shell owns.  A session that ends by itself (an
// update restarts the daemon, an idle timeout) must stop the sidebar and node
// pollers too: they kept getting 401 and redrew the login form every few
// seconds, wiping what was being typed (it looked like the form blinking).
function stopAllTimers() {
  stopPolling();
  if (state.topoTimer) clearInterval(state.topoTimer);
  if (state.nodesTimer) clearInterval(state.nodesTimer);
  if (state.alertTimer) clearInterval(state.alertTimer);
  state.topoTimer = state.nodesTimer = state.alertTimer = null;
}
document.addEventListener("visibilitychange", () => {
  if (!document.hidden && state.timer && VIEWS[state.tab].poll) VIEWS[state.tab].poll().catch(() => {});
});

// partialLast: the range ends inside the last bucket (more than one bucket, so there is something left to draw)
const partialLast = (d, len) => len > 2 && d.to < d.start + len * d.step;
// the canary soak: a node that took a new update first shows an hourglass until the others are let go (sec = seconds left)
const soakTip = (sec) => "soaking: " + sec + "s remaining";
const soakMark = (sec) => (sec > 0 ? [" ", h("span", { class: "soak", title: soakTip(sec), "aria-label": soakTip(sec) }, "⏳")] : null);
// right-click menu items are written plain: no … after a label that opens a dialog
function plain(l) { return typeof l === "string" ? l.replace(/…(?=$| \()/, "") : l; }
function errorBox(el, msg) {
  clear(el).append(h("div", { class: "notice bad", role: "alert" }, msg));
}

// ── views ─────────────────────────────────────────────────────────────────
const VIEWS = {};

// Shown only when this node is part of a multi-node cluster.
const sharedTag = (f) => (f.shared && state.clustered
  ? h("span", { class: "pill info tiny", title: "Replicated from the cluster's primary. Changes made here are accepted by the primary first." }, "shared") : null);
// A table cell whose text is cut by its box (an ellipsis) shows the whole text as a tooltip when the pointer reaches it; a cell with a tooltip of its own keeps it.
function cutTip(e) {
  const td = e.target.closest && e.target.closest("td");
  if (td && !td.title && td.scrollWidth > td.clientWidth) td.title = td.textContent.trim();
}

// The address an MCP client connects to: the first gateway's shared (VIP) address on the MCP port (443 unless set), not the
// address of the node the page was opened on.  Set when a page that knows the configuration is drawn.
let mcpBaseURL = "";
function vipBase(cfg) {
  const gs = ((cfg && cfg.groups) || []).slice().sort((a, b) => a.group_id - b.group_id);
  const g = gs.find((x) => x.vip4) || gs.find((x) => x.vip6);
  if (!g) return "";
  const ip = (g.vip4 || g.vip6).split("/")[0];
  const port = (cfg.settings && cfg.settings.mcp_port) || 443;   // the MCP listener on the gateway address, not the GUI's port
  return "https://" + (ip.includes(":") ? "[" + ip + "]" : ip) + (port === 443 ? "" : ":" + port);
}
function randomKey() {
  const b = new Uint8Array(32);
  crypto.getRandomValues(b);
  return "indir_" + btoa(String.fromCharCode(...b)).replace(/\+/g, "-").replace(/\//g, "_").replace(/=+$/, "");
}
function dialog(title, body) {
  const d = h("dialog", { class: "cv-dialog", "aria-label": title });
  const close = () => { try { d.close(); } catch (_) { /* closed */ } d.remove(); };
  d.addEventListener("close", () => d.remove());
  d.append(h("h2", {}, title), ...body(close));
  root.append(d);
  d.showModal();
  return d;
}
// A right-click menu for a table row: items are [label, handler, "danger"?]. Reuses the Topology menu's look.
let rowMenuEl = null, rowSubEl = null;
const closeRowSub = () => { if (rowSubEl) { rowSubEl.remove(); rowSubEl = null; } if (rowMenuEl) rowMenuEl.querySelectorAll(".has-sub.open").forEach((b) => b.classList.remove("open")); };
// an item whose handler is an array is a sub-menu: [label, [[label, handler], ...]]; it opens beside the item
const openRowSub = (btn, subItems) => {
  closeRowSub();
  btn.classList.add("open");
  rowSubEl = h("div", { class: "cv-menu", role: "menu" }, subItems.map((it) => h("button", { type: "button", role: "menuitem", onclick: () => { closeRowMenu(); it[1](); } }, plain(it[0]))));
  document.body.append(rowSubEl);
  const br = btn.getBoundingClientRect(), r = rowSubEl.getBoundingClientRect();
  const left = br.right + r.width + 4 <= window.innerWidth ? br.right - 2 : Math.max(4, br.left - r.width + 2);
  rowSubEl.style.left = left + "px";
  rowSubEl.style.top = Math.max(4, Math.min(br.top - 4, window.innerHeight - r.height - 4)) + "px";
};
const rowMenuClick = (e) => {
  const b = e.target.closest ? e.target.closest("button.has-sub") : null;
  if (b && rowMenuEl && rowMenuEl.contains(b)) { e.stopPropagation(); e.preventDefault(); b.dispatchEvent(new Event("opensub")); return; }
  closeRowMenu();
};
const closeRowMenu = () => {
  if (!rowMenuEl) return;
  closeRowSub();
  rowMenuEl.remove(); rowMenuEl = null;
  document.removeEventListener("click", rowMenuClick, true);
  document.removeEventListener("keydown", rowMenuKey, true);
  window.removeEventListener("blur", closeRowMenu);
  window.removeEventListener("resize", closeRowMenu);
};
const rowMenuKey = (e) => {
  if (e.key === "Escape") { e.preventDefault(); closeRowMenu(); return; }
  if (e.key !== "ArrowDown" && e.key !== "ArrowUp") return;
  e.preventDefault();
  const items = [...rowMenuEl.querySelectorAll("button")], i = items.indexOf(document.activeElement);
  if (e.key === "ArrowRight" && document.activeElement.classList.contains("has-sub")) { document.activeElement.dispatchEvent(new Event("opensub")); if (rowSubEl) rowSubEl.querySelector("button").focus(); return; }
  items[(i + (e.key === "ArrowDown" ? 1 : items.length - 1)) % items.length].focus();
};
const rowMenu = (items) => (e) => {
  e.preventDefault(); e.stopPropagation();
  closeRowMenu();
  // "-" between items draws a line between groups
  rowMenuEl = h("div", { class: "cv-menu", role: "menu" }, items.map((it) => {
    if (it === "-") return h("div", { class: "sep", role: "separator" });
    if (Array.isArray(it[1])) {
      const b = h("button", { type: "button", role: "menuitem", class: "has-sub", "aria-haspopup": "true" }, plain(it[0]), h("span", {}, "▸"));
      b.addEventListener("opensub", () => openRowSub(b, it[1]));
      b.addEventListener("mouseenter", () => openRowSub(b, it[1]));
      return b;
    }
    const b = h("button", { type: "button", role: "menuitem", class: it[2] || "", onclick: () => { closeRowMenu(); it[1](); } }, plain(it[0]));
    b.addEventListener("mouseenter", closeRowSub);
    return b;
  }));
  document.body.append(rowMenuEl);
  const r = rowMenuEl.getBoundingClientRect(), b = e.target.getBoundingClientRect ? e.target.getBoundingClientRect() : { left: 0, bottom: 0 };
  const x = e.clientX || b.left, y = e.clientY || b.bottom;
  rowMenuEl.style.left = Math.max(4, Math.min(x, window.innerWidth - r.width - 4)) + "px";
  rowMenuEl.style.top = Math.max(4, Math.min(y, window.innerHeight - r.height - 4)) + "px";
  rowMenuEl.querySelector("button").focus();
  document.addEventListener("click", rowMenuClick, true);
  document.addEventListener("keydown", rowMenuKey, true);
  window.addEventListener("blur", closeRowMenu);
  window.addEventListener("resize", closeRowMenu);
};
// ── network tools on an address: right-click ▸ Ping, Traceroute, Scan, Lookup, Whois ──
// Ping, Traceroute and Scan run on the node picked in the Node menu and are polled until they are done; Lookup and Whois answer at once.
const netToolTitles = { ping: "Ping", trace: "Traceroute", scan: "Scan", lookup: "Lookup", whois: "Whois" };
const whoisRows = (w) => [["Name", w.name], ["IPv4", w.ipv4], ["IPv6", w.ipv6], ["Network", w.network], ["Net name", w.netname], ["Organisation", w.org], ["Country", w.country], ["Origin AS", w.origin],
  ["Registrar", w.registrar], ["Registrant", w.registrant], ["Registered", w.registered], ["Updated", w.updated], ["Expires", w.expires], ["Name servers", (w.name_servers || []).join(", ")], ["Server", w.server]].filter((r) => r[1]);
function netToolDialog(kind, target) {
  let stop = false, timer = 0;
  const out = h("pre", { class: "mono nettool-out" }, "running...");
  const hops = h("div", { class: "nettool-hops-wrap" });
  // once there is a hop table, the program's own text (the same hops, wrapped to the popup's width) folds away under "Raw output"
  const raw = h("details", { class: "nettool-raw" }, h("summary", {}, "Raw output"));
  const say = (t) => { out.textContent = t; };
  // its own table, not a shared one (fixed columns at least 62rem wide: a long hop name ran over Loss and Sent, and the last
  // columns were past the popup's edge).  The name and the address are two lines of the Hop cell.
  const hopTable = (list) => {
    clear(hops).append(...(list && list.length ? [h("table", { class: "nettool-hops" },
      h("thead", {}, h("tr", {}, ["#", "Hop", "Loss", "Sent", "Last", "Avg", "Best", "Worst"].map((x, i) => h("th", { class: i === 1 ? "" : "num" }, x)))),
      h("tbody", {}, list.map((p, i) => h("tr", {}, h("td", { class: "num muted" }, String(i + 1)),
        h("td", { class: "hop", title: p.name ? p.name + " " + (p.addr || "") : p.addr || "" }, p.name ? h("div", { class: "mono" }, p.name) : null, h("div", { class: "mono" + (p.name ? " muted small" : "") }, p.addr || "???")),
        h("td", { class: "num" + ((p.loss || 0) > 0 ? " warn" : "") }, (p.loss || 0).toFixed(0) + "%"), h("td", { class: "num" }, String(p.sent)), ...[p.last, p.avg, p.best, p.worst].map((v) => h("td", { class: "num" }, (v || 0).toFixed(1)))))))] : []));
    if (list && list.length && out.parentNode !== raw) raw.append(out);
  };
  const poll = async (getPath, startBody, startPath) => {
    try {
      let j = (await api("POST", startPath, startBody)).data;
      while (!stop) {
        if (j.hops) hopTable(j.hops);
        if (j.state === "running") say(j.text || "running...");
        else { say(j.text || (j.state === "done" ? "(no output)" : j.state)); return; }
        await new Promise((r) => { timer = setTimeout(r, 1000); });
        if (stop) return;
        j = (await api("GET", getPath)).data;
      }
    } catch (e) { say("Error: " + e.message); }
  };
  const q = encodeURIComponent(target);
  (async () => {
    try {
      if (kind === "ping") await poll("/api/nettool?kind=ping&client=" + q, { kind: "ping", client: target }, "/api/nettool");
      else if (kind === "trace") await poll("/api/nettool?kind=trace&client=" + q, { kind: "trace", client: target }, "/api/nettool");
      else if (kind === "scan") await poll("/api/scan?client=" + q, { client: target }, "/api/scan");
      else if (kind === "lookup") {
        const r = (await api("GET", "/api/hostlookup?lookup=" + q)).data;
        say(r.found ? (r.kind === "name" ? target + " is " + r.name : target + " is " + r.addr) : r.error || "nothing found");
      } else if (kind === "oui") {
        const o = (await api("GET", "/api/oui?mac=" + q)).data;
        say(o.mac + "\n" + (o.vendor ? o.vendor : o.random ? "A locally administered (made-up) address: phones and laptops use these, so no manufacturer is behind it." : o.multicast ? "A group (multicast) address." : "Not in the built-in list of the IEEE's registered manufacturers (early 2024)."));
      } else {
        const w = (await api("GET", "/api/whois?lookup=" + q)).data;
        const rows = whoisRows(w);
        say(rows.length ? rows.map((r) => r[0].padEnd(14) + r[1]).join("\n") : w.note || "no registration data found");
      }
    } catch (e) { say("Error: " + e.message); }
  })();
  const d = dialog(kind === "oui" ? "Manufacturer" : netToolTitles[kind] + " " + target, (close) => {
    const end = () => { stop = true; clearTimeout(timer); close(); };
    return [hops, kind === "trace" ? raw : out, h("div", { class: "toolbar nettool-bar" }, h("button", { class: "btn", type: "button", autofocus: true, onclick: end }, "Close"))];
  });
  d.classList.add("nettool");
  if (kind === "trace") d.classList.add("nettool-wide");   // the output box scrolls by itself (style.css), so the popup itself keeps no room for a scrollbar
  d.addEventListener("close", () => { stop = true; clearTimeout(timer); });
}
// the menu entries for one host; a list of addresses (a conversation) gets a submenu per address
const netToolItems = (a) => Object.keys(netToolTitles).map((k) => [netToolTitles[k], () => netToolDialog(k, a)]);
// the entry for a MAC address: who made the interface
const ouiItem = (mac) => ["Manufacturer", () => netToolDialog("oui", mac)];
const netToolMenu = (...addrs) => {
  const list = addrs.filter(Boolean);
  return list.length === 1 ? netToolItems(list[0]) : list.map((a) => [a, netToolItems(a)]);
};
const when = (t) => (t && !String(t).startsWith("0001") ? dateTime(t) : "–");
// The cluster's member table: the Cluster page passes a remove handler (right-click a node ▸ Remove), the Monitor page none.
// The Monitor page (named) has the node's name and its addresses in two columns; the cluster address is the name's tooltip.
const membersTable = (v, onRemove, named) => {
  const roleOf = (p) => (p.is_primary ? "primary" : (p.role || "replica"));
  const anyErr = v.peers.some((p) => p.error);   // the error column (20 rem wide) only when a node has one to show
  const rows = v.peers.map((p) => h("tr", Object.assign({ class: p.self ? "local" : "" }, onRemove && !p.self ? { tabindex: "0", oncontextmenu: rowMenu([["Delete", () => onRemove(p), "danger"]]) } : {}),
    named ? h("td", { class: "nname", title: p.addr }, p.hostname || p.addr, p.self ? " ★" : "", soakMark(p.soak_sec)) : h("td", { class: "mono" }, p.addr, p.self ? " ★" : "", soakMark(p.soak_sec)),
    named ? h("td", { class: "mono" }, (p.ips && p.ips.length) ? p.ips.map((ip) => h("div", {}, ip)) : "–") : null,
    h("td", {}, pill(roleOf(p), p.is_primary ? "ok" : "info")),
    h("td", {}, p.reachable ? pill("yes", "ok") : p.checking ? pill("checking…", "info") : p.restarting ? pill("restarting", "info") : pill("NO", "bad"), p.updating || p.restarting ? [" ", pill("updating", "warn")] : null),
    h("td", { class: "num" }, p.reachable ? p.epoch : "–"),
    h("td", { class: "num" }, p.version || "–"), h("td", { class: "num" }, p.source_version || "–"),
    h("td", {}, p.self ? "now" : when(p.last_seen)),
    anyErr ? h("td", { class: "wrap muted" }, p.error || "") : null));
  return h("div", { class: "scroll" }, h("table", { class: named ? "tight" : null },
    h("thead", {}, h("tr", {}, (named ? ["Node name", "Node IP"] : ["Node"]).concat(["Role", "Reachable", "Epoch", "Running", "Source", "Last seen"].concat(anyErr ? [""] : [])).map((t, i) => h("th", { class: i >= (named ? 4 : 3) && i <= (named ? 6 : 5) ? "num" : "" }, t)))),
    h("tbody", {}, rows)));
};
// A page's warning or error goes to the log (Monitor ▸ Log), never onto the page between its cards.  The node writes a message
// once in ten minutes however often a page asks; what could not be handed over is tried again.
const unlogged = [], loggedAt = new Map();
let unloggedTimer = 0;
function toLog(msg, warn) {
  const text = String(msg || "").slice(0, 500), key = state.tab + "|" + text;
  if (!text || text === "unauthenticated" || Date.now() - (loggedAt.get(key) || 0) < 60000) return;
  loggedAt.set(key, Date.now());
  unlogged.push({ page: state.tab, level: warn ? "warn" : "error", text });
  if (unlogged.length > 20) unlogged.shift();
  sendUnlogged();
}
async function sendUnlogged() {
  clearTimeout(unloggedTimer);
  while (unlogged.length && state.session) {
    const note = unlogged.shift();
    try { await api("POST", "/api/log/note", note, true); }
    catch (e) {
      if (!e.status && e.message !== "unauthenticated") { unlogged.unshift(note); unloggedTimer = setTimeout(sendUnlogged, 15000); }   // the node is not reachable
      return;
    }
  }
}
// say: what went wrong ("bad") or is amiss ("warn") is logged; success is not announced.  Either way the old message place is emptied.
function say(el, kind, ...msg) {
  clear(el);
  if (kind === "bad" || kind === "warn") toLog(msg.map((m) => (m && m.textContent !== undefined ? m.textContent : m)).join(" "), kind === "warn");
}
const fail = (el) => (e) => { if (e.message !== "unauthenticated") say(el, "bad", e.message); };
const kv = (rows) => h("dl", { class: "kv" }, rows.filter(Boolean).map(([k, v]) => [h("dt", {}, k), h("dd", {}, v)]));
const section = (title, ...kids) => h("div", { class: "card" }, h("header", {}, h("h2", {}, tc(title))), h("div", { class: "body" }, ...kids));
const copyBtn = (getText) => h("button", { class: "btn small", type: "button", onclick: async (ev) => {
  try { await navigator.clipboard.writeText(getText()); ev.target.textContent = "Copied"; setTimeout(() => { ev.target.textContent = "Copy"; }, 1500); }
  catch (_) { ev.target.textContent = "Select and copy manually"; }
} }, "Copy");
// Any answer as plain text instead of JSON: a list of flat records is a table, a record is "name  value" lines, a nested one is indented.
function plainText(v) {
  const scalar = (x) => x == null || typeof x !== "object";
  const word = (k) => { k = String(k).replace(/[_-]+/g, " "); return k.charAt(0).toUpperCase() + k.slice(1); };
  const cell = (x) => (x == null ? "" : Array.isArray(x) ? x.map(cell).join(", ") : typeof x === "object" ? Object.entries(x).map((e) => e[0] + "=" + cell(e[1])).join(" ") : String(x));
  const table = (rows, cols) => {
    const grid = [cols.map(word)].concat(rows.map((r) => cols.map((c) => cell(r[c]))));
    const w = cols.map((_, i) => Math.max(...grid.map((r) => r[i].length)));
    return grid.map((r) => r.map((c, i) => c.padEnd(w[i])).join("  ").trimEnd()).join("\n");
  };
  const flat = (o) => o && typeof o === "object" && !Array.isArray(o) && Object.values(o).every((x) => scalar(x) || (Array.isArray(x) && x.every(scalar)));
  const ind = (t, p) => t.split("\n").map((l) => (l ? p + l : l)).join("\n");
  function go(x) {
    if (x == null) return "";
    if (scalar(x)) return String(x);
    if (Array.isArray(x)) {
      if (!x.length) return "None.";
      if (x.every(scalar)) return x.join("\n");
      if (x.every(flat)) {
        const cols = [];
        x.forEach((r) => Object.keys(r).forEach((k) => { if (!cols.includes(k)) cols.push(k); }));
        return table(x, cols);
      }
      return x.map(go).join("\n\n");
    }
    const keys = Object.keys(x).filter((k) => x[k] != null && x[k] !== "");
    if (!keys.length) return "None.";
    const w = Math.max(...keys.filter((k) => scalar(x[k]) || (Array.isArray(x[k]) && x[k].every(scalar))).map((k) => word(k).length), 0) + 2;
    return keys.map((k) => {
      const e = x[k];
      if (scalar(e) || (Array.isArray(e) && e.every(scalar))) return word(k).padEnd(w) + cell(e);
      return word(k) + "\n" + ind(go(e), "  ");
    }).join("\n");
  }
  return go(v);
}
// The small download icon on the cards of Monitor ▸ MCP and Monitor ▸ Node: the card's numbers as a CSV file, built in the
// browser from what the page already holds.  rows() runs at the click (the first row is the header).  A text cell that starts with
// = + - or @ is written with a leading apostrophe, so a spreadsheet cannot read a name that came from the network as a formula.
const csvCell = (v) => {
  if (v == null) return "";
  let s = String(v);
  if (typeof v !== "number" && /^[=+\-@\t\r]/.test(s)) s = "'" + s;
  return /[",\r\n]/.test(s) ? '"' + s.replace(/"/g, '""') + '"' : s;
};
const csvIso = (sec) => new Date(sec * 1000).toISOString();
const csvNum = (v) => (typeof v === "number" && isFinite(v) ? Math.round(v * 1000) / 1000 : "");
function saveCsv(name, rows) {
  const url = URL.createObjectURL(new Blob([rows.map((r) => r.map(csvCell).join(",")).join("\r\n") + "\r\n"], { type: "text/csv;charset=utf-8" }));
  const a = h("a", { href: url, download: name });
  document.body.append(a); a.click(); a.remove();
  setTimeout(() => URL.revokeObjectURL(url), 10000);
}
function csvButton(title, rows) {
  const ns = "http://www.w3.org/2000/svg", svg = document.createElementNS(ns, "svg"), p = document.createElementNS(ns, "path");
  for (const [k, v] of Object.entries({ viewBox: "0 0 24 24", "aria-hidden": "true", fill: "none", stroke: "currentColor", "stroke-width": "2", "stroke-linecap": "round", "stroke-linejoin": "round" })) svg.setAttribute(k, v);
  p.setAttribute("d", "M12 3v12m0 0l-4.5-4.5M12 15l4.5-4.5M4 20h16");
  svg.append(p);
  const file = "indir-" + title.toLowerCase().replace(/[^a-z0-9]+/g, "-").replace(/^-|-$/g, "") + ".csv";
  return h("button", { type: "button", class: "btn small csv", title: "Download as CSV", "aria-label": "Download " + title + " as CSV", onclick: () => saveCsv(file, rows()) }, svg);
}
// An expired certificate is logged (its state is cheap to check once per login).
async function certBanner() {
  try {
    const c = (await api("GET", "/api/tls")).data;
    if (c.expired) toLog("The GUI certificate has expired. Install a new one under Configure ▸ Web GUI.");
  } catch (_) { /* not critical */ }
}
const QCHARTS = {};   // the Node page's line chart, which the device pages draw their charts with

// ── Anycast, tab strip shared by Monitor and Operate: BGP | OSPF (Configure builds its own) ──
function anycastTabs(key, label, panes) {
  const NAMES = ["BGP", "OSPF"];
  const buttons = NAMES.map((name, i) => h("button", { type: "button", role: "tab", class: "dtab", onclick: () => show(i) }, name));
  function show(i, focus) {
    state[key] = i;
    refreshHelp();
    panes.forEach((p, j) => { p.hidden = j !== i; });
    buttons.forEach((b, j) => { b.setAttribute("aria-selected", j === i ? "true" : "false"); b.tabIndex = j === i ? 0 : -1; b.classList.toggle("on", j === i); });
    if (focus) buttons[i].focus();
  }
  const strip = h("div", { class: "dtabs", role: "tablist", "aria-label": label }, buttons);
  strip.addEventListener("keydown", (e) => {
    const d = e.key === "ArrowRight" ? 1 : e.key === "ArrowLeft" ? -1 : 0;
    if (!d) return;
    e.preventDefault();
    show((state[key] + d + NAMES.length) % NAMES.length, true);
  });
  show(state[key] >= 0 && state[key] < NAMES.length ? state[key] : 0);
  return strip;
}
const BOTH_BLOCKED = "BGP and OSPF are unavailable: DNSDirector is installed on this host.";
