// The Assembly Room: the provisioner page over the local JSON API. The
// server holds every draft; this page routes between screens, renders the
// draft it is given and sends changes with the draft's revision.
import { renderCover, renderOpen } from "/cover.js";
import { renderTarget, renderEdition } from "/create.js";
import { renderOverview } from "/overview.js";
import { renderRecipes } from "/recipes.js";
import { renderUpdates, renderCustom, renderConfig } from "/manage.js";
import { renderReview, renderOps, renderDone } from "/finish.js";
import { renderSearch } from "/search.js";

const key = sessionStorage.getItem("svalbard-configurator-key");

export const app = {
  state: null,         // volumes, vaults, recents and resumable drafts
  catalog: null,       // CatalogView for catalogFor
  catalogFor: null,
  draft: null,         // DraftView being shown
  vault: null,         // summary, updates and index of an existing vault
  job: null,           // the shown vault's latest job, as streamed
  ui: { open: {}, filter: "", show: "all", expanded: "" },
};

// ── DOM helpers ──────────────────────────────────────────────────────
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
const fixed = (n, digits) => n.toFixed(digits).replace(/\.0$/, "");
export const gb = (n) => n >= 1024 ? fixed(n / 1024, n >= 10240 ? 0 : 1) + " TB" : n >= 10 ? n.toFixed(0) + " GB"
  : n >= 1 ? fixed(n, 1) + " GB" : n * 1024 >= 1 ? Math.round(n * 1024) + " MB" : n > 0 ? "<1 MB" : "0 GB";
export const bytes = (b) => gb(b / 2 ** 30);

// action is a link styled as a button, or a disabled button when it cannot
// be followed yet.
export const action = (href, label, { primary = false, disabled = false, arrow = primary } = {}) => disabled
  ? el("button", { class: primary ? "btn" : "ghost", type: "button", disabled: true }, label, arrow ? icon("arrow") : null)
  : el("a", { class: primary ? "btn" : "ghost", href }, label, arrow ? icon("arrow") : null);
// tilde shortens a path in the home folder for display.
export const tilde = (path) => (path || "").replace(/^\/Users\/[^/]+|^\/home\/[^/]+/, "~");
export const plural = (n, one, many = one + "s") => n + " " + (n === 1 ? one : many);

// ── API ──────────────────────────────────────────────────────────────
export class ApiError extends Error {
  constructor(status, body) {
    super(body.error || "Request failed (" + status + ")");
    this.status = status;
    this.body = body;
  }
}

export async function api(method, path, body) {
  let response;
  try {
    response = await fetch(path, {
      method,
      headers: { "X-Svalbard-Key": key, ...(body ? { "Content-Type": "application/json" } : {}) },
      body: body ? JSON.stringify(body) : undefined,
    });
  } catch (error) {
    // No answer at all: the server stopped, and a new one listens on
    // another port, so this tab cannot come back.
    sessionEnded();
    throw error;
  }
  const text = await response.text();
  let data = {};
  try { data = text ? JSON.parse(text) : {}; } catch { data = { error: text.trim() }; }
  if (response.status === 401) { sessionEnded(); throw new ApiError(401, data); }
  if (!response.ok) throw new ApiError(response.status, data);
  return data;
}

let bannerState = { message: "", kind: "", actions: [] };
export function banner(message, kind = "", ...actions) {
  bannerState = { message, kind, actions };
  const node = $("#banner");
  if (node) paintBanner(node);
}
function paintBanner(node) {
  node.className = "banner " + bannerState.kind;
  node.setAttribute("role", bannerState.kind === "error" ? "alert" : "status");
  node.replaceChildren(el("span", {}, bannerState.message), ...bannerState.actions);
  node.hidden = !bannerState.message;
}
export function fail(error) {
  if (error.status === 409 && error.body && error.body.outside) return offerRebase(error.body.outside);
  if (error.status === 409 && app.draft && app.draft.new && /removed or replaced/.test(error.message)) {
    return banner("The target's drive is not where it was when you chose it. Nothing was written.", "error",
      el("a", { class: "ghost", href: "#/new/" + app.draft.id + "/target" }, "Choose the target again"));
  }
  banner(error.message, "error");
}

function sessionEnded() {
  $("#app").className = "ended";
  $("#app").replaceChildren(el("main", { class: "main", id: "main" }, el("div", { class: "page" },
    el("div", { class: "page-head" }, el("h1", {}, app.closed ? "The Assembly Room is closed" : "This session has ended"),
      el("p", {}, (app.closed ? "You can close this tab. " : "") + "Run svalbard launch in a terminal to open the Assembly Room again.")))));
}

