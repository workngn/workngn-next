// Run node tools/workspace-plans.cjs with local Playwright and both engines.
// Disposable loopback workspaces only. No provider or remote Git access.
const { chromium, webkit, expect } = require("@playwright/test");
const assert = require("node:assert/strict");
const { execFileSync, spawn } = require("node:child_process");
const { once } = require("node:events");
const fs = require("node:fs");
const os = require("node:os");
const path = require("node:path");

// Exercise restored plans in two windows. An ordinary ticket with matching
// metadata must never be counted as a ready or waiting subtask.
async function readiness({ context, page, target, post, snapshot }) {
  await post("items/WNG-5", {title:"Proofread " + "X".repeat(180), assigneeID:"A-1"});
  await post("items", {projectID:"P-1", title:"Publish archive", assigneeID:"A-1", priority:"high"});
  const route = hash => target.split("#")[0] + hash;
  const editor = await context.newPage();
  await editor.goto(route("#project/P-1/list"));
  await expect(editor.locator("#ticket-count")).toHaveText("6 of 6 tickets");
  async function dependency(status) {
    await editor.locator("[data-action=edit]").click();
    await editor.locator("dialog[open] [name=status]").selectOption(status);
    await editor.locator("dialog[open] [type=submit]").press("Enter");
    await expect(editor.locator("dialog[open]")).toHaveCount(0);
  }
  async function fits(selector) {
    assert(await page.locator(selector).evaluate(el => el.scrollWidth <= el.clientWidth));
  }
  await page.goto(route("#project/P-1/board"));
  await page.reload();
  const select = page.locator("#ticket-readiness");
  const count = page.locator("#ticket-count");
  const search = page.locator("#ticket-search");
  await expect(count).toHaveText("6 of 6 tickets");
  await fits("#view");
  await select.selectOption("ready");
  await expect(count).toHaveText("2 of 6 tickets");
  const goal = page.getByRole("combobox", { name: "Linked goal" });
  const dependencies = page.getByRole("combobox", { name: "Dependencies" });
  await goal.selectOption("WNG-1");
  await expect(count).toHaveText("1 of 6 tickets");
  await dependencies.selectOption("dependent");
  await page.locator("#ticket-assignee").selectOption("A-1");
  await page.locator("#ticket-priority").selectOption("high");
  await page.locator("#ticket-status").selectOption("backlog");
  await search.fill("publish");
  await expect(count).toHaveText("1 of 6 tickets");
  await page.locator("[data-views=create]").press("Enter");
  const dialog = page.locator("dialog[open]");
  await expect(dialog).toContainText("Board · Goal WNG-1 · Launch · Editor · Backlog · High · Has dependencies · Ready · “publish”");
  await expect(dialog).toContainText("search text");
  await expect(dialog).toContainText("Anyone with access");
  await fits("dialog[open]");
  await expect(dialog.locator("input")).toBeFocused();
  await dialog.locator("input").fill("Ready <drafts>");
  await dialog.locator("input").press("Enter");
  await expect(page.locator("[data-views=open]")).toBeFocused();
  await fits("#view");
  // The preset is shared across windows, but each tab chooses when to apply it.
  const picker = editor.locator("[data-views=open]");
  await expect(picker).toBeVisible({timeout: 10000});
  await expect(editor.locator("#ticket-goal")).toHaveValue("");
  await editor.reload();
  await expect(editor.locator("#ticket-count")).toHaveText("6 of 6 tickets");
  await picker.press("Enter");
  await editor.locator("[data-open-view]").press("Enter");
  await expect(editor.locator("#ticket-search")).toBeFocused();
  await expect(editor.locator("#ticket-goal")).toHaveValue("WNG-1");
  await expect(editor.locator("#ticket-dependency")).toHaveValue("dependent");
  await expect(editor.locator("#ticket-assignee")).toHaveValue("A-1");
  await expect(editor.locator("#ticket-readiness")).toHaveValue("ready");
  await expect(editor.locator(".board .ticket")).toHaveText(/Publish/);
  await editor.goto(route("#item/WNG-2"));
  await search.press("Enter");
  await expect(page.locator('.ticket[href="#item/WNG-3"]')).toBeFocused();
  await page.locator('.toolbar [href="#project/P-1/list"]').press("Enter");
  await expect(select).toHaveValue("ready");
  await select.focus();
  await dependency("in_progress");
  await expect(count).toHaveText("0 of 6 tickets", {timeout: 10000});
  await expect(select).toBeFocused();
  await select.selectOption("waiting");
  await expect(count).toHaveText("1 of 6 tickets");
  await expect(search).toHaveValue("publish");
  await expect(page.locator(".list .task-links")).toContainText("Waiting on WNG-2");
  await page.locator(".waiting a").press("Enter");
  await expect(page.locator(".detail-top .number")).toHaveText("WNG-2");
  await page.goBack();
  await expect(select).toHaveValue("waiting");
  await page.locator("#ticket-reset").press("Enter");
  await expect(search).toBeFocused();
  await expect(goal).toHaveValue("");
  await expect(dependencies).toHaveValue("");
  await expect(count).toHaveText("6 of 6 tickets");
  await goal.selectOption("WNG-1");
  await dependencies.selectOption("blocking");
  await select.selectOption("ready");
  await page.locator("#ticket-assignee").selectOption("me");
  await expect(page.locator(".list .ticket")).toHaveAttribute("href", "#item/WNG-2");
  await page.locator("#ticket-reset").press("Enter");
  await fits("#view");
  await page.locator('.toolbar [href="#project/P-1/board"]').press("Enter");
  await expect(page.locator(".board .waiting")).toHaveCount(1);
  await page.locator('[data-task-for="WNG-3"][href="#item/WNG-1"]').press("Enter");
  await expect(page.locator("#plan-title")).toHaveText("Subtasks · 0 of 2 done");

  await page.goto(route("#agents"));
  const agentTask = page.locator('.agent-ticket[href="#item/WNG-3"] + .task-links');
  await expect(agentTask).toContainText("Waiting on WNG-2");
  await expect(page.locator(".agent-profile .task-links")).toHaveCount(2);
  await fits("#agents-panel");
  await agentTask.locator('[href="#item/WNG-1"]').focus();
  await dependency("done");
  await expect(agentTask).toContainText("Ready", {timeout: 10000});
  await expect(agentTask.locator('[href="#item/WNG-1"]')).toBeFocused();
  assert.equal((await snapshot()).taskResults?.length || 0, 0);
  await editor.close();
  await page.goto(route("#item/WNG-1"));
  await page.getByText("View project goals").press("Enter");
  const goals = page.locator(".goals");
  const publish = goals.locator('[data-subtask="WNG-3"]');
  await expect(goals.locator("section")).toHaveCount(2);
  await expect(publish).toContainText("2 ready tasks");
  await fits("#view");
  await post("agents",{name:"Writer",role:"Draft",provider:"codex"});
  await post("agents",{name:"Designer",role:"Layout",provider:"claude"});
  await post("items/WNG-2",{assigneeID:"A-2"});
  await post("items/WNG-5",{assigneeID:"A-3",status:"review"});
  await expect(goals).toContainText("Designer",{timeout:10000});
  await expect(goals).toContainText("Writer");
  await expect(publish).not.toContainText("2 ready tasks");
  await goals.getByText("Review · Ticket review").press("Enter");
  await expect(page.locator(".detail-top .number")).toHaveText("WNG-5");
  await page.goBack();
  await post("items/WNG-3",{status:"done"});
  await expect(goals).toContainText("2 of 2 done",{timeout:10000});
  await goals.getByText("Review goal for completion").press("Enter");
  await expect(page.locator("#plan-title")).toHaveText("Subtasks · 2 of 2 done");
  await post("items/WNG-1",{status:"done"});
  assert.equal((await snapshot()).taskResults?.length || 0, 0);
}

