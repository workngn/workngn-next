const test = require("node:test");
const assert = require("node:assert/strict");
const { goals } = require("../workspace/goals.js");
const { inboxGroups } = require("../workspace/inbox.js");
const { taskIndex } = require("../workspace/readiness.js");

function fixture() {
  const items = ["Goal", "Draft", "Publish", "Other", "Proof", "Private", "Secret"].map((title, i) => ({
    title, id: "WNG-" + (i+1), projectID: i < 5 ? "P-1" : "P-2", status: "backlog", assigneeID: "A-1",
  }));
  return { items, projects: [{id:"P-1"}, {id:"P-2"}], agents: [{id:"A-1",name:"<Editor>"}],
    plans: [
      {parentID:"WNG-1",tasks:[{itemID:"WNG-2",dependsOn:[]},{itemID:"WNG-3",dependsOn:["WNG-2"]}]},
      {parentID:"WNG-4",tasks:[{itemID:"WNG-5",dependsOn:[]}]},
      {parentID:"WNG-6",tasks:[{itemID:"WNG-7",dependsOn:[]}]},
    ] };
}
const render = state => String(goals(state, "P-1", taskIndex(state), inboxGroups(state)));

test("goals flag overlapping work by agent ID across plans only within this project", () => {
  const s = fixture();
  const first = render(s);
  assert.match(first, /2 ready tasks/);
  assert.match(first, /2 ready · 1 waiting · 0 done · 0 to review/);
  assert.match(first, /Waiting on/);
  assert.match(first, /&lt;Editor&gt;/);
  assert.doesNotMatch(first, /Private|Secret|WNG-7/);
  s.agents.push({id:"A-2", name:"<Editor>"});
  s.items[4].assigneeID = "A-2";
  assert.doesNotMatch(render(s), /2 ready tasks/);
  s.items[1].status = s.items[2].status = "done";
  assert.match(render(s), /2 of 2 done/);
  s.items[0].status = "done";
  s.items[1].status = "backlog";
  assert.match(render(s), /Recheck dependencies/);
  assert.match(render(s), /Goal marked done/);
});

test("review and stopped actions link to tickets without exposing task data", () => {
  const s = fixture();
  s.taskResults = [{itemID:"WNG-2",status:"review",text:"Never render me"},
    {itemID:"WNG-5",status:"failed",log:"Internal log"}];
  const body = render(s);
  assert.match(body, /#item\/WNG-2\/task/);
  assert.match(body, /Owner access required/);
  assert.match(body, /1 to review/);
  assert.match(body, /Stopped/);
  assert.doesNotMatch(body, /Never render me|Internal log/);
});

test("goal actions respect workspace, assignment and private review boundaries", () => {
  const state = fixture();
  state.items[1].messageID = "M-1";
  state.items[2].messageID = "M-2";
  assert.equal(render(state).match(/Prepare checklist/g)?.length, 1);
  state.reviewAvailable = true;
  state.localJobLimit = 2;
  state.localJobsActive = 1;
  state.agents[0].provider = "codex";
  assert.doesNotMatch(render(state), /Prepare checklist|Prepare local briefs/);
  state.agents[0].provider = "demo";
  assert.match(render(state), /Prepare local briefs/);
  assert.match(render(state), /1 of 2 offline workers free/);
  state.reviews = [{ itemID: "WNG-2", ticketID: "WNG-8", edit: true, status: "running", runID: "private" }];
  assert.doesNotMatch(render(state), /Stop this job|private|data-open-git/);
  state.reviews[0] = { itemID: "WNG-2", ticketID: "WNG-8", worker: "local-1", status: "running", runID: "local" };
  assert.match(render(state), /Stop this job/);
  assert.doesNotMatch(render(state), /Prepare local briefs/);
});

test("Goals offers direct acceptance only for current, unblocked offline reviews", () => {
  const s = fixture();
  const ready = { itemID:"WNG-2",ticketID:"WNG-9",status:"review",runID:"latest",worker:"local-1" };
  s.reviewAvailable = true;
  s.reviews = [ready];
  assert.match(render(s), /data-review-brief="WNG-2"/);
  for (const change of [{edit:true},{handoff:true},{stale:true},{runID:""},{itemID:"WNG-3"},{status:"accepted"}]) {
    s.reviews = [{...ready, ...change}];
    assert.doesNotMatch(render(s), /data-review-brief/);
  }
  s.reviews = [ready];
  s.items[0].status = "done";
  assert.doesNotMatch(render(s), /data-review-brief/);
});

test("personal goals separate the unlocked Codex profile, session cap and project", () => {
  const s = fixture();
  s.agents[0].provider = "codex";
  s.planRevisions = {"WNG-1":"first", "WNG-4":"other"};
  s.codex = { ready:true, unlocked:false, requestLimit:3, remainingRequests:2 };
  assert.doesNotMatch(render(s), /data-task=|2 of 3 remaining/);
  s.codex.unlocked = true;
  assert.equal(render(s).match(/Prepare Codex request/g).length, 2);
  s.items[0].status = "done";
  assert.equal(render(s).match(/Prepare Codex request/g).length, 1);
  s.taskResults = [{itemID:"WNG-7",status:"running",log:"Private progress"}];
  const busy = render(s);
  assert.match(busy, /Prepare local draft/);
  assert.match(busy, /Profile busy with another project/);
  assert.doesNotMatch(busy, /Private progress|WNG-7|Prepare Codex request/);
  s.codex.remainingRequests = 0;
  assert.match(render(s), /0 of 3 remaining/);
  assert.doesNotMatch(render(s), /data-task=/);
  s.reviewAvailable = true;
  assert.doesNotMatch(render(s), /data-codex-limit|data-goal-task/);
});
