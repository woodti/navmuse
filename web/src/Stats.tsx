import { useEffect, useState } from "react";
import { api, type Stats } from "./api";

const md = (d: string) => `${Number(d.slice(5, 7))}月${Number(d.slice(8))}日`;

function Bars({ name, days, get }: { name: string; days: Stats["days"]; get: (d: Stats["days"][number]) => number }) {
  const [at, setAt] = useState<number>(), max = Math.max(1, ...days.map(get)), total = days.reduce((n, d) => n + get(d), 0), cur = at === undefined ? undefined : days[at];
  return (
    <figure className="chart">
      <figcaption><strong>{total.toLocaleString()}</strong><span>{cur ? `${md(cur.day)}：${get(cur)} 次${name}` : `最近 30 天${name}`}</span></figcaption>
      <div className="plot" onPointerLeave={() => setAt(undefined)}>
        {days.map((d, i) => <div key={d.day} className={at === i ? "col on" : "col"} onPointerEnter={() => setAt(i)}><i style={{ height: `${(get(d) / max) * 100}%` }} /></div>)}
      </div>
      <div className="axis"><span>{md(days[0].day)}</span><span>今天</span></div>
    </figure>
  );
}

export function StatsView({ id }: { id: number }) {
  const [s, setS] = useState<Stats>(), [err, setErr] = useState(""), [by, setBy] = useState<"clicks" | "likes">("clicks");
  useEffect(() => { api<Stats>("GET", `sites/${id}/stats`).then(setS, (e: Error) => setErr(e.message)); }, [id]);
  if (!s) return <p className="note">{err || "正在加载…"}</p>;
  const items = s.items.filter((i) => i[by] > 0).sort((a, b) => b[by] - a[by]).slice(0, 15), max = items[0]?.[by] ?? 1;
  return (
    <section className="stats">
      <div className="pair"><Bars name="访问" days={s.days} get={(d) => d.views} /><Bars name="点击" days={s.days} get={(d) => d.clicks} /></div>
      <div className="head"><h2>最受欢迎</h2><div className="tabs" role="group" aria-label="排序"><button aria-pressed={by === "clicks"} onClick={() => setBy("clicks")}>30 天点击</button><button aria-pressed={by === "likes"} onClick={() => setBy("likes")}>总点赞</button></div></div>
      {items.length === 0 ? <p className="sub">还没有数据。把页面发出去，过一阵再来看。</p> : <ol className="rank">{items.map((i) => <li key={i.url}><span>{i.title}</span><div><i style={{ width: `${(i[by] / max) * 100}%` }} /></div><b>{i[by]}</b></li>)}</ol>}
      <details><summary>按天查看数字</summary><table><thead><tr><th>日期</th><th>访问</th><th>点击</th></tr></thead><tbody>{[...s.days].reverse().map((d) => <tr key={d.day}><td>{md(d.day)}</td><td>{d.views}</td><td>{d.clicks}</td></tr>)}</tbody></table></details>
      <p className="sub">同一位访客半小时内只算一次；你自己的访问和常见爬虫不计入。</p>
    </section>
  );
}
