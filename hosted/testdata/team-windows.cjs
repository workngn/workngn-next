// Disposable identities. Only launched by TestTeamBrowserWalkthrough.
const { chromium, webkit, expect } = require("@playwright/test");
const url = new URL(process.argv[2]);
if (url.protocol !== "https:" || url.hostname !== "127.0.0.1") throw Error("Expected the local TLS fixture");
const errors = [];
const by = (p, name) => p.getByRole("button", { name, exact: true });
const click = (p, name) => by(p, name).click();
const form = (p, name) => p.locator("form").filter({ has: by(p, name) });
async function fill(p, name, data) {
  const target = form(p, name);
  for (const [key,value] of Object.entries(data)) await target.locator("[name=" + key + "]").fill(value);
}
async function open(browser, subject, width) {
  const p = await browser.newPage({ ignoreHTTPSErrors:true, viewport:{ width, height:780 } });
  p.setDefaultTimeout(6000);
  p.on("pageerror", e => errors.push(e.message));
  await p.route("**/*", r => new URL(r.request().url()).origin === url.origin ? r.continue() : r.abort());
  await p.addInitScript(id => { window.testSubject=id; }, subject);
  await p.goto(url.href);
  await by(p,"Sign in").focus();
  await p.keyboard.press("Enter");
  await by(p,"Create workspace").waitFor();
  return p;
}
async function contributions(page, name, bodies) {
  const save = by(page, "Download my contributions");
  await save.focus();
  await expect(save).toBeFocused();
  expect(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth)).toBeTruthy();
  if (process.env.TEAM_SCREENSHOTS) await page.screenshot({path:process.env.TEAM_SCREENSHOTS + "/export-" + page.viewportSize().width + ".png"});
  const downloaded = page.waitForEvent("download");
  await page.keyboard.press("Enter");
  const file = await downloaded;
  expect(file.suggestedFilename()).toBe("workngn-contributions.json");
  const data = JSON.parse(await require("node:fs/promises").readFile(await file.path(), "utf8"));
  expect(Object.keys(data).sort()).toEqual(["messages", "name"]);
  expect(data.name).toBe(name);
  expect(data.messages.map(row => row.body)).toEqual(bodies);
  for (const row of data.messages) expect(Object.keys(row).sort()).toEqual(["body","channelID","createdAt","id","parentID"]);
  await file.delete();
}

async function interruptDownload(page) {
  let files = 0;
  const downloaded = () => files++;
  page.on("download", downloaded);
  for (const cancel of [true, false]) {
    let pending;
    const intercept = route => {
      if (!route.request().postDataJSON().afterMessageID) return route.continue();
      pending = route;
    };
    await page.route("**/api/account/export", intercept);
    try {
      await click(page, "Download my contributions");
      await expect.poll(() => Boolean(pending)).toBe(true);
      if (cancel) await click(page, "Cancel download");
      await pending.abort();
      if (cancel) await expect(page.locator("#status")).toHaveText("Download canceled.");
      else await expect(page.locator("#error")).toContainText("No file was created");
      expect(files).toBe(0);
    } finally { await page.unroute("**/api/account/export", intercept); }
  }
  page.off("download", downloaded);
}

// Hold the final response until a different person has removed access.
// A fully fetched page alone must never be enough to download the file.
async function removeDuringExport(owner, member) {
  const other = await open(member.context().browser(), "second", 390);
  const board = await open(member.context().browser(), "second", 390);
  try {
    await board.getByRole("button", {name:/Design studio.*member/}).click();
    await click(board, "Tickets");
    await by(board, "Board").press("Enter");
    await expect(board.locator(".ticket-board")).toContainText("Approved after review");
    await other.getByRole("button", {name:/Design studio.*member/}).click();
    await click(other, "People");
    let downloaded = false;
    other.on("download", () => { downloaded = true; });
    await other.route("**/api/account/export", async route => {
      const response = await route.fetch();
      await click(owner, "Remove member");
      await expect(owner.locator("#status")).toHaveText("Member removed.");
      await route.fulfill({response});
    });
    await click(other, "Download my contributions");
    await expect(other.locator("#choices")).toContainText("No active memberships");
    expect(downloaded).toBe(false);
    await expect(board.locator("#choices")).toContainText("No active memberships",{timeout:9500});
    await expect(board.locator("body")).not.toContainText("Approved after review");
    await expect(board.locator(".ticket-board")).toHaveCount(0);
  } finally { await other.close(); await board.close(); }
}

