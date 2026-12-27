// Separate sessions on the local TLS fixture.
const {chromium,webkit,expect} = require("@playwright/test");
const {api,button,client,enter,errors} = require("./team-browser.cjs");

async function journey(wide,phone) {
  const owner = await client(wide,"first",1280);
  const member = await client(phone,"second",320);
  const viewer = await client(wide,"third",800);
  const name = "Field notes";
  const {workspaceID} = await api(owner,"workspaces/create",{name});
  const recipient = {workspaceID,recipientIssuer:"test.provider",recipientID:"second"};
  for (const [page,recipientID,role] of [[member,"second","member"],[viewer,"third","viewer"]]) {
    const {inviteID} = await api(owner,"invites/create",{...recipient,recipientID,role});
    await api(page,"invites/accept",{workspaceID,inviteID});
  }
  const channelID = (await api(owner,"channels/create",{workspaceID,name:"general"})).channel.id;
  const post = async (body,parentID="") => (await api(owner,"messages/create",{workspaceID,channelID,body,parentID})).message.id;
  const root = await post("Meet at noon?");
  const reply = await post("See you there!",root);
  const add = {workspaceID,channelID,messageID:root,reaction:"like",active:"true"};
  const page = {workspaceID,channelID,after:"",limit:"1"};
  await api(viewer,"reactions/set",add,403);
  await api(owner,"reactions/set",{...add,reaction:"unknown"},400);
  await api(owner,"reactions/set",{...add,memberID:"other"},400);
  const other = await api(owner,"workspaces/create",{name:"Other"});
  await api(owner,"reactions/set",{...add,workspaceID:other.workspaceID},403);
  await api(owner,"reactions/list",{...page,workspaceID:other.workspaceID},403);
  const otherChannel = (await api(owner,"channels/create",{workspaceID,name:"other"})).channel.id;
  await api(owner,"reactions/set",{...add,channelID:otherChannel},403);
  await api(owner,"reactions/list",{...page,channelID:otherChannel,after:root},403);
  for (const p of [owner,member,viewer]) await enter(p,name);
  const like = p=>p.locator("#like-"+root);
  await owner.locator("#composer textarea").fill("Draft");
  await like(owner).press("Space");
  await expect(like(owner)).toHaveAttribute("aria-pressed","true");
  await expect(like(owner)).toBeFocused();
  await api(owner,"reactions/set",add);
  await expect(like(member)).toHaveText(/1$/,{timeout:10000});
  await like(member).click();
  await expect(like(member)).toHaveText(/2$/);
  await member.locator("#celebrate-"+reply).press("Enter");
  await expect(member.locator("#celebrate-"+reply)).toHaveAttribute("aria-pressed","true");
  expect((await api(owner,"reactions/list",page)).reactions[0].like).toHaveLength(2);
  expect((await api(owner,"reactions/list",{...page,after:root})).reactions[0].celebrate).toHaveLength(1);
  for (const p of [viewer,owner,member]) {
    if (p!==member) await button(p,"Refresh").press("Enter");
    await expect(p.locator(".reply .attribution")).toContainText("Celebrate");
    expect(await p.locator("#messages").evaluate(el=>el.scrollWidth<=el.clientWidth)).toBe(true);
    if(process.env.TEAM_SCREENSHOTS) await p.screenshot({path:process.env.TEAM_SCREENSHOTS+"/reactions-"+p.viewportSize().width+".png"});
  }
  await expect(viewer.locator(".reactions button")).toHaveCount(0);
  await expect(owner.locator(".attribution").first()).toContainText("You");
  await expect(owner.locator("#composer textarea")).toHaveValue("Draft");
  await like(member).press("Enter");
  await expect(like(member)).toHaveAttribute("aria-pressed","false");
  await expect(like(member)).toHaveText(/1$/);
  await api(member,"reactions/set",{...add,active:"false"});
  expect((await api(owner,"reactions/list",page)).reactions[0].like).toHaveLength(1);
  await member.route("**/api/reactions/list",async route=>{
    const response=await route.fetch();
    await api(owner,"members/remove",recipient);
    await route.fulfill({response});
  },{times:1});
  await button(member,"Refresh").press("Enter");
  await expect(member.locator("#choices")).toBeVisible();
  await expect(member.locator(".reactions")).toHaveCount(0);
  await api(member,"reactions/set",add,403);
  await api(member,"reactions/list",page,403);
  await button(owner,"Refresh").press("Enter");
  await expect(owner.locator(".reply .attribution")).toContainText("Former member");
  await expect(like(owner)).toHaveAttribute("aria-pressed","true");
  expect(errors).toEqual([]);
}
(async()=>{
  const wide=await chromium.launch({headless:true}),phone=await webkit.launch({headless:true});
  try { await journey(wide,phone); }
  finally { await Promise.all([wide.close(),phone.close()]); }
})().catch(error=>{console.error(error);process.exit(1);});