// closeRoom stops the Assembly Room. Running work stops with it, so the page
// says so first and closes only when asked again.
export async function closeRoom(force = false) {
  try {
    await api("POST", "/api/quit", { force });
  } catch (error) {
    if (error.status === 409 && error.body && error.body.running) {
      return banner(error.message + " Closing stops it. What has finished is kept, and a download carries on from where it stopped next time.", "error",
        el("button", { class: "ghost", type: "button", onclick: () => closeRoom(true) }, "Close anyway"));
    }
    return fail(error);
  }
  app.closed = true;
  sessionEnded();
}

// ── Drafts ───────────────────────────────────────────────────────────
export async function loadDraft(id) {
  app.draft = await api("GET", "/api/drafts/" + id);
  await loadCatalog(app.draft.platforms);
  if (!app.draft.new && app.draft.root) {
    if (!app.vault || app.vault.root !== app.draft.root) app.vault = { root: app.draft.root, ...(await api("GET", "/api/vault?root=" + encodeURIComponent(app.draft.root)).catch(() => ({}))) };
    watchJob(app.draft.root);
  } else app.vault = null;
  return app.draft;
}

export async function loadCatalog(platforms) {
  const want = (platforms || []).join(",");
  if (app.catalog && app.catalogFor === want) return app.catalog;
  app.catalog = await api("GET", "/api/catalog?platforms=" + encodeURIComponent(want));
  app.catalogFor = want;
  return app.catalog;
}

export async function refreshVault() {
  if (!app.draft || app.draft.new) return;
  app.vault = { root: app.draft.root, ...(await api("GET", "/api/vault?root=" + encodeURIComponent(app.draft.root)).catch(() => ({}))) };
}

// change sends a change to the shown draft and re-renders. Changes go one
// at a time, each with the revision the last one returned, so quick clicks
// are not mistaken for another tab. It resolves to the draft as it was just
// before the change, or null when the change was not saved.
let changing = Promise.resolve();
export function change(path, body) {
  const id = app.draft.id;
  const run = changing.then(async () => {
    if (!app.draft || app.draft.id !== id) return null;
    const before = app.draft;
    try {
      app.draft = await api("POST", "/api/drafts/" + id + path, { rev: app.draft.rev, ...body });
      await render();
      return before;
    } catch (error) {
      if (error.status === 409 && /another tab/.test(error.message)) {
        await loadDraft(id);
        banner(error.message);
        render();
      } else fail(error);
      return null;
    }
  });
  changing = run.catch(() => null);
  return changing;
}

function offerRebase(outside) {
  banner("The vault's selection changed elsewhere (" + outside.join(", ") + "). Nothing was written.", "error",
    el("button", { class: "ghost", onclick: async () => {
      try {
        app.draft = await api("POST", "/api/drafts/" + app.draft.id + "/rebase", { rev: app.draft.rev });
        banner("Both sets of changes are now staged. Review them again.");
        go("/d/" + app.draft.id + "/review");
      } catch (error) { fail(error); }
    } }, "Keep both"));
}

// KINDS groups recipe types into what a person would call them, each with
// its icon.
const KINDS = {
  zim: ["website", "Offline website or encyclopedia"], pdf: ["book", "Book or document"],
  binary: ["program", "Program"], toolchain: ["program", "Program"], "web-launcher": ["program", "Program"],
  app: ["app", "App"],
  gguf: ["model", "AI model"], "gguf-embed": ["model", "AI model"], "gguf-mmproj": ["model", "AI model"], "gguf-mtp": ["model", "AI model"],
  pmtiles: ["map", "Map"], gpkg: ["map", "Map"],
  "python-package": ["code", "Code library"], "python-venv": ["code", "Code library"], "js-lib": ["code", "Code library"],
  dataset: ["data", "Dataset"], sqlite: ["data", "Dataset"],
  skills: ["skills", "AI skills"],
};

// kindOf names an item's kind: its icon and words.
export function kindOf(id, type) {
  if (String(id).startsWith("local:")) return ["file", "Your file"];
  return KINDS[type] || ["other", type || "Other"];
}

