// The cover: the Assembly Room's welcome. Two ways in, recent vaults and
// detected storage, and the standard editions as a mountain range. Nothing
// here writes to a drive.
import { app, el, icon, gb, api, fail, go, banner, shell, loadCatalog, plural, presetOf, render, tilde, closeButton, closeRoom } from "/app.js";
import { editionsPlate } from "/plate.js";
import { pickFolder } from "/picker.js";

// createDraft starts a new vault's draft, optionally from an edition or on
// a target, and opens the screen that comes next.
export async function createDraft({ preset = "", target = "", step = "" } = {}) {
  try {
    let d = await api("POST", "/api/drafts/new", { preset });
    if (target) d = await api("POST", "/api/drafts/" + d.id + "/target", { rev: d.rev, target });
    app.draft = d;
    go("/new/" + d.id + "/" + (step || (preset || target ? "edition" : "target")));
  } catch (error) { fail(error); }
}

// openFolder opens the vault in a folder, or in its svalbard folder.
function openFolder(path) {
  return openVault(path, path.replace(/\/$/, "") + "/svalbard");
}

// openVault opens the vault at root. When there is no vault there and
// fallback is given, it tries fallback; any other refusal is shown as is.
async function openVault(root, fallback) {
  try {
    const d = await api("POST", "/api/drafts/open", { root });
    app.draft = d;
    app.vault = null;
    go("/d/" + d.id + "/overview");
  } catch (error) {
    if (error.status === 409 && error.body && error.body.draft) {
      // Changes were staged for another vault that was at this path.
      return banner(error.message + " Changes staged for the vault that was here are kept until you discard them.", "error",
        el("button", { class: "ghost", type: "button", onclick: async () => {
          await api("POST", "/api/drafts/" + error.body.draft + "/discard", {}).catch(fail);
          openVault(root);
        } }, "Discard them and open"));
    }
    if (fallback && error.status !== 401 && error.status !== 409) return openVault(fallback);
    fail(error);
  }
}

const when = (iso) => new Date(iso).toLocaleDateString(undefined, { month: "short", day: "numeric" });

// holds says what a vault holds: what it takes on its drive, or that
// nothing is downloaded yet.
const holds = (v) => v.installed ? plural(v.items || 0, "item") + " · takes " + gb(v.usedGB ?? v.used_gb ?? 0)
  : plural(v.items || 0, "item") + " chosen · nothing downloaded yet";

// capped shows the first few rows of a list and a control for the rest.
function capped(key, rows, few = 3) {
  if (rows.length <= few || app.ui.showAll === key) return rows;
  return [...rows.slice(0, few), el("li", { class: "more" }, el("button", { class: "link", type: "button",
    onclick: () => { app.ui.showAll = key; render(); } }, "Show all " + rows.length))];
}

// vaultRows lists vaults that exist on disk: detected on a drive, or opened
// before. Each says whether it is connected and what it holds.
function vaultRows() {
  const byRoot = new Map();
  for (const v of app.state.vaults || []) {
    byRoot.set(v.root, { root: v.root, name: v.name || v.volume, connected: !v.error, error: v.error, items: v.items, installed: v.installed, usedGB: v.used_gb, updates: v.updates, opened: "" });
  }
  for (const r of app.state.recents || []) {
    const known = byRoot.get(r.root);
    if (known) known.opened = r.opened;
    else byRoot.set(r.root, { root: r.root, name: r.name || r.label, connected: r.available, error: r.error, items: r.items, installed: r.installed, usedGB: r.used_gb, opened: r.opened });
  }
  // Connected vaults first, the latest opened and then the largest leading.
  const rows = [...byRoot.values()].sort((a, b) => (b.connected - a.connected)
    || (b.opened || "").localeCompare(a.opened || "") || (b.items || 0) - (a.items || 0));
  vaultRows.connected = rows.filter((v) => v.connected).length;
  return rows.map((v) => el("li", {}, el("button", { class: "entry", type: "button", disabled: !v.connected, onclick: () => openVault(v.root) },
    el("span", {}, el("span", { class: "title" }, v.name || tilde(v.root)), el("span", { class: "sub" }, tilde(v.root))),
    el("span", { class: "meta" }, v.connected
      ? holds(v) + (v.updates ? " · " + plural(v.updates, "update") : "")
      : v.error ? "Cannot read: " + v.error
      : "Not connected" + (v.opened ? " · " + when(v.opened) : "")),
    icon("arrow"))));
}

