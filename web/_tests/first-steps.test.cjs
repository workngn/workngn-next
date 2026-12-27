const { test } = require("node:test");
const assert = require("node:assert/strict");
const { firstSteps } = require("../workspace/first-steps.js");

const fresh = { projects: [], channels: [], items: [], messages: [], agents: [], checklists: [] };
const project = { ...fresh, projects: [{ id: "P-1" }], channels: [{ id: "C-1", projectID: "P-1" }] };
const ticket = { ...project, items: [{ id: "WNG-1", projectID: "P-1" }] };
const agent = { ...ticket, agents: [{ id: "A-1", provider: "demo" }] };

test("guide follows saved records and only counts a real offline profile", () => {
  assert.equal(firstSteps(fresh).count, 0);
  assert.equal(firstSteps(project).count, 1);
  assert.equal(firstSteps(ticket).count, 2);
  assert.equal(firstSteps({ ...ticket, agents: [{ provider: "codex" }] }).count, 2);
  assert.equal(firstSteps(agent).count, 3);
  assert.equal(firstSteps(agent).route, "#channel/C-1");
  assert.equal(firstSteps({ ...agent, reviewAvailable: true }), null);
});

test("guide finds a message ticket, resumes a pending review and recognizes acceptance", () => {
  const linked = { ...agent, items: [...agent.items, { id: "WNG-2", messageID: "M-1" }],
    messages: [{ id: "M-1", channelID: "C-1" }] };
  assert.equal(firstSteps(linked).route, "#item/WNG-2/check");
  const check = { input: { item: { id: "WNG-2" } } };
  assert.equal(firstSteps({ ...linked, checklists: [check] }).count, 3);
  const done = firstSteps({ ...linked, checklists: [{ ...check, acceptedAt: "2026-01-01" }] });
  assert.equal(done.count, 4);
  assert.ok(done.quiet);
  assert.ok(firstSteps({ ...ticket, projects: [{}, {}] }).quiet);
});
