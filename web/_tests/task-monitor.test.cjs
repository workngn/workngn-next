const { test } = require("node:test");
const assert = require("node:assert/strict");
const { TaskMonitor, taskActivity } = require("../workspace/task-monitor.js");
const { taskPanel } = require("../workspace/tasks.js");

function snapshot() {
  return {
    workspaceID: "local", codex: { ready:true, unlocked:true, enabled:true, taskLimit:1 },
    items: ["WNG-1", "WNG-2"].map(id => ({ id, title: "<test>", assigneeID:"A-1" })),
    agents: [{ id:"A-1", name:"Mira", provider:"codex" }], taskResults: [],
  };
}
test("previews stay separate and are dropped on change, expiry or disconnect", () => {
  const monitor = new TaskMonitor();
  const state = snapshot();
  const [one, two] = state.items;
  const preview = { expiresAt:"2099-01-01", approval:"private" };
  monitor.keep(state,one,preview);
  monitor.keep(state,two,preview);
  assert.equal(monitor.get(state,one),preview);
  one.title = "changed";
  assert.equal(monitor.get(state,one),undefined);
  assert.equal(monitor.get(state,two),preview);
  monitor.keep(state,one,{ expiresAt:"2000-01-01" });
  assert.equal(monitor.get(state,one),undefined);
  state.codex.unlocked = false;
  assert.equal(monitor.get(state,two),undefined);
  state.codex.unlocked = true;
  assert.equal(monitor.get(state,two),undefined);
  monitor.keep(state,one,preview);
  state.agents[0].role = "Changed";
  monitor.reconcile(state);
  assert.equal(monitor.held.size,0);
  monitor.keep(state,one,preview);
  state.workspaceID = "other";
  assert.equal(monitor.get(state,one),undefined);
});
test("one running task blocks other approvals without blocking local decisions", () => {
  const state = snapshot();
  const [one,two] = state.items;
  state.taskResults = [
    {id:"R-1",itemID:one.id,status:"running"},
    {id:"R-2",itemID:two.id,status:"review",text:"private"},
  ];
  const panel = String(taskPanel(state,one));
  assert.match(panel,/data-task="cancel" data-result="R-1"/);
  const other = String(taskPanel(state,two));
  assert.doesNotMatch(other,/data-task="(cancel|select|check)"/);
  assert.match(other,/data-task="accept"/);
  const activity = String(taskActivity(state));
  assert.match(activity,/1 of 1/);
  assert.match(activity,/&lt;test&gt;/);
  assert.doesNotMatch(activity,/private/);
  assert.match(activity,/href="#item\/WNG-1"/);
  assert.match(activity,/href="#item\/WNG-2"/);
  assert.equal(taskActivity({...state,reviewAvailable:true}),"");
  state.codex.unlocked = false;
  assert.equal(taskActivity(state),"");
});

test("only the owner sees remaining requests and saved work is usable at zero", () => {
  const state = snapshot();
  const [item] = state.items;
  Object.assign(state.codex, { requestLimit: 2, remainingRequests: 2 });
  const session = new TaskMonitor();
  session.keep(state, item, { requestLimit: 2, remainingRequests: 2, expiresAt: "2099-01-01" });
  assert(session.get(state, item));
  assert.match(String(taskPanel(state, item)), /Session requests · 2 of 2 remaining/);
  state.codex.remainingRequests = 1;
  session.reconcile(state);
  assert.equal(session.held.size, 0);
  state.codex.remainingRequests = 0;
  state.taskResults = [{ itemID: item.id, status: "review", text: "Draft" }];
  const panel = String(taskPanel(state, item));
  assert.match(panel, /0 of 2 remaining/);
  assert.match(panel, /data-task="accept"/);
  assert.doesNotMatch(panel, /data-task="select"/);
  state.taskResults[0].status = "accepted";
  assert.match(String(taskPanel(state, item, true)), /data-task="share"/);
  state.codex.unlocked = false;
  assert.doesNotMatch(String(taskPanel(state, item)), /Session requests|remaining/);
});

test("session disclosures reject stale, exhausted or partially reported counts", () => {
  const { canRequest, matchesCount, sessionNote } = require("../workspace/request-limit.js");
  assert(matchesCount({}, {}));
  assert.equal(sessionNote({ unlocked: true }), "");
  const count = { requestLimit: 2, remainingRequests: 1 };
  assert(matchesCount(count, count));
  assert(!matchesCount({}, count));
  assert(!matchesCount(count, {}));
  assert(!matchesCount(count, { ...count, remainingRequests: 2 }));
  for (const invalid of [{ requestLimit: 1 }, { remainingRequests: 1 }, { requestLimit: 10000, remainingRequests: 3 },
    ...[-1, 0, 1.5, 3, "1", null].map(remainingRequests => ({ requestLimit: 2, remainingRequests }))]) {
    assert(!canRequest(invalid));
    assert(!matchesCount(invalid, invalid));
  }
});