// planRows lists drafts of vaults not created yet: plans, with nothing on
// any disk until they are created.
function planRows() {
  // A draft with neither an edition nor a target holds nothing to resume.
  const drafts = (app.state.drafts || []).filter((d) => d.preset || d.root);
  return drafts.map((d) => el("li", { class: "with-aside" },
    el("a", { class: "entry", href: "#/" + (d.stage === "edition" ? "new/" + d.id + "/edition" : d.stage === "target" ? "new/" + d.id + "/target" : "d/" + d.id + "/recipes") },
      el("span", {}, el("span", { class: "title" }, presetOf(d.preset)?.Label || "Unnamed plan"),
        el("span", { class: "sub" }, plural(d.items, "recipe") + " · " + (d.root ? "for " + tilde(d.root) : "no target chosen"))),
      el("span", { class: "meta" }, "Nothing written yet"), icon("arrow")),
    el("button", { class: "link aside", type: "button", "aria-label": "Discard this plan", onclick: async () => {
      await api("POST", "/api/drafts/" + d.id + "/discard", {}).catch(fail);
      render();
    } }, "Discard")));
}

// emptyStorage lists connected drives without a vault, to start one on.
function emptyStorage() {
  const vols = (app.state.volumes || []).filter((v) => !v.vault);
  return vols.map((v) => el("li", {}, el("button", { class: "entry", type: "button", onclick: () => createDraft({ target: v.path }) },
    el("span", {}, el("span", { class: "title" }, v.name), el("span", { class: "sub" }, tilde(v.path))),
    el("span", { class: "meta" }, [v.fs_type, gb(v.free_gb) + " free"].filter(Boolean).join(" · ")),
    icon("arrow"))));
}

// section lists rows under a heading, showing at least few of them.
function section(id, title, note, rows, few = 3) {
  if (!rows.length) return null;
  return el("section", { class: "cover-list", "aria-labelledby": id },
    el("h2", { id, class: "label" }, title, note ? el("span", { class: "list-note" }, note) : null),
    el("ul", { class: "register" }, capped(id, rows, few)));
}

export async function renderCover() {
  app.draft = null;
  const catalog = await loadCatalog([]).catch(() => null);
  const editions = ((catalog && catalog.Presets) || []).filter((p) => p.Region === "default" && !p.Custom).sort((a, b) => a.TargetGB - b.TargetGB);
  const nodes = [
    el("aside", { class: "spine", "aria-label": "Svalbard" },
      el("a", { class: "emblem", href: "#/", "aria-label": "Home: the Assembly Room" }, el("img", { src: "/atlas/survey.svg", alt: "" })),
      el("span", { class: "spine-title" }, "Svalbard · Provisioner"), closeButton()),
    el("main", { class: "main cover", id: "main", tabindex: "-1" },
      el("div", { id: "banner", hidden: true }),
      el("header", { class: "cover-running" }, el("span", {}, "Archivum Svalbardense — Vol. II"), el("span", {}, "Tab. 00")),
      el("div", { class: "cover-head" },
        el("div", { class: "coordinates" }, el("span", {}, "78° 13′ N"), el("span", {}, "15° 38′ E"), el("small", {}, "Longyearbyen")),
        el("hgroup", {}, el("h1", { tabindex: "-1" }, "Svalbard"), el("p", {}, "The Assembly Room"),
          el("p", { class: "motto" }, "Build · Update · Extend")),
        el("img", { src: "/atlas/survey.svg", alt: "", class: "survey-mark", width: 140, height: 140 })),
      el("div", { class: "cover-body" },
        el("div", { class: "cover-actions" },
          el("section", { class: "cover-action" },
            el("span", { class: "label" }, "I. Assemble"),
            el("button", { class: "action", type: "button", onclick: () => createDraft() }, "Create a new vault", icon("arrow")),
            el("p", {}, "Choose an edition and compose your archive.")),
          el("section", { class: "cover-action" },
            el("span", { class: "label" }, "II. Maintain"),
            el("a", { class: "action", href: "#/open" }, "Open existing vault", icon("arrow")),
            el("p", {}, "Update, extend or repair a drive or archive folder.")),
          // Every connected vault is listed; only unconnected ones wait behind Show all.
          section("vaults-head", "Your vaults", "on disk", vaultRows(), Math.max(3, vaultRows.connected || 0)),
          section("plans-head", "Unfinished plans", "not written to any disk", planRows()),
          section("empty-head", "Empty storage", "start a vault here", emptyStorage())),
        el("figure", { class: "cover-plate" },
          el("figcaption", { class: "plate-title" }, "The standard editions"),
          editions.length ? editionsPlate(editions, (p) => createDraft({ preset: p.Name })) : null,
          el("p", { class: "plate-caption" }, el("span", {}, "Fig. 01 — From a pocket reference to an extensive archive of human capability."),
            el("a", { class: "link", href: "#", onclick: (e) => { e.preventDefault(); createDraft({ step: "edition" }); } }, "Compare the editions", icon("arrow"))))),
      el("footer", { class: "cover-foot" },
        el("span", { class: "italic" }, "A tool for building and preserving your offline archive."),
        el("span", { class: "meta" }, plural((app.state.vaults || []).length, "vault") + " connected · ", versionLine(), " · ",
          el("button", { class: "link", type: "button", onclick: () => closeRoom() }, "Close the Assembly Room")))),
  ];
  return { indexed: false, nodes };
}