// kindIcon is an item's kind as an icon, labelled for screen readers and
// with the kind as its tooltip.
export function kindIcon(id, type) {
  const [name, words] = kindOf(id, type);
  const wrap = el("span", { class: "kind-icon", title: words, role: "img", "aria-label": words });
  const svg = document.createElementNS("http://www.w3.org/2000/svg", "svg");
  svg.setAttribute("class", "i");
  svg.setAttribute("aria-hidden", "true");
  const use = document.createElementNS("http://www.w3.org/2000/svg", "use");
  use.setAttribute("href", "#k-" + name);
  svg.append(use);
  wrap.append(svg);
  return wrap;
}

// The atlas's engraving for each kind, shown when a recipe has no preview.
const ENGRAVINGS = { website: "books", book: "books", model: "brain", skills: "brain", program: "cog", app: "cog", code: "cog", map: "compass", data: "crystals" };

// previewImage shows the kind's engraving at once and swaps in the recipe's
// own preview when the server has one. The preview needs the session key,
// which an img's src cannot send, so it arrives as a blob.
export function previewImage(id, type) {
  const [kind, words] = kindOf(id, type);
  const img = el("img", { class: "preview", alt: words, src: "/atlas/engraving-" + (ENGRAVINGS[kind] || "telescope") + ".webp" });
  if (!String(id).startsWith("local:")) {
    fetch("/api/items/" + encodeURIComponent(id) + "/preview", { headers: { "X-Svalbard-Key": key } })
      .then((response) => response.ok ? response.blob() : null)
      .then((blob) => { if (blob) { img.src = URL.createObjectURL(blob); img.alt = "Preview of " + id; img.classList.add("own"); } })
      .catch(() => {});
  }
  return img;
}

// collectionOf names the catalogue collection an item is shown under.
export function collectionOf(id) {
  for (const g of (app.catalog && app.catalog.Groups) || []) if ((g.Packs || []).some((p) => (p.Items || []).includes(id))) return g.Name;
  return id.startsWith("local:") ? "Your files" : "Other";
}

export function presetOf(name) {
  return ((app.catalog && app.catalog.Presets) || []).find((p) => p.Name === name);
}

// editionLine names a draft's edition: "Scholar edition · 128 GB".
export function editionLine(d) {
  const p = presetOf(d.preset);
  if (!p) return d.preset ? d.preset : d.new ? "No edition chosen yet" : "Custom selection";
  const region = ((app.catalog && app.catalog.RegionInfo) || []).find((r) => r.Name === p.Region);
  return (p.Label || p.Name) + " edition · " + gb(p.TargetGB) + (region ? " · with " + region.Label : "");
}

// ── Jobs ─────────────────────────────────────────────────────────────
let stream = null;

// startJob starts a job on the shown vault and opens Operations. It
// returns the error when the server refuses, for callers that show it in
// place; without onError the error goes to the banner.
export async function startJob(kind, extra = {}, onError = fail) {
  const d = app.draft; // the vault the job is for, even if the page moves on
  const body = { kind, ...extra };
  if (kind === "sync") Object.assign(body, { draft: d.id, rev: d.rev });
  else body.root = d.root;
  try {
    const view = await api("POST", "/api/jobs", body);
    banner("");
    // The plan as reviewed is the list Operations shows, item by item.
    const detail = (d.plan && d.plan.Detail) || {};
    const planned = kind === "sync" ? [...(detail.download || []), ...d.updates.map((id) => ({ id, size_gb: ((d.available || []).find((u) => u.id === id) || {}).size_gb || 0, replace: true }))] : [];
    app.job = { root: view.root, kind, request: body, planned, removing: kind === "sync" ? detail.remove || [] : [], items: new Map(), log: [], state: "running", error: "", since: 0 };
    watchJob(view.root, true);
    if (app.draft === d) go("/d/" + d.id + "/ops");
    return null;
  } catch (error) { onError(error); return error; }
}

export function watchJob(root, fresh) {
  if (!app.job || app.job.root !== root) app.job = { root, kind: "", request: null, items: new Map(), log: [], state: "", error: "", since: 0 };
  if (stream && stream.root === root && !fresh) return;
  if (stream) stream.controller.abort();
  const mine = { root, controller: new AbortController() };
  stream = mine;
  follow(mine).finally(() => { if (stream === mine) stream = null; });
}

