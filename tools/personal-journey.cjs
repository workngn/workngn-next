// Run from a trusted checkout with Playwright installed:
// node tools/personal-journey.cjs "/path/to/Workngn Next.app/Contents/Helpers/workngn"
// Add --supervision to test a second ticket, cancellation and stopped request recovery.
// Use --activity for cross-project supervision and recovery from Agents.
// Use --history to recover a failed revision after an interrupted run.
// Use --goals for a personal goal, two independent subtasks and a blocked follow-up.
// The test-only bridge forwards UI requests. No native UI, account or Git project.
const { chromium, webkit, expect } = require("@playwright/test");
const assert = require("node:assert/strict");
const { spawn } = require("node:child_process");
const { randomBytes } = require("node:crypto");
const { once } = require("node:events");
const fs = require("node:fs");
const os = require("node:os");
const path = require("node:path");
const { createInterface } = require("node:readline");

const goals = process.argv.includes("--goals");
const supervision = process.argv.includes("--supervision");
const history = process.argv.includes("--history");
const activityTest = process.argv.includes("--activity");
const limit = supervision || history ? 3 : 2;
const draft = "Reminder: our meeting starts at noon.";
const revised = "Book club meets at noon in the library.";
const title = "Write a short invitation";
const feedback = "Include the meeting room.";

