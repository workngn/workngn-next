const { test } = require("node:test");
const assert = require("node:assert/strict");
const { conversation, details, dialogForm, sidebar, tickets } = require("../workspace/screens.js");

const project = { id: "P-1", name: "Orchard" };
const channel = { id: "C-1", projectID: project.id, name: "general" };
const message = {
  id: "M-1", channelID: channel.id, body: 'Plant <img src=x> & "pear" trees',
  createdAt: "2026-01-01T00:00:00Z",
};
const reply = { ...message, id: "M-2", parentID: message.id, body: "Ask the gardeners" };
const item = {
  id: "WNG-1", projectID: project.id, messageID: reply.id, title: reply.body,
  priority: "high", status: "in_progress", assigneeID: "A-1",
};
const state = {
  projects: [project], channels: [channel], messages: [message, reply], items: [item],
  user: { id: "me", name: "You" }, agents: [{ id: "A-1", name: "Mira" }],
};

test("channel and thread have separate drafts and reply targets", () => {
  const chat = String(conversation(state, channel, null, "</textarea><script>"));
  assert.match(chat, /data-parent=""/);
  assert.match(chat, /1 reply/);
  assert.match(chat, /&lt;img src=x&gt; &amp; &quot;pear&quot;/);
  assert.doesNotMatch(chat, /Ask the gardeners|<script>|<img/);
  const thread = String(conversation(state, channel, message, "thread draft"));
  assert.match(thread, /data-parent="M-1"/);
  assert.match(thread, /thread draft/);
  assert.match(thread, /href="#item\/WNG-1"/);
  assert.doesNotMatch(thread, /data-action="ticket" data-id="M-2"/);
  assert.match(String(details(state, project, item, false)), /href="#thread\/M-1\/M-2\/source"/);
});

test("ticket title and options use escaped text and retain the current assignment", () => {
  const create = String(dialogForm("ticket", state, project, message.id));
  assert.match(create, /value="Plant &lt;img src=x&gt; &amp; &quot;pear&quot; trees"/);
  const edit = String(dialogForm("edit", state, project, item.id));
  for (const value of ["A-1", "high", "in_progress"]) {
    assert.ok(edit.includes('value="' + value + '" selected'));
  }
});

test("project views filter items and only checkout workspaces link to code review", () => {
  for (const board of [false, true]) {
    assert.match(String(tickets(state, project, board)), /Mira/);
    assert.doesNotMatch(String(tickets(state, { id: "P-2" }, board)), /Mira/);
  }
  assert.doesNotMatch(String(sidebar(state, project)), /Code review/);
  assert.match(String(sidebar({ ...state, reviewAvailable: true }, project)), /Code review/);
});

test("a shared checklist links back to its ticket instead of offering a duplicate", () => {
  const shared = { ...reply, id: "M-3", body: "Reviewed plan" };
  const snapshot = {
    ...state, messages: [...state.messages, shared],
    checklists: [{ id: "L-1", input: { item }, text: shared.body, replyID: shared.id }],
  };
  const thread = String(conversation(snapshot, channel, message, ""));
  assert.equal(thread.match(/href="#item\/WNG-1"/g).length, 2);
  assert.doesNotMatch(thread, /data-action="ticket" data-id="M-3"/);
  assert.match(String(details(snapshot, project, item, false)), /Shared in thread/);
  assert.match(String(details(state, project, item, false)), /Choose messages/);
});

test("first agent setup belongs to open, unassigned personal tickets only", () => {
  const personal = { ...state, agents: [] };
  const unassigned = { ...item, assigneeID: "" };
  const offer = (snapshot, ticket) => String(details(snapshot, project, ticket, false));
  assert.match(offer(personal, unassigned), /data-first-agent="WNG-1"/);
  for (const [snapshot, ticket] of [
    [state, unassigned], [personal, { ...item, assigneeID: "me" }],
    [personal, { ...unassigned, status: "done" }], [{ ...personal, reviewAvailable: true }, unassigned],
  ]) assert.doesNotMatch(offer(snapshot, ticket), /data-first-agent/);
});

test("only personal tickets with a source offer progress and each reply links to the exact subtask", () => {
  const child = { ...item, id: "WNG-2", title: "Subtask" };
  const posted = { ...reply, id: "M-3", body: "WNG-2 · In progress\nAssigned to Mira (A-1)" };
  const snapshot = {
    ...state, items: [item, child], messages: [message, reply, posted],
    progress: [{ itemID: child.id, replyID: posted.id }],
  };
  const panel = (data, ticket) => String(details(data, project, ticket));
  assert.match(panel(snapshot, item), /data-progress="WNG-1"/);
  assert.doesNotMatch(panel(snapshot, child), /data-progress/);
  assert.match(panel(snapshot, child), /href="#thread\/M-1\/M-3\/source"/);
  assert.doesNotMatch(panel({ ...state, reviewAvailable: true }, item), /data-progress/);
  assert.doesNotMatch(panel(state, { ...item, messageID: "" }), /data-progress/);
  const thread = String(conversation(snapshot, channel, message, ""));
  assert.match(thread, /id="message-M-3"[^]*href="#item\/WNG-2"/);
  assert.doesNotMatch(String(conversation({ ...snapshot, progress: [] }, channel, message, "")), /href="#item\/WNG-2"/);
});
