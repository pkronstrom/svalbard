// The configurator page: welcome, new vault, workbench, review and
// downloads, over the local JSON API. State lives in the server's draft;
// this page renders it and sends changes with the draft's revision.
import { renderWorkbench } from "/workbench.js";
import { renderDownloads, watchJob } from "/jobs.js";

const key = sessionStorage.getItem("svalbard-configurator-key");
export const app = {
  catalog: null,      // CatalogView for catalogPlatforms
  catalogPlatforms: "",
  draft: null,        // DraftView of the open vault
  vault: null,        // summary, updates and index state of an existing vault
  job: null,          // latest job of the open vault
  view: { filter: "", type: "", tag: "", mode: "tree", group: "", detail: "" },
};

export const $ = (selector, root = document) => root.querySelector(selector);
export const el = (tag, attrs = {}, ...children) => {
  const node = document.createElement(tag);
  for (const [name, value] of Object.entries(attrs)) {
    if (value === false || value == null) continue;
    if (name.startsWith("on")) node.addEventListener(name.slice(2), value);
    else if (name === "class") node.className = value;
    else node.setAttribute(name, value === true ? "" : value);
  }
  node.append(...children.flat(Infinity).filter((c) => c != null && c !== false));
  return node;
};
export const icon = (name) => {
  const svg = document.createElementNS("http://www.w3.org/2000/svg", "svg");
  svg.setAttribute("class", "i");
  svg.setAttribute("aria-hidden", "true");
  const use = document.createElementNS("http://www.w3.org/2000/svg", "use");
  use.setAttribute("href", "#i-" + name);
  svg.append(use);
  return svg;
};
export const gb = (n) => n >= 10 ? n.toFixed(0) + " GB" : n >= 1 ? n.toFixed(1) + " GB"
  : n * 1024 >= 1 ? Math.round(n * 1024) + " MB" : n > 0 ? "<1 MB" : "0 GB";

export class ApiError extends Error {
  constructor(status, body) {
    super(body.error || "Request failed (" + status + ")");
    this.status = status;
    this.body = body;
  }
}

export async function api(method, path, body) {
  const response = await fetch(path, {
    method,
    headers: { "X-Svalbard-Key": key, ...(body ? { "Content-Type": "application/json" } : {}) },
    body: body ? JSON.stringify(body) : undefined,
  });
  const text = await response.text();
  let data = {};
  try { data = text ? JSON.parse(text) : {}; } catch { data = { error: text.trim() }; }
  if (response.status === 401) sessionEnded();
  if (!response.ok) throw new ApiError(response.status, data);
  return data;
}

export function banner(message, kind = "", ...actions) {
  const node = $("#banner");
  node.className = "banner " + kind;
  node.replaceChildren(el("span", {}, message), ...actions);
  node.hidden = !message;
}

export function fail(error) {
  banner(error.message, "error");
}

function sessionEnded() {
  $("#main").replaceChildren(el("section", { class: "welcome" },
    el("h1", { class: "page-title" }, "This session has ended"),
    el("p", { class: "lede" }, "Run svalbard launch in a terminal to open the configurator again.")));
}

// Draft changes: every edit names the revision it was made against.
export async function changeDraft(ids, on) {
  try {
    app.draft = await api("POST", "/api/draft", { root: app.draft.root, rev: app.draft.rev, ids, on });
  } catch (error) {
    if (error.status === 409) {
      app.draft = await api("GET", "/api/draft?root=" + encodeURIComponent(app.draft.root));
      banner("The selection changed in another tab. This is the current one.");
    } else fail(error);
  }
  render();
}

export async function saveDraft() {
  try {
    app.draft = await api("POST", "/api/draft/save", { root: app.draft.root, rev: app.draft.rev });
    banner("Selection saved. Apply it now or later to download the changes.");
    await loadVault();
  } catch (error) {
    if (error.status === 409 && error.body.outside) offerRebase(error.body.outside);
    else fail(error);
  }
  render();
}

function offerRebase(outside) {
  banner("The selection was changed elsewhere (" + outside.join(", ") + "). Your changes were not saved.", "",
    el("button", { class: "btn", onclick: async () => {
      try {
        app.draft = await api("POST", "/api/draft/rebase", { root: app.draft.root, rev: app.draft.rev });
        banner("Your changes now sit on top of the current selection. Review and save again.");
      } catch (error) { fail(error); }
      render();
    } }, "Keep both"));
}

