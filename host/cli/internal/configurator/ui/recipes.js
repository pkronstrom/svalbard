// The recipes register: every recipe the vault can hold, grouped by
// collection and pack, with what Synchronize will do to each written beside
// it. Ticking only changes the draft.
import { app, $, el, icon, gb, api, banner, shell, change, plural, action, draftStatus, presetOf, go, kindIcon, kindOf, previewImage } from "/app.js";

const STATE_WORDS = {
  installed: "Installed", add: "Add", auto: "Added for others", remove: "Remove",
  update: "Update", "update-available": "Update available",
  "other-platform": "Not for these computers",
};
const ON_DRIVE = new Set(["installed", "remove", "update", "update-available"]);
const CHANGED = new Set(["add", "auto", "remove", "update"]);

const FILTERS = [["all", "All"], ["installed", "On the drive"], ["available", "Available"], ["modified", "Changes"]];

const nameOf = (it) => it.Label || it.ID;

function matches(it, st) {
  const q = app.ui.filter.trim().toLowerCase();
  if (q && ![it.ID, it.Label, it.Description, it.Type, ...(it.Tags || [])].some((s) => (s || "").toLowerCase().includes(q))) return false;
  const state = st && st.state;
  switch (app.ui.show) {
    case "installed": return ON_DRIVE.has(state);
    case "available": return !state;
    case "modified": return CHANGED.has(state);
  }
  return true;
}

const labelOf = (id) => (app.catalog.Items[id] || {}).Label || id;
const names = (ids) => ids.length > 3 ? ids.slice(0, 3).map(labelOf).join(", ") + " and " + (ids.length - 3) + " more" : ids.map(labelOf).join(", ");

// toggle changes the selection, then says what changed besides what was
// ticked: tools that stay because something needs them, and tools added or
// dropped with it.
async function toggle(ids, on, focusID) {
  const previous = await change("/items", { ids, on });
  if (!previous) return; // the failure is on the banner
  const before = new Set(previous.items);
  const after = new Set(app.draft.items);
  const notes = [];
  if (!on) {
    for (const id of ids.filter((id) => after.has(id))) {
      const needed = (app.draft.states[id] || {}).needed_by || [];
      notes.push(labelOf(id) + " stays: " + (needed.length ? names(needed) + (needed.length === 1 ? " needs" : " need") + " it" : "something still selected needs it") + ".");
    }
    const dropped = [...before].filter((id) => !after.has(id) && !ids.includes(id));
    if (dropped.length) notes.push("Also removed: " + names(dropped) + ", as nothing else needs " + (dropped.length === 1 ? "it" : "them") + ".");
  } else {
    const added = [...after].filter((id) => !before.has(id) && !ids.includes(id));
    if (added.length) notes.push("Also added: " + names(added) + ", which the selection needs.");
  }
  banner(notes.join(" "));
  const box = focusID && $(`#main input[data-id="${CSS.escape(focusID)}"]`);
  if (box) box.focus();
}

function row(it, d) {
  const st = d.states[it.ID];
  const selected = d.items.includes(it.ID);
  const auto = selected && !d.explicit.includes(it.ID);
  const open = app.ui.expanded === it.ID;
  const word = st ? STATE_WORDS[st.state] : "";
  const box = el("input", { type: "checkbox", "data-id": it.ID, checked: selected,
    "aria-label": (selected ? "Remove " : "Add ") + nameOf(it),
    onchange: (e) => {
      if (auto && !e.target.checked) {
        e.target.checked = true;
        return banner(nameOf(it) + " stays: " + (st.needed_by || []).join(", ") + " need" + ((st.needed_by || []).length === 1 ? "s" : "") + " it.");
      }
      toggle([it.ID], e.target.checked, it.ID);
    } });
  return el("li", { class: "recipe" + (selected ? " selected" : "") + (st && CHANGED.has(st.state) ? " changed" : "") },
    el("div", { class: "recipe-row" },
      box,
      el("button", { class: "recipe-name", type: "button", "aria-expanded": String(open),
        onclick: () => { app.ui.expanded = open ? "" : it.ID; go(location.hash.slice(1)); } },
        kindIcon(it.ID, it.Type),
        el("span", { class: "title" }, nameOf(it)),
        el("span", { class: "desc" }, it.Description)),
      el("span", { class: "state " + (st ? st.state : "none") }, word,
        st && st.state === "auto" && st.needed_by ? el("span", { class: "why" }, "for " + st.needed_by.slice(0, 2).join(", ") + (st.needed_by.length > 2 ? " and others" : "")) : null),
      el("span", { class: "num size" }, gb(it.SizeGB || 0))),
    open ? details(it, st) : null);
}

function details(it, st) {
  const presets = (it.InPresets || []).map((name) => presetOf(name)?.Label || name);
  const facts = [
    ["Kind", kindOf(it.ID, it.Type)[1] + " · " + it.Type + (it.Strategy ? " · " + it.Strategy : "")],
    it.Requires && it.Requires.length ? ["Needs", it.Requires.join(", ")] : null,
    st && st.needed_by && st.needed_by.length ? ["Needed by", st.needed_by.join(", ")] : null,
    presets.length ? ["In editions", [...new Set(presets)].join(", ")] : null,
    it.License ? ["License", it.License] : null,
    ["Size", gb(it.SizeGB || 0) + (it.PerPlatform ? " for the vault's computers" : "")],
  ].filter(Boolean);
  return el("div", { class: "recipe-details" },
    previewImage(it.ID, it.Type),
    it.Summary ? el("p", {}, it.Summary) : null,
    el("dl", {}, facts.map(([k, v]) => [el("dt", { class: "label" }, k), el("dd", {}, v)])),
    (it.Relations || []).length ? el("ul", { class: "relations" }, it.Relations.map((line) => el("li", {}, line))) : null);
}