async function usage(page, seats, counts) {
  await by(page,"View usage").focus();
  await page.keyboard.press("Enter");
  const summary = page.locator("#usage-summary");
  await expect(summary).toContainText("Example");
  await expect(summary).toContainText(seats);
  await expect(summary).toContainText(seats === "2 of 2" ?
    "New joins blocked · All seats in use" : "1 seat available · Invitees can join");
  await expect(summary.locator("table, .simulated-invoices")).toHaveCount(0);
  await expect(summary.locator("dd")).toHaveText(counts.map(String));
  await click(page,"Refresh usage");
  await expect(summary.locator("dd")).toHaveText(counts.map(String));
  expect(await page.evaluate(()=>document.documentElement.scrollWidth<=innerWidth)).toBeTruthy();
  if (process.env.TEAM_SCREENSHOTS) await page.screenshot({path:process.env.TEAM_SCREENSHOTS + "/usage-" + page.viewportSize().width + ".png"});
  await click(page,"Hide usage");
  await expect(summary).toBeHidden();
}

async function setName(page, name) {
  await fill(page, "Save name", {name});
  await by(page, "Save name").press("Enter");
  await expect(page.locator("#status")).toContainText("Display name saved");
}

async function displayNames(owner, member) {
  const shared = "Avery <img src=x>";
  await click(owner, "People");
  await setName(owner, shared);
  await click(member, "People");
  await expect(by(member, "Create invitation")).toHaveCount(0);
  await expect(by(member, "Review removal")).toHaveCount(0);
  await expect(by(member, "View usage")).toHaveCount(0);
  await expect(member.locator("#roster")).toContainText(shared);
  await expect(member.locator("img")).toHaveCount(0);
  await setName(member, shared);
  if (process.env.TEAM_SCREENSHOTS) await member.screenshot({path:process.env.TEAM_SCREENSHOTS + "/names-390.png"});
  const names = await member.locator("#roster li strong").allTextContents();
  expect(names).toHaveLength(2);
  expect(names.every(label => label.includes(shared))).toBeTruthy();
  expect(new Set(names).size).toBe(2);
  await click(owner, "# planning");
  await expect(owner.locator(".reply strong")).toContainText(shared);
  await expect(owner.locator("#messages img")).toHaveCount(0);
  const another = await open(member.context().browser(), "second", 960);
  try {
    await another.getByRole("button", {name:/Design studio.*member/}).click();
    await click(another, "People");
    await fill(another, "Save name", {name:"Drew"});
    await setName(member, "Sam");
    await click(another, "Save name");
    await expect(another.locator("#error")).toContainText("name changed");
    await expect(another.locator("input[name=name]")).toHaveValue("Drew");
    await expect(another.locator("#roster")).toContainText("Sam");
    await click(another, "Sign out");
  } finally { await another.close(); }
  await expect(owner.locator(".reply strong")).toContainText("Sam", {timeout:9500});
  await click(owner, "People");
  await setName(owner, "");
  await setName(owner, "Robin");
  await member.getByLabel("Switch channel").selectOption({label:"# planning"});
  await expect(member.locator(".message > strong")).toContainText("Robin");
  await expect(member.locator("#composer textarea")).toHaveValue("Draft");
  await click(owner, "# planning");
  await expect(owner.locator(".reply strong")).toContainText("Sam");
  if (process.env.TEAM_SCREENSHOTS) {
    for (const p of [owner,member]) {
      await p.screenshot({path:process.env.TEAM_SCREENSHOTS + "/channel-" + p.viewportSize().width + ".png"});
    }
  }
}