async function follow(mine) {
  const job = app.job;
  // A job seen running finishes here; one that had already finished when
  // the page connected was reported then, so it is not reported again.
  let sawRunning = job.state === "running";
  try {
    const response = await fetch("/api/events?root=" + encodeURIComponent(mine.root) + "&since=" + job.since, {
      headers: { "X-Svalbard-Key": key }, signal: mine.controller.signal });
    if (response.status === 401) return sessionEnded();
    if (!response.ok) throw new Error("events: " + response.status);
    const reader = response.body.getReader();
    const decoder = new TextDecoder();
    let buffer = "";
    for (;;) {
      const { value, done } = await reader.read();
      if (done || stream !== mine) break;
      buffer += decoder.decode(value, { stream: true });
      const frames = buffer.split("\n\n");
      buffer = frames.pop();
      for (const frame of frames) {
        const data = frame.split("\n").find((line) => line.startsWith("data: "));
        if (data) applyEvent(job, JSON.parse(data.slice(6)));
        sawRunning = sawRunning || job.state === "running";
      }
      paintJob();
    }
  } catch (error) {
    if (error.name !== "AbortError") banner("Lost contact with the Assembly Room. Is svalbard launch still running?", "error");
    return;
  }
  if (job.state && job.state !== "running") {
    if (sawRunning) await jobFinished(job);
    else paintJob();
  }
}

function applyEvent(job, ev) {
  job.since = Math.max(job.since, ev.seq || 0);
  if (ev.items_total) { job.itemsDone = ev.items_done || 0; job.itemsTotal = ev.items_total; }
  if (ev.kind === "progress" && ev.id) {
    const it = job.items.get(ev.id) || { id: ev.id };
    Object.assign(it, { status: ev.status || it.status, step: ev.step || "", error: ev.error || "", downloaded: ev.downloaded || it.downloaded, total: ev.total || it.total });
    job.items.set(ev.id, it);
  } else if (ev.kind === "log" || ev.kind === "index") {
    job.phase = ev.kind === "index" ? "Index" : job.phase;
    job.log.push(ev.kind === "index" ? [ev.id, ev.status, ev.message].filter(Boolean).join(" · ") : ev.message);
    if (job.log.length > 400) job.log.shift();
  } else if (ev.kind === "job") {
    job.state = ev.state;
    job.error = ev.error || "";
  }
}

async function jobFinished(job) {
  const meta = await api("GET", "/api/jobs?root=" + encodeURIComponent(job.root)).catch(() => null);
  if (meta) { job.kind = meta.kind; job.request = meta.request ? meta.request : job.request; }
  if (job.error && /removed or replaced/.test(job.error)) {
    // The staged changes stay with the draft for when the drive is back.
    banner("The drive was removed or replaced, so the work stopped. Your staged changes are kept.", "error");
    return render();
  }
  // A created vault's draft now goes by the vault's id. The page may have
  // moved to another vault meanwhile; that one stays shown.
  if (!app.draft || app.draft.root !== job.root) return paintJob();
  const onOps = route().page === "ops";
  const opened = await api("POST", "/api/drafts/open", { root: job.root }).catch(() => null);
  if (!app.draft || app.draft.root !== job.root) return paintJob();
  if (opened) { app.draft = opened; await refreshVault(); }
  if (job.state === "done" && onOps && route().page === "ops") return go("/d/" + app.draft.id + "/done");
  render();
}

// paintJob shows streamed progress, repainting Operations at most four
// times a second so a long list stays smooth.
let paintTimer = 0;
export function paintJob() {
  const count = $(".spine .jobs .count");
  if (count) { count.hidden = !(app.job && app.job.state === "running"); count.textContent = "1"; }
  if (route().page !== "ops" || paintTimer) return;
  paintTimer = setTimeout(() => { paintTimer = 0; if (route().page === "ops") render(); }, 250);
}