export async function ensureCatalog(platforms) {
  const wanted = (platforms || []).join(",");
  if (app.catalog && app.catalogPlatforms === wanted) return;
  app.catalog = await api("GET", "/api/catalog?platforms=" + encodeURIComponent(wanted));
  app.catalogPlatforms = wanted;
}

export async function loadVault() {
  app.vault = app.draft && !app.draft.new
    ? await api("GET", "/api/vault?root=" + encodeURIComponent(app.draft.root)).catch(() => null)
    : null;
}

async function openVault(root) {
  try {
    app.draft = await api("POST", "/api/vaults/open", { root });
    await Promise.all([ensureCatalog(app.draft.platforms), loadVault()]);
    app.view.detail = "";
    location.hash = "#workbench";
    watchJob(app.draft.root, false);
  } catch (error) { fail(error); }
}

export async function startJob(kind, extra = {}) {
  try {
    app.job = await api("POST", "/api/jobs", { root: app.draft.root, kind, rev: app.draft.rev, ...extra });
    banner("");
    watchJob(app.draft.root, true);
    location.hash = "#downloads";
  } catch (error) {
    if (error.status === 409 && error.body.outside) offerRebase(error.body.outside);
    else fail(error);
  }
}

// Screens
async function renderWelcome(main) {
  setHeader(null);
  const state = await api("GET", "/api/state");
  const vaults = state.vaults || [];
  main.replaceChildren(el("section", { class: "welcome" },
    el("div", {},
      el("h1", { class: "page-title" }, "Offline drives"),
      el("p", { class: "lede" }, "Open a drive to see what it holds, change its contents and update it, or start a new one.")),
    vaults.length
      ? el("ul", { class: "vaults" }, vaults.map((v) => el("li", { class: "vault-row" },
          icon("drive"),
          el("div", {}, el("b", {}, v.name || v.root.split("/").pop()),
            el("span", { class: "sub" }, v.root + (v.preset ? " · from " + v.preset : ""))),
          v.error ? el("span", { class: "err" }, v.error)
            : el("span", { class: "num" }, v.items + " items" + (v.updates ? " · " + v.updates + " updates" : "") + " · " + gb(v.free_gb) + " free"),
          el("button", { class: "ghost", onclick: () => openVault(v.root), disabled: !!v.error }, "Open"))))
      : el("p", { class: "empty" }, "No drive with a Svalbard vault is plugged in. Plug one in and reload, or start a new one."),
    el("form", { class: "open-path", onsubmit: (e) => { e.preventDefault(); const p = e.target.elements.path.value.trim(); if (p) openVault(p); } },
      el("label", { class: "field" }, "Or open a vault folder",
        el("input", { class: "input", name: "path", placeholder: "/Volumes/KINGSTON/svalbard", autocomplete: "off" })),
      el("button", { class: "ghost", type: "submit" }, "Open folder")),
    el("div", { class: "row-actions" },
      el("button", { class: "btn", onclick: () => { location.hash = "#new"; } }, "New drive"))));
}

const platformNames = { "macos-arm64": "Mac, Apple silicon", "macos-x86_64": "Mac, Intel", "linux-x86_64": "Linux, x86-64", "linux-arm64": "Linux, ARM" };
const hostPlatform = () => /Mac/.test(navigator.platform) ? "macos-arm64" : "linux-x86_64";
const setup = { step: 1, target: "", platforms: [hostPlatform()], region: "default", preset: "" };

