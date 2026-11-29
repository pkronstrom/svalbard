// A vault's overview: what it is, how full it is, and where to go next.
// Staged changes appear only when there are some.
import { app, el, icon, gb, api, banner, fail, shell, presetOf, plural, action, draftStatus, draftSize, startJob, refreshVault, render } from "/app.js";

// downloadOnly reports whether the draft's pending changes are only things
// to download: chosen when the vault was made, or added since. Those need no
// second review; removals and updates do.
export function downloadOnly(d) {
  const states = Object.values(d.states || {});
  // Review stops a selection that does not fit or cannot be found, so
  // those go through it.
  // A plan with nothing to download (a build, say) goes through review too,
  // rather than offering to download nothing.
  return d.changes > 0 && states.every((st) => st.state !== "remove" && st.state !== "update")
    && !draftSize(d).over && !(d.missing || []).length && (d.plan?.Detail?.download || []).length > 0;
}

export const platformNames = { "macos-arm64": "Mac, Apple silicon", "macos-x86_64": "Mac, Intel", "linux-x86_64": "Linux, x86-64", "linux-arm64": "Linux, ARM" };

// runtimeLine says which Svalbard is on the drive against this computer's.
function runtimeLine(runtime) {
  const version = (app.vault && app.vault.version) || "";
  const host = /^\d/.test(version) ? version : "a development build";
  const drive = runtime.version ? "Svalbard " + runtime.version : "An earlier Svalbard";
  if (!runtime.known) return drive + " is on the drive.";
  if (!runtime.behind) return (runtime.version ? "Svalbard " + runtime.version : "This computer's Svalbard") + ", the same as this computer.";
  return drive + " is on the drive; this computer has " + host + "." + (app.draft.changes ? " Synchronizing updates it." : "");
}

// hasAtlas reports whether the vault has its atlas (web-launcher) on the
// drive, which the atlas action opens.
export function hasAtlas(d) {
  const st = (d.states || {})["web-launcher"];
  return Boolean(st && ["installed", "update", "update-available", "remove"].includes(st.state));
}

export async function openAtlas() {
  try {
    await api("POST", "/api/vault/atlas", { root: app.draft.root });
    banner("The vault's atlas is opening in a new browser tab.");
  } catch (error) { fail(error); }
}

// searchLine says how the vault searches, without implying an index it
// will not rebuild.
export function searchLine(strategy, index, settings = {}) {
  const articles = index.Keyword ? index.Articles.toLocaleString() + " articles" : "";
  if (strategy === "none") return articles ? "Not rebuilt after changes · " + articles + " indexed earlier" : "No search index";
  const kinds = ["Keyword", settings.meaning ? "meaning" : "", settings.speech ? "video speech" : ""].filter(Boolean);
  return kinds.join(kinds.length > 2 ? ", " : " and ").replace(/, ([^,]*)$/, " and $1") + " search · " + (articles || "not built yet");
}

const date = (iso) => iso ? new Date(iso).toLocaleDateString(undefined, { year: "numeric", month: "short", day: "numeric" }) : "never";

// vaultName is what people call the vault: its label, else its name.
export function vaultName() {
  const sum = (app.vault && app.vault.summary) || {};
  return sum.Label || sum.Name || app.draft.label || "Vault";
}

async function rename(input) {
  try {
    await api("POST", "/api/vault/label", { root: app.draft.root, label: input.value });
    await refreshVault();
    app.ui.renaming = false;
    render();
  } catch (error) { fail(error); }
}

async function reveal() {
  try { await api("POST", "/api/vault/reveal", { root: app.draft.root }); }
  catch (error) { fail(error); }
}

const mac = /Mac/.test(navigator.platform);

// storage shows what the vault takes beside everything else on its disk,
// so a small vault on a large shared disk does not look nearly full.
function storage(sum, disk) {
  const vault = sum.UsedGB || 0;
  if (!disk || !disk.total_gb) return el("dl", { class: "figures-row" }, el("div", {}, el("dt", { class: "label" }, "This vault"), el("dd", {}, gb(vault))));
  const free = disk.free_gb, other = Math.max(0, disk.total_gb - free - vault);
  const pct = (x) => Math.max(0, Math.min(100, (x / disk.total_gb) * 100));
  return el("section", { class: "storage", "aria-label": "Storage" },
    el("dl", { class: "figures-row" },
      el("div", {}, el("dt", { class: "label" }, "This vault"), el("dd", {}, gb(vault))),
      el("div", {}, el("dt", { class: "label" }, "Free on this disk"), el("dd", {}, gb(free))),
      el("div", {}, el("dt", { class: "label" }, "Disk size"), el("dd", {}, gb(disk.total_gb)))),
    el("div", { class: "split-bar", role: "img", "aria-label": "This vault " + gb(vault) + ", other files " + gb(other) + ", free " + gb(free) },
      el("span", { class: "vault", style: `width:${pct(vault)}%` }), el("span", { class: "other", style: `width:${pct(other)}%` })),
    el("p", { class: "legend" },
      el("span", { class: "key vault" }, "This vault " + gb(vault)),
      el("span", { class: "key other" }, (disk.shared ? "Other files on this computer " : "Other files ") + gb(other)),
      el("span", { class: "key free" }, "Free " + gb(free))));
}

