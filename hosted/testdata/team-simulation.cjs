// The cancelled subscription and member checks use the disposable database.
// Supply other snapshots only in this browser to exercise changes on refresh.
const {chromium, webkit, expect} = require("@playwright/test");
const {api, button, client, errors} = require("./team-browser.cjs");
const usage = "**/api/workspaces/usage";
const press = (page, name) => button(page,name).press("Enter");

async function people(browser, user, width) {
  const page = await client(browser,user,width);
  await page.locator("#choices button").press("Enter");
  await press(page,"People");
  await page.locator("#roster").waitFor();
  return page;
}

async function capture(page, state) {
  const viewport = page.viewportSize();
  const {width} = viewport;
  expect(await page.locator("#view").evaluate(el => el.scrollWidth <= el.clientWidth)).toBe(true);
  expect(await page.locator("#usage-summary th").evaluateAll(headers => headers.every(cell => {
    const label = document.createRange();
    label.selectNodeContents(cell);
    return label.getClientRects().length === 1;
  }))).toBe(true);
  if (!process.env.TEAM_SCREENSHOTS) return;
  const panel = page.locator(".usage");
  await page.setViewportSize({width,height:Math.ceil((await panel.boundingBox()).height) + 300});
  await panel.screenshot({path:process.env.TEAM_SCREENSHOTS + "/simulation-" + state + "-" + width + ".png"});
  await page.setViewportSize(viewport);
}

