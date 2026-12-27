// From a trusted source checkout with Playwright installed, run
// node tools/review-inbox.cjs. No Git project, account or provider needed.
const { chromium, webkit, expect } = require("@playwright/test");
const assert = require("node:assert/strict");
const { execFileSync, spawn } = require("node:child_process");
const { once } = require("node:events");
const fs = require("node:fs");
const os = require("node:os");
const path = require("node:path");

async function check(engine, width, tmp, binary) {
  const browser = await engine.launch();
  const home = path.join(tmp, engine.name());
  fs.mkdirSync(home, { mode: 0o700 });
  const errors = [];
  const clients = [];
  async function open(restart) {
    const helper = spawn(binary, ["-desktop", "-listen", "127.0.0.1:0", "-data", path.join(home, "data")],
      { cwd: home, env: { HOME: home, PATH: home }, timeout: 90000 });
    const stopped = once(helper, "exit");
    try {
      const [line] = await Promise.race([once(helper.stdout, "data"), stopped]);
      const url = line.toString().trim();
      assert.match(url, /^http:\/\/127\.0\.0\.1:\d+\/$/);
      async function page(route) {
        const p = await browser.newPage({ viewport: { width, height: 740 } });
        clients.push(p);
        p.setDefaultTimeout(8000);
        p.on("pageerror", error => errors.push(error.message));
        await p.goto(url + route);
        return p;
      }
      const a = await page("#inbox");
      const snapshot = () => a.evaluate(async () => (await fetch("/api/workspace")).json());
      const first = a.locator('.inbox-item[href="#item/WNG-1/check"]');
      const second = a.locator('.inbox-item[href="#item/WNG-2/handoff"]');
      if (!restart) {
        await expect(a.locator(".empty")).toContainText("Inbox clear");
        await a.locator('.inbox-sections [href="#inbox/messages"]').press("Enter");
        await expect(a.locator(".empty")).toContainText("All caught up");
        await a.locator('.inbox-sections [href="#inbox"]').press("Enter");
        const b = await page("");
        await b.locator(".welcome input").fill("Editorial");
        await b.locator(".welcome input").press("Enter");
        const submit = b.locator('dialog[open] [type="submit"]');
        async function create(title) {
          await b.locator(".composer textarea").fill(title);
          await b.locator(".composer textarea").press("Enter");
          await b.locator('[data-action="ticket"]').click();
          await submit.click();
          await expect(b.locator(".detail h2")).toHaveText(title);
        }
        await create("Draft release notes");
        await b.locator("[data-check=select]").click();
        await b.locator('dialog[open] [name=message]').check();
        await submit.click();
        await b.getByRole("button", {name: "Approve and create"}).click();
        await expect(first).toContainText("Editorial", { timeout: 10000 });
        await first.focus();
        if (width < 760) await b.locator("#menu").click();
        await b.locator('[data-action=project]').click();
        await b.locator("dialog[open] input").fill("Community");
        await submit.click();
        await expect(b.locator("#heading")).toContainText("Community");
        await create("Reply to feedback");
        await b.locator("[data-handoff=prepare]").click();
        await submit.click();
        await b.locator('dialog[open] [name=answer]').fill("Unverified private suggestion");
        await submit.click();
        await expect(second).toContainText("Community", { timeout: 10000 });
        await expect(first).toBeFocused();
        await expect(a.locator("#view")).not.toContainText("Unverified private suggestion");
        await a.keyboard.press("Enter");
        await expect(a.locator("#check-title")).toBeFocused();
        await a.locator("[data-check=accept]").click();
        await expect(a.locator("[data-check=share]")).toBeVisible();
        assert.equal((await snapshot()).messages.length, 2);
      } else {
        await expect(first).toBeVisible();
        await expect(second).toBeVisible();
        await expect(a.locator(".inbox-reply")).toContainText("Draft release notes");
        await expect(a.locator(".inbox-review")).toContainText("Reply to feedback");
        assert(await a.evaluate(() => document.documentElement.scrollWidth <= innerWidth &&
          document.querySelector("#view").scrollWidth <= document.querySelector("#view").clientWidth));
        const b = await page("#inbox/messages");
        const messages = a.locator('.inbox-sections [href="#inbox/messages"]');
        await expect(messages).toContainText("2");
        await messages.press("Enter");
        await expect(a.locator(".channel-summary")).toHaveCount(2);
        await expect(a.locator(".catchup")).not.toContainText("Unverified private suggestion");
        const firstPost = a.locator('[href="#channel/C-1/M-1/catchup"]');
        await firstPost.press("Enter");
        await expect(a.locator("#message-M-1")).toBeFocused();
        const back = a.getByText("Back to messages", {exact:true});
        await back.press("Enter");
        const row = id => a.locator('[data-catchup="C-'+id+'"]');
        await expect(row(1).locator("h3 a")).toBeFocused();
        const send = async (body, parentID = "") => {
          const {workspaceID} = await snapshot();
          const res = await fetch(url+"api/workspace/messages", {method:"POST",
            headers:{"X-Workspace-ID":workspaceID,"Content-Type":"application/json"},
            body:JSON.stringify({channelID:"C-1", body, parentID})});
          assert(res.ok);
        };
        await send("Check heading", "M-1");
        for(let i=0;i<25;i++) await send("Long post " + i + " " + "x".repeat(130));
        await expect(messages).toContainText("28");
        await expect(a.locator("#nav .inbox-count")).toHaveText("2");
        await expect(row(1).locator("a[href$='/catchup']")).toHaveCount(3);
        await expect(row(1).locator("h3 a")).toBeFocused();
        assert(await a.locator("#view").evaluate(el=>el.scrollWidth<=el.clientWidth));
        if(process.env.WORKNGN_INBOX_SHOTS) await a.screenshot({path:path.join(process.env.WORKNGN_INBOX_SHOTS,engine.name()+".png")});
        await row(1).locator('[href="#thread/M-1/M-3/catchup"]').press("Enter");
        await expect(a.locator("#message-M-3")).toBeFocused();
        await expect(a.locator("#message-M-3")).toContainText("Check heading");
        await a.getByText("Next new", {exact:true}).press("Enter");
        await expect(a.locator("#message-M-4")).toBeFocused();
        await back.press("Enter");
        const mark = id => row(id).locator("button");
        await a.route("**/api/workspace/channels/C-1/read", async route => {
          assert.equal(route.request().postDataJSON().through,"M-28");
          await send("Later reply","M-1");
          await route.continue();
        },{times:1});
        await mark(1).press("Enter");
        await expect(row(1)).toContainText("1 new");
        await expect(row(1)).toContainText("Later reply");
        await expect(b.locator('[data-catchup="C-1"]')).toContainText("1 new");
        await mark(1).press("Enter");
        await expect(row(2).locator("h3 a")).toBeFocused();
        await mark(2).press("Enter");
        await expect(a.locator(".catchup")).toContainText("All caught up");
        await expect(messages).toBeFocused();
        await expect(b.locator(".catchup")).toContainText("All caught up");
        await expect(a.locator("#nav .inbox-count")).toHaveText("2");
        await a.locator('.inbox-sections [href="#inbox"]').press("Enter");
        await a.locator('.inbox nav [href="#inbox/reply"]').press("Enter");
        await expect(second).toHaveCount(0);
        await a.locator(".inbox-thread").click();
        await expect(a.locator("#message-M-1")).toBeFocused();
        await a.goBack();
        await first.click();
        await a.locator("[data-check=share]").click();
        await expect(a.locator('[data-check=share]')).toHaveCount(0);
        await a.goBack();
        await expect(first).toHaveCount(0);
        await a.locator('.inbox nav [href="#inbox"]').click();
        await second.click();
        await expect(a.locator("#handoff-title")).toBeFocused();
        await a.locator("[data-handoff=accept]").click();
        await a.keyboard.press("Escape");
        await expect(a.locator("[data-handoff=accept]")).toBeVisible();
        assert.equal((await snapshot()).messages.length, 30);
        // Fill the inbox with additional small, local human reviews.
        const { workspaceID } = await snapshot();
        for (let i = 0; i < 32; i++) {
          const response = await fetch(url + "api/workspace/items", {
            method: "POST", headers: { "X-Workspace-ID": workspaceID, "Content-Type": "application/json" },
            body: JSON.stringify({ projectID: i % 2 ? "P-2" : "P-1", status: "review", title: "Decide " + (i + 1) + " " + "x".repeat(175) }),
          });
          assert.equal(response.status, 200);
        }
        await a.goBack();
        await a.locator("#refresh").click();
        await expect(a.locator(".inbox-item")).toHaveCount(33, { timeout: 10000 });
        // A live update can already have filled the list when Refresh starts.
        // Hold that response until the keyboard user reaches the last ticket.
        const refresh = a.locator("#refresh");
        await expect(refresh).toBeEnabled();
        let release;
        const held = new Promise(resolve => { release = resolve; });
        await a.route("**/api/workspace", async route => {
          await held;
          await route.continue();
        });
        await refresh.click();
        await expect(refresh).toBeDisabled();
        const last = a.locator(".inbox-item").last();
        await last.focus();
        release();
        await expect(refresh).toBeEnabled();
        await expect(last).toBeFocused();
        await expect(last).toBeInViewport();
        assert(await a.evaluate(() => document.querySelector("#view").scrollWidth <= document.querySelector("#view").clientWidth));
        await a.keyboard.press("Enter");
        await expect(a.locator(".detail-top .number")).toHaveText("WNG-34");
      }
    } finally {
      helper.stdin.end();
      await Promise.all(clients.splice(0).map(p => p.close()));
      assert.equal((await stopped)[0], 0);
    }
  }
  try {
    await open(false);
    await open(true);
    assert.deepEqual(errors, []);
    console.log(engine.name(), "live inbox and offline restart passed");
  } finally { await browser.close(); }
}

(async () => {
  const tmp = fs.mkdtempSync(path.join(os.tmpdir(), "workngn-inbox-"));
  try {
    const binary = path.join(tmp, "server");
    execFileSync("go", ["build", "-o", binary, "."]);
    await check(chromium, 1280, tmp, binary);
    await check(webkit, 390, tmp, binary);
  } finally { fs.rmSync(tmp, { recursive: true, force: true }); }
})().catch(error => { console.error(error); process.exitCode = 1; });
