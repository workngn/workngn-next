// Optional two-window browser smoke. From a trusted checkout with
// @playwright/test and its browsers available, run node tools/workspace-windows.cjs.
const { chromium, webkit, expect } = require("@playwright/test");
const assert = require("node:assert/strict");
const { execFileSync, spawn } = require("node:child_process");
const { once } = require("node:events");
const fs = require("node:fs");
const os = require("node:os");
const path = require("node:path");

// Delay each assignment until the user has had a chance to move elsewhere.
async function assignmentFocus(page) {
  await page.evaluate(async () => {
    const { workspaceID } = await (await fetch("/api/workspace")).json();
    async function create(path, values) {
      const response = await fetch("/api/workspace/" + path, {
        method: "POST", body: JSON.stringify(values),
        headers: { "Content-Type": "application/json", "X-Workspace-ID": workspaceID },
      });
      if (!response.ok) throw new Error("Could not prepare " + path);
    }
    for (const name of ["Ada", "Bea"]) {
      await create("agents", { name, role: "Reviewer", provider: "demo", instructions: "" });
    }
    for (let i = 2; i <= 6; i++) {
      await create("items", { projectID: "P-1", title: "Reminder " + i, status: "backlog",
        priority: "normal", assigneeID: i === 2 ? "A-1" : "" });
    }
  });
  await page.reload();
  await page.goto(new URL("#agents", page.url()).href);
  const focused = locator => locator.evaluate(el => el === document.activeElement);
  async function assign(id, duringWrite) {
    const select = page.locator(".agent-assignment select");
    await select.selectOption(id);
    const assign = page.locator(".agent-assignment button");
    await assign.focus();
    const path = "/api/workspace/items/" + id;
    if (duringWrite) {
      await page.route("**" + path, async route => {
        await duringWrite();
        await route.continue();
      }, { times: 1 });
    }
    const response = page.waitForResponse("**" + path);
    await page.keyboard.press("Enter");
    assert.ok((await response).ok());
    await page.locator("#refresh:enabled").waitFor();
  }

  await assign("WNG-3");
  const link = page.locator('.agent-ticket[href="#item/WNG-3"]');
  assert.ok(await focused(link));
  assert.equal(new URL(page.url()).hash, "#agents");
  assert.ok(await link.evaluate(el => {
    const r = el.getBoundingClientRect();
    const style = getComputedStyle(el);
    return el.matches(":focus-visible") && style.outlineStyle !== "none" &&
      parseFloat(style.outlineWidth) > 0 && r.top >= 0 && r.bottom <= innerHeight &&
      r.left >= 0 && r.right <= innerWidth;
  }));

  const create = page.locator(".agent-toolbar").getByRole("button", { name: "New agent", exact: true });
  await assign("WNG-4", () => create.focus());
  assert.ok(await focused(create));
  await assign("WNG-5", () => page.locator('[data-agent="A-2"]').click());
  assert.equal(await page.locator(".agent-title").textContent(), "Bea");
  assert.ok(await focused(page.locator(".agent-title")));
  await assign("WNG-6", () => page.goto(new URL("#channel/C-1", page.url()).href));
  assert.equal(new URL(page.url()).hash, "#channel/C-1");
  assert.ok(await focused(page.locator("#heading")));
}

