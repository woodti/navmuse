import { useCallback, useEffect, useRef, useState } from "react";
import { DndContext, KeyboardSensor, PointerSensor, closestCenter, useSensor, useSensors, type DragEndEvent } from "@dnd-kit/core";
import { SortableContext, arrayMove, sortableKeyboardCoordinates, useSortable, verticalListSortingStrategy } from "@dnd-kit/sortable";
import { CSS } from "@dnd-kit/utilities";
import { ArrowDown, ArrowUp, ExternalLink, GripVertical, Pencil, Star, Trash2 } from "lucide-react";
import { StatsView } from "./Stats";
import { ApiError, api, count, parseBookmarks, type Item, type Site, type Submission } from "./api";

const themes = [["clean", "粉刊"], ["night", "夜刊"], ["paper", "黄页"]] as const;
type EItem = Item & { k: string };
type EGroup = { k: string; name: string; items: EItem[] };
type Draft = Omit<Site, "groups"> & { groups: EGroup[] };
let seq = 0;
const key = () => "k" + ++seq;
const toDraft = (s: Site): Draft => ({ ...s, groups: s.groups.map((g) => ({ ...g, k: key(), items: g.items.map((i) => ({ ...i, k: key() })) })) });
const msgOf = (e: unknown) => (e instanceof Error ? e.message : String(e));