async function savedViews({ context, page, target, snapshot, engine, assertFits }) {
  const list = target.replace("#item/WNG-1", "#project/P-1/list");
  const before = await snapshot();
  await page.goto(list);
  const picker = page.locator("[data-views=open]");
  const create = page.locator("[data-views=create]");
  const dialog = page.locator("dialog[open]");
  const apply = dialog.locator("[data-open-view]");
  const submit = dialog.locator("[type=submit]");
  const search = page.locator("#ticket-search");
  const shot = async name => {
    await assertFits();
    if (process.env.WORKNGN_VIEW_SHOTS) {
      await page.screenshot({ path: path.join(process.env.WORKNGN_VIEW_SHOTS, name + "-" + engine.name() + ".png") });
    }
  };
  await expect(search).toHaveValue("");
  await picker.press("Enter");
  await expect(apply).toBeFocused();
  await expect(apply).toHaveText("Ready <drafts>");
  await expect(apply).toHaveAccessibleDescription(/Goal WNG-1 · Launch.*Has dependencies · Ready/);
  await shot("picker");
  await apply.press("Enter");
  await expect(search).toBeFocused();
  await expect(search).toHaveValue("publish");
  await expect(page.locator(".tickets")).toHaveAttribute("data-layout", "board");
  for (const [key, value] of Object.entries({ status: "backlog", priority: "high", assignee: "A-1",
    goal: "WNG-1", dependency: "dependent", readiness: "ready" })) {
    await expect(page.locator("#ticket-" + key)).toHaveValue(value);
  }
  await expect(page.locator("#ticket-count")).toHaveText("0 of 6 tickets");
  const showGoal = page.getByRole("button", { name: "Show all subtasks for WNG-1" });
  await search.press("Enter");
  await expect(showGoal).toBeFocused();
  await shot("filters");
  await page.keyboard.press("Enter");
  await expect(search).toBeFocused();
  await expect(search).toHaveValue("");
  await expect(page.locator("#ticket-goal")).toHaveValue("WNG-1");
  await expect(page.locator("#ticket-count")).toHaveText("2 of 6 tickets");
  await expect(page.locator("#ticket-assignee")).toHaveValue("");
  await expect(page.locator("#ticket-dependency")).toHaveValue("");
  await shot("goal");
  await page.locator("#ticket-reset").press("Enter");
  await page.locator('.toolbar a[href$="/list"]').press("Enter");
  await search.fill("Draft");
  await create.click();
  await dialog.locator("input").fill("Drafts to review");
  await shot("save");
  await submit.click();
  await expect(picker).toContainText("(2)");
  await picker.press("Enter");
  await dialog.locator("[data-edit-view=rename]").first().press("Space");
  await dialog.locator("input").fill("Drafts to review");
  await submit.click();
  await expect(dialog.locator(".form-error")).toContainText("unique");
  await expect(dialog.locator("input")).toBeFocused();
  await dialog.locator("input").fill("Waiting on editor");
  await submit.press("Enter");
  await expect(dialog).toHaveCount(0);
  await picker.press("Enter");
  await expect(apply.first()).toHaveText("Waiting on editor");
  const second = await context.newPage();
  await second.goto(list);
  await second.locator("[data-views=open]").click();
  await second.locator("[data-edit-view=rename]").first().click();
  await second.locator("dialog[open] input").fill("Checked elsewhere");
  await second.locator("dialog[open] input").press("Enter");
  await expect(second.locator("dialog[open]")).toHaveCount(0);
  await dialog.locator("[data-edit-view=delete]").first().click();
  await expect(dialog.locator("[data-view-back]")).toBeFocused();
  await shot("delete");
  await submit.click();
  await expect(dialog.locator(".form-error")).toContainText("changed");
  await page.keyboard.press("Escape");
  await expect(picker).toBeFocused();
  await page.locator("#refresh").click();
  await expect(picker).toBeEnabled();
  await picker.press("Enter");
  await expect(apply.first()).toHaveText("Checked elsewhere");
  await dialog.locator("[data-edit-view=delete]").first().click();
  await dialog.locator("[data-view-back]").press("Enter");
  await expect(apply.first()).toBeFocused();
  await dialog.locator("[data-edit-view=delete]").first().click();
  await submit.press("Enter");
  await expect(picker).toContainText("(1)");
  await expect(search).toHaveValue("Draft");
  await expect(second.locator("[data-views=open]")).toContainText("(1)", { timeout: 10000 });
  await expect(second.locator("#ticket-search")).toHaveValue("");
  await page.locator("#ticket-reset").click();
  await page.locator('.toolbar a[href$="/board"]').click();
  await picker.press("Enter");
  await apply.press("Enter");
  await expect(page.locator(".tickets")).toHaveAttribute("data-layout", "list");
  await expect(search).toHaveValue("Draft");
  await expect(page.locator(".list .ticket")).toHaveCount(1);
  await expect(page.locator(".list .ticket")).toContainText("Draft intro");
  await shot("list");
  // A picker held open across deletion must not replace this tab's search,
  // keep a phantom entry, or strand keyboard focus in a closed dialog.
  await search.fill("Keep this search");
  await search.press("Enter");
  await expect(page.locator("#ticket-reset")).toBeFocused();
  await picker.press("Enter");
  await second.locator("[data-views=open]").press("Enter");
  await second.locator("[data-edit-view=delete]").press("Enter");
  await second.locator("dialog[open] [type=submit]").press("Enter");
  await expect(second.locator("[data-views=create]")).toBeFocused();
  await expect(second.locator("[data-views=open]")).toHaveCount(0);
  await apply.press("Enter");
  await expect(page.locator("#error")).toContainText("changed");
  await expect(picker).toHaveCount(0);
  await expect(create).toBeFocused();
  await expect(search).toHaveValue("Keep this search");
  await second.close();
  await search.fill("x".repeat(500));
  await create.press("Enter");
  await expect(dialog.locator("#view-summary")).toContainText("x".repeat(500));
  await assertFits();
  await page.keyboard.press("Escape");
  await expect(create).toBeFocused();
  const after = await snapshot();
  assert.equal(after.ticketViews, undefined);
  for (const key of ["items", "agents", "messages", "taskResults", "plans", "ticketActivity", "readThrough"]) {
    assert.deepEqual(after[key], before[key]);
  }
}