async function ticketHistory(page, other) {
  await page.goto(new URL("#thread/M-1", page.url()).href);
  const source = page.locator(".message").filter({ hasText: "Reminder 1 in the thread" });
  await source.locator('[data-action="ticket"]').click();
  await page.locator('dialog [type="submit"]').press("Enter");
  const history = page.locator(".ticket-history");
  await history.getByText("Ticket created").waitFor();
  const id = await history.getAttribute("data-ticket");
  await other.evaluate(async id => {
    const { workspaceID } = await (await fetch("/api/workspace")).json();
    async function edit(values) {
      const response = await fetch("/api/workspace/items/" + id, {
        method: "POST", body: JSON.stringify(values),
        headers: { "Content-Type": "application/json", "X-Workspace-ID": workspaceID },
      });
      if (!response.ok) throw Error("Activity fixture edit failed");
    }
    for (const priority of ["high", "low", "normal", "urgent", "low"]) await edit({ priority });
    await edit({ priority: "high", assigneeID: "me", status: "in_progress", description: "Description only" });
  }, id);
  await page.bringToFront();
  await history.getByText("1–5 of 7", { exact: false }).waitFor();
  assert.equal(await history.locator("time").count(), 5);
  const latest = await history.locator("li").first().textContent();
  for (const value of ["Unassigned → You", "Backlog → In progress", "Low → High"]) assert.ok(latest.includes(value));
  assert.ok(!latest.includes("Description only"));
  await history.getByRole("button", { name: "Older" }).press("Enter");
  await history.getByText("Ticket created").waitFor();
  assert.ok(await page.locator("#activity-title").evaluate(el => el === document.activeElement));
  await history.getByRole("button", { name: "Newer" }).press("Space");
  await history.getByText("1–5 of 7", { exact: false }).waitFor();
  assert.ok(await history.evaluate(el => el.scrollWidth <= el.clientWidth));
  await page.reload();
  await history.getByText("1–5 of 7", { exact: false }).waitFor();
  await page.getByRole("link", { name: "Open thread in #general" }).press("Enter");
  await source.and(page.locator(".message[aria-current=location]")).waitFor();
  assert.ok(await source.evaluate(el => el === document.activeElement));
}

// A new personal workspace has no profiles or provider connection.
async function firstAgent(a, b, stale) {
  const snapshot = () => a.evaluate(async () => (await fetch("/api/workspace")).json());
  await a.locator(".composer textarea").fill("Summarize the design review");
  await a.locator(".composer textarea").press("Enter");
  await a.locator('[data-action="ticket"]').click();
  await a.locator('dialog[open] [type="submit"]').click();
  const create = a.locator("[data-first-agent]");
  const dialog = a.locator(".agent-editor[open]");
  await create.press("Enter");
  await dialog.locator("[name=name]").fill("Discard me");
  await a.keyboard.press("Escape");
  await dialog.waitFor({ state: "hidden" });
  assert.equal((await snapshot()).agents.length, 0);
  await create.press("Enter");
  await dialog.locator("[name=name]").fill("Mira");
  await dialog.locator("[name=role]").fill("Editor");
  const provider = dialog.locator("[name=provider]");
  assert.equal(await provider.inputValue(), "");
  await dialog.locator("button.primary").click();
  assert.equal((await snapshot()).agents.length, 0);
  await provider.selectOption("codex");
  await dialog.locator("[name=instructions]").fill("Keep the answer short.");
  assert(await dialog.evaluate(el => el.scrollWidth <= el.clientWidth));
  if (stale) {
    await b.locator('.message a[href="#item/WNG-1"]').click();
    await b.locator('[data-action="edit"]').click();
    await b.locator('dialog[open] select[name="assigneeID"]').selectOption("me");
    await b.locator('dialog[open] [type="submit"]').click();
    await b.locator("#ticket-assignee-name").filter({ hasText: "You" }).waitFor();
  } else {
    await a.route("**/api/workspace/agents", route => route.abort(), { times: 1 });
    await dialog.locator("button.primary").click();
    await dialog.locator('[role="alert"]:visible').waitFor();
    assert.equal(await dialog.locator("[name=name]").inputValue(), "Mira");
  }
  await dialog.locator("button.primary").evaluate(button => { button.click(); button.click(); });
  if (stale) {
    await dialog.getByText(/Agent saved/).waitFor();
    assert(await dialog.locator("button.primary").isHidden());
    await dialog.getByRole("button", { name: "Close" }).click();
    await a.locator("#ticket-assignee-name").filter({ hasText: "You" }).waitFor();
  } else {
    await a.locator("#ticket-assignee-name").filter({ hasText: "Mira" }).waitFor();
    assert(await a.locator("#ticket-assignee-name").evaluate(el => el === document.activeElement));
    await a.locator(".task").waitFor();
  }
  assert.equal(new URL(a.url()).hash, "#item/WNG-1");
  await a.reload();
  await a.locator(".detail").waitFor();
  const saved = await snapshot();
  assert.equal(saved.agents.length, 1);
  assert.equal(saved.agents[0].provider, "codex");
  assert.equal(saved.items[0].assigneeID, stale ? "me" : saved.agents[0].id);
  assert.equal(saved.taskResults.length, 0);
  assert.equal(saved.messages.length, 1);
  assert.equal(await create.count(), 0);
}

