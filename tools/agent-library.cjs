// Run with @playwright/test and a local helper built from this checkout:
// node tools/agent-library.cjs /path/to/workngn
const { chromium, webkit, expect } = require("@playwright/test");
const assert = require("node:assert/strict");
const { spawn } = require("node:child_process");
const { once } = require("node:events");
const fs = require("node:fs");
const os = require("node:os");
const path = require("node:path");

async function journey(engine, helper, width, height) {
  const browser = await engine.launch({ headless: true });
  const home = fs.mkdtempSync(path.join(os.tmpdir(), "workngn-library-"));
  const child = spawn(helper, ["-desktop", "-listen", "127.0.0.1:0", "-data", path.join(home, "data")],
    { cwd: home, env: { HOME: home, PATH: home }, timeout: 30000 });
  const exited = once(child, "exit");
  try {
    const [line] = await Promise.race([once(child.stdout, "data"), exited]);
    const origin = String(line).trim();
    assert.match(origin, /^http:\/\/127\.0\.0\.1:\d+\/$/);
    const page = await browser.newPage({ viewport: { width, height }, serviceWorkers: "block" });
    const errors = [];
    const writes = [];
    page.on("pageerror", err => errors.push(err.message));
    await page.route("**/*", route => {
      const url = route.request().url();
      if (route.request().method() === "POST") writes.push(url.slice(origin.length));
      if (url.startsWith(origin)) return route.continue();
      errors.push("Unexpected external request");
      return route.abort();
    });
    // Option-Tab includes links and buttons on Mac WebKit.
    const tab = engine === webkit && process.platform === "darwin" ? "Alt+Tab" : "Tab";
    async function reach(target, reverse = false) {
      for (let i = 0; i < 30 && !await target.evaluate(el => el === document.activeElement); i++) {
        await page.keyboard.press(reverse ? "Shift+" + tab : tab);
      }
      await expect(target).toBeFocused();
      assert(await target.evaluate(el => el.matches(":focus-visible")));
    }
    async function fits() {
      for (const selector of ["html", "#agents-panel", "dialog[open]"]) {
        const panel = page.locator(selector);
        if (await panel.count()) assert(await panel.evaluate(el => el.scrollWidth <= el.clientWidth));
      }
    }

    await page.goto(origin);
    const name = page.getByRole("textbox", { name: "Project name" });
    await name.fill("Library");
    await name.press("Enter");
    await expect(page.locator(".composer textarea")).toBeVisible();
    await page.goto(origin + "#agents");
    const button = name => page.getByRole("button", { name, exact: true });
    const templates = button("Templates");
    const dialog = page.getByRole("dialog");
    const field = name => dialog.locator("[name=" + name + "]");
    const enter = async target => {
      await reach(target);
      await page.keyboard.press("Enter");
    };
    async function capture(step) {
      await fits();
      if (process.env.SHOTS) await page.screenshot({
        path: path.join(process.env.SHOTS, engine.name() + "-" + width + "-" + step + ".png")
      });
    }
    await expect(templates).toBeVisible();
    writes.length = 0;
    await enter(templates);
    await enter(button("Cancel"));
    await expect(templates).toBeFocused();
    await enter(templates);
    await capture("library");
    const cards = dialog.locator(".agent-template");
    await expect(cards).toHaveCount(4);
    for (let i = 0; i < 4; i++) {
      const role = await cards.nth(i).locator("strong").innerText();
      await enter(cards.nth(i));
      await expect(field("name")).toBeFocused();
      await expect(field("role")).toHaveValue(role);
      await expect(field("provider")).toHaveValue("");
      await expect(field("instructions")).toHaveValue(/.{60}/);
      if (i === 0) await enter(button("Cancel"));
      else await page.keyboard.press("Escape");
      await expect(templates).toBeFocused();
      await enter(templates);
    }
    await enter(cards.first());
    const original = await field("instructions").inputValue();
    await field("name").fill("Ada");
    await field("role").fill("Release planner");
    await field("instructions").fill("List the release steps.");
    await enter(button("Create agent"));
    await expect(field("provider")).toBeFocused();
    for (const tool of ["demo", "claude", "codex"]) {
      await field("provider").selectOption(tool);
      await expect(dialog.getByRole("status")).toContainText(tool === "codex" ? "approval" : "Assignment only");
    }
    await capture("review");
    assert.deepEqual(writes, []);
    await enter(button("Create agent"));
    await expect(page.locator(".agent-title")).toHaveText("Ada");
    await page.reload();
    await expect(page.locator(".agent-instructions")).toHaveText("List the release steps.");
    await expect(page.locator(".agent-heading")).toContainText("Release planner");
    await expect(page.locator(".agent-tool")).toContainText("Codex");
    await enter(templates);
    await enter(cards.first());
    await expect(field("instructions")).toHaveValue(original);
    await field("name").fill(" ada ");
    await field("provider").selectOption("demo");
    await enter(button("Create agent"));
    await expect(field("name")).toBeFocused();
    await expect(dialog.getByRole("alert")).toContainText("already");
    await expect(dialog.getByRole("alert")).toBeInViewport({ ratio: 1 });
    await capture("duplicate");
    await field("name").fill("Bea");
    await enter(button("Create agent"));
    await expect(page.locator(".agent-entry")).toHaveCount(2);
    await expect(page.locator(".agent-title")).toHaveText("Bea");
    await enter(button("Edit"));
    await expect(field("name")).toHaveValue("Bea");
    await page.keyboard.press("Escape");
    await button("New agent").press("Enter");
    await expect(field("name")).toHaveValue("");
    await expect(field("instructions")).toHaveValue("");
    await page.keyboard.press("Escape");
    assert.deepEqual(writes, ["api/workspace/agents", "api/workspace/agents"]);
    assert.deepEqual(errors, []);
    console.log(engine.name(), width, "agent library passed");
  } finally {
    child.stdin.end();
    await browser.close();
    await exited;
    fs.rmSync(home, { recursive: true, force: true });
  }
}

async function main() {
  const helper = fs.realpathSync(process.argv[2]);
  for (const engine of [chromium, webkit]) {
    for (const [width, height] of [[1160, 790], [390, 844], [320, 568]]) {
      await journey(engine, helper, width, height);
    }
  }
}
main().catch(error => { console.error(error); process.exitCode = 1; });