async function dependencies({context, page, target, snapshot}) {
  const second = await context.newPage();
  await second.goto(target);
  const edit = "[data-plan=dependencies]";
  await page.locator(edit).press("Enter");
  const form = page.locator("dialog[open]");
  const first = form.locator("fieldset").first();
  const last = form.locator("fieldset").last();
  const save = form.locator("[type=submit]");
  await expect(save).toBeDisabled();
  await first.locator("summary").press("Enter");
  await first.locator("input").press("Space");
  await expect(form.locator(".form-error")).toContainText("cycle");
  await expect(save).toBeDisabled();
  await page.keyboard.press("Escape");
  assert.deepEqual((await snapshot()).plans[0].tasks[0].dependsOn, []);
  await page.locator(edit).press("Enter");
  await second.locator(edit).press("Enter");
  await last.locator("summary").press("Enter");
  await last.locator("input").press("Space");
  await first.locator("summary").press("Enter");
  await first.locator("input").press("Space");
  await expect(form.locator("[data-changes]")).toContainText("WNG-2 · none → WNG-3");
  assert(await form.evaluate(el => el.scrollWidth <= el.clientWidth));
  await save.press("Enter");
  await expect(page.locator("#plan-title")).toBeFocused();
  await expect(page.locator(".plan-task").first()).toContainText("Waiting on WNG-3");
  const stale = second.locator("dialog[open]");
  await stale.locator("summary").last().click();
  await stale.locator("input").last().uncheck();
  await stale.locator("[type=submit]").click();
  await expect(stale.locator(".form-error")).toContainText("changed");
  await expect(stale.locator("input").last()).not.toBeChecked();
  await second.close();
  const state = await snapshot();
  assert.deepEqual(state.plans[0].tasks.map(t => t.dependsOn), [["WNG-3"],[]]);
  assert.equal(state.items.length, 3);
  assert.equal(state.taskResults?.length || 0, 0);
  await page.locator(edit).click();
  await first.locator("summary").click();
  await first.locator("input").uncheck();
  await last.locator("summary").click();
  await last.locator("input").check();
  await save.click();
  await expect(page.locator(".plan-task").last()).toContainText("Waiting on WNG-2");
}

