// Creating a vault: where it goes (or later), and which edition it starts
// from. Both only change the draft; nothing is written until Review.
import { app, el, icon, gb, bytes, api, fail, go, shell, change, presetOf, banner, action, plural, collectionOf } from "/app.js";
import { pickFolder } from "/picker.js";

function stage(name) {
  if (app.draft.stage !== name) api("POST", "/api/drafts/" + app.draft.id + "/stage", { stage: name }).catch(() => {});
}

async function openExisting(root) {
  try {
    app.draft = await api("POST", "/api/drafts/open", { root });
    go("/d/" + app.draft.id + "/overview");
  } catch (error) { fail(error); }
}

async function setTarget(path) {
  try {
    app.draft = await api("POST", "/api/drafts/" + app.draft.id + "/target", { rev: app.draft.rev, target: path });
    banner("");
    go("/new/" + app.draft.id + "/target");
  } catch (error) {
    if (error.status === 409 && /already exists/.test(error.message)) {
      banner(error.message, "error", el("button", { class: "ghost", onclick: async () => {
        openExisting(path);
      } }, "Open it"));
    } else fail(error);
  }
}

const PLATFORMS = { "macos-arm64": "Mac, Apple silicon", "macos-x86_64": "Mac, Intel", "linux-x86_64": "Linux, x86-64", "linux-arm64": "Linux, ARM" };

// platformChoice lets a new vault carry programs for other computers too;
// this computer is ticked from the start.
function platformChoice(d, host) {
  const chosen = new Set(d.platforms || []);
  return el("fieldset", { class: "platform-choice" },
    el("legend", { class: "label section-label" }, "Computers it runs on"),
    el("p", { class: "meta" }, "Programs on the vault are downloaded for each computer ticked here."),
    el("div", { class: "platforms" }, Object.entries(PLATFORMS).map(([id, label]) => el("label", { class: "check" },
      el("input", { type: "checkbox", checked: chosen.has(id), disabled: chosen.size === 1 && chosen.has(id),
        onchange: (e) => { e.target.checked ? chosen.add(id) : chosen.delete(id); change("/items", { ids: [], on: true, platforms: [...chosen] }); } }),
      el("span", {}, label, id === host ? el("span", { class: "meta" }, " · this computer") : null)))));
}

export async function renderTarget() {
  stage("target");
  const d = app.draft;
  const state = await api("GET", "/api/state").catch(() => ({ volumes: [] }));
  const vols = state.volumes || [];
  const path = el("input", { class: "input", name: "path", placeholder: "/Volumes/KINGSTON/svalbard", autocomplete: "off", value: d.root && !vols.some((v) => v.path === d.root) ? d.root : "" });
  return shell({
    page: "target", folio: ["Assembly / 01", "New vault"], title: "Select a target",
    subtitle: "Where the vault will be written. Choosing one writes nothing; you can also decide later.",
    body: [
      el("h2", { class: "label section-label" }, "Detected storage"),
      vols.length ? el("ul", { class: "register choices" }, vols.map((v) => {
        const chosen = d.root === v.path;
        return el("li", { class: chosen ? "chosen" : "" },
          el("button", { class: "entry", type: "button", "aria-pressed": v.vault ? null : String(chosen),
            onclick: () => v.vault ? openExisting(v.vault) : setTarget(v.path) },
            el("span", {}, el("span", { class: "title" }, v.name), el("span", { class: "sub" }, v.path)),
            el("span", { class: "meta" }, v.vault ? "Holds a vault" : [v.fs_type, gb(v.free_gb) + " free"].filter(Boolean).join(" · ")),
            chosen ? el("span", { class: "chosen-mark" }, icon("check"), "Chosen") : el("span", { class: "meta" }, v.vault ? "Open it" : "Choose")));
      })) : el("p", { class: "muted" }, "No drives detected. Plug in a USB drive, or choose a folder below."),
      el("form", { class: "open-path", onsubmit: (e) => { e.preventDefault(); const p = path.value.trim(); if (!p.startsWith("/")) return banner("Enter the full path, starting with /.", "error"); setTarget(p); } },
        el("label", { class: "field" }, el("span", {}, "Or a folder on this computer"), path),
        el("div", { class: "path-actions" },
          el("button", { class: "ghost", type: "button", onclick: async () => {
            const chosen = await pickFolder({ purpose: "target", start: path.value.trim() || "" });
            if (chosen) setTarget(chosen);
          } }, icon("folder"), "Browse…"),
          el("button", { class: "ghost", type: "submit" }, "Use this path"))),
      platformChoice(d, state.host_platform),
      d.target.path ? el("p", { class: "note" }, "Chosen: " + d.target.path + " · " + d.target.volume + " · " + d.target.fs_type + " · " + bytes(d.target.free_bytes) + " free. The disk is checked again before anything is written.") : null,
    ],
    actions: [
      action("#/new/" + d.id + "/edition", "Decide later"),
      action("#/new/" + d.id + "/edition", "Continue", { primary: true, disabled: !d.root }),
    ],
  });
}