test("a lower count keeps only draft inputs and always needs a fresh approval", () => {
  const { monitor } = require("../workspace/task-monitor.js");
  const { taskPending } = require("../workspace/tasks.js");
  const state = snapshot();
  const [item] = state.items;
  const count = { requestLimit: 2, remainingRequests: 2 };
  Object.assign(state.codex, count);
  state.messages = [{ id: "M-1", body: "Selected message" }];
  item.messageID = "M-1";
  const selection = { messageIDs: ["M-1"], feedback: "Keep this feedback" };
  const preview = { ...count, expiresAt: "2099-01-01", approval: "obsolete", prompt: "private prompt" };
  try {
    monitor.keep(state, item, preview, selection);
    state.codex.remainingRequests = 1;
    monitor.reconcile(state);
    assert.equal(monitor.get(state, item), undefined);
    assert.equal(monitor.held.size, 0);
    assert.deepEqual(monitor.draft(state, item), selection);
    assert(taskPending());
    assert.doesNotMatch(JSON.stringify([...monitor.drafts]), /obsolete|private prompt|Selected message/);
    assert.match(String(taskActivity(state)), /Needs new preview/);
    const panel = String(taskPanel(state, item));
    assert.match(panel, /Open draft/);
    assert.doesNotMatch(panel, /Keep this feedback|Review preview|Approve and run/);
    state.codex.remainingRequests = 0;
    monitor.reconcile(state);
    assert.deepEqual(monitor.draft(state, item), selection);
    assert.doesNotMatch(String(taskPanel(state, item)), /data-task="select"/);
    monitor.discard(item.id);
    assert.equal(taskPending(), false);
  } finally { monitor.clear(); }
});

test("a recovered draft is discarded when its owner or input changes", () => {
  for (const change of [
    state => state.codex.unlocked = false,
    state => state.workspaceID = "another",
    state => state.items[0].title = "changed",
    state => state.agents[0].instructions = "changed",
    state => state.messages = [],
    state => state.taskResults[0].status = "accepted",
    state => state.codex.requestLimit = 3,
    state => state.codex.remainingRequests = null,
  ]) {
    const session = new TaskMonitor();
    const state = snapshot();
    const [item] = state.items;
    item.messageID = "M-1";
    state.messages = [{ id: "M-1" }];
    state.taskResults = [
      { id: "R-1", itemID: item.id, text: "Original", status: "review" },
      { id: "R-2", itemID: item.id, status: "failed" },
    ];
    const selection = { messageIDs: ["M-1"], feedback: "Try again." };
    session.keep(state, item, { requestLimit: 2, remainingRequests: 2, expiresAt: "2099-01-01" }, selection);
    Object.assign(state.codex, { requestLimit: 2, remainingRequests: 1 });
    session.reconcile(state);
    assert.deepEqual(session.draft(state, item), selection);
    change(state);
    session.reconcile(state);
    assert.equal(session.drafts.size, 0);
  }
});

test("prepare another local draft while busy without a second approval or prompt", () => {
  const { monitor } = require("../workspace/task-monitor.js");
  const state = snapshot();
  const [one, two] = state.items;
  state.taskResults = [{id:"R-1",itemID:one.id,status:"running"}];
  assert.match(String(taskPanel(state,two)), /data-task="compose"/);
  assert.doesNotMatch(String(taskPanel(state,one)), /data-task="compose"/);
  try {
    monitor.saveDraft(state,two,{messageIDs:[],feedback:"",approval:"obsolete",prompt:"private"});
    assert.deepEqual(monitor.draft(state,two),{messageIDs:[],feedback:""});
    assert.match(String(taskActivity(state)), /Needs new preview/);
    assert.equal(monitor.held.size,0);
    state.taskResults[0].status="failed";
    monitor.reconcile(state);
    assert.match(String(taskPanel(state,two)),/data-task="draft"/);
    assert.deepEqual(monitor.draft(state,two),{messageIDs:[],feedback:""});
    state.codex.unlocked=false;
    monitor.reconcile(state);
    assert.equal(monitor.drafts.size,0);
  } finally { monitor.clear(); }
});

test("expired previews retain choices without retaining an approval", () => {
  const session = new TaskMonitor();
  const state=snapshot(), [item]=state.items;
  item.messageID="M-1";
  state.messages=[{id:"M-1",body:"not retained"}];
  const choices={messageIDs:["M-1"],feedback:"Include the room."};
  session.keep(state,item,{expiresAt:"2000-01-01",approval:"old"},choices);
  session.reconcile(state);
  assert.equal(session.held.size,0);
  assert.deepEqual(session.draft(state,item),choices);
  assert.doesNotMatch(JSON.stringify([...session.drafts]),/not retained|old/);
});

test("stopped revision recovery checks the owner, current agent and prior result", () => {
  const state=snapshot(), [item]=state.items;
  const prior={id:"R-1",itemID:item.id,status:"review",text:"result"};
  const failed={id:"R-2",itemID:item.id,previousID:prior.id,agentID:item.assigneeID,status:"failed",feedback:"Keep concise"};
  state.taskResults=[prior,failed];
  assert.match(String(taskPanel(state,item)),/data-task="recover"/);
  for(const change of [
    ()=>failed.agentID="A-9",
    ()=>failed.previousID="R-8",
    ()=>prior.status="accepted",
    ()=>state.codex.unlocked=false,
    ()=>state.reviewAvailable=true,
  ]){
   change();
   assert.doesNotMatch(String(taskPanel(state,item)),/data-task="recover"/);
   state.reviewAvailable=false;
   state.codex.unlocked=true;
   prior.status="review";
   failed.agentID=item.assigneeID;
   failed.previousID=prior.id;
  }
});

test("a changed goal invalidates a held preview and keeps only draft choices", () => {
  const session = new TaskMonitor(), state = snapshot(), [item] = state.items;
  state.planRevisions = { "WNG-9":"original" };
  const preview = { expiresAt:"2099-01-01", approval:"private", goalRevision:"original" };
  const choices = { messageIDs:[], feedback:"" };
  session.keep(state, item, preview, choices);
  assert.equal(session.get(state, item), preview);
  state.planRevisions["WNG-9"] = "updated";
  session.reconcile(state);
  assert.equal(session.get(state, item), undefined);
  assert.deepEqual(session.draft(state, item), choices);
  assert(!JSON.stringify([...session.drafts]).includes(preview.approval));
});
