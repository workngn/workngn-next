// Run with @playwright/test and a local helper built from this checkout:
// node tools/personal-navigation.cjs /path/to/workngn
const { chromium, webkit, expect } = require("@playwright/test");
const assert = require("node:assert/strict");
const { spawn } = require("node:child_process");
const { once } = require("node:events");
const fs = require("node:fs");
const os = require("node:os");
const path = require("node:path");

async function journey(engine, helper, width, height) {
  const browser = await engine.launch({ headless: true });
  const home = fs.mkdtempSync(path.join(os.tmpdir(), "workngn-nav-"));
  const child = spawn(helper, ["-desktop", "-listen", "127.0.0.1:0", "-data", path.join(home, "data")],
    { cwd: home, env: { HOME: home, PATH: home }, timeout: 30000 });
  const exited = once(child, "exit");
  try {
    const [line] = await Promise.race([once(child.stdout, "data"), exited]);
    const origin = String(line).trim();
    assert.match(origin, /^http:\/\/127\.0\.0\.1:\d+\/$/);
    const page = await browser.newPage({ viewport: { width, height }, serviceWorkers: "block" });
    const errors = [];
    page.on("pageerror", err => errors.push(err.message));
    await page.route("**/*", route => {
      const url = route.request().url();
      if (url.startsWith(origin)) return route.continue();
      errors.push("Unexpected external request");
      return route.abort();
    });
    page.setDefaultTimeout(4000);
    const find = selector => page.locator(selector);
    const press = key => page.keyboard.press(key);
    await page.goto(origin);
    await find(".welcome input").waitFor();
    await page.evaluate(async () => {
      const { workspaceID } = await (await fetch("/api/workspace")).json();
      async function add(kind, data) {
        const response = await fetch("/api/workspace/" + kind, {
          method: "POST", headers: { "Content-Type": "application/json", "X-Workspace-ID": workspaceID },
          body: JSON.stringify(data),
        });
        if (!response.ok) throw Error("Failed to create " + kind);
      }
      for (const name of ["Book club", "Field notes", "Garden"]) await add("projects", { name });
      for (const name of ["Mira", "Robin"]) await add("agents", { name, role: "Reviewer", provider: "demo" });
      await add("items", { projectID: "P-2", title: "Interview the gardeners", status: "backlog", priority: "high" });
    });
    await page.goto(origin + "#channel/C-1");
    await page.reload();
    const draft = find(".composer textarea");
    const input = find("#switcher input");
    await draft.waitFor();
    if (width < 760) await find("#menu").press("Enter");
    await expect(find("#nav [aria-current]")).toBeInViewport({ ratio: 0.95 });
    await find("#jump").press("Enter");
    await expect(input).toBeFocused();
    assert.ok(await find("#switcher").evaluate(dialog => dialog.scrollWidth <= dialog.clientWidth));
    await press("Escape");
    await expect(find("#jump")).toBeFocused();
    if (width < 760) {
      await expect(find("#menu")).toHaveAttribute("aria-expanded", "true");
      await press("Escape");
      await expect(find("#menu")).toBeFocused();
    }

    async function open(query) {
      await press(engine === webkit ? "Meta+Shift+k" : "Control+Shift+k");
      await expect(input).toBeFocused();
      await input.fill(query);
    }
    async function jump(query, route, down = false) {
      await open(query);
      if (down) await press("ArrowDown");
      await press("Enter");
      await expect(page).toHaveURL(origin + route);
      await expect(find(route === "#agents" ? ".agent-title" : "#heading")).toBeFocused();
    }
    await draft.fill("Unfinished message");
    await open("nothing found");
    await press("Enter");
    await expect(input).toBeFocused();
    await press("Escape");
    await expect(draft).toBeFocused();
    await jump("#general", "#channel/C-2", true);
    await jump("Robin", "#agents");
    await expect(find(".agent-title")).toHaveText("Robin");
    await jump("inbox", "#inbox");
    await jump("Field notes", "#project/P-2");
    await jump("wng-1", "#item/WNG-1");
    await jump("general book", "#channel/C-1");
    await expect(draft).toHaveValue("Unfinished message");
    await press("Control+k");
    await expect(find("#message-search")).toBeFocused();
    assert.deepEqual(errors, []);
    console.log(engine.name(), width, "personal navigation passed");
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
