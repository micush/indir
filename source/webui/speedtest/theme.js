"use strict";
// Light or dark: what was chosen here before, else what the browser prefers.  The sun and the moon in the page switch it.
(() => {
  const link = document.getElementById("darkmode"), key = "indir.speedtest.theme";
  let dark = matchMedia("(prefers-color-scheme: dark)").matches;
  try { const t = localStorage.getItem(key); if (t) dark = t === "dark"; } catch (_) { /* no storage: the browser's own */ }
  const show = () => {
    link.media = dark ? "all" : "not all";
    for (const s of ["", "-Mob"]) for (const [id, on] of [["nightmode", dark], ["daymode", !dark]]) { const el = document.getElementById(id + s); if (el) el.style.display = on ? "inline-block" : "none"; }
  };
  show();
  document.addEventListener("DOMContentLoaded", () => {
    show();
    for (const id of ["nightmode", "daymode", "nightmode-Mob", "daymode-Mob"]) document.getElementById(id).addEventListener("click", () => {
      dark = !dark;
      try { localStorage.setItem(key, dark ? "dark" : "light"); } catch (_) { /* not kept */ }
      show();
    });
  });
})();
