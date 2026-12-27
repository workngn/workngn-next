// Three synthetic people on a disposable loopback team service.
const {chromium,webkit,expect} = require("@playwright/test");
const {api,button,client,enter,errors} = require("./team-browser.cjs");
const press = (page,name) => button(page,name).press("Enter");
async function evidence(page, name) {
  expect(await page.locator("#view").evaluate(el=>el.scrollWidth<=el.clientWidth)).toBe(true);
  if(process.env.TEAM_SCREENSHOTS) await page.screenshot({path:process.env.TEAM_SCREENSHOTS+"/"+name+"-"+page.viewportSize().width+".png"});
}
async function run(wide,phone) {
  const owner=await client(wide,"first",1280);
  const viewer=await client(phone,"second",320);
  const member=await client(wide,"third",920);
  const name="Workshop";
  const {workspaceID}=await api(owner,"workspaces/create",{name});
  for(const [recipientID,role,page] of [["second","viewer",viewer],["third","member",member]]) {
    const {inviteID}=await api(owner,"invites/create",{workspaceID,role,recipientIssuer:"test.provider",recipientID});
    await api(page,"invites/accept",{workspaceID,inviteID});
    await api(page,"members/name",{workspaceID,expectedName:"",name:"River"});
  }
  const {members}=await api(viewer,"members/directory",{workspaceID,after:"",limit:"100"});
  const ref=members.find(m=>m.self).id.slice(0,8);
  for(const name of ["general","review"]) await api(owner,"channels/create",{workspaceID,name});
  for(const page of [owner,viewer,member]) await enter(page,name);
  await press(owner,"# review");
  await expect(owner.locator("#title")).toHaveText("# review");
  const text=owner.locator("#composer textarea");
  await text.pressSequentially("@");
  await owner.getByRole("combobox",{name:"Find a member"}).press("Escape");
  await expect(text).toHaveValue("@");
  await expect(text).toBeFocused();
  await press(owner,"Mention a member");
  await owner.getByRole("option").filter({hasText:ref}).click();
  const remove = owner.getByRole("button",{name:/Remove mention of River/});
  await expect(remove).toHaveCount(1);
  await press(owner,"# general");
  await expect(owner.locator("#title")).toHaveText("# general");
  await expect(remove).toHaveCount(0);
  await press(owner,"# review");
  await remove.press("Enter");
  await expect(remove).toHaveCount(0);
  await text.fill("Ready?");
  await text.press("Enter");
  await press(owner,"Reply");
  await text.pressSequentially("@River");
  const search=owner.getByRole("combobox",{name:"Find a member"});
  await expect(search).toBeFocused();
  const choices=owner.getByRole("option").filter({hasText:"River"});
  await expect(choices).toHaveCount(2);
  await evidence(owner,"picker");
  await search.press("ArrowDown");
  if(!(await choices.first().innerText()).includes(ref)) await search.press("ArrowDown");
  await search.press("Enter");
  await expect(text).toBeFocused();
  await text.fill("Please review the map.");
  await text.press("Enter");
  await expect(owner.locator(".reply .mention")).toContainText(ref);
  await press(member,"Mentions");
  await expect(member.locator("#view")).toContainText("No mentions");
  await press(viewer,"Mentions");
  await expect(viewer.locator(".mention-result")).toHaveCount(1);
  await evidence(viewer,"inbox");
  await viewer.locator(".mention-result").press("Enter");
  await expect(viewer.locator(".reply")).toBeFocused();
  await expect(viewer.locator("#title")).toHaveText("# review");
  await expect(viewer.locator("#composer")).toHaveCount(0);
  await evidence(viewer,"source");
  await press(owner,"Direct messages");
  await owner.locator(".direct-choices button[data-peer]").press("Enter");
  await expect(text).toBeVisible();
  await expect(button(owner,"Mention a member")).toHaveCount(0);
  await text.pressSequentially("@River");
  await expect(owner.getByRole("dialog")).toHaveCount(0);
  await viewer.route("**/api/messages/list", async route=>{
    const response=await route.fetch();
    await api(owner,"members/remove",{workspaceID,recipientIssuer:"test.provider",recipientID:"second"});
    await route.fulfill({response});
  },{times:1});
  await press(viewer,"Mentions");
  await expect(viewer.locator("#choices")).toBeVisible();
  await expect(viewer.locator("body")).not.toContainText("Please review the map.");
  expect(errors).toEqual([]);
}
(async()=>{
  const wide=await chromium.launch({headless:true});
  const phone=await webkit.launch({headless:true});
  try {await run(wide,phone);} finally {await Promise.all([wide.close(),phone.close()]);}
})().catch(error=>{console.error(error);process.exit(1);});