async function walk(engine, width, helper) {
  const browser = await engine.launch({ headless: true });
  const home = fs.realpathSync(fs.mkdtempSync(path.join(os.tmpdir(), "workngn-journey-")));
  const profile = path.join(home, "profile");
  const mock = path.join(home, "mock");
  const called = path.join(profile, "called");
  const mode = name => fs.writeFileSync(path.join(profile, "testcase"), name, { mode: 0o600 });
  const errors = [];
  const approvals = new Set();
  const file = path.join(home, "data", "personal.json");
  let interrupted;

  async function session(connected, recovering = false) {
    const args = [helper, "-desktop", "-listen", "127.0.0.1:0", "-data", path.join(home, "data")];
    if (connected) args.push("-desktop-request-limit", String(limit), "-codex-bin", mock, "-codex-home", profile);
    // Give the desktop helper a real parent pipe and an isolated home.
    const child = spawn("/bin/sh", ["-c", 'cat | "$@"', "fixture", ...args],
      { cwd: home, env: { HOME: home, TMPDIR: home, PATH: "/usr/bin:/bin" }, stdio: ["pipe", "pipe", "ignore"] });
    const exited = once(child, "exit");
    const lines = createInterface({ input: child.stdout });
    const owner = randomBytes(32).toString("hex");
    if (connected) child.stdin.write(owner + "\n");
    let page;
    try {
      const [origin] = await Promise.race([once(lines, "line"), exited]);
      assert.match(origin, /^http:\/\/127\.0\.0\.1:\d+\/$/);
      page = await browser.newPage({ viewport: { width, height: 780 }, serviceWorkers: "block" });
      page.setDefaultTimeout(7500);
      page.on("pageerror", err => errors.push(err.message));
      await page.route("**/*", route => {
        if (route.request().url().startsWith(origin)) return route.continue();
        errors.push("Unexpected external request");
        return route.abort();
      });
      if (connected) {
        await page.exposeFunction("bridge", async ({ path, workspaceID, body }) => {
          assert(page.url().startsWith(origin));
          assert.match(path, /^\/api\/workspace(?:\/(?:channels|projects|messages|agents|items(?:\/WNG-[1-4](?:\/(?:codex|plan))?)?))?$/);
          const input = body && JSON.parse(body);
          if (input?.action === "approve") {
            assert(input.approved && input.approval && !approvals.has(input.approval));
            approvals.add(input.approval);
          }
          const headers = { "X-Workngn-Owner": owner, "X-Workspace-ID": workspaceID, "Content-Type": "application/json" };
          const res = await fetch(origin + path.slice(1), { method: body ? "POST" : "GET", headers, body, redirect: "error" });
          return { status: res.status, body: await res.text(), createdID: res.headers.get("X-Created-ID") || "" };
        });
        await page.addInitScript(() => {
          window.webkit = { messageHandlers: {
            workngnSetup: { postMessage() { throw Error("Unexpected setup"); } },
            workngnOwner: { postMessage: window.bridge },
          } };
        });
      }
      await page.goto(origin);
      const el = selector => page.locator(selector);
      const dialog = el("dialog[open]");
      const submit = () => dialog.locator('[type="submit"]').press("Enter");
      async function nav(selector) {
        if (await el("#menu").isVisible()) await el("#menu").click();
        await el("#nav " + selector).click();
      }
      async function send(text) {
        await el(".composer textarea").fill(text);
        await el(".composer textarea").press("Enter");
        await page.getByText(text, { exact: true }).waitFor();
      }
      const message = dialog.locator('[name=message][value="M-1"]');
      const activity = id => el('.task-activity [href="#item/WNG-' + id + '"]');
      if (history || activityTest) {
        const capture = () => { interrupted = fs.readFileSync(file); };
        const journey = require(activityTest ? "./task-activity.cjs" : "./task-history.cjs");
        await journey({ page, engine, origin, mode, called, approvals, connected, recovering, capture, nav });
        assert.deepEqual(errors, []);
        return;
      }
      if (goals) {
        await require("./goal-tasks.cjs")({page, engine, origin, mode, called, approvals, connected, recovering});
        assert.deepEqual(errors, []);
        return;
      }
      if (recovering) {
        await nav('[href="#agents"]');
        await activity(2).click();
        await el("[data-task=recover]").press("Enter");
        await expect(message).toBeChecked();
        await expect(dialog).toContainText("new preview and approval");
        await submit();
        await expect(dialog).toContainText("3 of 3 remaining");
        await dialog.locator("[data-keep]").press("Enter");
        await el("[data-task=discard]").press("Enter");
        await expect(el("[data-task=review]")).toHaveCount(0);
        await expect(el("#error")).toBeHidden();
        assert.equal(approvals.size, 3);
        assert(!fs.existsSync(called));
        return;
      }
      async function prepareWhileRunning() {
        await page.getByRole("link", { name: "Open thread in #events" }).click();
        await el("#message-M-1 [data-action=ticket]").click();
        await dialog.locator("[name=assigneeID]").selectOption("A-1");
        await submit();
        mode("hang");
        await el("[data-task=select]").click();
        await message.check();
        await submit();
        await dialog.getByRole("button", { name: "Approve and run Codex" }).click();
        await expect.poll(() => fs.existsSync(called)).toBe(true);
        await expect(el("[data-task=cancel]")).toBeVisible();
        await nav('[href="#agents"]');
        await activity(1).click();
        await el("[data-task=compose]").press("Enter");
        await expect(dialog.locator("[type=submit]")).toHaveCount(0);
        await dialog.locator("[name=feedback]").fill(feedback);
        await message.check();
        await dialog.locator("[data-save-draft]").press("Enter");
        await expect(el("[data-task=draft]")).toBeFocused();
        await nav('[href="#agents"]');
        await expect(activity(1)).toContainText("Needs new preview");
        await expect(activity(2)).toContainText("Running");
        await activity(2).click();
        await el("[data-task=cancel]").click();
        await expect(el("[data-task=recover]")).toBeVisible();
        assert.equal(approvals.size, 2);
        fs.unlinkSync(called);
        await nav('[href="#agents"]');
        await activity(1).click();
      }
      async function request(revision) {
        if (supervision && revision) {
          await el("[data-task=draft]").press("Enter");
          await expect(dialog.locator("[name=feedback]")).toHaveValue(feedback);
          await expect(message).toBeChecked();
        } else {
          await el("[data-task=select]").press("Enter");
          if (revision) await dialog.locator("[name=feedback]").fill(feedback);
          await message.check();
        }
        await submit();
        await expect(dialog).toContainText("Review one Codex request");
        for (const text of [title, "Keep it short.", "No files or tools", "Charges may apply", "test-model",
          "Book club at noon in the library", (revision ? 1 : limit) + " of " + limit + " remaining"]) {
          await expect(dialog).toContainText(text);
        }
        if (revision) {
          await expect(dialog).toContainText(feedback);
          await expect(dialog).toContainText(draft);
        }
        assert.equal(approvals.size, revision ? limit - 1 : 0);
        assert(!fs.existsSync(called));
        await dialog.getByRole("button", { name: "Approve and run Codex" }).press("Enter");
        await expect(el(".task")).toContainText("Waiting for Codex");
        await expect(el(".task h4").first()).toContainText("Ready to review");
        await expect(el(".task .check-text").first()).toHaveText(revision ? revised : draft);
        assert.equal(approvals.size, revision ? limit : 1);
        assert(fs.existsSync(called));
        fs.unlinkSync(called);
        await nav('[href="#inbox"]');
        await expect(el(".inbox-review")).toContainText(title);
        await expect(el(".inbox")).not.toContainText(draft);
        await el(".inbox-review .inbox-item").press("Enter");
        await expect(el("#task-title")).toBeFocused();
      }

      if (connected) {
        await el(".welcome input").fill("Reading circle");
        await el(".welcome input").press("Enter");
        await expect(el("#heading")).toContainText("general");
        await nav("[data-action=channel]");
        await dialog.locator("[name=name]").fill("events");
        await submit();
        await expect(el("#heading")).toContainText("events");
        await send("Book club at noon in the library");
        await el('.message a[href="#thread/M-1"]').click();
        await send(title);
        await el("#message-M-2 [data-action=ticket]").click();
        await dialog.locator("[name=priority]").selectOption("high");
        await submit();
        await el("[data-action=edit]").press("Enter");
        await dialog.locator("[name=status]").selectOption("in_progress");
        await dialog.locator("[name=priority]").selectOption("urgent");
        await submit();
        await expect(dialog).toHaveCount(0);
        await expect(el(".detail .priority")).toHaveText("Urgent");
        await el("[data-first-agent]").press("Enter");
        await dialog.locator("[name=name]").fill("Robin");
        await dialog.locator("[name=role]").fill("Editor");
        await dialog.locator("[name=provider]").selectOption("codex");
        await dialog.locator("[name=instructions]").fill("Keep it short.");
        await dialog.locator("button.primary").click();
        await expect(el("#ticket-assignee-name")).toHaveText("Robin");
        assert(!fs.existsSync(called));
      }
      await nav('[href="#project/P-1"]');
      await el('a[href="#project/P-1/board"]').click();
      await expect(el('.board .ticket[href="#item/WNG-1"]')).toContainText("Robin");
      await expect(el('.board .ticket[href="#item/WNG-1"]')).toContainText("Urgent");
      await expect(el('.board .ticket[href="#item/WNG-1"]')).toContainText("In progress");
      await el('.board .ticket[href="#item/WNG-1"]').press("Enter");
      await expect(el(".ticket-history li")).toHaveCount(3);
      await expect(el(".ticket-history")).toContainText("Backlog → In progress");
      await expect(el(".ticket-history")).toContainText("High → Urgent");
      await expect(el(".ticket-history")).toContainText("Unassigned → Robin");
      if (connected) {
        await request(false);
        if (supervision) await prepareWhileRunning();
        mode("taskrevision");
        await request(true);
        await el("[data-task=accept]").click();
        await expect(el("[data-task=share]")).toBeVisible();
        await nav('[href="#inbox"]');
        await expect(el(".inbox-reply")).toContainText(title);
        await el(".inbox-reply .inbox-thread").click();
        await expect(el(".message")).toHaveCount(2);
        await el('#message-M-2 a[href="#item/WNG-1"]').click();
        await el("[data-task=share]").click();
      }
      await expect(el(".task")).toContainText("Shared in thread");
      if (!connected) {
        await expect(el(".task")).not.toContainText(draft);
        await expect(el("[data-task=select]")).toHaveCount(0);
      }
      await page.getByRole("link", { name: "Open thread in #events" }).press("Enter");
      await expect(el("#message-M-2")).toBeFocused();
      await expect(el(".message")).toHaveCount(3);
      await expect(el("#message-M-3")).toContainText(revised);
      await expect(el(".history")).not.toContainText(draft);
      await nav('[href="#inbox"]');
      if (supervision) {
        await expect(el(".inbox-stopped")).toContainText("WNG-2");
        await expect(el(".inbox-item")).toHaveCount(1);
      } else await expect(el(".empty")).toContainText("No ticket activity");
      assert(!fs.existsSync(called));
      assert.deepEqual(errors, []);
    } finally {
      child.stdin.end();
      await page?.close();
      const [code] = await exited;
      assert.equal(code, 0);
    }
  }
  try {
    fs.mkdirSync(profile, { mode: 0o700 });
    fs.writeFileSync(path.join(profile, ".workngn-codex"), "Workngn Codex profile v1\n", { mode: 0o600 });
    fs.writeFileSync(mock, fs.readFileSync("internal/providers/testdata/codex.sh"), { mode: 0o700 });
    mode("task");
    await session(true);
    // Restart the disposable helper from the snapshot taken during a run.
    if (history || activityTest) fs.writeFileSync(file, interrupted);
    if (supervision || goals || history || activityTest) await session(true, true);
    fs.unlinkSync(mock);
    await session(false);
    console.log(engine.name(), "personal journey and offline restart passed");
  } finally {
    await browser.close();
    fs.rmSync(home, { recursive: true, force: true });
  }
}

async function main() {
  const helper = fs.realpathSync(process.argv[2]);
  await walk(chromium, 1280, helper);
  await walk(webkit, 390, helper);
}
main().catch(error => { console.error(error); process.exitCode = 1; });
