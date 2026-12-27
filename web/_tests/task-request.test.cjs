const { test } = require("node:test");
const assert = require("node:assert/strict");
const { validatePreview } = require("../workspace/task-request.js");

const item = { id: "WNG-1", title: "Write an invitation", description: "Use <text> & notes", assigneeID: "A-1" };
const agent = { id: "A-1", name: "Mira", role: "Writer", instructions: "Keep it short.", provider: "codex" };
const message = { id: "M-1", body: "At noon" };
const input = {
  TicketID: item.id, Title: item.title, Description: item.description,
  AgentID: agent.id, AgentName: agent.name, AgentRole: agent.role, Instructions: agent.instructions,
  Messages: [{ ID: message.id, Body: message.body }], Feedback: "", PreviousResult: "",
};
function wire(data) {
  return JSON.stringify(data).replace("<", "\\u003c").replace(">", "\\u003e").replace("&", "\\u0026");
}
const preview = {
  prompt: wire(input), approval: "sample", instructions: "Plain text only", account: "fingerprint",
  model: "model", version: "version", plan: "plan", expiresAt: "2099-01-01T00:00:00Z",
};
const selection = { item, agent, messages: [message], feedback: "" };

test("preview matches the ticket, profile and only explicitly selected messages", () => {
  assert.deepEqual(validatePreview(preview, selection), input);
  for (const field in input) {
    const prompt = wire({ ...input, [field]: "changed" });
    assert.throws(() => validatePreview({ ...preview, prompt }, selection));
  }
  const prompt = wire({ ...input, Extra: "hidden" });
  assert.throws(() => validatePreview({ ...preview, prompt }, selection));
  assert.throws(() => validatePreview({ ...preview, prompt: '{"Title":"hidden",' + preview.prompt.slice(1) }, selection));
  assert.throws(() => validatePreview(preview, { ...selection, messages: [] }));
  for (const field in preview) {
    assert.throws(() => validatePreview({ ...preview, [field]: "" }, selection));
  }
  assert.throws(() => validatePreview({ ...preview, expiresAt: "2000-01-01" }, selection));
});

test("revisions require the visible previous result and exact feedback", () => {
  const revision = { ...input, Feedback: "Use my notes", PreviousResult: "Previous draft" };
  const proposal = { ...preview, prompt: wire(revision) };
  const selected = { ...selection, feedback: revision.Feedback, previous: { text: revision.PreviousResult } };
  assert.deepEqual(validatePreview(proposal, selected), revision);
  assert.throws(() => validatePreview(proposal, selection));
  assert.throws(() => validatePreview(proposal, { ...selected, feedback: "new feedback" }));
  assert.throws(() => validatePreview(preview, selected));
});

test("only unlocked owners can act on results and result text stays literal", () => {
  const { taskPanel } = require("../workspace/tasks.js");
  const result = { itemID: item.id, agentName: "Mira", status: "review", text: "<img src=x> & draft" };
  const snapshot = { agents: [agent], codex: { enabled: true }, taskResults: [result] };
  const locked = String(taskPanel(snapshot, item, message));
  assert.doesNotMatch(locked, /draft|data-task=/);
  snapshot.codex.unlocked = snapshot.codex.ready = true;
  const review = String(taskPanel(snapshot, item, message));
  assert.match(review, /&lt;img src=x&gt; &amp; draft/);
  assert.match(review, /data-task="accept"/);
  assert.doesNotMatch(review, /data-task="share"/);
  result.status = "accepted";
  assert.match(String(taskPanel(snapshot, item, message)), /data-task="share"/);
  assert.doesNotMatch(String(taskPanel(snapshot, item)), /data-task="share"/);
});
