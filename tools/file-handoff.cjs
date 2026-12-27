// Optional macOS regression. Requires @playwright/test with Chromium and WebKit.
// Only the native dialog and picker are simulated. The packaged API, Git and
// filesystem are real. No provider or user checkout is needed.
const { chromium, webkit, expect } = require("@playwright/test");
const assert = require("node:assert/strict");
const { execFileSync, spawn } = require("node:child_process");
const { once } = require("node:events");
const { randomBytes } = require("node:crypto");
const fs = require("node:fs");
const os = require("node:os");
const path = require("node:path");
const { createInterface } = require("node:readline");

async function test(engine, home, binary) {
  fs.mkdirSync(home);
  const env = { HOME: home, TMPDIR: home, PATH: "/usr/bin:/bin", GIT_CONFIG_NOSYSTEM: "1", GIT_CONFIG_GLOBAL: "/dev/null" };
  const repo = path.join(home, "checkout");
  fs.mkdirSync(repo);
  const git = (...args) => execFileSync("/usr/bin/git", args, { cwd: repo, env, encoding: "utf8" });
  git("init", "-q", "-b", "main", "--template=");
  const source = path.join(repo, "layout.css");
  const base = "/* <img src=x onerror=alert(1)> */\nbody { color: red; }\n";
  fs.writeFileSync(source, base);
  git("add", "layout.css");
  git("-c", "user.name=Test", "-c", "user.email=fixture@example.invalid", "commit", "-qm", "Initial");
  const head = git("rev-parse", "HEAD");
  fs.writeFileSync(source, "unsaved\n");

  // Use a pipe for the helper's inherited stdin, even when Node uses sockets.
  const child = spawn("/bin/sh", ["-c", 'cat | "$1" -desktop -desktop-handoff -repo "$2" -listen 127.0.0.1:0',
    "test", binary, repo], { env, stdio: ["pipe", "pipe", "ignore"] });
  const exited = once(child, "exit");
  const lines = createInterface({ input: child.stdout });
  const capability = randomBytes(32).toString("hex");
  child.stdin.write(capability + "\n");
  let browser;
  try {
    const [origin] = await Promise.race([once(lines, "line"), exited]);
    assert.match(origin, /^http:\/\/127\.0\.0\.1:\d+\/$/);
    const state = () => fetch(origin + "api/state").then(r => r.json());
    const { workspaceID } = await state();
    const headers = { "Content-Type": "application/json", "X-Workspace-ID": workspaceID };
    for (const title of ["Review color", "Second task"]) {
      const created = await fetch(origin + "api/tickets", { method: "POST", headers,
        body: JSON.stringify({ title, provider: "demo", description: "Improve contrast." }) });
      assert.equal(created.status, 200);
    }
    browser = await engine.launch();
    const page = await browser.newPage({ viewport: { width: 1024, height: 720 } });
    page.setDefaultTimeout(5000);
    let decline = true;
    let expire = true;
    await page.exposeFunction("testBridge", async message => {
      assert.equal(message.workspaceID, workspaceID);
      assert.match(message.ticketID, /^WNG-[12]$/);
      const { action } = JSON.parse(message.body);
      if (action === "select") return { status: 200, body: JSON.stringify({ path: "layout.css" }) };
      if (action === "prepare" && decline) {
        decline = false;
        return { status: 409, body: JSON.stringify({ cancelled: true }) };
      }
      const r = await fetch(origin + "api/tickets/" + message.ticketID + "/handoff", {
        method: "POST", body: message.body, redirect: "error", headers: { ...headers, "X-Workngn-Handoff": capability }
      });
      if (action === "preview" && expire) {
        expire = false;
        const preview = await r.json();
        preview.expiresAt = new Date(0).toISOString();
        return { status: 200, body: JSON.stringify(preview) };
      }
      return { status: r.status, body: await r.text() };
    });
    await page.addInitScript(() => {
      window.webkit = { messageHandlers: { workngnHandoff: { postMessage: window.testBridge } } };
    });
    const field = id => page.locator("#handoff-" + id);
    async function press(id) {
      await field(id).focus();
      await page.keyboard.press("Enter");
    }
    await page.goto(origin + "#WNG-1");
    await press("select");
    await expect(page.locator(".file-handoff")).toContainText("Preview expired");
    await expect(field("select")).toBeFocused();
    await expect(field("content")).toHaveCount(0);
    await press("select");
    await press("dismiss");
    await expect(field("select")).toBeFocused();
    await press("select");
    await expect(field("heading")).toBeFocused();
    assert.equal(await field("content").textContent(), base);
    assert.equal(await field("task").textContent(), "Review color\n\nImprove contrast.\n");
    await expect(field("content").locator("img")).toHaveCount(0);
    const folder = await field("folder").textContent();
    assert(folder.startsWith(home + "/") && folder.endsWith("/files"));
    await press("prepare");
    await expect(field("prepare")).toBeFocused();
    assert(!fs.existsSync(folder));
    await press("prepare");
    await expect(field("heading")).toHaveText("Copy prepared");
    await expect(field("heading")).toBeFocused();
    const copy = path.join(folder, "layout.css");
    assert.equal(fs.readFileSync(copy, "utf8"), base);
    fs.writeFileSync(copy, base.replace("red", "blue"));
    await press("review");
    await expect(field("patch")).toContainText("+body { color: blue; }");
    await expect(field("heading")).toBeFocused();
    const observer = await browser.newPage();
    await observer.goto(origin + "#WNG-1");
    await expect(observer.locator("#ticket")).toContainText("Private file handoff");
    assert(!JSON.stringify(await state()).includes(folder));
    fs.writeFileSync(copy, base.replace("red", "green"));
    await press("accept");
    await expect(field("reload")).toBeVisible();
    await press("reload");
    await press("review");
    await expect(field("patch")).toContainText("+body { color: green; }");
    await press("accept");
    await expect(field("heading")).toHaveText("Accepted locally");
    const commit = await field("commit").textContent();
    await expect(page.locator(".file-handoff")).toContainText("No GitHub result saved");
    assert.match(commit, /^[a-f0-9]{40}$/);
    const store = fs.realpathSync(path.dirname(path.dirname(folder)));
    assert(store.startsWith(home + "/"));
    const receipt = {
      version: 1, ticketID: "WNG-1", commit, repository: "sample/project", base: "main",
      head: "workngn/WNG-1-" + commit, url: "https://github.com/sample/project/pull/12",
      state: "merged", mergeCommit: "a".repeat(40), checks: { known: true, passed: 2 },
      updatedAt: new Date().toISOString()
    };
    const save = data => fs.writeFileSync(path.join(store, "publication-" + commit + ".json"),
      JSON.stringify(data), { mode: 0o600 });
    save(receipt);
    await page.setViewportSize({ width: 480, height: 700 });
    await page.reload();
    await expect(field("commit")).toHaveText(commit);
    await expect(field("heading")).toBeFocused();
    assert(await page.evaluate(() => document.querySelector("main").scrollWidth <= document.querySelector("main").clientWidth));
    const saved = page.locator(".file-handoff .publication");
    await expect(saved).toContainText(receipt.url);
    await expect(saved).toContainText(receipt.mergeCommit);
    await expect(saved).toContainText("2 passed");
    await expect(saved.locator("a")).toHaveCount(0);
    await observer.reload();
    await expect(observer.locator("#ticket")).toContainText("Private file handoff");
    await expect(observer.locator("body")).not.toContainText(receipt.url);
    assert(!JSON.stringify(await state()).includes(receipt.url));
    save({ ...receipt, ticketID: "WNG-2" });
    await page.reload();
    await expect(page.locator(".file-handoff")).toContainText("could not be verified");
    await expect(page.locator("body")).not.toContainText(receipt.url);
    await page.goto(origin + "#WNG-2");
    await press("select");
    await press("prepare");
    const retained = await field("folder").textContent();
    await press("cancel");
    await expect(field("heading")).toHaveText("Handoff cancelled");
    assert(fs.existsSync(retained));
    assert.equal(git("rev-parse", "HEAD"), head);
    assert.equal(fs.readFileSync(source, "utf8"), "unsaved\n");
    console.log(engine.name() + " file handoff passed");
  } finally {
    child.stdin.end();
    await browser?.close();
    await exited;
  }
}

(async () => {
  const root = fs.realpathSync(fs.mkdtempSync(path.join(os.tmpdir(), "file-handoff-")));
  try {
    const binary = path.join(root, "workngn");
    execFileSync("go", ["build", "-o", binary, "."]);
    for (const engine of [chromium, webkit]) await test(engine, path.join(root, engine.name()), binary);
  } finally {
    fs.rmSync(root, { recursive: true, force: true });
  }
})().catch(error => { console.error(error); process.exitCode = 1; });