async function sharedBoard(owner, member, teammate) {
  const filter = (p, key) => p.locator(".ticket-filters select[name=" + key + "]");
  const lane = (p, key) => p.locator('.ticket-board [data-status="' + key + '"]');
  for (const p of [owner, member]) {
    await filter(p,"assigneeID").selectOption(teammate);
    await by(p,"Board").press("Enter");
    await expect(by(p,"Board")).toHaveAttribute("aria-pressed","true");
    await expect(p.locator(".ticket-board .choice")).toHaveCount(1);
    await expect(lane(p,"in_progress")).toContainText("Urgent");
    await expect(lane(p,"in_progress")).toContainText(p === member ? "You" : "Sam");
    await filter(p,"priority").selectOption("low");
    await expect(p.locator(".ticket-board .choice")).toHaveCount(0);
    await by(p,"List").press("Enter");
    await expect(filter(p,"priority")).toHaveValue("low");
    await expect(p.locator(".choice")).toHaveCount(0);
    await by(p,"Clear filters").press("Enter");
    await by(p,"Board").press("Enter");
    await expect(p.locator(".ticket-board .choice")).toHaveCount(2);
    await expect(p.locator(".ticket-board h3")).toHaveCount(4);
  }
  const linked = p => p.getByRole("button",{name:/Review release timing/});
  await linked(owner).press("Enter");
  await click(owner,"Update details");
  await owner.locator(".triage select[name=status]").selectOption("review");
  await owner.locator(".triage select[name=priority]").selectOption("high");
  await by(member,"New ticket").press("Enter");
  await expect(form(member,"Create ticket").locator("input")).toBeFocused();
  await fill(member,"Create ticket",{ticketID:"DRAFT",body:"Keep this draft"});
  const draft = form(member,"Create ticket").locator("textarea");
  await click(owner,"Save details");
  await expect(lane(member,"review")).toContainText("Review release timing",{timeout:9500});
  await expect(draft).toHaveValue("Keep this draft");
  await expect(draft).toBeFocused();
  await click(owner,"All tickets");
  await expect(linked(owner)).toBeFocused();
  await filter(member,"priority").selectOption("high");
  await linked(member).press("Enter");
  await expect(member.locator(".ticket-activity")).toContainText("Normal → High");
  await click(member,"All tickets");
  await expect(filter(member,"priority")).toHaveValue("high");
  await expect(linked(member)).toBeFocused();
  await expect(draft).toHaveValue("Keep this draft");
  await click(member,"Clear filters");
  await draft.focus();
  for (const [ticketID,body] of [["WNG-2","Draft the announcement"],["WNG-3","Check the release notes on a phone"]]) {
    await click(owner,"New ticket");
    await fill(owner,"Create ticket",{ticketID,body});
    await click(owner,"Create ticket");
    if (ticketID === "WNG-3") {
      await click(owner,"Update details");
      await owner.locator(".triage select[name=status]").selectOption("done");
      await owner.locator(".triage select[name=priority]").selectOption("low");
      await owner.locator(".triage select[name=assigneeID]").selectOption(teammate);
      await click(owner,"Save details");
    }
    await click(owner,"All tickets");
    await expect(owner.locator(".ticket-card:focus")).toContainText(ticketID);
  }
  await expect(lane(member,"done")).toContainText("WNG-3",{timeout:9500});
  await expect(draft).toBeFocused();
  await by(member,"Hide form").press("Enter");
  await expect(draft).toBeHidden();
  await expect(by(member,"Resume draft")).toBeFocused();
  for (const p of [owner,member]) {
    await expect(p.locator(".ticket-board h3 span")).toHaveText(["1","1","1","1"]);
    await by(p,"Board").focus();
    await p.locator("#view").evaluate(el => el.scrollTop = 0);
    expect(await p.evaluate(()=>document.documentElement.scrollWidth<=innerWidth && document.getElementById("view").scrollWidth<=document.getElementById("view").clientWidth)).toBeTruthy();
    if (process.env.TEAM_SCREENSHOTS) await p.screenshot({path:process.env.TEAM_SCREENSHOTS + "/board-" + p.viewportSize().width + ".png"});
  }
  await member.setViewportSize({width:320,height:600});
  expect(await member.locator("#view").evaluate(el => el.scrollWidth <= el.clientWidth)).toBeTruthy();
  await by(member,"Resume draft").press("Enter");
  await expect(draft).toHaveValue("Keep this draft");
  await member.setViewportSize({width:390,height:780});
  await linked(member).press("Enter");
  await click(member,"Open conversation");
  await expect(member.locator(".reply")).toBeFocused();
  await click(member,"Tickets");
  await expect(member.locator(".ticket-board .choice")).toHaveCount(4);
}