export function Editor({ id }: { id: number }) {
  const [d, setD] = useState<Draft>(), [err, setErr] = useState(""), [state, setState] = useState<"saved" | "dirty" | "saving" | "error">("saved");
  const [subs, setSubs] = useState<Submission[]>([]), [slug, setSlug] = useState(""), [link, setLink] = useState(""), [tab, setTab] = useState<"items" | "setup" | "stats" | "subs">("items");
  const cur = useRef<Draft>(undefined), version = useRef(0), saved = useRef(0), busy = useRef(false), stale = useRef(false);

  const load = useCallback(async () => {
    try {
      const [s, q] = await Promise.all([api<Site>("GET", "sites/" + id), api<Submission[]>("GET", `sites/${id}/submissions`)]);
      cur.current = toDraft(s);
      setD(cur.current); setSubs(q); setSlug(s.slug); setLink(s.slug);
    } catch (e) { setErr(msgOf(e)); }
  }, [id]);
  useEffect(() => { load(); }, [load]);

  const change = useCallback((f: (d: Draft) => Draft) => {
    if (!cur.current) return;
    cur.current = f(cur.current);
    version.current++;
    setD(cur.current); setState("dirty");
  }, []);

  /** Saves until nothing newer is left; requests never overlap. */
  const save = useCallback(async (): Promise<boolean> => {
    while (busy.current) await new Promise((r) => setTimeout(r, 60));
    if (stale.current) return false;
    if (!cur.current || saved.current === version.current) return true;
    busy.current = true; setState("saving");
    const v = version.current;
    try {
      const r = await api<{ rev: number; slug: string }>("PUT", "sites/" + id, cur.current);
      cur.current = { ...cur.current, rev: r.rev };
      saved.current = v;
      setD(cur.current); setLink(r.slug); setErr("");
      setState(version.current === v ? "saved" : "dirty");
      return true;
    } catch (e) {
      stale.current = e instanceof ApiError && e.status === 409;
      setErr(msgOf(e)); setState("error");
      return false;
    } finally { busy.current = false; }
  }, [id]);
  useEffect(() => {
    if (state !== "dirty") return;
    const t = setTimeout(save, 700);
    return () => clearTimeout(t);
  }, [state, d, save]);
  // Leaving within the app flushes pending edits; closing the tab asks first.
  useEffect(() => {
    const f = (e: BeforeUnloadEvent) => { if (saved.current !== version.current) e.preventDefault(); };
    addEventListener("beforeunload", f);
    return () => { removeEventListener("beforeunload", f); void save(); };
  }, [save]);

  if (!d) return <p className="note">{err || "正在加载…"}</p>;
  const setGroup = (gk: string, f: (g: EGroup) => EGroup) => change((d) => ({ ...d, groups: d.groups.map((g) => (g.k === gk ? f(g) : g)) }));
  const add = (gk: string, items: Item[]) => {
    const have = new Set(cur.current!.groups.flatMap((g) => g.items.map((i) => i.url.toLowerCase())));
    const fresh = items.filter((i) => { const u = i.url.toLowerCase(); return !have.has(u) && have.add(u); });
    setGroup(gk, (g) => ({ ...g, items: [...g.items, ...fresh.map((i) => ({ ...i, k: key() }))] }));
    return fresh.length;
  };
  const moveTo = (it: EItem, gk: string) => change((d) => ({ ...d, groups: d.groups.map((g) => { const items = g.items.filter((i) => i.k !== it.k); return { ...g, items: g.k === gk ? [...items, it] : items }; }) }));
  const importFile = async (f?: File) => {
    if (!f) return;
    const gs = parseBookmarks(await f.text());
    if (!gs.length) return setErr("没有读到书签，请选浏览器导出的 HTML 文件");
    const n = gs.reduce((n, g) => n + g.items.length, 0);
    if (gs.length + d.groups.length > 60 || n + count(d) > 1000) return setErr(`这个文件有 ${gs.length} 个文件夹、${n} 条书签，超过上限（60 个分组、1000 条），删掉一些再导入`);
    change((d) => ({ ...d, groups: [...d.groups, ...toDraft({ groups: gs } as Site).groups] }));
  };
  const list = async () => {
    if (!(await save())) return;
    try { const r = await api<{ review: Site["review"] }>("POST", `sites/${id}/list`); cur.current = { ...cur.current!, review: r.review }; setD(cur.current); setErr(""); }
    catch (e) { setErr(msgOf(e)); }
  };
  const decide = async (s: Submission, Accept: boolean, Group: number) => {
    if (!(await save())) return;
    try { await api("POST", "submissions/" + s.id, { Accept, Group }); await load(); } catch (e) { setErr(msgOf(e)); }
  };
  const remove = async () => {
    if (!confirm(`删除「${d.title}」？删除后找不回来。`)) return;
    try { await api("DELETE", "sites/" + id); saved.current = version.current; location.hash = "#/"; } catch (e) { setErr(msgOf(e)); }
  };
  const tabs = [["items", "内容"], ["setup", "设置"], ["stats", "数据"], ["subs", subs.length ? `投稿 ${subs.length}` : "投稿"]] as const;
  return (
    <div className="split">
    <main className="editor">
      <div className="head sticky">
        <div className="tabs" role="group" aria-label="编辑区">{tabs.map(([k, n]) => <button key={k} aria-pressed={tab === k} onClick={() => setTab(k)}>{n}</button>)}</div>
        <span className="row">
          <span className={"state " + state} role="status">{{ saved: "已保存", dirty: "正在保存…", saving: "正在保存…", error: "没保存上" }[state]}</span>
          {d.published && !d.banned ? <a className="btn" href={`/s/${link}`} target="_blank" rel="noreferrer"><ExternalLink size={16} />打开页面</a> : <a className="btn narrow" href={`/preview/${id}`} target="_blank" rel="noreferrer">预览</a>}
          {!d.published && <button className="btn primary" onClick={() => change((d) => ({ ...d, published: true }))}>发布</button>}
        </span>
      </div>
      {d.banned && <p className="err">这个导航已被管理员封禁，别人看不到。</p>}
      {err && <p className="err" role="alert">{err}{stale.current ? <button className="link" onClick={() => { saved.current = version.current; location.reload(); }}>刷新</button> : state === "error" && <button className="link" onClick={() => save()}>重试</button>}</p>}

      {tab === "setup" && <section className="fields">
        <label>名字<input value={d.title} maxLength={60} onChange={(e) => { const title = e.target.value; change((d) => ({ ...d, title })); }} /></label>
        <label>一句话介绍<textarea rows={3} value={d.desc} maxLength={300} onChange={(e) => { const desc = e.target.value; change((d) => ({ ...d, desc })); }} /></label>
        <label>网址后缀<span className="prefix"><span>/s/</span><input value={slug} maxLength={40} autoCapitalize="none" onChange={(e) => setSlug(e.target.value)} onBlur={() => slug !== d.slug && change((d) => ({ ...d, slug }))} /></span></label>
        <div className="field"><span>主题</span><div className="skins">{themes.map(([v, n]) => <button key={v} className={v} aria-pressed={d.theme === v} onClick={() => change((d) => ({ ...d, theme: v }))}>{n}</button>)}</div></div>
        <label className="check"><input type="checkbox" checked={d.open_submit} onChange={(e) => { const open_submit = e.target.checked; change((d) => ({ ...d, open_submit })); }} />允许访客推荐内容（你同意后才会显示）</label>
        <div className="row">
          {d.review === "approved" ? <span className="sub">已在广场展示</span> : d.review === "pending" ? <span className="sub">等待管理员审核</span> : <button className="btn" disabled={!d.published} title={d.published ? "" : "先发布"} onClick={list}>{d.review === "rejected" ? "重新申请上广场" : "申请上广场"}</button>}
          {d.published && <button className="btn" onClick={() => change((d) => ({ ...d, published: false }))}>取消发布</button>}
          <button className="btn danger" onClick={remove}>删除导航</button>
        </div>
      </section>}

      {tab === "stats" && <StatsView id={id} />}
      {tab === "subs" && <section className="fields">{subs.length ? subs.map((s) => <Sub key={s.id} s={s} groups={d.groups} decide={decide} />) : <p className="sub">{d.open_submit ? "还没有人投稿。访客在页面上点“推荐一个”，就会出现在这里。" : "没有开放投稿。到“设置”里勾选“允许访客推荐内容”。"}</p>}</section>}

      {tab === "items" && <>{d.groups.map((g, gi) => (
        <section className="group" key={g.k} aria-label={g.name}>
          <div className="gh">
            <input className="gname" aria-label="分组名称" value={g.name} maxLength={40} onChange={(e) => { const name = e.target.value; setGroup(g.k, (g) => ({ ...g, name })); }} />
            <button className="icon" aria-label="分组上移" disabled={gi === 0} onClick={() => change((d) => ({ ...d, groups: arrayMove(d.groups, gi, gi - 1) }))}><ArrowUp size={18} /></button>
            <button className="icon" aria-label="分组下移" disabled={gi === d.groups.length - 1} onClick={() => change((d) => ({ ...d, groups: arrayMove(d.groups, gi, gi + 1) }))}><ArrowDown size={18} /></button>
            <button className="icon" aria-label="删除分组" onClick={() => (g.items.length === 0 || confirm(`删除「${g.name}」和里面的 ${g.items.length} 条？`)) && change((d) => ({ ...d, groups: d.groups.filter((x) => x.k !== g.k) }))}><Trash2 size={18} /></button>
          </div>
          <Items g={g} groups={d.groups} setGroup={setGroup} moveTo={moveTo} />
          <Adder onAdd={(items) => add(g.k, items)} />
        </section>
      ))}
      <div className="row"><button className="btn" onClick={() => change((d) => ({ ...d, groups: [...d.groups, { k: key(), name: "新分组", items: [] }] }))}>添加分组</button>
      <label className="btn file">导入浏览器书签<input type="file" accept=".html,text/html" onChange={(e) => { void importFile(e.target.files?.[0]); e.target.value = ""; }} /></label></div></>}
    </main>
    <Preview id={id} rev={d.rev} />
    </div>
  );
}

