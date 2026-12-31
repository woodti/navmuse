// Drives the real binary in headless Chromium with a throwaway database.
import { chromium } from "playwright-core";
import { spawn, execFileSync } from "node:child_process";
import { mkdirSync, mkdtempSync, rmSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import assert from "node:assert/strict";
const root = new URL("..", import.meta.url).pathname, out = root + "e2e/out", tmp = mkdtempSync(tmpdir() + "/navmuse-e2e-"), base = "http://127.0.0.1:18798";
mkdirSync(out, { recursive: true });
const env = { ...process.env, NAVMUSE_DB: tmp + "/t.db", NAVMUSE_ADDR: "127.0.0.1:18798", NAVMUSE_URL: base, NAVMUSE_SIGNUP: "open", NAVMUSE_INSECURE_COOKIE: "1", NAVMUSE_FETCH: "0" };
const run = (args, input) => execFileSync(root + "bin/navmuse", args, { env, input, cwd: root, stdio: ["pipe", "ignore", "ignore"] });
run(["set-admin", "--username", "wood"], "demo-password\n");
run(["import", "--owner", "wood", "seed/x-ai.json"]);
const srv = spawn(root + "bin/navmuse", ["serve"], { env, stdio: "inherit" }), errors = [];
let browser;
try {
  for (let i = 0; !(await fetch(base + "/healthz").then((r) => r.ok, () => false)); i++) { assert(i < 100, "server did not start"); await new Promise((r) => setTimeout(r, 100)); }
  browser = await chromium.launch({ executablePath: process.env.CHROMIUM ?? "/usr/bin/chromium", args: ["--no-sandbox"] });
  const open = async (opts) => {
    const ctx = await browser.newContext({ viewport: { width: 1280, height: 860 }, colorScheme: "light", userAgent: "Mozilla/5.0 (X11; Linux x86_64) AppleWebKit/537.36 Chrome/140.0 Safari/537.36", ...opts });
    ctx.setDefaultTimeout(8000);
    const p = await ctx.newPage();
    p.on("pageerror", (e) => errors.push(e.message));
    p.on("console", (m) => m.type() === "error" && !/status of 400/.test(m.text()) && errors.push(m.text()));
    return p;
  };
  const noOverflow = async (p, name) => assert(await p.evaluate(() => document.documentElement.scrollWidth <= innerWidth), name + " scrolls sideways");
  const saved = (p) => p.locator(".state.saved").waitFor();

  // Visitor: browse, filter, search, suggest.
  const v = await open();
  await v.goto(base + "/"); await v.screenshot({ path: out + "/1-home.png" });
  await v.click("text=X 上的 AI 信息源");
  const shown = () => v.locator(".cards li:visible").count();
  assert.equal(await shown(), 70);
  await v.screenshot({ path: out + "/2-site.png" });
  await v.click("[data-tag=提示词]"); const n = await shown(); assert(n > 3 && n < 20);
  await v.fill("#q", "宝玉"); assert.equal(await shown(), 1);
  await v.fill("#q", "zzzz"); await v.locator("#none").waitFor();
  await v.click("[data-open=submit]");
  await v.fill("#submit [name=url]", "@dotey"); await v.click("#submit .primary"); await v.locator("text=已经收录了").waitFor();
  await v.fill("#submit [name=url]", "@new_blogger"); await v.fill("#submit [name=title]", "新博主"); await v.click("#submit .primary"); await v.locator("text=已提交").waitFor();
  await v.click("#submit [data-close]");

  // Like survives a reload; heat order brings the liked one to the top.
  await v.fill("#q", ""); await v.click("[data-tag=提示词]");
  const last = v.locator("#g0 .cards li").last(), name = await last.locator("strong").textContent();
  await last.locator(".like").click(); await v.locator(`.like[aria-pressed=true] b:text-is("1")`).waitFor();
  const [tabp] = await Promise.all([v.context().waitForEvent("page"), last.locator("a").click()]); await tabp.close();
  await v.reload(); assert.equal(await v.locator(".like[aria-pressed=true]").count(), 1);
  await v.click("#hot"); assert.equal(await v.locator("#g0 .cards li strong").first().textContent(), name);

  // Copy it: sign up on the way, land in the editor.
  await v.click("text=复制成我的");
  await v.click("text=没有账号，去注册");
  await v.fill("[name=name]", "ann"); await v.fill("[name=pass]", "ann-password"); await v.click(".btn.primary");
  await v.fill("[name=title]", "我的 AI 清单"); await v.fill("[name=slug]", "ann-ai"); await v.click("button:has-text('复制')");
  const g = v.locator("section.group").first();
  await g.locator("li").first().waitFor();
  assert.equal(await v.locator(".items li").count(), 70);

  // Add several links at once; duplicates and bad ones are reported.
  await g.locator(".adder textarea").fill("@new_one\nt.me/durov\nhttps://example.com/a\n@dotey\nnot-a-link");
  await g.locator(".adder button").click();
  await g.locator("text=已添加 3 条；1 条已经有了").waitFor();
  assert.equal(await g.locator(".adder textarea").inputValue(), "not-a-link");
  await saved(v);

  // Reorder by dragging, edit, change theme, import bookmarks, publish.
  const names = () => g.locator(".line strong").allTextContents();
  const [a, b] = await names();
  await g.locator(".grip").nth(0).evaluate((e) => e.scrollIntoView({ block: "center" }));
  const h1 = await g.locator(".grip").nth(0).boundingBox(), h2 = await g.locator(".grip").nth(1).boundingBox();
  await v.mouse.move(h1.x + 20, h1.y + 20); await v.mouse.down(); await v.mouse.move(h1.x + 20, h1.y + 40, { steps: 4 }); await v.mouse.move(h2.x + 20, h2.y + 34, { steps: 6 }); await v.mouse.up();
  await v.waitForTimeout(350);
  assert.deepEqual((await names()).slice(0, 2), [b, a]);
  await v.click(`[aria-label="编辑 ${b}"]`);
  await g.locator(".form input").first().fill("改过的名字");
  await v.screenshot({ path: out + "/3-editor.png" });
  await v.setInputFiles("input[accept*=html]", { name: "b.html", mimeType: "text/html", buffer: Buffer.from('<DL><p><DT><H3>工具箱</H3><DL><p><DT><A HREF="https://tool.example.com/">小工具</A><DT><A HREF="javascript:alert(1)">坏的</A></DL></DL>') });
  await v.locator("section.group input.gname").last().waitFor();
  assert.equal(await v.locator("input.gname").last().inputValue(), "工具箱");
  await v.click(`[aria-label="设为编辑推荐 ${a}"]`);
  await v.click("button:has-text('设置')"); await v.click("text=黄页"); await v.click("button:has-text('发布')"); await saved(v);
  await v.frameLocator("iframe[title=实时预览]").locator("html[data-skin=paper] strong:has-text('小工具')").waitFor();
  await v.screenshot({ path: out + "/3b-preview.png" });
  await v.reload(); await g.locator("li").first().waitFor();
  assert.equal((await names())[0], "改过的名字");
  await v.goto(base + "/s/ann-ai"); await v.locator("text=小工具").waitFor(); assert.equal(await shown(), 74);
  await v.screenshot({ path: out + "/4-paper.png" });

  // Typing right up to leaving the editor must not lose text.
  await v.goto(base + "/app/#/"); await v.click("text=我的 AI 清单");
  await v.click("button:has-text('设置')"); await v.locator("textarea").first().fill("最后一刻的修改"); await v.click(".brand"); await v.locator("h1:has-text('我的导航')").waitFor(); await v.waitForTimeout(400);
  await v.goto(base + "/s/ann-ai"); await v.locator("text=最后一刻的修改").first().waitFor();
  await v.goto(base + "/app/#/"); await v.click("text=我的 AI 清单"); await v.click("button:has-text('设置')"); await v.click("text=申请上广场"); await v.locator("text=等待管理员审核").waitFor();

  // Admin: approve the copy, accept the suggestion.
  const w = await open({ colorScheme: "dark" });
  await w.goto(base + "/app/"); await w.fill("[name=name]", "wood"); await w.fill("[name=pass]", "demo-password"); await w.click(".btn.primary");
  await w.click("text=审核"); await w.locator("text=我的 AI 清单").waitFor(); await w.screenshot({ path: out + "/5-admin.png" });
  await w.click("button:has-text('通过') >> nth=0"); await w.locator("text=没有要处理的").waitFor();
  await w.click(".brand"); await w.click("text=X 上的 AI 信息源"); await w.click("button:has-text('投稿 1')"); await w.click("button:has-text('收录')"); await w.locator("text=还没有人投稿").waitFor(); await w.click("button:has-text('内容')");
  await w.locator(".items strong:has-text('新博主')").waitFor();

  // Slow network: text typed before the script arrives still filters.
  const l = await open();
  await l.route("**/public.js*", async (r) => { await new Promise((x) => setTimeout(x, 800)); await r.continue(); });
  await l.goto(base + "/s/x-ai", { waitUntil: "commit" }); await l.fill("#q", "宝玉");
  await l.waitForFunction(() => document.querySelectorAll(".cards li:not([hidden])").length === 1);

  // The owner sees the numbers, edits the profile, and it shows up on the public page.
  await w.click("button:has-text('数据')"); await w.locator(".rank li").first().waitFor(); await w.screenshot({ path: out + "/8-stats.png" });
  await w.click("text=资料"); await w.fill("[name=bio]", "收集 AI 信息源"); await w.click("text=保存资料"); await w.locator("text=已保存").waitFor();
  await w.goto(base + "/u/wood"); await w.locator("text=收集 AI 信息源").waitFor(); await w.screenshot({ path: out + "/9-user.png" });
  await w.goto(base + "/app/#/"); await w.click("text=X 上的 AI 信息源"); await w.locator(".items li").first().waitFor();

  // Phones.
  const m = await open({ viewport: { width: 390, height: 844 }, colorScheme: "dark" });
  await m.goto(base + "/"); await noOverflow(m, "home"); assert.equal(await m.locator(".cover").count() + await m.locator(".index li").count(), 2);
  await m.goto(base + "/s/x-ai"); await noOverflow(m, "site"); await m.screenshot({ path: out + "/6-phone.png" });
  await w.setViewportSize({ width: 390, height: 844 }); await noOverflow(w, "editor"); await w.screenshot({ path: out + "/7-phone-editor.png" });
  assert.deepEqual(errors, []);
  console.log("e2e ok");
} finally {
  await browser?.close();
  srv.kill();
  rmSync(tmp, { recursive: true, force: true });
}