export function renderOverview() {
  const d = app.draft;
  const sum = (app.vault && app.vault.summary) || {};
  const index = (app.vault && app.vault.index) || {};
  const disk = app.vault && app.vault.disk;
  const preset = presetOf(d.preset);
  const strategy = sum.IndexStrategy || "keyword";
  const runtime = sum.Runtime || {};
  const intents = [
    d.available.length ? [`#/d/${d.id}/updates`, plural(d.available.length, "update") + " available", "Newer versions of installed recipes.", "warn"] : null,
    [`#/d/${d.id}/recipes`, "Add or remove recipes", "Change what the vault holds; nothing is written until you review it."],
    [`#/d/${d.id}/custom`, "Add custom content", "Your own files, kept with the vault."],
    [`#/d/${d.id}/config`, "Configuration", "Computers it runs on, and its search index."],
  ].filter(Boolean);
  const nameInput = el("input", { class: "input rename-input", value: vaultName(), "aria-label": "Vault name", onkeydown: (e) => { if (e.key === "Enter") rename(nameInput); if (e.key === "Escape") { app.ui.renaming = false; render(); } } });
  return shell({
    page: "overview", folio: ["Vault / Overview", preset ? (preset.Label || preset.Name) + " edition" : ""],
    title: vaultName(),
    subtitle: preset ? "A Svalbard archive from the " + (preset.Label || preset.Name) + " edition" : "A Svalbard archive",
    body: [
      app.ui.renaming ? el("div", { class: "rename" }, nameInput,
        el("button", { class: "btn", type: "button", onclick: () => rename(nameInput) }, "Save name"),
        el("button", { class: "ghost", type: "button", onclick: () => { app.ui.renaming = false; render(); } }, "Cancel"),
        el("span", { class: "meta" }, "The name is for people; the folder stays as it is.")) : null,
      el("section", { class: "location", "aria-label": "Location" },
        el("div", {}, el("span", { class: "label" }, "Location"),
          el("p", { class: "path", title: d.root }, d.root),
          disk ? el("p", { class: "meta" }, disk.shared ? "On this computer's own disk" : "On " + disk.name + " · " + disk.mount_point) : null),
        el("div", { class: "location-actions" },
          el("button", { class: "ghost", type: "button", onclick: reveal }, icon("folder"), mac ? "Show in Finder" : "Open folder"),
          app.ui.renaming ? null : el("button", { class: "ghost", type: "button", onclick: () => { app.ui.renaming = true; render().then(() => { const i = document.querySelector(".rename-input"); i && (i.focus(), i.select()); }); } }, "Rename"))),
      storage(sum, disk),
      el("div", { class: "overview-grid" },
        el("dl", { class: "facts" },
          el("dt", { class: "label" }, "Edition"), el("dd", {}, preset ? (preset.Label || preset.Name) + " (" + gb(preset.TargetGB) + ")" : "Custom selection"),
          el("dt", { class: "label" }, "Recipes"), el("dd", {}, plural(sum.Realized || 0, "installed item") + (sum.Pending ? " · " + sum.Pending + " not installed yet" : "")),
          el("dt", { class: "label" }, "Runs on"), el("dd", {}, (sum.Platforms || d.platforms || []).map((p) => platformNames[p] || p).join("; ")),
          el("dt", { class: "label" }, "Search"), el("dd", {}, searchLine(strategy, index, d.index)),
          el("dt", { class: "label" }, "Last written"), el("dd", {}, date(sum.LastApplied)),
          runtime.known || runtime.version ? [el("dt", { class: "label" }, "Svalbard"), el("dd", {}, runtimeLine(runtime))] : null),
        el("nav", { class: "intents", "aria-label": "Next actions" },
          el("h2", { class: "label" }, "Next actions"),
          el("ul", {}, intents.map(([href, title, sub, kind]) => el("li", {},
            el("a", { href, class: kind || "" }, el("span", {}, el("span", { class: "intent-title" }, title), el("span", { class: "desc" }, sub)), icon("arrow"))))),
          hasAtlas(d) ? el("button", { class: "link", type: "button", onclick: openAtlas }, "Open the vault's atlas", icon("arrow")) : null)),
    ],
    status: draftStatus(),
    // An apply installs this computer's Svalbard on the drive, so a drive
    // behind it is one action away even with nothing else to change.
    actions: !d.changes ? (runtime.behind ? [el("button", { class: "btn", type: "button", onclick: () => startJob("sync") }, "Update Svalbard on the drive", icon("arrow"))] : [])
      : downloadOnly(d) ? [action(`#/d/${d.id}/review`, "See the list"),
        el("button", { class: "btn", type: "button", onclick: () => startJob("sync") },
          "Download " + plural((d.plan.Detail.download || []).length, "item") + " · " + gb(d.plan.Detail.download_gb || 0), icon("arrow"))]
      : [action(`#/d/${d.id}/review`, "Review " + plural(d.changes, "change"), { primary: true })],
  });
}
