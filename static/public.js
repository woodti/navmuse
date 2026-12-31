const q = document.querySelector("#q"), chips = [...document.querySelectorAll("[data-tag]")], none = document.querySelector("#none");
const cards = [...document.querySelectorAll(".cards li")].map((el) => ({ el, text: (el.textContent + el.dataset.tags).toLowerCase(), tags: el.dataset.tags }));
let tag = "";
function filter() {
  const words = q.value.toLowerCase().split(/\s+/).filter(Boolean);
  let shown = 0;
  for (const c of cards) {
    const ok = (!tag || c.tags.includes(`|${tag}|`)) && words.every((w) => c.text.includes(w));
    c.el.hidden = !ok;
    shown += ok;
  }
  for (const g of document.querySelectorAll(".group")) g.hidden = !g.querySelector("li:not([hidden])");
  none.hidden = shown > 0;
}
q.addEventListener("input", filter);
if (q.value) filter(); // typed before this script loaded, or restored by the browser
for (const b of chips)
  b.addEventListener("click", () => {
    tag = tag === b.dataset.tag ? "" : b.dataset.tag;
    chips.forEach((c) => c.setAttribute("aria-pressed", String(c.dataset.tag === tag)));
    filter();
  });
// The layout is this visitor's own preference; storage may be unavailable.
const list = document.querySelector("#list"), views = [...document.querySelectorAll("[data-view]")];
function layout(v) {
  if (!views.some((b) => b.dataset.view === v)) return;
  list.dataset.layout = v;
  views.forEach((b) => b.setAttribute("aria-pressed", String(b.dataset.view === v)));
}
try { layout(localStorage.getItem("layout")); } catch {}
for (const b of views)
  b.addEventListener("click", () => {
    layout(b.dataset.view);
    try { localStorage.setItem("layout", b.dataset.view); } catch {}
  });
document.addEventListener("keydown", (e) => {
  if (e.key === "/" && !e.target.closest("input,textarea")) { e.preventDefault(); q.focus(); }
});
for (const b of document.querySelectorAll("[data-open]")) b.addEventListener("click", () => document.getElementById(b.dataset.open).showModal());
for (const d of document.querySelectorAll("dialog")) {
  const form = d.querySelector("form"), msg = d.querySelector(".msg"), send = form.querySelector(".primary");
  d.querySelector("[data-close]").addEventListener("click", () => d.close());
  form.addEventListener("submit", async (e) => {
    e.preventDefault();
    send.disabled = true;
    msg.textContent = "";
    try {
      const r = await fetch(`/api/public/${document.body.dataset.slug}/${d.id}`, { method: "POST", headers: { "Content-Type": "application/json" }, body: JSON.stringify(Object.fromEntries(new FormData(form))) });
      if (!r.ok) throw new Error((await r.json()).error);
      form.reset();
      msg.textContent = "已提交，谢谢。";
    } catch (err) {
      msg.textContent = err.message || "网络不通，稍后再试";
    }
    send.disabled = false;
  });
}
// Likes, clicks and heat order. The server counts each visitor once; this only remembers which hearts to fill.
const slug = document.body.dataset.slug, preview = "preview" in document.body.dataset, key = "likes:" + slug;
const post = (what, body) => fetch(`/api/public/${slug}/${what}`, { method: "POST", headers: { "Content-Type": "application/json" }, body: JSON.stringify(body), keepalive: true });
let liked = new Set();
try { liked = new Set(JSON.parse(localStorage.getItem(key)) ?? []); } catch {}
const hot = document.querySelector("#hot"), order = new Map();
for (const li of document.querySelectorAll(".cards li")) {
  order.set(li, order.size);
  const id = li.dataset.id, b = li.querySelector(".like"), num = b.querySelector("b");
  b.setAttribute("aria-pressed", String(liked.has(id)));
  li.querySelector("a").addEventListener("click", () => { if (!preview) post("click", { Item: id }).catch(() => {}); });
  b.addEventListener("click", async () => {
    if (preview) return;
    const on = !liked.has(id);
    b.disabled = true;
    try {
      const r = await post("like", { Item: id, On: on });
      if (!r.ok) throw 0;
      num.textContent = (await r.json()).likes || "";
      on ? liked.add(id) : liked.delete(id);
      b.setAttribute("aria-pressed", String(on));
      try { localStorage.setItem(key, JSON.stringify([...liked])); } catch {}
    } catch {}
    b.disabled = false;
  });
}
hot.addEventListener("click", () => {
  const on = hot.getAttribute("aria-pressed") !== "true";
  hot.setAttribute("aria-pressed", String(on));
  for (const ul of document.querySelectorAll(".cards")) ul.append(...[...ul.children].sort((a, b) => (on && b.dataset.heat - a.dataset.heat) || order.get(a) - order.get(b)));
});
