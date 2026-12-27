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
