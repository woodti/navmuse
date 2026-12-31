import { StrictMode, useEffect, useState, type FormEvent, type ReactNode } from "react";
import { createRoot } from "react-dom/client";
import { ExternalLink, LogOut } from "lucide-react";
import { api, count, type Me, type Queued, type Site } from "./api";
import { Editor } from "./Editor";
import { Profile } from "./Profile";
import "./app.css";

const parse = () => location.hash.replace(/^#\/?/, "").split("/");
export const go = (p: string) => { location.hash = "#/" + p; };
const msgOf = (e: unknown) => (e instanceof Error ? e.message : String(e));

function App() {
  const [me, setMe] = useState<Me>(), [err, setErr] = useState(""), [route, setRoute] = useState(parse);
  useEffect(() => {
    api<Me>("GET", "me").then(setMe, (e) => setErr(msgOf(e)));
    const f = () => setRoute(parse());
    addEventListener("hashchange", f);
    return () => removeEventListener("hashchange", f);
  }, []);
  if (!me) return <p className="note">{err || "正在打开…"}</p>;
  if (!me.user) return <Login signup={me.signup} onDone={setMe} cloning={route[0] === "clone"} />;
  const logout = async () => { await api("POST", "logout"); setMe({ ...me, user: null }); };
  let body: ReactNode;
  if (route[0] === "edit") body = <Editor key={route[1]} id={Number(route[1])} />;
  else if (route[0] === "new" || route[0] === "clone") body = <NewSite key={route.join("/")} from={route[0] === "clone" ? route[1] : undefined} />;
  else if (route[0] === "admin" && me.user.admin) body = <Admin />;
  else if (route[0] === "me") body = <Profile user={me.user} onSaved={(user) => setMe({ ...me, user })} />;
  else body = <Sites />;
  return (
    <>
      <header className="nav">
        <a className="brand" href="#/"><img src="/static/logo.svg" alt="" width={24} height={24} />我的导航</a>
        <span>
          {me.user.admin && <a href="#/admin">审核{!!me.todo && <b className="dot">{me.todo}</b>}</a>}
          <a href="/">广场</a>
          <a href="#/me">资料</a>
          <button className="icon" onClick={logout} title={`退出 ${me.user.name}`} aria-label="退出登录"><LogOut size={18} /></button>
        </span>
      </header>
      {body}
    </>
  );
}

function Login({ signup, onDone, cloning }: { signup: boolean; onDone: (m: Me) => void; cloning: boolean }) {
  const [isNew, setNew] = useState(false), [err, setErr] = useState(""), [busy, setBusy] = useState(false);
  const submit = async (e: FormEvent<HTMLFormElement>) => {
    e.preventDefault();
    const f = new FormData(e.currentTarget);
    setBusy(true); setErr("");
    try { onDone(await api<Me>("POST", isNew ? "signup" : "login", { name: f.get("name"), pass: f.get("pass") })); }
    catch (x) { setErr(msgOf(x)); setBusy(false); }
  };
  return (
    <main className="login">
      <form className="panel" onSubmit={submit}>
        <img src="/static/logo.svg" alt="" width={40} height={40} />
        <h1>{isNew ? "注册" : "登录"}</h1>
        {cloning && <p className="sub">登录后就能把这个导航复制成你自己的。</p>}
        <label>用户名<input name="name" autoComplete="username" autoFocus required /></label>
        <label>密码<input name="pass" type="password" autoComplete={isNew ? "new-password" : "current-password"} minLength={isNew ? 10 : undefined} required /></label>
        {err && <p className="err" role="alert">{err}</p>}
        <button className="btn primary" disabled={busy}>{isNew ? "注册" : "登录"}</button>
        {signup ? <button type="button" className="link" onClick={() => { setNew(!isNew); setErr(""); }}>{isNew ? "已有账号，去登录" : "没有账号，去注册"}</button> : <p className="sub">这个站点目前没有开放注册。</p>}
      </form>
    </main>
  );
}

function Sites() {
  const [list, setList] = useState<Site[]>(), [err, setErr] = useState("");
  useEffect(() => { api<Site[]>("GET", "sites").then(setList, (e) => setErr(msgOf(e))); }, []);
  if (!list) return <p className="note">{err || "正在加载…"}</p>;
  return (
    <main className="page">
      <div className="head"><h1>我的导航</h1><a className="btn primary" href="#/new">新建导航</a></div>
      {list.length === 0 && <p className="note">还没有导航。新建一个，或者去广场复制别人的。</p>}
      <ul className="list">
        {list.map((s) => (
          <li key={s.id}>
            <a className="main" href={`#/edit/${s.id}`}><strong>{s.title}</strong><span className="sub">{s.banned ? "已被封禁" : s.published ? "已发布" : "草稿"} · {count(s)} 条 · 浏览 {s.views} · 被复制 {s.clones}</span></a>
            {s.published && !s.banned && <a className="icon" href={`/s/${s.slug}`} target="_blank" rel="noreferrer" aria-label={`打开 ${s.title}`}><ExternalLink size={18} /></a>}
          </li>
        ))}
      </ul>
    </main>
  );
}

function NewSite({ from }: { from?: string }) {
  const [err, setErr] = useState(""), [busy, setBusy] = useState(false), [file, setFile] = useState<Partial<Site>>();
  const submit = async (e: FormEvent<HTMLFormElement>) => {
    e.preventDefault();
    const f = new FormData(e.currentTarget);
    setBusy(true); setErr("");
    try {
      const s = await api<Site>("POST", "sites", { groups: [{ name: "常用", items: [] }], ...file, title: f.get("title"), slug: f.get("slug"), from_slug: from ?? "" });
      go("edit/" + s.id);
    } catch (x) { setErr(msgOf(x)); setBusy(false); }
  };
  const pick = async (f?: File) => {
    setErr(""); setFile(undefined);
    if (!f) return;
    try {
      const v = JSON.parse(await f.text());
      if (!Array.isArray(v.groups)) throw 0;
      setFile({ groups: v.groups, desc: v.desc, theme: v.theme });
    } catch { setErr("这不是 NavMuse 导出的文件"); }
  };
  return (
    <main className="login">
      <form className="panel" onSubmit={submit}>
        <h1>{from ? "复制成我的导航" : "新建导航"}</h1>
        {from && <p className="sub">会复制全部内容，之后怎么改都不影响原来的导航。</p>}
        <label>名字<input name="title" required maxLength={60} autoFocus placeholder="例如：我常看的 AI 博主" /></label>
        <label>网址后缀<span className="prefix"><span>/s/</span><input name="slug" required minLength={2} maxLength={40} pattern="[a-z0-9]([a-z0-9\-]*[a-z0-9])" title="小写字母、数字和中间的短横线" placeholder="my-ai" autoCapitalize="none" /></span></label>
        {!from && <label>从导出文件恢复（可选）<input type="file" accept=".json,application/json" onChange={(e) => pick(e.target.files?.[0])} /></label>}
        {err && <p className="err" role="alert">{err}</p>}
        <button className="btn primary" disabled={busy}>{from ? "复制" : "创建"}</button>
      </form>
    </main>
  );
}

function Admin() {
  const [list, setList] = useState<Queued[]>(), [err, setErr] = useState("");
  const load = () => api<Queued[]>("GET", "admin/queue").then(setList, (e) => setErr(msgOf(e)));
  useEffect(() => { load(); }, []);
  const act = async (id: number, Action: string, ask?: string) => {
    if (ask && !confirm(ask)) return;
    setErr("");
    try { await api("POST", "admin/sites/" + id, { Action }); await load(); } catch (e) { setErr(msgOf(e)); }
  };
  return (
    <main className="page">
      <div className="head"><h1>审核</h1></div>
      {err && <p className="err" role="alert">{err}</p>}
      {list?.length === 0 && <p className="note">没有要处理的。</p>}
      <ul className="queue">
        {list?.map((s) => (
          <li key={s.id} className="panel">
            <div><strong>{s.title}</strong><span className="sub">{s.owner} · {count(s)} 条 · {s.banned ? "已封禁" : s.review === "pending" ? "申请上广场" : "有举报"}</span></div>
            {s.reports.map((r, i) => <p key={i} className="quote">{r.reason}</p>)}
            <details><summary>查看全部链接</summary><ul className="urls">{s.groups.flatMap((g) => g.items).map((i, n) => <li key={n}>{i.title}<span className="sub">{i.url}</span></li>)}</ul></details>
            <div className="row">
              {s.review === "pending" && <><button className="btn primary" onClick={() => act(s.id, "approve")}>通过</button><button className="btn" onClick={() => act(s.id, "reject")}>不通过</button></>}
              {s.reports.length > 0 && <button className="btn" onClick={() => act(s.id, "clear_reports")}>忽略举报</button>}
              {s.banned ? <><button className="btn" onClick={() => act(s.id, "unban")}>解封导航</button><button className="btn" onClick={() => act(s.id, "unban_user")}>解封用户</button></>
                : <><button className="btn danger" onClick={() => act(s.id, "ban", `封禁「${s.title}」？页面会立刻打不开。`)}>封禁导航</button><button className="btn danger" onClick={() => act(s.id, "ban_user", `封禁用户 ${s.owner}？名下所有导航都会打不开。`)}>封禁用户</button></>}
            </div>
          </li>
        ))}
      </ul>
    </main>
  );
}

createRoot(document.getElementById("root")!).render(<StrictMode><App /></StrictMode>);
