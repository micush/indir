"use strict";
// Light or dark: as the browser prefers, also when that changes while the page is open.  The sun and the moon in the page switch it for
// this browser; switched back to what the browser prefers, it follows the browser again.
(() => {
  const link = document.getElementById("darkmode"), key = "indir.speedtest.theme", prefers = matchMedia("(prefers-color-scheme: dark)");
  let own = "";   // "dark" or "light" while it is not the browser's own
  try { own = localStorage.getItem(key) || ""; } catch (_) { /* no storage: the browser's own */ }
  const isDark = () => (own ? own === "dark" : prefers.matches);
  const show = () => {
    const dark = isDark();
    link.media = dark ? "all" : "not all";
    for (const s of ["", "-Mob"]) for (const [id, on] of [["nightmode", dark], ["daymode", !dark]]) { const el = document.getElementById(id + s); if (el) el.style.display = on ? "inline-block" : "none"; }
  };
  show();
  prefers.addEventListener("change", show);
  document.addEventListener("DOMContentLoaded", () => {
    show();
    for (const id of ["nightmode", "daymode", "nightmode-Mob", "daymode-Mob"]) document.getElementById(id).addEventListener("click", () => {
      const dark = !isDark();
      own = dark === prefers.matches ? "" : dark ? "dark" : "light";
      try { if (own) localStorage.setItem(key, own); else localStorage.removeItem(key); } catch (_) { /* not kept */ }
      show();
    });
  });
})();
