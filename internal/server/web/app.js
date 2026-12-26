"use strict";
let S = null; // app state
let D = null; // data of the open project
const F = { days: "", engine: "" };
const main = $("#main");
const PASTED = { "chatgpt-app": "ChatGPT app", "google-ai-overviews": "Google AI Overviews", "google-ai-mode": "Google AI Mode", "gemini-app": "Gemini app", "perplexity-app": "Perplexity app", copilot: "Microsoft Copilot", "claude-app": "Claude app", grok: "Grok", "meta-ai": "Meta AI" };
const engineName = (id) => { const e = S.engines.find((x) => x.id === id); return e ? e.label : PASTED[id] || id; };
const VIEWS = [["overview", "Overview"], ["test", "Prompt test"], ["plan", "What to do next"], ["answers", "Answers"], ["sources", "Cited sites"], ["website", "Website audit"], ["project", "Project settings"]];
const TOOLS = [["check", "Content checker"], ["logs", "Server log reader"], ["build", "File builders"], ["llms", "LLMs"], ["network", "Network log"]];
const STATUS = { pass: "✓ Pass", warn: "! Improve", fail: "✕ Fail", na: "Not graded" };
const BASIS = { documented: "Stated in search or AI company documentation", research: "Supported by published research on generative engine optimization", heuristic: "Common sense practice without published proof" };

const project = () => S.projects.find((p) => p.id === localStorage.getItem("project")) || S.projects[0];
const go = (v) => { if (location.hash === "#/" + v) route(); else location.hash = "#/" + v; };
const refresh = async () => { S = await api("GET", "state"); };

function side(view) {
  const p = project();
  const item = ([v, t]) => h("a", { href: "#/" + v, "aria-current": v === view ? "page" : false }, t);
  $("#side").replaceChildren(
    h("a.logo", { href: "#/overview" }, h("img", { src: "icon.svg", alt: "" }), "Nico"),
    p ? h("select", { "aria-label": "Project", onchange: (e) => { if (e.target.value === "new") { side(view); return editProject(); } localStorage.setItem("project", e.target.value); F.engine = ""; route(); } },
      S.projects.map((x) => h("option", { value: x.id, selected: x.id === p.id }, x.brand.name + (x.demo ? " (sample)" : ""))), h("option", { value: "new" }, "New project…")) : "",
    h("nav", { "aria-label": "Main" }, p ? [VIEWS.map(item), h("div.sep")] : "", TOOLS.map(item)),
    h("div.foot", S.shared ? "Shared with a password. " : "Runs on this computer only. ", "Version " + S.version));
}

