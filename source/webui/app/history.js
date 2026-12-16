"use strict";
// InsightDirector web GUI: the history page.

// ── History  (CLI: --versions, --version-show/-diff/-snapshot/-restore/-export, --config-import) ──
VIEWS.history = (() => {
  let tbody, tilesBox, panel, status, pg, file, picked = [], list = [], sel = null, loaded = false;
  const kept = {};   // the filter, the page and the page size, kept while the web page is open
  const actor = (v) => v.actor + (v.manual ? " · manual" : "");

  // The actions are in the right-click menu: on a version, those for it and the general ones; elsewhere in the list, the general ones.
  function select(id) {
    sel = id;
    for (const tr of tbody.querySelectorAll("tr[data-id]")) tr.classList.toggle("sel", tr.dataset.id === id);
  }
  function download(id) {
    const a = h("a", { href: route("/api/versions/download?id=" + encodeURIComponent(id)), download: "" });
    document.body.append(a); a.click(); a.remove();
  }

  function drawDiff(d) {
    const rows = (d.lines || []).map((l) => h("tr", { class: "dl " + ({ "+": "add", "-": "del", "@": "skip" }[l.op] || "ctx") },
      h("td", { class: "op" }, l.op === "@" ? "" : l.op), h("td", { class: "mono ln" }, l.op === "@" ? "… " + l.text : l.text)));
    clear(panel).append(h("div", { class: "card" },
      h("header", {}, h("h2", {}, tc("Changes")), h("span", { class: "mono muted" }, d.a.id + " → " + d.b.id),
        h("span", { class: "spacer" }), h("button", { class: "btn small", type: "button", onclick: () => clear(panel) }, "Close")),
      h("div", { class: "body" },
        d.same ? h("div", { class: "empty" }, "The two versions are identical.") : [
          h("ul", { class: "changes" }, (d.sections || []).map((s) => h("li", {}, h("strong", {}, s.label + ": "), s.detail))),
          h("div", { class: "scroll" }, h("table", { class: "diff" }, h("tbody", {}, rows)))])));
    panel.scrollIntoView({ block: "nearest" });
  }
  async function diff(a, b) {
    try { drawDiff((await api("GET", "/api/versions/diff?a=" + encodeURIComponent(a) + "&b=" + encodeURIComponent(b))).data); }
    catch (e) { fail(status)(e); }
  }
  async function view(id) {
    try {
      const r = (await api("GET", "/api/versions/get?id=" + encodeURIComponent(id))).data;
      clear(panel).append(h("div", { class: "card" },
        h("header", {}, h("h2", {}, "Version " + id), h("span", { class: "muted" }, when(r.meta.at) + " · " + r.meta.actor),
          h("span", { class: "spacer" }), h("button", { class: "btn small", type: "button", onclick: () => clear(panel) }, "Close")),
        h("div", { class: "body" }, h("pre", { class: "help" }, JSON.stringify(r.config, null, 2)))));
    } catch (e) { fail(status)(e); }
  }
  async function restore(v) {
    if (!confirm("Restore version " + v.id + " (" + when(v.at) + ") and apply it now?\n\nThe current configuration is saved as a new version first, so you can come back.")) return;
    try { await api("POST", "/api/versions/restore", { id: v.id }); say(status, "ok", "Version " + v.id + " restored and applied."); await load(); }
    catch (e) { fail(status)(e); }
  }
  async function load() {
    list = (await api("GET", "/api/versions")).data;
    picked = picked.filter((id) => list.some((v) => v.id === id));
    if (sel !== null && !list.some((v) => v.id === sel)) sel = null;
    const ago = (t) => NMS.ago(Date.parse(t) / 1000), manual = list.filter((v) => v.manual).length, actors = new Set(list.map((v) => v.actor)).size;
    clear(tilesBox).append(KIT.tiles(list.length ? [
      { tone: "t1", icon: "box", label: "Versions", value: String(list.length), sub: "kept of the configuration" },
      { tone: "t3", icon: "clock", label: "Latest", value: h("span", { class: "dash-tile-small" }, ago(list[0].at)), sub: actor(list[0]) },
      { tone: "t7", icon: "user", label: "Changed by", value: String(actors), sub: actors === 1 ? "one actor" : "different actors" },
      { tone: "t5", icon: "gear", label: "By hand", value: String(manual), sub: "saved or uploaded manually" }] : []));
    loaded = true;
    paint();
  }
  // what the filter looks through: the time as shown, who, what changed, the note, and "latest" for the newest
  const words = (v) => [when(v.at), actor(v), v.summary, v.note, v === list[0] ? "latest" : ""].filter(Boolean).join(" ");
  function paint() {
    if (!loaded) return;
    const shown = pg.slice(list, words);
    if (!shown.some((v) => v.id === sel)) sel = null;   // a version that is not on the screen is not highlighted
    clear(tbody);
    if (!shown.length) tbody.append(h("tr", {}, h("td", { colspan: 4, class: "empty" }, list.length ? "No version matches the filter." : "Nothing recorded yet. A version is saved every time the configuration changes.")));
    for (const v of shown) {
      const cb = h("input", { type: "checkbox", "aria-label": "Compare version " + v.id, checked: picked.includes(v.id), onchange: () => {
        picked = cb.checked ? [...picked, v.id].slice(-2) : picked.filter((x) => x !== v.id);
        for (const o of tbody.querySelectorAll("input[type=checkbox]")) o.checked = picked.includes(o.dataset.id);
      } });
      cb.dataset.id = v.id;
      const tr = h("tr", { "data-id": v.id, tabindex: "0", "aria-label": "Version " + v.id },
        h("td", {}, cb),
        h("td", { class: "nowrap" }, when(v.at), v === list[0] ? [" ", pill("latest", "info")] : null),
        h("td", {}, actor(v)),
        h("td", { class: "wrap" }, v.summary, v.note ? h("div", { class: "muted" }, "“" + v.note + "”") : null));
      tr.addEventListener("click", () => select(v.id));
      tr.addEventListener("contextmenu", (e) => { select(v.id); menu(v)(e); });
      tr.addEventListener("keydown", (e) => { if (e.key === "Enter" || e.key === " ") { if (e.target === tr) { e.preventDefault(); select(v.id); } } });
      tbody.append(tr);
    }
    select(sel);
  }
  async function snapshot() {
    try { await api("POST", "/api/versions/snapshot", {}); say(status, "ok", "Snapshot saved."); await load(); } catch (e) { fail(status)(e); }
  }
  // v is the version right-clicked, or null.  What cannot be done is left out: the oldest version has no previous one, and
  // Compare ticked needs two ticks.
  function menu(v) {
    const older = v && list[list.indexOf(v) + 1];
    const items = v ? [["View", () => view(v.id)], ["Diff vs live", () => diff(v.id, "current")],
      ...(older ? [["Diff vs previous", () => diff(older.id, v.id)]] : [])] : [];
    if (picked.length === 2) items.push(["Compare ticked", () => diff(picked[1], picked[0])]);
    if (v) items.push(["Download", () => download(v.id)], "-", ["Restore", () => restore(v), "danger"]);
    if (items.length) items.push("-");
    items.push(["Snapshot now", snapshot], ["Upload", () => file.click()]);
    return rowMenu(items);
  }
  return {
    mount(main) {
      status = h("div", { "aria-live": "polite" });
      panel = h("div", {}); tilesBox = h("div", {});
      tbody = h("tbody", {});
      file = h("input", { type: "file", accept: ".json,application/json", class: "hidden", "aria-label": "Configuration file" });
      file.addEventListener("change", async () => {
        const f = file.files[0]; file.value = "";
        if (!f) return;
        let cfg;
        try { cfg = JSON.parse(await f.text()); } catch (e) { say(status, "bad", "Not valid JSON: " + e.message); return; }
        if (!confirm("Replace the whole configuration with " + f.name + " and apply it now?")) return;
        try { await api("POST", "/api/versions/upload", { config: cfg, note: "uploaded " + f.name }); say(status, "ok", "Configuration from " + f.name + " applied."); await load(); }
        catch (e) { fail(status)(e); }
      });
      sel = null; loaded = false;
      pg = DATAVIEW.pager(paint, 50, kept);
      pg.el.classList.add("hist-pager");   // on the right of the header, on its own line when the buttons leave no room
      main.append(
        file,
        status, tilesBox,
        h("div", { class: "card", oncontextmenu: (e) => { if (!e.target.closest("input, select, button")) menu(null)(e); } },
          h("header", { class: "bar" }, pg.el),
          h("div", { class: "scroll" }, h("table", {},
            h("thead", {}, h("tr", {}, ["", "When", "Who", "What changed"].map((t) => h("th", {}, t)))), tbody))),
        panel);
      load().catch(fail(status));
    },
  };
})();
