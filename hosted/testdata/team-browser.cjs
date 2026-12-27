// Only for the disposable local TLS walkthroughs.
const { expect } = require("@playwright/test");
const url = new URL(process.argv[2]);
if (url.protocol !== "https:" || url.hostname !== "127.0.0.1") throw Error("Expected local TLS fixture");
const button = (p, name) => p.getByRole("button", { name, exact: true });
const errors = [];

async function client(browser, subject, width) {
  const page = await browser.newPage({ ignoreHTTPSErrors:true, viewport:{width,height:780} });
  page.setDefaultTimeout(9000);
  page.on("pageerror", error => errors.push(error.message));
  await page.route("**/*", r => new URL(r.request().url()).origin === url.origin ? r.continue() : r.abort());
  await page.addInitScript(subject => { window.testSubject = subject; }, subject);
  await page.goto(url.href);
  await button(page,"Sign in").press("Enter");
  await button(page,"Create workspace").waitFor();
  return page;
}

// Keep the session evidence inside its original tab.
async function api(page, path, body, expected = 200) {
  const response = await page.evaluate(async ({path,body}) => {
    const request = (name, payload, headers) => fetch("/api/" + name, {
      method:"POST", headers:{"Content-Type":"application/json", ...headers}, body:JSON.stringify(payload),
    });
    const {csrf} = await (await request("session/resume", {}, {"X-Workngn-Resume":"1"})).json();
    const result = await request(path, body, {"X-Workngn-CSRF":csrf});
    return {status:result.status, data:await result.json()};
  }, {path,body});
  expect(response.status, path).toBe(expected);
  return response.data;
}

async function enter(page, workspace) {
  await page.reload();
  await page.locator("#choices button").filter({hasText:workspace}).press("Enter");
  await expect(page.locator("#title")).toHaveText("# general");
}

module.exports = {api, button, client, enter, errors};