async function triage(owner, member) {
  const pick = (p, field, value) => p.locator(".triage select[name=" + field + "]").selectOption(value);
  await member.route("**/api/tickets/read", route => route.abort(), { times:1 });
  await click(member, "Reload ticket");
  await expect(member.locator("#error")).toBeVisible();
  await expect(by(member, "Update details")).toBeEnabled();
  await expect(by(member, "Reload ticket")).toBeEnabled();

  let pending;
  await member.route("**/api/tickets/read", route => { pending = route; }, { times:1 });
  await click(member, "Reload ticket");
  await expect.poll(() => Boolean(pending)).toBe(true);
  await expect(member.locator("#status")).toHaveText("Reloading ticket…");
  for (const name of ["Update details", "Edit ticket", "Reload ticket"]) {
    await expect(by(member, name)).toBeDisabled();
  }
  await pending.continue();
  await click(member, "Update details");
  await pick(member, "status", "in_progress");
  await expect(member.locator(".text")).toHaveText("Approved after review");
  await pick(member, "priority", "urgent");
  await click(owner, "Update details");
  await pick(owner, "status", "review");
  await pick(owner, "priority", "high");
  const select = owner.locator(".triage select[name=assigneeID]");
  const teammate = await select.locator("option").filter({ hasText: /Sam/ }).getAttribute("value");
  await select.selectOption(teammate);
  await click(owner, "Save details");
  await expect(owner.locator(".ticket-facts")).toContainText("High");
  await click(member, "Save details");
  await expect(member.locator("#error")).toContainText("ticket changed");
  await expect(member.locator(".ticket-facts")).toContainText("High");
  await expect(member.locator(".triage select[name=priority]")).toHaveValue("urgent");
  await expect(member.locator(".triage select[name=status]")).toHaveValue("in_progress");
  await pick(member, "assigneeID", teammate);
  await click(member, "Save reviewed details");
  await expect(member.locator(".ticket-facts")).toContainText("Urgent");
  await expect(member.locator(".ticket-facts")).toContainText("You");
  const activity = member.locator(".ticket-activity");
  await expect(activity).toContainText("High → Urgent");
  await expect(activity).not.toContainText("Approved");
  await expect(activity).not.toContainText("test.provider");
  await click(owner, "Reload ticket");
  await expect(owner.locator(".ticket-activity")).toContainText("High → Urgent");
  await expect(owner.locator(".ticket-activity")).toContainText("Sam");
  await expect(member.locator(".ticket-facts dd").last()).toHaveText("You");
  for (const p of [owner, member]) {
    if (process.env.TEAM_SCREENSHOTS) await p.screenshot({path:process.env.TEAM_SCREENSHOTS + "/activity-" + p.viewportSize().width + ".png"});
    await click(p, "All tickets");
    const filter = (name, value) => p.locator(".ticket-filters select[name=" + name + "]").selectOption(value);
    await filter("status", "in_progress");
    await filter("priority", "urgent");
    await filter("assigneeID", teammate);
    await expect(p.locator(".choice")).toHaveCount(1);
    await expect(p.locator(".choice")).toContainText("Approved after review");
    await filter("priority", "low");
    await expect(p.locator(".choice")).toHaveCount(0);
    await by(p, "Clear filters").press("Enter");
    await expect(p.locator(".choice")).toHaveCount(2);
    if (process.env.TEAM_SCREENSHOTS) await p.screenshot({path:process.env.TEAM_SCREENSHOTS + "/triage-" + p.viewportSize().width + ".png"});
    expect(await p.evaluate(()=>document.documentElement.scrollWidth<=innerWidth && document.getElementById("view").scrollWidth<=document.getElementById("view").clientWidth)).toBeTruthy();
  }
  await sharedBoard(owner, member, teammate);
  await owner.getByRole("button",{name:/WNG-1/}).click();
  for (let i = 0; i < 8; i++) {
    await click(owner, "Update details");
    await pick(owner, "priority", i % 2 ? "urgent" : "high");
    await click(owner, "Save details");
  }
  await expect(owner.locator(".ticket-activity li")).toHaveCount(10);
  await by(owner, "Show more activity").press("Enter");
  await expect(owner.locator(".ticket-activity li")).toHaveCount(11);
  await expect(owner.locator(".ticket-activity li").last()).toBeFocused();
  await member.getByRole("button",{name:/WNG-1/}).click();
  await click(member, "Update details");
  await pick(member, "priority", "low");
}