async function channelRead(a, b, engine, reopening) {
  const count = page => page.locator('#nav [href="#channel/C-1"] .channel-count');
  const activity = page => page.locator(".channel-read");
  const mark = page => page.locator("[data-mark-channel]");
  const send = async text => {
    await a.locator(".composer textarea").fill(text);
    await a.locator(".composer textarea").press("Enter");
    await a.getByText(text, { exact:true }).waitFor();
  };
  if (reopening) {
    await expect(count(b)).toHaveText("1 new");
    await activity(b).getByText("First new", {exact:true}).press("Enter");
    await expect(b.locator("#message-M-4")).toBeFocused();
    await mark(b).press("Enter");
    await expect(activity(a)).toHaveCount(0);
    await expect(count(b)).toHaveCount(0);
    return;
  }
  await send("First topic");
  await send("Second topic");
  const editor = b.locator(".composer textarea");
  await editor.fill("Unsent note");
  await a.locator('[href="#thread/M-1"]').press("Enter");
  await send("A reply");
  await expect(count(b)).toHaveText("3 new");
  await expect(activity(b)).toContainText("1 reply");
  await expect(editor).toBeFocused();
  await activity(b).getByText("First new", {exact:true}).press("Enter");
  await expect(b.locator("#message-M-1")).toBeFocused();
  await activity(b).getByText("Next new reply").press("Enter");
  await expect(b.locator("#message-M-3")).toBeFocused();
  await expect(b.locator(".conversation > .back")).toContainText("Back to #general");
  await expect(count(b)).toHaveText("3 new");
  assert(await b.locator("#view").evaluate(el => el.scrollWidth <= el.clientWidth));
  if (process.env.WORKNGN_READ_SHOTS) await b.screenshot({path:path.join(process.env.WORKNGN_READ_SHOTS,"reply-"+engine.name()+".png")});
  await b.locator(".conversation > .back").press("Enter");
  await expect(editor).toHaveValue("Unsent note");
  // A new reply arrives after the user commits to the displayed count.
  await b.route("**/api/workspace/channels/C-1/read", async route => {
    assert.equal(route.request().postDataJSON().through,"M-3");
    await send("A later reply");
    await route.continue();
  }, {times:1});
  await mark(b).press("Enter");
  await expect(count(b)).toHaveText("1 new");
  await expect(count(a)).toHaveText("1 new");
  await expect(editor).toHaveValue("Unsent note");
  await expect(b.locator(".history")).toBeFocused();
}