async function renderNew(main) {
  setHeader(null, "New drive");
  const state = await api("GET", "/api/state");
  await ensureCatalog(setup.platforms);
  const steps = el("ol", { class: "steps" },
    el("li", { "aria-current": setup.step === 1 ? "step" : null }, "1. Where"),
    el("li", { "aria-current": setup.step === 2 ? "step" : null }, "2. Start from"),
    el("li", {}, "3. Choose contents"));
  if (setup.step === 1) {
    const volumes = (state.volumes || []).filter((v) => !v.network);
    const folderOf = (v) => (v.path.endsWith("/svalbard") ? v.path : v.path + "/svalbard");
    const taken = new Set((state.vaults || []).map((v) => v.root));
    // Suggest the roomiest volume that does not hold a vault already.
    const free = volumes.filter((v) => !taken.has(folderOf(v))).sort((a, b) => b.free_gb - a.free_gb);
    if (!setup.target && free.length) setup.target = folderOf(free[0]);
    const path = el("input", { class: "input", value: setup.target, oninput: (e) => {
      setup.target = e.target.value;
      main.querySelectorAll("input[name=vol]").forEach((r) => { r.checked = folderOf(volumes[r.dataset.i]) === setup.target; });
    } });
    main.replaceChildren(el("section", { class: "setup" }, steps,
      el("h1", { class: "page-title" }, "Where should the drive live?"),
      el("div", { class: "choices" }, volumes.map((v, i) => el("label", { class: "choice" },
        el("input", { type: "radio", name: "vol", "data-i": i, checked: folderOf(v) === setup.target,
          onchange: () => { setup.target = folderOf(v); path.value = setup.target; } }),
        el("span", {}, el("b", {}, v.name), el("span", { class: "sub" }, taken.has(folderOf(v)) ? v.path + " · already holds a vault" : v.path)),
        el("span", { class: "num" }, gb(v.free_gb) + " free of " + gb(v.total_gb))))),
      el("label", { class: "field" }, "Folder for the vault", path),
      el("fieldset", { class: "field" }, el("legend", {}, "Computers the drive should run on"),
        el("div", { class: "platforms" }, Object.entries(platformNames).map(([id, name]) => el("label", {},
          el("input", { type: "checkbox", checked: setup.platforms.includes(id),
            onchange: (e) => { setup.platforms = e.target.checked ? [...setup.platforms, id] : setup.platforms.filter((p) => p !== id); } }),
          name)))),
      el("div", { class: "row-actions" },
        el("button", { class: "ghost", onclick: () => { location.hash = "#welcome"; } }, "Cancel"),
        el("button", { class: "btn", onclick: () => {
          if (!setup.target.startsWith("/")) return banner("Choose a full folder path, starting with /.", "error");
          if (!setup.platforms.length) return banner("Choose at least one kind of computer.", "error");
          banner(""); setup.step = 2; render();
        } }, "Next"))));
    return;
  }
  const regions = app.catalog.Regions || [];
  const presets = (app.catalog.Presets || []).filter((p) => p.Region === setup.region);
  if (!presets.some((p) => p.Name === setup.preset)) setup.preset = (presets.find((p) => p.Name === "default-32") || presets[0] || {}).Name || "";
  main.replaceChildren(el("section", { class: "setup" }, steps,
    el("h1", { class: "page-title" }, "Start from a preset"),
    el("p", { class: "lede" }, "A preset fills the drive with a balanced set for its size. You can add and remove anything on the next screen."),
    regions.length > 1 ? el("label", { class: "field" }, "Region",
      el("select", { class: "input", onchange: (e) => { setup.region = e.target.value; render(); } },
        regions.map((r) => el("option", { value: r, selected: r === setup.region }, r[0].toUpperCase() + r.slice(1))))) : null,
    el("div", { class: "choices" }, presets.map((p) => el("label", { class: "choice" },
      el("input", { type: "radio", name: "preset", checked: p.Name === setup.preset, onchange: () => { setup.preset = p.Name; } }),
      el("span", {}, el("b", {}, p.Name), el("span", { class: "sub" }, p.Description)),
      el("span", { class: "num" }, gb(p.ContentGB) + " for a " + gb(p.TargetGB) + " drive")))),
    el("div", { class: "row-actions" },
      el("button", { class: "ghost", onclick: () => { setup.step = 1; render(); } }, "Back"),
      el("button", { class: "btn", onclick: async () => {
        const preset = presets.find((p) => p.Name === setup.preset);
        try {
          app.draft = await api("POST", "/api/vaults/new", { target: setup.target, preset: setup.preset, region: setup.region,
            platforms: setup.platforms, items: preset ? preset.Items : [] });
          app.vault = null; app.job = null; app.view.detail = "";
          setup.step = 1;
          location.hash = "#workbench";
        } catch (error) { fail(error); }
      } }, "Choose contents"))));
}

