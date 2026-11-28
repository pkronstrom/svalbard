// Creating a vault: where it goes (or later), and which edition it starts
// from. Both only change the draft; nothing is written until Review.
import { app, el, icon, gb, bytes, api, fail, go, shell, change, presetOf, banner, action } from "/app.js";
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

export async function renderEdition() {
  stage("edition");
  const d = app.draft;
  const editions = (app.catalog.Presets || []).filter((p) => p.Region === "default" && !p.Custom).sort((a, b) => a.TargetGB - b.TargetGB);
  const current = presetOf(d.preset);
  const finnish = !!current && current.Region === "finland";
  const base = finnish ? editions.find((p) => p.Finnish === d.preset) : current;
  const freeGB = d.target.path ? d.target.free_bytes / 2 ** 30 : 0;
  const effective = (p, fi) => (fi && p.Finnish ? presetOf(p.Finnish) : p) || p;
  const pick = (p, fi) => change("/edition", { preset: effective(p, fi).Name });
  const fiBox = el("input", { type: "checkbox", checked: finnish, disabled: !base, onchange: (e) => base && pick(base, e.target.checked) });
  return shell({
    page: "edition", folio: ["Assembly / 02", "New vault"], title: "Choose an edition",
    subtitle: "Each edition is designed for a drive size; what it installs is estimated for your computers.",
    body: [
      el("ul", { class: "register choices editions" }, editions.map((p) => {
        const e = effective(p, finnish);
        const chosen = base && base.Name === p.Name;
        const fits = !freeGB || e.ContentGB <= freeGB;
        return el("li", { class: chosen ? "chosen" : "" },
          el("button", { class: "entry", type: "button", "aria-pressed": String(!!chosen), onclick: () => pick(p, finnish) },
            el("span", {}, el("span", { class: "title" }, p.Label || p.Name), el("span", { class: "desc" }, p.Description)),
            el("span", { class: "meta figures" }, el("span", {}, "Designed for " + gb(p.TargetGB)), el("span", {}, "Installs about " + gb(e.ContentGB)),
              fits ? null : el("span", { class: "warn" }, "Does not fit · " + gb(freeGB) + " free")),
            chosen ? el("span", { class: "chosen-mark" }, icon("check"), "Chosen") : el("span", { class: "meta" }, "Choose")));
      })),
      el("label", { class: "check finnish" }, fiBox, el("span", {}, "Add Finnish material", el("span", { class: "meta" }, " · Finnish encyclopedias, guides and maps on top of the edition"))),
      current ? el("p", { class: "note" }, "A " + (current.Label || current.Name) + " vault starts with " + current.Items.length + " recipes. You can review it as it is, or change its recipes first.") : null,
    ],
    actions: [
      action("#/d/" + d.id + "/recipes", "Customize contents", { disabled: !current }),
      action("#/d/" + d.id + "/review", current ? "Use " + (current.Label || current.Name) : "Choose an edition", { primary: true, disabled: !current }),
    ],
  });
}
