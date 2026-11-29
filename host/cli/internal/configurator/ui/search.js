// Search: the opt-in indexing a vault does after each change. Keyword
// search is always built; meaning search and video speech are two ticks,
// each saying what it does and how long it takes here. The model and the
// sources stay folded until a person opens them.
import { app, el, api, change, shell, plural, gb, startJob, banner, fail, action, draftStatus, render } from "/app.js";

let cached = { key: "", plan: null };

// loadIndexPlan fetches what the draft's indexing would do, once per draft
// revision.
export async function loadIndexPlan(d) {
  const key = d.id + ":" + d.rev;
  if (cached.key !== key) cached = { key, plan: await api("GET", "/api/drafts/" + d.id + "/index-plan") };
  return cached.plan;
}

// about says how long work takes, roughly, and marks a guess as one.
export function about(seconds, measured) {
  let s = seconds < 60 ? "under a minute" : seconds < 3600 ? "about " + Math.round(seconds / 60) + " min"
    : "about " + Math.floor(seconds / 3600) + " h " + Math.round((seconds % 3600) / 60) + " min";
  if (!measured && seconds >= 60) s += " (estimate)";
  return s;
}

const n = (v) => (v || 0).toLocaleString();
const setIndex = (next) => change("/index", { index: next });
const settingsOf = (d) => {
  const i = d.index || {};
  return { meaning: !!i.meaning, speech: !!i.speech, model: i.model || "", exclude: i.exclude || [], speech_exclude: i.speech_exclude || [] };
};

// meaningDetail and speechDetail are the one line under each tick.
function meaningDetail(plan, on) {
  if (!on) return "Also finds related articles, not only the ones that share your words.";
  const m = plan.meaning;
  const model = m.model + (m.model_on_vault ? " · on the vault" : " · downloads " + gb(m.model_gb));
  const work = m.pending ? n(m.pending) + " passages to embed · " + about(m.seconds, m.measured) : "Everything chosen is embedded";
  const later = plan.pending && plan.pending.length ? " · new items are counted after they download" : "";
  return [work, model].join(" · ") + later + (m.rebuild ? ". A new model embeds every passage again." : "");
}

function speechDetail(plan, on) {
  const s = plan.speech;
  if (s.blocked) return "Needs Docker running on this computer.";
  if (!on) return s.videos ? "Makes what is said in the vault's " + plural(s.videos, "video") + " searchable." : "Makes what is said in videos searchable.";
  const work = s.pending ? plural(s.pending, "video") + " to transcribe · " + about(s.seconds, s.measured) : "Every chosen video is transcribed";
  return work + " · Parakeet in Docker, about 500 MB once on this computer";
}

// indexTicks are the two opt-in ticks, sent to the draft as they change.
export function indexTicks(d, plan) {
  const st = settingsOf(d);
  const tick = (key, label, detail, disabled) => el("label", { class: "check index-tick" + (disabled ? " disabled" : "") },
    el("input", { type: "checkbox", checked: st[key], disabled: disabled && !st[key],
      onchange: (e) => setIndex({ ...st, [key]: e.target.checked }) }),
    el("span", {}, el("strong", {}, label), el("span", { class: "desc" }, detail)));
  return [
    tick("meaning", "Meaning search", meaningDetail(plan, st.meaning), false),
    tick("speech", "Video speech", speechDetail(plan, st.speech), !!plan.speech.blocked),
  ];
}

// indexSection is the Index part of Review: what this synchronize indexes
// and how long that takes.
export function indexSection(d, plan) {
  if (!plan) return null;
  const st = settingsOf(d);
  const total = (st.meaning ? plan.meaning.seconds : 0) + (st.speech && !plan.speech.blocked ? plan.speech.seconds : 0);
  return el("section", { class: "plan-section indexing" },
    el("h2", {}, el("span", { class: "plan-kind" }, "Index"),
      el("span", { class: "num" }, total ? about(total, plan.meaning.measured && plan.speech.measured) + " after downloads" : "")),
    el("label", { class: "check index-tick fixed" }, el("input", { type: "checkbox", checked: true, disabled: true }),
      el("span", {}, el("strong", {}, "Keyword search"), el("span", { class: "desc" }, plan.keyword.off ? "Off for this vault" : "Always built; finds the words you search for"))),
    indexTicks(d, plan),
    d.new ? null : el("a", { class: "link", href: "#/d/" + d.id + "/search" }, "Change model and sources"));
}