async function requestInvitation(owner, guest) {
  const name = "Invitation request team";
  await fill(owner, "Create workspace", {name});
  await click(owner, "Create workspace");
  await by(owner, "Create channel").waitFor();
  await click(owner, "People");
  const workspaceID = (await owner.locator(".workspace-reference").textContent()).split(" · ")[1];
  const request = async () => {
    await click(guest, "Request an invitation");
    await fill(guest, "Create request", {workspaceID});
    await by(guest, "Create request").press("Enter");
    const code = await guest.locator(".request-code").textContent();
    const confirmation = await guest.locator(".confirmation").textContent();
    expect(await guest.evaluate(() => !localStorage.length && !sessionStorage.length && !document.cookie &&
      !location.search && !location.hash && document.documentElement.scrollWidth <= innerWidth)).toBeTruthy();
    await fill(owner, "Review request", {code});
    await by(owner, "Review request").press("Enter");
    if (await owner.locator(".confirmation").textContent() !== confirmation) throw Error("Reference mismatch");
    await expect(owner.locator("body")).not.toContainText("test.provider");
    await expect(owner.locator("input[name=code]")).toHaveCount(0);
    await click(owner,"Confirm invitation");
    await expect(owner.getByRole("checkbox")).toBeFocused();
    await owner.keyboard.press("Space");
    await owner.getByLabel("Access").selectOption("member");
    if (process.env.TEAM_SCREENSHOTS) {
      await guest.screenshot({path:process.env.TEAM_SCREENSHOTS + "/request-390.png", mask:[guest.locator("code")]});
      await owner.screenshot({path:process.env.TEAM_SCREENSHOTS + "/request-1320.png", mask:[owner.locator("code")]});
    }
  };
  await request();
  await click(guest,"Revoke request");
  await expect(guest.locator("#status")).toHaveText("Request revoked.");
  await click(owner,"Confirm invitation");
  await expect(owner.locator("#error")).toContainText("Access denied");
  await expect(by(owner,"Review request")).toBeVisible();
  await request();
  await by(owner,"Confirm invitation").press("Enter");
  await expect(owner.locator("code")).toHaveCount(2);
  const inviteID = await owner.locator("code").last().textContent();
  await click(guest,"Back to workspaces");
  await by(guest,"Review invitation").waitFor();
  await expect(guest.locator("#choices")).not.toContainText(name);
  await fill(guest,"Review invitation",{workspaceID,inviteID});
  await click(guest,"Review invitation");
  await expect(guest.locator(".panel")).toContainText("Your role will be member.");
  await click(guest,"Accept invitation");
  await click(guest,"People");
  await expect(guest.locator("#roster li")).toHaveCount(2);
  await expect(by(guest,"Review request")).toHaveCount(0);
  for (const page of [owner,guest]) {
    await click(page,"Sign out");
    await by(page,"Sign in").waitFor();
  }
  expect(errors).toEqual([]);
}

