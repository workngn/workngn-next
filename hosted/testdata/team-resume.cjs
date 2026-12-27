// Each run shares one cookie jar between tabs, never between browsers.
const { expect } = require("@playwright/test");
const button = (page, name) => page.getByRole("button", { name, exact: true });
const click = (page, name) => button(page, name).click();

module.exports = async function resume(browser, url, width) {
  const context = await browser.newContext({ ignoreHTTPSErrors:true, viewport:{ width, height:780 } });
  context.setDefaultTimeout(6000);
  await context.route("**/*", route => new URL(route.request().url()).origin === url.origin ? route.continue() : route.abort());
  const errors = [];
  let logins = 0, writes = 0;
  context.on("weberror", error => errors.push(error.error().message));
  context.on("request", r => {
    if (r.url().endsWith("/api/sign-in")) logins++;
    if (r.url().endsWith("/api/workspaces/create")) writes++;
  });
  const tab = async subject => {
    const page = await context.newPage();
    await page.addInitScript(id => { window.testSubject = id; }, subject);
    await page.goto(url.href);
    return page;
  };
  const name = "Saved workspace " + width;
  const row = page => page.locator("#choices button").filter({hasText:name});
  try {
    const first = await tab("first");
    await click(first, "Sign in");
    await first.locator("input[name=name]").fill(name);
    await click(first, "Create workspace");
    await button(first, "Create channel").waitFor();
    await first.reload();
    await expect(row(first)).toHaveCount(1);
    expect(logins).toBe(1);

    const second = await tab("second");
    await expect(row(second)).toHaveCount(1);
    await second.route("**/api/session/resume", r => r.fulfill({status:503, json:{error:"Offline"}}), {times:1});
    await second.reload();
    await expect(second.locator("#error")).toContainText("Could not check");
    await expect(second.locator("body")).not.toContainText(name);
    await button(second, "Check session").press("Enter");
    await expect(row(second)).toHaveCount(1);
    expect(logins).toBe(1);

    // A late success must not reopen the chooser after another tab signs out.
    let release;
    const held = new Promise(resolve => { release = resolve; });
    let captured = false;
    await first.route("**/api/session/resume", async route => {
      const response = await route.fetch();
      captured = true;
      await held;
      await route.fulfill({response});
    }, {times:1});
    await first.reload();
    await expect.poll(() => captured).toBe(true);
    await click(second, "Sign out");
    await button(second, "Sign in").waitFor();
    await button(first, "Sign in").waitFor();
    const arrived = first.waitForResponse("**/api/session/resume");
    release();
    await arrived;
    await expect(first.locator("#choices")).toHaveCount(0);
    await expect(button(first, "Sign in")).toBeVisible();

    // Sign in from two different tabs. An old draft must not survive a
    // replacement account, even before the next refresh interval.
    await click(first, "Sign in");
    await row(first).click();
    await first.locator("input[name=name]").fill("Private unsent draft");
    await click(second, "Sign in");
    await button(second, "Create workspace").waitFor();
    await button(first, "Check session").waitFor();
    await expect(first.locator("input")).toHaveCount(0);
    await click(first, "Check session");
    await button(first, "Create workspace").waitFor();
    await expect(first.locator("body")).not.toContainText(name);
    await expect(first.locator("input[name=name]")).toHaveValue("");
    expect(await first.evaluate(() => !localStorage.length && !sessionStorage.length && !document.cookie)).toBeTruthy();
    await click(first,"Sign out");
    await button(second, "Sign in").waitFor();
    await first.reload();
    await button(first, "Sign in").waitFor();
    expect(logins).toBe(3);
    expect(writes).toBe(1);
    // Simulate a browser discarding the sign-in cookies before verification.
    await first.route("**/api/sign-in", async route => {
      const response = await route.fetch();
      await context.clearCookies();
      await route.fulfill({response, headers:{"content-type":"application/json","cache-control":"no-store"}});
    }, {times:1});
    await click(first, "Sign in");
    await expect(first.locator("#error")).toContainText("cookies");
    await expect(first.locator("#choices")).toHaveCount(0);
    expect(logins).toBe(4);
    expect(errors).toEqual([]);
  } finally { await context.close(); }
};