/** The real page, reloaded after every save; reloading keeps the scroll position. */
function Preview({ id, rev }: { id: number; rev: number }) {
  const ref = useRef<HTMLIFrameElement>(null), first = useRef(rev), [wide, setWide] = useState(false);
  useEffect(() => { if (rev !== first.current) { first.current = rev; ref.current?.contentWindow?.location.reload(); } }, [rev]);
  return (
    <aside className={"preview" + (wide ? " wide" : "")}>
      <div className="tabs" role="group" aria-label="预览尺寸"><button aria-pressed={!wide} onClick={() => setWide(false)}>手机</button><button aria-pressed={wide} onClick={() => setWide(true)}>电脑</button></div>
      <div className="screen"><iframe ref={ref} src={`/preview/${id}`} title="实时预览" /></div>
    </aside>
  );
}

function Sub({ s, groups, decide }: { s: Submission; groups: EGroup[]; decide: (s: Submission, ok: boolean, g: number) => Promise<void> }) {
  const [g, setG] = useState(0), [busy, setBusy] = useState(false);
  const run = async (ok: boolean) => { setBusy(true); await decide(s, ok, g); setBusy(false); };
  return (
    <div className="subm">
      <div><strong>{s.title}</strong> <a className="sub" href={s.url} target="_blank" rel="noopener noreferrer">{s.url}</a>{s.desc && <p className="sub">{s.desc}</p>}</div>
      <div className="row">
        {groups.length > 0 && <select aria-label="放到分组" value={g} onChange={(e) => setG(Number(e.target.value))}>{groups.map((x, i) => <option key={x.k} value={i}>{x.name}</option>)}</select>}
        <button className="btn primary" disabled={busy} onClick={() => run(true)}>收录</button><button className="btn" disabled={busy} onClick={() => run(false)}>忽略</button>
      </div>
    </div>
  );
}

function Items({ g, groups, setGroup, moveTo }: { g: EGroup; groups: EGroup[]; setGroup: (k: string, f: (g: EGroup) => EGroup) => void; moveTo: (i: EItem, gk: string) => void }) {
  const sensors = useSensors(useSensor(PointerSensor, { activationConstraint: { distance: 4 } }), useSensor(KeyboardSensor, { coordinateGetter: sortableKeyboardCoordinates }));
  const end = ({ active, over }: DragEndEvent) => {
    if (over && active.id !== over.id) setGroup(g.k, (g) => ({ ...g, items: arrayMove(g.items, g.items.findIndex((i) => i.k === active.id), g.items.findIndex((i) => i.k === over.id)) }));
  };
  return (
    <DndContext sensors={sensors} collisionDetection={closestCenter} onDragEnd={end}>
      <SortableContext items={g.items.map((i) => i.k)} strategy={verticalListSortingStrategy}>
        <ul className="items">
          {g.items.map((it) => (
            <Row key={it.k} it={it} gk={g.k} groups={groups} moveTo={moveTo}
              set={(p) => setGroup(g.k, (g) => ({ ...g, items: g.items.map((x) => (x.k === it.k ? { ...x, ...p } : x)) }))}
              remove={() => setGroup(g.k, (g) => ({ ...g, items: g.items.filter((x) => x.k !== it.k) }))} />
          ))}
        </ul>
      </SortableContext>
    </DndContext>
  );
}

