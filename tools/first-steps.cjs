// node tools/first-steps.cjs /path/to/workngn
const { chromium, webkit, expect } = require("@playwright/test");
const assert = require("node:assert/strict");
const { spawn } = require("node:child_process");
const { once } = require("node:events");
const fs = require("node:fs");
const os = require("node:os");
const path = require("node:path");

async function walk(engine, width, height) {
  const home = fs.mkdtempSync(path.join(os.tmpdir(), "first-steps-"));
  const browser = await engine.launch({headless: true});
  let hidden = false;
  async function session(restart) {
    const child = spawn(fs.realpathSync(process.argv[2]), ["-desktop", "-listen", "127.0.0.1:0", "-data", path.join(home, "data")],
      {cwd: home, env: {HOME: home, PATH: home}, timeout: 30000});
    const exited = once(child, "exit");
    const page = await browser.newPage({viewport: {width, height}, serviceWorkers: "block"});
    page.setDefaultTimeout(4000);
    try {
      const [line] = await Promise.race([once(child.stdout, "data"), exited]);
      const origin = String(line).trim();
      assert.match(origin, /^http:\/\/127\.0\.0\.1:\d+\/$/);
      const errors = [];
      page.on("pageerror", e => errors.push(e.message));
      await page.route("**/*", route => {
        if (route.request().url().startsWith(origin) && !route.request().url().includes("/codex")) return route.continue();
        errors.push("Unexpected request");
        return route.abort();
      });
      // Simulate only the display preference across ephemeral Mac WebViews.
      if (engine === webkit) {
        await page.exposeFunction("guidePreference", action => {
          assert(["read", "hide", "show"].includes(action));
          if (action !== "read") hidden = action === "hide";
          return hidden;
        });
        await page.addInitScript(() => {
          window.webkit = {messageHandlers: {workngnGuide: {postMessage: window.guidePreference}}};
        });
      }
      const el = selector => page.locator(selector);
      const enter = selector => el(selector).press("Enter");
      const progress = el("#guide-progress");
      const guide = el(".first-steps");
      const shot = async label => {
        for (const panel of await el("html, #top, dialog[open]").all()) {
          assert(await panel.evaluate(n => n.scrollWidth <= n.clientWidth));
        }
        if (process.env.GUIDE_SHOTS) await page.screenshot({
          path: path.join(process.env.GUIDE_SHOTS, [engine.name(), width, label].join("-") + ".png"),
        });
      };
      const open = async count => {
        await expect(progress).toContainText(count + "/4");
        await progress.press("Enter");
        await expect(guide.locator(".primary")).toBeFocused();
        await expect(guide.locator(".primary")).toBeInViewport({ratio: 1});
        await shot("step" + count);
      };
      const reopen = async () => {
        if (width < 760) await enter("#menu");
        await enter("#guide-reopen");
        await expect(guide).toBeVisible();
      };
      await page.goto(origin);
      if (!restart) {
        await expect(el("#project-name")).toBeVisible();
        await shot("fresh");
        await open(0);
        await page.keyboard.press("Escape");
        await expect(progress).toBeFocused();
        await open(0);
        await page.keyboard.press("Enter");
        await expect(el("#project-name")).toBeFocused();
        await el("#project-name").fill("Reading circle");
        await enter("#project-name");
        await expect(el(".composer textarea")).toBeFocused();
        await shot("channel");
        await open(1);
        await page.keyboard.press("Enter");
        await expect(el(".composer textarea")).toBeFocused();
        await el(".composer textarea").fill("Choose a meeting place");
        await enter(".composer textarea");
        await el(".message").waitFor();
        await open(1);
        await page.keyboard.press("Enter");
        await expect(el("[data-action=ticket]")).toBeFocused();
        await page.keyboard.press("Enter");
        await enter("dialog[open] [type=submit]");
        await open(2);
        await page.keyboard.press("Enter");
        await expect(el("[data-first-agent]")).toBeFocused();
        await page.keyboard.press("Enter");
        await el("dialog[open] [name=name]").fill("Robin");
        await el("dialog[open] [name=role]").fill("Organizer");
        await el("dialog[open] [name=provider]").selectOption("demo");
        await enter("dialog[open] button.primary");
        await expect(el("#ticket-assignee-name")).toHaveText("Robin");
        await open(3);
        await page.keyboard.press("Enter");
        await expect(el("#check-title")).toBeFocused();
        await enter("[data-check=select]");
        await el("dialog[open] [name=message]").press("Space");
        await enter("dialog[open] [type=submit]");
        await expect(el("#dialog-title")).toHaveText("Review local action");
        await enter("dialog[open] [type=submit]");
        await el("[data-check=accept]").waitFor();
        await open(3);
        await page.keyboard.press(engine === webkit && process.platform === "darwin" ? "Alt+Tab" : "Tab");
        await expect(el(".guide-toggle")).toBeFocused();
        await page.keyboard.press("Enter");
        await expect(progress).toBeHidden();
        await page.reload();
        await el("[data-check=accept]").waitFor();
        await expect(progress).toBeHidden();
        await reopen();
        await page.keyboard.press("Escape");
        await expect(el("#guide-reopen")).toBeFocused();
      } else {
        await el(".composer").waitFor();
        if (engine === webkit) {
          await expect(progress).toBeHidden();
          await reopen();
          await enter(".guide-toggle");
          await expect(progress).toBeFocused();
        }
        await open(3);
        await expect(guide.locator(".primary")).toContainText("Review checklist");
        await page.keyboard.press("Enter");
        await expect(el("#check-title")).toBeFocused();
        await enter("[data-check=accept]");
        await expect(progress).toBeHidden();
        await reopen();
        await expect(guide.locator("li .sr")).toHaveCount(4);
        await shot("done");
      }
      assert.deepEqual(errors, []);
    } finally {
      child.stdin.end();
      await page.close();
      await exited;
    }
  }
  try {
    await session(false);
    await session(true);
    console.log(engine.name(), width, "guide and restart passed");
  } finally {
    await browser.close();
    fs.rmSync(home, {recursive: true, force: true});
  }
}

(async () => {
  for (const engine of [chromium, webkit]) {
    for (const [width, height] of [[1160, 790], [390, 844], [320, 568]]) await walk(engine, width, height);
  }
})().catch(error => { console.error(error); process.exitCode = 1; });