async function inspect(browser, width) {
  const owner = await people(browser,"first",width);
  const {workspaces} = await api(owner,"workspaces/list",{});
  // Even above the cap with test invoices, an invitation check returns one flag.
  expect(await api(owner,"workspaces/usage",{workspaceID:workspaces[0].id,scope:"seats"})).toEqual({seatAvailable:false});
  const draft = owner.getByLabel("Request code");
  await draft.fill("unfinished");
  await press(owner,"View usage");
  const summary = owner.locator("#usage-summary");
  await expect(summary).toContainText("Simulation · Cancelled");
  await expect(summary).toContainText("2 seats in use · Limit 1");
  await expect(summary).toContainText("New joins blocked · 1 seat over the limit");
  await expect(summary).toContainText("Ask the staging operator about Test 3");
  await expect(summary).toContainText("retry an unexpired invitation");
  await expect(summary).toContainText("Everyone keeps their access");
  await expect(summary).toContainText("Cancellation leaves earlier invoices unchanged");
  await expect(summary).toContainText("Synthetic events only");
  await expect(summary.locator(".simulated-invoices li")).toHaveText(["i2 · Test 3Failed", "i1 · Test 8Paid"]);
  const outcomes = summary.locator("tbody tr td:last-child");
  await expect(summary.locator("tbody th")).toHaveText(["Test 3","Test 8","Cancelled"]);
  await expect(summary.locator("tbody td:nth-child(2)")).toHaveText(["3","8","1"]);
  await expect(outcomes).toHaveText(["1 seat available","6 seats available","Blocked"]);
  await capture(owner,"cancelled");
  // On Mac, WebKit uses Option-Tab to include buttons in keyboard navigation.
  await owner.keyboard.press(browser.browserType() === webkit ? "Alt+Tab" : "Tab");
  await expect(button(owner,"Refresh usage")).toBeFocused();

  async function refresh(snapshot, expected) {
    const json = {channels:0,messages:0,replies:0,tickets:0,...snapshot};
    await owner.route(usage, route => route.fulfill({json}), {times:1});
    await press(owner,"Refresh usage");
    await expect(summary).toContainText(expected);
    await expect(button(owner,"Refresh usage")).toBeFocused();
    await expect(draft).toHaveValue("unfinished");
  }
  const paid = {status:"paid",invoices:[{id:"i3",plan:"Test 3",status:"paid"}]};
  const plan = {plan:"Test 3",seatLimit:3,simulation:paid};
  await refresh({...plan,activeSeats:2},"1 seat available · Invitees can join");
  await expect(summary).toContainText("Simulation · Paid · Test 3");
  await expect(summary).not.toContainText("New joins blocked");
  await expect(summary).not.toContainText("Cancellation leaves earlier invoices unchanged");
  await capture(owner,"available");
  await refresh({...plan,activeSeats:3},"New joins blocked · All seats in use");
  await expect(outcomes).toHaveText(["Blocked","5 seats available","Blocked"]);
  await expect(summary).toContainText("Ask the staging operator about Test 8");
  await refresh({...plan,activeSeats:5},"New joins blocked · 2 seats over the limit");
  await expect(outcomes).toHaveText(["Blocked","3 seats available","Blocked"]);
  for (const status of ["failed","refunded"]) {
    const simulation = {status,invoices:[{id:"i4",plan:"Test 8",status}]};
    await refresh({plan:"Test "+status,seatLimit:1,activeSeats:5,simulation},"5 seats in use · Limit 1");
    await expect(summary.locator("h3")).toHaveText(status === "failed" ? "Simulation · Failed" : "Simulation · Refunded");
    await expect(summary).toContainText("New joins blocked · 4 seats over the limit");
    if (status === "failed") await expect(summary).toContainText("check the failed renewal");
  }
  const large = {plan:"Test 8",seatLimit:8,simulation:{status:"paid",invoices:[{id:"i5",plan:"Test 8",status:"paid"}]}};
  await refresh({...large,activeSeats:5},"3 seats available · Invitees can join");
  await refresh({...large,activeSeats:8},"Neither test plan has room for another person");
  await expect(outcomes).toHaveText(["Blocked","Blocked","Blocked"]);
  await refresh({plan:"",seatLimit:null,activeSeats:1},"No plan configured");
  await expect(summary).toContainText("1 seat in use");
  await expect(summary.locator("table, .simulated-invoices, .capacity")).toHaveCount(0);

  // Return to the real snapshot. A late refresh must not reopen hidden details.
  await press(owner,"Refresh usage");
  await expect(summary).toContainText("Simulation · Cancelled");
  let resume, entered;
  const blocked = new Promise(resolve => { resume = resolve; });
  const requested = new Promise(resolve => { entered = resolve; });
  await owner.route(usage, async route => {
    entered();
    await blocked;
    await route.continue();
  }, {times:1});
  const finished = owner.waitForResponse(usage);
  await press(owner,"Refresh usage");
  await requested;
  await expect(summary).toHaveText("Checking usage…");
  await press(owner,"Hide usage");
  await expect(summary).toBeHidden();
  resume();
  await finished;
  await owner.evaluate(() => new Promise(resolve => requestAnimationFrame(() => requestAnimationFrame(resolve))));
  await expect(summary).toBeHidden();
  await expect(summary).toBeEmpty();

  // Neither a failed request nor a lost owner role can leave a stale snapshot.
  for (const status of [503,403]) {
    await press(owner,"View usage");
    await expect(summary).toContainText("Simulation · Cancelled");
    await owner.route(usage, route => route.fulfill({status}), {times:1});
    await press(owner,"Refresh usage");
    await expect(owner.locator("#error")).toBeVisible();
    await expect(summary).toBeHidden();
    await expect(owner.locator(".simulated-invoices, #usage-summary table")).toHaveCount(0);
    if (status === 503) {
      await expect(owner.locator("#error")).toContainText("View usage");
      await expect(button(owner,"View usage")).toBeFocused();
    } else await expect(owner.locator("#choices")).toBeVisible();
  }
}

(async () => {
  const wide = await chromium.launch();
  const phone = await webkit.launch();
  try {
    await inspect(wide,1280);
    await inspect(phone,320);
    const member = await people(phone,"second",390);
    await expect(button(member,"View usage")).toHaveCount(0);
    await expect(member.locator("#usage-summary")).toHaveCount(0);
    const {workspaces} = await api(member,"workspaces/list",{});
    await api(member,"workspaces/usage",{workspaceID:workspaces[0].id},403);
    expect(errors).toEqual([]);
  } finally { await Promise.all([wide.close(),phone.close()]); }
})().catch(error => { console.error(error); process.exit(1); });
