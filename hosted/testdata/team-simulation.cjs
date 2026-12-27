// Two independent team sessions with a synthetic, cancelled subscription.
const {chromium, webkit, expect} = require("@playwright/test");
const {api, button, client, errors} = require("./team-browser.cjs");

async function people(browser, user, width) {
  const page = await client(browser,user,width);
  await page.locator("#choices button").press("Enter");
  await button(page,"People").press("Enter");
  await page.locator("#roster").waitFor();
  return page;
}

async function inspect(browser, width) {
  const owner = await people(browser,"first",width);
  await button(owner,"View usage").press("Enter");
  const summary = owner.locator("#usage-summary");
  await expect(summary).toContainText("Simulation · Cancelled");
  await expect(summary).toContainText("2 seats in use · Limit 1");
  await expect(summary).toContainText("Synthetic events only");
  await expect(summary.locator(".simulated-invoices li")).toHaveText(["i2 · Test 3Failed", "i1 · Test 8Paid"]);
  expect(await owner.locator("#view").evaluate(el => el.scrollWidth <= el.clientWidth)).toBe(true);
  let resume, entered;
  const blocked = new Promise(resolve => { resume = resolve; });
  const requested = new Promise(resolve => { entered = resolve; });
  await owner.route("**/api/workspaces/usage", async route => {
    entered();
    await blocked;
    await route.continue();
  }, {times:1});
  const finished = owner.waitForResponse("**/api/workspaces/usage");
  await button(owner,"Refresh usage").press("Enter");
  await requested;
  await button(owner,"Hide usage").press("Enter");
  await expect(summary).toBeHidden();
  resume();
  await finished;
  await owner.evaluate(() => new Promise(resolve => requestAnimationFrame(() => requestAnimationFrame(resolve))));
  await expect(summary).toBeHidden();
  await expect(summary.locator(".simulated-invoices")).toHaveCount(0);
}

(async () => {
  const wide = await chromium.launch();
  const phone = await webkit.launch();
  try {
    await inspect(wide,1280);
    await inspect(phone,320);
    const member = await people(phone,"second",390);
    await expect(button(member,"View usage")).toHaveCount(0);
    const {workspaces} = await api(member,"workspaces/list",{});
    await api(member,"workspaces/usage",{workspaceID:workspaces[0].id},403);
    expect(errors).toEqual([]);
  } finally { await Promise.all([wide.close(),phone.close()]); }
})().catch(error => { console.error(error); process.exit(1); });
