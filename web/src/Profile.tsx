import { useState, type FormEvent } from "react";
import { api, type User } from "./api";

const msgOf = (e: unknown) => (e instanceof Error ? e.message : String(e));

function Form({ button, children, run }: { button: string; children: React.ReactNode; run: (f: FormData, el: HTMLFormElement) => Promise<string> }) {
  const [msg, setMsg] = useState(""), [bad, setBad] = useState(false), [busy, setBusy] = useState(false);
  const submit = async (e: FormEvent<HTMLFormElement>) => {
    e.preventDefault();
    const el = e.currentTarget;
    setBusy(true); setMsg("");
    try { setMsg(await run(new FormData(el), el)); setBad(false); } catch (x) { setMsg(msgOf(x)); setBad(true); }
    setBusy(false);
  };
  return <form className="fields" onSubmit={submit}>{children}{msg && <p className={bad ? "err" : "sub"} role="status">{msg}</p>}<div><button className="btn primary" disabled={busy}>{button}</button></div></form>;
}

export function Profile({ user, onSaved }: { user: User; onSaved: (u: User) => void }) {
  return (
    <main className="page">
      <div className="head"><h1>{user.name}</h1></div>
      <p className="sub">有导航上了广场后，你的<a className="link" href={`/u/${user.name}`} target="_blank" rel="noreferrer">个人主页</a>就会公开，展示下面的资料和这些导航。</p>
      <Form button="保存资料" run={async (f) => { onSaved(await api<User>("PUT", "me", { Bio: f.get("bio"), Link: f.get("link") })); return "已保存"; }}>
        <label>介绍自己<textarea name="bio" rows={3} maxLength={160} defaultValue={user.bio} placeholder="你在关注什么，为什么编这些导航" /></label>
        <label>个人链接<input name="link" maxLength={300} defaultValue={user.link} placeholder="@你的 X 账号，或你的网站" /></label>
      </Form>
      <h2>修改密码</h2>
      <Form button="修改密码" run={async (f, el) => { await api("PUT", "me/password", { Old: f.get("old"), New: f.get("new") }); el.reset(); return "密码已改，其他设备需要重新登录"; }}>
        <label>原密码<input name="old" type="password" autoComplete="current-password" required /></label>
        <label>新密码（至少 10 位）<input name="new" type="password" autoComplete="new-password" minLength={10} maxLength={72} required /></label>
      </Form>
    </main>
  );
}
