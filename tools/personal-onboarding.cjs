// Run with @playwright/test and a local helper built from this checkout:
// node tools/personal-onboarding.cjs /path/to/workngn
const { chromium, webkit, expect } = require("@playwright/test");
const assert = require("node:assert/strict");
const { spawn } = require("node:child_process");
const { once } = require("node:events");
const fs = require("node:fs");
const os = require("node:os");
const path = require("node:path");

async function journey(engine, helper, width, height) {
  const browser = await engine.launch({ headless: true });
  const home = fs.mkdtempSync(path.join(os.tmpdir(), "workngn-start-"));
  const child = spawn(helper, ["-desktop", "-listen", "127.0.0.1:0", "-data", path.join(home, "data")],
    { cwd: home, env: { HOME: home, PATH: home }, timeout: 30000 });
  const exited = once(child, "exit");
  try {
    const [line] = await Promise.race([once(child.stdout, "data"), exited]);
    const origin = String(line).trim();
    assert.match(origin, /^http:\/\/127\.0\.0\.1:\d+\/$/);
    const page = await browser.newPage({ viewport: { width, height }, serviceWorkers: "block" });
    const errors = [];
    let projects = 0;
    page.on("pageerror", err => errors.push(err.message));
    await page.route("**/*", route => {
      const url = route.request().url();
      if (url === origin + "api/workspace/projects") projects++;
      if (url.startsWith(origin)) return route.continue();
      errors.push("Unexpected external request");
      return route.abort();
    });
    // Option-Tab includes links and buttons on Mac WebKit.
    const tab = engine === webkit && process.platform === "darwin" ? "Alt+Tab" : "Tab";
    async function reach(target, reverse = false) {
      for (let i = 0; i < 12 && !await target.evaluate(el => el === document.activeElement); i++) {
        await page.keyboard.press(reverse ? "Shift+" + tab : tab);
      }
      await expect(target).toBeFocused();
      assert(await target.evaluate(el => el.matches(":focus-visible")));
    }
    async function fits() {
      for (const selector of ["html", "#view", ".history"]) {
        const panel = page.locator(selector);
        if (await panel.count()) assert(await panel.evaluate(el => el.scrollWidth <= el.clientWidth));
      }
    }

    await page.goto(origin);
    const name = page.getByRole("textbox", { name: "Project name" });
    await expect(name).toBeVisible();
    await expect(page.locator("#project-storage")).toBeInViewport({ ratio: 1 });
    await fits();
    await reach(name);
    const error = page.locator("#project-name-error");
    await page.keyboard.press("Enter");
    await expect(error).toHaveText("Enter a project name.");
    await expect(error).toBeInViewport();
    await page.keyboard.type("   ");
    await page.keyboard.press("Enter");
    await expect(name).toHaveAttribute("aria-invalid", "true");
    await expect(error).toContainText("spaces");
    await expect(name).toBeFocused();
    assert.equal(projects, 0);
    await page.keyboard.type("Book club");
    await expect(error).toBeHidden();
    await reach(page.getByRole("button", { name: "Create project" }));
    await page.keyboard.press("Enter");
    const composer = page.getByRole("textbox", { name: "Message #general" });
    await expect(composer).toBeFocused();
    await expect(page.locator("#heading")).toContainText("Book club");
    assert.equal(projects, 1);
    await expect(page.locator(".first-message")).toBeInViewport({ ratio: 1 });
    await fits();

    await page.keyboard.type("Choose a meeting place");
    await reach(page.locator("#heading a"), true);
    await page.keyboard.press("Enter");
    const channel = page.getByRole("link", { name: "Open #general" });
    await expect(channel).toBeInViewport({ ratio: 1 });
    await fits();
    await reach(channel);
    await page.keyboard.press("Enter");
    await expect(composer).toHaveValue("Choose a meeting place");
    await reach(composer);
    await page.keyboard.press("Enter");
    await expect(page.locator(".message")).toHaveCount(1);
    await expect(page.locator(".first-message")).toHaveCount(0);
    await reach(page.getByRole("button", { name: "Create ticket" }), true);
    await page.keyboard.press("Enter");
    await expect(page.locator("dialog input[name=title]")).toHaveValue("Choose a meeting place");
    assert.deepEqual(errors, []);
    console.log(engine.name(), width, "personal onboarding passed");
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