// editionContents lists what an edition brings, by collection: how many
// recipes, how large, and the first few by name.
function editionContents(p) {
  const groups = new Map();
  for (const id of p.Items || []) {
    const it = app.catalog.Items[id];
    if (!it) continue;
    const name = collectionOf(id);
    if (!groups.has(name)) groups.set(name, []);
    groups.get(name).push(it);
  }
  const rows = [...groups.entries()].map(([name, items]) => ({ name, items, size: items.reduce((s, it) => s + (it.SizeGB || 0), 0) }))
    .sort((a, b) => b.size - a.size);
  return el("div", { class: "edition-contents" },
    el("p", { class: "meta" }, "Tools required by recipes are added automatically."),
    el("dl", {}, rows.map((g) => {
      const names = g.items.sort((a, b) => (b.SizeGB || 0) - (a.SizeGB || 0)).map((it) => it.Label || it.ID);
      return [el("dt", {}, g.name, el("span", { class: "num" }, plural(g.items.length, "recipe") + " · " + gb(g.size))),
        el("dd", {}, names.slice(0, 6).join(", ") + (names.length > 6 ? " and " + (names.length - 6) + " more" : ""))];
    })));
}

export async function renderEdition() {
  stage("edition");
  const d = app.draft;
  const editions = (app.catalog.Presets || []).filter((p) => p.Region === "default" && !p.Custom).sort((a, b) => a.TargetGB - b.TargetGB);
  const current = presetOf(d.preset);
  // Regional material comes from the catalogue: a region's file describes
  // it, and an edition's Regional names its variant for each region.
  const regions = (app.catalog.RegionInfo || []).filter((r) => editions.some((p) => p.Regional && p.Regional[r.Name]));
  const region = current && current.Region !== "default" ? current.Region : "";
  const base = region ? editions.find((p) => p.Regional && p.Regional[region] === d.preset) : current;
  const freeGB = d.target.path ? d.target.free_bytes / 2 ** 30 : 0;
  const effective = (p, r) => (r && p.Regional && p.Regional[r] ? presetOf(p.Regional[r]) : null) || p;
  const pick = (p, r) => { app.ui.editionOpen = p.Name; return change("/edition", { preset: effective(p, r).Name }); };
  const open = app.ui.editionOpen ?? (base && base.Name);
  const regionChoice = !regions.length ? null : regions.length === 1
    ? el("label", { class: "check regional" },
      el("input", { type: "checkbox", checked: region === regions[0].Name, disabled: !base, onchange: (e) => base && pick(base, e.target.checked ? regions[0].Name : "") }),
      el("span", {}, "Add " + regions[0].Label, regions[0].Description ? el("span", { class: "meta" }, " · " + regions[0].Description) : null))
    : el("fieldset", { class: "regional", disabled: !base }, el("legend", { class: "label" }, "Regional material"),
      [{ Name: "", Label: "None", Description: "" }, ...regions].map((r) => el("label", { class: "check" },
        el("input", { type: "radio", name: "region", checked: region === r.Name, onchange: () => base && pick(base, r.Name) }),
        el("span", {}, r.Label, r.Description ? el("span", { class: "meta" }, " · " + r.Description) : null))));
  return shell({
    page: "edition", folio: ["Assembly / 02", "New vault"], title: "Choose an edition",
    subtitle: "Each edition is a ready-made selection for a drive size, and only a starting point.",
    body: [
      el("p", { class: "lede" }, "Pick the one closest to your drive. In the next step you can add or remove any recipe, and you can change the vault's contents again at any time after it is made. Nothing is written until you review it."),
      regionChoice,
      el("ul", { class: "register choices editions" }, editions.map((p) => {
        const e = effective(p, region);
        const noVariant = region && !(p.Regional && p.Regional[region]);
        const chosen = base && base.Name === p.Name;
        const fits = !freeGB || e.ContentGB <= freeGB;
        const expanded = open === p.Name;
        const toggle = () => { app.ui.editionOpen = expanded ? "" : p.Name; go(location.hash.slice(1)); };
        return el("li", { class: (chosen ? "chosen" : "") + (expanded ? " expanded" : "") },
          el("div", { class: "edition-row" },
            // The whole line opens the edition's contents; choosing is its own button.
            el("button", { class: "entry", type: "button", "aria-expanded": String(expanded), onclick: toggle },
              el("span", { class: "edition-name" }, icon("chevron"),
                el("span", {}, el("span", { class: "title" }, p.Label || p.Name), el("span", { class: "desc" }, p.Description))),
              el("span", { class: "meta figures" }, el("span", {}, "Designed for " + gb(p.TargetGB)), el("span", {}, "Installs about " + gb(e.ContentGB)),
                fits ? null : el("span", { class: "warn" }, "Does not fit · " + gb(freeGB) + " free"),
                noVariant ? el("span", { class: "warn" }, "No " + (regions.find((r) => r.Name === region) || {}).Label + " for this size") : null)),
            chosen ? el("span", { class: "chosen-mark" }, icon("check"), "Chosen")
              : el("button", { class: "ghost choose", type: "button", "aria-label": "Choose " + (p.Label || p.Name), onclick: () => pick(p, region) }, "Choose")),
          expanded ? editionContents(e) : null);
      })),
    ],
    actions: [
      action("#/d/" + d.id + "/recipes", "Customize contents", { disabled: !current }),
      action("#/d/" + d.id + "/review", current ? "Use " + (current.Label || current.Name) + " as it is" : "Choose an edition", { primary: true, disabled: !current }),
    ],
  });
}
