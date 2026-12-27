// Real loopback HTTPS and PostgreSQL. Three disposable, independent sessions.
const { chromium, webkit, expect } = require("@playwright/test");
const url = new URL(process.argv[2]);
if (url.protocol !== "https:" || url.hostname !== "127.0.0.1") throw Error("Expected local TLS fixture");
const button = (p, name) => p.getByRole("button", { name, exact: true });
const errors = [];

async function client(browser, subject, width) {
  const page = await browser.newPage({ ignoreHTTPSErrors:true, viewport:{width,height:780} });
  page.setDefaultTimeout(9000);
  page.on("pageerror", error => errors.push(error.message));
  await page.route("**/*", r => new URL(r.request().url()).origin === url.origin ? r.continue() : r.abort());
  await page.addInitScript(subject => { window.testSubject = subject; }, subject);
  await page.goto(url.href);
  await button(page,"Sign in").press("Enter");
  await button(page,"Create workspace").waitFor();
  return page;
}

// Keep the session evidence inside its original tab.
async function api(page, path, body, expected = 200) {
  const response = await page.evaluate(async ({path,body}) => {
    const request = (name, payload, headers) => fetch("/api/" + name, {
      method:"POST", headers:{"Content-Type":"application/json", ...headers}, body:JSON.stringify(payload),
    });
    const {csrf} = await (await request("session/resume", {}, {"X-Workngn-Resume":"1"})).json();
    const result = await request(path, body, {"X-Workngn-CSRF":csrf});
    return {status:result.status, data:await result.json()};
  }, {path,body});
  expect(response.status, path).toBe(expected);
  return response.data;
}

async function enter(page, workspace) {
  await page.reload();
  await page.locator("#choices button").filter({hasText:workspace}).press("Enter");
  await expect(page.locator("#title")).toHaveText("# general");
}

async function direct(page) {
  await button(page,"Direct messages").press("Enter");
  await page.locator(".direct-choices").waitFor();
  await expect(page.locator(".direct-choices code").first()).toBeHidden();
}

const peer = (page, id) => page.locator('.direct-choices button[data-peer="' + id + '"]');
const draft = page => page.locator("#composer textarea");
async function checkPage(page, name) {
  expect(await page.evaluate(() => ["html","#nav","#view"].every(selector => {
    const el = document.querySelector(selector);
    return el.scrollWidth <= el.clientWidth;
  }))).toBe(true);
  await expect(page.locator(".message button")).toHaveCount(0);
  if (process.env.TEAM_SCREENSHOTS) await page.screenshot({path:process.env.TEAM_SCREENSHOTS +
    "/direct-" + name + "-" + page.viewportSize().width + ".png"});
}

