// Optional Mac regression with disposable Git, the simulated Codex CLI and a
// test-only bridge. Native picker, trust and approval sheets run in Smoke.swift.
const { chromium, webkit, expect } = require("@playwright/test");
const assert = require("node:assert/strict");
const { execFileSync, spawn } = require("node:child_process");
const { once } = require("node:events");
const { createHash, randomBytes, randomUUID } = require("node:crypto");
const fs = require("node:fs");
const os = require("node:os");
const path = require("node:path");
const { createInterface } = require("node:readline");

async function test(engine, home, binary, linked = false, multi = false) {
  const repo = path.join(home, "checkout");
  const profile = path.join(home, "Library/Application Support/workngn-next/mac-codex");
  const mock = path.join(home, "mock");
  const called = path.join(profile, "called");
  const mode = name => fs.writeFileSync(path.join(profile, "testcase"), name, { mode: 0o600 });
  fs.mkdirSync(repo, { mode: 0o700, recursive: true });
  fs.mkdirSync(profile, { mode: 0o700, recursive: true });
  fs.writeFileSync(path.join(profile, ".workngn-codex"), "Workngn Codex profile v1\n", { mode: 0o600 });
  fs.writeFileSync(mock, fs.readFileSync("internal/providers/testdata/codex.sh"), { mode: 0o700 });
  mode("hang");
  const env = { HOME: home, TMPDIR: home, PATH: "/usr/bin:/bin", GIT_CONFIG_NOSYSTEM: "1", GIT_CONFIG_GLOBAL: "/dev/null" };
  const git = (...args) => execFileSync("/usr/bin/git", args, { cwd: repo, env, encoding: "utf8" });
  git("init", "-q", "-b", "main", "--template=");
  const paths = multi ? ["web/layout.css", "web/list.css"] : ["layout.css"];
  const selection = multi ? { paths } : { path: paths[0] };
  const file = path.join(repo, paths[0]);
  const list = linked ? ".list { display: block; }\n" : ".list { display: grid; }\n";
  if (multi) {
    fs.mkdirSync(path.join(repo, "web"));
    fs.writeFileSync(path.join(repo, paths[1]), list);
  }
  const source = ".ticket { color: red; }\n";
  fs.writeFileSync(file, source);
  git("add", ...paths);
  git("-c", "user.name=Test", "-c", "user.email=fixture@example.invalid", "commit", "-qm", "Fixture");
  const head = git("rev-parse", "HEAD").trim();
  fs.writeFileSync(file, "unsaved\n");
  if (multi) fs.writeFileSync(path.join(repo, paths[1]), "also unsaved\n");
  const child = spawn("/bin/sh", ["-c", 'cat | "$@"', "test", binary, "-desktop", "-desktop-handoff",
    "-desktop-git-codex", "-desktop-request-limit", "2", "-listen", "127.0.0.1:0", "-repo", repo, "-codex-bin", mock, "-codex-home", profile],
    { env, stdio: ["pipe", "pipe", "ignore"] });
  const exited = once(child, "exit");
  const lines = createInterface({ input: child.stdout });
  const owner = randomBytes(32).toString("hex");
  child.stdin.write(randomBytes(32).toString("hex") + "\n" + owner + "\n");
  let browser;
  try {
    const [origin] = await Promise.race([once(lines, "line"), exited]);
    assert.match(origin, /^http:\/\/127\.0\.0\.1:\d+\/$/);
    const state = () => fetch(origin + "api/state").then(r => r.json());
    const { workspaceID } = await state();
    async function request(route, body) {
      const headers = { "X-Workngn-Owner": owner, "X-Workspace-ID": workspaceID, "Content-Type": "application/json" };
      return fetch(origin + route.slice(1), { body, headers, method: body ? "POST" : "GET", redirect: "error" });
    }
    browser = await engine.launch({ headless: true });
    const page = await browser.newPage({ viewport: { width: 1040, height: 740 } });
    page.setDefaultTimeout(10000);
    let preview, nonce, requests = 0, mismatch = multi && linked;
    const ticket = "/api/tickets/WNG-1/";
    const revision = "/api/tickets/WNG-2/";
    let cancelPicker = true, cancelShare = true, cancelSwitch = true;
    await page.exposeFunction("fixture", async message => {
      const { path, body } = message;
      assert(message.workspaceID === workspaceID || (!message.workspaceID && path === "/api/state"));
      if (path === "/api/tickets/select") return { status: 200, body: JSON.stringify(selection) };
      if (linked && path === ticket+"select") {
        if (cancelPicker) {
          cancelPicker = false;
          return { status: 409, body: '{"cancelled":true}' };
        }
        return { status: 200, body: JSON.stringify(selection) };
      }
      if (linked && path === revision+"share" && cancelShare) {
        cancelShare = false;
        return { status: 409, body: '{"cancelled":true,"error":"Cancelled."}' };
      }
      const linkedRoutes = linked ? [ticket+"edit", ticket+"revise", revision+"preview", revision+"run", revision+"accept", revision+"share"] : [];
      assert(["/api/state", "/api/tickets", ticket+"preview", ticket+"run", ticket+"cancel", ticket+"accept", ...linkedRoutes].includes(path));
      const data = JSON.parse(body);
      if (path === "/api/tickets" || path === ticket+"edit") {
        assert.deepEqual(data.path, selection.path);
        assert.deepEqual(data.paths, selection.paths);
      }
      if (path === ticket+"edit") {
        assert.deepEqual(data, selection);
        if (cancelSwitch) {
          cancelSwitch = false;
          return { status: 409, body: '{"cancelled":true,"error":"Kept the offline brief and handoff options. Nothing was sent."}' };
        }
        Object.assign(data, { approved: true, itemID:"WNG-1", base:head });
      }
      if (path.endsWith("/run")) {
        assert(nonce && data.approval === nonce && data.approved === true);
        data.approval = preview.approval;
        nonce = null;
        requests++;
      }
      if (path === ticket+"cancel") {
        const current = await (await request("/api/state")).json();
        assert(data.runID && data.runID === current.tickets[0].runID);
      }
      const r = await request(path, data && JSON.stringify(data));
      let raw = await r.text();
      if (r.ok && path.endsWith("/preview")) {
        preview = JSON.parse(raw);
        if (mismatch) {
          mismatch = false;
          preview.sources.reverse();
        }
        nonce = randomUUID();
        raw = JSON.stringify({ ...preview, approval: nonce });
      }
      assert(!raw.includes(owner));
      return { status: r.status, body: raw, createdID: r.headers.get("X-Ticket-ID") };
    });
    const previews = [];
    await page.exposeFunction("previewFixture", payload => { previews.push(payload); return true; });
    await page.addInitScript(() => {
      window.webkit = { messageHandlers: {
        workngnGitCodex: { postMessage: window.fixture },
        workngnDraft: { postMessage: window.previewFixture },
      } };
    });
    const button = name => page.getByRole("button", { name, exact: true });
    const press = async name => {
      await expect(button(name)).toBeEnabled();
      await button(name).focus();
      await page.keyboard.press("Enter");
    };
    const approve = () => page.locator("#approve").click();
    const capture = async label => {
      if (multi && process.env.WORKNGN_EDIT_SHOTS) {
        await page.screenshot({ path: path.join(process.env.WORKNGN_EDIT_SHOTS, label + "-" + engine.name() + ".png") });
      }
    };
    const checkPreview = async () => {
      assert.equal(previews.length, 0);
      const edit = (await (await request("/api/state")).json()).tickets.find(t => t.status === "accepted");
      for (const width of [375, 1040]) {
        await page.setViewportSize({ width, height: 740 });
        const hint = page.locator(".draft-preview");
        await expect(hint).toContainText("Publishing coordinated edits is disabled");
        await press("Preview GitHub draft…");
        await expect(page.locator("#draft-preview")).toBeEnabled();
        assert.deepEqual(previews.shift(), { workspaceID, ticketID: edit.id, commit: edit.commit });
        assert(await hint.evaluate(el => el.scrollWidth <= el.clientWidth));
        await capture((linked ? "revision-" : "preview-") + width);
      }
      // Run the same read-only helper as the native sheet. All transport is
      // confined to the disposable clone and a GET-only local script.
      const remote = path.join(home, "base.git");
      git("clone", "-q", "--bare", "--no-local", "--single-branch", "-b", "main", repo, remote);
      const mockGit = path.join(home, "fixture-git");
      const mockGH = path.join(home, "fixture-gh");
      fs.writeFileSync(mockGit, `#!/bin/sh
set -eu
export GIT_ALLOW_PROTOCOL=file
exec /usr/bin/git -c "url.file://$(dirname "$0")/base.git.insteadOf=https://github.com/sample/project.git" "$@"
`, { mode: 0o700 });
      fs.writeFileSync(mockGH, `#!/bin/sh
set -eu
case "$5 $6" in
  "GET repos/sample/project") echo '{"full_name":"sample/project","visibility":"private","private":true,"permissions":{"push":true}}';;
  "GET repos/sample/project/pulls?"*) echo '[]';;
  *) exit 1;;
esac
`, { mode: 0o700 });
      fs.mkdirSync(path.join(home, "config"), { mode: 0o700 });
      const data = path.join(path.dirname(profile), createHash("sha256").update(repo).digest("hex"));
      const output = execFileSync(binary + "-publish", ["preview", "-while-open", "-repo", repo, "-data", data,
        "-ticket", edit.id, "-commit", edit.commit, "-repository", "sample/project", "-base", "main",
        "-git", mockGit, "-gh", mockGH, "-gh-config", home + "/config"], { env, encoding: "utf8" });
      assert(output.startsWith("Read-only coordinated Codex preview. Draft creation is disabled."));
      assert(output.includes("sample/project (private)"));
      assert(output.includes(git("cat-file", "commit", edit.commit)));
      assert(output.endsWith("Exact diff\n" + edit.patch));
      for (const file of paths) {
        const label = git("rev-parse", head + ":" + file) === git("rev-parse", edit.commit + ":" + file)
          ? "Unchanged context" : "Changed file";
        assert(output.includes(label.padEnd(20) + file + " ("));
        assert(output.includes(git("show", edit.commit + ":" + file)));
      }
      assert(!output.includes("unsaved") && !output.includes("Private edit"));
      assert.equal(git("--git-dir=" + remote, "for-each-ref", "refs/heads/workngn"), "");
    };
    const verifyCheckout = () => {
      assert.equal(git("rev-parse", "HEAD").trim(), head);
      assert.equal(fs.readFileSync(file, "utf8"), "unsaved\n");
      if (multi) assert.equal(fs.readFileSync(path.join(repo, paths[1]), "utf8"), "also unsaved\n");
    };
    if (linked) {
      const seed = async (path, body) => {
        const r = await fetch(origin + "api/workspace/" + path, {
          method: "POST", body: JSON.stringify(body), headers: { "Content-Type": "application/json", "X-Workspace-ID": workspaceID },
        });
        assert.equal(r.status, 200);
      };
      const workspace = () => fetch(origin + "api/workspace").then(r => r.json());
      await seed("projects", { name: "Dashboard" });
      await seed("messages", { channelID: "C-1", body: "Support mobile." });
      await seed("agents", { name:"Morgan", role:"Editor", provider:"codex", instructions:"Private profile instructions" });
      await seed("items", { projectID: "P-1", messageID: "M-1", title: "Wrap titles", description: "Fix overflow.", assigneeID:"A-1" });
      const observer = await browser.newPage({ viewport: { width: 390, height: 740 } });
      await observer.goto(origin + "workspace/#item/WNG-1");
      const guide = observer.locator(".checkout-guide");
      const check = observer.locator("#check-checkout");
      const shot = async label => {
        const panel = observer.locator("[data-review]");
        assert(await panel.evaluate(el => el.scrollWidth <= el.clientWidth));
        if (process.env.WORKNGN_EDIT_SHOTS) await panel.screenshot({
          path:path.join(process.env.WORKNGN_EDIT_SHOTS, label + "-" + engine.name() + ".png")
        });
      };
      await expect(guide).toContainText("Create the Git review");
      await observer.route("**/api/workspace?checkout", route => route.fulfill({
        status:503,json:{error:"Cannot read the Git checkout."}
      }), {times:1});
      await check.press("Enter");
      await expect(guide).toContainText("Open Git Checkout");
      await check.press("Enter");
      await expect(guide).toContainText("Checkout readable");
      await expect(check).toBeFocused();
      assert.equal((await state()).tickets.length,0);
      await observer.locator("#review-create").click();
      await expect(observer.locator("#review-open")).toHaveAttribute("href", "/#WNG-1");
      await seed("items/WNG-1", {title:"Updated scope"});
      await check.press("Enter");
      await expect(guide).toContainText("Compare");
      await shot("changed");
      await guide.getByRole("button",{name:"Edit project ticket"}).press("Enter");
      await observer.locator('dialog[open] [name="title"]').fill("Wrap titles");
      await observer.getByRole("button",{name:"Save changes"}).press("Enter");
      await expect(guide).toContainText("Choose files next");
      await expect(guide).not.toContainText("Private profile instructions");
      const offlineSnapshot = {...await workspace(), checkout:"offline"};
      await observer.route("**/api/workspace?checkout", route => route.fulfill({json:offlineSnapshot}), {times:1});
      await check.press("Enter");
      await expect(guide).toContainText("Connect Codex for this checkout");
      await check.press("Enter");
      await expect(guide).toContainText("Choose files next");
      await observer.setViewportSize({width:1100,height:790});
      await shot("matched");
      assert.equal(requests,0);
      assert(!fs.existsSync(called));
      // Offline Mac windows expose only the file handoff bridge. The guide
      // should allow reconnecting later without reserving the brief now.
      const offline = await browser.newPage({ viewport: { width: 390, height: 740 } });
      const demo = await state();
      demo.codex = {enabled:false};
      await offline.route("**/api/state", route => route.fulfill({json:demo}));
      await offline.addInitScript(() => {
        window.webkit = { messageHandlers: { workngnHandoff: {postMessage: () => { throw Error(); }} } };
      });
      await offline.goto(origin + "#WNG-1");
      await expect(offline.locator("#ticket")).toContainText("Connect Codex for this checkout");
      await expect(offline.locator("#review-edit")).toHaveCount(0);
      await expect(offline.getByRole("button",{name:"Run demo",exact:true})).toBeEnabled();
      await offline.close();
      await page.goto(origin + "#WNG-1");
      await page.locator("#review-edit").press("Enter");
      await expect(page.locator("#review-edit")).toBeEnabled();
      assert.equal((await state()).tickets[0].provider, "demo");
      await page.locator("#review-edit").click();
      await expect(page.locator("#error")).toContainText("Kept the offline brief");
      await expect(page.locator("#review-edit")).toBeFocused();
      await expect(button("Run demo")).toBeEnabled();
      assert.equal((await state()).tickets[0].provider, "demo");
      assert.equal(requests, 0);
      assert(!fs.existsSync(called));
      await page.locator("#review-edit").press("Enter");
      await expect(page.locator("#ticket")).toContainText(multi ? "Coordinated edit · 2 files" : "Single-file edit");
      assert(!fs.existsSync(called));
      await check.press("Enter");
      await expect(guide).toContainText("Files selected");
      await expect(guide).not.toContainText("layout.css");
      mode(multi ? "coordinated" : "edit");
      await press("Preview request");
      if (multi) {
        await expect(page.locator("#error")).toContainText("does not match");
        await expect(page.locator("#consent")).not.toBeVisible();
        assert(!fs.existsSync(called));
        await press("Preview request");
        await expect(page.locator("#source-heading-2")).toHaveText(paths[1]);
        assert.equal(await page.locator("#source-text-2").textContent(), list);
        await page.locator("#source-text-2").scrollIntoViewIfNeeded();
        await capture("disclosure");
      }
      await expect(page.locator("#ticket-text")).toContainText("Wrap titles");
      assert.equal(await page.locator("#source-text").textContent(), source);
      await approve();
      await expect(page.locator("#ticket .patch")).toContainText("overflow-wrap: anywhere", { timeout: 12000 });
      if (multi) await expect(page.locator("#ticket .edit-files .modified")).toHaveCount(2);
      await press("Request revision");
      await page.locator("#feedback").fill("Add focus outline");
      await press("Save feedback");
      await expect(page.locator("#ticket")).toContainText("Feedback on WNG-1");
      await expect(observer.locator("#review-open")).toHaveAttribute("href", "/#WNG-2", { timeout: 10000 });
      assert.equal(requests, 1);
      mode(multi ? "coordinated-revision" : "revision");
      await press("Preview request");
      await expect(page.locator("#source-text")).toContainText("overflow-wrap: anywhere");
      if (multi) {
        await expect(page.locator("#source-heading-2")).toContainText("Previous proposal");
        await expect(page.locator("#source-text-2")).toContainText("display: grid");
      }
      await expect(page.locator("#ticket-text")).toContainText("Add focus outline");
      assert.equal(requests, 1);
      await approve();
      await expect(page.locator("#ticket .patch")).toContainText("focus-visible", { timeout: 12000 });
      // The revision has a different Git ID. Follow it from the project
      // workspace, including the guard for an unsent channel draft.
      await page.goto(origin + "workspace/#channel/C-1");
      await page.locator(".composer textarea").fill("Unsent thought");
      await page.locator('#nav a[href="#agents"]').press("Enter");
      const activity = page.locator(".git-activity");
      const openEdit = activity.locator("[data-open-git]");
      await expect(openEdit).toHaveAttribute("href", "/#WNG-2");
      await expect(activity).toContainText("Needs review");
      assert(!/layout\.css|focus-visible|Add focus outline|Fix overflow|Unsent thought/.test(await activity.innerText()));
      await openEdit.press("Enter");
      await expect(page.locator("dialog[open]")).toContainText("Leave your drafts?");
      await page.keyboard.press("Escape");
      await expect(openEdit).toBeFocused();
      await openEdit.press("Enter");
      await page.getByText("Leave and open Git review").press("Enter");
      await expect(page).toHaveURL(origin + "#WNG-2");
      await expect(page.locator("#ticket .patch")).toContainText("focus-visible");
      await page.locator("#review-item").press("Enter");
      await expect(page).toHaveURL(origin + "workspace/#item/WNG-1/review");
      await expect(page.locator("#review-title")).toBeFocused();
      await page.locator("#review-open").press("Enter");
      await expect(page.locator("#ticket .patch")).toContainText("focus-visible");
      assert.equal(requests, 2);
      await press("Accept result");
      if (multi) await expect(page.locator("#confirm-text")).toContainText(paths[1] + " · Changed");
      await page.locator("#confirm").click();
      await expect(page.locator("#review-edit-share")).toBeVisible();
      await expect(observer.locator("[data-review]")).toContainText("Accepted locally", { timeout: 10000 });
      await expect(observer.locator("#review-share")).toHaveCount(0);
      const saved = await workspace();
      assert(!saved.reviews[0].summary);
      assert.equal(saved.messages.length, 1);
      assert.deepEqual((await state()).tickets, [
        { id: "WNG-1", edit: true, status: "review" }, { id: "WNG-2", edit: true, status: "accepted" },
      ]);
      await page.locator("#review-edit-share").click();
      await expect(page.locator("#error")).toContainText("Cancelled.");
      assert.equal((await workspace()).messages.length, 1);
      await page.locator("#review-edit-share").click();
      await expect(page.locator("#review-thread")).toHaveAttribute("href", "/workspace/#thread/M-1/M-2/review");
      await expect(observer.locator("#review-reply")).toBeVisible({ timeout: 10000 });
      const published = await workspace();
      assert.equal(published.messages.length, 2);
      assert.equal(published.messages[1].body, "Project ticket WNG-1 · Git review WNG-2 accepted locally. No merge or push.");
      assert(!JSON.stringify(published).match(/layout\.css|focus-visible|Add focus outline/));
      assert.equal(requests, 2);
      await observer.goto(origin + "workspace/#agents");
      const dashboard = observer.locator(".git-activity");
      await expect(dashboard).toContainText("Accepted locally");
      await expect(dashboard).toContainText("Shared");
      for (const width of [390, 1180]) {
        await observer.setViewportSize({ width, height: 800 });
        assert(await observer.locator("#agents-panel").evaluate(el => el.scrollWidth <= el.clientWidth));
        if (process.env.WORKNGN_AGENT_SHOTS) await observer.screenshot({
          path: path.join(process.env.WORKNGN_AGENT_SHOTS, engine.name() + "-" + width + ".png"),
        });
      }
      await dashboard.getByText("Project ticket WNG-1").press("Enter");
      await expect(observer.locator("#review-title")).toBeFocused();
      if (multi) await checkPreview();
      verifyCheckout();
      console.log(engine.name() + (multi ? " coordinated" : "") + " linked Git edit and revision passed");
      return;
    }
    await page.goto(origin);
    await expect(page.locator("#account")).toContainText("Account fingerprint");
    await expect(page.locator("#account")).toContainText("2 of 2 remaining");
    await expect(page.locator("[value=demo]")).toBeChecked();
    await page.locator("#title").fill("Private edit");
    await page.locator("#description").fill("Fix overflow.");
    await page.locator("#codex-choice input").check();
    await expect(page.locator("#submit")).toBeDisabled();
    await press("Choose tracked files…");
    await expect(page.locator("#file-path")).toHaveValue(paths.join("\n"));
    await page.locator("#submit").click();
    await press("Preview request");
    await expect(page.locator("#consent-title")).toBeFocused();
    assert.equal(await page.locator("#source-text").textContent(), source);
    if (multi) assert.equal(await page.locator("#source-text-2").textContent(), list);
    assert.equal(await page.locator("#instructions").textContent(), preview.instructions);
    assert.equal(await page.locator("#prompt").textContent(), preview.prompt);
    await expect(page.locator("#consent")).toContainText("Charges may apply");
    for (const value of ["2 of 2 remaining", preview.account, preview.model, preview.version, preview.plan, head]) {
      await expect(page.locator("#consent dl")).toContainText(value);
    }
    assert(!fs.existsSync(called));
    assert((await request("/api/codex/check", "{}")).ok);
    await approve();
    await expect(page.locator("#error")).toContainText("Preview");
    assert(!fs.existsSync(called));
    await press("Preview request");
    await approve();
    await expect.poll(() => fs.existsSync(called)).toBe(true);
    await press("Stop run");
    await expect(page.locator("#ticket .failed")).toBeVisible();
    await expect(page.locator(".run-log")).toContainText("Stopped");
    await expect(page.locator("#account")).toContainText("1 of 2 remaining");
    assert.equal(requests, 2);
    mode(multi ? "coordinated" : "edit");
    await page.setViewportSize({ width: multi ? 390 : 480, height: 710 });
    await press("Preview request");
    await expect(page.locator("#consent")).toBeVisible();
    await expect(page.locator("#consent dl")).toContainText("1 of 2 remaining");
    assert(await page.evaluate(() => document.querySelector("#consent").scrollWidth <= document.querySelector("#consent").clientWidth));
    await approve();
    await expect(page.locator("#ticket .patch")).toContainText("overflow-wrap: anywhere", { timeout: 12000 });
    await expect(page.locator("#ticket")).toContainText("0 of 2 remaining");
    await expect(button("Request revision")).toHaveCount(0);
    await expect(page.locator("#codex-choice input")).toBeDisabled();
    if (multi) {
      await expect(page.locator("#ticket .edit-files span")).toHaveText(["Changed", "Unchanged"]);
      await page.locator("#ticket .edit-files").scrollIntoViewIfNeeded();
      await capture("mobile-review");
    }
    await press("Accept result");
    if (multi) await expect(page.locator("#confirm-text")).toContainText(paths[1] + " · Unchanged");
    await page.locator("#confirm").click();
    await expect(page.locator("#ticket .accepted")).toBeVisible();
    const observer = await browser.newPage();
    await observer.goto(origin);
    await expect(observer.locator("#ticket")).toContainText("Locked edit");
    await expect(observer.locator("body")).not.toContainText("Private edit");
    assert.deepEqual((await state()).tickets, [{ id: "WNG-1", edit: true, status: "accepted" }]);
    assert(!("remainingRequests" in (await state()).codex));
    await expect(observer.locator("body")).not.toContainText("Session requests");
    assert.equal(requests, 3);
    assert.equal(await page.evaluate(() => sessionStorage.length + localStorage.length), 0);
    await expect(observer.locator("#draft-preview")).toHaveCount(0);
    await expect(observer.locator("#github-status")).toHaveCount(0);
    if (multi) {
      await expect(page.locator("#github-status")).toHaveCount(0);
      await checkPreview();
    } else {
      // A Mac window with only the read-only bridge can ask the private
      // helper to resolve this ticket without learning the accepted SHA.
      await observer.exposeFunction("savedStatus", payload => { previews.push(payload); return true; });
      await observer.addInitScript(() => {
        window.webkit = { messageHandlers: { workngnDraft: { postMessage: window.savedStatus } } };
      });
      await observer.reload();
      await expect(observer.locator("#ticket")).toContainText("Locked edit");
      await expect(observer.locator("#draft-preview")).toHaveCount(0);
      const status = observer.locator("#github-status");
      await status.focus();
      await observer.keyboard.press("Enter");
      await expect(status).toBeEnabled();
      assert.deepEqual(previews, [{ workspaceID, ticketID: "WNG-1", action: "status" }]);
    }
    verifyCheckout();
    console.log(engine.name() + (multi ? " coordinated" : "") + " native Git edit bridge passed");
  } finally {
    child.stdin.end();
    await browser?.close();
    await exited;
  }
}

(async () => {
  const root = fs.realpathSync(fs.mkdtempSync(path.join(os.tmpdir(), "git-codex-")));
  try {
    const binary = path.join(root, "workngn");
    execFileSync("go", ["build", "-o", binary, "."]);
    execFileSync("go", ["build", "-o", binary + "-publish", "./cmd/workngn-publish"]);
    for (const engine of [chromium, webkit]) {
      await test(engine, path.join(root, engine.name() + "-linked"), binary, true);
      if (process.argv.includes("--linked-only")) continue;
      await test(engine, path.join(root, engine.name()), binary);
      await test(engine, path.join(root, engine.name() + "-multi-linked"), binary, true, true);
      await test(engine, path.join(root, engine.name() + "-multi"), binary, false, true);
    }
  } finally {
    fs.rmSync(root, { recursive: true, force: true });
  }
})().catch(error => { console.error(error); process.exitCode = 1; });
