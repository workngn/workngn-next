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
  await owner.locator("select").selectOption("member");
  await click(owner,"Create invitation");
  await expect(owner.locator("code")).toHaveCount(2);
  const [workspaceID,inviteID] = await owner.locator("code").allTextContents();
  await fill(member,"Review invitation",{workspaceID,inviteID});
  await click(member,"Review invitation");
  await expect(member.locator("h2")).toHaveText("Design studio");
  await expect(member.locator(".panel")).toContainText("member");
  await click(member,"Accept invitation");
  await fill(member,"Send",{body:"Draft"});
  await click(member,"Reply");
  await fill(member,"Send reply",{body:"Yes, after review."});
  await click(member,"Send reply");
  await expect(member.locator(".reply p")).toHaveText("Yes, after review.");
  await expect(member.locator("#composer textarea")).toHaveValue("Draft");
  await click(owner,"# planning");
  await expect(owner.locator(".reply p")).toHaveText("Yes, after review.");
  for (const p of [owner,member]) {
    expect(await p.evaluate(()=>document.documentElement.scrollWidth<=innerWidth)).toBeTruthy();
    expect(await p.locator("nav button").evaluateAll(nodes=>nodes.every(el=>el.clientWidth>=el.scrollWidth))).toBeTruthy();
    if (process.env.TEAM_SCREENSHOTS) await p.screenshot({path:process.env.TEAM_SCREENSHOTS + "/" + p.viewportSize().width + ".png"});
    await click(p,"Tickets");
  }
  const ticketID="WNG-1", body="Review <img src=x> before release.";
  await fill(owner,"Create ticket",{ticketID,body});
  await click(owner,"Create ticket");
  await expect(owner.locator(".text")).toHaveText(body);
  await fill(member,"Open ticket",{ticketID});
  await click(member,"Open ticket");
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
  await click(owner,"Cancel");
  await expect(owner.locator(".text")).toHaveText("Approved");
  await click(owner,"People");
  await fill(owner,"Review removal",recipient);
  await click(owner,"Review removal");
  await click(owner,"Remove member");
  await expect(owner.locator("#status")).toHaveText("Member removed.");
  await expect(member.locator("#error")).toContainText("access could not be verified",{timeout:9500});
  await expect(member.locator("body")).not.toContainText("Approved");
  await fill(member,"Open workspace",{workspaceID});
  await click(member,"Open workspace");
  await expect(member.locator("#error")).toContainText("Access denied");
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
  } finally {
    await Promise.all(browsers.map(b => b.close()));
  }
})().catch(e=>{console.error(e);process.exitCode=1;});
