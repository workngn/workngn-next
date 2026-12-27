const { test } = require("node:test");
const assert = require("node:assert/strict");
const { monitor, taskActivity } = require("../workspace/task-monitor.js");

function fixture() {
  const projects = [{ id: "P-1", name: "Books & more" }, { id: "P-2", name: "<Music>" }];
  const items = projects.map((p, i) => ({
    id: "WNG-" + (i + 1), projectID: p.id, title: "Same title", assigneeID: "A-1", messageID: "M-" + (i + 1),
  }));
  const previous = { id: "R-1", itemID: items[0].id, status: "review", text: "Private result" };
  const stopped = {
    id: "R-2", itemID: items[0].id, agentID: "A-1", agentName: "First <editor>", status: "failed",
    previousID: previous.id, feedback: "Private feedback", messageIDs: ["M-1"], log: "Interrupted. Private log",
  };
  const running = { id: "R-3", itemID: items[1].id, agentID: "A-1", agentName: "Robin", status: "running" };
  const state = {
    projects, items, codex: { ready: true, unlocked: true, taskLimit: 1 },
    agents: [{ id: "A-1", name: "New name", provider: "codex", instructions: "Private instructions" }],
    messages: [{ id: "M-1", body: "Private body" }, { id: "M-2", body: "Other thread" }],
    taskResults: [previous, stopped, running],
  };
  return { state, previous, stopped, running, panel: () => String(taskActivity(state)) };
}

test("activity puts the active ticket first across projects and keeps private context on the ticket", () => {
  const { panel, state, stopped } = fixture();
  const rows = panel();
  assert(rows.indexOf("WNG-2") < rows.indexOf("WNG-1"));
  assert.match(rows, /&lt;Music&gt;/);
  assert.match(rows, /Books &amp; more/);
  assert.match(rows, /First &lt;editor&gt;/);
  assert.match(rows, /1 of 1 active/);
  assert.match(rows, /Running/);
  assert.match(rows, /Interrupted/);
  assert.match(rows, /Previous result available/);
  assert.match(rows, /data-supervise="cancel" data-result="R-3"/);
  assert.match(rows, /data-supervise="recover" data-result="R-2"/);
  assert.doesNotMatch(rows, /Private|Other thread|data-task=|Approve and run/);
  stopped.log = "No confirmed result. Private log";
  assert.match(panel(), /No confirmed result/);
  stopped.log = "Private log";
  assert.doesNotMatch(panel(), /Private/);
  assert.match(panel(), /Stopped/);
  assert.equal(taskActivity({ ...state, reviewAvailable: true }), "");
  state.codex.unlocked = false;
  assert.equal(panel(), "");
});

test("unavailable recovery still shows the outcome and never offers to replace a draft or preview", () => {
  for (const change of [
    ({ state }) => state.items[0].status = "done",
    ({ state }) => state.codex.ready = false,
    ({ state }) => Object.assign(state.codex, { requestLimit: 3, remainingRequests: 0 }),
    ({ stopped }) => stopped.previousID = "other",
    ({ stopped }) => stopped.agentID = "other",
    ({ stopped }) => stopped.messageIDs = ["M-2"],
    ({ state }) => monitor.saveDraft(state, state.items[0], { messageIDs: [], feedback: "Private" }),
    ({ state }) => monitor.keep(state, state.items[0], { expiresAt: "2099-01-01", approval: "Private" }),
  ]) {
    const data = fixture();
    try {
      change(data);
      const rows = data.panel();
      assert.match(rows, /Interrupted/);
      assert.doesNotMatch(rows, /data-supervise="recover"|Private/);
      assert.match(rows, /data-supervise="cancel"/);
    } finally { monitor.clear(); }
  }
});

test("a pending request cannot be stopped until the matching run is recorded", () => {
  const { state, panel } = fixture();
  state.taskResults.pop();
  monitor.pending.add("WNG-1");
  try {
    assert.match(panel(), /Starting/);
    assert.doesNotMatch(panel(), /data-supervise|Interrupted/);
  } finally { monitor.pending.delete("WNG-1"); }
});

test("only unresolved attempts stay in the summary and older rows can be expanded", () => {
  const { state, panel, previous, stopped } = fixture();
  previous.status = "accepted";
  assert.doesNotMatch(panel(), /WNG-1/);
  for (let n = 3; n <= 12; n++) {
    const item = { ...state.items[0], id: "WNG-" + n };
    state.items.push(item);
    state.taskResults.push({ ...stopped, id: "R-" + n, itemID: item.id, previousID: "", feedback: "" });
  }
  const rows = panel();
  assert.match(rows, /<details[\s\S]+More/);
  assert(rows.indexOf("WNG-12") < rows.indexOf("<details"));
  assert(rows.indexOf("WNG-3") > rows.indexOf("<details"));
  assert.equal(rows.match(/data-supervise="cancel"/g).length, 1);
  assert.equal(rows.match(/data-supervise="recover"/g).length, 10);
});
