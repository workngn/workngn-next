const { test } = require("node:test");
const assert = require("node:assert/strict");
const { ticketHistory } = require("../workspace/ticket-history.js");

const id = "WNG-1";
const state = { user: { id: "me", name: "You" }, agents: [{ id: "A-1", name: "<Mira>", instructions: "private" }] };
const event = { at: "2026-10-12T16:24:30Z", changes: [
  { field: "assigneeID", from: "me", to: "A-1" },
  { field: "priority", from: "normal", to: "high" },
  { field: "status", from: "backlog", to: "in_progress" },
] };
const render = (events, end) => String(ticketHistory({ ...state, ticketActivity: { [id]: events } }, id, end));

test("only saved activity appears, with exact timestamps and escaped assignees", () => {
  assert.match(String(ticketHistory(state, id)), /No recorded activity/);
  const rows = render([{ ...event, created: true }, event]);
  assert.match(rows, /datetime="2026-10-12T16:24:30Z"/);
  assert.match(rows, /You → &lt;Mira&gt;/);
  assert.match(rows, /Normal → High/);
  assert.match(rows, /Backlog → In progress/);
  assert.match(rows, /Ticket created/);
  assert.doesNotMatch(rows, /private|<Mira>/);
  assert.doesNotMatch(render([event]), /Ticket created/);
});

test("page through long histories in save order without rendering every row", () => {
  const events = [{ ...event, created: true }, ...Array(1000).fill(event)];
  const latest = render(events);
  assert.equal(latest.match(/<time /g).length, 5);
  assert.match(latest, /Older/);
  assert.doesNotMatch(latest, /Ticket created/);
  assert.match(render(events, 1), /Ticket created/);
  assert.match(render(events, 1), /Newer/);
  assert.equal(events[0].created, true);
});