async function journey(wide, phone) {
  const owner = await client(wide,"first",1280);
  const a = await client(wide,"second",1280);
  const b = await client(phone,"third",390);
  const invite = async (workspaceID, page, subject, role) => {
    const {inviteID} = await api(owner,"invites/create", {workspaceID,recipientIssuer:"test.provider",recipientID:subject,role});
    await api(page,"invites/accept", {workspaceID,inviteID});
  };
  const setup = async name => {
    const {workspaceID} = await api(owner,"workspaces/create", {name});
    await api(owner,"channels/create",{workspaceID,name:"general"});
    await invite(workspaceID,a,"second","member");
    await invite(workspaceID,b,"third","member");
    return workspaceID;
  };
  const workspaceID = await setup("Studio");
  const other = await setup("Library");
  const name = async p => (await api(p,"members/name",{workspaceID,expectedName:"",name:"Sam"})).id;
  const ownerID = await name(owner), aid = await name(a), bid = await name(b);
  const query = {workspaceID,after:"",limit:"100"};
  await Promise.all([owner,a,b].map(p => enter(p,"Studio")));
  await draft(b).fill("Channel draft");
  await Promise.all([direct(a),direct(b),direct(owner)]);
  for (const page of [a,b,owner]) {
    await expect(page.locator(".direct-choices button")).toHaveCount(2);
    await expect(page.locator(".direct-choices strong").first()).toHaveText(/^Sam · /);
    await checkPage(page,"people");
  }
  await owner.setViewportSize({width:320,height:600});
  await expect(owner.locator(".workspace-switch")).toContainText("Studio");
  await checkPage(owner,"owner");
  await button(owner,"Tickets").press("Enter");
  await expect(owner.locator("#title")).toHaveText("Tickets");
  await direct(owner);
  await expect(owner.locator(".direct-choices button")).toHaveCount(2);
  await owner.setViewportSize({width:1280,height:780});
  await expect(a.locator(".workspace-switch")).toContainText("Studio");
  await expect(a.locator(".direct-choices code").first()).not.toBeVisible();
  await a.locator(".direct-choices summary").press("Enter");
  await expect(a.locator(".direct-choices details")).toContainText(aid);
  await expect(a.locator(".direct-choices details")).toContainText(bid);
  await a.locator(".direct-choices summary").press("Enter");
  await Promise.all([peer(a,bid).press("Enter"),peer(b,aid).press("Enter")]);
  await expect(draft(a)).toBeFocused();
  await expect(draft(b)).toBeFocused();
  const {conversations} = await api(a,"direct/list",query);
  expect(conversations).toHaveLength(1);
  const conversationID = conversations[0].id;
  expect((await api(b,"direct/list",query)).conversations).toEqual([{id:conversationID,memberID:aid}]);
  expect((await api(owner,"direct/list",query)).conversations).toEqual([]);
  await api(owner,"direct/messages",{...query,conversationID},403);
  await api(a,"direct/messages",{...query,workspaceID:other,conversationID},403);
  await api(a,"direct/open",{workspaceID:other,memberID:bid},403);
  await draft(b).fill("Private draft");
  const line = "Does the <schedule> tag need a date?";
  await draft(a).fill(line);
  await draft(a).press("Enter");
  await expect(b.locator("#messages")).toContainText(line, {timeout:10000});
  await expect(b.locator("#messages schedule")).toHaveCount(0);
  await expect(draft(b)).toHaveValue("Private draft");
  await expect(draft(b)).toBeFocused();
  await api(b,"direct/send",{workspaceID,conversationID,body:"Yes, please include the date and time zone."});
  await api(a,"direct/send",{workspaceID,conversationID,body:"Thanks. I’ll update the example now."});
  for (const page of [a,b]) {
    await button(page,"Refresh").press("Enter");
    await expect(page.locator("#messages article")).toHaveCount(3);
    await draft(page).focus();
  }
  await checkPage(a,"message");
  await checkPage(b,"message");
  for (const p of [a,b]) {
    await expect(p.getByLabel("Switch conversation").locator("option:checked")).toHaveText(/^Sam · /);
    await expect(p.locator("#recipient code").first()).toBeHidden();
    await expect(draft(p)).toBeInViewport();
    await expect(button(p,"Send direct message")).toBeInViewport();
  }
  const references = b.locator("#recipient summary");
  await references.press("Enter");
  await expect(b.locator("#recipient details")).toContainText(aid);
  await expect(b.locator("#recipient details")).toContainText(bid);
  await expect(b.locator("#recipient details")).not.toContainText(ownerID);
  await references.press("Enter");
  await direct(b);
  await peer(b,ownerID).press("Enter");
  await expect(draft(b)).toHaveValue("");
  await expect(b.locator("#messages")).not.toContainText(line);
  const switcher = b.getByLabel("Switch conversation");
  await expect(switcher.locator("option")).toHaveCount(3);
  await switcher.selectOption(conversationID);
  await expect(draft(b)).toHaveValue("Private draft");
  await expect(switcher.locator("option:checked")).toContainText(aid.slice(0,8));
  const long = "Editorial team · " + "A".repeat(40);
  await api(a,"members/name",{workspaceID,expectedName:"Sam",name:long});
  await button(b,"Refresh").press("Enter");
  await expect(switcher.locator("option:checked")).toHaveText(aid.slice(0,8) + " · " + long);
  await b.setViewportSize({width:320,height:600});
  await checkPage(b,"narrow");
  await expect(draft(b)).toBeInViewport();
  await api(a,"members/name",{workspaceID,expectedName:long,name:"Sam"});
  await b.setViewportSize({width:390,height:780});
  for (let i = 0; i < 18; i++) {
    await api(a,"direct/send",{workspaceID,conversationID,body:"Review section " + (i + 1)});
  }
  await button(b,"Refresh").press("Enter");
  await expect(b.locator("#messages article").last()).toContainText("Review section 18");
  await expect(b.locator("#messages article").last()).toBeInViewport();
  await expect(draft(b)).toHaveValue("Private draft");
  await expect(draft(b)).toBeInViewport();
  await b.locator("#messages").evaluate(node => { node.scrollTop = 0; });
  await api(a,"direct/send",{workspaceID,conversationID,body:"Last section"});
  await button(b,"Refresh").press("Enter");
  await expect(b.locator("#messages article").last()).toContainText("Last section");
  await expect(b.locator("#messages article").first()).toBeInViewport();
  await b.locator("nav select").selectOption({label:"# general"});
  await expect(draft(b)).toHaveValue("Channel draft");
  await expect(b.locator("#messages")).not.toContainText(line);
  await enter(b,"Studio");
  await direct(b);
  await peer(b,aid).press("Enter");
  await expect(draft(b)).toHaveValue("");
  await expect(b.locator("#messages")).toContainText(line);
  // A lost access check hides private history even if channel access still works.
  await b.route("**/api/direct/list", r => r.fulfill({status:503, json:{error:"Unavailable"}}), {times:1});
  await button(b,"Refresh").press("Enter");
  await expect(button(b,"Back to direct messages")).toBeVisible();
  await expect(b.locator("body")).not.toContainText(line);
  await button(b,"People").press("Enter");
  await expect(b.locator("#roster")).not.toContainText(line);
  await direct(b);
  await peer(b,aid).press("Enter");
  await draft(b).fill("Unsent");
  // Revoke access after history has arrived but before the final membership check.
  await b.route("**/api/direct/messages", async route => {
    const response = await route.fetch();
    await api(owner,"members/remove",{workspaceID,recipientIssuer:"test.provider",recipientID:"second"});
    await route.fulfill({response});
  },{times:1});
  await button(b,"Refresh").press("Enter");
  await expect(button(b,"Back to direct messages")).toBeVisible();
  await expect(b.locator("body")).not.toContainText(line);
  await expect(draft(b)).toHaveCount(0);
  await expect(a.locator("#choices")).toBeVisible({timeout:10000});
  await invite(workspaceID,a,"second","viewer");
  await enter(a,"Studio");
  await direct(a);
  await expect(a.locator(".direct-choices button")).toHaveCount(0);
  await expect(a.locator(".direct-choices")).toContainText("Viewers cannot");
  await api(a,"direct/open",{workspaceID,memberID:bid},403);
  await api(owner,"members/remove",{workspaceID,recipientIssuer:"test.provider",recipientID:"second"});
  await invite(workspaceID,a,"second","member");
  await button(b,"Back to direct messages").press("Enter");
  const self = (await api(a,"members/directory",query)).members.find(m => m.self);
  await peer(b,self.id).press("Enter");
  await expect(draft(b)).toHaveValue("");
  await expect(b.locator("#messages")).not.toContainText(line);
  await api(b,"direct/messages",{...query,conversationID},403);
  await draft(b).fill("New conversation");
  await draft(b).press("Enter");
  await expect(b.locator("#messages")).toContainText("New conversation");
  await enter(a,"Library");
  await direct(a);
  await expect(a.locator(".direct-choices")).not.toContainText("Conversations");
  expect(errors).toEqual([]);
}

(async () => {
  const wide = await chromium.launch({headless:true});
  const phone = await webkit.launch({headless:true});
  try { await journey(wide,phone); }
  finally { await Promise.all([wide.close(),phone.close()]); }
})().catch(err => { console.error(err); process.exitCode = 1; });
