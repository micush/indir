"use strict";
// InsightDirector web GUI: the alerts page.

// Configure ▸ Settings, Gateways, MCP, Devices, Web GUI, Monitoring, Alerts and Backup: one page each, all made from the one form
// (every page shows its own panel and saves through the same call).
// Configure ▸ Alerts: where alerts are sent, and the rules.  The rules come from the node (its catalog), the settings go back
// in the settings.alerts block; only a rule that was touched is written out in full, so the others keep following the defaults.
const ALERT_FIX = {};

// ── Scheduler  (CLI: --schedule, --schedule-history, --schedule-set, --schedule-del, --schedule-run) ──
// ── Monitor ▸ Alerts  (CLI: none yet) ───────────────────────────────────────
VIEWS.alerts = (() => {
  let status, box, last = "", showClosed = false, flt = "all";
  // the list's card stays in place between drawings: the filter and pages in its header (pg) keep the focus and what is typed
  let card, cardTitle, cardBody, pg, latest = null;
  const pagerKept = {};
  const expanded = {};   // device → opened (true) or closed (false) by the person; unset follows the default (open while few devices have alerts)
  const SEV = { critical: "bad", warning: "warn", info: "info" };
  const at = (u) => (u ? NMS.when(u) : "–");
  const alertOf = {};   // id → alert, to find the node that holds it
  const dur = (s) => { s = Math.max(0, Math.round(s)); const d = Math.floor(s / 86400), hh = Math.floor(s % 86400 / 3600), m = Math.floor(s % 3600 / 60);
    return d ? d + "d " + hh + "h" : hh ? hh + "h " + m + "m" : m ? m + "m" : s + "s"; };
  async function call(path, body, done) {
    try { const r = await alertAction(alertOf[body.id] || {}, path, body); if (r.data && r.data.message) toLog(r.data.message, true); clear(status); await VIEWS.alerts.poll(true); refreshAlertMark(); if (done) done(); } catch (e) { fail(status)(e); }
  }
  const copy = async (text) => { try { await navigator.clipboard.writeText(text); } catch (_) { /* no permission */ } };
  function draw(v) {
    latest = v;
    const sig = JSON.stringify([v, showClosed, NMS.useLocal(), pagerKept]);
    if (sig === last) return;
    last = sig;
    const rules = Object.fromEntries(v.rules.map((r) => [r.id, r]));
    for (const a of v.alerts) alertOf[a.id] = a;
    const real = box; box = h("div", {});
    try {
      const list = v.alerts.filter((a) => (showClosed || !a.closed) && (flt === "all" || (flt === "silenced" ? a.silenced_until : a.severity === flt)));
      const open = v.alerts.filter((a) => !a.closed);
      const text = (a) => "[" + a.severity + "] " + a.title + (a.subject ? " (" + a.subject + ")" : "") + ": " + a.message;
      const menu = (a) => {
        const d = rules[a.rule] || {};
        const more = [];
        if (!a.closed) for (const f of d.fix || []) more.push([ALERT_FIX[f] || f, () => call("fix", { id: a.id, action: f })]);
        if (d.go) more.push(["Go to " + (TABS.find((t) => t[0] === d.go) || [0, d.go])[1], () => selectTab(d.go)]);
        more.push(["Edit rule", () => { state.alertRule = a.rule; selectTab("cfg_alerts"); }]);
        const items = a.closed ? [["Copy", () => copy(text(a))], "-", ["More", more]] : [
          a.acked ? ["Unacknowledge", () => call("ack", { id: a.id, ack: false })] : ["Acknowledge", () => call("ack", { id: a.id, ack: true })],
          ["Silence", [["15 minutes", 15], ["1 hour", 60], ["4 hours", 240], ["1 day", 1440], ["7 days", 10080]].map(([l, m]) => [l, () => call("silence", { id: a.id, minutes: m })])],
          a.silenced_until ? ["Unsilence", () => call("silence", { id: a.id, minutes: 0 })] : null,
          ["Mark resolved", () => call("resolve", { id: a.id })],
          ["Copy", () => copy(text(a))], "-", ["More", more]].filter(Boolean);
        return rowMenu(items);
      };
      const stateCell = (a) => {
        if (a.closed) return [pill("closed", "ok"), " ", h("span", { class: "small muted" }, ({ cleared: "cleared by itself", manual: "marked resolved" + (a.resolved_by ? " by " + a.resolved_by : ""), "rule off": "rule turned off" })[a.resolution] || a.resolution)];
        const out = [];
        if (a.silenced_until) out.push(pill("silenced", ""), " ", h("span", { class: "small muted" }, "until " + at(a.silenced_until)));
        else if (a.acked) out.push(pill("acknowledged", "info"), " ", h("span", { class: "small muted" }, a.acked_by ? "by " + a.acked_by : ""));
        else if (a.recovering) out.push(pill("recovering", "warn"));
        else out.push(pill("open", SEV[a.severity] || ""));
        return out;
      };
      // one line per alert: a dot for the severity, the title, what is wrong (without the device name, which the group shows), how long
      const dot = (a) => h("span", { class: "adot " + (a.closed ? "ok" : SEV[a.severity] || "warn") });
      const flag = (a) => a.closed ? "closed" : a.silenced_until ? "silenced until " + at(a.silenced_until) : a.acked ? "acknowledged" + (a.acked_by ? " by " + a.acked_by : "") : a.recovering ? "recovering" : "";
      const detail = (a, dev) => (a.message || "").replace(new RegExp("^" + dev.replace(/[.*+?^${}()|[\]\\]/g, "\\$&") + ":\\s*"), "");
      const sub = (a, dev) => h("div", { class: "asub" + (a.closed ? " paused" : ""), tabindex: "0", oncontextmenu: menu(a),
        title: [a.title, a.message, ...(a.detail || []).map((x) => "  " + x), (v.clustered ? "node " + a._node + " · " : "") + "since " + at(a.opened) + (a.closed ? ", lasted " + dur(a.closed - a.opened) : ""), a.count > 1 ? "seen ×" + a.count : "", flag(a)].filter(Boolean).join("\n") },
        dot(a), h("span", { class: "agrow" }, h("span", {}, a.title), " ", h("span", { class: "muted small" }, detail(a, dev))),
        flag(a) ? h("span", { class: "small muted" }, a.closed ? "closed" : a.silenced_until ? "silenced" : a.acked ? "acknowledged" : "recovering") : null,
        h("span", { class: "small muted adur" }, a.closed ? dur(a.closed - a.opened) : dur(v.now - a.opened)));
      const devOf = alertAbout;
      // the header's filter takes single alerts (device, title, message, node, state); what is left is grouped, and the pages count devices
      const want = parseFilter(pagerKept.q);
      const words = (a) => [devOf(a), a.severity, a.title, a.message, (a.detail || []).join(" "), v.clustered ? a._node : "", flag(a)].join(" ").toLowerCase();
      const groups = new Map();
      for (const a of list.filter((x) => want.match((w) => hasWord(words(x), w)))) { const k = devOf(a); (groups.get(k) || groups.set(k, []).get(k)).push(a); }
      const rank = (g) => g.some((a) => !a.closed && a.severity === "critical") ? 0 : g.some((a) => !a.closed) ? 1 : 2;
      const names = [...groups.keys()].sort((x, y) => rank(groups.get(x)) - rank(groups.get(y)) || x.localeCompare(y, undefined, { numeric: true }));
      const bulk = (g, path, body) => async () => { try { for (const a of g.filter((x) => !x.closed)) await alertAction(a, path, { id: a.id, ...body }); await VIEWS.alerts.poll(true); refreshAlertMark(); } catch (e) { toLog(e.message); } };
      const groupMenu = (g) => rowMenu([["Acknowledge all", bulk(g, "ack", { ack: true })],
        ["Silence all", [["15 minutes", 15], ["1 hour", 60], ["4 hours", 240], ["1 day", 1440], ["7 days", 10080]].map(([l, m]) => [l, bulk(g, "silence", { minutes: m })])],
        ["Mark all resolved", bulk(g, "resolve", {})]]);
      const grp = (dev) => {
        // within a device: open before closed, critical first, by alert, and then by what it is about with numbers as numbers (1/2 before 1/10)
        const order = { critical: 0, warning: 1 }, num = (x, y) => String(x || "").localeCompare(String(y || ""), undefined, { numeric: true });
        const g = groups.get(dev).sort((a, b) => (!!a.closed - !!b.closed) || ((order[a.severity] ?? 2) - (order[b.severity] ?? 2)) || num(a.title, b.title) || num(a.message, b.message)), live = g.filter((a) => !a.closed), nc = live.filter((a) => a.severity === "critical").length, ni = live.filter((a) => a.severity === "info").length, nw = live.length - nc - ni;
        const on = expanded[dev] === undefined ? names.length <= 5 : expanded[dev];
        const head = h("div", { class: "ahead", role: "button", tabindex: "0", "aria-expanded": on ? "true" : "false", oncontextmenu: groupMenu(g),
          onclick: (e) => { for (const d of allOfThem(e) ? names : [dev]) expanded[d] = !on; last = ""; draw(v); }, onkeydown: (e) => { if (e.key === "Enter" || e.key === " ") { e.preventDefault(); head.click(); } } },
          h("span", { class: "achev" }, on ? "▾" : "▸"), h("b", {}, dev), h("span", { class: "muted small" }, g.length + (g.length === 1 ? " alert" : " alerts") + (v.clustered && new Set(g.map((a) => a._node)).size === 1 ? " · " + g[0]._node : "")),
          h("span", { class: "grow" }), nc ? h("span", { class: "pill bad" }, nc + " critical") : null, nw ? h("span", { class: "pill warn" }, nw + (nw === 1 ? " warning" : " warnings")) : null, ni ? h("span", { class: "pill info" }, ni + " info") : null,
          !live.length ? h("span", { class: "pill ok" }, "closed") : null);
        return h("div", { class: "agroup" }, head, ...(on ? g.map((a) => sub(a, dev)) : []));
      };
      const chip = (id, label, n) => h("button", { type: "button", class: "achip" + (flt === id ? " on" : ""), onclick: () => { flt = flt === id && id !== "all" ? "all" : id; last = ""; draw(v); } }, label + (n != null ? " " + n : ""));
      const liveAll = v.alerts.filter((a) => !a.closed);
      const closedBox = h("input", { type: "checkbox", checked: showClosed });
      closedBox.addEventListener("change", () => { showClosed = closedBox.checked; last = ""; if (!showClosed) draw(v); alertsAll({ closed: showClosed }).then(draw, fail(status)); });
      const crit = open.filter((a) => a.severity === "critical" && !a.silenced_until && !a.acked).length;
      // the top: how it stands (the ring) and what is open, by kind, as tiles
      const live = open.filter((x) => !x.silenced_until), need = live.filter((x) => !x.acked);
      const nCrit = need.filter((x) => x.severity === "critical").length, nWarn = need.filter((x) => x.severity === "warning").length;
      const tone = nCrit ? "bad" : need.length ? "warn" : "ok";   // info alerts count too: not green while any needs attention
      box.append(KIT.top(
        KIT.hero({ score: need.length ? need.length / open.length : 1, tone, text: String(need.length), cap: "need attention",
          head: need.length ? need.length + (need.length === 1 ? " alert needs" : " alerts need") + " attention" : "Nothing needs attention",
          sub: (v.clustered ? "whole cluster" : v.node) + " · " + open.length + " open, " + open.filter((x) => x.acked).length + " acknowledged, " + open.filter((x) => x.silenced_until).length + " silenced" }),
        KIT.tiles([
          { tone: "bad", icon: "bad", label: "Critical", value: nCrit, sub: nCrit ? "not acknowledged" : "none open" },
          { tone: "warn", icon: "warn", label: "Warnings", value: nWarn, sub: nWarn ? "not acknowledged" : "none open" },
          { tone: "t1", icon: "ok", label: "Acknowledged", value: open.filter((x) => x.acked).length, sub: "someone is on it" },
          { tone: "t7", icon: "clock", label: "Silenced", value: open.filter((x) => x.silenced_until).length + " / " + v.silences.length, sub: "alerts / silence rules" }])));
      if (v.down && v.down.length) toLog("Alerts not heard from: " + v.down.map((d) => d.node + " (" + d.error + ")").join(", "), true);
      cardTitle.textContent = tc(v.clustered ? "Alerts of the cluster" : "Alerts of " + v.node);
      const shown = pg.slice(names, (dev) => groups.get(dev).map(words).join(" "));
      fill(cardBody,
        h("div", { class: "toolbar" }, chip("all", "All", liveAll.length), chip("critical", "Critical", liveAll.filter((a) => a.severity === "critical").length), chip("warning", "Warning", liveAll.filter((a) => a.severity === "warning").length), chip("info", "Info", liveAll.filter((a) => a.severity === "info").length),
          chip("silenced", "Silenced", liveAll.filter((a) => a.silenced_until).length), h("span", { class: "grow" }), h("label", { class: "nt-opt" }, closedBox, " Show closed"), NMS.localBox(() => { last = ""; draw(v); })),
        names.length ? h("div", { class: "alist" }, ...shown.map(grp)) : h("div", { class: "empty" }, showClosed || flt !== "all" || pagerKept.q ? "Nothing matches." : "No open alerts."));
      card.hidden = false;
    } finally { morph(real, box); box = real; }
  }
  return {
    async mount(main) {
      status = h("div", { "aria-live": "polite" }); box = h("div", {}); last = "";
      pg = DATAVIEW.pager(() => { if (latest) draw(latest); }, 50, pagerKept);
      cardTitle = h("h2", {}); cardBody = h("div", { class: "body" });
      card = h("div", { class: "card alertcard", hidden: true }, h("header", { class: "bar" }, cardTitle, h("span", { class: "grow" }), pg.el), cardBody);
      main.append(status, box, card);
      try { draw(await alertsAll({ closed: showClosed })); } catch (e) { fail(status)(e); }
    },
    async poll(force) { if (force) last = ""; const c = showClosed, v = await alertsAll({ closed: c, fresh: !!force }); if (c === showClosed) draw(v); },
    poll_ms: 5000,
  };
})();
