// A folder picker over the server's folder listing: browsers do not give a
// page real paths. Choosing a place for a new vault appends /svalbard
// unless the folder already is one; opening asks for a folder that holds a
// vault.
import { el, icon, api, tilde } from "/app.js";

// pickFolder resolves to the chosen path, or null when cancelled. purpose
// is "target" for a new vault's place or "open" for an existing vault.
export function pickFolder({ purpose = "target", start = "" } = {}) {
  return new Promise((resolve) => {
    const dialog = el("dialog", { class: "panel picker", "aria-labelledby": "picker-title" });
    let chosen = null;
    let hidden = false;
    dialog.addEventListener("close", () => { dialog.remove(); resolve(chosen); });
    dialog.addEventListener("click", (e) => { if (e.target === dialog) dialog.close(); });
    document.body.append(dialog);
    dialog.showModal();

    const show = async (path) => {
      let listing;
      try {
        listing = await api("GET", "/api/browse?" + (hidden ? "hidden=1&" : "") + "path=" + encodeURIComponent(path || ""));
      } catch (error) {
        if (path) return show(""); // a folder that went away: start at home
        dialog.replaceChildren(el("p", { class: "dialog-error" }, error.message));
        return;
      }
      const state = await api("GET", "/api/state").catch(() => ({ volumes: [] }));
      const here = listing.path;
      const isSvalbard = here.split("/").pop().toLowerCase() === "svalbard";
      const target = isSvalbard ? here : here.replace(/\/$/, "") + "/svalbard";
      const choose = (value) => { chosen = value; dialog.close(); };
      const primary = purpose === "open"
        ? el("button", { class: "btn", type: "button", disabled: !listing.vault, onclick: () => choose(here) }, "Open this vault")
        : listing.vault
          ? el("button", { class: "btn", type: "button", disabled: true }, (isSvalbard ? tilde(here) : tilde(target)) + " is a vault already")
          : el("button", { class: "btn", type: "button", onclick: () => choose(target) }, "Use " + tilde(target));
      dialog.replaceChildren(
        el("h2", { id: "picker-title" }, purpose === "open" ? "Find a vault folder" : "Choose a folder"),
        el("p", { class: "muted" }, purpose === "open" ? "Open a folder that holds a vault, or the drive or folder it is in."
          : "Pick the drive or folder for the vault. It goes in a svalbard folder inside it, created when you create the vault."),
        el("div", { class: "picker-places" },
          el("button", { class: "ghost", type: "button", onclick: () => show(listing.home) }, "Home"),
          (state.volumes || []).filter((v) => !v.path.startsWith(listing.home)).map((v) =>
            el("button", { class: "ghost", type: "button", onclick: () => show(v.path.replace(/\/svalbard$/, "")) }, icon("drive"), v.name))),
        el("div", { class: "picker-here" },
          el("button", { class: "ghost", type: "button", disabled: listing.parent === here, "aria-label": "Up one folder", onclick: () => show(listing.parent) }, icon("back"), "Up"),
          el("span", { class: "meta" }, tilde(here)),
          el("label", { class: "check hidden-toggle" }, el("input", { type: "checkbox", checked: hidden, onchange: (e) => { hidden = e.target.checked; show(here); } }), el("span", { class: "meta" }, "Show hidden folders"))),
        el("ul", { class: "picker-list", "aria-label": "Folders in " + tilde(here) },
          listing.entries.length ? listing.entries.map((f) => el("li", {},
            el("button", { type: "button", onclick: () => show(f.path) },
              icon("folder"), el("span", {}, f.name), f.vault ? el("span", { class: "meta" }, "holds a vault") : null)))
          : el("li", { class: "meta empty-folder" }, "No folders here.")),
        el("div", { class: "dialog-actions" },
          el("button", { class: "ghost", type: "button", onclick: () => dialog.close() }, "Cancel"), primary));
      const first = dialog.querySelector(".picker-list button") || primary;
      first.focus();
    };
    show(start);
  });
}
