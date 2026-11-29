// Managing an existing vault: staging updates, its own files, and the
// settings that apply to the whole vault.
import { app, el, icon, gb, bytes, api, banner, fail, shell, change, plural, action, draftStatus, startJob, refreshVault, render, kindIcon } from "/app.js";
import { platformNames, strategyNames, searchLine } from "/overview.js";

const reviewAction = (d) => action("#/d/" + d.id + "/review", d.changes ? "Review " + plural(d.changes, "change") : "Nothing to review", { primary: true, disabled: !d.changes });

export function renderUpdates() {
  const d = app.draft;
  const staged = new Set(d.updates);
  const all = d.available.map((u) => u.id);
  return shell({
    page: "updates", folio: ["Vault / Updates", plural(d.available.length, "update") + " available"],
    title: "Updates", subtitle: "Installed recipes whose newer version is in the catalogue. Staged updates are acquired again when you synchronize.",
    body: d.available.length ? [
      el("div", { class: "register-tools" }, el("span", { class: "meta" }, plural(staged.size, "update") + " staged"),
        el("button", { class: "ghost", type: "button", onclick: () => change("/updates", { ids: all, on: staged.size < all.length }) },
          staged.size < all.length ? "Stage all" : "Unstage all")),
      el("ul", { class: "register" }, d.available.map((u) => {
        const item = app.catalog.Items[u.id] || {};
        return el("li", { class: "recipe" + (staged.has(u.id) ? " selected changed" : "") }, el("div", { class: "recipe-row" },
          el("input", { type: "checkbox", checked: staged.has(u.id), "aria-label": (staged.has(u.id) ? "Unstage " : "Stage ") + "the update of " + (item.Label || u.id),
            onchange: (e) => change("/updates", { ids: [u.id], on: e.target.checked }) }),
          el("span", { class: "recipe-name" }, kindIcon(u.id, item.Type || u.type), el("span", { class: "title" }, item.Label || u.id), el("span", { class: "desc" }, u.description || item.Description || "")),
          el("span", { class: "state " + (staged.has(u.id) ? "update" : "none") }, staged.has(u.id) ? "Update staged" : "Not staged"),
          el("span", { class: "num size" }, gb(u.size_gb || 0))));
      })),
      el("p", { class: "note" }, "Versions and pinning are not shown yet; an update installs the catalogue's current recipe."),
    ] : [el("p", { class: "empty muted" }, "Everything installed is up to date.")],
    status: draftStatus(), actions: [reviewAction(d)],
  });
}

// addFileDialog asks for a file's path and copies it onto the vault. It is
// an explicit write of its own, so it says so, and it stays open until the
// server accepts the job.
function addFileDialog() {
  const path = el("input", { class: "input", placeholder: "/Users/you/Documents/manual.pdf", autocomplete: "off" });
  const error = el("p", { class: "dialog-error", role: "alert", hidden: true });
  const dialog = el("dialog", { class: "panel", "aria-labelledby": "add-file-title" });
  const submit = async (e) => {
    e.preventDefault();
    const source = path.value.trim();
    if (!source.startsWith("/")) { error.textContent = "Enter the full path, starting with /."; error.hidden = false; return; }
    const refused = await startJob("import", { source }, (err) => { error.textContent = err.message; error.hidden = false; });
    if (!refused) dialog.close();
  };
  // choose opens this computer's own file dialog; the server shows it, as
  // the browser never tells a page where a file lives.
  const choose = el("button", { class: "ghost", type: "button", onclick: async () => {
    choose.disabled = true;
    error.hidden = true;
    try {
      const picked = await api("POST", "/api/pick-file", { prompt: "Choose a file to copy onto the vault" });
      if (picked.path) { path.value = picked.path; dialog.querySelector("button[type=submit]").focus(); }
    } catch (err) {
      if (err.status === 501) choose.remove();
      error.textContent = err.status === 501 ? "This computer has no file dialog for the page to open. Type the file's full path instead." : err.message;
      error.hidden = false;
    } finally { choose.disabled = false; }
  } }, icon("folder"), "Choose a file…");
  dialog.append(el("form", { onsubmit: submit },
    el("h2", { id: "add-file-title" }, "Add a file"),
    el("p", { class: "muted" }, "Copies a PDF, EPUB, ZIM or other file from this computer onto the vault now, then indexes it with everything else. The original is not changed."),
    el("div", { class: "file-choice" }, choose),
    el("label", { class: "field" }, el("span", {}, "Or type its full path"), path), error,
    el("div", { class: "dialog-actions" },
      el("button", { class: "ghost", type: "button", onclick: () => dialog.close() }, "Cancel"),
      el("button", { class: "btn", type: "submit" }, "Copy onto the vault"))));
  dialog.addEventListener("close", () => dialog.remove());
  dialog.addEventListener("click", (e) => { if (e.target === dialog) dialog.close(); });
  document.body.append(dialog);
  dialog.showModal();
}

