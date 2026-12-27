// Local TLS only. Another session adds links without posting more messages.
const {chromium,webkit,expect} = require("@playwright/test");
const {api,button,client,enter,errors} = require("./team-browser.cjs");
const press = (page,name) => button(page,name).press("Enter");

async function journey(wide,phone) {
  const owner = await client(wide,"first",1280);
  const viewer = await client(phone,"second",320);
  const name = "Field notes";
  const {workspaceID} = await api(owner,"workspaces/create",{name});
  const recipient = {workspaceID,recipientIssuer:"test.provider",recipientID:"second"};
  const {inviteID} = await api(owner,"invites/create",{...recipient,role:"viewer"});
  await api(viewer,"invites/accept",{workspaceID,inviteID});
  const channelID = (await api(owner,"channels/create",{workspaceID,name:"general"})).channel.id;
  const post = async (body,parentID="") => (await api(owner,"messages/create",{workspaceID,channelID,body,parentID})).message.id;
  const root = await post("Where should we meet?");
  const reply = await post("By the library.",root);
  await post("I can bring the maps.",root);
  await enter(owner,name);
  await enter(viewer,name);
  await owner.locator("#composer textarea").fill("Keep this draft");
  const link = async (messageID,body) => (await api(owner,"tickets/from-message",{workspaceID,channelID,messageID,body})).ticket;
  await link(root,"Choose a meeting point");
  const ticket = await link(reply,"Check opening hours");
  await api(owner,"tickets/from-message",{workspaceID,channelID,messageID:reply,body:"Duplicate"},403);
  for (const page of [owner,viewer]) {
    await press(page,"Refresh");
    await expect(page.locator(".linked-ticket")).toHaveCount(2);
    await expect(page.locator(".reply").last().locator(".linked-ticket")).toHaveCount(0);
    expect(await page.locator("#messages").evaluate(el=>el.scrollWidth<=el.clientWidth)).toBe(true);
    if (process.env.TEAM_SCREENSHOTS) await page.screenshot({path:process.env.TEAM_SCREENSHOTS+"/links-"+page.viewportSize().width+".png"});
    for (const [id,body] of [[reply,"Check opening hours"],[root,"Choose a meeting point"]]) {
      const row=page.locator("#message-"+id);
      await row.locator(":scope > .linked-ticket").press("Enter");
      await expect(page.locator(".text")).toHaveText(body);
      await press(page,"Open conversation");
      await expect(row).toBeFocused();
    }
  }
  await expect(owner.locator("#composer textarea")).toHaveValue("Keep this draft");
  await expect(button(viewer,"Make ticket")).toHaveCount(0);
  await api(owner,"tickets/edit",{workspaceID,ticketID:ticket.id,version:ticket.version,body:"Check weekend hours"});
  await press(viewer,"Refresh");
  await expect(viewer.locator(".reply .linked-ticket")).toContainText("Check weekend hours");
  // Lose access after the server sent the link page but before it is displayed.
  await viewer.route("**/api/tickets/list",async route=>{
    const response=await route.fetch();
    await api(owner,"members/remove",recipient);
    await route.fulfill({response});
  },{times:1});
  await press(viewer,"Refresh");
  await expect(viewer.locator("#choices")).toBeVisible();
  await expect(viewer.locator("body")).not.toContainText("Check weekend hours");
  expect(errors).toEqual([]);
}

(async()=>{
  const wide=await chromium.launch({headless:true});
  const phone=await webkit.launch({headless:true});
  try { await journey(wide,phone); }
  finally { await Promise.all([wide.close(),phone.close()]); }
})().catch(error=>{console.error(error);process.exit(1);});