function renderReview(main) {
  const d = app.draft;
  if (!d) return (location.hash = "#welcome");
  setHeader(d);
  const plan = d.plan.Detail || {};
  const rows = (items, sign) => (items || []).map((it) => el("tr", {},
    el("td", {}, sign), el("td", {}, it.id), el("td", {}, it.description || ""), el("td", { class: "num" }, it.size_gb ? gb(it.size_gb) : "")));
  const free = d.plan.FreeGB || 0;
  const after = free - (plan.download_gb || 0) + (plan.remove_gb || 0);
  main.replaceChildren(el("section", { class: "review" },
    el("button", { class: "link", onclick: () => { location.hash = "#workbench"; } }, icon("back"), " Back to contents"),
    el("h1", { class: "page-title" }, d.new ? "Create this drive" : "Apply the changes"),
    el("div", { class: "totals" },
      el("span", {}, "Download ", el("b", {}, gb(plan.download_gb || 0))),
      el("span", {}, "Remove ", el("b", {}, gb(plan.remove_gb || 0))),
      plan.build_download_gb ? el("span", {}, "Build downloads ", el("b", {}, gb(plan.build_download_gb))) : null,
      el("span", {}, "Free afterwards ", el("b", {}, gb(after)))),
    after < 0 ? el("p", { class: "banner error" }, "This does not fit. Remove items or choose a bigger drive.") : null,
    plan.tools_required ? el("p", { class: "note" }, "Some items are built on this computer and need build tools (Docker or Python) while applying.") : null,
    (plan.download || []).length || (plan.remove || []).length
      ? el("table", { class: "plan-table" },
          el("thead", {}, el("tr", {}, el("th", {}, ""), el("th", {}, "Item"), el("th", {}, "What it is"), el("th", {}, "Size"))),
          el("tbody", {}, rows(plan.download, "+"), rows(plan.remove, "−")))
      : el("p", { class: "empty" }, "Nothing to download or remove. The drive already matches this selection."),
    (d.plan.Documents || []).length ? el("p", { class: "note" }, d.plan.Documents.length + " document collections are fetched or checked as well.") : null,
    el("div", { class: "row-actions" },
      d.new ? null : el("button", { class: "ghost", disabled: !d.unsaved, onclick: saveDraft }, "Save without downloading"),
      el("button", { class: "btn", disabled: after < 0, onclick: () => startJob(d.new ? "create" : "apply") },
        d.new ? "Create drive and download" : "Apply now"))));
}

export function setHeader(d, label) {
  $("#where").textContent = label || (d ? d.root + (d.preset ? " · from " + d.preset : "") : "");
  $("#actions").hidden = !d || d.new;
  $("#open-atlas").hidden = !(app.vault && app.vault.summary && d && !d.new);
}

// Header panels open in the rail of the workbench.
document.addEventListener("click", (event) => {
  const button = event.target.closest("[data-panel]");
  if (!button) return;
  app.view.detail = "panel:" + button.dataset.panel;
  if (location.hash !== "#workbench") location.hash = "#workbench";
  else render();
});
$("#open-atlas").addEventListener("click", async () => {
  try {
    await api("POST", "/api/vault/atlas", { root: app.draft.root });
    banner("The drive's atlas is opening in a new browser tab.");
  } catch (error) { fail(error); }
});
$("#jobs-badge").addEventListener("click", () => { location.hash = "#downloads"; });

export async function render() {
  const main = $("#main");
  if (app.draft) sessionStorage.setItem("svalbard-configurator-root", app.draft.root);
  if (!key) return sessionEnded();
  const screen = location.hash.slice(1) || "welcome";
  try {
    if (screen === "new") await renderNew(main);
    else if (screen === "workbench" && app.draft) { setHeader(app.draft); await ensureCatalog(app.draft.platforms); renderWorkbench(main); }
    else if (screen === "review" && app.draft) {
      // Review what the server holds now, not what this tab last saw.
      app.draft = await api("GET", "/api/draft?root=" + encodeURIComponent(app.draft.root));
      renderReview(main);
    }
    else if (screen === "downloads" && app.draft) { setHeader(app.draft); renderDownloads(main); }
    else await renderWelcome(main);
  } catch (error) {
    if (error.status !== 401) fail(error);
  }
}

// A reloaded tab reopens the vault it had open and reattaches to its job.
async function restore() {
  const root = sessionStorage.getItem("svalbard-configurator-root");
  if (!key || !root) return;
  try {
    app.draft = await api("GET", "/api/draft?root=" + encodeURIComponent(root));
    await Promise.all([ensureCatalog(app.draft.platforms), loadVault()]);
    watchJob(root, false);
  } catch {
    sessionStorage.removeItem("svalbard-configurator-root");
  }
}

window.addEventListener("hashchange", () => { banner(""); render(); });
restore().then(render);