// ── The Search page ──────────────────────────────────────────────────

// excluded says whether a selector list leaves out a source of an archive.
const excluded = (list, item, selector) => list.includes(item) || list.includes(selector);

// toggleArchive and toggleSource change one column's exclusions. Ticking a
// source of an archive left out as a whole leaves out its other sources
// instead, so only that one comes back.
function toggleArchive(list, a, on) {
  const mine = new Set([a.item, ...a.sources.map((s) => s.selector)]);
  const rest = list.filter((v) => !mine.has(v));
  return on ? rest : [...rest, a.item];
}

function toggleSource(list, a, s, on, column) {
  if (on && list.includes(a.item)) {
    const others = a.sources.filter((o) => o !== s && (column !== "speech" || o.video)).map((o) => o.selector);
    return [...list.filter((v) => v !== a.item), ...others];
  }
  return on ? list.filter((v) => v !== s.selector) : [...list, s.selector];
}

function archiveRow(d, a, st) {
  const open = !!(app.ui.searchOpen || {})[a.item];
  const videos = a.sources.filter((s) => s.video);
  const meaningOn = st.meaning && a.sources.some((s) => !excluded(st.exclude, a.item, s.selector));
  const speechOn = st.speech && videos.some((s) => !excluded(st.speech_exclude, a.item, s.selector));
  const box = (checked, label, disabled, onchange) => el("input", { type: "checkbox", checked, disabled, "aria-label": label, onchange });
  return el("li", { class: "index-archive" },
    el("div", { class: "index-row" },
      el("button", { class: "fold", type: "button", "aria-expanded": String(open), "aria-label": (open ? "Hide " : "Show ") + "the sources of " + a.label,
        onclick: () => { app.ui.searchOpen = { ...(app.ui.searchOpen || {}), [a.item]: !open }; render(); } }, open ? "▾" : "▸"),
      el("span", { class: "title" }, a.label, a.builtin_keyword ? el("span", { class: "desc" }, " · its pages are keyword only") : null),
      box(meaningOn, "Meaning search for " + a.label, !st.meaning, (e) => setIndex({ ...st, exclude: toggleArchive(st.exclude, a, e.target.checked) })),
      el("span", { class: "num" }, a.passages ? n(a.passages) + " passages" : ""),
      videos.length ? box(speechOn, "Video speech for " + a.label, !st.speech, (e) => setIndex({ ...st, speech_exclude: toggleArchive(st.speech_exclude, a, e.target.checked) }))
        : el("span", {}),
      el("span", { class: "num" }, videos.length ? a.transcribed + " of " + plural(videos.length, "video") : ""),
      el("span", { class: "num" }, a.seconds && (meaningOn || speechOn) ? about(a.seconds, true).replace(/^about /, "") : "")),
    open ? el("ul", { class: "index-sources" }, a.sources.map((s) => el("li", { class: "index-row source" },
      el("span", {}),
      el("span", { class: "title" }, s.title || s.selector),
      s.articles ? box(st.meaning && !excluded(st.exclude, a.item, s.selector), "Meaning search for " + (s.title || s.selector), !st.meaning,
        (e) => setIndex({ ...st, exclude: toggleSource(st.exclude, a, s, e.target.checked, "meaning") })) : el("span", {}),
      el("span", { class: "num" }, s.passages ? n(s.passages) : ""),
      s.video ? box(st.speech && !excluded(st.speech_exclude, a.item, s.selector), "Video speech for " + (s.title || s.selector), !st.speech,
        (e) => setIndex({ ...st, speech_exclude: toggleSource(st.speech_exclude, a, s, e.target.checked, "speech") })) : el("span", {}),
      el("span", { class: "num" }, s.video ? (s.transcribed ? "transcribed" : "not yet") : ""),
      el("span", {})))) : null);
}

