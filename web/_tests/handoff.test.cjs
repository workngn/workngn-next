const { test } = require("node:test");
const assert = require("node:assert/strict");
const { handoffPanel, verifyHandoff } = require("../workspace/handoff.js");
const { conversation } = require("../workspace/screens.js");

const item = { id: "WNG-1", title: "Write <one> reminder", description: "Keep it short.",
  status: "backlog", messageID: "M-1", assigneeID: "A-1" };
const agent = { id: "A-1", name: "Kit", role: "Writer", instructions: "Use a warm tone." };
const source = { id: "M-1", body: "Private", channelID: "C-1", createdAt: "2026-01-01T00:00:00Z" };
const reply = { ...source, id: "M-2", parentID: "M-1", body: "Meet at noon" };
const state = { items: [item], agents: [agent], messages: [source, reply], user: { name: "You" } };
const fields = { ticketID: item.id, title: item.title, description: item.description,
  agentName: agent.name, agentRole: agent.role, instructions: agent.instructions,
  messages: [{ id: reply.id, body: reply.body }], feedback: "", previousResult: "" };
const result = { itemID: item.id, status: "review", text: "</div><img src=x>", prompt: "<script>" };

test("manual handoff discloses exactly the chosen ticket, agent and messages", () => {
  function verify(input, previous, feedback = "") {
    return verifyHandoff({ prompt: JSON.stringify(input, null, 2), digest: "a".repeat(64) },
      item, agent, [reply], previous, feedback);
  }
  verify(fields);
  for (const key in fields) assert.throws(() => verify({ ...fields, [key]: "changed" }));
  assert.throws(() => verify({ ...fields, extra: "hidden" }));
  assert.throws(() => verify({ ...fields, messages: [source, reply] }));
  const revision = { ...fields, feedback: "Shorter", previousResult: result.text };
  verify(revision, result, "Shorter");
  assert.throws(() => verify(revision, result, "Different"));
});

test("handoff is personal only and displays external answers as unverified text", () => {
  assert.equal(String(handoffPanel({ ...state, reviewAvailable: true }, item, source)), "");
  assert.equal(String(handoffPanel(state, { ...item, status: "done" }, source)), "");
  const panel = (change, from) => String(handoffPanel({ ...state, handoffs: [{ ...result, ...change }] }, item, from));
  const review = panel({}, source);
  assert.match(review, /User supplied, unverified/);
  assert.match(review, /&lt;img src=x&gt;/);
  assert.doesNotMatch(review, /<img|<script|data-handoff="share"/);
  assert.match(review, /data-handoff="accept"/);
  const accepted = { status: "accepted" };
  assert.doesNotMatch(panel(accepted), /data-handoff="share"/);
  assert.match(panel(accepted, source), /data-handoff="share"/);
  const shared = { ...result, status: "shared", replyID: reply.id };
  assert.doesNotMatch(panel(shared, source), /data-handoff="(accept|share|prepare)"/);
  const thread = String(conversation({ ...state, handoffs: [shared] }, { id: "C-1" }, source, ""));
  assert.doesNotMatch(thread, /data-action="ticket" data-id="M-2"/);
});
