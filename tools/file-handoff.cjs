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
  fs.mkdirSync(path.join(repo,"lib"));
  fs.writeFileSync(path.join(repo,"lib/test.js"), "// committed test\n");
  git("add", "layout.css", "lib/test.js");
  git("-c", "user.name=Test", "-c", "user.email=fixture@example.invalid", "commit", "-qm", "Initial");
  const head = git("rev-parse", "HEAD");
  fs.writeFileSync(source, "staged\n");
  git("add","layout.css");
  fs.writeFileSync(source, "unsaved\n");
  const dirty = git("status","--porcelain");
  const index = git("write-tree");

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
    const post = async (route, payload) => {
      const response = await fetch(origin + "api/workspace/" + route, {
        method: "POST", headers, body: JSON.stringify(payload)
      });
      assert.equal(response.status, 200);
      return response.json();
    };
    await post("projects", {name: "Newsletter"});
    await post("messages", {channelID: "C-1", body: "Enhance contrast"});
    const project = await post("items", {projectID: "P-1", messageID: "M-1", title: "Parallel task"});
    await post("items/WNG-1/review", {action: "create", expectedItem: project.items[0]});
    browser = await engine.launch({headless: true});
    const page = await browser.newPage({ viewport: { width: 1024, height: 720 } });
    page.setDefaultTimeout(5000);
    let decline = true;
    let expire = true;
    let declineShare = true;
    await page.exposeFunction("testBridge", async message => {
      assert.equal(message.workspaceID, workspaceID);
      assert.match(message.ticketID, /^WNG-[123]$/);
      const { action } = JSON.parse(message.body);
      if (action === "select") return { status: 200, body: JSON.stringify(
        message.ticketID === "WNG-1" ? { path: "layout.css" } : { paths: ["lib/test.js", "layout.css"] }) };
      if (action === "share" && declineShare) {
        declineShare = false;
        return { status: 409, body: JSON.stringify({ cancelled: true }) };
      }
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
      window.drafts = [];
      window.webkit = { messageHandlers: {
        workngnDraft: { postMessage: data => {
          window.drafts.push(data);
          return new Promise(resolve => { window.dismiss = resolve; });
        } },
        workngnHandoff: { postMessage: window.testBridge } } };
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
    const save = data => fs.writeFileSync(path.join(store, "publication-" + data.commit + ".json"),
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
    async function prepare(id) {
      await page.goto(origin + "#" + id);
      await press("select");
      await expect(field("prepare")).toBeVisible();
      assert.equal(await field("path").textContent(), "lib/test.js\nlayout.css");
      assert.equal(await field("content").textContent(), "// committed test\n");
      assert.equal(await field("content-1").textContent(), base);
      assert(await page.evaluate(() => document.querySelector("main").scrollWidth <= document.querySelector("main").clientWidth));
      await press("prepare");
      await expect(field("heading")).toHaveText("Copy prepared");
      const location = await field("folder").textContent();
      assert(location.startsWith(home + "/") && location.endsWith("/files"));
      assert.deepEqual(fs.readdirSync(location).sort(), ["TASK.txt", "layout.css", "lib"]);
      return location;
    }
    const retained = await prepare("WNG-2");
    const active = await prepare("WNG-3");
    assert.notEqual(retained, active);
    fs.writeFileSync(path.join(active, "layout.css"), base.replace("red","gold"));
    fs.writeFileSync(path.join(active, "lib/test.js"), "// regression\n");
    fs.writeFileSync(path.join(active, "extra.js"), "// unrelated\n");
    await press("review");
    await expect(field("reload")).toBeVisible();
    fs.unlinkSync(path.join(active,"extra.js"));
    await page.reload();
    await press("review");
    await expect(field("patch")).toContainText("+// regression");
    await expect(field("patch")).toContainText("+body { color: gold; }");
    const reviewed = await field("commit").textContent();
    await page.goto(origin + "#WNG-2");
    await expect(field("heading")).toHaveText("Copy prepared");
    assert.equal(fs.readFileSync(path.join(retained,"layout.css"),"utf8"),base);
    await press("cancel");
    await expect(field("heading")).toHaveText("Handoff cancelled");
    assert(fs.existsSync(retained));
    await page.goto(origin + "#WNG-3");
    await expect(field("commit")).toHaveText(reviewed);
    await observer.goto(origin + "#WNG-3");
    await observer.reload(); // A hash change alone retains the public backlog snapshot.
    await expect(observer.locator("#ticket")).toContainText("Private file handoff");
    assert.doesNotMatch(JSON.stringify(await state()), /lib\/test\.js|regression|gold/);
    fs.writeFileSync(path.join(active,"lib/test.js"),"// revised\n");
    await press("accept");
    await expect(field("reload")).toBeVisible();
    await page.reload();
    await press("review");
    await expect(field("patch")).toContainText("+// revised");
    await press("accept");
    await expect(field("heading")).toHaveText("Accepted locally");
    await expect(page.locator(".file-handoff")).toContainText("No GitHub result saved");
    await expect(page.locator(".file-handoff .publication")).toHaveCount(0);
    const accepted = await field("commit").textContent();
    assert.notEqual(accepted,reviewed);
    await expect(page.locator(".draft-preview")).not.toContainText("coordinated edits");
    const draft = page.locator("#draft-preview");
    await draft.evaluate(button => button.click());
    assert.deepEqual(await page.evaluate(() => window.drafts), []);
    await draft.focus();
    await page.keyboard.press("Enter");
    await expect(draft).toBeDisabled();
    assert.deepEqual(await page.evaluate(() => window.drafts), [{ workspaceID, ticketID: "WNG-3", commit: accepted }]);
    await page.evaluate(() => window.dismiss(true));
    await expect(draft).toBeFocused();
    const multi = { ...receipt, ticketID: "WNG-3", commit: accepted, head: "workngn/WNG-3-" + accepted,
      url: "https://github.com/sample/project/pull/18" };
    save(multi);
    await page.reload();
    await expect(saved).toContainText(multi.url);
    await expect(saved.locator("a")).toHaveCount(0);
    await observer.reload();
    await expect(observer.locator("#ticket")).toContainText("Private file handoff");
    await expect(observer.locator("body")).not.toContainText(multi.url);
    await expect(observer.locator("#draft-preview")).toHaveCount(0);
    await expect(observer.locator("#github-status")).toHaveCount(0);
    const status = page.locator("#github-status");
    for (const width of [375, 1040]) {
      await page.setViewportSize({ width, height: 740 });
      await status.evaluate(button => button.click());
      assert.deepEqual(await page.evaluate(() => window.drafts), []);
      await status.focus();
      await page.keyboard.press("Enter");
      await expect(status).toBeDisabled();
      assert.deepEqual(await page.evaluate(() => window.drafts.splice(0)), [{ workspaceID, ticketID: "WNG-3", action: "status" }]);
      await page.evaluate(() => window.dismiss(true));
      await expect(status).toBeFocused();
      assert(await page.locator(".draft-preview").evaluate(el => el.scrollWidth <= el.clientWidth));
      if (process.env.WORKNGN_STATUS_SHOTS) await page.screenshot({
        path: path.join(process.env.WORKNGN_STATUS_SHOTS, width + "-" + engine.name() + ".png"),
      });
    }
    // The native helper can read an existing receipt while the app holds
    // its directory lock. Simulate a GET-only remote using private files.
    const publisher = binary + "-publish";
    const params = ["-while-open", "-repo", repo, "-data", store, "-ticket", multi.ticketID];
    const lookup = () => JSON.parse(execFileSync(publisher, ["status", ...params], { env, encoding: "utf8" }));
    const offline = lookup();
    assert.equal(offline.receipt.commit, accepted);
    assert.equal(offline.receipt.url, multi.url);
    const gh = path.join(home, "fake-gh");
    const config = path.join(home, "private");
    fs.mkdirSync(config, { mode: 0o700 });
    const repoInfo = { full_name: multi.repository };
    fs.writeFileSync(path.join(config, "pull"), JSON.stringify({
      html_url: multi.url, number: 18, draft: false, merged: true, state: "closed", merge_commit_sha: multi.mergeCommit,
      head: { repo: repoInfo, ref: multi.head, sha: accepted },
      base: { repo: repoInfo, ref: multi.base, sha: head.trim() },
    }));
    fs.writeFileSync(gh, `#!/bin/sh
set -eu
cd "$GH_CONFIG_DIR"
case "$5 $6" in
 "GET repos/sample/project/pulls/18") cat pull;;
 "GET repos/sample/project/commits/${accepted}/check-runs?"*) echo '{"total_count":1,"check_runs":[{"id":1,"head_sha":"${accepted}","status":"completed","conclusion":"success"}]}';;
 "GET repos/sample/project/commits/${accepted}/status?"*) echo '{"total_count":0,"statuses":[],"sha":"${accepted}"}';;
 *) exit 1;;
esac
`, { mode: 0o700 });
    const result = execFileSync(publisher, ["refresh", ...params, "-snapshot", offline.snapshot, "-commit", accepted,
      "-repository", multi.repository, "-base", multi.base, "-gh", gh, "-gh-config", config, "-git", "/usr/bin/git"],
      { env, encoding: "utf8" });
    for (const part of ["Temporary GitHub result", multi.url + " merged", accepted, multi.mergeCommit, "1 passed", "UTC"]) {
      assert(result.includes(part));
    }
    assert.deepEqual(lookup(), offline);
    await expect(saved).toContainText("2 passed");
    assert(!JSON.stringify(await state()).includes(multi.url));
    const summary = "Project ticket WNG-1 · Git review WNG-3 accepted locally. No merge or push.";
    await expect(field("summary")).toHaveText(summary);
    const thread = () => fetch(origin + "api/workspace").then(r => r.json()).then(w => w.messages);
    await press("share");
    await expect(field("share")).toBeFocused();
    assert.equal((await thread()).length, 1);
    await press("share");
    await expect(field("share")).toHaveCount(0);
    const messages = await thread();
    assert.equal(messages.length, 2);
    assert.equal(messages[1].parentID, "M-1");
    assert.equal(messages[1].body, summary);
    assert.equal(git("diff","--name-only",head.trim(),accepted),"layout.css\nlib/test.js\n");
    assert.equal(git("rev-parse", "HEAD"), head);
    assert.equal(git("status","--porcelain"),dirty);
    assert.equal(git("write-tree"),index);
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
    execFileSync("go", ["build", "-o", binary + "-publish", "./cmd/workngn-publish"]);
    for (const engine of [chromium, webkit]) await test(engine, path.join(root, engine.name()), binary);
  } finally {
    fs.rmSync(root, { recursive: true, force: true });
  }
})().catch(error => { console.error(error); process.exitCode = 1; });
