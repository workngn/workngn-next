// Only the two disposable HTTPS hosts created by TestOIDCBrowser.
const {chromium, webkit, expect} = require("@playwright/test");
const assert = require("node:assert/strict");
const {createInterface} = require("node:readline");
const [app, provider] = process.argv.slice(2);
const replies = createInterface({input:process.stdin});
const lines = replies[Symbol.asyncIterator]();
const browsers = [];
const button = (page,name) => page.getByRole("button",{name,exact:true});
let phase = "launch";

async function open(type,width) {
  const browser = await type.launch({headless:true});
  browsers.push(browser);
  const page = await browser.newPage({ignoreHTTPSErrors:true,viewport:{width,height:780}});
  page.setDefaultTimeout(7500);
  await page.route("**/*",r => [app,provider].includes(new URL(r.request().url()).origin) ? r.continue() : r.abort());
  await page.goto(app+"/team/");
  return page;
}
async function login(page,name) {
  phase = "starting "+name;
  await button(page,"Sign in").press("Enter");
  phase = "provider "+name;
  await button(page,name+" test user").press("Enter");
  phase = "callback "+name;
  await button(page,"Create workspace").waitFor();
  assert.equal(page.url(),app+"/team/");
  assert(await page.evaluate(()=>!location.search&&!location.hash&&!document.cookie&&!sessionStorage.length&&!localStorage.length));
  const cookies=await page.context().cookies(app);
  assert(cookies.length===2 && cookies.every(c=>c.httpOnly&&c.secure&&c.sameSite==="Strict"));
  assert.equal((await page.context().cookies(provider)).length,0);
}
async function exercise() {
  assert(/^https:\/\/(?:team-oidc\.)?localhost:\d+$/.test(app)&&/^https:\/\/127\.0\.0\.1:\d+$/.test(provider));
  const first=await open(chromium,1280);
  const second=await open(webkit,390);
  await login(first,"First");
  await login(second,"Second");
  phase="private workspace";
  await first.locator('input[name="name"]').fill("Friday schedule");
  await button(first,"Create workspace").press("Enter");
  await button(first,"People").waitFor();
  await second.reload();
  await button(second,"Create workspace").waitFor();
  await expect(second.locator("#choices button")).toHaveCount(0);
  await button(second,"Sign out").click();
  await login(second,"Second");
  await expect(second.locator("body")).not.toContainText("Friday schedule");
  for(const reason of ["expire","revoke"]){
    phase=reason;
    console.log(reason);
    assert.equal((await lines.next()).value,"done");
    await first.reload();
    await button(first,"Sign in").waitFor();
    await expect(first.locator("body")).not.toContainText("Friday schedule");
    await login(first,"First");
    await first.locator("#choices button").filter({hasText:"Friday schedule"}).press("Enter");
    await button(first,"People").waitFor();
  }
  phase="switch account after sign-out";
  await button(first,"Sign out").click();
  await login(first,"Second");
  await expect(first.locator("#choices button")).toHaveCount(0);
  await expect(first.locator("body")).not.toContainText("Friday schedule");
  console.log("complete");
}
exercise().catch(()=>{console.log("failed "+phase);process.exitCode=1}).finally(async()=>{
  replies.close();
  await Promise.all(browsers.map(b=>b.close()));
});