async function progress(a, b, engine, url) {
  const snapshot = () => fetch(url + "api/workspace").then(r => r.json());
  const { workspaceID } = await snapshot();
  async function post(path, values) {
    const res = await fetch(url + "api/workspace/" + path, {
      method: "POST", headers: { "Content-Type": "application/json", "X-Workspace-ID": workspaceID },
      body: JSON.stringify(values),
    });
    assert.equal(res.status, 200);
  }
  async function shot(name) {
    assert(await a.evaluate(() => ["#view", "dialog[open]", ".history"].every(selector => {
      const node = document.querySelector(selector);
      return !node || node.scrollWidth <= node.clientWidth;
    })));
    if (process.env.WORKNGN_PROGRESS_SHOTS) {
      await a.screenshot({path: path.join(process.env.WORKNGN_PROGRESS_SHOTS, name + "-" + engine.name() + ".png")});
    }
  }
  await post("messages", {channelID:"C-1", body:"Schedule"});
  await post("messages", {channelID:"C-1", parentID:"M-1", body:"Source note"});
  await post("items", {projectID:"P-1", messageID:"M-2", title:"Draft schedule", description:"Private detail"});
  await a.reload();
  await a.goto(url + "#thread/M-1");
  const draft = a.locator(".composer textarea");
  await draft.fill("Unsent draft");
  await a.locator("#message-M-2 .linked").press("Enter");
  const open = a.locator("[data-progress]");
  const dialog = a.locator("dialog[open]");
  const confirm = dialog.getByRole("button", {name:"Post reply"});
  await open.press("Enter");
  await expect(dialog.getByText("Cancel")).toBeFocused();
  await a.keyboard.press("Escape");
  await expect(open).toBeFocused();
  await open.press("Enter");
  await post("items/WNG-1", {status:"in_progress", assigneeID:"me"});
  await confirm.press("Enter");
  await expect(dialog.locator(".form-error")).toContainText("changed");
  await a.keyboard.press("Escape");
  await a.locator("#refresh").click();
  await expect(a.locator("#ticket-assignee-name")).toHaveText("You");
  await b.goto(url + "#item/WNG-1");
  await b.reload();
  for (const p of [a,b]) {
    await p.locator("[data-progress]").press("Enter");
    await expect(p.locator("#progress-preview")).toHaveText("WNG-1 · In progress\nAssigned to You");
    await expect(p.locator("dialog[open]")).not.toContainText(/Source note|Private detail|Unsent draft|Draft schedule/);
  }
  await shot("review");
  assert.equal((await snapshot()).messages.length, 2);
  await confirm.press("Enter");
  await expect(a.locator("#message-M-3")).toBeFocused();
  await expect(draft).toHaveValue("Unsent draft");
  await shot("reply");
  await b.locator("dialog[open] [type=submit]").press("Enter");
  await expect(b.locator("dialog[open] .form-error")).toContainText("already posted");
  const saved = await snapshot();
  assert.equal(saved.messages.length, 3);
  assert.equal(saved.messages[2].parentID, "M-1");
  assert.equal(saved.messages[2].body, "WNG-1 · In progress\nAssigned to You");
  await a.reload();
  await a.locator("#message-M-3 .linked").press("Enter");
  await expect(a.locator(".detail-top .number")).toHaveText("WNG-1");
  await expect(open).toHaveCount(0);
  await a.getByText("View last update").press("Enter");
  await expect(a.locator("#message-M-3")).toBeFocused();
}

async function check(engine, width, tmp, binary, scenario = "windows") {
  const browser = await engine.launch({ headless: true });
  const proc = spawn(binary, ["-desktop", "-listen", "127.0.0.1:0", "-data", path.join(tmp, engine.name() + "-" + (scenario === "reopen" ? "read" : scenario))],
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
      await p.locator(scenario === "reopen" ? ".history" : ".welcome input").waitFor();
    }
    if (scenario === "reopen") {
      await channelRead(a, b, engine, true);
      assert.deepEqual(errors, []);
      console.log(engine.name(), "read position after restart passed");
      return;
    }
    await a.locator(".welcome input").fill("Team notes");
    await a.locator(".welcome input").press("Enter");
    const editor = b.locator(".composer textarea");
    await editor.waitFor();
    if (scenario === "progress") {
      await progress(a, b, engine, url);
      assert.deepEqual(errors, []);
      console.log(engine.name(), width, "reviewed progress across two windows and reload passed");
      return;
    }
    if (scenario === "read") {
      await channelRead(a, b, engine, false);
      assert.deepEqual(errors, []);
      console.log(engine.name(), "channel read across windows passed");
      return;
    }
    if (scenario !== "windows") {
      await firstAgent(a, b, scenario === "stale");
      assert.deepEqual(errors, []);
      console.log(engine.name(), scenario, "assignment passed");
      return;
    }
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
    assert.equal(await b.locator(".ticket-history li").count(), 2);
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
    await assignmentFocus(a);
    await ticketHistory(a, b);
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
    const scenarios = process.argv.includes("--progress") ? ["progress"] : ["read", "reopen", "first", "stale", "windows", "progress"];
    for (const scenario of scenarios) {
      await check(chromium, 1280, tmp, binary, scenario);
      await check(webkit, 390, tmp, binary, scenario);
    }
  } finally {
    fs.rmSync(tmp, { recursive: true, force: true });
  }
}
main().catch(err => { console.error(err); process.exitCode = 1; });
