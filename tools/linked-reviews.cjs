// Two-window project → Git → thread journey. Requires local @playwright/test
// and installed Chromium/WebKit. Only the disposable loopback helper is used.
const { chromium, webkit, expect } = require("@playwright/test");
const assert = require("node:assert/strict");
const { execFileSync, spawn } = require("node:child_process");
const { once } = require("node:events");
const { createInterface } = require("node:readline");
const fs = require("node:fs");
const os = require("node:os");
const path = require("node:path");

async function test(engine, home, binary) {
  const repo = path.join(home, "checkout");
  fs.mkdirSync(repo, { recursive: true, mode: 0o700 });
  const env = { HOME: home, TMPDIR: home, PATH: "/usr/bin:/bin", GIT_CONFIG_NOSYSTEM: "1", GIT_CONFIG_GLOBAL: "/dev/null" };
  const git = (...args) => execFileSync("/usr/bin/git", args, { cwd: repo, env, encoding: "utf8" });
  git("init", "-q", "-b", "main", "--template=");
  git("-c", "user.name=Test", "-c", "user.email=fixture@example.invalid", "commit", "-qm", "Initial", "--allow-empty");
  const head = git("rev-parse", "HEAD");
  const child = spawn(binary, ["-desktop", "-repo", repo, "-listen", "127.0.0.1:0"], { env, stdio: ["pipe", "pipe", "ignore"] });
  const done = once(child, "exit");
  const lines = createInterface({ input: child.stdout });
  let browser;
  try {
    const [origin] = await Promise.race([once(lines, "line"), done]);
    assert.match(origin, /^http:\/\/127\.0\.0\.1:\d+\/$/);
    const workspace = () => fetch(origin + "api/workspace").then(r => r.json());
    const state = () => fetch(origin + "api/state").then(r => r.json());
    const { workspaceID } = await workspace();
    const post = async (route, body) => {
      const response = await fetch(origin + "api/" + route, {
        method: "POST", headers: { "Content-Type": "application/json", "X-Workspace-ID": workspaceID },
        body: JSON.stringify(body),
      });
      assert.equal(response.status, 200);
      return response.json();
    };
    // Number the two sets of tickets independently and start from a reply.
    await post("tickets", { title: "Existing Git ticket", provider: "demo" });
    await post("workspace/projects", { name: "Newsroom" });
    await post("workspace/messages", { channelID: "C-1", body: "Layout ideas" });
    await post("workspace/messages", { channelID: "C-1", parentID: "M-1", body: "Ensure headings fit" });
    const draft = {
      messageID: "M-2", projectID: "P-1", title: "Handle narrow screens", description: "Wrap the <title> tag.",
      status: "in_progress", priority: "high", assigneeID: "me",
    };
    await post("workspace/items", draft);
    const project = origin + "workspace/#item/WNG-1";
    browser = await engine.launch();
    const page = await browser.newPage({ viewport: { width: 1180, height: 820 } });
    const other = await browser.newPage({ viewport: { width: 390, height: 760 } });
    const errors = [];
    for (const p of [page, other]) {
      p.on("pageerror", err => errors.push(err.message));
      await p.goto(project);
      await expect(p.locator("[data-review]")).toContainText(draft.description);
    }
    const endpoint = "**/api/workspace/items/WNG-1/review";
    // Edit while the first window's exact snapshot is on its way to the server.
    await page.route(endpoint, async route => {
      await other.locator('[data-action="edit"]').click();
      await other.locator('dialog input[name="title"]').fill("Use a shorter heading");
      await other.locator('dialog button[type="submit"]').click();
      await expect(other.locator("dialog")).not.toBeVisible();
      await route.continue();
    }, { times: 1 });
    const rejected = page.waitForResponse(endpoint);
    await page.locator("#review-create").click();
    assert.equal((await rejected).status(), 409);
    assert.equal((await state()).tickets.length, 1);
    await page.locator("#refresh:enabled").click();
    await expect(page.locator("[data-review]")).toContainText("Use a shorter heading");
    await page.locator("#review-create").evaluate(button => { button.click(); button.click(); });
    await expect(page.locator("#review-open")).toHaveAttribute("href", "/#WNG-2");
    await expect(other.locator("#review-open")).toBeVisible({ timeout: 10000 });
    const created = (await state()).tickets;
    assert.equal(created.length, 2);
    assert.equal(created[1].status, "backlog");
    assert.equal(created[1].title, "Use a shorter heading");
    assert.equal(created[1].description, draft.description);
    await page.locator("#review-open").press("Enter");
    await expect(page.locator("#review-item")).toHaveAttribute("href", "/workspace/#item/WNG-1");
    await expect(page.locator("#review-thread")).toHaveAttribute("href", "/workspace/#thread/M-1");
    const button = name => page.getByRole("button", { name, exact: true });
    await button("Run demo").click();
    await button("Accept result").click();
    await page.locator("#confirm").click();
    await expect(page.locator("#ticket .accepted")).toBeVisible();
    await expect(other.locator("#review-share")).toBeVisible({ timeout: 10000 });
    assert.equal((await workspace()).messages.length, 2);
    await page.locator("#review-item").click();
    await page.locator("#review-share").click();
    const preview = page.locator("dialog .check-text");
    const summary = "Project ticket WNG-1 · Git review WNG-2 accepted locally. No merge or push.";
    await expect(preview).toHaveText(summary);
    await page.keyboard.press("Escape");
    assert.equal((await workspace()).messages.length, 2);
    await Promise.all([page.locator("#review-share").click(), other.locator("#review-share").click()]);
    await Promise.all([page.locator("#review-confirm").click(), other.locator("#review-confirm").click()]);
    for (const p of [page, other]) {
      await expect(p.locator("#review-reply")).toBeVisible();
      await p.locator("#review-reply").click();
      const reply = p.locator(".message[aria-current=location]");
      await expect(reply.locator("p")).toHaveText(summary);
      await reply.locator('a[href="#item/WNG-1"]').click();
      await expect(p.locator("#review-open")).toBeVisible();
      assert(await p.evaluate(() => document.documentElement.scrollWidth <= innerWidth));
    }
    const saved = await workspace();
    assert.equal(saved.messages.length, 3);
    assert.equal(saved.messages[2].parentID, "M-1");
    assert.equal(saved.items[0].status, draft.status);
    assert.equal(saved.items[0].assigneeID, draft.assigneeID);
    assert.equal(git("rev-parse", "HEAD"), head);
    assert.deepEqual(errors, []);
    console.log(engine.name() + " linked project and Git review passed");
  } finally {
    child.stdin.end();
    await browser?.close();
    await done;
  }
}

(async () => {
  const root = fs.realpathSync(fs.mkdtempSync(path.join(os.tmpdir(), "linked-reviews-")));
  try {
    const binary = path.join(root, "workngn");
    execFileSync("go", ["build", "-o", binary, "."]);
    for (const engine of [chromium, webkit]) await test(engine, path.join(root, engine.name()), binary);
  } finally {
    fs.rmSync(root, { recursive: true, force: true });
  }
})().catch(error => { console.error(error); process.exitCode = 1; });
