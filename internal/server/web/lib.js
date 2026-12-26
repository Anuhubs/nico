"use strict";
// Small helpers. Text is always inserted as text, never as HTML, because pages
// and AI answers shown here come from strangers.
const $ = (s, r = document) => r.querySelector(s);
const SVG = "http://www.w3.org/2000/svg";
function put(el, kids) {
  for (const k of kids.flat(9)) if (k !== null && k !== undefined && k !== false) el.append(k.nodeType ? k : String(k));
  return el;
}
function h(tag, props, ...kids) {
  const [name, ...cls] = tag.split(".");
  const el = document.createElement(name || "div");
  if (cls.length) el.className = cls.join(" ");
  if (props !== null && props !== undefined && (props.nodeType || typeof props !== "object" || Array.isArray(props))) { kids.unshift(props); props = null; }
  for (const [k, v] of Object.entries(props || {})) {
    if (v === undefined || v === null || v === false) continue;
    if (k.startsWith("on")) el.addEventListener(k.slice(2), v);
    else if (k === "style") Object.assign(el.style, v);
    else if (k === "value" || k === "checked" || k === "selected") el[k] = v;
    else el.setAttribute(k, v === true ? "" : v);
  }
  return put(el, kids);
}
function s(tag, props, ...kids) {
  const el = document.createElementNS(SVG, tag);
  for (const [k, v] of Object.entries(props || {})) el.setAttribute(k, v);
  return put(el, kids);
}
async function api(method, path, body, raw) {
  const r = await fetch("/api/" + path, { method, headers: { "X-GeoKeep": "1" }, body: raw || (body === undefined ? undefined : JSON.stringify(body)) });
  let v = null;
  try { v = await r.json(); } catch { /* not JSON */ }
  if (!r.ok) throw new Error((v && v.error) || "Request failed with status " + r.status);
  return v;
}
let toastT;
function toast(msg) {
  const t = $("#toast");
  t.textContent = msg;
  t.className = "on";
  clearTimeout(toastT);
  toastT = setTimeout(() => (t.className = ""), 6000);
}
// act wraps a click handler: disables the button while busy and shows errors.
const act = (fn) => async (e) => {
  const b = e.currentTarget;
  if (e.type === "submit") e.preventDefault();
  const btn = e.type === "submit" ? $("button.main", b) : b;
  if (btn) btn.disabled = true;
  try { await fn(e); } catch (x) { toast(x.message); } finally { if (btn) btn.disabled = false; }
};
const pct = (n) => Math.round(n) + "%";
const plural = (n, one, many) => n + " " + (n === 1 ? one : many || one + "s");
const day = (d) => new Date(d).toLocaleDateString(undefined, { day: "numeric", month: "short", year: "numeric" });
const when = (d) => new Date(d).toLocaleString(undefined, { day: "numeric", month: "short", hour: "2-digit", minute: "2-digit" });
const lines = (t) => t.split("\n").map((x) => x.trim()).filter(Boolean);
const link = (u, text) => (/^https?:\/\//i.test(u) ? h("a", { href: u, target: "_blank", rel: "noopener noreferrer" }, text || u) : text || u);
function table(head, rows) {
  return h("div.scroll", h("table", h("thead", h("tr", head.map((c) => h(c[0] === ">" ? "th.r" : "th", { scope: "col" }, c.replace(/^>/, ""))))),
    h("tbody", rows.map((r) => h("tr", r.map((c, i) => h(head[i][0] === ">" ? "td.r" : "td", c)))))));
}
function modal(title, ...kids) {
  const d = h("dialog", { "aria-label": title }, h("div.head", h("h2", title), h("button.plain", { type: "button", onclick: () => d.close() }, "Close")), kids);
  d.addEventListener("close", () => d.remove());
  document.body.append(d);
  d.showModal();
  return d;
}
function download(name, text) {
  const a = h("a", { href: URL.createObjectURL(new Blob([text], { type: "text/plain" })), download: name });
  a.click();
  setTimeout(() => URL.revokeObjectURL(a.href), 1000);
}
function output(name, text) {
  return h("div", h("pre", { tabindex: "0" }, text), h("div.row", h("button", { onclick: act(async () => { await navigator.clipboard.writeText(text); toast("Copied"); }) }, "Copy"), h("button", { onclick: () => download(name, text) }, "Download " + name)));
}

// Line chart: your brand in colour with its likely range, competitors in grey.
function trendChart(trend, you, others) {
  const W = Math.max(300, Math.min(760, main.clientWidth - 60)), H = 250, L = 38, R = 104, T = 10, B = 26;
  const x = (i) => L + (trend.length === 1 ? 0 : (i / (trend.length - 1)) * (W - L - R));
  const y = (v) => T + (1 - v / 100) * (H - T - B);
  const path = (get) => trend.map((p, i) => (i ? "L" : "M") + x(i).toFixed(1) + " " + y(get(p)).toFixed(1)).join("");
  const svg = s("svg", { viewBox: `0 0 ${W} ${H}`, role: "img", "aria-label": `Share of answers naming ${you} by day. The table below holds the same figures.` });
  for (const v of [0, 25, 50, 75, 100]) svg.append(s("line", { class: "grid", x1: L, x2: W - R, y1: y(v), y2: y(v) }), s("text", { x: L - 6, y: y(v) + 4, "text-anchor": "end" }, v + "%"));
  const lab = (d) => new Date(d + "T12:00").toLocaleDateString(undefined, { day: "numeric", month: "short" });
  const n = trend.length;
  for (const i of new Set([0, Math.floor((n - 1) / 2), n - 1])) svg.append(s("text", { x: x(i), y: H - 6, "text-anchor": i === 0 ? "start" : i === n - 1 ? "end" : "middle" }, lab(trend[i].day)));
  svg.append(s("path", { class: "band", d: path((p) => p.visible.high) + trend.map((p, i) => "L" + x(n - 1 - i).toFixed(1) + " " + y(trend[n - 1 - i].visible.low).toFixed(1)).join("") + "Z" }));
  const ends = [];
  for (const b of others) { svg.append(s("path", { class: "l", d: path((p) => p.brands[b] || 0) })); ends.push([y(trend[n - 1].brands[b] || 0), b, ""]); }
  svg.append(s("path", { class: "l you", d: path((p) => p.visible.pct) }));
  ends.push([y(trend[n - 1].visible.pct), you, "you"]);
  ends.sort((a, b) => a[0] - b[0]);
  let last = -99;
  const max = H - B + 4;
  for (const e of ends) last = e[0] = Math.max(e[0], last + 15);
  if (last > max) { let lim = max; for (const e of ends.slice().reverse()) { e[0] = Math.min(e[0], lim); lim = e[0] - 15; } }
  for (const [yy, name, c] of ends) svg.append(s("text", { class: c, x: W - R + 8, y: yy + 4 }, name.length > 14 ? name.slice(0, 13) + "…" : name));
  const cross = s("line", { class: "cross", y1: T, y2: H - B, visibility: "hidden" }), dot = s("circle", { class: "dot", r: 5, visibility: "hidden" });
  svg.append(cross, dot);
  const tip = h("div.tip"), box = h("div.chart", svg, tip);
  svg.addEventListener("pointermove", (e) => {
    const r = svg.getBoundingClientRect(), px = ((e.clientX - r.left) / r.width) * W;
    const i = Math.max(0, Math.min(n - 1, Math.round(((px - L) / (W - L - R)) * (n - 1)))) || 0, p = trend[i];
    for (const [k, v] of [["x1", x(i)], ["x2", x(i)], ["visibility", "visible"]]) cross.setAttribute(k, v);
    for (const [k, v] of [["cx", x(i)], ["cy", y(p.visible.pct)], ["visibility", "visible"]]) dot.setAttribute(k, v);
    tip.replaceChildren(h("b", lab(p.day)), h("div", `${you}: ${pct(p.visible.pct)} (${p.visible.hits} of ${p.visible.n})`), ...others.map((b) => h("div.sub", `${b}: ${pct(p.brands[b] || 0)}`)));
    tip.style.display = "block";
    const left = (x(i) / W) * r.width;
    tip.style.left = (left > r.width / 2 ? left - tip.offsetWidth - 12 : left + 12) + "px";
  });
  svg.addEventListener("pointerleave", () => { tip.style.display = "none"; cross.setAttribute("visibility", "hidden"); dot.setAttribute("visibility", "hidden"); });
  return box;
}
function columnChart(days, key, label) {
  const W = Math.max(300, Math.min(760, main.clientWidth - 60)), H = 170, L = 44, B = 24, T = 8, max = Math.max(1, ...days.map((d) => d[key])), bw = (W - L) / days.length;
  const svg = s("svg", { viewBox: `0 0 ${W} ${H}`, role: "img", "aria-label": label + " per day, highest " + max });
  const y = (v) => T + (1 - v / max) * (H - T - B);
  for (const v of [0, max]) svg.append(s("line", { class: "grid", x1: L, x2: W, y1: y(v), y2: y(v) }), s("text", { x: L - 6, y: y(v) + 4, "text-anchor": "end" }, v));
  days.forEach((d, i) => svg.append(s("rect", { class: "colbar", x: L + i * bw + 1, width: Math.max(1, Math.min(40, bw - 2)), y: y(d[key]), height: H - B - y(d[key]), rx: 2 }, s("title", {}, `${d.day}: ${d[key]}`))));
  svg.append(s("text", { x: L, y: H - 6 }, days[0].day), days.length > 1 ? s("text", { x: W, y: H - 6, "text-anchor": "end" }, days[days.length - 1].day) : "");
  return h("div.chart", svg);
}
