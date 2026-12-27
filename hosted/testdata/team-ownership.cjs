// The old owner closes their account only after the new owner accepts.
const {chromium, webkit, expect} = require("@playwright/test");
const {api, button, client, errors} = require("./team-browser.cjs");
const press = (page, name) => button(page,name).press("Enter");
const status = page => page.locator("#status");

async function journey(wide, phone) {
  const owner = await client(wide,"first",1280);
  const member = await client(phone,"second",320);
  const {workspaceID} = await api(owner,"workspaces/create",{name:"Small team"});
  const {inviteID} = await api(owner,"invites/create",
    {workspaceID,recipientIssuer:"test.provider",recipientID:"second",role:"member"});
  await api(member,"invites/accept",{workspaceID,inviteID});
  for (const page of [owner,member]) {
    await api(page,"members/name",{workspaceID,expectedName:"",name:"Sam <team>"});
    await page.reload();
    await page.locator("#choices button").press("Enter");
    await press(page,"People");
    await expect(page.locator("#roster li")).toHaveCount(2);
  }

  const send = async () => {
    await press(owner,"Manage ownership");
    await owner.locator("#view button.choice").press("Enter");
    await expect(button(owner,"Send ownership offer")).toBeDisabled();
    await owner.getByRole("checkbox").press("Space");
    await press(owner,"Send ownership offer");
    await expect(status(owner)).toContainText("Offer sent");
  };
  await send();
  await press(member,"Check ownership offers");
  await expect(button(member,"Accept ownership")).toBeDisabled();
  await press(owner,"Manage ownership");
  await press(owner,"Cancel offer");
  await expect(status(owner)).toContainText("Offer cancelled");
  await member.getByRole("checkbox").press("Space");
  await press(member,"Accept ownership");
  await expect(member.locator("#error")).toContainText("Review expired");
  await member.locator("#choices button").press("Enter");
  await press(member,"People");

  await send();
  await press(member,"Check ownership offers");
  await expect(member.locator("#view bdi")).toHaveText(["Sam <team>", "Sam <team>"]);
  const ids = await member.locator("#view code").allTextContents();
  expect(ids.length).toBe(2);
  expect(ids[0]).not.toBe(ids[1]);
  expect(await member.locator("#view").evaluate(el => el.scrollWidth <= el.clientWidth)).toBe(true);
  await member.getByRole("checkbox").press("Space");
  await press(member,"Accept ownership");
  await expect(status(member)).toContainText("You now own");
  await expect(button(member,"Manage ownership")).toBeVisible();
  await owner.reload();
  await expect(owner.locator("#choices button")).toContainText("member");
  await button(owner,"Review account closure").click();
  await owner.getByLabel("Type CLOSE to confirm").fill("CLOSE");
  await press(owner,"Permanently close account");
  await expect(status(owner)).toContainText("Team account closed");
  await press(member,"Workspaces");
  await button(member,"Review account closure").click();
  await expect(member.locator("#closure")).toContainText("Small team");
  await expect(button(member,"Permanently close account")).toHaveCount(0);
  expect(errors).toEqual([]);
}

(async () => {
  const wide = await chromium.launch();
  const phone = await webkit.launch();
  try { await journey(wide,phone); }
  finally { await Promise.all([wide.close(),phone.close()]); }
})().catch(error => { console.error(error); process.exit(1); });