async function existingTickets({page, target, post, snapshot, assertFits}) {
  for (const id of ["WNG-1","WNG-2","WNG-3"]) await post("items/" + id,{status:"done"});
  const offset = (await snapshot()).items.length;
  await post("messages",{channelID:"C-1",body:"Check release"});
  await post("items",{projectID:"P-1",title:"Research",messageID:"M-2",status:"done",assigneeID:"A-1"});
  await post("projects",{name:"Separate"});
  await post("items",{projectID:"P-2",title:"Other project"});
  await post("items",{projectID:"P-1",title:"Check <release>",priority:"urgent"});
  await post("items",{projectID:"P-1",title:"Gather work"});
  const parent = "WNG-" + (offset + 4);
  const first = "WNG-" + (offset + 1);
  const second = "WNG-" + (offset + 3);
  await page.goto(target.replace("WNG-1",parent));
  const start = page.locator("[data-plan=existing]");
  const form = page.locator("dialog[open]");
  const search = form.locator("[type=search]");
  const submit = form.locator("[type=submit]");
  await start.press("Enter");
  await expect(search).toBeFocused();
  await expect(form.locator("[data-candidates]")).not.toContainText("Other project");
  await expect(form.locator("[data-candidates]")).not.toContainText("Launch");
  await expect(form.locator("[data-candidates]")).not.toContainText("Draft intro");
  await expect(submit).toBeDisabled();
  await search.fill("research");
  await form.locator('[value="'+first+'"]').press("Space");
  await search.fill(second);
  await form.locator('[value="'+second+'"]').press("Space");
  await expect(form.locator("[data-count]")).toContainText("1 shown · 2 of 20");
  await assertFits();
  await submit.press("Enter");
  await expect(form.locator("[data-selection] li")).toHaveCount(2);
  await expect(form.locator("[data-selection]")).toContainText("Check <release>");
  await assertFits();
  await form.locator("[data-back]").press("Enter");
  await expect(search).toHaveValue(second);
  await expect(form.locator('[value="'+second+'"]')).toBeChecked();
  await submit.click();
  await post("items/" + second,{assigneeID:"me"});
  await submit.click();
  await expect(form.locator(".form-error")).toContainText("changed");
  await expect(form.locator("[data-selection] li")).toHaveCount(2);
  await page.keyboard.press("Escape");
  await page.reload();
  const before = await snapshot();
  assert.equal(before.plans.length,2);
  await start.click();
  for (const id of [first,second]) await form.locator('[value="'+id+'"]').check();
  await submit.click();
  await expect(form.locator("[data-selection]")).toContainText("You");
  await submit.press("Enter");
  await expect(page.locator("#plan-title")).toBeFocused();
  await expect(page.locator("#plan-title")).toHaveText("Subtasks · 1 of 2 done");
  const after = await snapshot();
  assert.deepEqual(after.items,before.items);
  assert.deepEqual(after.messages,before.messages);
  assert.deepEqual(after.ticketActivity,before.ticketActivity);
  assert.deepEqual(after.plans.slice(0,2),before.plans);
  assert.equal(after.taskResults?.length || 0,0);
  assert.equal(after.plans.at(-1).existing,true);
  await page.locator('.plan-task [href="#item/' + first + '"]').click();
  await expect(page.locator(".plan h3 a")).toHaveAttribute("href","#item/" + parent);
  await expect(page.locator('.detail [href="#thread/M-2"]').first()).toBeVisible();
}

