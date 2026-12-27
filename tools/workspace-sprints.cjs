// Headless sprint planning in disposable personal workspaces.
const { chromium, webkit, expect } = require("@playwright/test");
const assert = require("node:assert/strict");
const { execFileSync, spawn } = require("node:child_process");
const { once } = require("node:events");
const fs = require("node:fs");
const os = require("node:os");
const path = require("node:path");

async function journey(engine, width, tmp, binary) {
  const browser = await engine.launch({ headless: true });
  const home = path.join(tmp, engine.name());
  fs.mkdirSync(home, { mode: 0o700 });
  const errors = [];
  async function run(reopen) {
    const child = spawn(binary, ["-desktop", "-listen", "127.0.0.1:0", "-data", path.join(home, "data")],
      { cwd: home, env: { HOME: home, PATH: "/usr/bin:/bin" }, timeout: 50000 });
    const stopped = once(child, "exit");
    const context = await browser.newContext({ viewport: { width, height: 760 } });
    context.setDefaultTimeout(6500);
    context.on("weberror", e => errors.push(e.error().message));
    try {
      const [line] = await Promise.race([once(child.stdout, "data"), stopped]);
      const url = line.toString().trim();
      assert.match(url, /^http:\/\/127\.0\.0\.1:\d+\/$/);
      const snapshot = () => fetch(url + "api/workspace").then(r => r.json());
      const { workspaceID } = await snapshot();
      async function post(route, values) {
        const result = await fetch(url + "api/workspace/" + route, {method:"POST",
          headers: { "Content-Type":"application/json", "X-Workspace-ID":workspaceID }, body: JSON.stringify(values)});
        assert.equal(result.status, 200);
      }
      const a = await context.newPage();
      const dialog = a.locator("dialog[open]");
      const submit = dialog.locator("[type=submit]");
      const action = kind => a.locator('[data-sprint="' + kind + '"]').press("Enter");
      const summary = a.locator(".sprint summary");
      const totals = a.locator(".sprint-estimates");
      const list = url + "#project/P-1/list";
      async function shot(name) {
        assert(await a.evaluate(() => ["#view", "dialog[open]", ".sprint-pick"].every(q => {
          const e = document.querySelector(q);
          return !e || e.scrollWidth <= e.clientWidth;
        })), name);
        if (process.env.WORKNGN_SPRINT_SHOTS) {
          await a.screenshot({ path: path.join(process.env.WORKNGN_SPRINT_SHOTS, name + "-" + engine.name() + ".png") });
        }
      }
      if (reopen) {
        await a.goto(list);
        await expect(summary).toContainText("0 of 1 done");
        await expect(a.locator(".sprint")).toContainText("Second week");
        await action("history");
        await expect(dialog).toContainText("1 of 2 done at completion");
        await expect(dialog).toContainText("Moved to Second week");
        await expect(dialog.locator(".scope-log")).toContainText("AddedWNG-3");
        await expect(dialog.locator(".scope-log")).toContainText("RemovedWNG-2");
        await expect(totals).toHaveText("0 story points · 0 unestimated");
        await expect(dialog).toContainText("8 story points · 0 unestimated");
        await expect(dialog.locator(".sprint-rows")).toContainText("5 points");
        await shot("history");
        await a.keyboard.press("Escape");
        await action("start");
        await submit.press("Enter");
        await expect(dialog).toHaveCount(0);
        await post("items/WNG-2", {status:"done"});
        await a.reload();
        await action("scope");
        await expect(dialog).toContainText("All open tickets are in this sprint.");
        await dialog.locator('[value="WNG-3"]').press("Space");
        await expect(submit).toBeDisabled();
        await expect(dialog).toContainText("Keep at least one ticket");
        await a.keyboard.press("Escape");
        await post("items/WNG-3", {status:"done"});
        await a.reload();
        await action("scope");
        await expect(dialog).toContainText("No open tickets in this project.");
        await expect(dialog.getByText("Cancel")).toBeFocused();
        await expect(submit).toBeDisabled();
        await shot("empty");
        await a.keyboard.press("Escape");
        await action("history");
        await expect(dialog).toContainText("1 of 2 done at completion");
        await a.keyboard.press("Escape");
        await post("items/WNG-3", {status:"backlog"});
        await post("items/WNG-2", {status:"backlog"});
        for (let i = 0; i < 20; i++) await post("items", {projectID:"P-1",title:"Layout " + i + " " + "a".repeat(70)});
        await a.reload();
        await action("scope");
        await expect(dialog.locator("[name=scope]")).toHaveCount(22);
        await shot("crowded");
        await dialog.getByRole("searchbox").fill("layout 19");
        await a.keyboard.press("Enter");
        await expect(dialog.locator('[value="WNG-24"]')).toBeFocused();
        await a.keyboard.press("Space");
        await submit.press("Enter");
        await expect(dialog.locator(".scope-preview")).toContainText("WNG-24");
        await expect(dialog.locator(".scope-preview")).toContainText("Proposed · 0 story points · 1 unestimated");
        await post("items/WNG-24", {storyPoints:"13",expectedStoryPoints:""});
        await submit.press("Enter");
        await expect(dialog.locator(".form-error")).toContainText("changed");
        assert.deepEqual((await snapshot()).sprints[1].tickets, ["WNG-3"]);
        await a.keyboard.press("Escape");
        await a.reload();
        await action("complete");
        await dialog.locator("[value=release]").press("Space");
        await submit.press("Enter");
        await expect(a.locator("[data-sprint=create]")).toBeFocused();
        await expect(a.locator(".list .ticket")).toHaveCount(23);
        const after = await snapshot();
        assert.deepEqual(after.sprints.map(s => s.state), ["completed", "completed"]);
        assert.deepEqual(after.items.slice(0,4).map(t => t.status), ["done","backlog","backlog","backlog"]);
        assert.equal(after.taskResults.length, 0);
        return;
      }
      await post("projects", {name:"Magazine"});
      await post("projects", {name:"Other"});
      for (const title of ["Draft introduction","Review copy","Select photos"]) await post("items", {projectID:"P-1",title});
      await post("items", {projectID:"P-2", title:"Separate work"});
      await post("items/WNG-3", {storyPoints:"5",expectedStoryPoints:""});
      const b = await context.newPage();
      for (const page of [a,b]) {
        await page.goto(url + "#item/WNG-1");
        await page.locator("[data-action=edit]").press("Enter");
      }
      const field = dialog.locator("[name=storyPoints]");
      await field.fill("1.2");
      assert.equal(await field.evaluate(el => el.checkValidity()), false);
      await field.fill("3");
      await shot("ticket");
      await submit.press("Enter");
      await expect(a.locator(".ticket-history")).toContainText("Unestimated → 3 points");
      await b.locator("dialog[open] [name=storyPoints]").fill("7");
      await b.locator("dialog[open] [type=submit]").press("Enter");
      await expect(b.locator("dialog[open] .form-error")).toContainText("changed");
      await expect(b.locator("dialog[open] [name=storyPoints]")).toHaveValue("7");
      await b.keyboard.press("Escape");
      await a.goto(list);
      await action("create");
      await expect(dialog.locator("[name=name]")).toBeFocused();
      await expect(dialog).not.toContainText("Separate work");
      await dialog.locator("[name=name]").fill("Launch week");
      await dialog.locator("[name=goal]").fill("Prepare the first issue");
      await dialog.locator("[name=target]").fill("2028-03-15");
      const toggle = id => dialog.locator('[value="WNG-' + id + '"]').press("Space");
      await toggle(1);
      await toggle(3);
      await expect(dialog.locator("#sprint-count")).toContainText("8 story points · 0 unestimated");
      await shot("plan");
      await submit.press("Enter");
      await expect(summary).toContainText("0 of 2 done");
      await b.goto(list);
      await b.locator("[data-sprint=edit]").press("Enter");
      await b.locator("dialog[open] [name=name]").fill("Keep this draft");
      await action("edit");
      await toggle(3);
      await toggle(2);
      await expect(dialog.locator("#sprint-count")).toContainText("3 story points · 1 unestimated");
      await submit.press("Enter");
      await expect(dialog).toHaveCount(0);
      await b.locator("dialog[open] [type=submit]").press("Enter");
      await expect(b.locator("dialog[open] .form-error")).toContainText("changed");
      await expect(b.locator("dialog[open] [name=name]")).toHaveValue("Keep this draft");
      await b.keyboard.press("Escape");
      await action("start");
      await expect(dialog.getByText("Cancel")).toBeFocused();
      await submit.press("Enter");
      await expect(a.locator(".sprint-heading")).toContainText("Active");
      await a.locator('.toolbar [href$="/board"]').press("Enter");
      await summary.press("Enter");
      await expect(a.locator(".sprint .sprint-rows")).toContainText("Review copy");
      await expect(a.locator(".sprint .sprint-rows")).not.toContainText("Select photos");
      await action("complete");
      await submit.press("Enter");
      await expect(dialog).toBeVisible();
      await b.goto(url + "#item/WNG-1");
      await b.locator("[data-action=edit]").click();
      await b.locator("dialog[open] [name=status]").selectOption("done");
      await b.locator("dialog[open] [type=submit]").press("Enter");
      await expect(b.locator("dialog[open]")).toHaveCount(0);
      await dialog.locator("[value=release]").press("Space");
      await submit.press("Enter");
      await expect(dialog.locator(".form-error")).toContainText("changed");
      await a.keyboard.press("Escape");
      await expect(summary).toContainText("1 of 2 done", {timeout:10000});
      await expect(a.locator(".scope-count")).toHaveText("1 remaining · 1 unplanned");
      await b.goto(list);
      await b.reload();
      await b.locator("[data-sprint=scope]").press("Enter");
      const other = b.locator("dialog[open]");
      await other.locator('[value="WNG-3"]').press("Space");
      await other.locator("[type=submit]").press("Enter");
      await action("scope");
      const search = dialog.getByRole("searchbox");
      await expect(search).toBeFocused();
      await expect(dialog.locator("[name=scope]")).toHaveCount(2);
      await expect(submit).toBeDisabled();
      await expect(totals).toHaveText("3 story points · 1 unestimated");
      await expect(dialog.locator("[data-estimate]")).toContainText("3 story points · 1 unestimated");
      await shot("backlog");
      await search.fill("missing");
      await expect(dialog.locator("[data-empty]")).toBeVisible();
      await search.fill("photos");
      await search.press("Enter");
      await expect(dialog.locator('[value="WNG-3"]')).toBeFocused();
      await a.keyboard.press("Space");
      await search.fill("copy");
      await toggle(2);
      await expect(dialog.locator("[data-estimate]")).toContainText("8 story points · 0 unestimated");
      await expect(dialog.locator("[data-total]")).toContainText("1 to add · 1 to remove");
      await submit.press("Enter");
      await expect(dialog.locator("[data-back]")).toBeFocused();
      await expect(dialog.locator(".scope-preview")).toContainText("Select photos");
      await expect(dialog.locator(".scope-preview")).toContainText("Review copy");
      await expect(dialog.locator(".scope-preview")).toContainText("Proposed · 8 story points · 0 unestimated");
      await shot("review");
      await a.keyboard.press("Enter");
      await expect(search).toBeFocused();
      await expect(dialog.locator('[value="WNG-3"]')).toBeChecked();
      await submit.press("Enter");
      await submit.press("Enter");
      await expect(a.locator("[data-sprint=scope]")).toBeFocused();
      await other.locator("[type=submit]").press("Enter");
      await expect(other.locator(".form-error")).toContainText("changed");
      await other.locator("[data-back]").press("Enter");
      await expect(other.locator('[value="WNG-3"]')).toBeChecked();
      await b.keyboard.press("Escape");
      if (!await a.locator(".scope-log").isVisible()) await summary.press("Enter");
      await expect(a.locator(".scope-log")).toContainText("Select photos");
      await expect(a.locator(".scope-log")).toContainText("Review copy");
      await expect(totals).toHaveText("8 story points · 0 unestimated");
      await shot("board");
      await action("edit");
      await expect(dialog.locator("[name=tickets]")).toHaveCount(0);
      await dialog.locator("[name=goal]").fill("Publish the first issue");
      await submit.press("Enter");
      await expect(a.locator(".sprint")).toContainText("Publish the first issue");
      await expect(summary).toContainText("1 scope change");
      await action("complete");
      await dialog.locator("[value=carry]").press("Space");
      await dialog.locator("[name=name]").fill("Second week");
      await dialog.locator("[name=goal]").fill("Finish the copy");
      await expect(dialog).toContainText("8 story points · 0 unestimated");
      await shot("complete");
      await submit.press("Enter");
      await expect(summary).toContainText("0 of 1 done");
      await expect(totals).toHaveText("5 story points · 0 unestimated");
      await post("items/WNG-3", {storyPoints:"0",expectedStoryPoints:"5"});
      await a.reload();
      await expect(a.locator(".sprint-heading")).toContainText("Planned");
      assert.deepEqual((await snapshot()).sprints[1].tickets, ["WNG-3"]);
    } finally {
      child.stdin.end();
      await context.close();
      assert.equal((await stopped)[0], 0);
    }
  }
  try {
    await run(false);
    await run(true);
    assert.deepEqual(errors, []);
    console.log(engine.name(), width, "sprint planning, estimates, backlog, stale windows, carryover and restart passed");
  } finally { await browser.close(); }
}

(async () => {
  const tmp = fs.mkdtempSync(path.join(os.tmpdir(), "workngn-sprints-"));
  try {
    const binary = path.join(tmp, "server");
    execFileSync("go", ["build", "-o", binary, "."]);
    await journey(chromium, 1280, tmp, binary);
    await journey(webkit, 390, tmp, binary);
  } finally { fs.rmSync(tmp, { recursive:true, force:true }); }
})().catch(err => { console.error(err); process.exitCode = 1; });