// versionLine names this computer's Svalbard and, when GitHub has a newer
// release, links to it.
function versionLine() {
  const latest = app.state.latest || {};
  return el("span", {}, "Svalbard " + (app.state.version || "dev"),
    latest.newer ? [" · ", el("a", { class: "link", href: latest.url, target: "_blank", rel: "noopener" }, latest.version + " is out")]
      // A development build is no release to compare; it still names the newest.
      : latest.version && !/^\d/.test(app.state.version || "") ? [" · newest release ", el("a", { class: "link", href: latest.url, target: "_blank", rel: "noopener" }, latest.version)] : null);
}

// renderOpen lists vaults to open: on connected drives, recently opened, or
// a folder named by path.
export function renderOpen() {
  app.draft = null;
  const vaults = app.state.vaults || [];
  const path = el("input", { class: "input", name: "path", placeholder: "/Volumes/KINGSTON/svalbard", autocomplete: "off" });
  return shell({
    indexed: false, folio: ["Assembly / Open", "Maintain"], title: "Open existing vault",
    subtitle: "Choose a vault on a connected drive, or the folder that holds one.",
    body: [
      vaults.length ? el("ul", { class: "register" }, vaults.map((v) => el("li", {},
        el("button", { class: "entry", type: "button", disabled: !!v.error, onclick: () => openVault(v.root) },
          el("span", {}, el("span", { class: "title" }, v.name || v.volume || v.root), el("span", { class: "sub" }, v.root + (v.preset ? " · from " + v.preset : ""))),
          el("span", { class: "meta" }, v.error ? "Cannot read: " + v.error
            : holds(v) + " · " + gb(v.free_gb) + " free" + (v.updates ? " · " + plural(v.updates, "update") : "")),
          icon("arrow")))))
        : el("p", { class: "muted" }, "No vault was found on a connected drive."),
      el("form", { class: "open-path", onsubmit: (e) => { e.preventDefault(); const p = path.value.trim(); if (!p.startsWith("/")) return banner("Enter the full path, starting with /.", "error"); openVault(p); } },
        el("label", { class: "field" }, el("span", {}, "Or open a vault folder"), path),
        el("div", { class: "path-actions" },
          el("button", { class: "ghost", type: "button", onclick: async () => {
            const chosen = await pickFolder({ purpose: "open", start: path.value.trim() || "" });
            if (chosen) openFolder(chosen);
          } }, icon("folder"), "Browse…"),
          el("button", { class: "ghost", type: "submit" }, "Open"))),
    ],
    actions: [el("a", { class: "ghost", href: "#/" }, icon("back"), "Back")],
    status: "Opening writes nothing",
  });
}