async function journey(engine, width, tmp, binary, coding) {
  const browser = await engine.launch({ headless: true });
  const home = path.join(tmp, engine.name() + (coding ? "-git" : "-personal"));
  fs.mkdirSync(home, { mode: 0o700 });
  const env = { HOME: home, TMPDIR: home, PATH: "/usr/bin:/bin", GIT_CONFIG_NOSYSTEM: "1", GIT_CONFIG_GLOBAL: "/dev/null" };
  const repo = path.join(home, "checkout");
  const git = (...args) => execFileSync("/usr/bin/git", args, { cwd: repo, env, encoding: "utf8" });
  const data = path.join(home, "data");
  const errors = [];
  async function run(restart) {
    const flags = coding ? ["-repo", repo] : ["-data", data];
    const child = spawn(binary, ["-desktop", "-listen", "127.0.0.1:0", ...flags], { cwd: home, env, timeout: 60000 });
    const stopped = once(child, "exit");
    const context = await browser.newContext({ viewport: { width, height: 760 } });
    context.on("weberror", event => errors.push(event.error().message));
    try {
      const [line] = await Promise.race([once(child.stdout, "data"), stopped]);
      const url = line.toString().trim();
      assert.match(url, /^http:\/\/127\.0\.0\.1:\d+\/$/);
      const snapshot = () => fetch(url + "api/workspace").then(r => r.json());
      const { workspaceID } = await snapshot();
      const post = async (route, payload) => {
        const r = await fetch(url + "api/workspace/" + route, {
          method: "POST", headers: { "Content-Type": "application/json", "X-Workspace-ID": workspaceID },
          body: JSON.stringify(payload),
        });
        assert.equal(r.status, 200, route);
      };
      const page = await context.newPage();
      const target = url + (coding ? "workspace/" : "") + "#item/WNG-1";
      const rows = page.locator(".plan-editor fieldset");
      const dialog = page.locator("dialog[open]");
      const submit = dialog.locator("[type=submit]");
      const title = page.locator("#plan-title");
      const assertFits = async () => assert(await page.evaluate(() =>
        ["#view","dialog[open]"].every(q => {
          const node = document.querySelector(q);
          return !node || node.scrollWidth <= node.clientWidth;
        })));
      if (restart === "existing") {
        await existingTickets({page, target, post, snapshot, assertFits});
        return;
      }
      if (restart === "linked") {
        await page.goto(target.replace("#item/WNG-1","#project/P-1/goals"));
        await expect(page.locator(".goals section")).toHaveCount(3);
        await expect(page.locator(".goals section").first()).toContainText("2 of 2 done");
        await expect(page.locator(".goals section").last()).toContainText("1 of 2 done");
        await page.locator(".goals section").last().locator("h2 a").click();
        await expect(page.locator("[data-plan=dependencies]")).toBeVisible();
        await assertFits();
        return;
      }
      if (restart === "completed") {
        await savedViews({ context, page, target, snapshot, engine, assertFits });
        await page.goto(target.replace("#item/WNG-1","#project/P-1/goals"));
        const goals = page.locator(".goals");
        await expect(goals).toContainText("2 of 2 done");
        await expect(goals).toContainText("Designer");
        await post("items/WNG-2",{status:"in_progress"});
        await expect(goals).toContainText("Goal marked done",{timeout:10000});
        await expect(goals).toContainText("Recheck dependencies");
        await post("items/WNG-3",{status:"backlog"});
        const blocker = goals.locator('[data-subtask="WNG-3"] b a');
        await expect(blocker).toHaveText("WNG-2",{timeout:10000});
        await assertFits();
        await blocker.press("Enter");
        await expect(page.locator(".detail-top .number")).toHaveText("WNG-2");
        assert.equal((await snapshot()).taskResults?.length || 0, 0);
        return;
      }
      if (restart) {
        await page.goto(target);
        await expect(title).toHaveText("Subtasks · 1 of 2 done");
        await expect(page.locator(".plan-task").last()).toContainText("Ready");
        await expect(page.locator(".plan")).toContainText("Who reviews?");
        assert.equal((await snapshot()).plans.length, 2);
        if (!coding) await readiness({ context, page, target, post, snapshot });
        else {
          await page.goto(target.replace("#item/WNG-1", "#project/P-1/list"));
          await expect(page.locator("#ticket-search")).toBeVisible();
          await expect(page.locator("[data-views], #ticket-goal, #ticket-dependency")).toHaveCount(0);
        }
        return;
      }
      await post("projects", {name: coding ? "Release" : "Magazine"});
      if (!coding) {
        // A layout can be saved before the project has tickets to filter.
        const empty = await context.newPage();
        await empty.goto(target.replace("#item/WNG-1", "#project/P-1/board"));
        await empty.locator("[data-views=create]").press("Enter");
        await empty.locator("dialog[open] input").fill("All tickets");
        await empty.locator("dialog[open] input").press("Enter");
        const picker = empty.locator("[data-views=open]");
        await expect(picker).toBeFocused();
        await empty.locator('.toolbar a[href$="/list"]').press("Enter");
        await picker.press("Enter");
        await empty.locator("[data-open-view]").press("Enter");
        await expect(empty.locator(".tickets")).toHaveAttribute("data-layout", "board");
        await expect(picker).toBeFocused();
        await picker.press("Enter");
        await empty.locator("[data-edit-view=delete]").press("Enter");
        await empty.locator("dialog[open] [type=submit]").press("Enter");
        await expect(picker).toHaveCount(0);
        await empty.close();
      }
      await post("agents", {name: "Editor", role: "Review", provider: "codex"});
      await post("messages", {channelID:"C-1",body:"Write <intro>\nWho reviews?\nPublish"});
      await post("items", {projectID:"P-1",messageID:"M-1",title:"Launch"});
      await page.goto(target);
      const blank = page.locator("[data-plan=blank]");
      await blank.press("Enter");
      await rows.first().locator("input").fill("Temporary");
      await page.keyboard.press("Escape");
      await expect(dialog).toHaveCount(0);
      assert.equal((await snapshot()).items.length, 1);

      for (const [path, body] of [["items/WNG-1",{priority:"high"}],["agents/A-1",{role:"Check wording"}]]) {
        await blank.click();
        await rows.first().locator("input").fill("Draft preserved");
        await rows.first().locator("select").selectOption("A-1");
        await post(path, body);
        await submit.click();
        await expect(dialog.locator(".form-error")).toContainText("changed");
        await expect(rows.first().locator("input")).toHaveValue("Draft preserved");
        await dialog.locator("[data-action=cancel]").click();
        await page.reload();
      }
      await page.locator("[data-check=select]").click();
      await dialog.locator("[name=message]").check();
      await submit.click();
      await page.getByRole("button", {name:"Approve and create"}).click();
      await page.locator("[data-check=accept]").click();
      const other = await context.newPage();
      await other.goto(target);
      await other.locator("[data-plan=blank]").click();
      await other.locator(".plan-editor [name=title]").fill("Concurrent");
      await page.locator("[data-plan=checklist]").click();
      await expect(rows).toHaveCount(2);
      await expect(rows.first().locator("[name=title]")).toHaveValue("Write <intro>");
      await expect(dialog).toContainText("Who reviews?");
      await rows.first().locator("[name=title]").fill("Draft intro");
      await rows.first().locator("select").selectOption("me");
      await rows.last().locator("select").selectOption("A-1");
      for (const row of [rows.first(),rows.last()]) {
        await row.locator("summary").click();
        await row.locator("[type=checkbox]").check();
      }
      await assertFits();
      await submit.click();
      await expect(dialog.locator(".form-error")).toContainText("cycle");
      await rows.first().locator("[type=checkbox]").uncheck();
      await expect(dialog.locator(".form-error")).toBeHidden();
      await submit.press("Enter");
      await expect(title).toBeFocused();
      await expect(title).toHaveText("Subtasks · 0 of 2 done");
      await expect(page.locator(".plan-task").last()).toContainText("Editor · Agent · Backlog · Waiting on WNG-2");
      await assertFits();
      await other.locator(".plan-editor [type=submit]").click();
      await expect(other.locator(".form-error")).toContainText("already belongs");
      await other.close();
      await dependencies({context,page,target,snapshot});
      const saved = await snapshot();
      assert.deepEqual(saved.items.map(t => [t.assigneeID,t.messageID]), [["","M-1"],["me","M-1"],["A-1","M-1"]]);
      assert.equal(saved.taskResults?.length || 0, 0);
      assert.equal(saved.messages.length, 1);
      await page.locator(".plan-task strong a").last().click();
      await expect(page.locator(".plan h3 a")).toHaveAttribute("href","#item/WNG-1");
      await page.locator('.detail [href="#thread/M-1"]').first().click();
      await expect(page.locator("#message-M-1 .linked")).toHaveAttribute("href","#item/WNG-1");
      await page.locator("#message-M-1 .linked").click();
      await post("items/WNG-2",{status:"done"});
      await expect(title).toHaveText("Subtasks · 1 of 2 done", {timeout:10000});
      await post("items",{projectID:"P-1",title:"Independent"});
      await page.goto(target.replace("WNG-1","WNG-4"));
      await page.reload();
      await blank.click();
      await rows.first().locator("input").fill("Manual");
      await dialog.locator("[data-add]").click();
      await dialog.locator("[data-remove='1']").click();
      await submit.click();
      await expect(title).toHaveText("Subtasks · 0 of 1 done");
    } finally {
      child.stdin.end();
      await context.close();
      assert.equal((await stopped)[0], 0);
    }
  }
  try {
    if (coding) {
      fs.mkdirSync(repo);
      git("init","-q","-b","main","--template=");
      git("-c","user.name=Fixture","-c","user.email=fixture@example.invalid","commit","-qm","Start","--allow-empty");
    }
    await run(false);
    if (!coding) {
      const input = fs.readFileSync(path.join(data,"personal.json"));
      const report = JSON.parse(execFileSync(binary, ["-check-personal-backup"], {input,env,cwd:home}));
      assert.equal(report.tickets, 5);
    }
    await run(true);
    if (!coding) await run("completed");
    await run("existing");
    await run("linked");
    if (coding) assert.equal(git("status","--porcelain"), "");
    assert.deepEqual(errors, []);
    console.log(engine.name(), coding ? "checkout" : "personal", "plan and restart passed");
  } finally { await browser.close(); }
}

(async () => {
  const tmp = fs.realpathSync(fs.mkdtempSync(path.join(os.tmpdir(),"workngn-plans-")));
  try {
    const binary = path.join(tmp, "server");
    execFileSync("go", ["build","-o",binary,"."]);
    for (const coding of [false,true]) {
      await journey(chromium,1280,tmp,binary,coding);
      await journey(webkit,390,tmp,binary,coding);
    }
  } finally { fs.rmSync(tmp, {recursive:true,force:true}); }
})().catch(err => { console.error(err); process.exitCode = 1; });