function packBand(pack, visible, d) {
  const ids = visible.map((it) => it.ID);
  const on = ids.filter((id) => d.items.includes(id)).length;
  const filtered = ids.length < (pack.Items || []).length;
  const box = el("input", { type: "checkbox", checked: on === ids.length && on > 0,
    "aria-label": (on === ids.length ? "Remove " : "Add ") + (filtered ? plural(ids.length, "matching recipe") : "the whole " + pack.Name + " pack"),
    onchange: (e) => toggle(ids, e.target.checked) });
  box.indeterminate = on > 0 && on < ids.length;
  return el("div", { class: "pack-band" }, box,
    el("span", { class: "pack-name" }, pack.Name === "individual-items" ? "Other recipes" : pack.Name),
    el("span", { class: "desc" }, filtered ? plural(ids.length, "matching recipe") : pack.Description),
    el("span", { class: "num" }, on + "/" + ids.length));
}

function group(g, d, filtering) {
  const cat = app.catalog;
  const packs = (g.Packs || []).map((p) => ({ pack: p, items: (p.Items || []).map((id) => cat.Items[id]).filter((it) => it && matches(it, d.states[it.ID])) }))
    .filter((p) => p.items.length);
  if (!packs.length) return null;
  const all = [...new Set(g.Packs.flatMap((p) => p.Items || []))];
  const chosen = all.filter((id) => d.items.includes(id));
  const changes = all.filter((id) => d.states[id] && CHANGED.has(d.states[id].state)).length;
  const key = d.id + ":" + g.Name;
  const open = filtering || (app.ui.open[key] ?? changes > 0);
  return el("section", { class: "collection" + (open ? " open" : "") },
    el("h2", {}, el("button", { type: "button", "aria-expanded": String(open), onclick: () => { app.ui.open[key] = !open; go(location.hash.slice(1)); } },
      icon("chevron"), el("span", { class: "collection-name" }, g.Name),
      el("span", { class: "num" }, chosen.length + " of " + all.length + " chosen" + (changes ? " · " + changes + " staged" : "")))),
    open ? packs.map(({ pack, items }) => el("div", { class: "pack" }, packBand(pack, items, d),
      el("ul", {}, items.map((it) => row(it, d))))) : null);
}

export function renderRecipes() {
  const d = app.draft;
  const filtering = !!app.ui.filter.trim() || app.ui.show !== "all";
  const search = el("input", { class: "input", type: "search", value: app.ui.filter, placeholder: "Search recipes by name, kind or tag", "aria-label": "Search recipes" });
  search.addEventListener("input", () => {
    app.ui.filter = search.value;
    clearTimeout(search.timer);
    search.timer = setTimeout(() => go(location.hash.slice(1)), 180);
  });
  const groups = (app.catalog.Groups || []).map((g) => group(g, d, filtering)).filter(Boolean);
  const base = "#/d/" + d.id;
  setTimeout(() => { if (app.ui.filter && document.activeElement === document.body) { const s = $("#main input[type=search]"); s && (s.focus(), s.setSelectionRange(s.value.length, s.value.length)); } });
  return shell({
    page: "recipes", folio: [d.new ? "Assembly / 03" : "Vault / Recipes", plural(d.items.length, "recipe") + " chosen"],
    title: "Recipes", subtitle: d.new ? "Start from the edition and change anything. Nothing is written until you create the vault." : "Tick what the vault should hold. Changes are staged here and written when you synchronize.",
    body: [
      el("div", { class: "register-tools" },
        el("div", { class: "segments", role: "group", "aria-label": "Show" }, FILTERS.map(([id, label]) =>
          el("button", { type: "button", "aria-pressed": String(app.ui.show === id), onclick: () => { app.ui.show = id; go(location.hash.slice(1)); } }, label))),
        search),
      groups.length ? groups : el("p", { class: "muted empty" }, app.ui.show === "modified" ? "No changes staged." : "Nothing matches. Clear the search to see every recipe."),
    ],
    status: draftStatus(),
    actions: [
      d.changes && !d.new ? el("button", { class: "ghost", type: "button", onclick: async () => {
        if (!confirmDiscard()) return;
        await api("POST", "/api/drafts/" + d.id + "/discard", {});
        const fresh = await api("POST", "/api/drafts/open", { root: d.root });
        app.draft = fresh;
        go("/d/" + fresh.id + "/recipes");
      } }, "Undo all") : null,
      action(base + "/review", d.new ? "Review" : d.changes ? "Review " + plural(d.changes, "change") : "Nothing to review", { primary: true, disabled: !d.new && !d.changes }),
    ],
  });
}

// confirmDiscard asks in the page, not a browser dialog, by arming the
// button: the first press asks, the second within a few seconds undoes.
let armed = 0;
function confirmDiscard() {
  if (Date.now() - armed < 4000) { armed = 0; return true; }
  armed = Date.now();
  banner("Press Undo all again to drop every staged change.");
  return false;
}