// ── Routing ──────────────────────────────────────────────────────────
export function route() {
  const parts = location.hash.replace(/^#\/?/, "").split("/").filter(Boolean);
  if (parts[0] === "new") return { kind: "new", id: parts[1], page: parts[2] || "target" };
  if (parts[0] === "d") return { kind: "draft", id: parts[1], page: parts[2] || "overview" };
  if (parts[0] === "open") return { kind: "open" };
  return { kind: "cover" };
}

export function go(path) {
  if (location.hash === "#" + path) render();
  else location.hash = path;
}

const pages = {
  overview: renderOverview, recipes: renderRecipes, custom: renderCustom, updates: renderUpdates,
  config: renderConfig, search: renderSearch, review: renderReview, ops: renderOps, done: renderDone,
  target: renderTarget, edition: renderEdition,
};

let rendering = 0;
export async function render() {
  const mine = ++rendering;
  const r = route();
  try {
    if (r.kind === "cover" || r.kind === "open") {
      app.state = await api("GET", "/api/state");
      if (mine !== rendering) return;
      const view = r.kind === "cover" ? await renderCover() : renderOpen();
      if (mine !== rendering) return; // a newer navigation won meanwhile
      return mount(view);
    }
    if (!app.draft || app.draft.id !== r.id) await loadDraft(r.id);
    else {
      // A screen that set the draft itself still needs its catalog and vault.
      await loadCatalog(app.draft.platforms);
      if (!app.draft.new && (!app.vault || app.vault.root !== app.draft.root)) { await refreshVault(); watchJob(app.draft.root); }
    }
    if (mine !== rendering) return;
    const screen = pages[r.page] || renderOverview;
    const view = await screen();
    if (mine !== rendering) return;
    mount(view);
  } catch (error) {
    if (error.status === 404) { banner("That draft is gone. Open the vault again.", "error"); return go("/"); }
    if (error.status !== 401) { mount(shell({ title: "Something went wrong", body: [el("p", {}, error.message)] })); }
  }
}

let shownRoute = "";
// notice is a message for the next screen, shown after the navigation that
// leads there, which clears the old screen's banner.
export function notice(message) { app.notice = message; }

function mount(view) {
  if (app.notice) { banner(app.notice); app.notice = ""; }
  const root = $("#app");
  const was = focusKey(document.activeElement);
  root.className = view.indexed ? "indexed" : "";
  root.replaceChildren(...view.nodes);
  paintBanner($("#banner"));
  const again = was && [...root.querySelectorAll("button, a, input, select, summary")].find((n) => focusKey(n) === was);
  if (again) again.focus({ preventScroll: true });
  else if (location.hash !== shownRoute) { const h1 = $("#main h1"); if (h1) h1.focus({ preventScroll: true }); }
  shownRoute = location.hash;
}

// focusKey names a control so the same control can be found again after a
// render: by its item id, or by its kind and text.
function focusKey(node) {
  if (!node || node === document.body || !node.matches || !node.matches("button, a, input, select, summary")) return "";
  return node.dataset.id ? "id:" + node.dataset.id : node.tagName + ":" + (node.getAttribute("aria-label") || node.textContent.trim());
}

// ── Shell ────────────────────────────────────────────────────────────
function spine(indexed) {
  const running = app.job && app.job.state === "running";
  return el("aside", { class: "spine", "aria-label": "Svalbard" },
    el("a", { class: "emblem", href: "#/", title: "The Assembly Room", "aria-label": "Home: the Assembly Room" },
      el("img", { src: "/atlas/survey.svg", alt: "" })),
    indexed ? el("button", { class: "menu", type: "button", "aria-label": "Show the vault's pages", onclick: () => $("#app").classList.toggle("drawer") }, icon("menu")) : null,
    app.job && app.job.root && app.draft ? el("a", { class: "jobs", href: "#/d/" + app.draft.id + "/ops", title: running ? "Work in progress" : "Latest work", "aria-label": "Operations" },
      icon("jobs"), el("span", { class: "count", hidden: !running }, "1")) : null,
    el("span", { class: "spine-title" }, "Svalbard · Provisioner"),
    closeButton());
}

export function closeButton() {
  return el("button", { class: "close-room", type: "button", title: "Close the Assembly Room", "aria-label": "Close the Assembly Room", onclick: () => closeRoom() }, icon("power"));
}

// draftIndex is the index column for the shown draft: its identity, its
// pages and, at the foot, where it goes and what is staged.
function draftIndex(page) {
  const d = app.draft;
  const sum = app.vault && app.vault.summary;
  const links = d.new
    ? [["target", "Target"], ["edition", "Edition"], ["recipes", "Recipes"], ["review", "Review"]]
    : [["overview", "Overview"], ["recipes", "Recipes"], ["custom", "Custom content"], ["updates", "Updates"], ["search", "Search"], ["config", "Configuration"]];
  const base = d.new ? "#/new/" + d.id + "/" : "#/d/" + d.id + "/";
  const order = links.map(([p]) => p);
  const done = (p) => d.new && (p === "target" ? !!d.root : p === "edition" ? !!d.preset : false);
  return el("aside", { class: "index", "aria-label": "This vault" },
    el("a", { class: "brand", href: "#/" }, el("strong", {}, "Svalbard"), el("small", {}, "Provisioner · Vol. II")),
    el("div", { class: "vault-id" },
      el("span", { class: "label" }, d.new ? "New vault" : "Current vault"),
      el("h2", {}, d.new ? (presetOf(d.preset)?.Label || "New archive") : (sum?.Label || sum?.Name || d.label || "Vault")),
      el("span", { class: "meta" }, editionLine(d))),
    el("nav", { "aria-label": "Vault pages" }, el("ol", {}, links.map(([p, label], i) => el("li", { class: done(p) ? "done" : "" },
      el("a", { href: (d.new && (p === "recipes" || p === "review") ? "#/d/" + d.id + "/" : base) + p, "aria-current": p === page ? "page" : null,
        onclick: () => $("#app").classList.remove("drawer") },
        d.new ? el("span", { class: "step" }, done(p) ? icon("check") : String(i + 1).padStart(2, "0")) : null, label,
        p === "updates" && d.available.length ? el("span", { class: "badge" }, String(d.available.length)) : null,
        p === "recipes" && d.changes && !d.new ? el("span", { class: "badge" }, d.changes + " staged") : null))))),
    el("div", { class: "index-foot" },
      el("dl", {}, el("dt", { class: "label" }, "Target"),
        el("dd", {}, tilde(d.root) || "Not chosen yet"),
        d.new && d.target.path ? el("dd", {}, (d.target.volume || "") + " · " + d.target.fs_type + " · " + bytes(d.target.free_bytes) + " free") : null,
        !d.new && sum ? el("dd", {}, gb(sum.UsedGB) + " installed · " + gb(sum.FreeGB) + " free") : null),
      el("dl", {}, el("dt", { class: "label" }, "Draft"),
        el("dd", {}, d.new ? plural(d.items.length, "recipe") + " chosen · about " + gb(draftSize(d).size)
          : d.changes ? plural(d.changes, "change") + " staged" : "No changes staged")),
      el("a", { class: "link", href: "#/" }, icon("back"), "All vaults")));
}

// shell lays out a draft screen: spine, index, folio, heading, body and
// footer bar. Without a draft it is the spine and main panel alone.
export function shell({ page = "", folio = [], title, subtitle, body = [], status, actions = [], indexed = !!app.draft }) {
  const d = app.draft;
  const nodes = [spine(indexed)];
  if (indexed && d) nodes.push(draftIndex(page), el("div", { class: "scrim", onclick: () => $("#app").classList.remove("drawer") }));
  nodes.push(el("main", { class: "main", id: "main", tabindex: "-1" },
    el("div", { id: "banner", hidden: true }),
    el("div", { class: "page" },
      el("div", { class: "folio" }, el("span", { class: "label" }, folio[0] || "Assembly"), el("span", { class: "label" }, folio[1] || "")),
      el("header", { class: "page-head" }, el("h1", { tabindex: "-1" }, title), subtitle ? el("p", {}, subtitle) : null),
      body),
    status || actions.length ? el("div", { class: "footer-bar" },
      el("span", { class: "status", role: "status" }, status ?? draftStatus()),
      el("div", { class: "actions" }, actions)) : null));
  return { indexed: indexed && !!d, nodes };
}

// draftSize estimates what the draft takes and whether it fits: for a new
// vault its download, for an existing one the vault after the staged
// changes. free is unknown (null) until there is a target.
export function draftSize(d) {
  const detail = (d.plan && d.plan.Detail) || {};
  const download = detail.download_gb || 0, removed = detail.remove_gb || 0;
  const used = d.new ? 0 : ((app.vault && app.vault.summary && app.vault.summary.UsedGB) || 0);
  const size = used + download - removed;
  const free = d.root ? (d.plan.FreeGB || 0) - download + removed : null;
  return { size, free, over: free !== null && free < 0 };
}

export function draftStatus() {
  const d = app.draft;
  if (!d) return "";
  const { size, free, over } = draftSize(d);
  const fit = over ? el("span", { class: "warn" }, " · " + gb(-free) + " more than the drive has free")
    : free !== null ? " · " + gb(free) + " free afterwards" : "";
  if (d.new) return [plural(d.items.length, "recipe") + " · about " + gb(size), fit, " · nothing written yet"];
  if (!d.changes) return ["Draft · no changes staged · " + gb(size) + " on the drive"];
  return [plural(d.changes, "change") + " staged · about " + gb(size) + " after changes", fit, " · nothing written yet"];
}

// The skip link focuses the main panel without leaving the screen: the
// hash holds the route.
$(".skip").addEventListener("click", (e) => { e.preventDefault(); const main = $("#main"); if (main) main.focus(); });
window.addEventListener("hashchange", () => { $("#app").classList.remove("drawer"); banner(""); render(); });
document.addEventListener("keydown", (e) => { if (e.key === "Escape") $("#app").classList.remove("drawer"); });
render();
