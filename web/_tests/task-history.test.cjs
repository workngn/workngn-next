const { test } = require("node:test");
const assert = require("node:assert/strict");
const { taskPanel } = require("../workspace/tasks.js");
const { taskHistory } = require("../workspace/task-history.js");
const { monitor, taskActivity } = require("../workspace/task-monitor.js");

function fixture() {
  const item = { id: "WNG-2", assigneeID: "A-1", title: "Plan event", messageID: "M-2" };
  const source = { id: "M-2", parentID: "M-1", body: "Unselected text" };
  const base = {
    agentID: item.assigneeID, agentName: "<Robin>", itemID: item.id, model: "saved-model",
    createdAt: "2026-12-10T10:00:00Z",
  };
  const first = { ...base, id: "one", status: "review", text: "First <draft>" };
  const failed = {
    ...base, id: "two", status: "failed", previousID: first.id, feedback: "Shorten <this>",
    messageIDs: ["M-1"], log: "No confirmed result. Check Codex usage before approving another request.",
  };
  const interrupted = { ...failed, id: "three", feedback: "New feedback", log: "Interrupted. Check usage before approving a new request." };
  const state = {
    items: [item], agents: [{ id: "A-1", name: "Current agent", provider: "codex", instructions: "Private instructions" }],
    messages: [{ id: "M-1", body: "Room <A>" }, source, { id: "M-3", body: "Other thread" }],
    codex: { unlocked: true, enabled: true, ready: true },
    taskResults: [first, { ...first, itemID: "WNG-1", id: "other", text: "Other ticket" }, failed, interrupted],
  };
  const panel = () => String(taskPanel(state, item, source));
  const history = before => String(taskHistory(state, item, before));
  return { state, item, first, failed, interrupted, panel, history };
}

test("history shows every attempt in ticket order and only its selected context", () => {
  const { panel, history } = fixture();
  assert.match(panel(), /Run history \(3\)/);
  assert.match(panel(), /Run 1 · &lt;Robin&gt; · Ready to review/);
  assert.doesNotMatch(panel(), /Shorten|New feedback/);
  const rows = history();
  assert.match(rows, /Run 3[\s\S]+Interrupted[\s\S]+Run 2[\s\S]+No confirmed result[\s\S]+Run 1/);
  assert.match(rows, /Revision of run 1/);
  assert.match(rows, /datetime="2026-12-10T10:00:00Z"/);
  assert.match(rows, /saved-model/);
  assert.match(rows, /Shorten &lt;this&gt;/);
  assert.match(rows, /Room &lt;A&gt;/);
  assert.match(rows, /First &lt;draft&gt;/);
  assert.doesNotMatch(rows, /Other ticket|Other thread|Unselected text|Private instructions|<Robin>|<draft>/);
  assert.match(rows, /data-restore="2"/);
  assert.match(rows, /data-restore="3"/);
  assert.doesNotMatch(rows, /data-restore="1"|data-task="accept"|data-task="share"|Approve and run/);
  assert.doesNotMatch(String(taskActivity(fixture().state)), /Shorten|New feedback|Room|First|saved-model/);
});

test("deciding a result after a failed revision retires recovery and links the exact shared reply", () => {
  const { state, first, panel, history } = fixture();
  first.status = "accepted";
  first.acceptedAt = "2026-12-10T10:05:00Z";
  assert.match(panel(), /Accepted/);
  assert.match(panel(), /data-task="share"/);
  assert.doesNotMatch(panel(), /Run stopped|Interrupted|data-task="recover"/);
  assert.doesNotMatch(String(taskActivity(state)), /WNG-2/);
  assert.match(history(), /datetime="2026-12-10T10:05:00Z"/);
  assert.match(history(), /Interrupted/);
  assert.doesNotMatch(history(), /data-restore/);
  first.status = "shared";
  first.replyID = "M-4";
  assert.match(panel(), /href="#thread\/M-1\/M-4\/review"/);
  assert.doesNotMatch(panel(), /Run stopped|data-task="share"/);
  assert.doesNotMatch(String(taskActivity(state)), /WNG-2/);
  state.codex.unlocked = false;
  assert.match(panel(), /Shared in thread/);
  assert.doesNotMatch(panel(), /First|Robin|Interrupted|data-task=/);
  assert.equal(history(), "");
});