async function walkthrough(owner, member) {
  await fill(owner,"Create workspace",{name:"Design studio"});
  await click(owner,"Create workspace");
  await fill(owner,"Create channel",{name:"planning"});
  await click(owner,"Create channel");
  await fill(owner,"Send",{body:"Can we publish the timeline?"});
  await owner.locator("#composer textarea").press("Enter");
  await by(owner,"Reply").waitFor();
  await click(owner,"People");
  const recipient = {recipientIssuer:"test.provider",recipientID:"second"};
  await fill(owner,"Create invitation",recipient);
  await usage(owner,"1 of 2",[1,1,0,0]);
  await contributions(owner, "", ["Can we publish the timeline?"]);
  await expect(form(owner,"Create invitation").locator("[name=recipientID]")).toHaveValue("second");
  async function reviewMemberInvite() {
    await fill(owner,"Create invitation",recipient);
    await owner.locator("select[name=role]").selectOption("member");
    await click(owner,"Create invitation");
    await expect(owner.locator("code")).toHaveCount(2);
    const [workspaceID,inviteID] = await owner.locator("code").allTextContents();
    await fill(member,"Review invitation",{workspaceID,inviteID});
    await click(member,"Review invitation");
    await expect(member.locator("h2")).toHaveText("Design studio");
    await expect(member.locator(".panel")).toContainText("Your role will be member.");
    return workspaceID;
  }
  await reviewMemberInvite();
  await click(owner,"Revoke invitation");
  await expect(owner.locator("#status")).toHaveText("Invitation revoked.");
  await click(member,"Accept invitation");
  await expect(member.locator("#error")).toContainText("Access denied");
  await expect(by(member,"Accept invitation")).toHaveCount(0);
  await expect(member.locator("body")).not.toContainText("Design studio");
  await expect(member.locator("body")).not.toContainText("Your role will be");
  await expect(member.locator("input[name=workspaceID]")).toHaveValue("");
  await expect(member.locator("input[name=inviteID]")).toHaveValue("");
  const workspaceID = await reviewMemberInvite();
  await click(member,"Accept invitation");
  await fill(member,"Send",{body:"Draft"});
  await click(member,"Reply");
  await fill(member,"Send reply",{body:"Yes, after review."});
  await click(member,"Send reply");
  await expect(member.locator(".reply p")).toHaveText("Yes, after review.");
  await expect(member.locator("#composer textarea")).toHaveValue("Draft");
  await click(owner,"Revoke invitation");
  await expect(owner.locator("#error")).toContainText("Access denied");
  await expect(owner.locator("code")).toHaveCount(0);
  await expect(by(owner,"Revoke invitation")).toHaveCount(0);
  await click(owner,"# planning");
  await expect(owner.locator(".reply p")).toHaveText("Yes, after review.");
  for (const p of [owner,member]) {
    expect(await p.evaluate(()=>document.documentElement.scrollWidth<=innerWidth)).toBeTruthy();
    expect(await p.locator("nav button").evaluateAll(nodes=>nodes.every(el=>el.clientWidth>=el.scrollWidth))).toBeTruthy();
    if (process.env.TEAM_SCREENSHOTS) await p.screenshot({path:process.env.TEAM_SCREENSHOTS + "/" + p.viewportSize().width + ".png"});
    await expect(by(p,"Tickets")).toBeVisible();
  }
  await displayNames(owner, member);
  await expect(by(member,"View usage")).toHaveCount(0);
  await expect(by(member,"+ New channel")).toHaveCount(0);
  await expect(member.getByLabel("Switch channel")).toBeVisible();
  await click(member,"Workspaces");
  await member.getByRole("button",{name:/Design studio.*member/}).click();
  for (const p of [owner,member]) {
    await click(p.locator(".reply"),"Make ticket");
    await expect(p.locator("textarea")).toHaveValue("Yes, after review.");
  }
  await fill(member,"Create ticket",{body:"Review release timing"});
  await click(member,"Create ticket");
  await expect(member.locator(".text")).toHaveText("Review release timing");
  await click(owner,"Create ticket");
  await expect(owner.locator("#error")).toContainText("already has a ticket");
  await expect(owner.locator("textarea")).toHaveValue("Yes, after review.");
  await click(owner,"Open existing ticket");
  await expect(owner.locator(".text")).toHaveText("Review release timing");
  await click(owner,"Tickets");
  await owner.getByRole("button",{name:/Review release timing/}).click();
  await expect(owner.locator("blockquote")).toHaveText("Yes, after review.");
  await click(owner,"Open conversation");
  await expect(owner.locator(".reply")).toBeFocused();
  await click(owner,"Tickets");
  const ticketID="WNG-1", body="Review <img src=x> before release.";
  await click(owner,"New ticket");
  await fill(owner,"Create ticket",{ticketID,body});
  await click(owner,"Create ticket");
  await expect(owner.locator(".text")).toHaveText(body);
  await click(member,"Tickets");
  await member.getByRole("button",{name:/WNG-1/}).click();
  await expect(member.locator(".text")).toHaveText(body);
  await expect(member.locator("img")).toHaveCount(0);
  await click(owner,"Edit ticket");
  await fill(owner,"Save changes",{body:"Unsent changes"});
  await click(member,"Edit ticket");
  await fill(member,"Save changes",{body:"Approved"});
  await click(member,"Save changes");
  await expect(member.locator(".text")).toHaveText("Approved");
  await click(owner,"Save changes");
  await expect(owner.locator("#error")).toContainText("ticket changed");
  await expect(owner.locator("textarea")).toHaveValue("Unsent changes");
  await expect(owner.locator(".text")).toHaveText("Approved");
  await fill(owner,"Save reviewed changes",{body:"Approved after review"});
  await click(owner,"Save reviewed changes");
  await expect(owner.locator(".text")).toHaveText("Approved after review");
  await triage(owner, member);
  await click(owner,"People");
  await usage(owner,"2 of 2",[1,1,1,4]);
  await fill(owner,"Review removal",recipient);
  await click(owner,"Review removal");
  await removeDuringExport(owner, member);
  await fill(owner,"Review removal",recipient);
  await click(owner,"Review removal");
  await click(owner,"Remove member");
  await expect(owner.locator("#error")).toContainText("Access denied");
  await expect(by(owner,"Remove member")).toHaveCount(0);
  await expect(owner.locator("body")).not.toContainText("test.provider");
  await expect(member.locator("#error")).toContainText("access could not be verified",{timeout:9500});
  await expect(member.locator("body")).not.toContainText("Approved");
  await expect(member.locator(".triage")).toHaveCount(0);
  await expect(member.locator("#choices")).toContainText("No active memberships");
  await expect(member.locator("body")).not.toContainText("Design studio");
  await member.reload();
  await expect(member.locator("#choices")).toContainText("No active memberships");
  await click(owner, "# planning");
  await expect(owner.locator(".reply strong")).toHaveText("Former member");
  await click(owner, "People");
  await expect(owner.locator("#roster")).not.toContainText("Sam");
  await fill(owner,"Create invitation",recipient);
  await click(owner,"Create invitation");
  await expect(owner.locator("code")).toHaveCount(2);
  const viewerInvite = await owner.locator("code").last().textContent();
  await fill(member,"Review invitation",{workspaceID,inviteID:viewerInvite});
  await click(member,"Review invitation");
  await expect(member.locator(".panel")).toContainText("viewer");
  await click(member,"Accept invitation");
  await expect(member.locator(".reply p")).toHaveText("Yes, after review.");
  await click(member, "People");
  await setName(member, "Taylor");
  await contributions(member, "Taylor", ["Yes, after review."]);
  await expect(by(member, "Create invitation")).toHaveCount(0);
  await member.getByLabel("Switch channel").selectOption({label:"# planning"});
  for (const control of ["Reply","Make ticket","Send"]) await expect(by(member,control)).toHaveCount(0);
  await click(member,"Tickets");
  await expect(by(member,"New ticket")).toHaveCount(0);
  await expect(by(member,"Create ticket")).toHaveCount(0);
  await by(member,"Board").press("Enter");
  await expect(member.locator(".ticket-board .choice")).toHaveCount(4);
  await expect(by(member,"New ticket")).toHaveCount(0);
  await expect(by(member,"Create ticket")).toHaveCount(0);
  await member.getByRole("button",{name:/Review release timing/}).click();
  await expect(member.locator("blockquote")).toHaveText("Yes, after review.");
  await expect(by(member,"Edit ticket")).toHaveCount(0);
  await expect(by(member,"Update details")).toHaveCount(0);
  await expect(member.locator(".ticket-activity")).toBeVisible();
  await click(owner, "Tickets");
  await owner.getByRole("button",{name:/WNG-1/}).click();
  await expect(owner.locator(".ticket-facts")).toContainText("Inactive");
  await click(owner, "Update details");
  await owner.locator(".triage select[name=assigneeID]").selectOption("");
  await click(owner, "Save details");
  await expect(owner.locator(".ticket-facts")).toContainText("Unassigned");
  await click(owner, "Update details");
  await expect(owner.locator(".triage select[name=assigneeID] option")).toHaveCount(2);
  await click(owner, "Cancel");
  await click(member,"Workspaces");
  await expect(member.getByRole("button",{name:/Design studio.*viewer/})).toBeVisible();
  await fill(member,"Create workspace",{name:"Private workspace"});
  await click(member,"Create workspace");
  await by(member,"Create channel").waitFor();
  await click(member,"People");
  await usage(member,"1 of 2",[0,0,0,0]);
  await expect(member.locator("input[name=name]")).toHaveValue("");
  await expect(member.locator("#roster")).not.toContainText("Taylor");
  await setName(member, "Private teammate");
  await contributions(member, "Private teammate", []);
  await click(member, "+ New channel");
  await fill(member, "Create channel", {name:"notes"});
  await click(member, "Create channel");
  const posts = Array.from({length:26}, (_, i) => "Private note <" + i + ">");
  for (const body of posts) {
    await fill(member, "Send", {body});
    await member.locator("#composer textarea").press("Enter");
    await expect(member.locator(".message p").last()).toHaveText(body);
  }
  await click(member, "People");
  await interruptDownload(member);
  await contributions(member, "Private teammate", posts);
  await click(owner, "People");
  await expect(owner.locator("#roster")).toContainText("Taylor");
  await expect(owner.locator("#roster")).not.toContainText("Private teammate");
  await click(member,"Tickets");
  await expect(member.locator(".choice")).toHaveCount(0);
  await click(member,"New ticket");
  await expect(form(member,"Create ticket").locator("textarea")).toHaveValue("");
  await fill(member,"Create ticket",{ticketID,body:"Private review"});
  await click(member,"Create ticket");
  await expect(member.locator(".ticket-facts")).toContainText("Backlog");
  await expect(member.locator(".ticket-activity")).not.toContainText("Urgent");
  await expect(member.locator(".text")).toHaveText("Private review");
  await click(owner,"Workspaces");
  await fill(owner,"Create workspace",{name:"Design studio"});
  await click(owner,"Create workspace");
  await by(owner,"Create channel").waitFor();
  await click(owner,"Workspaces");
  await expect(owner.locator("#choices small")).toHaveCount(2);
  expect(new Set(await owner.locator("#choices small").allTextContents()).size).toBe(2);
  for (const p of [owner,member]) {
    expect(await p.evaluate(()=>!localStorage.length && !sessionStorage.length && !document.cookie)).toBeTruthy();
    await click(p,"Sign out");
    await by(p,"Sign in").waitFor();
  }
  expect(errors).toEqual([]);
}
(async () => {
  const browsers = [];
  try {
    browsers.push(await chromium.launch());
    browsers.push(await webkit.launch());
    await walkthrough(await open(browsers[0],"first",1320),await open(browsers[1],"second",390));
    await requestInvitation(await open(browsers[0],"first",1320),await open(browsers[1],"second",390));
    const resume = require("./team-resume.cjs");
    await resume(browsers[0], url, 1320);
    await resume(browsers[1], url, 390);
  } finally {
    await Promise.all(browsers.map(b => b.close()));
  }
})().catch(e=>{console.error(e);process.exitCode=1;});