async function route() {
  let view = location.hash.replace(/^#\//, "") || "overview";
  const p = project();
  if (!p && VIEWS.some((v) => v[0] === view)) view = "welcome";
  side(view);
  try {
    if (VIEWS.some((v) => v[0] === view)) {
      D = await api("GET", `projects/${p.id}/insight?days=${F.days}&engine=${encodeURIComponent(F.engine)}`);
      localStorage.setItem("project", p.id);
    }
    const kids = await (PAGES[view] || PAGES.overview)();
    main.replaceChildren(...[kids].flat(3).filter(Boolean));
    if (D && VIEWS.some((v) => v[0] === view)) for (const j of D.jobs) watch(j);
  } catch (e) {
    main.replaceChildren(h("div.note.bad", h("p", e.message)), h("button", { onclick: route }, "Try again"));
  }
  document.title = (([...VIEWS, ...TOOLS].find((v) => v[0] === view) || ["", "Welcome"])[1]) + " · Nico";
}
const head = (t, sub, ...btns) => h("div.head", h("div", h("h1", t), sub ? h("p.sub", sub) : ""), h("div.row", btns));
const sample = () => (D.project.demo ? h("div.note", h("p", h("b", "Sample project. "), "These brands, answers and sites are invented. Create your own project from the menu at the top left.")) : "");

function filters(...extra) {
  const seen = new Set([...D.insight.engines.map((e) => e.engine), F.engine].filter(Boolean));
  return h("div.row", { style: { marginBottom: "16px" } },
    h("select", { "aria-label": "Period", onchange: (e) => { F.days = e.target.value; route(); } }, [["", "All time"], ["7", "Last 7 days"], ["30", "Last 30 days"], ["90", "Last 90 days"]].map(([v, t]) => h("option", { value: v, selected: F.days === v }, t))),
    h("select", { "aria-label": "LLM", onchange: (e) => { F.engine = e.target.value; route(); } }, h("option", { value: "" }, "All LLMs"), [...seen].map((x) => h("option", { value: x, selected: F.engine === x }, engineName(x)))), extra);
}

// ---- background tasks
const watching = new Set();
function watch(job) {
  let box = $("#job-" + job.id);
  if (!box) {
    box = h("div.card", { id: "job-" + job.id });
    main.prepend(box);
  }
  const draw = (j) => box.replaceChildren(
    h("div.row", { style: { justifyContent: "space-between" } }, h("b", j.kind === "run" ? "Running the prompt test" : "Auditing website"), h("button", { onclick: act(async () => { await api("DELETE", "jobs/" + j.id); }) }, "Stop")),
    h("p.sub.small", `${j.note || "Starting"}${j.total ? `: ${j.done} of ${j.total}` : ""}`), h("progress", { max: j.total || 1, value: j.done }),
    j.errors.map((e) => h("p.small", e)));
  draw(job);
  if (watching.has(job.id)) return;
  watching.add(job.id);
  const tick = async () => {
    let j;
    try { j = await api("GET", "jobs/" + job.id); } catch { watching.delete(job.id); return; }
    box = $("#job-" + job.id);
    if (j.state === "running") { if (box) draw(j); return setTimeout(tick, 800); }
    watching.delete(job.id);
    await refresh();
    if (j.kind === "run") T.run = "";
    const was = location.hash;
    if (project() && project().id === j.project) await route();
    const what = j.kind === "run" ? plural(j.saved, "answer") + " saved." : j.state === "done" ? "The audit is finished." : "";
    if (j.errors.length) main.prepend(h("div.note.bad", h("p", h("b", j.state === "failed" ? "It did not work. " : "Finished with problems. "), what), j.errors.map((e) => h("p.small", e))));
    else toast((j.state === "cancelled" ? "Stopped. " : "") + what);
    if (was !== location.hash) side(location.hash.slice(2));
  };
  setTimeout(tick, 500);
}

function auditDialog() {
  const p = D.project;
  const d = modal("Audit a website", h("form", { onsubmit: act(async () => {
    const j = await api("POST", `projects/${p.id}/audit`, { url: $("[name=u]", d).value, maxPages: +$("[name=n]", d).value, probe: $("[name=p]", d).checked });
    d.close();
    watch(j);
  }) },
    h("label", "Address", h("input", { name: "u", required: true, value: (D.audit && !p.demo && D.audit.url) || (p.brand.domains[0] && !p.demo ? "https://" + p.brand.domains[0] : ""), placeholder: "https://example.com" })),
    h("label", "Pages to read", h("select", { name: "n" }, [10, 25, 50, 100, 250, 500].map((x) => h("option", { value: x, selected: x === 25 }, x)))),
    h("label.in", { style: { marginBottom: "14px" } }, h("input", { type: "checkbox", name: "p" }), "Test whether my firewall blocks AI crawlers (use on your own site only)"),
    h("div", h("button.main", "Start audit"))));
}

function editProject() {
  const p = { brand: { name: "", aliases: [], domains: [] }, competitors: [], country: "", prompts: [], schedule: "", engines: [], industry: "", offer: "" };
  const d = modal("New project", projectForm(p, async (body) => {
    const q = await api("POST", "projects", body);
    localStorage.setItem("project", q.id);
    await refresh();
    d.close();
    go("test");
  }));
}

const industrySelect = (value, props) => h("select", props, h("option", { value: "" }, "Choose…"), Object.entries(INDUSTRIES).map(([k, [name]]) => h("option", { value: k, selected: k === value }, name)));

function projectForm(p, save) {
  const comp = (c) => [c.name, ...c.aliases, ...c.domains].join(", ");
  const f = h("form", { onsubmit: act(async () => {
    const v = (n) => $(`[name=${n}]`, f).value;
    const split = (t) => t.split(/[,\n]/).map((x) => x.trim()).filter(Boolean);
    const isDomain = (x) => /^[^\s]+\.[a-z]{2,}(\/.*)?$/i.test(x);
    await save({ ...p, country: v("country"), industry: v("industry"), offer: v("offer"),
      brand: { name: v("name"), aliases: split(v("aliases")), domains: split(v("domains")) },
      competitors: lines(v("comps")).map((l) => { const [name, ...rest] = split(l); return { name: name || "", aliases: rest.filter((x) => !isDomain(x)), domains: rest.filter(isDomain) }; }),
      schedule: $("[name=schedule]", f) ? v("schedule") : p.schedule,
      engines: $("[name=schedule]", f) ? [...f.querySelectorAll("[name=eng]:checked")].map((x) => x.value) : p.engines });
  }) },
    h("label", "Your brand", h("input", { name: "name", required: true, value: p.brand.name })),
    h("label", "Industry", h("small", "Decides which prompts Nico suggests."), industrySelect(p.industry, { name: "industry" })),
    h("label", "What you sell", h("small", "A few words, the way a customer would search. Add a city if you are local, such as dental clinic in Pune."), h("input", { name: "offer", value: p.offer, placeholder: "invoicing software" })),
    h("label", "Your websites", h("small", "Separate with commas. Used to spot when an AI answer cites you."), h("input", { name: "domains", value: p.brand.domains.join(", "), placeholder: "example.com, docs.example.com" })),
    h("label", "Other names for your brand", h("small", "Product names or spellings. If your brand is an ordinary word, add it with = in front, such as =Bolt, to match capital letters exactly."), h("input", { name: "aliases", value: p.brand.aliases.join(", ") })),
    h("label", "Competitors", h("small", "One per line: name, then website and other names if you like."), h("textarea", { name: "comps", placeholder: "Rival One, rivalone.com\nRival Two" , value: p.competitors.map(comp).join("\n") })),
    h("label", "Country", h("small", "Two-letter code such as US or IN. Localizes web search where the engine allows it."), h("input", { name: "country", maxlength: 2, value: p.country })),
    p.id ? [h("label", "Run all prompts automatically", h("small", "Works while Nico is open. Each test is billed by the providers you tick."), h("select", { name: "schedule" }, [["", "Never"], ["daily", "Once a day"], ["weekly", "Once a week"]].map(([v, t]) => h("option", { value: v, selected: p.schedule === v }, t)))),
      h("div", { style: { marginBottom: "14px" } }, S.engines.filter((e) => e.ready).map((e) => h("div", h("label.in", h("input", { type: "checkbox", name: "eng", value: e.id, checked: p.engines.includes(e.id) }), e.label))))] : "",
    h("button.main", p.id ? "Save" : "Create project"));
  return f;
}

const importButton = () => { const i = h("input", { type: "file", accept: ".json", style: { display: "none" }, onchange: async () => { try { const p = await api("POST", "import", undefined, i.files[0]); localStorage.setItem("project", p.id); await refresh(); go("overview"); toast("Backup restored"); } catch (e) { toast(e.message); } } }); return h("span", i, h("button", { onclick: () => i.click() }, "Restore a backup")); };

const checkRow = (c) => h("div.check", h("div", h("span.tag." + c.status, STATUS[c.status])), h("div", h("p", h("b", c.title), " ", h("span.sub", c.detail)), c.fix ? h("p", c.fix, " ", h("span.sub.small", { title: BASIS[c.basis] }, "Basis: " + c.basis + ".")) : ""));
const order = { fail: 0, warn: 1, pass: 2, na: 3 };
const byStatus = (cs) => cs.slice().sort((a, b) => order[a.status] - order[b.status] || b.weight - a.weight);

const PAGES = {
  welcome() {
    return h("div.empty", h("h1", "See how AI answers talk about your brand"),
      h("p", "Nico runs the same prompts across the major LLMs and scores how well your brand does, from 0 to 100. It also shows which sites get cited, and audits your website for what holds it back."),
      h("p", "Everything is stored in a folder on this computer. There is no account and no tracking. Requests go only to the websites you audit and the AI services you connect, and each one is listed in the network log."),
      h("div.row", h("button.main", { onclick: () => editProject() }, "Create a project"), h("button", { onclick: act(async () => { const p = await api("POST", "demo"); localStorage.setItem("project", p.id); await refresh(); go("overview"); }) }, "Look around with sample data"), importButton()));
  },

  overview() {
    const { project: p, insight: i, audit: a, plan } = D;
    if (!i.answers && !a && !F.days && !F.engine) return [head(p.brand.name, "Two steps to your first results."),
      h("div.two", h("div.card", h("h2", "1. Run a prompt test"), h("p", "Pick suggested prompts for your industry or write your own, then get a score for each LLM."), h("a.btn", { href: "#/test" }, "Choose prompts")),
        h("div.card", h("h2", "2. Audit your website"), h("p", "Free, no key needed. Takes a minute or two."), h("button.main", { onclick: auditDialog }, "Audit website")))];
    const fig = (lab, big, sub) => h("div.fig", h("span.lab", lab), h("b", big), h("span", sub));
    const top = i.brands, max = Math.max(1, ...top.map((b) => b.visible.high));
    return [head(p.brand.name, `Based on ${plural(i.answers, "answer")} to prompts that do not name you.`, h("a.btn", { href: `/api/projects/${p.id}/export/report.html`, target: "_blank" }, "Report"), h("button.main", { onclick: () => go("test") }, "Run a prompt test")), sample(), filters(),
      h("div.card", h("div.figs", fig("Nico score", i.answers ? Math.round(i.score) : "–", "out of 100, across all LLMs"), fig("Visibility", i.answers ? pct(i.visible.pct) : "–", i.answers ? `of answers name you. Likely range ${pct(i.visible.low)} to ${pct(i.visible.high)}` : "No answers yet"),
        fig("Share of voice", i.answers ? pct(i.share) : "–", "of all mentions of you and your competitors"),
        fig("Cited", i.cited.n ? pct(i.cited.pct) : "–", i.cited.n ? `${i.cited.hits} of ${i.cited.n} answers with sources link to you` : "No answers with sources yet"),
        fig("Average position", i.avgRank ? i.avgRank.toFixed(1) : "–", "when you are named, 1 is first"),
        fig("Website", a ? a.score : "–", a ? `out of 100, audited ${day(a.at)}` : "Not audited yet"))),
      i.trend.length > 1 ? h("div.card", h("h2", "Visibility over time"), h("p.sub.small", "Share of answers naming each brand. The shaded band is your likely range that day."), trendChart(i.trend, p.brand.name, top.filter((b) => !b.you).slice(0, 4).map((b) => b.name)),
        h("details", h("summary", "Show as a table"), table(["Day", ">Answers", ...top.map((b) => ">" + b.name)], i.trend.map((t) => [day(t.day + "T12:00"), t.visible.n, ...top.map((b) => pct(t.brands[b.name] || 0))])))) : "",
      i.answers ? h("div.two", h("div.card", h("h2", "You and your competitors"), h("p.sub.small", "Share of answers naming each brand. The thin line is the likely range."),
        top.map((b) => h("div.barrow", h("span", b.you ? h("b", b.name) : b.name), h("div.t", h(b.you ? "div.bar.you" : "div.bar", { style: { width: (b.visible.pct / max) * 100 + "%" } }), h("div.rng", { style: { left: (b.visible.low / max) * 100 + "%", width: ((b.visible.high - b.visible.low) / max) * 100 + "%" } })), h("span.num.small", `${pct(b.visible.pct)} (${b.visible.hits}/${b.visible.n})`))),
        p.competitors.length ? "" : h("p.small", h("a", { href: "#/project" }, "Add competitors"), " to compare.")),
        h("div.card", h("h2", "By LLM"), table(["LLM", ">Score", ">Names you", ">Cites you"], i.engines.map((e) => [engineName(e.engine), Math.round(e.score), `${pct(e.visible.pct)} (${e.visible.hits}/${e.visible.n})`, e.cited.n ? pct(e.cited.pct) : "–"])),
          h("p.sub.small", { style: { marginTop: "12px" } }, `Tone when you are named: ${i.tone.positive} positive, ${i.tone.neutral} neutral, ${i.tone.negative} negative. This is a rough count of English words, so read the answers before you act on it.`))) : "",
      plan.length ? h("div.card", h("h2", "Start here"), plan.slice(0, 3).map(actionRow), h("p", { style: { margin: "10px 0 0" } }, h("a", { href: "#/plan" }, `See all ${plan.length} actions`))) : ""];
  },

  plan() {
    const p = D.project;
    return [head("What to do next", "Ranked by how much each item weighs in the audit and in your answers.", D.plan.length ? h("a.btn", { href: `/api/projects/${p.id}/export/plan.csv` }, "Export CSV") : ""), sample(),
      D.plan.length ? h("div.card", D.plan.map(actionRow)) : h("div.empty", h("p", "Nothing yet. Audit your website or collect some answers first."), h("button.main", { onclick: auditDialog }, "Audit website"))];
  },

  async test() {
    const p = D.project, all = D.insight.runs, run = all.find((r) => r.id === T.run) || all[0];
    const kids = [head("Prompt test", "Run the same prompts across several LLMs and get one score you can compare."), sample()];
    if (run) kids.push(testResult(p, all, run, (await api("GET", `projects/${p.id}/insight?run=${run.id}`)).insight));
    return [...kids, testSetup(p)];
  },

  async answers() {
    const p = D.project, r = await api("GET", `projects/${p.id}/answers?run=${A.run}&days=${F.days}&engine=${encodeURIComponent(F.engine)}&prompt=${A.prompt}&show=${A.show}&host=${encodeURIComponent(A.host)}`);
    const names = [p.brand, ...p.competitors].flatMap((b) => [b.name, ...b.aliases]).map((x) => x.replace(/^=/, ""));
    return [head("Answers", `${plural(r.total, "answer")}${r.total > 200 ? ", newest 200 shown. The CSV holds all of them" : ""}.`, h("a.btn", { href: `/api/projects/${p.id}/export/answers.csv?days=${F.days}&engine=${encodeURIComponent(F.engine)}` }, "Export CSV")), sample(),
      filters(h("select", { "aria-label": "Prompt", style: { maxWidth: "280px" }, onchange: (e) => { A.prompt = e.target.value; route(); } }, h("option", { value: "" }, "All prompts"), p.prompts.map((q) => h("option", { value: q.id, selected: A.prompt === q.id }, q.text))),
        h("select", { "aria-label": "Show", onchange: (e) => { A.show = e.target.value; route(); } }, [["", "Named or not"], ["named", "Names you"], ["missing", "Leaves you out"]].map(([v, t]) => h("option", { value: v, selected: A.show === v }, t))),
        A.run ? h("button", { onclick: () => { A.run = ""; route(); } }, "One test only ✕") : "",
        A.host ? h("button", { onclick: () => { A.host = ""; route(); } }, `Cites ${A.host} ✕`) : ""),
      r.answers.length ? h("div.card", r.answers.map((a) => h("details", h("summary", h("span.row", h("span.grow", a.prompt), a.mentioned ? h("span.tag.you", "Named, position " + a.rank) : h("span.tag", "Not named"), a.tone && a.tone !== "neutral" ? h("span.tag." + a.tone, a.tone) : "")),
        h("div.inner", h("p.sub.small", `${engineName(a.engine)}${a.model ? ", " + a.model : ""}, ${when(a.at)}${a.source === "manual" ? ", pasted in" : ""}`), h("div.answer", rich(a.text, names)),
          a.citations.length ? [h("h3", { style: { marginTop: "14px" } }, "Sources"), h("ol", a.citations.map((c) => h("li", link(c.url, c.title || c.url))))] : h("p.sub.small", { style: { marginTop: "12px" } }, "No sources listed."),
          h("button.plain", { onclick: act(async () => { if (confirm("Delete this answer?")) { await api("DELETE", `projects/${p.id}/answers/${a.id}`); await route(); } }) }, "Delete answer"))))) : h("div.empty", h("p", "No answers match."), h("a.btn", { href: "#/test" }, "Run a prompt test"))];
  },

  sources() {
    const p = D.project, list = D.insight.sources;
    return [head("Cited sites", "Where AI tools get their answers. Sites that cite competitors but not you are the best places to earn a mention.", h("a.btn", { href: `/api/projects/${p.id}/export/sources.csv` }, "Export CSV")), sample(), filters(),
      list.length ? h("div.card", table(["Site", "Belongs to", ">Answers citing it", ">Leave you out", "Pages"], list.slice(0, 200).map((x) => [
        h("a", { href: "#/answers", onclick: () => { Object.assign(A, { host: x.host, prompt: "", show: "", run: "" }); } }, x.host), x.owner === "you" ? h("span.tag.you", "You") : x.owner || "Other", `${x.answers} (${pct(x.share)})`, x.gap || "–", h("details", h("summary", plural(x.urls.length, "page")), x.urls.map((u) => h("div.small", link(u))))]))) : h("div.empty", h("p", "No cited sites yet. LLMs with web search list their sources; the others answer from memory."))];
  },

  website() {
    const p = D.project, a = D.audit;
    if (!a) return [head("Website audit"), h("div.empty", h("p", "Reads your pages the way an AI crawler does, without running JavaScript, and lists what stops them from being found, understood and quoted."), h("button.main", { onclick: auditDialog }, "Audit website"))];
    const purpose = { search: "Search: decides if you can be cited", user: "Opens pages for a user", training: "Training data" };
    const hist = D.audits.filter((x) => x.url === a.url);
    return [head("Website audit", `${a.url}, ${plural(a.pages.length, "page")}, ${when(a.at)}`, h("a.btn", { href: `/api/projects/${p.id}/export/audit.csv` }, "Export CSV"), h("button.main", { onclick: auditDialog }, "New audit")), sample(),
      a.notes.map((n) => h("div.note", h("p", n))),
      h("div.card", h("div.figs", h("div.fig", h("span.lab", "Overall"), h("b", a.score), h("span", hist.length > 1 ? `was ${hist[hist.length - 2].score} on ${day(hist[hist.length - 2].at)}` : "out of 100")), Object.entries({ Access: "can crawlers get in", Structure: "can answers be lifted out", Evidence: "is there something to quote", Identity: "is it clear who you are" }).filter(([k]) => k in a.categories).map(([k, t]) => h("div.fig", h("span.lab", k), h("b", a.categories[k]), h("span", t)))),
        h("p.sub.small", { style: { margin: "16px 0 0" } }, "The score is Nico's own checklist. AI companies do not publish how they pick sources, so use it to find problems, not to predict rankings. Hover over a check's basis to see how well supported it is.")),
      h("div.card", h("h2", "AI crawlers"), h("p.sub.small", "From robots.txt, for the homepage. Blocking training crawlers is your choice and does not lower the score."), table(["Crawler", "Company", "Purpose", "Homepage"], a.bots.map((b) => [h("span", { title: b.note }, b.token), b.owner, purpose[b.purpose], b.allowed ? h("span.tag.pass", "✓ Allowed") : h(b.purpose === "training" ? "span.tag" : "span.tag.fail", b.purpose === "training" ? "Blocked" : "✕ Blocked")]))),
      h("div.card", h("h2", "Whole site"), byStatus(a.site).map(checkRow)),
      h("div.card", h("h2", "Pages"), h("p.sub.small", `Lowest score first.${a.skipped ? ` ${plural(a.skipped, "page")} skipped because robots.txt asks crawlers to stay out.` : ""}`), a.pages.map((g) => h("details", h("summary", h("span.row", h("b.num", { style: { width: "34px" } }, g.score), h("span.grow", g.title || g.url, h("div.sub.small", g.url)), h("span.tag", `${g.checks.filter((c) => c.status === "fail").length} fail`))), h("div.inner", h("p.small", link(g.url, "Open page")), byStatus(g.checks.filter((c) => c.status !== "na")).map(checkRow)))))];
  },

  project() {
    const p = D.project;
    return [head("Project settings"), h("div.card", projectForm(p, async (b) => { await api("PUT", "projects/" + p.id, b); await refresh(); await route(); toast("Saved. Past answers are analysed again with the new names."); })),
      h("div.card", h("h2", "Take your data with you"), h("p", "The backup holds this project's prompts, answers and audits. It never contains API keys."), h("div.row", h("a.btn", { href: `/api/projects/${p.id}/export/backup.json` }, "Download backup"), h("a.btn", { href: `/api/projects/${p.id}/export/report.html?download=1` }, "Download report"), importButton())),
      h("div.card", h("h2", "Delete project"), h("p", "Removes its folder from this computer. This cannot be undone."), h("button", { onclick: act(async () => { if (confirm(`Delete ${p.brand.name} and all its answers and audits?`)) { await api("DELETE", "projects/" + p.id); localStorage.removeItem("project"); await refresh(); go("overview"); } }) }, "Delete project"))];
  },

  check() {
    const out = h("div");
    const f = h("form.card", { onsubmit: act(async () => {
      const v = (n) => $(`[name=${n}]`, f).value.trim();
      if (!v("text") && !v("url")) throw new Error("Paste a draft or enter an address");
      const r = await api("POST", "check", { text: v("text"), url: v("url"), question: v("q") });
      out.replaceChildren(h("div.card", h("div.figs", h("div.fig", h("span.lab", "Score"), h("b", r.score), h("span", "out of 100")), h("div.fig", h("span.lab", "Words"), h("b", r.words)))),
        r.question ? h("div.card", h("h2", "Best answer to the question"), r.best.length ? [h("p.sub.small", `The passage that matches the question best. It contains ${r.best[0].match}% of the question's key words.`), h("p", r.best[0].heading ? h("b", r.best[0].heading + " ") : "", r.best[0].text)] : h("p", "No passage touches the question."), r.missing.length ? h("p", "Words from the question that never appear: ", h("b", r.missing.join(", "))) : "") : "",
        h("div.card", h("h2", "Checks"), byStatus(r.checks).map(checkRow)));
    }) }, h("label", "Question the page should answer", h("input", { name: "q", placeholder: "How do I send an invoice reminder?" })), h("label", "Draft", h("small", "Plain text or Markdown. Stays on this computer."), h("textarea", { name: "text", rows: 10 })), h("label", "Or a live page", h("input", { name: "url", placeholder: "https://example.com/page" })), h("button.main", "Check"));
    return [head("Content checker", "Test a draft before you publish it."), f, out];
  },

  logs() {
    const out = h("div");
    const inp = h("input", { type: "file", onchange: async () => {
      if (!inp.files[0]) return;
      out.replaceChildren(h("p", "Reading the file…"));
      try {
        const r = await api("POST", "logs", undefined, inp.files[0]), hits = r.bots.reduce((a, b) => a + b.hits, 0), refs = r.referrers.reduce((a, b) => a + b.n, 0);
        const counts = (t, l, sub) => (l.length ? h("div.card", h("h2", t), sub ? h("p.sub.small", sub) : "", table([t.includes("send") ? "From" : "Page", ">Count"], l.map((x) => [x.name, x.n]))) : "");
        out.replaceChildren(h("div.card", h("div.figs", h("div.fig", h("span.lab", "AI crawler requests"), h("b", hits.toLocaleString()), h("span", `in ${r.lines.toLocaleString()} lines`)), h("div.fig", h("span.lab", "Visits from AI tools"), h("b", refs.toLocaleString()), h("span", "people who followed a link")), r.unread ? h("div.fig", h("span.lab", "Unreadable lines"), h("b", r.unread.toLocaleString())) : "")),
          hits && r.days.length ? h("div.card", h("h2", "Crawler requests per day"), columnChart(r.days, "bots", "Crawler requests")) : "",
          r.bots.length ? h("div.card", h("h2", "Crawlers"), h("p.sub.small", "Anyone can pretend to be a crawler, so treat these as claims unless your firewall verified them."), table(["Crawler", "Company", "Purpose", ">Requests", ">Errors", "Last seen"], r.bots.map((b) => [b.token, b.owner, b.note, b.hits, b.errors || "–", b.last]))) : "",
          h("div.two", counts("Pages crawlers read most", r.pages), counts("Pages that failed for crawlers", r.broken, "Fix or redirect these.")), h("div.two", counts("Tools that send visitors", r.referrers), counts("Where those visitors land", r.landing)));
      } catch (e) { out.replaceChildren(h("div.note.bad", h("p", e.message))); }
    } });
    return [head("Server log reader", "Shows which AI crawlers really visit and which AI tools send you people."), h("div.card", h("label", "Access log", h("small", "Apache, nginx, Caddy or JSON lines, plain or .gz. It is read on this computer and not saved. Visitor addresses are ignored."), inp)), out];
  },

  build() {
    const p = project(), dom = p && p.brand.domains[0] ? "https://" + p.brand.domains[0] : "https://example.com";
    const rOut = h("div"), lOut = h("div"), sOut = h("div"), sForm = h("div");
    const robots = () => {
      const pick = (n) => $(`[name=${n}]`, rf).checked, bots = S.bots.filter((b) => (b.purpose === "training" ? !pick("training") : !pick("search")));
      const allow = S.bots.filter((b) => !bots.includes(b) && b.token !== "Googlebot" && b.token !== "Bingbot");
      const off = lines($("[name=private]", rf).value), rules = off.map((x) => "Disallow: " + x).join("\n") || "Disallow:";
      const t = [allow.length ? "# AI crawlers that may visit\n" + allow.map((b) => "User-agent: " + b.token).join("\n") + "\n" + rules : "", bots.length ? "# AI crawlers that may not visit\n" + bots.map((b) => "User-agent: " + b.token).join("\n") + "\nDisallow: /" : "", "# Everyone else\nUser-agent: *\n" + rules, "Sitemap: " + $("[name=sm]", rf).value].filter(Boolean).join("\n\n") + "\n";
      rOut.replaceChildren(output("robots.txt", t));
    };
    const rf = h("form", { oninput: () => robots(), onsubmit: (e) => e.preventDefault() }, h("div", h("label.in", h("input", { type: "checkbox", name: "search", checked: true }), "Allow AI search and user requests (needed to be cited)")), h("div", { style: { margin: "6px 0 12px" } }, h("label.in", h("input", { type: "checkbox", name: "training", checked: true }), "Allow AI training")), h("label", "Folders nobody should crawl, one per line", h("textarea", { name: "private", placeholder: "/admin/" })), h("label", "Sitemap address", h("input", { name: "sm", value: dom + "/sitemap.xml" })));
    robots();
    const TYPES = { Organization: [["name", "Name"], ["url", "Website"], ["logo", "Logo address"], ["description", "Description"], ["sameAs", "Official profiles, one per line", 1]], Article: [["headline", "Headline"], ["author", "Author name"], ["datePublished", "Published (YYYY-MM-DD)"], ["dateModified", "Updated (YYYY-MM-DD)"], ["image", "Image address"]], FAQPage: [["faq", "Question on one line, its answer on the next, then a blank line", 1]], Product: [["name", "Name"], ["description", "Description"], ["brand", "Brand"], ["price", "Price, numbers only"], ["priceCurrency", "Currency code"], ["url", "Page address"]], LocalBusiness: [["name", "Name"], ["url", "Website"], ["telephone", "Telephone"], ["streetAddress", "Street"], ["addressLocality", "City"], ["postalCode", "Postcode"], ["addressCountry", "Country code"]] };
    const schema = (type) => {
      const vals = {}, f = h("form", { onsubmit: (e) => e.preventDefault(), oninput: (e) => { vals[e.target.name] = e.target.value.trim(); draw(); } }, TYPES[type].map(([k, t, many]) => h("label", t, h(many ? "textarea" : "input", { name: k }))));
      const draw = () => {
        const o = { "@context": "https://schema.org", "@type": type };
        for (const [k, v] of Object.entries(vals)) {
          if (!v) continue;
          if (k === "sameAs") o.sameAs = lines(v);
          else if (k === "author") o.author = { "@type": "Person", name: v };
          else if (k === "brand") o.brand = { "@type": "Brand", name: v };
          else if (k === "price" || k === "priceCurrency") o.offers = { "@type": "Offer", ...o.offers, [k]: v };
          else if (["streetAddress", "addressLocality", "postalCode", "addressCountry"].includes(k)) o.address = { "@type": "PostalAddress", ...o.address, [k]: v };
          else if (k === "faq") o.mainEntity = v.split(/\n\s*\n/).map((b) => lines(b)).filter((b) => b.length > 1).map(([q, ...a]) => ({ "@type": "Question", name: q, acceptedAnswer: { "@type": "Answer", text: a.join(" ") } }));
          else o[k] = v;
        }
        sOut.replaceChildren(output("schema.html", '<script type="application/ld+json">\n' + JSON.stringify(o, null, 2).replace(/</g, "\\u003c") + "\n</script>"));
      };
      sForm.replaceChildren(f);
      draw();
    };
    schema("Organization");
    const llms = async () => {
      if (!p) return;
      const d = await api("GET", `projects/${p.id}/insight`), a = d.audit;
      if (!a) { lOut.replaceChildren(h("p", "Run a website audit first. The file is built from the pages it finds.")); return; }
      const home = a.pages.find((x) => { try { return new URL(x.url).pathname === "/"; } catch { return false; } }), clean = (t) => t.replace(/[\[\]\n]/g, " ").trim();
      lOut.replaceChildren(output("llms.txt", `# ${p.brand.name}\n\n${home && home.description ? "> " + clean(home.description) + "\n\n" : ""}## Pages\n\n` + a.pages.filter((x) => x.status === 200 && x !== home && x.title && !x.checks.some((c) => c.id === "index" && c.status === "fail")).sort((x, y) => y.score - x.score).slice(0, 60).map((x) => `- [${clean(x.title)}](${x.url})${x.description ? ": " + clean(x.description) : ""}`).join("\n") + "\n"));
    };
    llms().catch((e) => lOut.replaceChildren(h("p", e.message)));
    return [head("File builders", "Ready-made files for your website. Check them before you publish."), h("div.card", h("h2", "robots.txt"), h("p.sub", "Tells crawlers where they may go. Merge this with any rules you already have."), rf, rOut),
      h("div.card", h("h2", "Structured data"), h("p.sub", "Paste into the head of the matching page. Only describe what visitors can see there."), h("label", "Type", h("select", { onchange: (e) => schema(e.target.value) }, Object.keys(TYPES).map((t) => h("option", t)))), sForm, sOut),
      h("div.card", h("h2", "llms.txt"), h("p.sub", "A summary of your site for AI tools. It is optional: no major AI company has confirmed using it."), p ? lOut : h("p", "Create a project first."))];
  },

  llms() {
    const get = { chatgpt: "https://platform.openai.com/api-keys", gemini: "https://aistudio.google.com/apikey", perplexity: "https://www.perplexity.ai/account/api", claude: "https://platform.claude.com/settings/keys", grok: "https://console.x.ai", deepseek: "https://platform.deepseek.com/api_keys", mistral: "https://console.mistral.ai/api-keys", ollama: "https://ollama.com/download" };
    return [head("LLMs", "Connect the ones you want to test. You use your own keys and pay each provider directly."),
      h("div.note", h("p", "Keys are saved unencrypted in a file only your user account can read, inside ", h("b", S.dataDir), ". Prompts go out exactly as written, without your brand or project name added.")),
      S.engines.map((e) => {
        const local = e.kind === "ollama" || e.kind === "compatible", dl = h("datalist", { id: "m-" + e.id });
        const save = async (key) => {
          const v = (n) => ($(`[name=${n}]`, f) || { value: "" }).value.trim();
          key = key === undefined ? v("key") || undefined : key;
          S = await api("PUT", "engines/" + e.id, { model: v("model"), baseUrl: v("base"), key });
        };
        const f = h("form.card", { onsubmit: act(async () => { await save(); await route(); toast(e.label + " saved"); }) },
          h("div.row", { style: { marginBottom: "10px" } }, h("h2", e.label), e.ready ? h("span.tag.pass", "✓ Connected") : ""),
          e.kind === "ollama" ? h("p.sub", "Free and fully private: the model runs on this computer.") : e.kind === "compatible" ? h("p.sub", "Any service with an OpenAI-style address, such as OpenRouter, LM Studio or vLLM.") : "",
          SEARCHES.has(e.id) ? "" : h("p.sub", "Answers from memory, without web search, so it usually lists no sources."),
          local ? h("label", "Address", h("small", "Changing it clears the saved key."), h("input", { name: "base", value: e.baseUrl, placeholder: "https://openrouter.ai/api/v1" })) : "",
          h("label", e.kind === "ollama" ? "Key (rarely needed)" : "API key", h("input", { name: "key", type: "password", autocomplete: "off", placeholder: e.hasKey ? "Saved. Type to replace it" : "" })),
          h("label", "Model", h("input", { name: "model", value: e.model, list: "m-" + e.id }), dl),
          h("div.row", h("button.main", "Save"), h("button", { type: "button", onclick: act(async () => { await save(); const r = await api("POST", `engines/${e.id}/models`); dl.replaceChildren(...r.models.map((m) => h("option", { value: m }))); toast(`Connected. ${plural(r.models.length, "model")} to choose from in the Model box.`); }) }, "Test and load models"),
            e.hasKey ? h("button", { type: "button", onclick: act(async () => { await save(""); await route(); }) }, "Remove key") : "", get[e.id] ? link(get[e.id], e.kind === "ollama" ? "Get Ollama" : "Get a key") : ""));
        return f;
      })];
  },

  async network() {
    const l = await api("GET", "network"), hosts = {};
    for (const x of l) { const k = x.purpose + "\n" + x.host; hosts[k] = (hosts[k] || 0) + 1; }
    return [head("Network log", "Every request Nico has sent, newest first. If it is not here, Nico did not send it.", l.length ? h("button", { onclick: act(async () => { await api("DELETE", "network"); await route(); }) }, "Clear") : ""),
      l.length ? [h("div.card", h("h2", "By destination"), table(["Purpose", "Host", ">Requests"], Object.entries(hosts).sort((a, b) => b[1] - a[1]).map(([k, n]) => [...k.split("\n"), n]))), h("div.card", h("h2", "Requests"), table(["Time", "Purpose", "Address", ">Sent", "Result"], l.slice(0, 300).map((x) => [when(x.at), x.purpose, `${x.method} ${x.host}${x.path}`, x.sent ? x.sent.toLocaleString() + " B" : "–", x.error || x.status])))] : h("div.empty", h("p", "Nothing has been sent."))];
  },
};
const A = { prompt: "", show: "", host: "", run: "" };
const T = { run: "", skip: new Set(), off: new Set(), samples: 1 }; // choices on the prompt test page
const SEARCHES = new Set(["chatgpt", "gemini", "perplexity", "claude", "grok"]);

async function savePrompts(p, prompts, extra) {
  await api("PUT", "projects/" + p.id, { ...p, ...extra, prompts });
  await refresh();
  await route();
}

// Darker blue means a better score. The number is always printed too.
const cell = (v, sub, onclick) => h("a.cell", { href: "#/answers", onclick, style: { background: `color-mix(in srgb, var(--sky2) ${Math.round(v * 0.85)}%, var(--bg))`, color: "inherit", textDecoration: "none" } }, Math.round(v), h("small", sub));

function testResult(p, all, run, i) {
  const place = i.brands.findIndex((b) => b.you) + 1, prev = all[all.indexOf(run) + 1];
  const bar = (name, v, you) => h("div.barrow", h("span", you ? h("b", name) : name), h("div.t", h(you ? "div.bar.you" : "div.bar", { style: { width: v + "%" } })), h("b.num", Math.round(v)));
  const llms = i.engines.slice().sort((a, b) => b.score - a.score), rows = i.prompts.filter((q) => q.visible.n);
  const show = (f) => () => { F.days = ""; F.engine = ""; Object.assign(A, { host: "", show: "", prompt: "", run: run.id }, f); };
  const file = (name) => `/api/projects/${p.id}/export/${name}?run=${run.id}`;
  return h("div.card", h("div.head", h("div", h("h2", "Result"), h("select", { "aria-label": "Test", style: { maxWidth: "340px" }, onchange: (e) => { T.run = e.target.value; route(); } }, all.map((r) => h("option", { value: r.id, selected: r.id === run.id }, `${when(r.at)}: score ${Math.round(r.score)}, ${plural(r.answers, "answer")}`)))),
    h("div.row", h("a.btn", { href: file("report.html"), target: "_blank" }, "Report"), h("a.btn", { href: file("scores.csv") }, "Export scores"))),
    i.answers ? [h("div.score", h("b", Math.round(i.score)), h("span", "out of 100")),
      h("p", { style: { marginTop: "8px" } }, `${p.brand.name} is named in ${i.visible.hits} of ${i.visible.n} answers. `, i.brands.length > 1 ? `By score it ranks ${place} of ${i.brands.length} brands. ` : "", prev ? `The test before scored ${Math.round(prev.score)}.` : ""),
      h("div.two", { style: { marginTop: "20px" } }, h("div", h("h3", "Your score on each LLM"), llms.map((e) => bar(engineName(e.engine), e.score, true))), h("div", h("h3", "You and your competitors"), i.brands.map((b) => bar(b.name, b.score, b.you)), p.competitors.length ? "" : h("p.small", h("a", { href: "#/project" }, "Add competitors"), " to compare.")))]
      : h("p", "Every prompt in this test names your brand, so there is no score. Add prompts that leave your name out."),
    h("h3", { style: { marginTop: "18px" } }, "Every prompt on every LLM"), h("p.sub.small", "The large figure is the score, the small one how often you were named. Select a cell to read the answers."),
    h("div.matrix", table(["Prompt", "All", ...llms.map((e) => engineName(e.engine).replace(/ \(.*/, ""))], rows.map((q) => [h("span", q.text, q.branded ? h("div.sub.small", "Names you, so it does not count toward the score") : ""), cell(q.score, `${q.visible.hits}/${q.visible.n}`, show({ prompt: q.id })),
      ...llms.map((e) => { const c = q.engines[e.engine]; return c ? cell(c.score, `${c.hits}/${c.n}`, () => { show({ prompt: q.id })(); F.engine = e.engine; }) : "–"; })]))),
    h("details", h("summary", "How the score works"), h("p", "Each answer earns up to 100 points: 50 for naming you, up to 30 for naming you before competitors (30 for first, 20 for second, 10 for third, 5 after that) and 20 for citing your website. If an answer lists no sources, or you track no competitors, that part is left out and the rest is scaled up to 100. The score is the average over all answers."),
      h("p", "It is Nico's own formula, meant for comparing LLMs, brands and dates. LLMs answer differently each time, so run each prompt 3 or more times before you trust a small change.")));
}

function testSetup(p) {
  const picks = h("div.pick", p.prompts.map((q) => h("label.in", h("input", { type: "checkbox", name: "p", value: q.id, checked: !T.skip.has(q.id) }), h("span.grow", q.text), h("button.plain", { type: "button", "aria-label": "Options for: " + q.text, onclick: () => promptDialog(q) }, "Options"))));
  const ticked = (n) => [...f.querySelectorAll(`[name=${n}]:checked`)].map((x) => x.value);
  const count = h("p"), go = h("button.main", "Run test");
  const sum = () => {
    const boxes = (n, set) => f.querySelectorAll(`[name=${n}]`).forEach((x) => (x.checked || x.disabled ? set.delete(x.value) : set.add(x.value)));
    boxes("p", T.skip); boxes("e", T.off);
    T.samples = +$("[name=s]", f).value;
    const n = ticked("p").length, m = ticked("e").length;
    go.disabled = !(n && m);
    count.textContent = n && m ? `${plural(n, "prompt")} × ${plural(m, "LLM")} × ${plural(T.samples, "time")} = ${plural(n * m * T.samples, "request")}. Each provider bills your account; local models are free.` : n ? "Connect or tick at least one LLM." : "Add or tick at least one prompt.";
  };
  const f = h("form.card", { onchange: () => sum(), onsubmit: act(async () => { watch(await api("POST", `projects/${p.id}/run`, { prompts: ticked("p"), engines: ticked("e"), samples: T.samples })); scrollTo(0, 0); }) },
    h("h2", "New test"),
    h("fieldset", { style: { marginTop: "14px" } }, h("legend", "1. Your prompts"), p.prompts.length ? picks : h("p.sub", "None yet. Add suggested prompts or write your own below."), promptAdder(p)),
    h("fieldset", h("legend", "2. LLMs"), h("div.pick", S.engines.map((e) => h("label.in", h("input", { type: "checkbox", name: "e", value: e.id, disabled: !e.ready, checked: e.ready && !T.off.has(e.id) }), h("span.grow", e.label, e.ready ? h("span.sub.small", " " + e.model) : ""), e.ready ? "" : h("a.small", { href: "#/llms" }, "Connect"))))),
    h("fieldset", h("legend", "3. Times to run each prompt"), h("p.sub.small", "Three or more gives a steadier score."), h("select", { name: "s", "aria-label": "Times to run each prompt", style: { width: "auto" } }, [1, 2, 3, 5, 10].map((x) => h("option", { value: x, selected: x === T.samples }, x)))),
    count, go);
  sum();
  return f;
}

function promptAdder(p) {
  const list = h("div"), own = h("textarea", { "aria-label": "Your own prompts, one per line", placeholder: "One per line, the way a customer would ask, without your brand name" }), offer = h("input", { value: p.offer, "aria-label": "What you sell", placeholder: "What you sell" });
  const pick = industrySelect(p.industry, { "aria-label": "Industry" });
  const draw = () => {
    const mine = { ...p, industry: pick.value, offer: offer.value.trim() }, ideas = suggestions(mine);
    offer.placeholder = "What you sell, such as " + (INDUSTRIES[pick.value] || INDUSTRIES.software)[1];
    list.replaceChildren(ideas.length ? h("div", h("div.pick", ideas.map((q, n) => h("label.in", h("input", { type: "checkbox", checked: true, "data-n": n }), h("span.grow", q.text)))),
      h("button", { type: "button", onclick: act(() => savePrompts(p, [...p.prompts, ...[...list.querySelectorAll("input:checked")].map((x) => ideas[x.dataset.n])], { industry: mine.industry, offer: mine.offer })) }, "Add ticked prompts")) : h("p.sub", mine.industry || mine.offer ? "You have added every suggestion for this industry." : "Choose an industry to see suggestions."));
  };
  pick.addEventListener("change", draw);
  offer.addEventListener("input", draw);
  draw();
  return [h("details", { open: !p.prompts.length }, h("summary", h("b", "Suggested prompts for your industry")), h("div.inner", h("div.row", pick, offer), list)),
    h("details", { open: !p.prompts.length }, h("summary", h("b", "Write your own")), h("div.inner", own, h("button", { type: "button", style: { marginTop: "8px" }, onclick: act(async () => { if (!own.value.trim()) throw new Error("Write at least one prompt"); await savePrompts(p, [...p.prompts, ...lines(own.value).map((text) => ({ text, tag: "" }))]); }) }, "Add my prompts")))];
}

const actionRow = (a) => h("details", h("summary", h("span.row", h("span.tag." + a.priority, a.priority), h("span.grow", h("b", a.title)), h("span.sub.small", a.area))),
  h("div.inner", h("p", a.why), h("p", a.fix), h("p.sub.small", `Basis: ${a.basis}. ${BASIS[a.basis]}.`), a.where.length ? h("details", h("summary", `Where (${a.where.length})`), h("ul", a.where.slice(0, 100).map((w) => h("li.small", link(w))))) : ""));

function promptDialog(q) {
  const p = D.project;
  const d = modal(q.text, h("div.row", { style: { marginBottom: "18px" } }, h("button", { onclick: act(async () => { if (confirm("Remove this prompt? Its saved answers stay in the totals.")) { d.close(); await savePrompts(p, p.prompts.filter((x) => x.id !== q.id)); } }) }, "Remove prompt")),
    h("h3", "Paste an answer"), h("p.sub.small", "Run it in the app yourself, then paste the reply. No key needed. Pasted answers count in the overview, not in a test score."),
    h("form", { onsubmit: act(async () => { await api("POST", `projects/${p.id}/answers`, { promptId: q.id, engine: $("select", d).value, text: $("[name=t]", d).value, sources: $("[name=s]", d).value }); d.close(); await route(); toast("Answer saved"); }) },
      h("label", "Where it came from", h("select", Object.entries(PASTED).map(([v, t]) => h("option", { value: v }, t)))), h("label", "Answer", h("textarea", { name: "t", rows: 7, required: true })), h("label", "Source links (optional)", h("textarea", { name: "s" })), h("button.main", "Save answer")));
}

// rich shows **bold** and highlights tracked brands, building text nodes only.
function rich(text, names) {
  const esc = names.filter(Boolean).sort((a, b) => b.length - a.length).map((n) => n.replace(/[.*+?^${}()|[\]\\]/g, "\\$&"));
  const re = esc.length ? new RegExp("(?<![\\p{L}\\p{N}])(" + esc.join("|") + ")(?![\\p{L}\\p{N}])", "giu") : null;
  const hl = (t) => (re ? t.split(re).map((x, i) => (i % 2 ? h("mark", x) : x)) : [t]);
  return text.split(/\*\*(.+?)\*\*/g).map((x, i) => (i % 2 ? h("b", hl(x)) : hl(x)));
}

addEventListener("hashchange", () => { route(); scrollTo(0, 0); });
refresh().then(route).catch((e) => main.replaceChildren(h("div.note.bad", h("p", "Nico is not answering. Is it still running? " + e.message))));
