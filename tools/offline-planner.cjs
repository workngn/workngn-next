// node tools/offline-planner.cjs /path/to/workngn
const { chromium, webkit, expect } = require("@playwright/test");
const assert = require("node:assert/strict");
const { spawn } = require("node:child_process");
const { once } = require("node:events");
const fs = require("node:fs");
const path = require("node:path");
const os = require("node:os");

async function walk(engine, width, height) {
  const home = fs.mkdtempSync(path.join(os.tmpdir(), "planner-"));
  const browser = await engine.launch({ headless: true });
  const writes = [], errors = [];
  async function session(restart) {
    const helper = spawn(fs.realpathSync(process.argv[2]), ["-desktop", "-listen", "127.0.0.1:0", "-data", path.join(home, "data")],
      { cwd: home, env: { HOME: home, PATH: home }, timeout: 30000 });
    const exited = once(helper, "exit");
    const page = await browser.newPage({ viewport: { width, height }, serviceWorkers: "block" });
    page.setDefaultTimeout(6000);
    try {
      const [line] = await Promise.race([once(helper.stdout, "data"), exited]);
      const origin = String(line).trim();
      assert.match(origin, /^http:\/\/127\.0\.0\.1:\d+\/$/);
      page.on("pageerror", err => errors.push(err.message));
      await page.route("**/*", route => {
        const request = route.request();
        const url = new URL(request.url());
        if (url.origin + "/" !== origin || (url.pathname.startsWith("/api/") && !/^\/api\/workspace(\/(items|projects))?$/.test(url.pathname))) {
          errors.push("Unexpected request");
          return route.abort();
        }
        if (request.method() === "POST") writes.push(url.pathname);
        return route.continue();
      });
      const shot = async label => {
        for (const el of await page.locator("html, #view, dialog[open]").all()) {
          assert(await el.evaluate(node => node.scrollWidth <= node.clientWidth));
        }
        if (process.env.WORKNGN_PLANNER_SHOTS) await page.screenshot({
          path: path.join(process.env.WORKNGN_PLANNER_SHOTS, label + "-" + width + ".png"),
        });
      };
      await page.goto(origin);
      const enter = name => page.getByRole("button", { name, exact: true }).press("Enter");
      const dialog = page.locator("dialog[open]");
      if (!restart) {
        const project = page.getByLabel("Project name");
        await project.fill("Reading circle");
        await shot("welcome");
        await project.press("Enter");
        const composer = page.locator(".composer textarea");
        await expect(composer).toBeFocused();
        await expect(page.locator(".first-message")).toContainText("sample notes");
        await expect(page.locator(".first-message")).toBeInViewport({ ratio: 1 });
        await shot("start");
        await composer.fill("Unsent idea");
        await page.keyboard.press(engine === webkit ? "Shift+Alt+Tab" : "Shift+Tab");
        await expect(page.locator("[data-planner]")).toBeFocused();
        await page.keyboard.press("Enter");
        await expect(dialog.locator("input")).toBeFocused();
        await expect(dialog.locator("[type=submit]")).toBeInViewport({ ratio: 1 });
        await shot("notes");
        const title = dialog.locator("input");
        const original = await title.inputValue();
        await title.fill("  ");
        await enter("Preview plan");
        await expect(title).toBeFocused();
        await expect(title).toHaveAttribute("aria-errormessage", "planner-error");
        await expect(dialog.getByRole("alert")).toBeInViewport({ ratio: 1 });
        await title.fill(original);
        const notes = dialog.locator("textarea");
        const sample = await notes.inputValue();
        await notes.fill("   ");
        await enter("Preview plan");
        await expect(notes).toBeFocused();
        await expect(notes).toHaveAttribute("aria-invalid", "true");
        await expect(dialog.getByRole("alert")).toBeInViewport({ ratio: 1 });
        await notes.fill(sample);
        await expect(notes).not.toHaveAttribute("aria-invalid", "true");
        await dialog.locator("input").press("Enter");
        await expect(dialog.locator("h2")).toBeFocused();
        await expect(dialog.locator("li").first()).toHaveText("Choose a meeting place");
        await page.keyboard.press("Escape");
        await expect(page.locator("[data-planner]")).toBeFocused();
        await expect(composer).toHaveValue("Unsent idea");
        assert.deepEqual(writes, ["/api/workspace/projects"]);
        await page.keyboard.press("Enter");
        await dialog.locator("input").fill("Our first meeting");
        await dialog.locator("textarea").fill("Bring books\n! Reserve the library\nWho will host?");
        await enter("Preview plan");
        await enter("Back");
        await expect(dialog.locator("textarea")).toHaveValue(/Reserve the library/);
        await enter("Preview plan");
        await expect(dialog.locator("[type=submit]")).toBeInViewport({ ratio: 1 });
        await expect(dialog).toContainText("assigned to you");
        await expect(dialog).toContainText("Nothing will be posted to chat");
        await shot("plan");
        await enter("Save as ticket");
      } else {
        await page.locator(".saved-plan").press("Enter");
      }
      await expect(page.locator(".detail h2")).toHaveText("Our first meeting");
      await expect(page.locator(".detail")).toContainText("Reserve the library");
      await expect(page.locator(".detail")).toContainText("Who will host?");
      await expect(page.locator("#ticket-assignee-name")).toHaveText("You");
      await shot("ticket");
      assert.deepEqual(writes, ["/api/workspace/projects", "/api/workspace/items"]);
      assert.deepEqual(errors, []);
    } finally {
      helper.stdin.end();
      await page.close();
      await exited;
    }
  }
  try {
    await session(false);
    await session(true);
    console.log(engine.name(), width, "offline planner and restart passed");
  } finally {
    await browser.close();
    fs.rmSync(home, { recursive: true, force: true });
  }
}
(async () => {
  await walk(chromium, 1160, 790);
  await walk(webkit, 390, 844);
  await walk(webkit, 320, 568);
})().catch(err => { console.error(err); process.exitCode = 1; });
