// Three independent identities and a two-seat workspace on local TLS only.
const {chromium, webkit, expect} = require("@playwright/test");
const {api, button, client, errors} = require("./team-browser.cjs");
const press = (page, name) => button(page,name).press("Enter");

async function capture(page, area, name) {
  expect(await page.locator("#view").evaluate(el => el.scrollWidth <= el.clientWidth)).toBe(true);
  if (process.env.TEAM_SCREENSHOTS) {
    await area.screenshot({path:process.env.TEAM_SCREENSHOTS + "/" + name + "-" + page.viewportSize().width + ".png"});
  }
}

async function invitations(wide, phone) {
  const owner = await client(wide,"first",1280);
  const guest = await client(phone,"second",320);
  const other = await client(wide,"third",960);
  const name = "Drawing studio";
  const {workspaceID} = await api(owner,"workspaces/create",{name});
  const availability = {workspaceID,scope:"seats"};
  let attempts = 0, usageRequests = 0;
  guest.on("request", request => {
    if (request.url().endsWith("/invites/accept")) attempts++;
    if (request.url().endsWith("/workspaces/usage")) usageRequests++;
  });
  await owner.reload();
  await owner.locator("#choices button").press("Enter");
  await press(owner,"People");
  const direct = owner.locator("form").filter({has:button(owner,"Create invitation")});
  await direct.locator("[name=recipientIssuer]").fill("test.provider");
  await direct.locator("[name=recipientID]").fill("second");
  await press(owner,"Create invitation");
  const seats = owner.locator(".invitation-seats");
  await expect(seats).toContainText("A seat is available");
  await expect(seats).toContainText("do not reserve");
  const review = async () => {
    const inviteID = await owner.locator("code").last().textContent();
    await guest.locator("input[name=workspaceID]").fill(workspaceID);
    await guest.locator("input[name=inviteID]").fill(inviteID);
    await press(guest,"Review invitation");
    await expect(guest.locator("h2")).toHaveText(name);
    await expect(guest.locator(".panel")).toContainText("Your role will be viewer.");
  };
  await review();

  // A different invitee takes the last seat after the first review.
  const recipient = {workspaceID,recipientIssuer:"test.provider",recipientID:"third"};
  const {inviteID} = await api(owner,"invites/create",{...recipient,role:"member"});
  await api(other,"invites/accept",{workspaceID,inviteID});
  await api(other,"workspaces/usage",availability,403);
  expect(await api(owner,"workspaces/usage",availability)).toEqual({seatAvailable:false});
  await press(owner,"Check seats again");
  await expect(seats).toContainText("New joins blocked");
  await expect(seats).toContainText("People → View usage");
  await expect(seats).not.toContainText("Example");
  await capture(owner,seats,"owner-blocked");
  await owner.route("**/api/workspaces/usage", r => r.fulfill({status:503}), {times:1});
  await press(owner,"Check seats again");
  await expect(seats).toContainText("Could not check seats");
  await expect(seats).not.toContainText("New joins blocked");
  await expect(owner.locator("code")).toHaveCount(2);

  async function blocked() {
    await press(guest,"Accept invitation");
    await expect(guest.locator("h2")).toHaveText("You haven’t joined yet");
    await expect(guest.locator(".panel")).toContainText("workspace may be full");
    await expect(guest.locator(".panel")).toContainText("Ask the owner");
    await expect(button(guest,"Accept invitation")).toHaveCount(0);
    const text = await guest.locator("body").innerText();
    expect([name,workspaceID,"Your role","test.provider","Example","invoice","plan"].some(part => text.includes(part))).toBe(false);
    expect((await api(guest,"workspaces/list",{})).workspaces).toEqual([]);
  }
  await blocked();
  await capture(guest,guest.locator(".panel"),"invitee-blocked");
  await press(owner,"Revoke invitation");
  await expect(owner.locator("#status")).toHaveText("Invitation revoked.");
  await press(guest,"Review invitation again");
  await expect(guest.locator("#error")).toContainText("Access denied");
  await expect(button(guest,"Review invitation again")).toHaveCount(0);
  await expect(guest.locator("input[name=inviteID]")).toHaveValue("");
  await expect(guest.locator("body")).not.toContainText("workspace may be full");
  expect(attempts).toBe(1);

  // Request-based invitations also work at capacity. Only a fresh review
  // and a second explicit acceptance can use the newly available seat.
  const request = await api(guest,"invite-requests/create",{workspaceID});
  await owner.locator("input[name=code]").fill(request.code);
  await press(owner,"Review request");
  await expect(seats).toContainText("New joins blocked");
  expect(await owner.locator(".confirmation").textContent() === request.confirmation).toBe(true);
  await owner.getByRole("checkbox").press("Space");
  await press(owner,"Confirm invitation");
  await expect(owner.locator("#title")).toHaveText("Invitation created");
  await expect(seats).toContainText("New joins blocked");
  await review();
  await blocked();
  await api(owner,"members/remove",recipient);
  await press(owner,"Check seats again");
  await expect(seats).toContainText("A seat is available");
  await expect(button(owner,"Check seats again")).toBeFocused();
  await press(guest,"Review invitation again");
  await expect(guest.locator("h2")).toHaveText(name);
  expect(attempts).toBe(2);
  await press(guest,"Accept invitation");
  await expect(guest.locator("nav")).toContainText("viewer");
  expect(attempts).toBe(3);
  expect(usageRequests).toBe(0);
  expect(errors).toEqual([]);
}

(async () => {
  const wide = await chromium.launch({headless:true});
  const phone = await webkit.launch({headless:true});
  try { await invitations(wide,phone); }
  finally { await Promise.all([wide.close(),phone.close()]); }
})().catch(error => { console.error(error); process.exit(1); });
