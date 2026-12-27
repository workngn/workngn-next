// Loopback HTTPS with disposable identities only.
const { chromium, webkit, expect } = require("@playwright/test");
const { api, button, client, errors } = require("./team-browser.cjs");

async function journey(wide, phone) {
  const owner = await client(wide,"first",1280);
  const other = await client(wide,"second",1280);
  const guest = await client(phone,"second",320);
  const {workspaceID} = await api(owner,"workspaces/create",{name:"Keep <team>"});
  const {inviteID} = await api(owner,"invites/create",
    {workspaceID,recipientIssuer:"test.provider",recipientID:"second",role:"member"});
  await api(guest,"invites/accept",{workspaceID,inviteID});

  const review = async page => {
    const action = button(page,"Review account closure");
    await expect(action).toBeEnabled();
    await action.press("Enter");
  };
  const confirm = page => button(page,"Permanently close account");
  await review(owner);
  await expect(owner.locator("#closure")).toContainText("Keep <team>");
  await expect(confirm(owner)).toHaveCount(0);
  const {confirmation} = await api(guest,"account/review",{});
  await api(other,"account/close",{confirmation,phrase:"CLOSE"},403);
  await api(guest,"account/close",{confirmation,phrase:"close"},400);
  await api(guest,"account/close",{confirmation,phrase:"CLOSE",user:"first"},400);

  await review(guest);
  await expect(guest.locator("#closure")).toContainText("Direct conversations become inaccessible");
  await button(guest,"Cancel").press("Enter");
  await review(guest);
  const phrase = guest.getByLabel("Type CLOSE to confirm");
  await phrase.fill("CLOSE!");
  await expect(confirm(guest)).toBeDisabled();
  await phrase.fill("CLOSE");
  await expect(confirm(guest)).toBeEnabled();
  expect(await guest.locator("#view").evaluate(el => el.scrollWidth <= el.clientWidth)).toBe(true);
  await phrase.press("Alt+Tab");
  await expect(confirm(guest)).toBeFocused();
  await confirm(guest).press("Enter");
  await expect(guest.locator("#status")).toContainText("Team account closed");
  await other.reload();
  await expect(button(other,"Sign in")).toBeVisible();
  await button(other,"Sign in").press("Enter");
  await expect(other.locator("#error")).toContainText("Access denied");
  await button(owner,"Cancel").press("Enter");
  await expect(owner.locator("#choices")).toContainText("Keep <team>");
  expect(errors).toEqual([]);
}

(async () => {
  const wide = await chromium.launch();
  const phone = await webkit.launch();
  try { await journey(wide,phone); }
  finally { await Promise.all([wide.close(),phone.close()]); }
})().catch(error => { console.error(error); process.exit(1); });