export function renderCustom() {
  const d = app.draft;
  const ids = [...new Set([...d.items, ...Object.keys(d.states)])].filter((id) => id.startsWith("local:")).sort();
  return shell({
    page: "custom", folio: ["Vault / Custom content", plural(ids.length, "file")],
    title: "Custom content", subtitle: "Your own files, kept with the vault and indexed for search. They stay when the vault's recipes change.",
    body: [
      ids.length ? el("ul", { class: "register" }, ids.map((id) => {
        const st = d.states[id] || {};
        const kept = d.items.includes(id);
        return el("li", { class: "recipe" + (st.state === "remove" ? " changed" : "") }, el("div", { class: "recipe-row custom-row" },
          el("span", {}),
          el("span", { class: "recipe-name" }, kindIcon(id), el("span", { class: "title" }, id.slice("local:".length)), el("span", { class: "desc" }, "Imported from this computer")),
          el("span", { class: "state " + (st.state || "none") }, st.state === "remove" ? "Remove" : st.state === "add" ? "Add" : "On the drive"),
          el("button", { class: "link", type: "button", onclick: () => change("/items", { ids: [id], on: !kept }) }, kept ? "Remove" : "Keep")));
      })) : el("p", { class: "empty muted" }, "No custom content yet."),
      el("p", { class: "note" }, "Websites, YouTube playlists, folders and git repositories come in a later version."),
    ],
    status: draftStatus(),
    actions: [el("button", { class: "ghost", type: "button", onclick: addFileDialog }, icon("plus"), "Add a file"), reviewAction(d)],
  });
}

export function renderConfig() {
  const d = app.draft;
  const sum = (app.vault && app.vault.summary) || {};
  const index = (app.vault && app.vault.index) || {};
  const current = new Set(sum.Platforms || d.platforms || []);
  const chosen = new Set(current);
  const programs = d.items.map((id) => app.catalog.Items[id]).filter((it) => it && it.PerPlatform);
  const estimate = el("p", { class: "note" });
  const applyPlatforms = el("button", { class: "btn", type: "button", disabled: true }, "Apply now");
  const refresh = () => {
    const same = chosen.size === current.size && [...chosen].every((p) => current.has(p));
    applyPlatforms.disabled = same || !chosen.size;
    estimate.textContent = same ? "Tick or untick a computer to change what the vault carries."
      : programs.length ? "Applying writes to the vault now: it downloads " + programs.map((it) => it.Label || it.ID).join(", ") + " again (about " + gb(programs.reduce((s, it) => s + it.SizeGB, 0) * chosen.size / Math.max(1, current.size)) + ") and rebuilds the search index."
      : "No installed program depends on the computer it runs on; only the setting changes.";
  };
  applyPlatforms.addEventListener("click", () => startJob("platforms", { platforms: [...chosen] }));
  refresh();
  const strategy = sum.IndexStrategy || "keyword";
  const select = el("select", { class: "input" }, Object.entries(strategyNames).map(([value, label]) => el("option", { value, selected: value === strategy }, label)));
  const saveStrategy = async () => {
    await api("POST", "/api/vault/index-strategy", { root: d.root, strategy: select.value });
    await refreshVault();
  };
  return shell({
    page: "config", folio: ["Vault / Configuration", ""],
    title: "Configuration", subtitle: "Settings for the whole vault. Each one says when it writes.",
    body: [
      el("section", { class: "config-section" },
        el("h2", { class: "label section-label" }, "Target"),
        el("dl", { class: "facts" },
          el("dt", { class: "label" }, "Folder"), el("dd", {}, d.root),
          el("dt", { class: "label" }, "Space"), el("dd", {}, gb(sum.UsedGB || 0) + " installed · " + gb(sum.FreeGB || 0) + " free"))),
      el("section", { class: "config-section" },
        el("h2", { class: "label section-label" }, "Computers it runs on"),
        el("div", { class: "platforms" }, Object.entries(platformNames).map(([id, label]) => el("label", { class: "check" },
          el("input", { type: "checkbox", checked: current.has(id), onchange: (e) => { e.target.checked ? chosen.add(id) : chosen.delete(id); refresh(); } }), label))),
        estimate, el("div", { class: "section-actions" }, applyPlatforms)),
      el("section", { class: "config-section" },
        el("h2", { class: "label section-label" }, "Search index"),
        el("p", {}, searchLine(strategy, index)),
        index.Semantic ? null : el("p", { class: "note" }, "Meaning search needs an embedding model on the vault."),
        el("label", { class: "field strategy" }, el("span", {}, "After each change, build"), select),
        el("div", { class: "section-actions" },
          el("button", { class: "ghost", type: "button", onclick: async () => { try { await saveStrategy(); banner("Search setting saved."); render(); } catch (error) { fail(error); } } }, "Save"),
          el("button", { class: "btn", type: "button", onclick: async () => { try { await saveStrategy(); startJob("index"); } catch (error) { fail(error); } } }, "Save and rebuild now"))),
    ],
    status: draftStatus(), actions: [],
  });
}
