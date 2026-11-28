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
    el("p", { class: "meta" }, plural((p.Items || []).length, "recipe") + " · about " + gb(p.ContentGB) + " for your computers · tools they need are added automatically"),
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
  const finnish = !!current && current.Region === "finland";
  const base = finnish ? editions.find((p) => p.Finnish === d.preset) : current;
  const freeGB = d.target.path ? d.target.free_bytes / 2 ** 30 : 0;
  const effective = (p, fi) => (fi && p.Finnish ? presetOf(p.Finnish) : p) || p;
  const pick = (p, fi) => { app.ui.editionOpen = p.Name; return change("/edition", { preset: effective(p, fi).Name }); };
  const open = app.ui.editionOpen ?? (base && base.Name);
  const fiBox = el("input", { type: "checkbox", checked: finnish, disabled: !base, onchange: (e) => base && pick(base, e.target.checked) });
  return shell({
    page: "edition", folio: ["Assembly / 02", "New vault"], title: "Choose an edition",
    subtitle: "Each edition is a ready-made selection for a drive size, and only a starting point.",
    body: [
      el("p", { class: "lede" }, "Pick the one closest to your drive. In the next step you can add or remove any recipe, and you can change the vault's contents again at any time after it is made. Nothing is written until you review it."),
      el("label", { class: "check finnish" }, fiBox, el("span", {}, "Add Finnish material", el("span", { class: "meta" }, " · Finnish encyclopedias, guides and maps on top of the edition"))),
      el("ul", { class: "register choices editions" }, editions.map((p) => {
        const e = effective(p, finnish);
        const chosen = base && base.Name === p.Name;
        const fits = !freeGB || e.ContentGB <= freeGB;
        const expanded = open === p.Name;
        return el("li", { class: (chosen ? "chosen" : "") + (expanded ? " expanded" : "") },
          el("div", { class: "edition-row" },
            el("button", { class: "entry", type: "button", "aria-pressed": String(!!chosen), onclick: () => pick(p, finnish) },
              el("span", {}, el("span", { class: "title" }, p.Label || p.Name), el("span", { class: "desc" }, p.Description)),
              el("span", { class: "meta figures" }, el("span", {}, "Designed for " + gb(p.TargetGB)), el("span", {}, "Installs about " + gb(e.ContentGB)),
                fits ? null : el("span", { class: "warn" }, "Does not fit · " + gb(freeGB) + " free")),
              chosen ? el("span", { class: "chosen-mark" }, icon("check"), "Chosen") : el("span", { class: "meta" }, "Choose")),
            el("button", { class: "link contents-toggle", type: "button", "aria-expanded": String(expanded),
              onclick: () => { app.ui.editionOpen = expanded ? "" : p.Name; go(location.hash.slice(1)); } },
              icon("chevron"), expanded ? "Hide contents" : "What's in it")),
          expanded ? editionContents(e) : null);
      })),
    ],
    actions: [
      action("#/d/" + d.id + "/recipes", "Customize contents", { disabled: !current }),
      action("#/d/" + d.id + "/review", current ? "Use " + (current.Label || current.Name) + " as it is" : "Choose an edition", { primary: true, disabled: !current }),
    ],
  });
}