function Row({ it, gk, groups, set, remove, moveTo }: { it: EItem; gk: string; groups: EGroup[]; set: (p: Partial<Item>) => void; remove: () => void; moveTo: (i: EItem, gk: string) => void }) {
  const [open, setOpen] = useState(false), [tags, setTags] = useState(it.tags.join(" "));
  const { attributes, listeners, setNodeRef, transform, transition, isDragging } = useSortable({ id: it.k });
  return (
    <li ref={setNodeRef} className={isDragging ? "drag" : ""} style={{ transform: CSS.Translate.toString(transform), transition }}>
      <div className="line">
        <button className="icon grip" {...attributes} {...listeners} aria-label={`拖动排序 ${it.title}`}><GripVertical size={18} /></button>
        <div className="main" onClick={() => setOpen(!open)}><strong>{it.title}</strong><span className="sub">{it.desc || it.url.replace(/^https?:\/\//, "")}</span></div>
        <button className={"icon star" + (it.pick ? " on" : "")} aria-pressed={!!it.pick} aria-label={`设为编辑推荐 ${it.title}`} title="编辑推荐：在页面上放大展示" onClick={() => set({ pick: !it.pick })}><Star size={18} /></button>
        <button className="icon" aria-label={`编辑 ${it.title}`} aria-expanded={open} onClick={() => setOpen(!open)}><Pencil size={17} /></button>
        <button className="icon" aria-label={`删除 ${it.title}`} onClick={remove}><Trash2 size={17} /></button>
      </div>
      {open && <div className="form">
        <label>名称<input value={it.title} maxLength={80} onChange={(e) => set({ title: e.target.value })} /></label>
        <label>介绍<textarea rows={2} value={it.desc} maxLength={200} onChange={(e) => set({ desc: e.target.value })} /></label>
        <label>标签（用空格隔开，最多 6 个）<input value={tags} onChange={(e) => { setTags(e.target.value); set({ tags: e.target.value.split(/[\s,，、]+/).filter(Boolean).slice(0, 6) }); }} /></label>
        <label>所在分组<select value={gk} onChange={(e) => moveTo(it, e.target.value)}>{groups.map((x) => <option key={x.k} value={x.k}>{x.name}</option>)}</select></label>
      </div>}
    </li>
  );
}

/** Accepts one or many links; the ones that fail stay in the box. */
function Adder({ onAdd }: { onAdd: (i: Item[]) => number }) {
  const [text, setText] = useState(""), [msg, setMsg] = useState(""), [busy, setBusy] = useState(false);
  const run = async () => {
    const lines = text.split(/\s+/).filter(Boolean);
    if (!lines.length) return;
    setBusy(true); setMsg("");
    const got: (Item | undefined)[] = [], left: string[] = [];
    let why = "", next = 0;
    await Promise.all(Array.from({ length: 3 }, async () => {
      while (next < lines.length) {
        const n = next++;
        try { got[n] = await api<Item>("POST", "lookup", { Text: lines[n] }); } catch (e) { left.push(lines[n]); why = msgOf(e); }
      }
    }));
    const ok = got.filter((x): x is Item => !!x), n = onAdd(ok);
    setText(left.join("\n")); setBusy(false);
    setMsg([n && `已添加 ${n} 条`, ok.length - n > 0 && `${ok.length - n} 条已经有了`, why].filter(Boolean).join("；"));
  };
  return (
    <form className="adder" onSubmit={(e) => { e.preventDefault(); void run(); }}>
      <textarea rows={Math.min(8, text.split("\n").length)} aria-label="添加链接" placeholder="粘贴链接，可以一次贴多行：@账号、t.me/频道、网址" value={text} disabled={busy} onChange={(e) => setText(e.target.value)}
        onKeyDown={(e) => { if (e.key === "Enter" && !e.shiftKey && !e.nativeEvent.isComposing) { e.preventDefault(); void run(); } }} />
      <button className="btn" disabled={busy || !text.trim()}>{busy ? "识别中…" : "添加"}</button>
      {msg && <p className="sub" role="status">{msg}</p>}
    </form>
  );
}