test("a newer result makes earlier attempts read-only and labels the earlier draft", () => {
  const { state, first, history, panel } = fixture();
  state.taskResults.push({ ...first, id: "four", previousID: first.id, feedback: "Add room", text: "Revised result" });
  assert.match(history(), /Earlier draft/);
  assert.doesNotMatch(history(), /data-restore/);
  assert.match(panel(), /Run 4 · &lt;Robin&gt; · Ready to review/);
  assert.doesNotMatch(panel(), /First|Interrupted/);
  assert.match(panel(), /data-task="accept"/);
});

test("recovery requires a matching ticket, agent, draft, thread and available request", () => {
  for (const change of [
    ({ item }) => item.status = "done",
    ({ item }) => item.assigneeID = "A-9",
    ({ failed }) => failed.agentID = "A-9",
    ({ failed }) => failed.previousID = "other",
    ({ failed }) => failed.messageIDs = ["M-3"],
    ({ failed }) => failed.messageIDs = ["M-1", "M-1"],
    ({ state }) => state.codex.ready = false,
    ({ state }) => Object.assign(state.codex, { requestLimit: 1, remainingRequests: 0 }),
    ({ state, item }) => state.taskResults.push({ id: "active", itemID: item.id, status: "running" }),
    ({ state, item }) => monitor.saveDraft(state, item, { messageIDs: [], feedback: "Unsent" }),
    ({ state, item }) => monitor.keep(state, item, { expiresAt: "2099-01-01", approval: "Unsent" }),
  ]) {
    const data = fixture();
    try {
      change(data);
      const rows = data.history();
      assert.match(rows, /Shorten/);
      assert.doesNotMatch(rows, /data-restore="2"|Other thread|Unsent/);
    } finally { monitor.clear(); }
  }
  const { state, history } = fixture();
  state.reviewAvailable = true;
  assert.equal(history(), "");
});

test("history pages keep stable run numbers and revision links across page boundaries", () => {
  const { state, failed, history } = fixture();
  for (let i = 4; i <= 11; i++) state.taskResults.push({ ...failed, id: "id" + i, feedback: "Feedback " + i });
  const latest = history();
  assert.equal(latest.match(/<li\b/g).length, 5);
  assert.match(latest, /Run 11/);
  assert.match(latest, /Revision of run 1/);
  assert.match(latest, /data-before="6"/);
  assert.doesNotMatch(latest, /Shorten|First|Feedback 6/);
  const older = history(6);
  assert.match(older, /Run 2/);
  assert.match(older, /data-before="1"/);
  assert.match(older, /data-before="11"/);
  assert.match(history(1), /First &lt;draft&gt;/);
});

test("starting a recovery hides obsolete stop advice until the new attempt is recorded", () => {
  const { item, panel, history } = fixture();
  try {
    monitor.pending.add(item.id);
    assert.match(panel(), /Waiting for Codex/);
    assert.doesNotMatch(panel(), /Run stopped|Interrupted|still accept|data-task="(recover|accept)"/);
    assert.doesNotMatch(history(), /data-restore/);
  } finally { monitor.pending.delete(item.id); }
});

test("an initial request can recover messages without borrowing revision feedback", () => {
  const { state, failed, interrupted, history, panel } = fixture();
  state.taskResults = [failed, interrupted];
  for (const run of state.taskResults) {
    delete run.previousID;
    delete run.feedback;
  }
  delete interrupted.messageIDs;
  assert.match(history(), /data-restore="1"/);
  assert.doesNotMatch(history(), /data-restore="2"|Revision of run/);
  assert.match(panel(), /Prepare request/);
  assert.doesNotMatch(panel(), /data-task="recover"/);
});
