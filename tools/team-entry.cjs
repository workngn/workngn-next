// Headless personal workspace on a disposable home. Only the Mac shell
// should expose this guide and only a deliberate action may open a window.
const { chromium, webkit, expect } = require("@playwright/test");
const { execFileSync, spawn } = require("node:child_process");
const { once } = require("node:events");
const assert = require("node:assert/strict");
const fs = require("node:fs");
const path = require("node:path");
const os = require("node:os");

async function journey(engine, width, address) {
  const browser = await engine.launch({headless:true});
  try {
    const page = await browser.newPage({viewport:{width,height:840}});
    const failures = [];
    page.on("pageerror", e => failures.push(e.message));
    await page.route("**/*", route => {
      const request = route.request();
      if (!request.url().startsWith(address) || request.method() !== "GET") {
        failures.push("Unexpected network request");
        return route.abort();
      }
      return route.continue();
    });
    await page.goto(address);
    const entry = page.locator("#team-entry");
    await expect(page.locator(".welcome input")).toBeVisible();
    await expect(entry).toBeHidden();
    await page.addInitScript(() => {
      window.events = [];
      window.webkit = { messageHandlers: {
        workngnSetup: { postMessage: () => { throw Error("Unexpected profile access"); } },
        workngnTeam: { postMessage: msg => { window.events.push(msg); return true; } }
      }};
    });
    await page.reload();
    const input = page.locator(".welcome input");
    const dialog = page.locator("dialog[open]");
    await input.fill("Unsent work");
    if (width === 390) await page.locator("#menu").press("Enter");
    await expect(entry).toBeVisible();
    await entry.press("Enter");
    await expect(dialog.locator("h2")).toBeFocused();
    await expect(dialog).toContainText("Use invented data only");
    await dialog.locator("summary").press("Enter");
    await expect(dialog.locator("pre")).toBeVisible();
    assert(await dialog.evaluate(el => el.scrollWidth <= el.clientWidth));
    if (process.env.TEAM_SHOTS) await page.screenshot({path:path.join(process.env.TEAM_SHOTS, "setup-"+width+".png")});
    await page.keyboard.press("Escape");
    await expect(dialog).toHaveCount(0);
    await expect(input).toHaveValue("Unsent work");
    if (width === 390) await expect(page.locator("#menu")).toBeFocused();
    else await expect(entry).toBeFocused();
    await page.evaluate(() => window.workngnTeamGuide());
    const connect = page.locator("#team-connect");
    await connect.evaluate(el => el.click());
    assert.deepEqual(await page.evaluate(() => window.events),[]);
    await connect.press("Enter");
    await expect(dialog).toHaveCount(0);
    assert.deepEqual(await page.evaluate(() => window.events),[{action:"open"}]);
    await expect(input).toHaveValue("Unsent work");
    assert.deepEqual(failures,[]);
    console.log(engine.name(),width,"team setup passed");
  } finally { await browser.close(); }
}

(async () => {
  const home = fs.realpathSync(fs.mkdtempSync(path.join(os.tmpdir(),"team-entry-")));
  try {
    const binary = path.join(home,"helper");
    execFileSync("go",["build","-o",binary,"."]);
    const child = spawn(binary,["-desktop","-listen","127.0.0.1:0"],{cwd:home,env:{HOME:home, PATH:"/usr/bin:/bin"}});
    const exited = once(child,"exit");
    try {
      const [line] = await Promise.race([once(child.stdout,"data"),exited]);
      const address = String(line).trim();
      assert.match(address,/^http:\/\/127\.0\.0\.1:\d+\/$/);
      await journey(chromium,1280,address);
      await journey(webkit,390,address);
    } finally { child.stdin.end(); await exited; }
  } finally { fs.rmSync(home,{recursive:true,force:true}); }
})().catch(e=>{console.error(e);process.exitCode=1;});
