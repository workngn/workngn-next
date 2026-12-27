// Headless Mac test. The caller supplies a disposable checkout and gated Git.
const { expect } = require("@playwright/test");
const assert = require("node:assert/strict");
const fs = require("node:fs");
const path = require("node:path");

module.exports = async function goals(browser, engine, origin, gate) {
  const page = await browser.newPage({viewport:{width:engine.name()==="webkit"?390:1300,height:810}});
  const errors = [];
  page.on("pageerror",err=>errors.push(err.message));
  const snapshot = () => fetch(origin+"/api/workspace").then(r=>r.json());
  const { workspaceID, reviewAvailable } = await snapshot();
  const post = async (route,payload) => {
    const r=await fetch(origin+"/api/workspace/"+route,{method:"POST",
      headers:{"Content-Type":"application/json","X-Workspace-ID":workspaceID},body:JSON.stringify(payload)});
    assert.equal(r.status,200,route);
    return r.json();
  };
  const base=origin+(reviewAvailable?"/workspace/":"/");
  const url=base+"#project/P-1/goals";
  const dialog=page.locator("dialog[open]");
  const start=dialog.locator("[type=submit]");
  const choose=page.locator("[data-briefs]");
  const row=id=>page.locator('[data-subtask="WNG-'+id+'"]');
  const shoot=async name=>{
    assert(await page.locator("#view").evaluate(el=>el.scrollWidth<=el.clientWidth));
    if(process.env.WORKNGN_GOAL_SHOTS)await page.screenshot({path:path.join(process.env.WORKNGN_GOAL_SHOTS,name+"-"+engine.name()+".png")});
  };
  await post("projects",{name:"Workngn"});
  await post("messages",{channelID:"C-1",body:"Check shared search\nConfirm restart"});
  for(const [name,provider] of [["Search","demo"],["Runner","demo"],["Editor","codex"]]){
    await post("agents",{name,role:"Project reviewer",provider,instructions:"Private profile text"});
  }
  const input=await post("items",{projectID:"P-1",messageID:"M-1",title:"Prepare the Mac preview"});
  const tasks=["Search scope","Runner restart","Release review","Write release notes"].map((title,i)=>({
    title,assigneeID:["A-1","A-2","A-1","A-3"][i],dependsOn:i===2?[0,1]:[],
  }));
  await post("items/WNG-1/plan",{approved:true,expectedItem:input.items[0],expectedAgents:input.agentRevisions,checklistID:"",tasks});
  await page.goto(base+"#channel/C-1");
  await page.locator(".composer textarea").fill("Unsent draft");
  await page.goto(url);
  await expect(row(4)).toContainText("Waiting on");
  if(!reviewAvailable){
    await expect(choose).toHaveCount(0);
    await expect(row(4).locator("[data-check]")).toHaveCount(0);
    await row(2).locator("[data-check]").press("Enter");
    await dialog.locator("[name=message]").check();
    await start.click();
    await expect(dialog).toContainText("No model");
    await dialog.getByText("Approve and create").click();
    await expect(row(2)).toContainText("Review · Local checklist");
    await shoot("personal");
    assert.equal((await snapshot()).checklists.length,1);
    assert.equal((await snapshot()).taskResults.length,0);
  }else{
    await expect(row(5)).toContainText("assigned provider");
    await shoot("ready");
    await choose.press("Enter");
    const boxes=dialog.locator("input[type=checkbox]");
    await expect(boxes).toHaveCount(2);
    await expect(start).toBeDisabled();
    await expect(dialog).not.toContainText("Private profile text");
    await boxes.first().check();
    await post("items/WNG-3",{priority:"high"});
    await start.click();
    await expect(page.locator("#error")).toContainText("Nothing was queued");
    assert.equal((await snapshot()).reviews.length,0);
    await page.locator("#refresh").click();
    await expect(row(3)).toContainText("High priority");
    await choose.click();
    await boxes.first().check();
    await boxes.last().check();
    await shoot("approve");
    await start.click();
    const stop=row(2).locator("[data-stop-brief]");
    await expect(stop).toBeVisible({timeout:10000});
    await expect(row(3)).toContainText("Running");
    await expect(page.locator(".goal-limit")).toContainText("0 of 2");
    await shoot("running");
    await stop.press("Enter");
    await expect(row(2)).toContainText("Stopped or failed",{timeout:10000});
    const finish=()=>fs.readdirSync(gate).filter(p=>/^\d+$/.test(p)).forEach(p=>fs.writeFileSync(path.join(gate,p+".done"),""));
    finish();
    await expect(row(3)).toContainText("Ready for review",{timeout:10000});
    await choose.press("Enter");
    await expect(boxes).toHaveCount(1);
    await boxes.first().check();
    await start.click();
    await expect(stop).toBeVisible({timeout:10000});
    finish();
    await expect(row(2)).toContainText("Ready for review",{timeout:10000});
    const before=await snapshot();
    const inspect=id=>row(id).locator("[data-review-brief]");
    const git=await fetch(origin+"/api/state").then(r=>r.json());
    const brief=git.tickets.find(t=>t.id===before.reviews.find(r=>r.itemID==="WNG-2").ticketID);
    await inspect(2).press("Enter");
    await expect(start).toBeEnabled();
    await expect(dialog).toContainText(brief.commit);
    assert.equal(await dialog.locator("pre").textContent(),brief.patch);
    assert(await dialog.evaluate(el=>el.scrollWidth<=el.clientWidth));
    await shoot("review");
    await page.keyboard.press("Escape");
    await expect(row(2)).toContainText("Ready for review");
    await inspect(2).press("Enter");
    await expect(start).toBeEnabled();
    await post("items/WNG-3",{priority:"low"});
    await start.click();
    await expect(dialog.locator(".form-error")).toContainText("Refresh Goals");
    await expect(start).toBeDisabled();
    await dialog.getByText("Back to goal").press("Enter");
    await page.locator("#refresh").click();
    await expect(row(3)).toContainText("Low priority");
    for(const id of [2,3]){
      await inspect(id).press("Enter");
      await expect(start).toBeEnabled();
      await start.press("Enter");
      await expect(dialog).toHaveCount(0);
      await expect(page).toHaveURL(url);
      await expect(row(id)).toContainText("Accepted locally");
      await expect(row(id).locator("[data-open-git]")).toBeFocused();
      if(id===2)await expect(row(3)).toContainText("Ready for review");
    }
    assert.deepEqual((await snapshot()).messages,before.messages);
    const link=row(2).locator("[data-open-git]");
    const href=await link.getAttribute("href");
    await link.press("Enter");
    await expect(dialog).toContainText("unsent drafts");
    await dialog.getByText("Stay here").click();
    await page.goto(base+"#channel/C-1");
    await expect(page.locator(".composer textarea")).toHaveValue("Unsent draft");
    await page.goto(url);
    await page.reload();
    await link.click();
    await expect(page).toHaveURL(origin+href);
    await expect(page.locator("#ticket")).toContainText("Search scope");
    const state=await snapshot();
    assert.equal(state.reviews.length,2);
    assert(state.items.every(t=>t.status==="backlog"));
    assert.equal(state.taskResults.length,0);
  }
  assert.deepEqual(errors,[]);
  await page.close();
  console.log(engine.name(),reviewAvailable?"checkout goals passed":"personal goals passed");
};
