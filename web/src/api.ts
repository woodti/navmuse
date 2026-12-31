export type Item = { kind: "web" | "x" | "telegram"; url: string; title: string; desc: string; tags: string[]; pick?: boolean };
export type Group = { name: string; items: Item[] };
export type Site = {
  id: number; owner: string; slug: string; title: string; desc: string; theme: string; groups: Group[]; published: boolean; open_submit: boolean;
  review: "" | "pending" | "approved" | "rejected"; banned: boolean; rev: number; views: number; clones: number;
};
export type User = { id: number; name: string; admin: boolean; bio: string; link: string };
export type Me = { user: User | null; signup: boolean; todo?: number };
export type Submission = { id: number; url: string; title: string; desc: string };
export type Queued = Site & { reports: { reason: string; at: number }[] };

export type Stats = { days: { day: string; views: number; clicks: number }[]; items: { title: string; url: string; clicks: number; likes: number }[] };

export class ApiError extends Error {
  constructor(public status: number, message: string) { super(message); }
}

export async function api<T>(method: string, path: string, body?: unknown): Promise<T> {
  let r: Response;
  try {
    r = await fetch("/api/" + path, { method, headers: body ? { "Content-Type": "application/json" } : undefined, body: body ? JSON.stringify(body) : undefined });
  } catch {
    throw new ApiError(0, "网络不通，稍后再试");
  }
  const v = await r.json().catch(() => ({}));
  if (!r.ok) throw new ApiError(r.status, v.error ?? "出错了（" + r.status + "）");
  return v as T;
}

export const count = (s: { groups: Group[] }) => s.groups.reduce((n, g) => n + g.items.length, 0);

/** Reads a browser bookmark export: each folder becomes a group. */
export function parseBookmarks(html: string): Group[] {
  const doc = new DOMParser().parseFromString(html, "text/html"), groups = new Map<string, Item[]>();
  for (const a of doc.querySelectorAll("a")) {
    const url = a.getAttribute("href") ?? "";
    if (!/^https?:\/\//i.test(url)) continue;
    const name = a.closest("dl")?.parentElement?.querySelector(":scope > h3")?.textContent?.trim() || "书签";
    if (!groups.has(name)) groups.set(name, []);
    groups.get(name)!.push({ kind: "web", url, title: a.textContent?.trim() || url, desc: "", tags: [] });
  }
  return [...groups].map(([name, items]) => ({ name, items }));
}
