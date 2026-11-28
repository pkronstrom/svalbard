// The cover: the Assembly Room's welcome. Two ways in, recent vaults and
// detected storage, and the standard editions as a mountain range. Nothing
// here writes to a drive.
import { app, el, icon, gb, api, fail, go, banner, shell, loadCatalog, plural, presetOf, render, tilde } from "/app.js";
import { editionsPlate } from "/plate.js";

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

async function openVault(root) {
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
    fail(error);
  }
}

const when = (iso) => new Date(iso).toLocaleDateString(undefined, { month: "short", day: "numeric" });

function recentList() {
  const recents = app.state.recents || [];
  // A draft with neither an edition nor a target holds nothing to resume.
  const drafts = (app.state.drafts || []).filter((d) => d.preset || d.root);
  if (!recents.length && !drafts.length) return null;
  return el("section", { class: "cover-list", "aria-labelledby": "recent-head" },
    el("h2", { id: "recent-head", class: "label" }, "Recent vaults"),
    el("ul", { class: "register" },
      drafts.map((d) => el("li", { class: "with-aside" },
        el("a", { class: "entry", href: "#/" + (d.stage === "edition" ? "new/" + d.id + "/edition" : d.stage === "target" ? "new/" + d.id + "/target" : "d/" + d.id + "/recipes") },
          el("span", {}, el("span", { class: "title" }, (presetOf(d.preset)?.Label || "Unfinished") + " · draft"),
            el("span", { class: "sub" }, plural(d.items, "item") + (d.root ? " · " + tilde(d.root) : " · no target yet"))),
          el("span", { class: "meta" }, "Resume"), icon("arrow")),
        el("button", { class: "link aside", type: "button", onclick: async () => {
          await api("POST", "/api/drafts/" + d.id + "/discard", {}).catch(fail);
          render();
        } }, "Discard"))),
      recents.map((r) => el("li", {}, el("button", { class: "entry", type: "button", disabled: !r.available, onclick: () => openVault(r.root) },
        el("span", {}, el("span", { class: "title" }, r.label || tilde(r.root)), el("span", { class: "sub" }, tilde(r.root))),
        el("span", { class: "meta" }, r.available ? "Last opened " + when(r.opened) : "Not connected"), icon("arrow"))))));
}

function storageList() {
  const vols = app.state.volumes || [];
  if (!vols.length) return el("p", { class: "meta" }, "No drives detected. Plug in a USB drive, or choose a folder.");
  return el("section", { class: "cover-list", "aria-labelledby": "storage-head" },
    el("h2", { id: "storage-head", class: "label" }, "Detected storage"),
    el("ul", { class: "register" }, vols.map((v) => el("li", {},
      el("button", { class: "entry", type: "button", onclick: () => v.vault ? openVault(v.vault) : createDraft({ target: v.path }) },
        el("span", {}, el("span", { class: "title" }, v.name), el("span", { class: "sub" }, tilde(v.path))),
        el("span", { class: "meta" }, (v.vault ? "Holds a vault · " : "") + gb(v.free_gb) + " free" + (v.fs_type ? " · " + v.fs_type : "")),
        icon("arrow"))))));
}

export async function renderCover() {
  app.draft = null;
  const catalog = await loadCatalog([]).catch(() => null);
  const editions = ((catalog && catalog.Presets) || []).filter((p) => p.Region === "default" && !p.Custom).sort((a, b) => a.TargetGB - b.TargetGB);
  const nodes = [
    el("aside", { class: "spine", "aria-label": "Svalbard" },
      el("a", { class: "emblem", href: "#/", "aria-label": "Home: the Assembly Room" }, el("img", { src: "/atlas/survey.svg", alt: "" })),
      el("span", { class: "spine-title" }, "Svalbard · Provisioner")),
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
          recentList(),
          storageList()),
        el("figure", { class: "cover-plate" },
          el("figcaption", { class: "plate-title" }, "The standard editions"),
          editions.length ? editionsPlate(editions, (p) => createDraft({ preset: p.Name })) : null,
          el("p", { class: "plate-caption" }, el("span", {}, "Fig. 01 — From a pocket reference to an extensive archive of human capability."),
            el("a", { class: "link", href: "#", onclick: (e) => { e.preventDefault(); createDraft({ step: "edition" }); } }, "Compare the editions", icon("arrow"))))),
      el("footer", { class: "cover-foot" },
        el("span", { class: "italic" }, "A tool for building and preserving your offline archive."),
        el("span", { class: "meta" }, plural((app.state.vaults || []).length, "vault") + " connected"))),
  ];
  return { indexed: false, nodes };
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
          el("span", { class: "meta" }, v.error ? "Cannot read: " + v.error : plural(v.items, "item") + (v.updates ? " · " + plural(v.updates, "update") : "") + " · " + gb(v.free_gb) + " free"),
          icon("arrow")))))
        : el("p", { class: "muted" }, "No vault was found on a connected drive."),
      el("form", { class: "open-path", onsubmit: (e) => { e.preventDefault(); const p = path.value.trim(); if (!p.startsWith("/")) return banner("Enter the full path, starting with /.", "error"); openVault(p); } },
        el("label", { class: "field" }, el("span", {}, "Or open a vault folder"), path),
        el("button", { class: "ghost", type: "submit" }, "Open folder")),
    ],
    actions: [el("a", { class: "ghost", href: "#/" }, icon("back"), "Back")],
    status: "Opening writes nothing",
  });
}
