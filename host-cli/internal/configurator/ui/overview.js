// A vault's overview: what it is, how full it is, and where to go next.
// Staged changes appear only when there are some.
import { app, el, icon, gb, api, banner, fail, shell, presetOf, plural, action, draftStatus, startJob } from "/app.js";

// downloadOnly reports whether the draft's pending changes are only things
// to download: chosen when the vault was made, or added since. Those need no
// second review; removals and updates do.
export function downloadOnly(d) {
  const states = Object.values(d.states || {});
  return d.changes > 0 && states.every((st) => st.state !== "remove" && st.state !== "update");
}

export const platformNames = { "macos-arm64": "Mac, Apple silicon", "macos-x86_64": "Mac, Intel", "linux-x86_64": "Linux, x86-64", "linux-arm64": "Linux, ARM" };
export const strategyNames = { keyword: "Keyword search", semantic: "Keyword and meaning search", full: "Full search with all embeddings", none: "No search index" };

export async function openAtlas() {
  try {
    await api("POST", "/api/vault/atlas", { root: app.draft.root });
    banner("The vault's atlas is opening in a new browser tab.");
  } catch (error) { fail(error); }
}

// searchLine says how the vault searches, without implying an index it
// will not rebuild.
export function searchLine(strategy, index) {
  const articles = index.Keyword ? index.Articles.toLocaleString() + " articles" : "";
  if (strategy === "none") return articles ? "Not rebuilt after changes · " + articles + " indexed earlier" : "No search index";
  return (strategyNames[strategy] || strategy) + " · " + (articles || "not built yet");
}

const date = (iso) => iso ? new Date(iso).toLocaleDateString(undefined, { year: "numeric", month: "short", day: "numeric" }) : "never";

export function renderOverview() {
  const d = app.draft;
  const sum = (app.vault && app.vault.summary) || {};
  const index = (app.vault && app.vault.index) || {};
  const preset = presetOf(d.preset);
  const total = (app.vault && app.vault.total_gb) || 0;
  const inUse = total ? total - (sum.FreeGB || 0) : 0;
  const pct = total ? Math.min(100, (inUse / total) * 100) : 0;
  const strategy = sum.IndexStrategy || "keyword";
  const intents = [
    d.available.length ? [`#/d/${d.id}/updates`, plural(d.available.length, "update") + " available", "Newer versions of installed recipes.", "warn"] : null,
    [`#/d/${d.id}/recipes`, "Add or remove recipes", "Change what the vault holds; nothing is written until you review it."],
    [`#/d/${d.id}/custom`, "Add custom content", "Your own files, kept with the vault."],
    [`#/d/${d.id}/config`, "Configuration", "Computers it runs on, and its search index."],
  ].filter(Boolean);
  return shell({
    page: "overview", folio: ["Vault / Overview", sum.Name || ""],
    title: preset ? preset.Label || preset.Name : sum.Name || "Vault",
    subtitle: (preset ? "A Svalbard archive from the " + (preset.Label || preset.Name) + " edition" : "A Svalbard archive") + " · " + d.root,
    body: [
      el("section", { class: "storage", "aria-label": "Storage" },
        el("dl", { class: "figures-row" },
          el("div", {}, el("dt", { class: "label" }, "Archive contents"), el("dd", {}, gb(sum.UsedGB || 0))),
          el("div", {}, el("dt", { class: "label" }, "Drive capacity"), el("dd", {}, gb(total))),
          el("div", {}, el("dt", { class: "label" }, "Remaining space"), el("dd", {}, gb(sum.FreeGB || 0)))),
        total ? el("div", { class: "bar", role: "img", "aria-label": Math.round(pct) + "% of the drive in use, by the vault and anything else on it" }, el("span", { style: `width:${pct}%` })) : null),
      el("div", { class: "overview-grid" },
        el("dl", { class: "facts" },
          el("dt", { class: "label" }, "Edition"), el("dd", {}, preset ? (preset.Label || preset.Name) + " (" + gb(preset.TargetGB) + ")" : "Custom selection"),
          el("dt", { class: "label" }, "Recipes"), el("dd", {}, plural(sum.Realized || 0, "installed item") + (sum.Pending ? " · " + sum.Pending + " not installed yet" : "")),
          el("dt", { class: "label" }, "Runs on"), el("dd", {}, (sum.Platforms || d.platforms || []).map((p) => platformNames[p] || p).join("; ")),
          el("dt", { class: "label" }, "Search"), el("dd", {}, searchLine(strategy, index)),
          el("dt", { class: "label" }, "Last written"), el("dd", {}, date(sum.LastApplied))),
        el("nav", { class: "intents", "aria-label": "Next actions" },
          el("h2", { class: "label" }, "Next actions"),
          el("ul", {}, intents.map(([href, title, sub, kind]) => el("li", {},
            el("a", { href, class: kind || "" }, el("span", {}, el("span", { class: "intent-title" }, title), el("span", { class: "desc" }, sub)), icon("arrow"))))),
          el("button", { class: "link", type: "button", onclick: openAtlas }, "Open the vault's atlas", icon("arrow")))),
    ],
    status: draftStatus(),
    actions: !d.changes ? []
      : downloadOnly(d) ? [action(`#/d/${d.id}/review`, "See the list"),
        el("button", { class: "btn", type: "button", onclick: () => startJob("sync") },
          "Download " + plural(d.plan.Detail.download.length, "item") + " · " + gb(d.plan.Detail.download_gb || 0), icon("arrow"))]
      : [action(`#/d/${d.id}/review`, "Review " + plural(d.changes, "change"), { primary: true })],
  });
}