export async function renderSearch() {
  const d = app.draft;
  const plan = await loadIndexPlan(d).catch((error) => { fail(error); return null; });
  const st = settingsOf(d);
  if (!plan) return shell({ page: "search", folio: ["Vault / Search", ""], title: "Search", body: [], status: draftStatus(), actions: [] });
  const m = plan.meaning;
  const keyword = plan.keyword.off ? "Off for this vault" : n(plan.keyword.sources) + " sources · " + n(plan.keyword.articles) + " articles";
  const textArchives = plan.archives.filter((a) => a.sources.length);
  const keywordOnly = plan.archives.filter((a) => !a.sources.length);
  const modelPicker = el("select", { class: "input", "aria-label": "Embedding model",
    onchange: (e) => setIndex({ ...st, model: e.target.value }) },
    (m.models || []).map((c) => el("option", { value: c.id, selected: c.id === m.model }, c.id + " · " + gb(c.size_gb))));
  // Only index settings are staged: they can be saved and built here.
  // Anything to download goes through Review.
  const needsReview = d.changes > (d.index_staged ? 1 : 0);
  const save = async (build) => {
    try {
      app.draft = await api("POST", "/api/drafts/" + d.id + "/save", { rev: d.rev });
      if (build) startJob("index");
      else { banner("The search settings are saved; they apply from the next change or build."); render(); }
    } catch (error) { fail(error); }
  };
  const work = (st.meaning ? m.pending : 0) + (st.speech ? plan.speech.pending : 0);
  const actions = needsReview ? [action("#/d/" + d.id + "/review", "Review and download", { primary: true })]
    : d.index_staged ? [el("button", { class: "ghost", type: "button", onclick: () => save(false) }, "Save"),
      el("button", { class: "btn", type: "button", onclick: () => save(true) }, "Save and build now")]
    : work ? [el("button", { class: "btn", type: "button", onclick: () => startJob("index") }, "Build now")] : [];
  return shell({
    page: "search", folio: ["Vault / Search", ""],
    title: "Search", subtitle: "What the vault can find, and how. Keyword search is always built; the rest is your choice.",
    body: [
      el("section", { class: "config-section" },
        el("dl", { class: "facts" }, el("dt", { class: "label" }, "Keyword search"), el("dd", {}, keyword),
          el("dt", { class: "label" }, "Meaning search"), el("dd", {}, !m.passages ? "nothing to embed yet" : m.embedded ? n(m.embedded) + " of about " + n(m.passages) + " passages embedded" + (m.state === "building" ? ", the rest unfinished" : "") + (st.meaning ? "" : "; what is embedded stays searchable") : "not built · about " + n(m.passages) + " passages"),
          el("dt", { class: "label" }, "Video speech"), el("dd", {}, plan.speech.videos ? plan.speech.transcribed + " of " + plural(plan.speech.videos, "video") + " transcribed" : "no videos on the vault")),
        el("div", { class: "index-ticks" }, indexTicks(d, plan))),
      el("details", { class: "config-section index-detail", open: !!app.ui.searchDetail, ontoggle: (e) => { app.ui.searchDetail = e.target.open; } },
        el("summary", {}, "Change model and sources"),
        el("label", { class: "field" }, el("span", {}, "Embedding model"), modelPicker),
        m.rebuild ? el("p", { class: "note" }, "This model differs from the one the passages were embedded with, so every passage is embedded again.") : null,
        el("div", { class: "index-row head" }, el("span", {}), el("span", { class: "label" }, "Source"), el("span", { class: "label" }, "Meaning"), el("span", {}),
          el("span", { class: "label" }, "Speech"), el("span", {}), el("span", { class: "label" }, "Time")),
        el("ul", { class: "index-archives" }, textArchives.map((a) => archiveRow(d, a, st))),
        keywordOnly.length ? el("p", { class: "note" }, "Keyword only, searched through their own index: " + keywordOnly.map((a) => a.label).join(", ") + ". Embedding archives this large would take days and tens of GB.") : null),
    ],
    status: draftStatus(), actions,
  });
}
