// Uses the isolated synthetic CLI and browser bridge in personal-journey.cjs.
const { expect } = require("@playwright/test");
const assert = require("node:assert/strict");
const fs = require("node:fs");
const path = require("node:path");

module.exports = async function goals({page,engine,origin,mode,called,approvals,connected,recovering}) {
  const url = origin + "#project/P-1/goals";
  const row = id => page.locator('[data-subtask="WNG-'+id+'"]');
  const control = (id,action) => row(id).locator('[data-task="'+action+'"]');
  const dialog = page.locator("dialog[open]");
  const message = dialog.locator('[name=message][value="M-1"]');
  const preview = () => dialog.locator('[type=submit]').press("Enter");
  const approve = () => dialog.getByRole("button",{name:"Approve and run Codex"}).press("Enter");
  const count = page.locator("[data-codex-limit]");
  const snapshot = () => fetch(origin+"api/workspace").then(r=>r.json());
  const {workspaceID} = await snapshot();
  const seed = async (route, data) => {
    const response = await fetch(origin+"api/workspace/"+route,{method:"POST",
      headers:{"Content-Type":"application/json","X-Workspace-ID":workspaceID},body:JSON.stringify(data)});
    assert(response.ok,route);
    return response.json();
  };
  const shot = async name => {
    assert(await page.locator("#view").evaluate(el=>el.scrollWidth<=el.clientWidth));
    if(process.env.WORKNGN_GOAL_SHOTS)await page.screenshot({path:path.join(process.env.WORKNGN_GOAL_SHOTS,name+"-"+engine.name()+".png")});
  };
  if (connected && !recovering) {
    await seed("projects",{name:"Reading circle"});
    await seed("messages",{channelID:"C-1",body:"Meet at noon"});
    for (const name of ["Robin","Jules"]) {
      await seed("agents",{name,provider:"codex",instructions:"Keep it short.",role:"Editor"});
    }
    const data=await seed("items",{projectID:"P-1",messageID:"M-1",title:"Plan the meeting"});
    const tasks=["Write the invitation","Draft the agenda","Check both drafts"].map((title,i)=>({
      title,assigneeID:i===1?"A-2":"A-1",dependsOn:i===2?[0,1]:[],
    }));
    await seed("items/WNG-1/plan",{approved:true,expectedItem:data.items[0],expectedAgents:data.agentRevisions,checklistID:"",tasks});
  }
  await page.goto(url);
  await page.reload();
  await expect(row(4)).toContainText("Waiting on");
  await expect(row(4).locator("[data-task]")).toHaveCount(0);
  if(!connected) {
    await expect(count).toHaveCount(0);
    await expect(page.locator("[data-task]")).toHaveCount(0);
    await expect(page.locator(".goals")).not.toContainText("our meeting starts");
    return;
  }
  await expect(count).toContainText("2 of 2 remaining");
  if(recovering) {
    await control(2,"recover").press("Enter");
    await expect(message).toBeChecked();
    await expect(dialog).toContainText("new preview and approval");
    await preview();
    await dialog.locator("[data-keep]").click();
    await control(2,"discard").click();
    await expect(control(2,"recover")).toBeVisible();
    assert.equal(approvals.size,2);
    assert(!fs.existsSync(called));
    return;
  }
  await shot("ready");
  mode("hang");
  await control(2,"select").press("Enter");
  await message.check();
  await preview();
  await expect(dialog).toContainText("Keep it short.");
  await dialog.locator("[data-keep]").click();
  await expect(control(2,"review")).toBeFocused();
  await control(2,"review").press("Enter");
  assert.equal(approvals.size,0);
  assert(!fs.existsSync(called));
  await approve();
  await expect.poll(()=>fs.existsSync(called)).toBe(true);
  await expect(control(2,"cancel")).toBeVisible();
  await expect(count).toContainText("1 of 1 active");
  await control(3,"compose").click();
  await expect(dialog.locator('[type=submit]')).toHaveCount(0);
  await message.check();
  await dialog.locator("[data-save-draft]").click();
  await expect(control(3,"draft")).toBeFocused();
  await shot("busy");
  await control(2,"cancel").press("Enter");
  await expect(control(2,"recover")).toBeVisible();
  await expect(count).toContainText("1 of 2 remaining");
  assert.equal(approvals.size,1);
  fs.unlinkSync(called);
  mode("task");
  await control(3,"draft").press("Enter");
  await expect(message).toBeChecked();
  await preview();
  await expect(dialog).toContainText("Draft the agenda");
  await expect(dialog).toContainText("1 of 2 remaining");
  await approve();
  const link=row(3).locator('[href="#item/WNG-3/task/goal"]');
  await expect(link).toContainText("Review");
  await expect(count).toContainText("0 of 2 remaining");
  assert.equal(approvals.size,2);
  assert(fs.existsSync(called));
  fs.unlinkSync(called);
  await shot("review");
  await link.press("Enter");
  await expect(page.locator(".task")).toContainText("our meeting starts");
  await page.locator("[data-task=accept]").press("Enter");
  await expect(page.locator("[data-task=share]")).toBeVisible();
  await page.getByText("Back to goal · WNG-3").press("Enter");
  await expect(row(3).locator("a").first()).toBeFocused();
  await expect(row(3)).toContainText("Accepted");
  assert.equal((await snapshot()).messages.length,1);
};
