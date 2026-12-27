// Optional two-window browser smoke. From a trusted checkout with
// @playwright/test and its browsers available, run node tools/workspace-windows.cjs.
const { chromium, webkit } = require("@playwright/test");
const assert = require("node:assert/strict");
const { execFileSync, spawn } = require("node:child_process");
const { once } = require("node:events");
const fs = require("node:fs");
const os = require("node:os");
const path = require("node:path");

async function check(engine, width, tmp, binary) {
  const browser = await engine.launch();
  const proc = spawn(binary, ["-desktop", "-listen", "127.0.0.1:0", "-data", path.join(tmp, engine.name())],
    { cwd: tmp, env: { HOME: tmp, PATH: tmp }, timeout: 60000 });
  const stopped = once(proc, "exit");
  try {
    const [line] = await once(proc.stdout, "data");
    const url = line.toString().trim();
    assert.match(url, /^http:\/\/127\.0\.0\.1:\d+\/$/);
    const opts = { viewport: { width, height: 720 } };
    const a = await browser.newPage(opts), b = await browser.newPage(opts);
    const errors = [];
    for (const p of [a, b]) {
      p.setDefaultTimeout(8000);
      p.on("pageerror", err => errors.push(err.message));
      await p.goto(url);
      await p.locator(".welcome input").waitFor();
    }
    await a.locator(".welcome input").fill("Team notes");
    await a.locator(".welcome input").press("Enter");
    const editor = b.locator(".composer textarea");
    await editor.waitFor();
    const send = async text => {
      await a.locator(".composer textarea").fill(text);
      await a.locator(".composer textarea").press("Enter");
      await a.getByText(text, { exact: true }).waitFor();
    };
    for (let i = 1; i <= 9; i++) await send("Reminder " + i);
    await b.getByText("Reminder 9", { exact: true }).waitFor();
    await editor.fill("Keep this unfinished draft");
    await editor.evaluate(el => {
      el.setSelectionRange(5, 9);
      document.querySelector(".history").scrollTop = 40;
    });
    await send("One more message");
    await b.getByText("One more message").waitFor();
    assert.deepEqual(await editor.evaluate(el => [el.value, el.selectionStart, el.selectionEnd,
      el === document.activeElement, document.querySelector(".history").scrollTop]),
    ["Keep this unfinished draft", 5, 9, true, 40]);

    await a.locator('[data-action="ticket"]').last().click();
    await a.locator('dialog [type="submit"]').click();
    await b.locator('.message a[href="#item/WNG-1"]').click();
    await b.locator('[data-action="edit"]').click();
    await b.locator('dialog input[name="title"]').fill("My unsaved title");
    await a.locator('[data-action="edit"]').click();
    await a.locator('dialog input[name="title"]').fill("Saved elsewhere");
    await a.locator('dialog select[name="assigneeID"]').selectOption("me");
    await a.locator('dialog [type="submit"]').click();
    await a.getByText("Saved elsewhere", { exact: true }).waitFor();
    await b.locator('dialog [type="submit"]').click();
    await b.locator(".form-error").filter({ hasText: "another window" }).waitFor();
    assert.equal(await b.locator('dialog input[name="title"]').inputValue(), "My unsaved title");
    await b.keyboard.press("Escape");
    await b.locator(".detail h2").filter({ hasText: "Saved elsewhere" }).waitFor();
    assert.equal(await b.locator(".detail dd").last().textContent(), "You");
    await b.goBack();
    assert.equal(await editor.inputValue(), "Keep this unfinished draft");
    await b.keyboard.press("Control+k");
    const search = b.locator("#message-search");
    await search.fill("Reminder 1");
    await search.evaluate(el => el.setSelectionRange(2, 5));
    await a.goBack();
    await a.locator('.message a[href="#thread/M-1"]').click();
    await send("Reminder 1 in the thread");
    await b.locator(".message-hit").filter({ hasText: "in the thread" }).waitFor();
    assert.deepEqual(await search.evaluate(el => [el.value, el.selectionStart, el.selectionEnd,
      el === document.activeElement]), ["Reminder 1", 2, 5, true]);
    await b.keyboard.press("ArrowDown");
    await b.keyboard.press("Enter");
    await b.locator('.message[aria-current="location"]').filter({ hasText: "in the thread" }).waitFor();
    await b.locator(".conversation > .back").click();
    await b.locator(".message-hit").last().click();
    assert.equal(await editor.inputValue(), "Keep this unfinished draft");
    assert.deepEqual(errors, []);
    console.log(engine.name(), "two windows passed");
  } finally {
    proc.stdin.end();
    await browser.close();
    const [code] = await stopped;
    assert.equal(code, 0);
  }
}

async function main() {
  const tmp = fs.mkdtempSync(path.join(os.tmpdir(), "workngn-windows-"));
  try {
    const binary = path.join(tmp, "server");
    execFileSync("go", ["build", "-o", binary, "."]);
    await check(chromium, 1280, tmp, binary);
    await check(webkit, 390, tmp, binary);
  } finally {
    fs.rmSync(tmp, { recursive: true, force: true });
  }
}
main().catch(err => { console.error(err); process.exitCode = 1; });
