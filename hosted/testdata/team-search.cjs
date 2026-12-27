// Disposable workspace with two signed-in people. No network beyond loopback.
const {chromium, webkit, expect} = require("@playwright/test");
const {api, button, client, enter, errors} = require("./team-browser.cjs");

const input = p => p.getByRole("searchbox");
const hits = p => p.locator(".search-hit");
const dialog = p => p.getByRole("dialog");
const composer = p => p.locator("#composer textarea");
async function search(page, query) {
  await button(page,"Search workspace").press("Enter");
  await expect(input(page)).toBeFocused();
  await input(page).fill(query);
  await input(page).press("Enter");
}

async function journey(wide, phone) {
  const owner = await client(wide,"first",1280);
  const member = await client(phone,"second",390);
  const create = async name => (await api(owner,"workspaces/create",{name})).workspaceID;
  const workspaceID = await create("Launch studio");
  const other = await create("Side project");
  const recipient = {recipientIssuer:"test.provider",recipientID:"second"};
  const {inviteID} = await api(owner,"invites/create",{workspaceID, ...recipient, role:"member"});
  await api(member,"invites/accept",{workspaceID,inviteID});
  const channel = async name => (await api(owner,"channels/create",{workspaceID,name})).channel.id;
  const first = await channel("general");
  const source = await channel("release");
  const post = async (channelID,body,parentID="") =>
    (await api(owner,"messages/create",{workspaceID,channelID,body,parentID})).message.id;
  const root = await post(source,"Can we publish the timeline on Friday?");
  const reply = await post(source,"Timeline approved after design review.",root);
  await api(owner,"tickets/from-message",{workspaceID,channelID:source,messageID:reply,body:"Share the timeline with the team"});
  await api(owner,"tickets/create",{workspaceID:other,ticketID:"NEXT",body:"Other workspace timeline"});
  const {members} = await api(owner,"members/directory",{workspaceID,after:"",limit:"100"});
  const {id} = await api(owner,"direct/open",{workspaceID, memberID:members.find(m => !m.self).id});
  await api(owner,"direct/send",{workspaceID,conversationID:id,body:"Confidential timeline"});
  for (const page of [owner,member]) {
    await enter(page,"Launch studio");
    const leaked = [];
    const inspect = req => {
      if ((req.url() + req.postData()).toLowerCase().includes("timeline") || req.url().includes("/api/direct/")) leaked.push(true);
    };
    page.on("request",inspect);
    await composer(page).fill("Unsent timeline");
    await search(page,"TiMeLiNe");
    await expect(hits(page)).toHaveCount(3);
    await expect(dialog(page).locator("mark")).toHaveCount(3);
    await expect(dialog(page)).toContainText("Launch studio");
    await expect(dialog(page)).not.toContainText("Confidential");
    await expect(dialog(page)).not.toContainText("Unsent");
    await expect(dialog(page)).not.toContainText("Other workspace");
    expect(await dialog(page).evaluate(el => el.scrollWidth <= el.clientWidth && el.offsetWidth <= innerWidth)).toBeTruthy();
    if (process.env.TEAM_SCREENSHOTS) await page.screenshot({path:process.env.TEAM_SCREENSHOTS + "/search-" + page.viewportSize().width + ".png"});
    await hits(page).filter({hasText:"Timeline approved"}).press("Enter");
    await expect(page.locator("#message-" + reply)).toBeFocused();
    await page.keyboard.press("Control+k");
    await expect(input(page)).toHaveValue("");
    await page.keyboard.press("Escape");
    await expect(dialog(page)).toHaveCount(0);
    if (page === member) await page.getByLabel("Switch channel").selectOption({label:"# general"});
    else await button(page,"# general").press("Enter");
    await expect(composer(page)).toHaveValue("Unsent timeline");
    await search(page,"timeline");
    await hits(page).filter({hasText:"Share the timeline"}).press("Enter");
    await expect(page.locator(".text")).toHaveText("Share the timeline with the team");
    await button(page,"Open conversation").press("Enter");
    await expect(page.locator("#message-" + reply)).toBeFocused();
    page.off("request",inspect);
    expect(leaked).toEqual([]);
  }

  // Ticket IDs can also be searched, including user-supplied punctuation.
  await api(owner,"tickets/create",{workspaceID,ticketID:"ED-42",body:"Design handoff"});
  await search(member,"ed-42");
  await expect(hits(member)).toHaveCount(1);
  await hits(member).press("Enter");
  await expect(member.locator(".text")).toHaveText("Design handoff");
  await button(member,"Direct messages").press("Enter");
  await member.locator(".direct-choices button").first().press("Enter");
  await composer(member).fill("Private draft");
  await search(member,"Confidential");
  await expect(dialog(member)).toContainText("No matches");
  await expect(dialog(member)).not.toContainText("Private draft");
  await member.keyboard.press("Escape");
  await expect(composer(member)).toHaveValue("Private draft");
  await button(member,"Tickets").press("Enter");
  await button(member,"Board").press("Enter");
  await button(member,"New ticket").press("Enter");
  await member.locator("#create-ticket textarea").fill("Keep this");
  await search(member,"publish");
  await hits(member).first().press("Enter");
  await expect(member.locator("#message-" + root)).toBeFocused();
  await button(member,"Tickets").press("Enter");
  await expect(member.locator(".ticket-board")).toBeVisible();
  await expect(member.locator("#create-ticket textarea")).toHaveValue("Keep this");

  for (let i=1;i<=27;i++) await post(first,"Copy <script> example " + i);
  await search(owner,"<script>");
  await expect(hits(owner)).toHaveCount(20);
  await expect(dialog(owner)).toContainText("Partial");
  await expect(dialog(owner).locator("script")).toHaveCount(0);
  await button(owner,"Continue search").press("Enter");
  await expect(hits(owner)).toHaveCount(7);
  await owner.keyboard.press("Escape");

  let held;
  await owner.route("**/api/tickets/list",route => { held = route; },{times:1});
  await search(owner,"timeline");
  await expect.poll(()=> Boolean(held)).toBe(true);
  await button(owner,"Stop search").press("Enter");
  await expect(dialog(owner)).toContainText("Search stopped");
  await held.abort();
  await owner.keyboard.press("Escape");

  // An existing result page must also disappear when access is removed.
  const reader = await client(phone,"second",320);
  await enter(reader,"Launch studio");
  await search(reader,"timeline");
  await expect(hits(reader)).toHaveCount(3);
  expect(await dialog(reader).evaluate(el => el.scrollWidth<=el.clientWidth && el.offsetWidth<=innerWidth)).toBeTruthy();
  // Revoke access with a result page in flight in the other window.
  await member.route("**/api/messages/list",async route=>{
    const result = await route.fetch();
    await api(owner,"members/remove",{workspaceID,...recipient});
    await route.fulfill({response:result});
  },{times:1});
  await search(member,"timeline");
  await expect(member.locator("#choices")).toContainText("No active memberships");
  await expect(dialog(member)).toHaveCount(0);
  await expect(member.locator("body")).not.toContainText("timeline");
  await expect(reader.locator("#choices")).toContainText("No active memberships",{timeout:9500});
  await expect(dialog(reader)).toHaveCount(0);
  await expect(reader.locator("body")).not.toContainText("timeline");

  // Sparse matches are limited by pages even when the results list is empty.
  for (let i=1;i<=4;i++) await channel("notes-" + i);
  const last = await channel("archive");
  await post(last,"A literal draft [v1.2] *");
  const reads = [];
  const track = req => { if (req.url().endsWith("/list") && req.postDataJSON().limit === "25") reads.push(true); };
  owner.on("request",track);
  await search(owner,"[v1.2] *");
  await expect(dialog(owner)).toContainText("Partial");
  await expect(hits(owner)).toHaveCount(0);
  expect(reads).toHaveLength(8);
  owner.off("request",track);
  await button(owner,"Continue search").press("Enter");
  await expect(hits(owner)).toContainText("A literal draft");
  await expect(hits(owner).locator("mark")).toHaveText("[v1.2] *");
  await hits(owner).press("Enter");
  await expect(owner.locator("#title")).toHaveText("# archive");
  await expect(button(owner,"# archive")).toHaveAttribute("aria-current","page");
  expect(errors).toEqual([]);
}

(async () => {
  const wide = await chromium.launch({headless:true});
  const phone = await webkit.launch({headless:true});
  try { await journey(wide,phone); }
  finally { await Promise.all([wide.close(),phone.close()]); }
})().catch(err => { console.error(err); process.exitCode = 1; });
